package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/buildinfo"
	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// Waiting for an empty server: game updates, Latch script updates and daily restarts can wait until no one is
// playing, up to a deadline; then they go ahead with a restart and the usual restart warnings. Empty means two
// player counts of 0 in a row from the quiet "status" the panel already sends about once a minute (collect.go). A
// count that couldn't be read breaks the row, so a server whose count is unknown is never taken for empty.

// playerSample is one player count read from a running server.
type playerSample struct {
	At time.Time
	N  int
	OK bool // false when the server didn't answer with a count
}

const (
	// Two counts are in a row when they are sampleMin to sampleMax apart (counts are read once a minute) and the
	// newer one is at most sampleMax old.
	sampleMin = 30 * time.Second
	sampleMax = 3 * time.Minute
	// A downloaded panel update waits at most selfEmptyMax for empty servers, an urgent one selfEmptyUrgent.
	selfEmptyMax    = 6 * time.Hour
	selfEmptyUrgent = time.Hour
	// gameRetry keeps a failing automatic game update from being tried again right away.
	gameRetry = 30 * time.Minute
)

// isEmpty reports whether samples (oldest first) show an empty server: the last two read 0 players, were taken
// in a row during the current run (after started), and the newer one is recent.
func isEmpty(samples []playerSample, started, now time.Time) bool {
	if len(samples) < 2 {
		return false
	}
	a, b := samples[len(samples)-2], samples[len(samples)-1]
	if !a.OK || !b.OK || a.N != 0 || b.N != 0 || !a.At.After(started) {
		return false
	}
	gap := b.At.Sub(a.At)
	return gap >= sampleMin && gap <= sampleMax && now.Sub(b.At) <= sampleMax
}

// What happens to work waiting for a server to empty.
const (
	waitKeep     = ""         // keep waiting
	waitEmpty    = "empty"    // the server is empty: go ahead
	waitStopped  = "stopped"  // the server isn't running: go ahead without a restart
	waitDeadline = "deadline" // waited long enough: restart anyway (players were warned)
	waitNow      = "now"      // someone pressed Apply now
)

// decideWait decides what happens to work waiting for a server to empty, from the server's status, its recent
// player counts and the wait's deadline.
func decideWait(st supervisor.Status, samples []playerSample, deadline, now time.Time) string {
	switch st.State {
	case supervisor.Stopped:
		return waitStopped
	case supervisor.Crashed:
		if st.NextStart.IsZero() {
			return waitStopped
		}
		return waitKeep // a crash restart is coming
	case supervisor.Running:
	default:
		return waitKeep // starting, stopping or updating: decide once it settles
	}
	if isEmpty(samples, st.StartedAt, now) {
		return waitEmpty
	}
	if !now.Before(deadline) {
		return waitDeadline
	}
	return waitKeep
}

// selfEmptyDeadline is when a downloaded panel update stops waiting for empty servers.
func selfEmptyDeadline(ready time.Time, urgent bool) time.Time {
	if urgent {
		return ready.Add(selfEmptyUrgent)
	}
	return ready.Add(selfEmptyMax)
}

// selfUpdateNow decides whether a downloaded panel update installs now. up is how many servers are up, busy how
// many of them aren't known to be empty, not counting one at its scheduled restart (atRestart), whose players
// leave anyway. With whenEmpty the update installs once busy is 0, until its deadline. After that, and without
// whenEmpty, it installs as it always has: when no server is up or at a scheduled restart.
func selfUpdateNow(whenEmpty, urgent bool, ready, now time.Time, up, busy int, atRestart bool) bool {
	if whenEmpty && now.Before(selfEmptyDeadline(ready, urgent)) {
		return busy == 0
	}
	return atRestart || up == 0
}

