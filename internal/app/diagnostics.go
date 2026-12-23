package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/heylatch/latchadmin/internal/buildinfo"
	"github.com/heylatch/latchadmin/internal/games"
	"github.com/heylatch/latchadmin/internal/metrics"
	"github.com/heylatch/latchadmin/internal/release"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// Diagnostics: checks that help find why a server can't be reached or a background task fails. They run when the
// Diagnostics page asks (never on a timer, never for Latch), each with a short timeout, and only look at this
// machine. The support summary is plain text the owner copies themselves; it is redacted so it can be pasted in a
// public channel.

const (
	probeTimeout = 2 * time.Second
	// bridgeGrace is how long after a start the bridge resource may take to connect before it's pointed out.
	bridgeGrace = 2 * time.Minute
	// recentErrors is how far back the error list reaches.
	recentErrors = 7 * 24 * time.Hour
)

// Diagnostics is what the Diagnostics page shows.
type Diagnostics struct {
	At      time.Time    `json:"at"`
	Panel   PanelDiag    `json:"panel"`
	Loops   []LoopStatus `json:"loops"`
	Servers []ServerDiag `json:"servers"`
	// Firewall is which kind of firewall commands fit this machine: "windows" or "linux".
	Firewall string        `json:"firewall"`
	Errors   []RecentError `json:"errors"`
	// Summary is the "Copy for support" text: no secrets, tokens, env values, user names or folder paths.
	Summary string `json:"summary"`
}

type PanelDiag struct {
	Version   string    `json:"version"`
	OS        string    `json:"os"`
	Arch      string    `json:"arch"`
	StartedAt time.Time `json:"startedAt"`
	WebPort   int       `json:"webPort,omitempty"`
	// Drive is the label of the drive the data folder is on ("C:", "/", "sdb1"), never the folder.
	Drive     string `json:"drive,omitempty"`
	DiskFree  uint64 `json:"diskFree"`
	DiskTotal uint64 `json:"diskTotal"`
	DiskKnown bool   `json:"diskKnown"`
}

type ServerDiag struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Game      string `json:"game"`
	GameName  string `json:"gameName"`
	Version   string `json:"version,omitempty"`
	State     string `json:"state"`
	Crashes   int    `json:"crashes"`
	CrashLoop bool   `json:"crashLoop"`
	LastExit  string `json:"lastExit,omitempty"`
	// Port is the panel's setting; ConfigPort is server.json's (0 when it has none). GamePort is the one the game
	// uses: server.json's when set.
	Port       int    `json:"port"`
	ConfigPort int    `json:"configPort"`
	GamePort   int    `json:"gamePort"`
	Config     string `json:"config"` // ok, missing, invalid, noPort
	// Clashes are other servers (or the panel itself) set to the same port.
	Clashes []PortClash `json:"clashes"`
	Files   string      `json:"files"` // ok, noFolder, noExe
	// Answer is whether the game port answered GET / ("ok", "noAnswer"); empty when the server isn't running.
	Answer string `json:"answer,omitempty"`
	// TCP and UDP say whether the port could be taken while the server is stopped: "free", "inUse", "reserved"
	// (Windows keeps it); empty when not checked.
	TCP      string   `json:"tcp,omitempty"`
	UDP      string   `json:"udp,omitempty"`
	Token    bool     `json:"token"`
	Bridge   string   `json:"bridge"` // connected, waiting, off, notRunning, nextStart
	Resmon   string   `json:"resmon"` // yes, no, unknown
	Issues   []Issue  `json:"issues"`
	Firewall []string `json:"firewall"`
}

// PortClash is another user of a server's port. A server the user can't see has no id or name.
type PortClash struct {
	Port     int    `json:"port"`
	ServerID string `json:"serverId,omitempty"`
	Name     string `json:"name,omitempty"`
	Panel    bool   `json:"panel,omitempty"` // the LatchAdmin web panel itself
	Hidden   bool   `json:"hidden,omitempty"`
}

// Issue is one problem found, as a key the page translates and the values it needs.
type Issue struct {
	Key   string `json:"key"`
	Port  int    `json:"port,omitempty"`
	Proto string `json:"proto,omitempty"`
	With  string `json:"with,omitempty"` // the other user of the port, or the missing files
}

