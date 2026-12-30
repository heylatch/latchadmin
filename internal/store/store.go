// Package store keeps the panel's state in one JSON file (latchadmin.json in the data folder), written atomically.
// Secrets inside it are sealed with package secret. The activity log is kept apart in JSONL files.
package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/heylatch/latchadmin/internal/fsx"
	"github.com/heylatch/latchadmin/internal/logfile"
	"github.com/heylatch/latchadmin/internal/perms"
)

type User struct {
	ID           string   `json:"id"`
	Username     string   `json:"username"`
	PasswordHash string   `json:"passwordHash"`
	Permissions  []string `json:"permissions"`
	// AllServers grants access to every server, including ones added later; otherwise only those in Servers.
	AllServers bool     `json:"allServers"`
	Servers    []string `json:"servers"`
	Role       string   `json:"role,omitempty"`       // LatchAdmin 0.1 only; converted to Permissions on load
	TOTPSecret string   `json:"totpSecret,omitempty"` // sealed; empty when 2FA is off
	// TOTPLastStep is the time step of the last code used to sign in; it can't be used again.
	TOTPLastStep int64     `json:"totpLastStep,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	// GameAccountID is the game account (Arcane MP accountId, 32 lower-case hex characters) linked to this user with
	// a link code: in game it gets the in-game rights of this user's permissions. One account belongs to at most one
	// user. GameName is the player name it had when linked.
	GameAccountID string    `json:"gameAccountId,omitempty"`
	GameName      string    `json:"gameName,omitempty"`
	GameLinkedAt  time.Time `json:"gameLinkedAt,omitzero"`
}

type Session struct {
	TokenHash string    `json:"tokenHash"`
	UserID    string    `json:"userId"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	IP        string    `json:"ip"`
}

type EnvVar struct {
	Key    string `json:"key"`
	Value  string `json:"value"` // sealed when Secret
	Secret bool   `json:"secret"`
}

// Script update policy for a Latch script on one server.
const (
	ScriptManual  = "manual"  // only when someone clicks Update
	ScriptRestart = "restart" // install new versions; they take effect at the next server restart
	ScriptNow     = "now"     // install and restart the resource right away
	ScriptEmpty   = "empty"   // install; restart the resource once the server is empty
)