// EmptyWait is work waiting for a server to empty.
type EmptyWait struct {
	Since    time.Time `json:"since"`
	Deadline time.Time `json:"deadline"`          // then it restarts anyway, after the usual warnings
	Restart  time.Time `json:"restart,omitzero"`  // the daily restart that waits
	Game     string    `json:"game,omitempty"`    // the game version to install
	Scripts  []string  `json:"scripts,omitempty"` // Latch scripts installed, waiting to be reloaded
	// started is the server run the wait belongs to: once the server restarts, a waiting restart and script
	// reloads are done.
	started   time.Time
	resources []string // resource names of Scripts, for "restart <name>"
}

func (w *EmptyWait) idle() bool { return w.Restart.IsZero() && w.Game == "" && len(w.Scripts) == 0 }

func (w *EmptyWait) clone() *EmptyWait {
	c := *w
	c.Scripts = slices.Clone(w.Scripts)
	c.resources = slices.Clone(w.resources)
	return &c
}

type waitHub struct {
	mu        sync.Mutex
	samples   map[string][]playerSample
	waits     map[string]*EmptyWait
	gameTried map[string]time.Time
	dismissed map[string]string // game version whose wait someone cancelled; it isn't waited for again
	// failed is the game version whose last update failed. It isn't waited for again, so an update that keeps
	// failing doesn't restart a busy server (or download again) over and over; a click on Update, a daily restart
	// and a newer version still try.
	failed map[string]string
}

// addSample keeps a server's last few player counts.
func (h *waitHub) addSample(id string, s playerSample) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.samples == nil {
		h.samples = map[string][]playerSample{}
	}
	list := append(h.samples[id], s)
	if len(list) > 3 {
		list = list[len(list)-3:]
	}
	h.samples[id] = list
}

// empty reports whether the server's player counts show it empty during the run that began at started.
func (h *waitHub) empty(id string, started, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return isEmpty(h.samples[id], started, now)
}

func (h *waitHub) get(id string) *EmptyWait {
	h.mu.Lock()
	defer h.mu.Unlock()
	if w := h.waits[id]; w != nil {
		return w.clone()
	}
	return nil
}

func (h *waitHub) take(id string) *EmptyWait {
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.waits[id]
	delete(h.waits, id)
	return w
}

// ensure returns the server's wait, starting one that ends at deadline. An existing wait keeps the earlier
// deadline. h.mu must be held.
func (h *waitHub) ensure(id string, started, now, deadline time.Time) *EmptyWait {
	if h.waits == nil {
		h.waits = map[string]*EmptyWait{}
	}
	w := h.waits[id]
	if w == nil {
		w = &EmptyWait{Since: now, Deadline: deadline, started: started}
		h.waits[id] = w
	} else if deadline.Before(w.Deadline) {
		w.Deadline = deadline
	}
	return w
}

func (h *waitHub) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.samples, id)
	delete(h.waits, id)
	delete(h.gameTried, id)
	delete(h.dismissed, id)
	delete(h.failed, id)
}

// gameResult notes how a game update to version ended, so a failing version isn't waited for again.
func (h *waitHub) gameResult(id, version string, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ok {
		delete(h.failed, id)
		return
	}
	if version == "" {
		return // "the latest" by hand: which version failed isn't known
	}
	if h.failed == nil {
		h.failed = map[string]string{}
	}
	h.failed[id] = version
}

// Waiting is the work waiting for the server to empty, or nil.
func (a *App) Waiting(id string) *EmptyWait { return a.waits.get(id) }

// waitDeadline is when the server's wait ends, or zero when nothing waits.
func (a *App) waitDeadline(id string) time.Time {
	if w := a.waits.get(id); w != nil {
		return w.Deadline
	}
	return time.Time{}
}

func waitHours(sv store.Server) time.Duration { return time.Duration(sv.EmptyWaitHours()) * time.Hour }

// waitRestart holds a daily restart (due at `at`) until the server is empty.
func (a *App) waitRestart(sv store.Server, at, now time.Time) {
	started := a.Proc(sv.ID).Status().StartedAt
	a.waits.mu.Lock()
	w := a.waits.ensure(sv.ID, started, now, at.Add(waitHours(sv)))
	w.Restart = at
	deadline := w.Deadline
	a.waits.mu.Unlock()
	a.Proc(sv.ID).Panelf("Scheduled restart at %s waits for the server to empty (restarts at %s at the latest)", at.Format("15:04"), deadline.Format("15:04"))
}

