package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// The connection queue: the resource runs it in the game, from the sync. The panel keeps its settings and priority
// list, tells it how many slots the server has and shows who is waiting (kept in memory only).

// maxSlots is the most slots each game runs with, whatever server.json says; other games aren't capped here.
var maxSlots = map[string]int{"arcane-mp": 128}

// anySlots caps the slots of a game without a known limit.
const anySlots = 10000

func clampSlots(game string, n int) int {
	limit, ok := maxSlots[game]
	if !ok {
		limit = anySlots
	}
	return min(max(n, 0), limit)
}

// configSlots reads maxplayers from server.json the way the game does: any JSON number of at least 1, cut to a whole
// one. 0 when it isn't there or the file can't be read.
func configSlots(dir, game string) int {
	raw, err := os.ReadFile(filepath.Join(dir, "server.json"))
	if err != nil {
		return 0
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &m) != nil {
		return 0
	}
	var n float64
	if json.Unmarshal(m["maxplayers"], &n) != nil || n < 1 {
		return 0
	}
	return clampSlots(game, int(min(n, anySlots)))
}

// readSlots remembers the slots a server starts with: the game reads server.json only then, so a later edit counts
// from the next start.
func (a *App) readSlots(sv store.Server) {
	n := configSlots(sv.Dir, sv.Game)
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	a.game.init()
	a.game.slots[sv.ID] = n
}

// Slots is how many players a server takes: what server.json said when it started (or says now, while it's off), else
// what the running server answered to "status". 0 means unknown.
func (a *App) Slots(sv store.Server) int {
	st := a.Proc(sv.ID).Status()
	n := 0
	switch st.State {
	case supervisor.Starting, supervisor.Running, supervisor.Stopping:
		a.game.mu.Lock()
		n = a.game.slots[sv.ID]
		a.game.mu.Unlock()
	default:
		n = configSlots(sv.Dir, sv.Game)
	}
	if n == 0 {
		n = clampSlots(sv.Game, st.MaxPlayers)
	}
	return n
}

// SyncQueue is the queue as the game needs it. On is false while the slots are unknown.
type SyncQueue struct {
	On       bool     `json:"on"`
	Slots    int      `json:"slots"`
	Reserved int      `json:"reserved"`
	Max      int      `json:"max"`
	Priority []string `json:"priority"`
}

func (a *App) syncQueue(sv store.Server) SyncQueue {
	slots := a.Slots(sv)
	q := SyncQueue{On: sv.Queue.On && slots > 0, Slots: slots, Reserved: sv.Queue.Reserved, Max: sv.Queue.MaxWaiting(), Priority: []string{}}
	if slots > 0 {
		// The slots may have gone down since the setting was saved: one always stays open to everyone.
		q.Reserved = min(q.Reserved, slots-1)
	}
	return q
}

// QueueEntry is a player waiting in line, as the resource reported them.
type QueueEntry struct {
	AccountID string    `json:"accountId"`
	Name      string    `json:"name"`
	Position  int       `json:"position"`
	Priority  bool      `json:"priority"`
	Since     time.Time `json:"since"`
}

// maxQueueRows is how many waiting players the resource reports.
const maxQueueRows = 50

// cleanQueue reads the resource's queue report, skipping malformed rows. total is at least the rows kept.
func cleanQueue(raw []json.RawMessage, total int, now time.Time) ([]QueueEntry, int) {
	out := []QueueEntry{}
	seen := map[string]bool{}
	for _, r := range raw {
		var in struct {
			AccountID string          `json:"accountId"`
			Name      string          `json:"name"`
			Position  int             `json:"position"`
			Priority  bool            `json:"priority"`
			Since     json.RawMessage `json:"since"`
		}
		if json.Unmarshal(r, &in) != nil {
			continue
		}
		acc, ok := players.AccountID(in.AccountID)
		if !ok || seen[acc] || in.Position < 1 || in.Position > store.MaxQueueMax*2 {
			continue
		}
		seen[acc] = true
		out = append(out, QueueEntry{AccountID: acc, Name: players.Text(in.Name, players.MaxName), Position: in.Position, Priority: in.Priority, Since: queueSince(in.Since, now)})
		if len(out) == maxQueueRows {
			break
		}
	}
	return out, max(min(total, store.MaxQueueMax*2), len(out))
}