type Server struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Game    string    `json:"game"`
	Dir     string    `json:"dir"`
	Exe     string    `json:"exe,omitempty"` // server binary file name, when the game has no known one
	Port    int       `json:"port"`
	Version string    `json:"version"` // installed game runtime
	Env     []EnvVar  `json:"env"`
	Created time.Time `json:"createdAt"`

	AutoStart   bool `json:"autoStart"`   // start with the panel
	AutoRestart bool `json:"autoRestart"` // restart after a crash
	// CrashLimit crashes within CrashWindow minutes stop crash restarts (0 = the defaults, 5 in 15).
	CrashLimit  int       `json:"crashLimit,omitempty"`
	CrashWindow int       `json:"crashWindow,omitempty"`
	Restarts    []Restart `json:"restarts"` // daily restarts
	// RestartOnce is a one-off restart; it's removed once its time passes.
	RestartOnce time.Time `json:"restartOnce,omitzero"`
	// SkipRestart is the scheduled restart (its exact time) that won't run; it's removed once that time passes.
	SkipRestart time.Time `json:"skipRestart,omitzero"`
	// RestartMinUptime skips a scheduled restart when the server started less than this many hours before it
	// (0 = off), so a server just started by hand or after a crash isn't restarted again right away.
	RestartMinUptime int `json:"restartMinUptime,omitempty"`
	// RestartWhenEmpty holds a daily restart until the server is empty, for up to EmptyWait hours; then it runs
	// with the usual warnings.
	RestartWhenEmpty bool `json:"restartWhenEmpty,omitempty"`
	// EmptyWait is how many hours anything waits for this server to empty (0 = DefaultEmptyWait): daily restarts
	// with RestartWhenEmpty, and game and script updates set to apply when it's empty.
	EmptyWait int `json:"emptyWait,omitempty"`
	// The latchadmin resource (in-game notices, admin menu, whitelist and bans). NoticesOff turns the whole
	// resource off (the name is kept from when it only showed notices); RestartWarnings are minutes before a
	// scheduled restart (nil = 10, 5 and 1); NoticeLang is the language of the panel's own in-game texts; MenuKey
	// opens the admin menu (F1 to F12, empty = DefaultMenuKey).
	NoticesOff      bool   `json:"noticesOff,omitempty"`
	RestartWarnings []int  `json:"restartWarnings"`
	NoticeLang      string `json:"noticeLang,omitempty"`
	MenuKey         string `json:"menuKey,omitempty"`
	// Reports lets players report something to the staff with /ReportCommand in the game chat (empty =
	// DefaultReportCommand).
	Reports       bool   `json:"reports"`
	ReportCommand string `json:"reportCommand,omitempty"`
	// Queue makes players wait in line when the server is full (Arcane MP).
	Queue Queue `json:"queue"`
	// AutoBan bans a player who collected enough warnings.
	AutoBan AutoBan `json:"autoBan"`
	// BridgeKey (sealed) lets the bridge resource ask the panel for notices. Never sent to the browser.
	BridgeKey string `json:"bridgeKey,omitempty"`
	// WasRunning is set while the server runs, so a panel restart (e.g. a self-update) brings it back.
	WasRunning bool `json:"wasRunning"`

	ScriptPolicy map[string]string `json:"scriptPolicy"` // Latch script id → policy
	// GameUpdate: "manual", "restart" (install a new game version at the next scheduled restart) or "empty"
	// (install it once the server is empty, or right away when it's stopped).
	GameUpdate string `json:"gameUpdate"`
	// KeepVersions is how many replaced game versions stay in backups/ to switch back to (0 = release.DefaultKeep).
	KeepVersions int `json:"keepVersions,omitempty"`
}

// Queue is a server's connection queue. Reserved slots are kept for linked admins and the priority list; Max is how
// many players may wait (0 = DefaultQueueMax).
type Queue struct {
	On       bool `json:"on"`
	Reserved int  `json:"reserved"`
	Max      int  `json:"max"`
}

// Queue limits.
const (
	DefaultQueueMax  = 300
	MaxQueueReserved = 64
	MaxQueueMax      = 1000
)

// MaxWaiting is how many players may wait, with the default filled in.
func (q Queue) MaxWaiting() int {
	if q.Max <= 0 {
		return DefaultQueueMax
	}
	return q.Max
}

// AutoBan bans a player for Hours (0 = for good) once they have Warnings warnings (0 = off) within Days days (0 =
// ever), counted since their last ban.
type AutoBan struct {
	Warnings int `json:"warnings"`
	Days     int `json:"days"`
	Hours    int `json:"hours"`
}

// Automatic ban limits.
const (
	MinAutoBanWarnings = 2
	MaxAutoBanWarnings = 10
	MaxAutoBanDays     = 365
)

// Restart is a daily restart time, local time. Days limits it to some weekdays (0 = Sunday … 6 = Saturday); empty
// means every day.
type Restart struct {
	At   string `json:"at"` // "HH:MM"
	Days []int  `json:"days,omitempty"`
}

// On reports whether the restart runs on a weekday.
func (r Restart) On(d time.Weekday) bool {
	if len(r.Days) == 0 {
		return true
	}
	for _, x := range r.Days {
		if x == int(d) {
			return true
		}
	}
	return false
}

// MarshalJSON writes an every-day restart as a plain "HH:MM" string, the format LatchAdmin 0.2 used. A panel rolled
// back to 0.2 reads the file only while every restart runs every day: 0.2 can't read a restart limited to weekdays
// and won't start with such a file.
func (r Restart) MarshalJSON() ([]byte, error) {
	if len(r.Days) == 0 {
		return json.Marshal(r.At)
	}
	type plain Restart
	return json.Marshal(plain(r))
}

