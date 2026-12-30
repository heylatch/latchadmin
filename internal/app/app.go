// Package app ties the panel together: servers and their processes, long-running jobs, the scheduler, the Latch
// link and the update checks. The web package is a thin HTTP layer over it.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/auth"
	"github.com/heylatch/latchadmin/internal/frameworks"
	"github.com/heylatch/latchadmin/internal/games"
	"github.com/heylatch/latchadmin/internal/metrics"
	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/release"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

type App struct {
	Store   *store.Store
	DataDir string
	// Players holds each server's whitelist, bans, warnings, players seen and player log.
	Players *players.Store
	PIN     auth.SetupPIN
	Jobs    *Jobs
	Logf    func(format string, a ...any)

	mu    sync.Mutex
	procs map[string]*supervisor.Proc
	// closing is set as soon as a shutdown or a panel update begins: no new jobs or server starts from then on.
	// shuttingDown is set once the servers are being stopped, so their stops don't clear "was running".
	closing      bool
	shuttingDown bool

	versions versionCache
	Metrics  *metrics.Store
	host     metrics.HostSampler
	link     *pendingLink
	// pendingSelf is a verified panel update waiting for a quiet moment (no server running or a scheduled restart).
	pendingSelf *pendingUpdate
	selfMu      sync.Mutex      // one self-update prepare/apply at a time
	installing  map[string]bool // folders an install job is writing to (lower case)
	// lastRefresh is when each server was last asked for its player count and resource table.
	refreshMu   sync.Mutex
	lastRefresh map[string]time.Time
	// notes are the Discord events waiting to be sent; modNotes the moderation ones, sent when notes is empty.
	notes       chan notify.Event
	modNotes    chan notify.Event
	budget      modBudget      // how many moderation events each server may still post
	hookPause   *time.Duration // tests shorten the wait between Discord messages
	hooks       hookHub        // how the webhooks' last messages went, until latchadmin.json has it
	boardMu     sync.Mutex     // one status board update at a time, so a board never gets two messages
	resmon      resmonStore
	notices     noticeHub
	game        gameHub // players online, the resource's capabilities, commands and link codes
	waits       waitHub // player counts, and work waiting for servers to empty
	alerts      alertHub
	loops       loopTracker
	repackTried repackTried // repackaged script versions an automatic download didn't bring (see autoScripts)
	visualCpp   *Job        // the last Visual C++ install, guarded by mu
	started     time.Time
	// BridgeURL is the loopback address the latchadmin bridge resource asks for notices. Set by main.
	BridgeURL string
	// Restart is called after a self-update is swapped in. Set by main.
	Restart func(exe string)
	// PanelPort is the port the web panel listens on (a game server can't use it). Set by main.
	PanelPort int
	// PostWebhook sends a message to a Discord webhook URL; notify.Send when nil. Tests replace it.
	PostWebhook func(ctx context.Context, webhook string, msg map[string]any) error
}

func New(dataDir string) (*App, error) {
	_, err := os.Stat(dataDir)
	fresh := errors.Is(err, os.ErrNotExist)
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if fresh {
		protectData(dataDir, nil) // before anything is written into it
	}
	if err := secret.Init(dataDir); err != nil {
		return nil, err
	}
	st, err := store.Open(dataDir)
	if err != nil {
		return nil, err
	}
	if !fresh {
		protectData(dataDir, st.Servers())
	}
	a := &App{Store: st, DataDir: dataDir, procs: map[string]*supervisor.Proc{}, Jobs: newJobs(), Logf: log.Printf, Metrics: metrics.Open(filepath.Join(dataDir, "metrics.json.gz")), notes: make(chan notify.Event, 200), modNotes: make(chan notify.Event, 200), started: time.Now(),
		Players: players.Open(filepath.Join(dataDir, "players"))}
	// A removed server's player files stay removed, whatever its resource still reports.
	a.Players.Known = st.HasServer
	return a, nil
}

// NeedsSetup is true until the first (owner) account exists.
func (a *App) NeedsSetup() bool {
	need := false
	a.Store.Read(func(st *store.State) { need = len(st.Users) == 0 })
	return need
}

// ---------- Processes ----------

