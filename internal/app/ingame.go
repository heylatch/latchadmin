package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/auth"
	"github.com/heylatch/latchadmin/internal/bridge"
	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// The in-game side of the latchadmin resource (bridge protocol v2). The resource
//   - long-polls for notices, commands (kick, warn, and tell: a chat line about a player's report) and the sync:
//     the menu key, who can join and the whitelist, bans, linked admins, the queue (on or off, slots, reserved slots,
//     how many may wait, the priority list), whether players can report and with which chat command, the presets and
//     the texts players see;
//   - reports what happens in the game: what it can do there, who is online, players joining and leaving, players
//     turned away, who waits in the queue, warnings a player confirmed and what admins and scripts did;
//   - calls the panel for what admins do in the in-game menu (moderation, the lists, reports, notes), for what server
//     scripts ask through its exports, to link a game account, and for a player's own report.
//
// Players online, the queue and the resource's capabilities are kept in memory only.

// Command is something the resource does in the game.
type Command struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // kick | warn | tell
	AccountID string `json:"accountId"`
	// Reason is the text the player sees: for a kick the whole message (kick or ban text), for a warning the reason.
	Reason string `json:"reason,omitempty"`
	// Text is the chat line of a tell.
	Text   string `json:"text,omitempty"`
	WarnID string `json:"warnId,omitempty"`
	By     string `json:"by,omitempty"`
	// Source is where the action came from: "panel", "game" (the in-game menu) or "script" (a server script through
	// the resource's exports); empty for a warning given earlier and shown when the player joins. The resource
	// raises its own scripting event only for "panel": the others raised theirs when they asked.
	Source string `json:"source,omitempty"`
	// Why is a kick's bare reason (Reason is the whole text the player sees).
	Why string `json:"why,omitempty"`
	// Ban is set on the kick that carries out a ban.
	Ban *CommandBan `json:"ban,omitempty"`
	// ReportID and Event ("claimed" or "closed") say which report a tell is about.
	ReportID string `json:"reportId,omitempty"`
	Event    string `json:"event,omitempty"`
}

// CommandBan is the ban a kick carries out. Until is RFC 3339, "" for a permanent ban. Auto: the server's warning rule
// made it.
type CommandBan struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
	Hours  int    `json:"hours"`
	Until  string `json:"until"`
	Auto   bool   `json:"auto,omitempty"`
}

type queuedCommand struct {
	c  Command
	at time.Time
}

// OnlinePlayer is a player on a running server, as its resource last reported.
type OnlinePlayer struct {
	players.Player
	Since time.Time `json:"since"`
	// joined: their join was handled (session counted, logged, waiting warnings sent). A player first seen in a
	// snapshot hasn't had that yet; after a panel restart no join follows for them, and that's fine.
	joined bool
}

// OnlineView is an online player with their identifiers and how far each is trusted.
type OnlineView struct {
	OnlinePlayer
	Idents []players.Ident `json:"idents"`
}

// OnlineViews returns the players on a server with their identifiers, by name.
func (a *App) OnlineViews(id string) []OnlineView {
	list := a.Online(id)
	out := make([]OnlineView, 0, len(list))
	_ = a.Players.Read(id, func(b *players.Book) {
		for _, p := range list {
			out = append(out, OnlineView{OnlinePlayer: p, Idents: b.IdentsOf(p.AccountID)})
		}
	})
	if len(out) < len(list) {
		out = out[:0]
		for _, p := range list {
			out = append(out, OnlineView{OnlinePlayer: p, Idents: []players.Ident{}})
		}
	}
	return out
}

type serverGame struct {
	online  map[string]*OnlinePlayer
	caps    map[string]bool
	game    string
	version string
	cmds    []queuedCommand
	// waiting are the first players in the connection queue, waitingTotal how many there are.
	waiting      []QueueEntry
	waitingTotal int
}

type linkCode struct {
	userID  string
	expires time.Time
}