// UnmarshalJSON reads both forms: "HH:MM" (every day, as older versions wrote it) and {"at":…,"days":[…]}.
func (r *Restart) UnmarshalJSON(b []byte) error {
	var at string
	if json.Unmarshal(b, &at) == nil {
		*r = Restart{At: at}
		return nil
	}
	type plain Restart
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*r = Restart(p)
	return nil
}

type Latch struct {
	Key          string          `json:"key"` // sealed lta_ key; empty when not linked
	AccountID    string          `json:"accountId"`
	DisplayName  string          `json:"displayName"`
	LinkedAt     time.Time       `json:"linkedAt"`
	Disconnected bool            `json:"disconnected"` // the key stopped working (revoked on heylatch.app)
	LastReportAt time.Time       `json:"lastReportAt"`
	LastReport   json.RawMessage `json:"lastReport,omitempty"` // exactly what was sent, shown on the Latch page
}

type Settings struct {
	PanelName string `json:"panelName"`
	// SelfUpdate: "off", "urgent" (default) or "all". Updates install only while no server is running or at a
	// scheduled restart, so players are never kicked by a panel update.
	SelfUpdate string `json:"selfUpdate"`
	// SelfUpdateWhenEmpty also holds a downloaded update until every running server is empty, for up to a few
	// hours (see app.selfUpdateNow).
	SelfUpdateWhenEmpty bool `json:"selfUpdateWhenEmpty,omitempty"`
	// CheckLatch: read versions from the Latch manifest (anonymous GET). Off = GitHub only, no Latch contact.
	CheckLatch bool `json:"checkLatch"`
	// PublicURL is how the panel is reached from outside (https://panel.example.com), for links in notifications.
	PublicURL string `json:"publicUrl"`
	// Presets are ready-made reasons for warnings, kicks and bans, for every server.
	Presets []Preset `json:"presets,omitempty"`
}

// Preset is a ready-made reason for one action ("warn", "kick" or "ban"). Hours is a ban's length (0 = permanent).
type Preset struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Reason string `json:"reason"`
	Action string `json:"action"`
	Hours  int    `json:"hours"`
}

// MaxPresets is how many presets the panel keeps.
const MaxPresets = 50

// Webhook is a Discord webhook and the events it receives.
type Webhook struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	URL        string    `json:"url"` // sealed
	Lang       string    `json:"lang"`
	Events     []string  `json:"events"`
	Servers    []string  `json:"servers"` // empty = every server
	Enabled    bool      `json:"enabled"`
	LastSentAt time.Time `json:"lastSentAt"`
	LastError  string    `json:"lastError,omitempty"`
}

// Alert rule kinds. They are fixed presets, not a free-form builder.
const (
	AlertServerCPU = "serverCpu"  // a server's CPU above Threshold percent of one core
	AlertServerMem = "serverMem"  // a server's memory above Threshold GB
	AlertDiskFree  = "diskFree"   // free space below Threshold GB on the panel's drive or a server's drive
	AlertResource  = "resourceMs" // any resource's script time above Threshold ms per tick
	AlertHostMem   = "hostMem"    // the machine's memory above Threshold percent
)

// AlertKinds lists the rules in the order the panel shows them.
var AlertKinds = []string{AlertServerCPU, AlertServerMem, AlertResource, AlertHostMem, AlertDiskFree}

// AlertRule is one threshold alert for the staff webhooks. It trips once the value stays past Threshold for
// Minutes, and sends at most one alert per Cooldown minutes.
type AlertRule struct {
	Kind      string   `json:"kind"`
	Enabled   bool     `json:"enabled"`
	Threshold float64  `json:"threshold"`
	Minutes   int      `json:"minutes"`
	Cooldown  int      `json:"cooldown,omitempty"` // minutes; 0 = DefaultAlertCooldown
	Servers   []string `json:"servers,omitempty"`  // empty = every server (ignored for machine-wide rules)
}