// Proc returns the process handle for a server, creating it on first use.
func (a *App) Proc(id string) *supervisor.Proc {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p, ok := a.procs[id]; ok {
		return p
	}
	p := supervisor.New(id, filepath.Join(a.DataDir, "servers", id, "console"), func() (supervisor.Spec, error) { return a.spec(id) })
	p.OnState = func(s supervisor.State) { a.onState(id, s) }
	p.AutoRestart = func() bool { sv, ok := a.Store.Server(id); return ok && sv.AutoRestart }
	p.CrashLimit = func() (int, time.Duration) {
		sv, ok := a.Store.Server(id)
		if !ok {
			return 0, 0
		}
		n, m := sv.CrashLimits()
		return n, time.Duration(m) * time.Minute
	}
	p.CanStart = a.canStart
	a.procs[id] = p
	return p
}

var errStopping = errors.New("LatchAdmin is shutting down or installing an update; start the server when it's back")

// canStart refuses server starts once a shutdown or a panel update has begun.
func (a *App) canStart() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return errStopping
	}
	return nil
}

// startAgain starts a server a job stopped, unless a user pressed Stop meanwhile (gen is StopGen from before the
// job stopped it). If the panel is shutting down, the server is marked to come back with it instead.
func (a *App) startAgain(id string, p *supervisor.Proc, gen uint64) error {
	if p.StopGen() != gen {
		p.Panelf("Not starting the server again: it was stopped meanwhile")
		return nil
	}
	err := p.Start()
	if errors.Is(err, errStopping) {
		a.saved("that the server should come back with the panel", a.Store.UpdateServer(id, func(sv *store.Server) error { sv.WasRunning = true; return nil }))
		return nil
	}
	return err
}

// saved logs a state change that couldn't be written to latchadmin.json (the store then keeps the state as it was,
// so the change didn't happen). For callers with nobody to return the error to.
func (a *App) saved(what string, err error) {
	if err != nil {
		a.Logf("couldn't save %s: %v", what, err)
	}
}

func (a *App) spec(id string) (supervisor.Spec, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return supervisor.Spec{}, store.ErrNotFound
	}
	g, ok := games.ByID(sv.Game)
	if !ok {
		return supervisor.Spec{}, fmt.Errorf("unknown game %q", sv.Game)
	}
	exe, err := release.FindExe(g, sv.Dir, sv.Exe)
	if err != nil {
		return supervisor.Spec{}, err
	}
	a.readSlots(sv)
	env := append(buildEnv(sv), a.prepareBridge(sv)...)
	return supervisor.Spec{Exe: exe, Dir: sv.Dir, Env: env, Port: sv.Port}, nil
}

// Only what a server needs from the panel's own environment is passed on; the rest comes from the server's env list.
var passEnv = []string{"PATH", "SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "TEMP", "TMP", "HOME", "USERPROFILE",
	"APPDATA", "LOCALAPPDATA", "PROGRAMDATA", "LANG", "LC_ALL", "TZ", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "SYSTEMDRIVE"}

func buildEnv(sv store.Server) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		for _, p := range passEnv {
			if strings.EqualFold(k, p) {
				env = append(env, kv)
				break
			}
		}
	}
	for _, e := range sv.Env {
		if ReservedEnvKey(e.Key) {
			continue // e.g. imported from an old .env; never passed on
		}
		v := e.Value
		if e.Secret {
			v = secret.MustOpen(e.Value)
		}
		env = append(env, e.Key+"="+v)
	}
	if runtime.GOOS == "linux" {
		// libnode.so ships next to the server binary. Added last so nothing above can replace it.
		env = append(env, "LD_LIBRARY_PATH="+sv.Dir)
	}
	return env
}