// gameHub keeps the in-game state of every server.
type gameHub struct {
	mu      sync.Mutex
	servers map[string]*serverGame
	codes   map[string]linkCode
	// stopped: servers whose game stopped; their resource's late reports are ignored until the next start.
	stopped map[string]bool
	// calls limits in-game calls per server; linkFails limits link tries per server, linkFailsAcc per game account
	// (a right code gives its try back).
	calls        *auth.Limiter
	linkFails    *auth.Limiter
	linkFailsAcc *auth.Limiter
	// requests limits new whitelist requests per server; capped remembers when the cap was last logged.
	requests *auth.Limiter
	capped   map[string]time.Time
	// reports limits new player reports per server; evaded is when each account's last ban evasion message went out.
	reports *auth.Limiter
	evaded  map[string]time.Time
	// slots is what server.json said about each server's slots when it last started (0 = nothing usable).
	slots map[string]int
}

// Limits on linking and on whitelist requests.
const (
	linkTriesPerServer  = 30
	linkTriesPerAccount = 5
	linkTriesWindow     = 10 * time.Minute
	newRequestsPerMin   = 10
)

func (h *gameHub) init() {
	if h.servers == nil {
		h.servers = map[string]*serverGame{}
		h.codes = map[string]linkCode{}
		h.stopped = map[string]bool{}
		h.capped = map[string]time.Time{}
		h.calls = auth.NewLimiter(20, time.Second)
		h.linkFails = auth.NewLimiter(linkTriesPerServer, linkTriesWindow)
		h.linkFailsAcc = auth.NewLimiter(linkTriesPerAccount, linkTriesWindow)
		h.requests = auth.NewLimiter(newRequestsPerMin, time.Minute)
		h.reports = auth.NewLimiter(newReportsPerServer, newReportsWindow)
		h.evaded = map[string]time.Time{}
		h.slots = map[string]int{}
	}
}

// starting forgets that a server's game stopped: its resource is listened to again.
func (h *gameHub) starting(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.init()
	delete(h.stopped, id)
}

func (h *gameHub) isStopped(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.stopped[id]
}

// server returns a server's state, made on first use. Called with h.mu held.
func (h *gameHub) server(id string) *serverGame {
	h.init()
	g := h.servers[id]
	if g == nil {
		g = &serverGame{online: map[string]*OnlinePlayer{}}
		h.servers[id] = g
	}
	return g
}

func (h *gameHub) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.servers, id)
	delete(h.stopped, id)
	delete(h.capped, id)
	delete(h.slots, id)
}

func (h *gameHub) pushCommand(id string, c Command) {
	h.mu.Lock()
	defer h.mu.Unlock()
	g := h.server(id)
	g.cmds = append(g.cmds, queuedCommand{c: c, at: time.Now()})
	if len(g.cmds) > 50 {
		g.cmds = g.cmds[len(g.cmds)-50:]
	}
}

// takeCommands returns the queued commands younger than two minutes.
func (h *gameHub) takeCommands(id string) []Command {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []Command{}
	g := h.servers[id]
	if g == nil {
		return out
	}
	for _, q := range g.cmds {
		if time.Since(q.at) < 2*time.Minute {
			out = append(out, q.c)
		}
	}
	g.cmds = nil
	return out
}