// DefaultAlertCooldown is the least time, in minutes, between two alerts of one rule for one thing.
const DefaultAlertCooldown = 30

// CooldownMinutes is the cooldown with the default filled in.
func (r AlertRule) CooldownMinutes() int {
	if r.Cooldown <= 0 {
		return DefaultAlertCooldown
	}
	return r.Cooldown
}

// AlertLimit is the range a rule's numbers may take.
type AlertLimit struct {
	Min        float64 `json:"min"`
	Max        float64 `json:"max"`
	MinMinutes int     `json:"minMinutes"`
	MaxMinutes int     `json:"maxMinutes"`
	PerServer  bool    `json:"perServer"` // the rule can be limited to some servers
}

// AlertLimits holds the allowed ranges per kind. CPU and resource time need at least a minute: a single sample of
// either is too noisy to alert on.
var AlertLimits = map[string]AlertLimit{
	AlertServerCPU: {Min: 10, Max: 6400, MinMinutes: 1, MaxMinutes: 120, PerServer: true},
	AlertServerMem: {Min: 0.5, Max: 1024, MinMinutes: 0, MaxMinutes: 120, PerServer: true},
	AlertDiskFree:  {Min: 1, Max: 100000, MinMinutes: 0, MaxMinutes: 120, PerServer: true},
	AlertResource:  {Min: 1, Max: 1000, MinMinutes: 1, MaxMinutes: 120, PerServer: true},
	AlertHostMem:   {Min: 50, Max: 99, MinMinutes: 0, MaxMinutes: 120},
}

// Cooldown range, in minutes.
const (
	MinAlertCooldown = 5
	MaxAlertCooldown = 1440
)

// defaultAlertRules are the presets as a new panel has them: all off.
func defaultAlertRules() []AlertRule {
	return []AlertRule{
		{Kind: AlertServerCPU, Threshold: 90, Minutes: 5},
		{Kind: AlertServerMem, Threshold: 4, Minutes: 1},
		{Kind: AlertResource, Threshold: 10, Minutes: 5},
		{Kind: AlertHostMem, Threshold: 90, Minutes: 5},
		{Kind: AlertDiskFree, Threshold: 5, Minutes: 0},
	}
}

// AlertRules returns every preset in display order: the saved rule where there is one, the default otherwise.
func (s *Store) AlertRules() []AlertRule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return mergeAlertRules(s.st.AlertRules)
}

func mergeAlertRules(saved []AlertRule) []AlertRule {
	out := defaultAlertRules()
	for i := range out {
		for _, r := range saved {
			if r.Kind == out[i].Kind {
				r.Servers = append([]string(nil), r.Servers...)
				out[i] = r
			}
		}
	}
	return out
}

// StatusBoard is one public Discord message the panel keeps up to date with its servers' status.
type StatusBoard struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	URL        string        `json:"url"` // sealed
	Lang       string        `json:"lang"`
	Title      string        `json:"title"`
	Note       string        `json:"note,omitempty"`
	Servers    []BoardServer `json:"servers"`
	Buttons    []BoardButton `json:"buttons,omitempty"`
	Enabled    bool          `json:"enabled"`
	MessageID  string        `json:"messageId,omitempty"`
	LastHash   string        `json:"lastHash,omitempty"`
	LastSentAt time.Time     `json:"lastSentAt"`
	LastTryAt  time.Time     `json:"lastTryAt"`
	LastError  string        `json:"lastError,omitempty"`
}

// BoardServer is a server on a status board and the address players connect to (empty = not shown).
type BoardServer struct {
	ServerID string `json:"serverId"`
	Address  string `json:"address,omitempty"`
}