func (a *App) onState(id string, s supervisor.State) {
	switch s {
	case supervisor.Starting:
		a.Metrics.AddEvent(id, "start", "")
	case supervisor.Running:
		a.Metrics.AddEvent(id, "ready", "")
		if sv, ok := a.Store.Server(id); ok {
			st := a.Proc(id).Status()
			fields := []notify.Field{{Label: "f.game", Value: gameLine(sv)}, {Label: "f.port", Value: fmt.Sprint(sv.Port)}}
			if !st.StartedAt.IsZero() && !st.ReadyAt.IsZero() {
				fields = append(fields, notify.Field{Label: "f.startup", Value: duration(st.ReadyAt.Sub(st.StartedAt))})
			}
			if st.Crashes > 0 {
				fields = append(fields, notify.Field{Label: "f.crashes", Value: fmt.Sprint(st.Crashes)})
			}
			a.Notify(notify.Event{Kind: "server.ready", ServerID: id, Server: sv.Name, Link: "/servers/" + id, Fields: fields})
		}
		// The command list (for console suggestions) and the player count, once the console answers.
		go func() {
			p := a.Proc(id)
			time.Sleep(2 * time.Second)
			p.RefreshCommands()
			p.RefreshPlayers()
		}()
	case supervisor.Stopped:
		a.gameStopped(id)
		a.Metrics.AddEvent(id, "stop", "")
		// Not for the stop half of a restart, an update or the panel shutting down.
		a.mu.Lock()
		quiet := a.shuttingDown
		a.mu.Unlock()
		if sv, ok := a.Store.Server(id); ok && !quiet && !a.Proc(id).Restarting() && a.Jobs.Active(id) == nil {
			st := a.Proc(id).Status()
			fields := []notify.Field{{Label: "f.game", Value: gameLine(sv)}}
			if !st.StartedAt.IsZero() {
				fields = append(fields, notify.Field{Label: "f.uptime", Value: duration(time.Since(st.StartedAt))})
			}
			a.Notify(notify.Event{Kind: "server.stop", ServerID: id, Server: sv.Name, Link: "/servers/" + id, Fields: fields})
		}
	case supervisor.Crashed:
		a.gameStopped(id)
		st := a.Proc(id).Status()
		a.Metrics.AddEvent(id, "crash", st.LastExit)
		restart := "@noRestart"
		if !st.NextStart.IsZero() {
			restart = "@restartIn|in=" + time.Until(st.NextStart).Round(time.Second).String()
		}
		if st.LoadFailure != nil {
			restart = "@loadFailure"
		}
		loop := st.CrashLoop
		if loop != nil {
			restart = fmt.Sprintf("@loopStop|crashes=%d|minutes=%d", loop.Crashes, loop.Minutes)
			a.Metrics.AddEvent(id, "crashLoop", "")
		}
		if sv, ok := a.Store.Server(id); ok {
			fields := []notify.Field{{Label: "f.exit", Value: st.LastExit}, {Label: "f.game", Value: gameLine(sv)}}
			if !st.StartedAt.IsZero() {
				fields = append(fields, notify.Field{Label: "f.uptime", Value: duration(time.Since(st.StartedAt))})
			}
			if st.Crashes > 1 {
				fields = append(fields, notify.Field{Label: "f.crashes", Value: fmt.Sprint(st.Crashes)})
			}
			crash := notify.Event{Kind: "server.crash", ServerID: id, Server: sv.Name, Link: "/servers/" + id, Vars: map[string]string{"restart": restart}, Fields: fields}
			if loop != nil {
				// A channel that also gets the crash-loop alert hears about this crash once, from that alert.
				crash.Unless = "server.crashLoop"
				a.Notify(notify.Event{Kind: "server.crashLoop", ServerID: id, Server: sv.Name, Link: "/servers/" + id,
					Vars:   map[string]string{"crashes": fmt.Sprint(loop.Crashes), "minutes": fmt.Sprint(loop.Minutes)},
					Fields: []notify.Field{{Label: "f.exit", Value: st.LastExit}, {Label: "f.game", Value: gameLine(sv)}}})
			}
			a.Notify(crash)
		}
	}
	a.mu.Lock()
	quiet := a.shuttingDown
	a.mu.Unlock()
	if quiet {
		return
	}
	switch s {
	case supervisor.Starting, supervisor.Running:
		a.saved("that the server is running", a.Store.UpdateServer(id, func(sv *store.Server) error { sv.WasRunning = true; return nil }))
	case supervisor.Stopped:
		a.saved("that the server stopped", a.Store.UpdateServer(id, func(sv *store.Server) error { sv.WasRunning = false; return nil }))
	}
}

// Running reports whether any server is up.
func (a *App) Running() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.procs {
		switch p.Status().State {
		case supervisor.Starting, supervisor.Running, supervisor.Stopping, supervisor.Updating:
			return true
		}
	}
	return false
}

