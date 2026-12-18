package players

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/fsx"
)

// DefaultLogLimit is the size at which a server's player log moves to .1 and a new one starts.
const DefaultLogLimit = 10 << 20

// saveDelay is how long a change to the players seen waits before it's written, so a busy server doesn't rewrite its
// book on every join and leave. Admin actions are written at once.
const saveDelay = 10 * time.Second

// logRing is how many of the newest log entries each server keeps in memory: the panel's polls and the in-game menu
// read those without going to the file.
const logRing = 500

// ErrUnknownServer refuses a change for a server the panel no longer has (a late report for a removed server must
// not bring its files back).
var ErrUnknownServer = errors.New("this server no longer exists")

// Store holds every server's book. It's safe for concurrent use.
type Store struct {
	dir string
	// LogLimit is the log size that starts a new file (DefaultLogLimit when 0).
	LogLimit int64
	// Known, when set, says whether a server still exists; books of other servers are neither read nor written.
	Known func(id string) bool

	mu    sync.Mutex
	books map[string]*book
}

type book struct {
	mu      sync.Mutex
	path    string
	logPath string
	b       Book
	err     error  // the file couldn't be read: nothing is changed until it's fixed
	last    []byte // what the file holds; the next write keeps it as .bak
	dirty   bool
	timer   *time.Timer
	gone    bool // forgotten: nothing is written any more

	// logMu guards the log file and the ring of its newest entries. Readers hold it only to copy the ring (and once to
	// fill it); a query the ring can't answer reads the files without it.
	logMu      sync.Mutex
	ring       []LogEntry // the newest entries, oldest first
	ringLoaded bool
	ringAll    bool // the ring holds every entry still in the files
	logGone    bool
}

// Open returns the store for dir (<data>/players). The folder is made on the first write.
func Open(dir string) *Store {
	return &Store{dir: dir, books: map[string]*book{}}
}

var serverIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (s *Store) get(id string) (*book, error) {
	if !serverIDRe.MatchString(id) {
		return nil, fmt.Errorf("bad server id %q", id)
	}
	if s.Known != nil && !s.Known(id) {
		return nil, ErrUnknownServer
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if bk, ok := s.books[id]; ok {
		return bk, nil
	}
	bk := &book{path: filepath.Join(s.dir, id+".json"), logPath: filepath.Join(s.dir, id+"-log.jsonl")}
	bk.load()
	s.books[id] = bk
	return bk, nil
}

func parseBook(raw []byte) (Book, error) {
	var b Book
	if t := bytes.TrimSpace(raw); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return b, errors.New("the file is empty")
	}
	err := json.Unmarshal(raw, &b)
	return b, err
}

// load reads the book. A damaged file is replaced by its .bak (the damaged one is kept as .damaged); when neither can
// be read the book refuses changes, so a lost whitelist or ban list never quietly lets everyone in.
func (bk *book) load() {
	raw, err := os.ReadFile(bk.path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		bk.err = fmt.Errorf("%s can't be read: %w", filepath.Base(bk.path), err)
		return
	}
	b, perr := parseBook(raw)
	if perr == nil {
		b.FillIdents()
		bk.b, bk.last = b, raw
		return
	}
	bak, berr := os.ReadFile(bk.path + ".bak")
	if berr == nil {
		b, berr = parseBook(bak)
	}
	if berr != nil {
		bk.err = fmt.Errorf("players/%s is damaged (%v) and its .bak can't be used either (%v); move it away to start an empty player list", filepath.Base(bk.path), perr, berr)
		return
	}
	b.FillIdents()
	_ = os.WriteFile(bk.path+".damaged", raw, 0o600)
	log.Printf("players/%s is damaged (%v); the copy from before the last change (.bak) is used, the damaged file is kept as .damaged", filepath.Base(bk.path), perr)
	bk.b, bk.last = b, bak
	if err := bk.write(bak); err != nil {
		bk.err = err
	}
}

// write replaces the book's file with raw: a temporary file, flushed to disk, renamed over it.
func (bk *book) write(raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(bk.path), 0o700); err != nil {
		return err
	}
	if bk.last != nil {
		_ = os.WriteFile(bk.path+".bak", bk.last, 0o600)
	}
	tmp := bk.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = fsx.Rename(tmp, bk.path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	bk.last = append([]byte(nil), raw...)
	bk.dirty = false
	return nil
}

// save writes the book now. Called with bk.mu held.
func (bk *book) save() error {
	if bk.gone {
		return ErrUnknownServer
	}
	raw, err := json.Marshal(bk.b)
	if err != nil {
		return err
	}
	if bytes.Equal(raw, bk.last) {
		bk.dirty = false
		return nil
	}
	if bk.timer != nil {
		bk.timer.Stop()
		bk.timer = nil
	}
	return bk.write(raw)
}