// RecentError is one error from the last days: a background task's last error or a failed game update.
type RecentError struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"` // a loop id, or "gameUpdate"
	Server string    `json:"server,omitempty"`
	Text   string    `json:"text"`
}

// Diagnose runs every check. can reports whether the user may see a server; all is true when they see every one
// (servers they can't see are left out, and named nowhere).
func (a *App) Diagnose(ctx context.Context, can func(id string) bool, all bool) Diagnostics {
	now := time.Now()
	d := Diagnostics{At: now.UTC(), Loops: a.loops.snapshot(now), Firewall: firewallKind(runtime.GOOS), Servers: []ServerDiag{}, Errors: []RecentError{}}
	d.Panel = PanelDiag{Version: buildinfo.Version, OS: runtime.GOOS, Arch: runtime.GOARCH, StartedAt: a.started.UTC(), WebPort: a.PanelPort}
	if drv, ok := metrics.DriveOf(a.DataDir); ok {
		d.Panel.Drive = drv.Label
	}
	d.Panel.DiskFree, d.Panel.DiskTotal, d.Panel.DiskKnown = metrics.DiskFree(a.DataDir)

	servers := a.Store.Servers()
	var users []portUser
	if a.PanelPort > 0 {
		users = append(users, portUser{ID: panelPortUser, Ports: []int{a.PanelPort}})
	}
	configs := make(map[string]configInfo, len(servers))
	for _, sv := range servers {
		c := readConfigInfo(sv.Dir)
		configs[sv.ID] = c
		users = append(users, portUser{ID: sv.ID, Ports: []int{sv.Port, c.Port}})
	}
	clashes := portClashes(users)
	names := map[string]string{}
	states := map[string]supervisor.State{}
	for _, sv := range servers {
		names[sv.ID] = sv.Name
		states[sv.ID] = a.Proc(sv.ID).Status().State
	}

	var visible []store.Server
	for _, sv := range servers {
		if can(sv.ID) {
			visible = append(visible, sv)
		}
	}
	out := make([]ServerDiag, len(visible))
	var wg sync.WaitGroup
	for i, sv := range visible {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					a.Logf("diagnosing server %s panicked: %v", sv.ID, r)
				}
			}()
			out[i] = a.diagnoseServer(ctx, sv, configs[sv.ID], clashes[sv.ID], func(id string) (string, bool) { return names[id], can(id) }, states, now)
		}()
	}
	wg.Wait()
	d.Servers = out

	if !all {
		// Loop errors can name servers and status boards this user can't see, and folders on the machine.
		hidden := hiddenNames(visible, servers)
		red := a.newRedactor(servers)
		for i := range d.Loops {
			l := &d.Loops[i]
			if loopErrorHidden(l.ID, l.LastError, hidden) {
				l.LastError, l.ErrorAt = "", time.Time{}
			} else if l.LastError != "" {
				l.LastError = red.clean(l.LastError)
			}
		}
	}
	d.Errors = a.recentErrors(visible, all, servers, now)
	d.Summary = a.newRedactor(servers).summary(d)
	return d
}

const panelPortUser = "panel"

type configInfo struct {
	Port  int
	State string // ok, missing, invalid, noPort
}