// Online returns the players on a server, by name.
func (a *App) Online(id string) []OnlinePlayer {
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	out := []OnlinePlayer{}
	if g := a.game.servers[id]; g != nil {
		for _, p := range g.online {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// OnlinePlayerOf returns one player on a server.
func (a *App) OnlinePlayerOf(id, accountID string) (OnlinePlayer, bool) {
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	if g := a.game.servers[id]; g != nil {
		if p := g.online[accountID]; p != nil {
			return *p, true
		}
	}
	return OnlinePlayer{}, false
}

// OnlineCount is how many players the server's resource reports.
func (a *App) OnlineCount(id string) int {
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	if g := a.game.servers[id]; g != nil {
		return len(g.online)
	}
	return 0
}

// GameInfo is what the server's resource said about itself: the game, its version and what works there. Caps is nil
// until the resource has said hello (an older resource never does).
type GameInfo struct {
	Game    string          `json:"game,omitempty"`
	Version string          `json:"version,omitempty"`
	Caps    map[string]bool `json:"caps"`
}

// GameInfoOf returns what a server's resource reported about itself since the server started.
func (a *App) GameInfoOf(id string) GameInfo {
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	g := a.game.servers[id]
	if g == nil || g.caps == nil {
		return GameInfo{}
	}
	caps := make(map[string]bool, len(g.caps))
	for k, v := range g.caps {
		caps[k] = v
	}
	return GameInfo{Game: g.game, Version: g.version, Caps: caps}
}

// gameStopped clears what's kept in memory for a server that stopped: its players' time is counted and they're no
// longer online.
func (a *App) gameStopped(id string) {
	// A new run may already have claimed the start (and cleared the mark) by the time this runs: then its resource is
	// listened to.
	next := a.Proc(id).Status().State
	a.game.mu.Lock()
	a.game.init()
	if next != supervisor.Starting && next != supervisor.Running {
		a.game.stopped[id] = true
	}
	g := a.game.servers[id]
	var left []OnlinePlayer
	if g != nil {
		for _, p := range g.online {
			left = append(left, *p)
		}
		delete(a.game.servers, id)
	}
	a.game.mu.Unlock()
	if len(left) == 0 || a.Players == nil {
		return
	}
	now := time.Now().UTC()
	a.Players.Touch(id, func(b *players.Book) {
		for _, p := range left {
			b.AddPlaytime(p.AccountID, now.Sub(p.Since), now)
		}
	})
}

// ---------- the bridge's key ----------

// ErrUnknownKey answers a bridge whose key belongs to no server.
var ErrUnknownKey = errors.New("unknown key")

// bridgeServer finds the server a bridge key belongs to. A server with the resource turned off answers
// ErrNoticesOff: its resource stops asking until the next start (which removes it).
func (a *App) bridgeServer(key string) (store.Server, error) {
	var found store.Server
	ok := false
	for _, sv := range a.Store.Servers() {
		if sv.BridgeKey == "" {
			continue
		}
		if want := secret.MustOpen(sv.BridgeKey); want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(key)) == 1 {
			found, ok = sv, true
		}
	}
	if !ok {
		return store.Server{}, ErrUnknownKey
	}
	if found.NoticesOff {
		a.notices.setArmed(found.ID, false)
		return found, ErrNoticesOff
	}
	return found, nil
}

func (a *App) markSeen(id string) {
	a.notices.mu.Lock()
	defer a.notices.mu.Unlock()
	if a.notices.seen == nil {
		a.notices.seen = map[string]time.Time{}
	}
	a.notices.seen[id] = time.Now()
}

// nudge wakes a server's waiting poll, so a change reaches the game at once.
func (a *App) nudge(id string) {
	a.notices.mu.Lock()
	defer a.notices.mu.Unlock()
	select {
	case a.notices.wakeChan(id) <- struct{}{}:
	default:
	}
}

// ---------- sync ----------

// Sync is what the resource needs to decide on its own: who may join, who is an admin, and the texts to show.
type Sync struct {
	Rev       string            `json:"rev"`
	MenuKey   string            `json:"menuKey"`
	Whitelist SyncWhitelist     `json:"whitelist"`
	Bans      []SyncBan         `json:"bans"`
	Admins    []SyncAdmin       `json:"admins"`
	Queue     SyncQueue         `json:"queue"`
	Reports   SyncReports       `json:"reports"`
	Presets   []store.Preset    `json:"presets"`
	Texts     map[string]string `json:"texts"`
}

// SyncReports is whether players can report, and with which chat command (without the slash).
type SyncReports struct {
	On      bool   `json:"on"`
	Command string `json:"command"`
}

// SyncWhitelist is the whitelist as the game needs it. With AdminsOnly the list is off too: IDs is empty, and only
// the linked admins get in.
type SyncWhitelist struct {
	On         bool     `json:"on"`
	AdminsOnly bool     `json:"adminsOnly"`
	IDs        []string `json:"ids"`
}

// SyncBan is an active ban. Until is RFC 3339, "" for a permanent ban. The resource turns a player away when any
// non-empty identifier matches the same kind on a ban.
type SyncBan struct {
	ID         string `json:"id"`
	AccountID  string `json:"accountId"`
	SteamID    string `json:"steamId"`
	DiscordID  string `json:"discordId"`
	HardwareID string `json:"hardwareId"`
	Reason     string `json:"reason"`
	Until      string `json:"until"`
	// Exempt are the game accounts this ban may only reach by accountId: panel users with access to the server whom
	// the ban's author doesn't outrank. Anyone can report someone else's Steam, Discord or hardware ID, so a ban
	// must not lock out such a user through one.
	Exempt []string `json:"exempt"`
}

// SyncAdmin is a linked panel user with in-game rights on this server. Protected lists the game accounts of panel
// users this admin doesn't outrank: the menu won't freeze, bring, go to, heal or revive them (kick, warn and ban are
// checked by the panel itself).
type SyncAdmin struct {
	AccountID string   `json:"accountId"`
	User      string   `json:"user"`
	Perms     []string `json:"perms"`
	Protected []string `json:"protected"`
}

// BuildSync builds a server's sync. Its rev is a short hash of everything else, so any change shows.
func (a *App) BuildSync(sv store.Server, now time.Time) (Sync, error) {
	s := Sync{MenuKey: sv.Menu(), Bans: []SyncBan{}, Admins: []SyncAdmin{}, Texts: textsFor(sv.NoticeLang),
		Queue: a.syncQueue(sv), Reports: SyncReports{On: sv.Reports, Command: sv.ReportCmd()}, Presets: a.Presets()}
	err := a.Players.Read(sv.ID, func(b *players.Book) {
		mode := b.Whitelist.Mode()
		s.Whitelist = SyncWhitelist{On: mode != players.JoinEveryone, AdminsOnly: mode == players.JoinAdmins, IDs: []string{}}
		if mode != players.JoinAdmins {
			s.Whitelist.IDs = b.WhitelistIDs()
		}
		s.Queue.Priority = b.PriorityIDs()
		for _, x := range b.ActiveBans(now) {
			sb := SyncBan{ID: x.ID, AccountID: x.AccountID, SteamID: x.SteamID, DiscordID: x.DiscordID, HardwareID: x.HardwareID, Reason: x.Reason, Exempt: []string{}}
			if !x.Until.IsZero() {
				sb.Until = x.Until.UTC().Format(time.RFC3339)
			}
			s.Bans = append(s.Bans, sb)
		}
	})
	if err != nil {
		return Sync{}, err
	}
	s.Admins = a.admins(sv.ID)
	a.exemptFromBans(sv.ID, s.Bans)
	raw, err := json.Marshal(s)
	if err != nil {
		return Sync{}, err
	}
	sum := sha256.Sum256(raw)
	s.Rev = hex.EncodeToString(sum[:6])
	return s, nil
}

// exemptFromBans fills each ban's Exempt: the game accounts of users with access to the server whom the ban's
// author doesn't outrank. A ban whose author is gone exempts every such account.
func (a *App) exemptFromBans(id string, bans []SyncBan) {
	if len(bans) == 0 {
		return
	}
	var users []store.User
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if u.GameAccountID != "" && u.CanServer(id) {
				users = append(users, u)
			}
		}
	})
	if len(users) == 0 {
		return
	}
	authors := map[string]string{}
	_ = a.Players.Read(id, func(b *players.Book) {
		for _, x := range b.Bans {
			authors[x.ID] = x.By
		}
	})
	for i := range bans {
		author, found := store.User{}, false
		a.Store.Read(func(st *store.State) {
			for _, u := range st.Users {
				if u.Username == authors[bans[i].ID] {
					author, found = u, true
				}
			}
		})
		for _, u := range users {
			if !found || u.ID == author.ID || !author.Outranks(u) {
				bans[i].Exempt = append(bans[i].Exempt, u.GameAccountID)
			}
		}
		slices.Sort(bans[i].Exempt)
	}
}