// BoardButton is a link button under a status board (Discord invite, website, rules).
type BoardButton struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type State struct {
	InstanceID   string        `json:"instanceId"`
	Webhooks     []Webhook     `json:"webhooks"`
	StatusBoards []StatusBoard `json:"statusBoards,omitempty"`
	// Notified remembers one-time notices ("game.available:arcane-mp:1.12.3") so they're sent once.
	Notified map[string]bool `json:"notified,omitempty"`
	// PlayerRecords is each server's highest player count, for "new record" notices.
	PlayerRecords map[string]int `json:"playerRecords,omitempty"`
	// AlertRules are the threshold alerts; a preset that isn't here uses its default (off).
	AlertRules []AlertRule `json:"alertRules,omitempty"`
	Settings   Settings    `json:"settings"`
	Users      []User      `json:"users"`
	Sessions   []Session   `json:"sessions"`
	Servers    []Server    `json:"servers"`
	Latch      Latch       `json:"latch"`
}

type Store struct {
	mu   sync.RWMutex
	path string
	st   State
	// last is what latchadmin.json holds; the next save keeps it as latchadmin.json.bak.
	last []byte

	auditMu    sync.Mutex
	audit      string // sign-ins and changes
	auditBusy  string // console commands, failed sign-ins and the like
	auditLimit int64  // of each file
}

// parseState reads a state file. An empty file (or "null") is damaged too: it would start the panel with no users.
func parseState(b []byte) (State, error) {
	var st State
	if t := bytes.TrimSpace(b); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return st, errors.New("the file is empty")
	}
	err := json.Unmarshal(b, &st)
	return st, err
}

// Open loads (or creates) the state in dataDir. A damaged latchadmin.json (a crash or a full disk while it was
// written) is replaced by latchadmin.json.bak, the copy from before the last change, and kept as
// latchadmin.json.damaged.
func Open(dataDir string) (*Store, error) {
	s := &Store{path: filepath.Join(dataDir, "latchadmin.json"), audit: filepath.Join(dataDir, "audit.jsonl"), auditBusy: filepath.Join(dataDir, "audit-busy.jsonl"), auditLimit: logfile.DefaultLimit}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.st = State{InstanceID: NewID() + NewID(), Settings: Settings{PanelName: "LatchAdmin", SelfUpdate: "urgent", CheckLatch: true}}
		return s, s.save()
	case err != nil:
		return nil, err
	}
	st, perr := parseState(b)
	if perr == nil {
		s.st, s.last = st, b
	} else {
		bak, berr := os.ReadFile(s.path + ".bak")
		if berr == nil {
			st, berr = parseState(bak)
		}
		if berr != nil {
			return nil, fmt.Errorf("latchadmin.json is damaged (%v) and latchadmin.json.bak can't be used either (%v)", perr, berr)
		}
		_ = os.WriteFile(s.path+".damaged", b, 0o600)
		log.Printf("latchadmin.json is damaged (%v); LatchAdmin started from latchadmin.json.bak, the copy from before the last change. The damaged file is kept as latchadmin.json.damaged", perr)
		s.st, s.last = st, bak
		if err := s.write(bak); err != nil {
			return nil, err
		}
	}
	for i, u := range s.st.Users {
		if u.Permissions == nil {
			s.st.Users[i].Permissions = perms.FromRole(u.Role)
			s.st.Users[i].Role = ""
			s.st.Users[i].AllServers = true
		}
	}
	return s, nil
}

// NewID returns 16 random hex characters.
func NewID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Read runs fn with a copy-safe view of the state. fn must not keep references.
func (s *Store) Read(fn func(st *State)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(&s.st)
}