// Boot starts servers marked to start with the panel or that were running when it stopped. First it removes what an
// update, switch or install cut short by the panel stopping left in the server folders.
func (a *App) Boot() {
	a.cleanLeftovers()
	var ids []string
	a.Store.Read(func(st *store.State) {
		for _, sv := range st.Servers {
			if sv.AutoStart || sv.WasRunning {
				ids = append(ids, sv.ID)
			}
		}
	})
	for _, id := range ids {
		if err := a.Proc(id).Start(); err != nil {
			a.Logf("start %s: %v", id, err)
		}
	}
}

// cleanLeftovers removes staging folders and half-made backups in every server folder no job is working in.
func (a *App) cleanLeftovers() {
	for _, sv := range a.Store.Servers() {
		if a.Jobs.Active(sv.ID) != nil {
			continue
		}
		for _, rel := range release.Leftovers(sv.Dir) {
			a.Proc(sv.ID).Panelf("Removed %s, left by an update or install that was cut short", rel)
		}
		// A framework update cut off between moving the old resources out and the new ones in is finished or undone
		// before the server can start without its resources or their config.
		for _, line := range frameworks.RecoverSwaps(sv.Dir) {
			a.Proc(sv.ID).Panelf("%s", line)
		}
	}
}

// Shutdown stops every server gracefully. Their "was running" mark is kept, so they come back with the panel.
func (a *App) Shutdown() {
	// From here on nothing new starts (no job, no server) and stops don't clear "was running".
	a.mu.Lock()
	a.closing, a.shuttingDown = true, true
	procs := make([]*supervisor.Proc, 0, len(a.procs))
	for _, p := range a.procs {
		procs = append(procs, p)
	}
	a.mu.Unlock()
	a.Jobs.close()
	// Servers get "quit" right away, while running jobs finish: closing the console window on Windows leaves only
	// a few seconds. Halt, not Stop: a job that stopped its server must still bring it back with the panel.
	var wg sync.WaitGroup
	for _, p := range procs {
		wg.Add(1)
		go func(p *supervisor.Proc) { defer wg.Done(); _ = p.Halt() }(p)
	}
	// An install or game update half done would leave a broken server folder.
	a.Jobs.Wait(10 * time.Minute)
	wg.Wait()
	a.boardsOffline()
	a.saveWebhookOutcomes(time.Now())
	_ = a.Metrics.Save()
	if a.Players != nil {
		a.Players.Flush()
	}
}

// reopen undoes Shutdown's refusals after a panel update failed and the panel keeps running.
func (a *App) reopen() {
	a.mu.Lock()
	a.closing, a.shuttingDown = false, false
	a.mu.Unlock()
	a.Jobs.reopen()
}

// KillAll ends every server at once (a second Ctrl+C while the panel shuts down).
func (a *App) KillAll() {
	a.mu.Lock()
	procs := make([]*supervisor.Proc, 0, len(a.procs))
	for _, p := range a.procs {
		procs = append(procs, p)
	}
	a.mu.Unlock()
	for _, p := range procs {
		p.Kill()
	}
}

// ---------- Servers ----------

var errBusy = errors.New("the server is busy with another job")