// admins lists the linked users with in-game rights on a server, by account.
func (a *App) admins(id string) []SyncAdmin {
	out := []SyncAdmin{}
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if u.GameAccountID == "" || !u.CanServer(id) {
				continue
			}
			p := perms.InGameOf(u.Permissions)
			if len(p) == 0 {
				continue
			}
			ad := SyncAdmin{AccountID: u.GameAccountID, User: u.Username, Perms: p, Protected: []string{}}
			for _, t := range st.Users {
				if t.GameAccountID != "" && t.ID != u.ID && t.CanServer(id) && !u.Outranks(t) {
					ad.Protected = append(ad.Protected, t.GameAccountID)
				}
			}
			sort.Strings(ad.Protected)
			out = append(out, ad)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].AccountID < out[j].AccountID })
	return out
}

// JoinAdminUsers returns the panel users who get into a server whoever else may join: linked, and with in-game rights
// on it.
func (a *App) JoinAdminUsers(id string) []string {
	out := []string{}
	for _, ad := range a.admins(id) {
		out = append(out, ad.User)
	}
	sort.Strings(out)
	return out
}

// adminOf returns the linked user of a game account, when that user has in-game rights on the server.
func (a *App) adminOf(id, accountID string) (store.User, bool) {
	var found store.User
	ok := false
	if accountID == "" {
		return found, false
	}
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if u.GameAccountID == accountID && u.CanServer(id) && len(perms.InGameOf(u.Permissions)) > 0 {
				found, ok = u, true
			}
		}
	})
	return found, ok
}

