// Package supervisor runs game server processes: start, graceful stop ("quit" on stdin, then kill after 30 s),
// console input, live and daily log files, crash restarts with backoff and a health check on the game port.
package supervisor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/heylatch/latchadmin/internal/windeps"
)

type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Running  State = "running"
	Stopping State = "stopping"
	Crashed  State = "crashed"
	Updating State = "updating" // set by the app while a game update runs
)

// Spec is how to launch a server. It is resolved again for every (re)start, so edited env takes effect.
type Spec struct {
	Exe  string
	Dir  string
	Env  []string
	Port int
}

type Line struct {
	N    int64     `json:"n"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	Src  string    `json:"src"` // "out", "err", "panel" (lines written by LatchAdmin itself)
}

type Health struct {
	At         time.Time `json:"at"`
	OK         bool      `json:"ok"`
	ModName    string    `json:"modName,omitempty"`
	ModVersion string    `json:"modVersion,omitempty"`
	MaxPlayers int       `json:"maxPlayers,omitempty"`
	Password   bool      `json:"passwordRequired,omitempty"`
}

type Status struct {
	State     State     `json:"state"`
	PID       int       `json:"pid,omitempty"`
	StartedAt time.Time `json:"startedAt,omitempty"`
	ReadyAt   time.Time `json:"readyAt,omitempty"`
	Crashes   int       `json:"crashes"`
	LastExit  string    `json:"lastExit,omitempty"`
	NextStart time.Time `json:"nextStart,omitempty"` // crash restart scheduled
	Health    *Health   `json:"health,omitempty"`
	MemBytes  uint64    `json:"memBytes,omitempty"`
	CPU       float64   `json:"cpu,omitempty"` // percent of one core, averaged since the last sample
	// Players and MaxPlayers come from the console "status" command; nil until read.
	Players    *int `json:"players,omitempty"`
	MaxPlayers int  `json:"maxPlayers,omitempty"`
	// CrashLoop is set when crash restarts stopped because the server kept crashing. A start clears it.
	CrashLoop *CrashLoop `json:"crashLoop,omitempty"`
	// LoadFailure is set when Windows couldn't load the server's binary (a DLL is missing). It isn't restarted
	// then, since nothing changes by itself. A start clears it.
	LoadFailure *windeps.Failure `json:"loadFailure,omitempty"`
}

// CrashLoop says why crash restarts stopped: Crashes crashes within Minutes minutes, the last one At.
type CrashLoop struct {
	Crashes int       `json:"crashes"`
	Minutes int       `json:"minutes"`
	At      time.Time `json:"at"`
}

// crashWindow remembers when the server crashed lately, to notice one that keeps crashing.
type crashWindow struct{ times []time.Time }

// add records a crash at now and returns how many crashes fall within window before it, this one included.
func (w *crashWindow) add(now time.Time, window time.Duration) int {
	cut := now.Add(-window)
	kept := w.times[:0]
	for _, t := range w.times {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	w.times = append(kept, now)
	return len(w.times)
}

func (w *crashWindow) reset() { w.times = nil }

// Command is a console command the server listed in "help".
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Proc is one game server.
type Proc struct {
	ID      string
	logDir  string
	resolve func() (Spec, error)
	// OnState is called (outside locks) after every state change.
	OnState func(State)
	// AutoRestart reports whether a crash restarts the server. Read when it exits, so a change applies to the
	// running server.
	AutoRestart func() bool
	// CanStart, when set, can refuse a start (the panel is shutting down).
	CanStart func() error
	// CrashLimit reports how many crashes within how long stop crash restarts (0 = no limit). Read at each crash,
	// like AutoRestart.
	CrashLimit func() (int, time.Duration)
	// explain tells why Windows couldn't load the binary, or nil for any other exit code (replaced in tests).
	explain func(code int, exe string) *windeps.Failure

	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	killer     killer
	st         Status
	exe        string // what was launched last
	stopping   bool
	done       chan struct{} // closed when the process has exited
	fin        chan struct{} // closed after exit handling, when the state is final
	restarting bool
	restartT   *time.Timer
	backoff    time.Duration
	crashes    crashWindow // recent crash times; a start clears them
	// stopGen counts stops asked for by a user. A restart or an update job that stopped the server starts it again
	// only if no one pressed Stop meanwhile.
	stopGen uint64
	cpuPrev cpuSample
	// modVersion is the version the server last reported on its game port. Unlike Health it outlives the process,
	// so a job that stopped the server still knows what ran.
	modVersion string

	cmu      sync.Mutex // one quiet query at a time
	capt     *capture
	commands []Command

	lmu    sync.Mutex
	lines  []Line
	next   int64
	subs   map[chan Line]struct{}
	logF   *os.File
	logDay string
	logOff bool // the server was removed: no new log files
}

const keepLines = 3000

var readyRe = regexp.MustCompile(`(?i)server successfully started`)

// New creates a stopped server. resolve builds its launch spec.
func New(id, logDir string, resolve func() (Spec, error)) *Proc {
	return &Proc{ID: id, logDir: logDir, resolve: resolve, st: Status{State: Stopped}, explain: windeps.Explain, subs: map[chan Line]struct{}{}}
}

func (p *Proc) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.st
	if s.Health != nil {
		h := *s.Health
		s.Health = &h
	}
	if s.CrashLoop != nil {
		l := *s.CrashLoop
		s.CrashLoop = &l
	}
	if s.LoadFailure != nil {
		f := *s.LoadFailure
		s.LoadFailure = &f
	}
	return s
}

func (p *Proc) setState(s State) {
	p.mu.Lock()
	p.st.State = s
	cb := p.OnState
	p.mu.Unlock()
	if cb != nil {
		cb(s)
	}
}

// SetUpdating marks the server busy with a game update (it must be stopped).
func (p *Proc) SetUpdating(on bool) error {
	p.mu.Lock()
	if on {
		if p.st.State != Stopped && p.st.State != Crashed {
			p.mu.Unlock()
			return errors.New("stop the server first")
		}
		p.cancelRestart()
		p.st.State = Updating
		p.st.CrashLoop, p.st.LoadFailure = nil, nil
	} else {
		// Only leave Updating: the server may already have been started again.
		if p.st.State != Updating {
			p.mu.Unlock()
			return nil
		}
		p.st.State = Stopped
	}
	state, cb := p.st.State, p.OnState
	p.mu.Unlock()
	if cb != nil {
		cb(state)
	}
	return nil
}

// Start launches the server. The crash count, the back-off and the crash-loop stop start over: this is a start,
// not a crash restart.
func (p *Proc) Start() error {
	if p.CanStart != nil {
		if err := p.CanStart(); err != nil {
			return err
		}
	}
	p.mu.Lock()
	if p.st.State != Stopped && p.st.State != Crashed {
		state := p.st.State
		p.mu.Unlock()
		return fmt.Errorf("server is %s", state)
	}
	p.cancelRestart()
	// Claim the start under the lock, so a crash-restart timer or a second click can't launch a second process.
	p.st.State = Starting
	p.st.Crashes, p.backoff, p.st.CrashLoop, p.st.LoadFailure = 0, 0, nil, nil
	p.crashes.reset()
	p.mu.Unlock()
	if err := p.launch(); err != nil {
		p.setState(Stopped)
		return err
	}
	return nil
}

// cancelRestart stops a pending crash restart; p.mu must be held.
func (p *Proc) cancelRestart() {
	if p.restartT != nil {
		p.restartT.Stop()
		p.restartT = nil
	}
	p.st.NextStart = time.Time{}
}

func (p *Proc) launch() error {
	spec, err := p.resolve()
	if err != nil {
		p.Panelf("Can't start: %v", err)
		return err
	}
	cmd := exec.Command(spec.Exe)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	setProcAttr(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		if notExecutable(err) {
			err = fmt.Errorf("the server binary isn't executable; LatchAdmin set it but check the file system (chmod +x %s): %w", spec.Exe, err)
		}
		p.Panelf("Can't start: %v", err)
		return err
	}
	k, err := track(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	done := make(chan struct{})
	fin := make(chan struct{})
	p.mu.Lock()
	p.cmd, p.exe, p.stdin, p.killer, p.done, p.fin, p.stopping = cmd, spec.Exe, stdin, k, done, fin, false
	p.st = Status{State: Starting, PID: cmd.Process.Pid, StartedAt: time.Now(), Crashes: p.st.Crashes}
	p.cpuPrev = cpuSample{}
	cb := p.OnState
	p.mu.Unlock()
	if cb != nil {
		cb(Starting)
	}
	p.Panelf("Started %s (PID %d)", filepath.Base(spec.Exe), cmd.Process.Pid)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); p.pump(stdout, "out") }()
	go func() { defer wg.Done(); p.pump(stderr, "err") }()
	go p.healthLoop(spec.Port, done)
	go func() {
		wg.Wait()
		err := cmd.Wait()
		close(done)
		p.exited(err)
		close(fin) // the state is final (Stopped or Crashed) once fin is closed
	}()
	return nil
}

func (p *Proc) exited(err error) {
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	}
	p.handleExit(code, time.Now())
}

// handleExit records how the process ended and schedules a crash restart if one is due.
func (p *Proc) handleExit(code int, now time.Time) {
	p.mu.Lock()
	wasStopping, exe := p.stopping, p.exe
	uptime := now.Sub(p.st.StartedAt)
	if p.killer != nil {
		p.killer.Close()
	}
	p.cmd, p.stdin, p.killer = nil, nil, nil
	p.st.PID = 0
	p.st.Health = nil
	p.st.Players = nil
	p.st.LastExit = fmt.Sprintf("exit code %d", code)
	p.mu.Unlock()

	// A requested stop is a stop whatever the exit code (on Linux the engine exits 139 after a clean "quit").
	if wasStopping {
		p.Panelf("Server stopped")
		p.setState(Stopped)
		return
	}
	p.Panelf("Server exited unexpectedly (exit code %d)", code)
	autoRestart := p.AutoRestart != nil && p.AutoRestart() // read now, not at launch: the setting may have changed
	failure := p.explain(code, exe)
	if failure != nil {
		autoRestart = false
	}
	limit, window := 0, time.Duration(0)
	if p.CrashLimit != nil {
		limit, window = p.CrashLimit()
	}
	p.mu.Lock()
	p.st.Crashes++
	if uptime > 10*time.Minute || p.backoff == 0 {
		p.backoff = 10 * time.Second
	} else {
		p.backoff = min(p.backoff*2, 5*time.Minute)
	}
	wait := p.backoff
	p.st.State = Crashed
	if failure != nil {
		p.st.LoadFailure = failure
		p.st.LastExit += ": " + failure.Short()
	}
	// A server that quit by itself with code 0 (someone typed "quit" in the console) didn't crash: it's restarted
	// as before but doesn't count towards the limit.
	var loop *CrashLoop
	if code != 0 && limit > 0 {
		if n := p.crashes.add(now, window); autoRestart && n >= limit {
			loop = &CrashLoop{Crashes: n, Minutes: int(window / time.Minute), At: now}
			p.st.CrashLoop = loop
			autoRestart = false
		}
	}
	if autoRestart {
		p.scheduleRestart(wait)
	}
	cb := p.OnState
	p.mu.Unlock()
	switch {
	case failure != nil:
		p.Panelf("%s. LatchAdmin doesn't restart it by itself until then", failure.Advice())
	case loop != nil:
		p.Panelf("Crashed %d times in %d minutes, so it won't be restarted again. Fix the cause, then start it", loop.Crashes, loop.Minutes)
	case autoRestart:
		p.Panelf("Restarting in %s", wait.Round(time.Second))
	}
	if cb != nil {
		cb(Crashed)
	}
}

// scheduleRestart starts the server again after wait unless something else changed its state; p.mu must be held.
func (p *Proc) scheduleRestart(wait time.Duration) {
	p.st.NextStart = time.Now().Add(wait)
	p.restartT = time.AfterFunc(wait, func() {
		// Auto-restart may have been turned off while waiting, or the panel may be shutting down.
		allowed := p.AutoRestart != nil && p.AutoRestart()
		if allowed && p.CanStart != nil {
			allowed = p.CanStart() == nil
		}
		p.mu.Lock()
		p.restartT = nil
		p.st.NextStart = time.Time{}
		if p.st.State != Crashed || !allowed {
			p.mu.Unlock()
			return
		}
		p.st.State = Starting // claimed, as in Start
		p.mu.Unlock()
		if err := p.launch(); err != nil {
			// The binary may be missing or locked for a moment: try again later instead of staying down.
			p.mu.Lock()
			p.st.State = Crashed
			p.backoff = min(p.backoff*2, 5*time.Minute)
			next := p.backoff
			p.scheduleRestart(next)
			p.mu.Unlock()
			p.Panelf("Restart failed; trying again in %s", next.Round(time.Second))
		}
	})
}

// Stop is a user's stop: it asks the server to quit (see halt) and is remembered, so a restart or an update job
// that is under way doesn't start the server again afterwards. During an update only that is recorded.
func (p *Proc) Stop() error {
	p.mu.Lock()
	p.stopGen++
	updating := p.st.State == Updating
	p.mu.Unlock()
	if updating {
		p.Panelf("The server will stay stopped after the update")
		return nil
	}
	return p.halt()
}

// StopGen counts user stops. Compare it before and after stopping the server for a job to see whether a user
// pressed Stop in between.
func (p *Proc) StopGen() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stopGen
}

// Halt stops the server for a job that starts it again afterwards (it isn't recorded as a user's stop).
func (p *Proc) Halt() error { return p.halt() }

// halt asks the server to quit and kills it if it hasn't after 30 seconds.
func (p *Proc) halt() error {
	p.mu.Lock()
	p.cancelRestart()
	if p.cmd == nil {
		crashed := p.st.State == Crashed
		p.st.CrashLoop, p.st.LoadFailure = nil, nil
		p.mu.Unlock()
		if crashed {
			p.setState(Stopped) // through setState, so "was running" and the stop event are recorded
		}
		return nil
	}
	p.stopping = true
	p.st.State = Stopping
	stdin, fin, k, cb := p.stdin, p.fin, p.killer, p.OnState
	p.mu.Unlock()
	if cb != nil {
		cb(Stopping)
	}
	p.Panelf("Stopping: sent \"quit\"")
	_, _ = io.WriteString(stdin, "quit\n")
	select {
	case <-fin:
	case <-time.After(30 * time.Second):
		p.Panelf("Server didn't stop within 30 seconds; killing it")
		_ = k.Kill()
		<-fin
	}
	return nil
}

// Restart stops and starts the server. If a user presses Stop while it stops, it stays stopped.
func (p *Proc) Restart() error {
	p.mu.Lock()
	p.restarting = true
	gen := p.stopGen
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.restarting = false
		p.mu.Unlock()
	}()
	if err := p.halt(); err != nil {
		return err
	}
	if p.StopGen() != gen {
		return nil
	}
	return p.Start()
}

// Kill ends the server at once, without asking it to quit (a second Ctrl+C while the panel shuts down).
func (p *Proc) Kill() {
	p.mu.Lock()
	p.cancelRestart()
	k := p.killer
	if k != nil {
		p.stopping = true
	}
	p.mu.Unlock()
	if k != nil {
		_ = k.Kill()
	}
}

// CloseLog closes the console log file (the server is being removed from the panel).
func (p *Proc) CloseLog() {
	p.lmu.Lock()
	defer p.lmu.Unlock()
	if p.logF != nil {
		p.logF.Close()
	}
	p.logF, p.logDay, p.logOff = nil, "", true
}

// ReportedVersion is the version the server last reported on its game port ("" when it never answered), also
// after it stopped.
func (p *Proc) ReportedVersion() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.modVersion
}

// Restarting reports whether a restart (stop then start) is under way.
func (p *Proc) Restarting() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.restarting
}

// CleanCommand is a console command as Send passes it to the server: one line without blanks around it and without
// control characters. Log what it returns, not what was typed.
func CleanCommand(command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" || len(command) > 1000 || strings.ContainsFunc(command, func(r rune) bool { return r != '\t' && unicode.IsControl(r) }) {
		return "", errors.New("invalid command")
	}
	return command, nil
}

// Send writes one console command to the server.
func (p *Proc) Send(command string) error {
	command, err := CleanCommand(command)
	if err != nil {
		return err
	}
	p.mu.Lock()
	stdin := p.stdin
	p.mu.Unlock()
	if stdin == nil {
		return errors.New("server is not running")
	}
	p.emit(Line{Text: "> " + command, Src: "panel"})
	_, err = io.WriteString(stdin, command+"\n")
	return err
}

func (p *Proc) pump(r io.Reader, src string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		text := strings.TrimRight(sc.Text(), "\r")
		if readyRe.MatchString(text) {
			p.mu.Lock()
			wasStarting := p.st.State == Starting
			if wasStarting {
				p.st.ReadyAt = time.Now()
			}
			p.mu.Unlock()
			if wasStarting {
				p.setState(Running)
			}
		}
		if p.captured(text) {
			continue
		}
		p.emit(Line{Text: text, Src: src})
	}
	if sc.Err() != nil {
		p.emit(Line{Text: "[LatchAdmin] Output line too long; the rest of this output is skipped", Src: "panel"})
		_, _ = io.Copy(io.Discard, r)
	}
}

// Panelf writes a line from LatchAdmin into the server's console.
func (p *Proc) Panelf(format string, a ...any) {
	p.emit(Line{Text: "[LatchAdmin] " + fmt.Sprintf(format, a...), Src: "panel"})
}

func (p *Proc) emit(l Line) {
	p.lmu.Lock()
	defer p.lmu.Unlock()
	p.next++
	l.N, l.At = p.next, time.Now()
	p.lines = append(p.lines, l)
	if len(p.lines) > keepLines {
		p.lines = p.lines[len(p.lines)-keepLines:]
	}
	p.writeLog(l)
	for ch := range p.subs {
		select {
		case ch <- l:
		default: // slow reader: it will see a gap ("n" jumps) and can reload
		}
	}
}

// Subscribe returns the recent lines and a channel of new ones. Call cancel when done.
func (p *Proc) Subscribe() ([]Line, <-chan Line, func()) {
	ch := make(chan Line, 512)
	p.lmu.Lock()
	recent := append([]Line(nil), p.lines...)
	p.subs[ch] = struct{}{}
	p.lmu.Unlock()
	return recent, ch, func() {
		p.lmu.Lock()
		delete(p.subs, ch)
		p.lmu.Unlock()
	}
}

func (p *Proc) writeLog(l Line) {
	if p.logOff {
		return
	}
	day := l.At.Format("2006-01-02")
	if p.logF == nil || p.logDay != day {
		if p.logF != nil {
			p.logF.Close()
		}
		_ = os.MkdirAll(p.logDir, 0o755)
		f, err := os.OpenFile(filepath.Join(p.logDir, day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			p.logF = nil
			return
		}
		p.logF, p.logDay = f, day
		go pruneLogs(p.logDir, 14)
	}
	fmt.Fprintf(p.logF, "%s %s\n", l.At.Format("15:04:05.000"), l.Text)
}

func pruneLogs(dir string, days int) {
	entries, _ := os.ReadDir(dir)
	cut := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	for _, e := range entries {
		if n := e.Name(); strings.HasSuffix(n, ".log") && n[:len(n)-4] < cut {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}

// LogDir is where daily console logs are written.
func (p *Proc) LogDir() string { return p.logDir }

var healthClient = &http.Client{Timeout: 5 * time.Second}

// healthLoop asks the game port for its info JSON (MafiaHub servers answer GET / on the game port over TCP).
func (p *Proc) healthLoop(port int, done <-chan struct{}) {
	if port <= 0 {
		return
	}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		h := probe(port)
		p.mu.Lock()
		p.st.Health = &h
		if h.OK && h.ModVersion != "" {
			p.modVersion = h.ModVersion
		}
		if h.MaxPlayers > 0 && p.st.MaxPlayers == 0 {
			p.st.MaxPlayers = h.MaxPlayers
		}
		promote := h.OK && p.st.State == Starting
		if promote {
			p.st.ReadyAt = time.Now()
		}
		p.mu.Unlock()
		if promote {
			p.setState(Running)
		}
	}
}

func probe(port int) Health { return Probe(port, 5*time.Second) }

// Probe asks a game port on this machine for its info JSON, giving up after timeout. OK is false when nothing
// answered or the answer wasn't the info JSON.
func Probe(port int, timeout time.Duration) Health {
	h := Health{At: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/", port), nil)
	res, err := healthClient.Do(req)
	if err != nil {
		return h
	}
	defer res.Body.Close()
	var body struct {
		ModName    string `json:"mod_name"`
		ModVersion string `json:"mod_version"`
		MaxPlayers int    `json:"max_players"`
		Password   bool   `json:"password_required"`
	}
	if res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body) == nil {
		h.OK, h.ModName, h.ModVersion, h.MaxPlayers, h.Password = true, body.ModName, body.ModVersion, body.MaxPlayers, body.Password
	}
	return h
}

// sample returns memory and CPU use; p.mu must be held.
func (p *Proc) sample() (uint64, float64) {
	if p.cmd == nil || p.cmd.Process == nil {
		return 0, 0
	}
	s, err := readSample(p.cmd.Process.Pid, p.killer)
	if err != nil {
		return 0, 0
	}
	cpu := 0.0
	if !p.cpuPrev.at.IsZero() {
		wall := s.at.Sub(p.cpuPrev.at).Seconds()
		if wall > 0 {
			cpu = (s.cpu - p.cpuPrev.cpu).Seconds() / wall * 100
		}
	}
	p.cpuPrev = s
	return s.mem, cpu
}

type cpuSample struct {
	at  time.Time
	cpu time.Duration
	mem uint64
}

// killer ends a server and everything it started.
type killer interface {
	Kill() error
	Close()
}