// waitScripts holds the reload of an updated Latch script until the server is empty.
func (a *App) waitScripts(sv store.Server, script, resource string) {
	now := time.Now()
	started := a.Proc(sv.ID).Status().StartedAt
	a.waits.mu.Lock()
	w := a.waits.ensure(sv.ID, started, now, now.Add(waitHours(sv)))
	if !slices.Contains(w.resources, resource) {
		w.Scripts = append(w.Scripts, script)
		w.resources = append(w.resources, resource)
	}
	deadline := w.Deadline
	a.waits.mu.Unlock()
	a.Proc(sv.ID).Panelf("%s is reloaded once the server is empty (or with a restart at %s at the latest)", script, deadline.Format("15:04"))
}

// gameTarget is the game version a "when empty" update would install on the server, or "" when there is none.
func (a *App) gameTarget(sv store.Server) string {
	if sv.GameUpdate != "empty" {
		return ""
	}
	return a.restartGameTarget(sv)
}

// restartGameTarget is the game version installed when the server restarts for its schedule, or "".
func (a *App) restartGameTarget(sv store.Server) string {
	if (sv.GameUpdate != "restart" && sv.GameUpdate != "empty") || sv.Version == "" {
		return ""
	}
	if latest := a.latestGame(sv.Game); latest != "" && compare(latest, sv.Version) > 0 {
		return latest
	}
	return ""
}

// runWaits starts and ends waits for empty servers. Called by the scheduler every 30 seconds. It reports whether
// the panel is restarting for its own update.
func (a *App) runWaits(ctx context.Context, now time.Time) bool {
	for _, sv := range a.Store.Servers() {
		p := a.Proc(sv.ID)
		if a.Jobs.Active(sv.ID) != nil || p.Restarting() {
			continue // an update or a restart is under way; look again when it's done
		}
		w, why := a.stepWait(sv, p.Status(), now)
		if w != nil && a.finishWait(ctx, sv, *w, why, "scheduler", true) {
			return true
		}
	}
	return false
}

// stepWait updates the server's wait and returns it (taken out) when it should end now, with why.
func (a *App) stepWait(sv store.Server, st supervisor.Status, now time.Time) (*EmptyWait, string) {
	target := a.gameTarget(sv)
	h := &a.waits
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.waits[sv.ID]
	if target != "" && (w == nil || w.Game != target) && h.dismissed[sv.ID] != target && h.failed[sv.ID] != target && now.Sub(h.gameTried[sv.ID]) >= gameRetry {
		started := w == nil
		w = h.ensure(sv.ID, st.StartedAt, now, now.Add(waitHours(sv)))
		w.Game = target
		if started && st.State == supervisor.Running {
			a.Proc(sv.ID).Panelf("Game update %s is installed once the server is empty (or with a restart at %s at the latest)", target, w.Deadline.Format("15:04"))
		}
	}
	if w == nil {
		return nil, waitKeep
	}
	if w.Game != "" && w.Game != target {
		w.Game = "" // installed meanwhile, or the policy changed
	}
	why := decideWait(st, h.samples[sv.ID], w.Deadline, now)
	if why == waitStopped || !st.StartedAt.Equal(w.started) {
		// The server restarted or stopped since: the restart happened, and scripts load at its (next) start.
		w.Restart, w.Scripts, w.resources = time.Time{}, nil, nil
	}
	if w.idle() {
		delete(h.waits, sv.ID)
		return nil, waitKeep
	}
	if why == waitKeep {
		return nil, waitKeep
	}
	delete(h.waits, sv.ID)
	return w, why
}

