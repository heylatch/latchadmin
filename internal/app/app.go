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
	"github.com/heylatch/latchadmin/internal/games"
	"github.com/heylatch/latchadmin/internal/metrics"
	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/release"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

type App struct {
	Store   *store.Store
	DataDir string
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
	notes       chan notify.Event
	boardMu     sync.Mutex // one status board update at a time, so a board never gets two messages
	resmon      resmonStore
	notices     noticeHub
	waits       waitHub // player counts, and work waiting for servers to empty
	alerts      alertHub
	loops       loopTracker
	started     time.Time
	// BridgeURL is the loopback address the latchadmin bridge resource asks for notices. Set by main.
	BridgeURL string
	// Restart is called after a self-update is swapped in. Set by main.
	Restart func(exe string)
	// PanelPort is the port the web panel listens on (a game server can't use it). Set by main.
	PanelPort int
}

func New(dataDir string) (*App, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if err := secret.Init(dataDir); err != nil {
		return nil, err
	}
	st, err := store.Open(dataDir)
	if err != nil {
		return nil, err
	}
	a := &App{Store: st, DataDir: dataDir, procs: map[string]*supervisor.Proc{}, Jobs: newJobs(), Logf: log.Printf, Metrics: metrics.Open(filepath.Join(dataDir, "metrics.json.gz")), notes: make(chan notify.Event, 200), started: time.Now()}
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
		_ = a.Store.UpdateServer(id, func(sv *store.Server) error { sv.WasRunning = true; return nil })
		return nil
	}
	return err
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
		st := a.Proc(id).Status()
		a.Metrics.AddEvent(id, "crash", st.LastExit)
		restart := "@noRestart"
		if !st.NextStart.IsZero() {
			restart = "@restartIn|in=" + time.Until(st.NextStart).Round(time.Second).String()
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
		_ = a.Store.UpdateServer(id, func(sv *store.Server) error { sv.WasRunning = true; return nil })
	case supervisor.Stopped:
		_ = a.Store.UpdateServer(id, func(sv *store.Server) error { sv.WasRunning = false; return nil })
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

// Boot starts servers marked to start with the panel or that were running when it stopped.
func (a *App) Boot() {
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

// Shutdown stops every server gracefully. Their "was running" mark is kept, so they come back with the panel.
func (a *App) Shutdown() {
	// From here on nothing new starts: no job, no server.
	a.mu.Lock()
	a.closing = true
	a.mu.Unlock()
	a.Jobs.close()
	// An install or game update half done would leave a broken server folder.
	a.Jobs.Wait(10 * time.Minute)
	a.mu.Lock()
	a.shuttingDown = true
	procs := make([]*supervisor.Proc, 0, len(a.procs))
	for _, p := range a.procs {
		procs = append(procs, p)
	}
	a.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range procs {
		wg.Add(1)
		go func(p *supervisor.Proc) { defer wg.Done(); _ = p.Stop() }(p)
	}
	wg.Wait()
	a.boardsOffline()
	_ = a.Metrics.Save()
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
		wasUp := p.Status().State == supervisor.Running || p.Status().State == supervisor.Starting
		if wasUp {
			j.Set("stop", 0, 0)
			_ = p.Halt()
		}
		if err := p.SetUpdating(true); err != nil {
			return nil, err
		}
		defer p.SetUpdating(false)
		p.Panelf("Updating %s %s → %s", g.Label, sv.Version, version)
		v, backup, err := release.Update(ctx, g, sv.Dir, orUnknown(sv.Version), release.Options{Version: version, Keep: sv.KeepVersions, Progress: func(pr release.Progress) { j.Set(pr.Stage, pr.Done, pr.Total) }})
		if err != nil {
			p.Panelf("Update failed: %v", err)
			a.waits.gameResult(id, version, false)
			if sv.GameUpdate == "empty" && version != "" {
				p.Panelf("Game update %s isn't tried again when the server empties. Press Update on the Updates tab to try again.", version)
			}
			a.Store.Audit(user, "game.updateFailed", sv.Name, map[string]string{"error": err.Error()})
			// The error can name folders on this machine; Discord gets a pointer to the console instead.
			a.Notify(notify.Event{Kind: "game.failed", ServerID: id, Server: sv.Name, Link: "/servers/" + id + "/updates", Fields: []notify.Field{{Label: "f.installed", Value: sv.Version}, {Label: "f.target", Value: version}, {Label: "f.error", Value: "@seeConsole"}}})
			// The previous version is still in place: bring the server back if it was running.
			_ = p.SetUpdating(false)
			if wasUp {
				if serr := a.startAgain(id, p, gen); serr != nil {
					p.Panelf("Couldn't start the server again: %v", serr)
				}
			}
			return nil, err
		}
		_ = a.Store.UpdateServer(id, func(s *store.Server) error { s.Version = v; return nil })
		a.waits.gameResult(id, v, true)
		a.Store.Audit(user, "game.update", sv.Name, map[string]string{"from": sv.Version, "to": v, "backup": backup.Name})
		a.Notify(notify.Event{Kind: "game.updated", ServerID: id, Server: sv.Name, Link: "/servers/" + id + "/updates", Vars: map[string]string{"version": v}, Fields: []notify.Field{{Label: "f.previous", Value: orUnknown(sv.Version)}, {Label: "f.version", Value: v}, {Label: "f.backup", Value: backup.Name}}})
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

// SwitchVersion installs a game version kept in backups/ (see release.Switch). A running server is stopped and
// started again, unless someone presses Stop meanwhile. withData also puts back server.json and data/ as they were
// when that version was replaced. Switching to a version older than the latest turns automatic game updates off,
// or the next restart would install the latest again.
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
	var extra []string
	if sv.Exe != "" {
		extra = append(extra, filepath.Base(sv.Exe))
	}
	if g, ok := games.ByID(sv.Game); ok {
		extra = append(extra, g.ExeNames()...)
	}
	return a.Jobs.Start("gameUpdate", id, func(ctx context.Context, j *Job) (any, error) {
		p := a.Proc(id)
		gen := p.StopGen()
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
		p.Panelf("Switching %s → %s", orUnknown(sv.Version), target)
		kept, v, err := release.Switch(sv.Dir, name, orUnknown(sv.Version), extra, sv.KeepVersions, withData)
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
		manual := false
		latest := a.latestGame(sv.Game)
		_ = a.Store.UpdateServer(id, func(s *store.Server) error {
			if v != "unknown" {
				s.Version = v
			}
			if s.GameUpdate != "" && s.GameUpdate != "manual" && latest != "" && validVersion.MatchString(v) && compare(latest, v) > 0 {
				s.GameUpdate, manual = "manual", true
			}
			return nil
		})
		a.Store.Audit(user, "game.switch", sv.Name, map[string]string{"from": orUnknown(sv.Version), "to": v, "kept": kept.Name})
		p.Panelf("Switched to %s. %s is kept in backups/%s", v, orUnknown(sv.Version), kept.Name)
		if manual {
			p.Panelf("Automatic game updates are off now, so the next restart doesn't install %s again", latest)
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

// SetKeepVersions changes how many game versions a server keeps, deleting the oldest ones over the new limit. While
// an update or switch runs on the server nothing is deleted (it may be using a backup); the next update or switch
// applies the new limit.
func (a *App) SetKeepVersions(id string, n int) {
	if a.Jobs.Active(id) != nil {
		return
	}
	if sv, ok := a.Store.Server(id); ok {
		release.Prune(sv.Dir, n)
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
			_ = a.Store.UpdateServer(sv.ID, func(x *store.Server) error {
				if !x.RestartOnce.IsZero() && !x.RestartOnce.After(now) {
					x.RestartOnce = time.Time{}
				}
				if !x.SkipRestart.IsZero() && !x.SkipRestart.After(now) {
					x.SkipRestart = time.Time{}
				}
				return nil
			})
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