// ---------- poll ----------

// PollResult answers a v2 poll. Sync is set only when the resource's rev is out of date.
type PollResult struct {
	Notices  []bridge.Notice `json:"notices"`
	Commands []Command       `json:"commands"`
	Sync     *Sync           `json:"sync,omitempty"`
}

// pollCheck is how often a waiting poll looks for a changed sync that nothing announced (a ban running out, a
// user's permissions changed).
var pollCheck = 3 * time.Second

// pollWait is how long a poll is held open when nothing changes.
var pollWait = 25 * time.Second

// BridgePollV2 answers the resource's v2 poll. It returns at once when the sync differs from rev or notices or
// commands are waiting, and otherwise waits up to 25 seconds for one of them.
func (a *App) BridgePollV2(ctx context.Context, key, rev string) (PollResult, error) {
	sv, err := a.bridgeServer(key)
	if err != nil {
		return PollResult{}, err
	}
	id := sv.ID
	a.markSeen(id)
	defer a.markSeen(id)
	a.notices.mu.Lock()
	wake := a.notices.wakeChan(id)
	a.notices.mu.Unlock()
	deadline := time.NewTimer(pollWait)
	defer deadline.Stop()
	tick := time.NewTicker(pollCheck)
	defer tick.Stop()
	last := false
	for {
		// Checked before anything queued is taken: a resource that's off gets nothing, and the queue stays.
		cur, ok := a.Store.Server(id)
		if !ok {
			return PollResult{}, ErrUnknownKey
		}
		if cur.NoticesOff {
			a.notices.setArmed(id, false)
			return PollResult{}, ErrNoticesOff
		}
		res := PollResult{Notices: a.notices.take(id), Commands: a.game.takeCommands(id)}
		if res.Notices == nil {
			res.Notices = []bridge.Notice{}
		}
		if s, err := a.BuildSync(cur, time.Now()); err == nil && s.Rev != rev {
			res.Sync = &s
		}
		if last || res.Sync != nil || len(res.Notices) > 0 || len(res.Commands) > 0 {
			return res, nil
		}
		select {
		case <-wake:
		case <-tick.C:
		case <-deadline.C:
			last = true
		case <-ctx.Done():
			return PollResult{}, ctx.Err()
		}
	}
}

// ---------- report ----------

// Ref names a player in an action event, or as an actor the script that did it (Script, its label).
type Ref struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Script    string `json:"script"`
}

// Event is one thing the resource reports. Which fields are set depends on Type.
type Event struct {
	Type string `json:"type"`
	// hello
	Game    string          `json:"game"`
	Version string          `json:"version"`
	Caps    map[string]bool `json:"caps"`
	// players
	Players []players.Player `json:"players"`
	// join, leave, rejected
	players.Player
	Why       string `json:"why"`
	BanID     string `json:"banId"`
	MatchedBy string `json:"matchedBy"`
	// action
	Actor  *Ref   `json:"actor"`
	Action string `json:"action"`
	Target *Ref   `json:"target"`
	Detail string `json:"detail"`
	// warnSeen
	WarnID string `json:"warnId"`
	// queue
	Waiting []json.RawMessage `json:"waiting"`
	Total   int               `json:"total"`
}

// gameActions are the actions the resource may log on its own (the rest goes through calls).
var gameActions = map[string]bool{
	"noclip.on": true, "noclip.off": true, "godmode.on": true, "godmode.off": true, "invisible.on": true, "invisible.off": true,
	"heal": true, "revive": true, "freeze": true, "unfreeze": true, "goto": true, "bring": true, "waypoint": true,
	"weather": true, "time": true, "season": true, "teleport": true,
}

var capRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,31}$`)

// MaxReportEvents is the most events one report may carry.
const MaxReportEvents = 500

// BridgeReport takes the resource's events. Malformed events are skipped, and so is everything a server reports after
// its game stopped (a late report must not bring back its online list).
func (a *App) BridgeReport(key string, events []json.RawMessage) error {
	sv, err := a.bridgeServer(key)
	if err != nil {
		return err
	}
	if a.game.isStopped(sv.ID) {
		return nil
	}
	a.markSeen(sv.ID)
	if len(events) > MaxReportEvents {
		events = events[:MaxReportEvents]
	}
	for _, raw := range events {
		var e Event
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		a.reportEvent(sv, e, time.Now().UTC())
	}
	return nil
}

// cleanPlayer checks a reported player: a valid account id, and short clean text.
func cleanPlayer(p players.Player) (players.Player, bool) {
	id, ok := players.AccountID(p.AccountID)
	if !ok {
		return p, false
	}
	return players.Player{AccountID: id, Name: players.Text(p.Name, players.MaxName), DiscordName: players.Text(p.DiscordName, players.MaxName), IDs: p.IDs.Clean()}, true
}

func (a *App) reportEvent(sv store.Server, e Event, now time.Time) {
	id := sv.ID
	switch e.Type {
	case "hello":
		if a.game.isStopped(id) {
			return
		}
		caps := map[string]bool{}
		for k, v := range e.Caps {
			if capRe.MatchString(k) && len(caps) < 40 {
				caps[k] = v
			}
		}
		a.game.mu.Lock()
		g := a.game.server(id)
		g.caps, g.game, g.version = caps, players.Text(e.Game, 32), players.Text(e.Version, 32)
		// A resource that started again has an empty queue; one the panel lost sight of reports it again after this.
		g.waiting, g.waitingTotal = nil, 0
		a.game.mu.Unlock()
	case "players":
		list := e.Players
		if len(list) > 2000 {
			list = list[:2000]
		}
		snap := map[string]players.Player{}
		for _, p := range list {
			if p, ok := cleanPlayer(p); ok {
				snap[p.AccountID] = p
			}
		}
		var added, changed []players.Player
		var gone []OnlinePlayer
		a.game.mu.Lock()
		if a.game.stopped[id] {
			a.game.mu.Unlock()
			return
		}
		g := a.game.server(id)
		for acc, p := range g.online {
			if _, ok := snap[acc]; !ok {
				gone = append(gone, *p)
				delete(g.online, acc)
			}
		}
		for acc, p := range snap {
			if cur := g.online[acc]; cur != nil {
				if cur.IDs != p.IDs {
					changed = append(changed, p)
				}
				cur.Player = p
			} else {
				g.online[acc] = &OnlinePlayer{Player: p, Since: now}
				added = append(added, p)
			}
		}
		a.game.mu.Unlock()
		if len(added) > 0 || len(gone) > 0 || len(changed) > 0 {
			a.Players.Touch(id, func(b *players.Book) {
				for _, p := range append(added, changed...) {
					b.See(p, false, now)
				}
				for _, p := range gone {
					b.AddPlaytime(p.AccountID, now.Sub(p.Since), now)
				}
			})
		}
	case "join":
		p, ok := cleanPlayer(e.Player)
		if !ok {
			return
		}
		a.game.mu.Lock()
		if a.game.stopped[id] {
			a.game.mu.Unlock()
			return
		}
		g := a.game.server(id)
		cur := g.online[p.AccountID]
		handled := cur != nil && cur.joined
		if cur == nil {
			g.online[p.AccountID] = &OnlinePlayer{Player: p, Since: now, joined: true}
		} else {
			cur.Player, cur.joined = p, true
		}
		a.game.mu.Unlock()
		if handled {
			return // the resource said it twice
		}
		// A snapshot may have listed them a moment before their join arrived: the join still counts once.
		var unseen []players.Warning
		a.Players.Touch(id, func(b *players.Book) {
			b.See(p, true, now)
			unseen = b.Unseen(p.AccountID)
		})
		a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "join"})
		// Warnings given while the player was away are shown now.
		for _, w := range unseen {
			a.game.pushCommand(id, Command{ID: newNoticeID(), Type: "warn", AccountID: w.AccountID, WarnID: w.ID, Reason: w.Reason, By: w.By})
		}
		if len(unseen) > 0 {
			a.nudge(id)
		}
	case "leave":
		p, ok := cleanPlayer(e.Player)
		if !ok {
			return
		}
		a.game.mu.Lock()
		g := a.game.server(id)
		cur := g.online[p.AccountID]
		delete(g.online, p.AccountID)
		a.game.mu.Unlock()
		if cur == nil {
			return
		}
		if p.Name == "" {
			p.Name = cur.Name
		}
		a.Players.Touch(id, func(b *players.Book) {
			b.See(p, false, now)
			b.AddPlaytime(p.AccountID, now.Sub(cur.Since), now)
		})
		a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "leave"})
	case "rejected":
		p, ok := cleanPlayer(e.Player)
		if !ok {
			return
		}
		switch e.Why {
		case "whitelist":
			a.whitelistRequest(sv, p, now)
			a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "rejected", Detail: "whitelist"})
		case "adminsOnly":
			// No request: while only admins may join there's nothing to approve.
			a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "rejected", Detail: "adminsOnly"})
		case "ban":
			switch e.MatchedBy {
			case "steamId", "discordId", "hardwareId":
				// Someone with a banned player's other identifier on a different account: shown to admins, not banned.
				detail := "matched " + e.MatchedBy + " of ban " + players.Text(e.BanID, 20)
				a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "ban.evade", Detail: detail})
				a.notifyEvade(sv, p, e.BanID, e.MatchedBy)
			default:
				a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "rejected", Detail: "ban"})
			}
		case "starting":
			a.Players.Log(id, players.LogEntry{At: now, Source: players.SourceGame, Actor: p.Name, ActorID: p.AccountID, Action: "rejected", Detail: "starting"})
		}
	case "action":
		if !gameActions[e.Action] || e.Actor == nil {
			return
		}
		if e.Actor.Script != "" {
			a.logScriptAction(id, e, now)
			return
		}
		actorID, ok := players.AccountID(e.Actor.AccountID)
		if !ok {
			return
		}
		le := players.LogEntry{At: now, Source: players.SourceGame, Actor: players.Text(e.Actor.Name, players.MaxName), ActorID: actorID, Action: e.Action, Detail: players.Text(e.Detail, 200)}
		if u, ok := a.adminOf(id, actorID); ok {
			le.Actor = u.Username
		} else {
			le.Unverified = true
		}
		if e.Target != nil {
			if tid, ok := players.AccountID(e.Target.AccountID); ok {
				le.TargetID = tid
			}
			le.Target = players.Text(e.Target.Name, players.MaxName)
		}
		a.Players.Log(id, le)
	case "queue":
		waiting, total := cleanQueue(e.Waiting, e.Total, now)
		a.game.mu.Lock()
		defer a.game.mu.Unlock()
		if a.game.stopped[id] {
			return
		}
		g := a.game.server(id)
		g.waiting, g.waitingTotal = waiting, total
	case "warnSeen":
		acc, ok := players.AccountID(e.AccountID)
		if !ok {
			return
		}
		_ = a.Players.Update(id, func(b *players.Book) error { b.SeeWarning(e.WarnID, acc, now); return nil })
	}
}

// logScriptAction logs a game action a server script made through the resource's exports (godmode, teleports,
// weather): the actor is "script <label>".
func (a *App) logScriptAction(id string, e Event, now time.Time) {
	if !ValidScriptLabel(e.Actor.Script) {
		return
	}
	le := players.LogEntry{At: now, Source: players.SourceScript, Actor: ScriptActor(e.Actor.Script).User, Action: e.Action, Detail: players.Text(e.Detail, 200)}
	if e.Target != nil {
		if tid, ok := players.AccountID(e.Target.AccountID); ok {
			le.TargetID = tid
		}
		le.Target = players.Text(e.Target.Name, players.MaxName)
	}
	a.Players.Log(id, le)
}

// whitelistRequest records a player the whitelist turned away. Another try of a known request only counts the try
// (written with the next delayed save); new requests are capped per server and minute, so a flood of made-up
// accounts can't push out the real ones.
func (a *App) whitelistRequest(sv store.Server, p players.Player, now time.Time) {
	id := sv.ID
	known := false
	a.Players.Touch(id, func(b *players.Book) {
		known = b.Whitelisted(p.AccountID) || b.BumpRequest(p, now)
	})
	if known {
		return
	}
	a.game.mu.Lock()
	a.game.init()
	limit := a.game.requests
	a.game.mu.Unlock()
	if ok, _ := limit.Take(id); !ok {
		a.game.mu.Lock()
		quiet := now.Sub(a.game.capped[id]) < time.Minute
		if !quiet {
			a.game.capped[id] = now
		}
		a.game.mu.Unlock()
		if !quiet {
			a.Proc(id).Panelf("More than %d new whitelist requests in a minute: the rest of this minute's are dropped (the players can try again).", newRequestsPerMin)
		}
		return
	}
	_ = a.Players.Update(id, func(b *players.Book) error { b.AddRequest(p, now); return nil })
}

// ---------- admin link ----------

const linkAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// LinkCodeTTL is how long a link code works.
const LinkCodeTTL = 10 * time.Minute

// NewGameLinkCode makes a one-time code a user types in game (/latchadmin link CODE) to link their game account. A
// user has one code at a time.
func (a *App) NewGameLinkCode(userID string) (string, time.Time) {
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	a.game.init()
	now := time.Now()
	for c, l := range a.game.codes {
		if l.userID == userID || now.After(l.expires) {
			delete(a.game.codes, c)
		}
	}
	for {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		code := make([]byte, 6)
		for i := range b {
			code[i] = linkAlphabet[int(b[i])%len(linkAlphabet)]
		}
		if _, taken := a.game.codes[string(code)]; !taken {
			exp := now.Add(LinkCodeTTL).UTC()
			a.game.codes[string(code)] = linkCode{userID: userID, expires: exp}
			return string(code), exp
		}
	}
}

// takeLinkCode uses a code up and returns its user.
func (a *App) takeLinkCode(code string) (string, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	a.game.mu.Lock()
	defer a.game.mu.Unlock()
	a.game.init()
	l, ok := a.game.codes[code]
	if !ok {
		return "", false
	}
	delete(a.game.codes, code)
	if time.Now().After(l.expires) {
		return "", false
	}
	return l.userID, true
}

// LinkGame links a game account to a user, taking it from any other user first (one account, one user).
func (a *App) LinkGame(userID, accountID, name string) (store.User, error) {
	accountID, ok := players.AccountID(accountID)
	if !ok {
		return store.User{}, errors.New("that isn't a game account id")
	}
	var out store.User
	err := a.Store.Update(func(st *store.State) error {
		i := slices.IndexFunc(st.Users, func(u store.User) bool { return u.ID == userID })
		if i < 0 {
			return store.ErrNotFound
		}
		for j := range st.Users {
			if st.Users[j].GameAccountID == accountID && j != i {
				st.Users[j].GameAccountID, st.Users[j].GameName, st.Users[j].GameLinkedAt = "", "", time.Time{}
			}
		}
		u := &st.Users[i]
		u.GameAccountID, u.GameName, u.GameLinkedAt = accountID, players.Text(name, players.MaxName), time.Now().UTC()
		out = *u
		return nil
	})
	if err == nil {
		a.nudgeAll()
	}
	return out, err
}

// UnlinkGame removes a user's game account link. It reports the account that was linked ("" when none).
func (a *App) UnlinkGame(userID string) (string, error) {
	was := ""
	err := a.Store.Update(func(st *store.State) error {
		for i := range st.Users {
			if st.Users[i].ID == userID {
				u := &st.Users[i]
				was = u.GameAccountID
				u.GameAccountID, u.GameName, u.GameLinkedAt = "", "", time.Time{}
				return nil
			}
		}
		return store.ErrNotFound
	})
	if err == nil && was != "" {
		a.nudgeAll()
	}
	return was, err
}

// nudgeAll wakes every server's poll (a user's link or rights changed, which can touch every server).
func (a *App) nudgeAll() {
	for _, sv := range a.Store.Servers() {
		a.nudge(sv.ID)
	}
}