// finishWait does what waited: installs the game update, reloads scripts or restarts the server. game says whether
// a game update may go in (Apply now by someone who can't update the game passes false). It reports whether the
// panel is restarting for its own update.
func (a *App) finishWait(ctx context.Context, sv store.Server, w EmptyWait, why, user string, game bool) bool {
	p := a.Proc(sv.ID)
	if why == waitStopped {
		if w.Game != "" && game {
			p.Panelf("The server isn't running: installing game update %s", w.Game)
			a.autoGameUpdate(sv, w.Game, user)
		}
		return false
	}
	if w.Restart.IsZero() && w.Game == "" && why != waitDeadline {
		// Only script updates wait: reloading those resources is enough.
		for _, r := range w.resources {
			_ = p.Send("restart " + r)
		}
		if why == waitEmpty {
			p.Panelf("The server is empty: reloading %s", strings.Join(w.Scripts, ", "))
		} else {
			p.Panelf("Reloading %s now, as %s asked", strings.Join(w.Scripts, ", "), user)
		}
		return false
	}
	phrase := "server.restart.manual"
	switch why {
	case waitEmpty:
		p.Panelf("The server is empty: restarting now")
		phrase = "server.restart.empty"
	case waitDeadline:
		p.Panelf("Waited until %s for the server to empty: restarting now", w.Deadline.Format("15:04"))
		phrase = "server.restart.deadline"
	default:
		p.Panelf("Restarting now, as %s asked", user)
	}
	fields := []notify.Field{{Label: "f.time", Value: time.Now().Format("15:04")}}
	if pl := p.Status().Players; pl != nil {
		fields = append(fields, notify.Field{Label: "f.players", Value: fmt.Sprint(*pl)})
	}
	a.Notify(notify.Event{Kind: "server.restart", Phrase: phrase, ServerID: sv.ID, Server: sv.Name, Link: "/servers/" + sv.ID, Fields: fields})
	// Only a daily restart lets a panel update in: Apply now is one person's click on one server, and must not
	// restart every other server with the panel.
	return a.restartNow(ctx, sv, user, why != waitNow && !w.Restart.IsZero(), game)
}

// restartNow restarts a running server for a restart the panel runs (daily, one-off, or the end of a wait). What
// waits for a restart may go in with it: with panel, a downloaded panel update (every server restarts with the
// panel, so only daily restarts pass it); with game, a game update. It reports whether the panel is restarting for
// its own update.
func (a *App) restartNow(ctx context.Context, sv store.Server, user string, panel, game bool) bool {
	if panel && !a.Jobs.Busy() && a.selfUpdateDue(sv.ID, time.Now()) {
		a.applySelfUpdate(ctx)
		return true
	}
	if v := a.restartGameTarget(sv); v != "" && game {
		a.autoGameUpdate(sv, v, user)
		return false
	}
	p := a.Proc(sv.ID)
	go func() { _ = p.Restart() }()
	return false
}

// autoGameUpdate starts a game update the panel decided on (not a click on Update).
func (a *App) autoGameUpdate(sv store.Server, version, user string) {
	a.waits.mu.Lock()
	if a.waits.gameTried == nil {
		a.waits.gameTried = map[string]time.Time{}
	}
	a.waits.gameTried[sv.ID] = time.Now()
	a.waits.mu.Unlock()
	if _, err := a.UpdateGame(sv.ID, version, user); err != nil {
		a.Proc(sv.ID).Panelf("Couldn't start the game update: %v", err)
	}
}

var errNoWait = errors.New("nothing is waiting for this server to empty")

var errWaitGame = errors.New("a game update is waiting, and you can't install game updates; ask someone who can, or stop waiting")

// ApplyWait does what waits for the server to empty right away (Apply now). game says whether the user may install
// game updates; without it, a waiting game update refuses Apply now, and a restart goes ahead without one.
func (a *App) ApplyWait(ctx context.Context, id, user string, game bool) error {
	sv, ok := a.Store.Server(id)
	if !ok {
		return store.ErrNotFound
	}
	p := a.Proc(id)
	if a.Jobs.Active(id) != nil {
		return errBusy
	}
	st := p.Status()
	why := waitNow
	switch {
	case decideWait(st, nil, time.Time{}, time.Now()) == waitStopped:
		why = waitStopped
	case st.State != supervisor.Running:
		return errors.New("the server is starting or stopping; try again in a moment")
	}
	if w := a.waits.get(id); w != nil && w.Game != "" && !game {
		return errWaitGame
	}
	w := a.waits.take(id)
	if w == nil {
		return errNoWait
	}
	a.Store.Audit(user, "server.waitApply", sv.Name, nil)
	go a.finishWait(ctx, sv, *w, why, user, game)
	return nil
}