// Update changes the state and saves it. If fn returns an error the state is put back as it was and nothing is
// saved; if fn changed nothing, the file isn't written.
func (s *Store) Update(fn func(st *State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	// Into a fresh State: unmarshalling over the changed one would keep fields and map keys that were empty before.
	undo := func() {
		var restored State
		if json.Unmarshal(before, &restored) == nil {
			s.st = restored
		}
	}
	if err := fn(&s.st); err != nil {
		undo()
		return err
	}
	after, err := json.Marshal(s.st)
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		return nil
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, after, "", "  "); err != nil {
		undo()
		return err
	}
	if err := s.write(pretty.Bytes()); err != nil {
		// The change isn't on disk, so it isn't kept in memory either: the panel never shows what a restart loses.
		undo()
		return fmt.Errorf("saving latchadmin.json: %w", err)
	}
	return nil
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	return s.write(b)
}

// write replaces latchadmin.json with b: written to a temporary file, flushed to disk, then renamed over it, so a
// crash leaves either the old or the new file. The old one is kept as latchadmin.json.bak first.
func (s *Store) write(b []byte) error {
	if s.last != nil {
		_ = os.WriteFile(s.path+".bak", s.last, 0o600) // a missing .bak only loses the fallback
	}
	tmp := s.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = fsx.Rename(tmp, s.path) // a virus scanner may hold the file for a moment
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	s.last = append([]byte(nil), b...)
	return nil
}

// Server returns a copy of a server by id.
// HasServer reports whether a server exists.
func (s *Store) HasServer(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sv := range s.st.Servers {
		if sv.ID == id {
			return true
		}
	}
	return false
}

func (s *Store) Server(id string) (Server, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sv := range s.st.Servers {
		if sv.ID == id {
			return sv.Clone(), true
		}
	}
	return Server{}, false
}

// Servers returns copies of every server, safe to use outside the lock.
func (s *Store) Servers() []Server {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Server, 0, len(s.st.Servers))
	for _, sv := range s.st.Servers {
		out = append(out, sv.Clone())
	}
	return out
}

// Default crash-loop limit: crash restarts stop after this many crashes within this many minutes.
const (
	DefaultCrashLimit  = 5
	DefaultCrashWindow = 15
)

// CrashLimits returns the crash-loop limit with the defaults filled in: crashes, and the window in minutes.
func (sv Server) CrashLimits() (int, int) {
	n, m := sv.CrashLimit, sv.CrashWindow
	if n <= 0 {
		n = DefaultCrashLimit
	}
	if m <= 0 {
		m = DefaultCrashWindow
	}
	return n, m
}

// DefaultMenuKey opens the in-game admin menu when a server has no key set.
const DefaultMenuKey = "F10"

// ValidMenuKey reports whether k is a key the admin menu can use: F1 to F12.
func ValidMenuKey(k string) bool {
	for i := 1; i <= 12; i++ {
		if k == fmt.Sprintf("F%d", i) {
			return true
		}
	}
	return false
}

// Menu is the key that opens the in-game admin menu, with the default filled in.
func (sv Server) Menu() string {
	if !ValidMenuKey(sv.MenuKey) {
		return DefaultMenuKey
	}
	return sv.MenuKey
}

// DefaultReportCommand is the chat command for player reports when a server has none set.
const DefaultReportCommand = "report"

var reportCommandRe = regexp.MustCompile(`^[a-z0-9_-]{2,20}$`)

// ValidReportCommand reports whether c can be the chat command for player reports: 2 to 20 of a-z, 0-9, _ and -, and
// not the resource's own /latchadmin.
func ValidReportCommand(c string) bool { return reportCommandRe.MatchString(c) && c != "latchadmin" }

// ReportCmd is the chat command for player reports, with the default filled in.
func (sv Server) ReportCmd() string {
	if !ValidReportCommand(sv.ReportCommand) {
		return DefaultReportCommand
	}
	return sv.ReportCommand
}

// DefaultEmptyWait is how many hours work waits for a server to empty when the server has no setting.
const DefaultEmptyWait = 2