// readConfigInfo reads the port from server.json and says what state the file is in.
func readConfigInfo(dir string) configInfo {
	raw, err := os.ReadFile(filepath.Join(dir, "server.json"))
	if err != nil {
		return configInfo{State: "missing"}
	}
	var c map[string]any
	if json.Unmarshal(raw, &c) != nil {
		return configInfo{State: "invalid"}
	}
	switch p := c["port"].(type) {
	case float64:
		if p >= 1 && p <= 65535 && p == float64(int(p)) {
			return configInfo{Port: int(p), State: "ok"}
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil && n >= 1 && n <= 65535 {
			return configInfo{Port: n, State: "ok"}
		}
	}
	return configInfo{State: "noPort"}
}

func (a *App) diagnoseServer(ctx context.Context, sv store.Server, c configInfo, clash []clashRef, other func(id string) (string, bool), states map[string]supervisor.State, now time.Time) ServerDiag {
	p := a.Proc(sv.ID)
	st := p.Status()
	d := ServerDiag{ID: sv.ID, Name: sv.Name, Game: sv.Game, Version: sv.Version, State: string(st.State), Crashes: st.Crashes, CrashLoop: st.CrashLoop != nil,
		LastExit: st.LastExit, Port: sv.Port, ConfigPort: c.Port, Config: c.State, Token: TokenSet(sv.Dir), Clashes: []PortClash{}, Issues: []Issue{}}
	if g, ok := games.ByID(sv.Game); ok {
		d.GameName = g.Label
	}
	if d.Version == "" && st.Health != nil {
		d.Version = st.Health.ModVersion
	}
	d.GamePort = sv.Port
	if c.Port > 0 {
		d.GamePort = c.Port
	}
	d.Firewall = firewallCommands(runtime.GOOS, d.GamePort)
	add := func(i Issue) { d.Issues = append(d.Issues, i) }

	// Files.
	d.Files = "ok"
	if fi, err := os.Stat(sv.Dir); err != nil || !fi.IsDir() {
		d.Files = "noFolder"
		add(Issue{Key: "noFolder"})
	} else if g, ok := games.ByID(sv.Game); ok {
		if _, err := release.FindExe(g, sv.Dir, sv.Exe); err != nil {
			d.Files = "noExe"
			add(Issue{Key: "noExe"})
		}
	}

	// server.json and ports.
	switch {
	case c.State == "invalid":
		add(Issue{Key: "configInvalid"})
	case c.Port > 0 && c.Port != sv.Port:
		add(Issue{Key: "portMismatch", Port: c.Port})
	}
	clashRunning := map[int]bool{}
	for _, cr := range clash {
		pc := PortClash{Port: cr.Port}
		with := ""
		switch {
		case cr.ID == panelPortUser:
			pc.Panel, with = true, "panel"
		default:
			if name, ok := other(cr.ID); ok {
				pc.ServerID, pc.Name, with = cr.ID, name, name
			} else {
				pc.Hidden, with = true, ""
			}
			if s := states[cr.ID]; s == supervisor.Running || s == supervisor.Starting || s == supervisor.Stopping {
				clashRunning[cr.Port] = true
			}
		}
		d.Clashes = append(d.Clashes, pc)
		add(Issue{Key: "portClash", Port: cr.Port, With: with})
	}

	running := st.State == supervisor.Running
	switch {
	case running && d.GamePort > 0:
		pctx, cancel := context.WithTimeout(ctx, probeTimeout)
		h := probeCtx(pctx, d.GamePort)
		cancel()
		if h.OK {
			d.Answer = "ok"
		} else {
			d.Answer = "noAnswer"
			add(Issue{Key: "noAnswer", Port: d.GamePort})
		}
	case (st.State == supervisor.Stopped || st.State == supervisor.Crashed) && st.NextStart.IsZero() && a.Jobs.Active(sv.ID) == nil && d.GamePort > 0:
		d.TCP, d.UDP = portFree("tcp", d.GamePort), portFree("udp", d.GamePort)
		for _, x := range []struct{ proto, state string }{{"TCP", d.TCP}, {"UDP", d.UDP}} {
			switch {
			case x.state == "reserved":
				add(Issue{Key: "portReserved", Port: d.GamePort, Proto: x.proto})
			case x.state == "inUse" && !clashRunning[d.GamePort]:
				// Another server of this panel holding it is already pointed out as a clash.
				add(Issue{Key: "portInUse", Port: d.GamePort, Proto: x.proto})
			}
		}
	}
	if d.CrashLoop {
		add(Issue{Key: "crashLoop"})
	}
	if f := st.LoadFailure; f != nil {
		switch {
		case f.VisualCpp:
			add(Issue{Key: "visualCpp"})
		case len(f.DLLs) > 0:
			add(Issue{Key: "dllMissing", With: strings.Join(f.DLLs, ", ")})
		default:
			add(Issue{Key: "dllUnknown"})
		}
	}

	switch {
	case sv.NoticesOff:
		d.Bridge = "off"
	case !running:
		d.Bridge = "notRunning"
	case !a.notices.isArmed(sv.ID):
		d.Bridge = "nextStart"
	case a.NoticesConnected(sv.ID):
		d.Bridge = "connected"
	default:
		d.Bridge = "waiting"
		since := st.ReadyAt
		if since.IsZero() {
			since = st.StartedAt
		}
		if !since.IsZero() && now.Sub(since) > bridgeGrace {
			add(Issue{Key: "bridgeWaiting"})
		}
	}
	d.Resmon = "unknown"
	if st.State == supervisor.Running || st.State == supervisor.Starting {
		d.Resmon = a.resmonSupport(sv.ID, st.StartedAt)
	}
	if !d.Token {
		add(Issue{Key: "noToken"})
	}
	return d
}

// probeCtx is supervisor.Probe bounded by ctx as well (the page's request may end first).
func probeCtx(ctx context.Context, port int) supervisor.Health {
	timeout := probeTimeout
	if dl, ok := ctx.Deadline(); ok {
		timeout = time.Until(dl)
	}
	if timeout <= 0 {
		return supervisor.Health{At: time.Now()}
	}
	return supervisor.Probe(port, timeout)
}

// portFree tries to take a port on every address for a moment: "free" when it could, "reserved" when Windows
// keeps it for itself (Hyper-V, WSL), "inUse" otherwise.
func portFree(proto string, port int) string {
	// One try at a time: two servers set to the same port, checked side by side, would see each other's try.
	bindMu.Lock()
	defer bindMu.Unlock()
	addr := net.JoinHostPort("0.0.0.0", strconv.Itoa(port))
	var err error
	if proto == "udp" {
		var c net.PacketConn
		if c, err = net.ListenPacket("udp4", addr); err == nil {
			_ = c.Close()
		}
	} else {
		var l net.Listener
		if l, err = net.Listen("tcp4", addr); err == nil {
			_ = l.Close()
		}
	}
	return bindResult(err)
}

var bindMu sync.Mutex

// wsaEACCES is what Windows answers for a port in a range it excluded (netsh int ipv4 show excludedportrange).
const wsaEACCES = syscall.Errno(10013)

func bindResult(err error) string {
	if err == nil {
		return "free"
	}
	var errno syscall.Errno
	if runtime.GOOS == "windows" && errors.As(err, &errno) && errno == wsaEACCES {
		return "reserved"
	}
	return "inUse"
}

// portUser is a server (or the panel) and the ports it is set to use.
type portUser struct {
	ID    string
	Ports []int
}

type clashRef struct {
	Port int
	ID   string
}

// portClashes finds users set to the same port. Each user gets the others that share one of its ports, by port,
// then in list order. A user listing the same port twice (panel setting and server.json agree) isn't a clash with
// itself, and ports of 0 are ignored.
func portClashes(users []portUser) map[string][]clashRef {
	byPort := map[int][]string{}
	for _, u := range users {
		seen := map[int]bool{}
		for _, p := range u.Ports {
			if p <= 0 || seen[p] {
				continue
			}
			seen[p] = true
			byPort[p] = append(byPort[p], u.ID)
		}
	}
	out := map[string][]clashRef{}
	ports := make([]int, 0, len(byPort))
	for p := range byPort {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	for _, p := range ports {
		ids := byPort[p]
		if len(ids) < 2 {
			continue
		}
		for _, id := range ids {
			for _, other := range ids {
				if other != id {
					out[id] = append(out[id], clashRef{Port: p, ID: other})
				}
			}
		}
	}
	return out
}

func firewallKind(goos string) string {
	if goos == "windows" {
		return "windows"
	}
	return "linux"
}

// firewallCommands opens a game port for UDP (players) and TCP (the server's info page and downloads).
func firewallCommands(goos string, port int) []string {
	if port <= 0 {
		return []string{}
	}
	if firewallKind(goos) == "windows" {
		return []string{
			fmt.Sprintf(`netsh advfirewall firewall add rule name="MafiaHub server %d UDP" dir=in action=allow protocol=UDP localport=%d`, port, port),
			fmt.Sprintf(`netsh advfirewall firewall add rule name="MafiaHub server %d TCP" dir=in action=allow protocol=TCP localport=%d`, port, port),
		}
	}
	return []string{fmt.Sprintf("ufw allow %d/udp", port), fmt.Sprintf("ufw allow %d/tcp", port)}
}

// recentErrors lists the background tasks' last errors and failed game updates of the last days, newest first.
// Users who don't see every server get no error that names a server they can't see.
func (a *App) recentErrors(visible []store.Server, all bool, servers []store.Server, now time.Time) []RecentError {
	hidden := hiddenNames(visible, servers)
	seen := map[string]bool{}
	for _, sv := range visible {
		seen[sv.Name] = true
	}
	var red *redactor
	if !all {
		red = a.newRedactor(servers)
	}
	out := []RecentError{}
	for _, l := range a.loops.snapshot(now) {
		if l.LastError == "" || now.Sub(l.ErrorAt) > recentErrors || (!all && loopErrorHidden(l.ID, l.LastError, hidden)) {
			continue
		}
		if red != nil {
			l.LastError = red.clean(l.LastError)
		}
		out = append(out, RecentError{At: l.ErrorAt.UTC(), Source: l.ID, Text: l.LastError})
	}
	for _, e := range a.Store.AuditTail(500) {
		if now.Sub(e.At) > recentErrors {
			break
		}
		if e.Action != "game.updateFailed" || !seen[e.Target] {
			continue
		}
		out = append(out, RecentError{At: e.At.UTC(), Source: "gameUpdate", Server: e.Target, Text: e.Detail["error"]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// hiddenNames lists the names of servers that aren't visible.
func hiddenNames(visible, servers []store.Server) []string {
	seen := map[string]bool{}
	for _, sv := range visible {
		seen[sv.Name] = true
	}
	var out []string
	for _, sv := range servers {
		if !seen[sv.Name] && sv.Name != "" {
			out = append(out, sv.Name)
		}
	}
	return out
}

// loopErrorHidden reports whether a loop's last error is kept from a user who doesn't see every server. Script
// update errors name the server (and can hold its folder), and status board errors name a board that can show any
// server, so those are always kept back; any other error is kept back when it names a hidden server.
func loopErrorHidden(id, text string, hidden []string) bool {
	if text == "" {
		return false
	}
	if id == LoopScriptUpdates || id == LoopStatusBoards {
		return true
	}
	return slices.ContainsFunc(hidden, func(n string) bool { return strings.Contains(text, n) })
}

// ---------- Support summary ----------

// redactor takes out of a text what mustn't be pasted in a public channel: folder paths, user names, secrets
// (server tokens, env values, keys) and links.
type redactor struct {
	paths   []pathRepl
	secrets []string
	names   []*regexp.Regexp
}

type pathRepl struct{ from, to string }

func (a *App) newRedactor(servers []store.Server) *redactor {
	r := &redactor{}
	r.addPath(a.DataDir, "[panel folder]")
	for _, sv := range servers {
		r.addPath(sv.Dir, "[server folder]")
		for _, e := range sv.Env {
			v := e.Value
			if e.Secret {
				v = secret.MustOpen(e.Value)
			}
			r.addSecret(v)
		}
		r.addSecret(secret.MustOpen(sv.BridgeKey))
		if m, err := readConfigMap(sv.Dir); err == nil {
			for k, v := range m {
				if s, ok := v.(string); ok && secretKey(k) {
					r.addSecret(s)
				}
			}
		}
	}
	r.addSecret(a.key())
	if home, err := os.UserHomeDir(); err == nil {
		r.addPath(home, "[home]")
	}
	var users []string
	if u, err := user.Current(); err == nil {
		users = append(users, u.Username)
	}
	users = append(users, os.Getenv("USERNAME"), os.Getenv("USER"))
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			users = append(users, u.Username)
		}
	})
	for _, u := range users {
		r.addName(u)
	}
	return r
}

func (r *redactor) addPath(p, to string) {
	p = strings.TrimRight(strings.TrimSpace(p), `\/`)
	if len(p) < 3 {
		return // "/" or "C:" alone would take out far too much
	}
	r.paths = append(r.paths, pathRepl{p, to})
	if abs, err := filepath.Abs(p); err == nil && abs != p {
		r.paths = append(r.paths, pathRepl{abs, to})
	}
	if alt := strings.ReplaceAll(p, `\`, "/"); alt != p {
		r.paths = append(r.paths, pathRepl{alt, to})
	}
}

func (r *redactor) addSecret(s string) {
	if s = strings.TrimSpace(s); len(s) >= 4 {
		r.secrets = append(r.secrets, s)
	}
}

// addName hides a user name as a whole word. A Windows "DOMAIN\name" adds both parts.
func (r *redactor) addName(n string) {
	n = strings.TrimSpace(n)
	if dom, name, ok := strings.Cut(n, `\`); ok {
		r.addName(dom)
		n = name
	}
	if len([]rune(n)) < 3 {
		return
	}
	r.names = append(r.names, regexp.MustCompile(`(?i)(^|[^\pL\pN_])`+regexp.QuoteMeta(n)+`($|[^\pL\pN_])`))
}

var (
	urlRe = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://(?:[^@/\s]*@)?([^/\s?#:]+)[^\s]*`)
	// A Windows path runs to the next character a path can't hold (often the ": reason" after it). Overreaching
	// into the sentence is better than leaving part of a path.
	winPathRe  = regexp.MustCompile(`(?i)\b[a-z]:[\\/][^:*?"<>|\r\n]*`)
	uncPathRe  = regexp.MustCompile(`\\\\[^\s"'<>|:]+`)
	unixPathRe = regexp.MustCompile(`(^|[\s"'(=\[,])(~?/[^\s"':,;)\]]+)`)
	assignRe   = regexp.MustCompile(`(?i)\b(token|key|secret|password|passwd|pwd|license)(\s*=\s*)[^\s,;&]+`)
	bearerRe   = regexp.MustCompile(`(?i)\b(bearer\s+)[^\s,;]+`)
	longRe     = regexp.MustCompile(`[A-Za-z0-9_\-+/=.]{32,}`)
)

// clean redacts one text.
func (r *redactor) clean(s string) string {
	paths := slices.Clone(r.paths)
	sort.SliceStable(paths, func(i, j int) bool { return len(paths[i].from) > len(paths[j].from) })
	for _, p := range paths {
		s = replaceFold(s, p.from, p.to)
	}
	secrets := slices.Clone(r.secrets)
	sort.SliceStable(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	for _, x := range secrets {
		s = strings.ReplaceAll(s, x, "[hidden]")
	}
	s = urlRe.ReplaceAllString(s, "[link to $1]")
	s = uncPathRe.ReplaceAllString(s, "[path]")
	s = winPathRe.ReplaceAllString(s, "[path]")
	s = unixPathRe.ReplaceAllString(s, "${1}[path]")
	s = assignRe.ReplaceAllString(s, "${1}${2}[hidden]")
	s = bearerRe.ReplaceAllString(s, "${1}[hidden]")
	s = longRe.ReplaceAllString(s, "[hidden]")
	for _, re := range r.names {
		s = re.ReplaceAllString(s, "${1}[user]${2}")
	}
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return s
}

// replaceFold replaces from in s ignoring case (Windows paths come in any case).
func replaceFold(s, from, to string) string {
	if from == "" {
		return s
	}
	low, lowFrom := strings.ToLower(s), strings.ToLower(from)
	if len(low) != len(s) || len(lowFrom) != len(from) {
		return strings.ReplaceAll(s, from, to) // case folding changed the length: exact matches only
	}
	var b strings.Builder
	for {
		i := strings.Index(low, lowFrom)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(to)
		s, low = s[i+len(from):], low[i+len(from):]
	}
}

var loopNames = map[string]string{
	LoopScheduler: "Scheduler", LoopCollector: "Collector", LoopVersionCheck: "Version check", LoopLatchReport: "Latch report",
	LoopScriptUpdates: "Script updates", LoopStatusBoards: "Status boards", LoopMetricsSave: "History save",
}

// issueText is an issue in plain English, for the support summary.
func issueText(i Issue) string {
	with := i.With
	switch with {
	case "":
		with = "another server in this panel"
	case "panel":
		with = "the LatchAdmin web panel"
	}
	switch i.Key {
	case "noFolder":
		return "the server folder is missing"
	case "noExe":
		return "the server program isn't in its folder"
	case "configInvalid":
		return "server.json isn't valid JSON"
	case "portMismatch":
		return fmt.Sprintf("server.json uses port %d, the panel a different one", i.Port)
	case "portClash":
		return fmt.Sprintf("port %d is also set for %s", i.Port, with)
	case "portInUse":
		return fmt.Sprintf("port %d (%s) is in use by another program", i.Port, i.Proto)
	case "portReserved":
		return fmt.Sprintf("port %d (%s) is reserved by Windows", i.Port, i.Proto)
	case "noAnswer":
		return fmt.Sprintf("running, but port %d doesn't answer", i.Port)
	case "crashLoop":
		return "crash restarts stopped after repeated crashes"
	case "visualCpp":
		return "the Visual C++ Redistributable is missing or too old"
	case "dllMissing":
		return "files the server needs are missing: " + with
	case "dllUnknown":
		return "a DLL the server needs is missing"
	case "noToken":
		return "no MafiaHub server token (not listed on the server browser)"
	case "bridgeWaiting":
		return "the latchadmin bridge resource hasn't connected"
	}
	return i.Key
}

var (
	bindWords   = map[string]string{"free": "free", "inUse": "in use", "reserved": "reserved by Windows"}
	bridgeWords = map[string]string{"connected": "connected", "waiting": "not connected", "off": "off", "notRunning": "idle (server not running)", "nextStart": "from the next start"}
	resmonWords = map[string]string{"yes": "works", "no": "not in this game version", "unknown": "not checked yet"}
)

func gb(n uint64) string { return fmt.Sprintf("%.1f GB", float64(n)/(1<<30)) }

// summary is the plain-text "Copy for support" block.
func (r *redactor) summary(d Diagnostics) string {
	var b strings.Builder
	line := func(format string, a ...any) { b.WriteString(r.clean(fmt.Sprintf(format, a...)) + "\n") }
	at := d.At.UTC()
	line("LatchAdmin diagnostics, %s UTC", at.Format("2006-01-02 15:04"))
	line("Panel: %s, %s/%s, up %s", d.Panel.Version, d.Panel.OS, d.Panel.Arch, duration(at.Sub(d.Panel.StartedAt)))
	if d.Panel.DiskKnown {
		line("Data drive: %s free of %s", gb(d.Panel.DiskFree), gb(d.Panel.DiskTotal))
	}
	b.WriteString("\nBackground tasks:\n")
	for _, l := range d.Loops {
		state := "ok"
		switch {
		case l.Late:
			state = "late"
		case !l.RunningSince.IsZero() && l.LastRun.IsZero():
			state = "running"
		case l.LastRun.IsZero():
			state = "not run yet"
		case l.Off != "":
			state = "off (" + map[string]string{"notLinked": "no Latch account linked", "noBoards": "no status boards"}[l.Off] + ")"
		case !l.OK:
			state = "failed"
		}
		if !l.LastRun.IsZero() {
			state += ", last run " + l.LastRun.UTC().Format("15:04")
		}
		line("- %s: %s", loopNames[l.ID], state)
	}
	fmt.Fprintf(&b, "\nServers: %d\n", len(d.Servers))
	for _, s := range d.Servers {
		game := s.GameName
		if s.Version != "" {
			game += " " + s.Version
		}
		port := fmt.Sprintf("port %d", s.GamePort)
		if s.ConfigPort > 0 && s.ConfigPort != s.Port {
			port = fmt.Sprintf("port %d (panel %d)", s.ConfigPort, s.Port)
		}
		line("- %s: %s, %s, %s, crashes %d", s.Name, game, s.State, port, s.Crashes)
		if s.State == string(supervisor.Crashed) && s.LastExit != "" {
			line("  Last exit: %s", s.LastExit)
		}
		var checks []string
		if s.Answer != "" {
			checks = append(checks, "answers on its port: "+map[string]string{"ok": "yes", "noAnswer": "no"}[s.Answer])
		}
		if s.TCP != "" {
			checks = append(checks, "port TCP "+bindWords[s.TCP]+", UDP "+bindWords[s.UDP])
		}
		checks = append(checks, "token "+map[bool]string{true: "set", false: "missing"}[s.Token], "bridge "+bridgeWords[s.Bridge], "resmon "+resmonWords[s.Resmon])
		line("  %s", strings.Join(checks, ", "))
		if len(s.Issues) == 0 {
			line("  Issues: none")
			continue
		}
		texts := make([]string, len(s.Issues))
		for i, is := range s.Issues {
			texts[i] = issueText(is)
		}
		line("  Issues: %s", strings.Join(texts, "; "))
	}
	if len(d.Errors) > 0 {
		b.WriteString("\nRecent errors:\n")
		for _, e := range d.Errors {
			src := loopNames[e.Source]
			if e.Source == "gameUpdate" {
				src = "Game update of " + e.Server
			}
			line("- %s UTC, %s: %s", e.At.UTC().Format("2006-01-02 15:04"), src, e.Text)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