// Read runs fn with a server's book. fn must not change it or keep references into it.
func (s *Store) Read(id string, fn func(b *Book)) error {
	bk, err := s.get(id)
	if err != nil {
		return err
	}
	bk.mu.Lock()
	defer bk.mu.Unlock()
	if bk.err != nil {
		return bk.err
	}
	fn(&bk.b)
	return nil
}

// Update changes a server's book and writes it at once. If fn returns an error, or the book can't be written, the
// book is put back as it was.
func (s *Store) Update(id string, fn func(b *Book) error) error {
	bk, err := s.get(id)
	if err != nil {
		return err
	}
	bk.mu.Lock()
	defer bk.mu.Unlock()
	if bk.err != nil {
		return bk.err
	}
	if bk.gone {
		return ErrUnknownServer
	}
	before, err := json.Marshal(bk.b)
	if err != nil {
		return err
	}
	undo := func() {
		var b Book
		if json.Unmarshal(before, &b) == nil {
			bk.b = b
		}
	}
	if err := fn(&bk.b); err != nil {
		undo()
		return err
	}
	if err := bk.save(); err != nil {
		undo()
		return fmt.Errorf("saving players/%s: %w", filepath.Base(bk.path), err)
	}
	return nil
}

// Touch changes a server's book and writes it within a few seconds (with the next change that is written at once,
// or at Flush). For the players-seen bookkeeping, which changes on every join and leave.
func (s *Store) Touch(id string, fn func(b *Book)) {
	bk, err := s.get(id)
	if err != nil {
		return
	}
	bk.mu.Lock()
	defer bk.mu.Unlock()
	if bk.err != nil || bk.gone {
		return
	}
	fn(&bk.b)
	bk.dirty = true
	if bk.timer == nil {
		bk.timer = time.AfterFunc(saveDelay, func() {
			bk.mu.Lock()
			defer bk.mu.Unlock()
			bk.timer = nil
			if bk.dirty && bk.err == nil && !bk.gone {
				if err := bk.save(); err != nil {
					log.Printf("couldn't save players/%s: %v", filepath.Base(bk.path), err)
				}
			}
		})
	}
}

// Flush writes every book with changes waiting. Called when the panel shuts down.
func (s *Store) Flush() {
	s.mu.Lock()
	list := make([]*book, 0, len(s.books))
	for _, bk := range s.books {
		list = append(list, bk)
	}
	s.mu.Unlock()
	for _, bk := range list {
		bk.mu.Lock()
		if bk.dirty && bk.err == nil {
			if err := bk.save(); err != nil {
				log.Printf("couldn't save players/%s: %v", filepath.Base(bk.path), err)
			}
		}
		bk.mu.Unlock()
	}
}

// Forget deletes everything kept for a server removed from the panel.
func (s *Store) Forget(id string) {
	if !serverIDRe.MatchString(id) {
		return
	}
	s.mu.Lock()
	bk := s.books[id]
	delete(s.books, id)
	s.mu.Unlock()
	if bk != nil {
		bk.mu.Lock()
		if bk.timer != nil {
			bk.timer.Stop()
			bk.timer = nil
		}
		bk.dirty = false
		bk.gone = true
		bk.mu.Unlock()
		bk.logMu.Lock()
		defer bk.logMu.Unlock()
		bk.logGone, bk.ring = true, nil
	}
	base := filepath.Join(s.dir, id)
	for _, p := range []string{".json", ".json.bak", ".json.tmp", ".json.damaged", "-log.jsonl", "-log.jsonl.1"} {
		_ = os.Remove(base + p)
	}
}

// ---------- log ----------

// Log sources.
const (
	SourcePanel = "panel"
	SourceGame  = "game"
	// SourceScript is another resource on the server, through the latchadmin resource's exports. Its actor is
	// "script <label>", with the label the script gave.
	SourceScript = "script"
)

// LogEntry is one line of a server's player log. Actor is a panel username, or a player name when the game reported
// the action; Unverified marks an in-game actor that isn't a linked admin of this server.
type LogEntry struct {
	At         time.Time `json:"at"`
	Source     string    `json:"source"`
	Actor      string    `json:"actor"`
	ActorID    string    `json:"actorId,omitempty"`
	Unverified bool      `json:"unverified,omitempty"`
	Action     string    `json:"action"`
	Target     string    `json:"target,omitempty"`
	TargetID   string    `json:"targetId,omitempty"`
	Detail     string    `json:"detail,omitempty"`
}