// CancelWait stops waiting for the server to empty. A waiting daily restart is skipped, scripts run from the next
// restart, and the game version isn't waited for again (it still installs at a scheduled restart if the policy
// says so).
func (a *App) CancelWait(id, user string) error {
	sv, ok := a.Store.Server(id)
	if !ok {
		return store.ErrNotFound
	}
	w := a.waits.take(id)
	if w == nil {
		return errNoWait
	}
	if w.Game != "" {
		a.waits.mu.Lock()
		if a.waits.dismissed == nil {
			a.waits.dismissed = map[string]string{}
		}
		a.waits.dismissed[id] = w.Game
		a.waits.mu.Unlock()
	}
	a.Proc(id).Panelf("Stopped waiting for the server to empty, as %s asked", user)
	a.Store.Audit(user, "server.waitCancel", sv.Name, nil)
	return nil
}

// ---------- Panel updates ----------

// SelfWait is a downloaded panel update waiting for the running servers to empty.
type SelfWait struct {
	Deadline time.Time `json:"deadline"` // then it installs as usual: when no server runs or at a scheduled restart
	Servers  int       `json:"servers"`  // running servers not known to be empty
	Players  int       `json:"players"`  // players on them, as last counted
	Urgent   bool      `json:"urgent,omitempty"`
}

// serverActivity counts the servers that are up and those of them not known to be empty (busy), with their
// players, leaving out the server `except`.
func (a *App) serverActivity(except string, now time.Time) (up, busy, players int) {
	a.mu.Lock()
	procs := make(map[string]*supervisor.Proc, len(a.procs))
	for id, p := range a.procs {
		procs[id] = p
	}
	a.mu.Unlock()
	for id, p := range procs {
		st := p.Status()
		switch st.State {
		case supervisor.Starting, supervisor.Running, supervisor.Stopping, supervisor.Updating:
		default:
			continue
		}
		up++
		if id == except || (st.State == supervisor.Running && a.waits.empty(id, st.StartedAt, now)) {
			continue
		}
		busy++
		if st.Players != nil {
			players += *st.Players
		}
	}
	return up, busy, players
}

// pendingUrgent reports whether the downloaded panel update includes an urgent release.
func (a *App) pendingUrgent(p *pendingUpdate) bool {
	u := a.Product("latchadmin", buildinfo.Version).Urgent
	return u != nil && compare(p.version, u.Version) >= 0
}

// selfUpdateDue reports whether a downloaded panel update may install now. restarting is the server at its daily
// restart, "" for none.
func (a *App) selfUpdateDue(restarting string, now time.Time) bool {
	a.mu.Lock()
	p := a.pendingSelf
	a.mu.Unlock()
	if p == nil {
		return false
	}
	var whenEmpty bool
	a.Store.Read(func(st *store.State) { whenEmpty = st.Settings.SelfUpdateWhenEmpty })
	up, busy, _ := a.serverActivity(restarting, now)
	return selfUpdateNow(whenEmpty, a.pendingUrgent(p), p.ready, now, up, busy, restarting != "")
}

// selfWait is the waiting state of a downloaded panel update, or nil when it isn't waiting for empty servers.
func (a *App) selfWait(p *pendingUpdate, whenEmpty bool, now time.Time) *SelfWait {
	if p == nil || !whenEmpty {
		return nil
	}
	urgent := a.pendingUrgent(p)
	deadline := selfEmptyDeadline(p.ready, urgent)
	if !now.Before(deadline) {
		return nil
	}
	_, busy, players := a.serverActivity("", now)
	if busy == 0 {
		return nil
	}
	return &SelfWait{Deadline: deadline, Servers: busy, Players: players, Urgent: urgent}
}