// EmptyWaitHours is how long work waits for the server to empty, with the default filled in.
func (sv Server) EmptyWaitHours() int {
	if sv.EmptyWait <= 0 {
		return DefaultEmptyWait
	}
	return sv.EmptyWait
}

// Clone copies a server, including its slices and map, so it can't be changed through the store.
func (sv Server) Clone() Server {
	sv.Env = append([]EnvVar(nil), sv.Env...)
	if sv.Restarts != nil {
		rs := make([]Restart, len(sv.Restarts))
		for i, r := range sv.Restarts {
			rs[i] = Restart{At: r.At, Days: append([]int(nil), r.Days...)}
		}
		sv.Restarts = rs
	}
	if sv.RestartWarnings != nil {
		sv.RestartWarnings = append([]int{}, sv.RestartWarnings...)
	}
	if sv.ScriptPolicy != nil {
		m := make(map[string]string, len(sv.ScriptPolicy))
		for k, v := range sv.ScriptPolicy {
			m[k] = v
		}
		sv.ScriptPolicy = m
	}
	return sv
}

// UpdateServer changes one server.
func (s *Store) UpdateServer(id string, fn func(sv *Server) error) error {
	return s.Update(func(st *State) error {
		for i := range st.Servers {
			if st.Servers[i].ID == id {
				return fn(&st.Servers[i])
			}
		}
		return ErrNotFound
	})
}

var ErrNotFound = errors.New("not found")

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	At     time.Time         `json:"at"`
	User   string            `json:"user"`
	Action string            `json:"action"`
	Target string            `json:"target,omitempty"`
	Detail map[string]string `json:"detail,omitempty"`
}

// The activity log is two files, so that actions anyone can repeat quickly never push out the ones that show who
// changed what: audit.jsonl holds sign-ins and changes, audit-busy.jsonl console commands, failed sign-ins and the
// like. Together they take at most 70 MB: 5 files of 10 MB for the first (.1 to .4 are the older ones), 2 of 10 MB for
// the second. (Up to 77 MB when another program keeps them from being moved.)
const (
	auditKeep     = 4
	auditBusyKeep = 1
)

// auditBusy are the actions that go to audit-busy.jsonl: many in a short time, or set off without an account. What
// isn't listed goes to audit.jsonl.
var auditBusy = map[string]bool{
	"login.failed": true, "reauth.failed": true, "console.command": true,
	"server.announce": true, "server.start": true, "server.stop": true, "server.restart": true,
	"server.restartOnce": true, "server.restartOnceRemove": true, "server.skipRestart": true, "server.skipRestartOff": true,
	"server.restartSkipped": true, "server.waitApply": true, "server.waitCancel": true,
	"resource.start": true, "resource.stop": true, "resource.restart": true, "resource.ensure": true,
}

// busy reports whether an action goes to audit-busy.jsonl. Kicks, bans, whitelist and priority entries, notes and
// reports do: each server's own player log has them too, and a report comes from a player, not from a panel user.
func busy(action string) bool {
	if auditBusy[action] || action == "report" {
		return true
	}
	for _, p := range []string{"player.", "whitelist.", "priority.", "note.", "report."} {
		if strings.HasPrefix(action, p) {
			return true
		}
	}
	return false
}

// The longest texts an entry keeps, and the longest line. A console command (up to 1000 bytes) always fits whole,
// also with every character written out by tidy.
const (
	maxAuditText   = 200
	maxAuditDetail = 5000
	maxAuditLine   = 12 << 10
)

// blank are characters that look like nothing although Unicode counts them as visible.
const blank = "\u034f\u115f\u1160\u17b4\u17b5\u2800\u3164\uffa0"

func visible(r rune) bool {
	return unicode.IsGraphic(r) && !unicode.IsSpace(r) && !strings.ContainsRune(blank, r) && !unicode.Is(unicode.Variation_Selector, r)
}