// queueSince reads when a player started waiting: RFC 3339 or milliseconds since 1970. Anything else, or a time in
// the future, counts as now.
func queueSince(raw json.RawMessage, now time.Time) time.Time {
	var t time.Time
	var ms float64
	if json.Unmarshal(raw, &t) != nil {
		t = time.Time{}
		if json.Unmarshal(raw, &ms) == nil && ms > 0 && ms < 1e15 {
			t = time.UnixMilli(int64(ms))
		}
	}
	if t.IsZero() || t.After(now) {
		return now
	}
	return t.UTC()
}

// QueueView is the queue as the panel shows it. On is the setting; the queue also needs Slots to be known and the
// game to support it. Waiting holds the first maxQueueRows of Total.
type QueueView struct {
	On        bool            `json:"on"`
	Reserved  int             `json:"reserved"`
	Max       int             `json:"max"`
	Slots     int             `json:"slots"`
	Supported bool            `json:"supported"`
	Waiting   []QueueEntry    `json:"waiting"`
	Total     int             `json:"total"`
	Priority  []players.Entry `json:"priority"`
}

// QueueOf returns a server's queue.
func (a *App) QueueOf(sv store.Server) (QueueView, error) {
	v := QueueView{On: sv.Queue.On, Reserved: sv.Queue.Reserved, Max: sv.Queue.MaxWaiting(), Slots: a.Slots(sv), Waiting: []QueueEntry{}}
	if err := a.Players.Read(sv.ID, func(b *players.Book) { v.Priority = append([]players.Entry{}, b.Priority...) }); err != nil {
		return v, err
	}
	// Before the resource has said what works in the game, the game itself tells.
	v.Supported = sv.Game == "arcane-mp"
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	if g := a.game.servers[sv.ID]; g != nil {
		if g.caps != nil {
			v.Supported = g.caps["connecting"]
		}
		if sv.Queue.On && !sv.NoticesOff {
			v.Waiting, v.Total = append(v.Waiting, g.waiting...), g.waitingTotal
		}
	}
	return v, nil
}

// AddPriority puts an account on the queue's priority list.
func (a *App) AddPriority(id string, by Actor, accountID, name, note string) error {
	sv, err := a.serverName(id)
	if err != nil {
		return err
	}
	e, err := a.listEntry(id, by, accountID, name, note)
	if err != nil {
		return err
	}
	if err := a.Players.Update(id, func(b *players.Book) error {
		err := b.AddPriority(e)
		if errors.Is(err, players.ErrPriority) {
			return inputf("The priority list holds %d players at most. Remove one first.", players.MaxPriority)
		}
		return err
	}); err != nil {
		return err
	}
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "priority.add", Target: e.Name, TargetID: e.AccountID, Detail: e.Note}))
	a.audit(by, "priority.add", sv.Name, map[string]string{"player": e.Name, "accountId": e.AccountID})
	return nil
}

// RemovePriority takes an account off the queue's priority list.
func (a *App) RemovePriority(id string, by Actor, accountID string) error {
	sv, err := a.serverName(id)
	if err != nil {
		return err
	}
	if accountID, err = account(accountID); err != nil {
		return err
	}
	var e players.Entry
	if err := a.Players.Update(id, func(b *players.Book) error {
		var err error
		if e, err = b.RemovePriority(accountID); err != nil {
			return store.ErrNotFound
		}
		return nil
	}); err != nil {
		return err
	}
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "priority.remove", Target: e.Name, TargetID: accountID}))
	a.audit(by, "priority.remove", sv.Name, map[string]string{"player": e.Name, "accountId": accountID})
	return nil
}