// DeleteServer removes a server from the panel, with everything the panel kept about it. Its files are left on
// disk.
func (a *App) DeleteServer(id string) error {
	if _, ok := a.Store.Server(id); !ok {
		return store.ErrNotFound
	}
	if a.Jobs.Active(id) != nil {
		return errBusy
	}
	p := a.Proc(id)
	if s := p.Status().State; s != supervisor.Stopped && s != supervisor.Crashed {
		return errors.New("stop the server first")
	}
	_ = p.Stop()
	// A board that showed only this server is turned off; its message is left saying the server is offline.
	var emptied []store.StatusBoard
	var last []notify.Board
	a.Store.Read(func(st *store.State) {
		for _, b := range st.StatusBoards {
			if b.Enabled && b.MessageID != "" && len(b.Servers) > 0 && !slices.ContainsFunc(b.Servers, func(e store.BoardServer) bool { return e.ServerID != id }) {
				emptied = append(emptied, b)
			}
		}
	})
	for _, b := range emptied {
		last = append(last, offline(a.boardData(b)))
	}
	err := a.Store.Update(func(st *store.State) error {
		found := false
		for i, sv := range st.Servers {
			if sv.ID == id {
				st.Servers = append(st.Servers[:i], st.Servers[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return store.ErrNotFound
		}
		for i := range st.Users {
			st.Users[i].Servers = slices.DeleteFunc(st.Users[i].Servers, func(x string) bool { return x == id })
		}
		for i := range st.Webhooks {
			w := &st.Webhooks[i]
			if len(w.Servers) == 0 {
				continue // every server
			}
			if w.Servers = slices.DeleteFunc(w.Servers, func(x string) bool { return x == id }); len(w.Servers) == 0 {
				// An empty list means every server: a webhook for this server alone is turned off instead.
				w.Enabled = false
			}
		}
		for i := range st.StatusBoards {
			b := &st.StatusBoards[i]
			if b.Servers = slices.DeleteFunc(b.Servers, func(e store.BoardServer) bool { return e.ServerID == id }); len(b.Servers) == 0 {
				b.Enabled = false
			}
		}
		for i := range st.AlertRules {
			r := &st.AlertRules[i]
			if len(r.Servers) == 0 {
				continue
			}
			if r.Servers = slices.DeleteFunc(r.Servers, func(x string) bool { return x == id }); len(r.Servers) == 0 {
				r.Enabled = false // same as webhooks: an empty list would mean every server
			}
		}
		delete(st.PlayerRecords, id)
		for k := range st.Notified {
			if strings.Contains(k, ":"+id+":") {
				delete(st.Notified, k)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	p.CloseLog()
	a.mu.Lock()
	delete(a.procs, id)
	a.mu.Unlock()
	a.Metrics.Forget(id)
	a.resmon.forget(id)
	a.notices.forget(id)
	a.game.forget(id)
	a.budget.forget(id)
	if a.Players != nil {
		a.Players.Forget(id)
	}
	a.waits.forget(id)
	a.refreshMu.Lock()
	delete(a.lastRefresh, id)
	a.refreshMu.Unlock()
	schedMu.Lock()
	delete(lastFired, id)
	for k := range warned {
		if strings.HasPrefix(k, id+"|") {
			delete(warned, k)
		}
	}
	schedMu.Unlock()
	for i, b := range emptied {
		a.pauseBoard(b, last[i])
	}
	return nil
}

// UpdateGame stops the server if needed, installs the latest game release (with a backup) and starts it again.
func (a *App) UpdateGame(id, version, user string) (*Job, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return nil, store.ErrNotFound
	}
	g, _ := games.ByID(sv.Game)
	if version != "" && !validVersion.MatchString(version) {
		return nil, errors.New("invalid version")
	}
	return a.Jobs.Start("gameUpdate", id, func(ctx context.Context, j *Job) (any, error) {
		p := a.Proc(id)
		gen := p.StopGen()
		from := runningVersion(sv, p)
		wasUp := p.Status().State == supervisor.Running || p.Status().State == supervisor.Starting
		if wasUp {
			j.Set("stop", 0, 0)
			_ = p.Halt()
		}
		if err := p.SetUpdating(true); err != nil {
			return nil, err
		}
		defer p.SetUpdating(false)
		to := version
		if to == "" {
			to = a.latestGame(sv.Game)
		}
		p.Panelf("Updating %s %s → %s", g.Label, orUnknown(from), orLatest(to))
		v, backup, err := release.Update(ctx, g, sv.Dir, orUnknown(from), release.Options{Version: version, Keep: sv.KeepVersions, Extra: customExe(sv), Progress: func(pr release.Progress) { j.Set(pr.Stage, pr.Done, pr.Total) }})
		if err != nil {
			p.Panelf("Update failed: %v", err)
			a.waits.gameResult(id, version, false)
			if sv.GameUpdate == "empty" && version != "" {
				p.Panelf("Game update %s isn't tried again when the server empties. Press Update on the Updates tab to try again.", version)
			}
			a.Store.Audit(user, "game.updateFailed", sv.Name, map[string]string{"error": err.Error()})
			// The error can name folders on this machine; Discord gets a pointer to the console instead.
			a.Notify(notify.Event{Kind: "game.failed", ServerID: id, Server: sv.Name, Link: "/servers/" + id + "/updates", Fields: []notify.Field{{Label: "f.installed", Value: orUnknown(from)}, {Label: "f.target", Value: orLatest(to)}, {Label: "f.error", Value: "@seeConsole"}}})
			// The previous version is still in place: bring the server back if it was running.
			_ = p.SetUpdating(false)
			if wasUp {
				if serr := a.startAgain(id, p, gen); serr != nil {
					p.Panelf("Couldn't start the server again: %v", serr)
				}
			}
			return nil, err
		}
		if err := a.Store.UpdateServer(id, func(s *store.Server) error { s.Version = v; return nil }); err != nil {
			p.Panelf("Updated, but the new version number couldn't be saved: %v", err)
		}
		a.waits.gameResult(id, v, true)
		a.Store.Audit(user, "game.update", sv.Name, map[string]string{"from": orUnknown(from), "to": v, "backup": backup.Name})
		a.Notify(notify.Event{Kind: "game.updated", ServerID: id, Server: sv.Name, Link: "/servers/" + id + "/updates", Vars: map[string]string{"version": v}, Fields: []notify.Field{{Label: "f.previous", Value: orUnknown(from)}, {Label: "f.version", Value: v}, {Label: "f.backup", Value: backup.Name}}})
		p.Panelf("Updated to %s. Backup: backups/%s", v, backup.Name)
		_ = p.SetUpdating(false)
		if wasUp {
			if err := a.startAgain(id, p, gen); err != nil {
				return map[string]string{"version": v}, err
			}
		}
		return map[string]string{"version": v, "backup": backup.Name}, nil
	})
}

func orUnknown(v string) string {
	if v == "" {
		return "unknown"
	}
	return v
}

func orLatest(v string) string {
	if v == "" {
		return "the latest version"
	}
	return v
}

// runningVersion is the game version a server runs: the one LatchAdmin installed, or for an imported server the one
// it reported on its game port, so its backups aren't all named "unknown".
func runningVersion(sv store.Server, p *supervisor.Proc) string {
	if sv.Version != "" {
		return sv.Version
	}
	if v := p.ReportedVersion(); validVersion.MatchString(v) {
		return v
	}
	return ""
}

// customExe is the binary chosen for an imported server whose game has no known one, as a runtime file name.
func customExe(sv store.Server) []string {
	if sv.Exe == "" {
		return nil
	}
	return []string{filepath.Base(sv.Exe)}
}

// goesBack reports whether a switch from the version from to v installs an older game version, which automatic game
// updates would undo at the next restart: v is older than the version left or than the latest release, or (latest
// unknown) older than the newest kept version. A version that isn't known counts as older: the owner chose it on
// purpose.
func goesBack(v, from, latest string, kept []string) bool {
	if !validVersion.MatchString(v) {
		return true
	}
	if validVersion.MatchString(from) && compare(v, from) < 0 {
		return true
	}
	if validVersion.MatchString(latest) {
		return compare(v, latest) < 0
	}
	for _, k := range kept {
		if validVersion.MatchString(k) && compare(v, k) < 0 {
			return true
		}
	}
	return false
}

// SwitchVersion installs a game version kept in backups/ (see release.Switch). A running server is stopped and
// started again, unless someone presses Stop meanwhile. withData also puts back server.json and data/ as they were
// when that version was replaced. Switching to an older version turns automatic game updates off, or the next
// restart would install the latest again.
func (a *App) SwitchVersion(id, name string, withData bool, user string) (*Job, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return nil, store.ErrNotFound
	}
	target := release.BackupVersion(sv.Dir, name)
	if target == "" {
		return nil, errors.New("that version isn't kept anymore")
	}
	if target == sv.Version && !withData {
		return nil, errors.New("that version is already installed")
	}
	extra := customExe(sv)
	if g, ok := games.ByID(sv.Game); ok {
		extra = append(extra, g.ExeNames()...)
	}
	return a.Jobs.Start("gameUpdate", id, func(ctx context.Context, j *Job) (any, error) {
		p := a.Proc(id)
		gen := p.StopGen()
		from := runningVersion(sv, p)
		wasUp := p.Status().State == supervisor.Running || p.Status().State == supervisor.Starting
		if wasUp {
			j.Set("stop", 0, 0)
			_ = p.Halt()
		}
		if err := p.SetUpdating(true); err != nil {
			return nil, err
		}
		defer p.SetUpdating(false)
		j.Set("switch", 0, 0)
		p.Panelf("Switching %s → %s", orUnknown(from), target)
		kept, v, err := release.Switch(sv.Dir, name, orUnknown(from), extra, sv.KeepVersions, withData)
		if err != nil {
			p.Panelf("Switching failed: %v", err)
			_ = p.SetUpdating(false)
			if wasUp {
				if serr := a.startAgain(id, p, gen); serr != nil {
					p.Panelf("Couldn't start the server again: %v", serr)
				}
			}
			return nil, err
		}
		latest := a.latestGame(sv.Game)
		var keptVersions []string
		for _, b := range release.Backups(sv.Dir) {
			keptVersions = append(keptVersions, b.Version)
		}
		manual := false
		err = a.Store.UpdateServer(id, func(s *store.Server) error {
			// A backup of an imported server can be "unknown": the version shown then comes from the server itself.
			s.Version = v
			if v == "unknown" {
				s.Version = ""
			}
			if s.GameUpdate != "" && s.GameUpdate != "manual" && goesBack(v, from, latest, keptVersions) {
				s.GameUpdate, manual = "manual", true
			}
			return nil
		})
		if err != nil {
			manual = false
			p.Panelf("Switched, but the new version number couldn't be saved: %v", err)
		}
		a.Store.Audit(user, "game.switch", sv.Name, map[string]string{"from": orUnknown(from), "to": v, "kept": kept.Name})
		p.Panelf("Switched to %s. %s is kept in backups/%s", v, orUnknown(from), kept.Name)
		if manual {
			p.Panelf("Automatic game updates are off now, so the next restart doesn't install %s again", orLatest(latest))
		}
		_ = p.SetUpdating(false)
		res := map[string]any{"version": v, "kept": kept.Name, "updatesOff": manual}
		if wasUp {
			if err := a.startAgain(id, p, gen); err != nil {
				return res, err
			}
		}
		return res, nil
	})
}

// SetKeepVersions changes how many game versions a server keeps, deleting the oldest ones over the new limit (the
// installed version's own backup doesn't count, as in an update or switch). While an update or switch runs on the
// server nothing is deleted (it may be using a backup); the next update or switch applies the new limit.
func (a *App) SetKeepVersions(id string, n int) {
	if a.Jobs.Active(id) != nil {
		return
	}
	if sv, ok := a.Store.Server(id); ok {
		release.Prune(sv.Dir, n, orUnknown(runningVersion(sv, a.Proc(id))))
	}
}

// ---------- Scheduler ----------

// Run starts the background loops. It returns when ctx ends.
func (a *App) Run(ctx context.Context) {
	go a.every(ctx, LoopVersionCheck, 30*time.Minute, 5*time.Second, a.checkVersions)
	go a.every(ctx, LoopLatchReport, 15*time.Minute, 20*time.Second, a.report)
	go a.every(ctx, LoopScriptUpdates, 30*time.Minute, 2*time.Minute, a.autoScripts)
	go a.every(ctx, LoopScheduler, 30*time.Second, 30*time.Second, a.schedule)
	go a.every(ctx, LoopCollector, metrics.Interval, metrics.Interval, a.collect)
	go a.deliverLoop(ctx)
	go a.every(ctx, LoopStatusBoards, time.Minute, 20*time.Second, a.updateBoards)
	go a.every(ctx, LoopMetricsSave, 5*time.Minute, 5*time.Minute, func(context.Context) { a.loopFailed(LoopMetricsSave, a.Metrics.Save()) })
	<-ctx.Done()
}

// every runs fn every period (the first time after first), noting each run for the Diagnostics page.
func (a *App) every(ctx context.Context, id string, period, first time.Duration, fn func(context.Context)) {
	a.loops.register(id, period, first, time.Now())
	t := time.NewTimer(first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.loops.begin(id, time.Now())
			func() {
				defer func() {
					if r := recover(); r != nil {
						a.Logf("background task panicked: %v", r)
						a.loops.fail(id, fmt.Sprintf("it stopped with an internal error: %v", r), time.Now())
					}
				}()
				fn(ctx)
			}()
			a.loops.end(id, time.Now())
			t.Reset(period)
		}
	}
}

// schedMu guards lastFired and warned: the scheduler uses them, and removing a server clears its entries.
var (
	schedMu sync.Mutex
	// lastFired is the time of the restart each server last went through (run or skipped), so it is handled once.
	lastFired = map[string]time.Time{}
)

type dueRestart struct {
	sv store.Server
	Occurrence
}

// restartSkipped notes a restart that didn't run, in the console and the activity log.
func (a *App) restartSkipped(sv store.Server, o Occurrence) {
	at := o.At.Format("15:04")
	if o.Skip == SkipRecent {
		a.Proc(sv.ID).Panelf("Scheduled restart at %s skipped: the server started less than %d hour(s) before it", at, sv.RestartMinUptime)
	} else {
		a.Proc(sv.ID).Panelf("Scheduled restart at %s skipped, as asked", at)
	}
	a.Store.Audit("scheduler", "server.restartSkipped", sv.Name, map[string]string{"at": at, "reason": o.Skip})
}

// schedWindow is where the scheduler starts looking for restarts that are due: it ticks every 30 seconds, so a
// minute back, but never at or before the panel started. A restart that ran (or was skipped) just before a panel
// restart, such as the one that installed a panel update, isn't run a second time.
func schedWindow(now, panelStarted time.Time) time.Time {
	after := now.Add(-time.Minute)
	if panelStarted.After(after) {
		return panelStarted.In(now.Location())
	}
	return after
}

// schedule runs daily and one-off restarts, and what waits for a server to empty. A restart is also when a deferred
// game or panel update is applied.
func (a *App) schedule(ctx context.Context) {
	now := time.Now()
	a.warnRestarts(now)
	var due []dueRestart
	schedMu.Lock()
	for _, sv := range a.Store.Servers() {
		list := occurrences(sv, schedWindow(now, a.started), now, a.runningSince(sv.ID))
		if len(list) > 0 {
			o := list[len(list)-1]
			if !lastFired[sv.ID].Equal(o.At) {
				lastFired[sv.ID] = o.At
				if o.Skip != "" {
					a.restartSkipped(sv, o)
				} else {
					due = append(due, dueRestart{sv, o})
				}
			}
		}
		// A one-off restart and a skip are used up once their time passes, whether or not the server was running.
		if (!sv.RestartOnce.IsZero() && !sv.RestartOnce.After(now)) || (!sv.SkipRestart.IsZero() && !sv.SkipRestart.After(now)) {
			a.saved("a used one-off restart", a.Store.UpdateServer(sv.ID, func(x *store.Server) error {
				if !x.RestartOnce.IsZero() && !x.RestartOnce.After(now) {
					x.RestartOnce = time.Time{}
				}
				if !x.SkipRestart.IsZero() && !x.SkipRestart.After(now) {
					x.SkipRestart = time.Time{}
				}
				return nil
			}))
		}
	}
	schedMu.Unlock()
	for _, d := range due {
		sv := d.sv
		p := a.Proc(sv.ID)
		st := p.Status()
		if st.State != supervisor.Running {
			continue
		}
		if d.Kind == RestartScheduled && sv.RestartWhenEmpty && !a.waits.empty(sv.ID, st.StartedAt, now) {
			a.waitRestart(sv, d.At, now)
			continue
		}
		phrase := ""
		if d.Kind == RestartOnce {
			p.Panelf("One-off restart")
			phrase = "server.restart.once"
		} else {
			p.Panelf("Scheduled restart")
		}
		fields := []notify.Field{{Label: "f.time", Value: d.At.Format("15:04")}}
		if pl := st.Players; pl != nil {
			fields = append(fields, notify.Field{Label: "f.players", Value: fmt.Sprint(*pl)})
		}
		a.Notify(notify.Event{Kind: "server.restart", Phrase: phrase, ServerID: sv.ID, Server: sv.Name, Link: "/servers/" + sv.ID, Fields: fields})
		if a.restartNow(ctx, sv, "scheduler", d.Kind == RestartScheduled, true) {
			return // every server comes back after the panel restarts
		}
	}
	if a.runWaits(ctx, now) {
		return
	}
	if !a.Jobs.Busy() && a.selfUpdateDue("", now) {
		a.applySelfUpdate(ctx)
	}
}