// tidy makes a text safe to read in the log: nothing in it can hide the rest. Long runs of blanks become their count,
// characters that show nothing or reorder the text are written out, and a text that is cut ends with "…". The joiners
// and variation selectors emoji and some scripts need stay where they belong: one at a time, after a visible
// character, and a joiner also before one.
func tidy(s string, max int) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	afterVisible, afterSelector := false, false
	for len(s) > 0 && b.Len() <= max {
		rest := strings.TrimLeftFunc(s, unicode.IsSpace)
		if rest != s {
			run := s[:len(s)-len(rest)]
			if n := utf8.RuneCountInString(run); n > 8 {
				fmt.Fprintf(&b, " [%d spaces] ", n)
			} else {
				b.WriteString(strings.Repeat(" ", n))
			}
			s, afterVisible, afterSelector = rest, false, false
			continue
		}
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		next, _ := utf8.DecodeRuneInString(s)
		selector := afterVisible && unicode.Is(unicode.Variation_Selector, r)
		joiner := (r == '\u200c' || r == '\u200d') && (afterVisible || afterSelector) && s != "" && visible(next)
		if visible(r) || selector || joiner {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "\\u{%x}", r)
		}
		afterVisible, afterSelector = visible(r), selector
	}
	out := b.String()
	if len(out) <= max {
		return out
	}
	return strings.ToValidUTF8(out[:max], "") + "…"
}

// auditLine is an entry as it is written: with its texts tidied, and shortened further until the line fits.
func auditLine(e AuditEntry) []byte {
	for max := maxAuditDetail; ; max /= 2 {
		t := AuditEntry{At: e.At, User: tidy(e.User, maxAuditText), Action: e.Action, Target: tidy(e.Target, maxAuditText)}
		if e.Detail != nil && max > 16 {
			t.Detail = make(map[string]string, len(e.Detail))
			for k, v := range e.Detail {
				t.Detail[k] = tidy(v, max)
			}
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false) // it would make some characters six times as long
		_ = enc.Encode(t)
		if b.Len() <= maxAuditLine || t.Detail == nil {
			return bytes.TrimSpace(b.Bytes())
		}
	}
}

// Audit appends to the activity log. Failures are ignored (the action already happened).
func (s *Store) Audit(user, action, target string, detail map[string]string) {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	line := auditLine(AuditEntry{At: time.Now().UTC(), User: user, Action: action, Target: target, Detail: detail})
	if busy(action) {
		_ = logfile.Append(s.auditBusy, line, s.auditLimit, auditBusyKeep)
	} else {
		_ = logfile.Append(s.audit, line, s.auditLimit, auditKeep)
	}
}

// AuditTail returns the most recent entries, newest first: up to n of each file, so changes still show after a flood
// of commands or failed sign-ins.
func (s *Store) AuditTail(n int) []AuditEntry {
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	var out []AuditEntry
	for _, p := range []string{s.audit, s.auditBusy} {
		got := 0
		logfile.Back(p, func(line []byte) bool {
			var e AuditEntry
			if json.Unmarshal(line, &e) == nil {
				out = append(out, e)
				got++
			}
			return got < n
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// CanServer reports whether a user may see and act on a server.
// Outranks reports whether u holds every permission and all the server access of t, so u may change t (reset their
// password, unlink their game account) or act on t's game account (kick, warn, ban, freeze …). Two users with the
// same rights outrank each other.
func (u User) Outranks(t User) bool {
	for _, p := range t.Permissions {
		if !perms.Has(u.Permissions, p) {
			return false
		}
	}
	if t.AllServers || perms.Has(t.Permissions, perms.All) {
		return u.AllServers || perms.Has(u.Permissions, perms.All)
	}
	for _, id := range t.Servers {
		if !u.CanServer(id) {
			return false
		}
	}
	return true
}

func (u User) CanServer(id string) bool {
	if u.AllServers || perms.Has(u.Permissions, perms.All) {
		return true
	}
	for _, x := range u.Servers {
		if x == id {
			return true
		}
	}
	return false
}