// Log appends to a server's player log, starting a new file past the size limit. Failures are ignored (the action
// already happened).
func (s *Store) Log(id string, e LogEntry) {
	bk, err := s.get(id)
	if err != nil {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	e.Actor, e.Target, e.Detail = Text(e.Actor, MaxName), Text(e.Target, MaxName), Text(e.Detail, 400)
	raw, err := json.Marshal(e)
	if err != nil {
		return
	}
	raw = append(raw, '\n')
	limit := s.LogLimit
	if limit <= 0 {
		limit = DefaultLogLimit
	}
	bk.logMu.Lock()
	defer bk.logMu.Unlock()
	if bk.logGone {
		return
	}
	if err := os.MkdirAll(filepath.Dir(bk.logPath), 0o700); err != nil {
		return
	}
	if fi, err := os.Stat(bk.logPath); err == nil && fi.Size()+int64(len(raw)) > limit {
		_ = os.Remove(bk.logPath + ".1")
		_ = fsx.Rename(bk.logPath, bk.logPath+".1")
	}
	f, err := os.OpenFile(bk.logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	_, err = f.Write(raw)
	_ = f.Close()
	if err == nil && bk.ringLoaded {
		bk.ring = append(bk.ring, e)
		if len(bk.ring) > logRing {
			bk.ring = slices.Delete(bk.ring, 0, len(bk.ring)-logRing)
			bk.ringAll = false
		}
	}
}

// LogQuery picks log entries: older than Before (when set), about AccountID (as actor or target, when set),
// containing Q (in any text field, ignoring case), at most Limit (100 when 0).
type LogQuery struct {
	Before    time.Time
	AccountID string
	Q         string
	Limit     int
}

func (q LogQuery) match(e LogEntry) bool {
	if !q.Before.IsZero() && !e.At.Before(q.Before) {
		return false
	}
	if q.AccountID != "" && e.ActorID != q.AccountID && e.TargetID != q.AccountID {
		return false
	}
	if q.Q != "" {
		hay := strings.ToLower(strings.Join([]string{e.Actor, e.ActorID, e.Action, e.Target, e.TargetID, e.Detail}, "\n"))
		if !strings.Contains(hay, strings.ToLower(q.Q)) {
			return false
		}
	}
	return true
}

// LogTail returns the entries a query picks, newest first. The newest entries come from memory; only a query they
// can't answer (an old page, a rare match) reads the files, from the end and without blocking writers.
func (s *Store) LogTail(id string, q LogQuery) []LogEntry {
	out := []LogEntry{}
	bk, err := s.get(id)
	if err != nil {
		return out
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	bk.logMu.Lock()
	if !bk.ringLoaded && !bk.logGone {
		bk.loadRing()
	}
	ring, all := slices.Clone(bk.ring), bk.ringAll
	bk.logMu.Unlock()
	for i := len(ring) - 1; i >= 0 && len(out) < q.Limit; i-- {
		if q.match(ring[i]) {
			out = append(out, ring[i])
		}
	}
	if len(out) >= q.Limit || all {
		return out
	}
	out = out[:0]
	for _, p := range []string{bk.logPath, bk.logPath + ".1"} {
		stopped := scanBack(p, func(line []byte) bool {
			var e LogEntry
			if json.Unmarshal(line, &e) != nil || !q.match(e) {
				return true
			}
			out = append(out, e)
			return len(out) < q.Limit
		})
		if stopped {
			break
		}
	}
	return out
}

// loadRing fills the ring from the end of the log files. Called once per book, with logMu held.
func (bk *book) loadRing() {
	var got []LogEntry // newest first
	full := false
	for _, p := range []string{bk.logPath, bk.logPath + ".1"} {
		full = scanBack(p, func(line []byte) bool {
			var e LogEntry
			if json.Unmarshal(line, &e) == nil {
				got = append(got, e)
			}
			return len(got) < logRing
		})
		if full {
			break
		}
	}
	slices.Reverse(got)
	bk.ring, bk.ringLoaded, bk.ringAll = got, true, !full
}

// scanBack hands the lines of a file to fn from the last to the first, reading it from the end in chunks. It stops
// when fn returns false and reports whether it did. Only the part of the file there when it starts is read.
func scanBack(path string, fn func(line []byte) bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	const chunk = 64 << 10
	buf := make([]byte, chunk)
	var carry []byte // the start of a line cut by the chunk before
	for end := fi.Size(); end > 0; {
		n := min(int64(chunk), end)
		start := end - n
		if _, err := f.ReadAt(buf[:n], start); err != nil && !errors.Is(err, io.EOF) {
			return false
		}
		data := append(append([]byte(nil), buf[:n]...), carry...)
		lines := bytes.Split(data, []byte("\n"))
		first := 0
		carry = nil
		if start > 0 {
			carry, first = lines[0], 1
		}
		for i := len(lines) - 1; i >= first; i-- {
			if len(bytes.TrimSpace(lines[i])) == 0 {
				continue
			}
			if !fn(lines[i]) {
				return true
			}
		}
		end = start
	}
	return false
}
