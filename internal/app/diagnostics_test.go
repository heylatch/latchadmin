package app

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
)

func TestPortClashes(t *testing.T) {
	got := portClashes([]portUser{
		{ID: "panel", Ports: []int{40120}},
		{ID: "a", Ports: []int{27015, 27015}}, // panel setting and server.json agree: not a clash with itself
		{ID: "b", Ports: []int{27016, 27015}}, // server.json moved it onto a's port
		{ID: "c", Ports: []int{27017, 0}},     // no server.json port
		{ID: "d", Ports: []int{40120, 0}},     // the panel's own port
	})
	want := map[string][]clashRef{
		"a":     {{27015, "b"}},
		"b":     {{27015, "a"}},
		"panel": {{40120, "d"}},
		"d":     {{40120, "panel"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("clashes = %v, want %v", got, want)
	}
	if _, ok := got["c"]; ok {
		t.Fatal("a server alone on its port has no clash")
	}
}

func TestPortClashesThreeWay(t *testing.T) {
	got := portClashes([]portUser{{ID: "a", Ports: []int{1}}, {ID: "b", Ports: []int{1}}, {ID: "c", Ports: []int{1}}})
	if want := []clashRef{{1, "b"}, {1, "c"}}; !reflect.DeepEqual(got["a"], want) {
		t.Fatalf("a = %v, want %v", got["a"], want)
	}
	if len(got["c"]) != 2 {
		t.Fatalf("c = %v, want two clashes", got["c"])
	}
}

func TestPortFreeSeesATakenPort(t *testing.T) {
	l, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Skip("can't listen here:", err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	if got := portFree("tcp", port); got != "inUse" {
		t.Fatalf("taken TCP port = %q, want inUse", got)
	}
	l.Close()
	if got := portFree("tcp", port); got != "free" {
		t.Fatalf("released TCP port = %q, want free", got)
	}
	u, err := net.ListenPacket("udp4", "0.0.0.0:0")
	if err != nil {
		t.Skip("can't listen on UDP here:", err)
	}
	defer u.Close()
	if got := portFree("udp", u.LocalAddr().(*net.UDPAddr).Port); got != "inUse" {
		t.Fatalf("taken UDP port = %q, want inUse", got)
	}
}

func TestReadConfigInfo(t *testing.T) {
	dir := t.TempDir()
	if c := readConfigInfo(dir); c.State != "missing" {
		t.Fatalf("no file: %+v", c)
	}
	cases := map[string]configInfo{
		`{"port": 27020}`:   {Port: 27020, State: "ok"},
		`{"port": "27021"}`: {Port: 27021, State: "ok"},
		`{"name": "x"}`:     {State: "noPort"},
		`{"port": 70000}`:   {State: "noPort"},
		`{"port": 27015,`:   {State: "invalid"},
	}
	for raw, want := range cases {
		if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := readConfigInfo(dir); got != want {
			t.Errorf("%s: got %+v, want %+v", raw, got, want)
		}
	}
}

func TestFirewallCommands(t *testing.T) {
	win := firewallCommands("windows", 27015)
	if len(win) != 2 || !strings.Contains(win[0], "protocol=UDP localport=27015") || !strings.Contains(win[1], "protocol=TCP localport=27015") {
		t.Fatalf("windows: %q", win)
	}
	lin := firewallCommands("linux", 27015)
	if !reflect.DeepEqual(lin, []string{"ufw allow 27015/udp", "ufw allow 27015/tcp"}) {
		t.Fatalf("linux: %q", lin)
	}
	if len(firewallCommands("linux", 0)) != 0 {
		t.Fatal("no port, no commands")
	}
}

func TestLoopLate(t *testing.T) {
	start := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if loopLate(start, time.Time{}, time.Minute, time.Minute, start.Add(3*time.Minute)) {
		t.Fatal("not late before its first run plus three periods")
	}
	if !loopLate(start, time.Time{}, time.Minute, time.Minute, start.Add(5*time.Minute)) {
		t.Fatal("late when the first run never finished")
	}
	if loopLate(start, start.Add(10*time.Minute), time.Minute, time.Minute, start.Add(12*time.Minute)) {
		t.Fatal("a recent run isn't late")
	}
	if !loopLate(start, start.Add(10*time.Minute), time.Minute, time.Minute, start.Add(14*time.Minute)) {
		t.Fatal("no run for four periods is late")
	}
}

func TestLoopTrackerMarksFailedRuns(t *testing.T) {
	var lt loopTracker
	now := time.Now()
	lt.register("x", time.Minute, time.Second, now)
	lt.begin("x", now)
	lt.fail("x", "boom", now)
	lt.end("x", now.Add(time.Second))
	s := lt.snapshot(now)
	if len(s) != 0 {
		t.Fatalf("unknown loop ids aren't listed: %+v", s)
	}
	lt.register(LoopScheduler, time.Minute, time.Second, now)
	lt.begin(LoopScheduler, now)
	lt.fail(LoopScheduler, "boom", now)
	lt.end(LoopScheduler, now.Add(2*time.Second))
	got := lt.snapshot(now)[0]
	if got.OK || got.LastError != "boom" || got.TookMs != 2000 {
		t.Fatalf("failed run: %+v", got)
	}
	lt.begin(LoopScheduler, now.Add(time.Minute))
	lt.end(LoopScheduler, now.Add(time.Minute))
	got = lt.snapshot(now)[0]
	if !got.OK || got.LastError != "boom" {
		t.Fatalf("a good run is OK and keeps the last error: %+v", got)
	}
}

func TestRedactorCleans(t *testing.T) {
	r := &redactor{}
	r.addPath(`D:\Games\My Server`, "[server folder]")
	r.addPath("/srv/latch/data", "[panel folder]")
	r.addSecret("s3cr3t-db-pass")
	r.addName(`WORKGROUP\deniz`)
	cases := map[string]string{
		`open d:\games\my server\server.json: access denied`:           "open [server folder]\\server.json: access denied",
		"read /srv/latch/data/latchadmin.json failed":                  "read [panel folder]/latchadmin.json failed",
		"open E:\\Other place\\x.dll: not found":                       "open [path]: not found",
		"stat /home/someone/thing: no such file":                       "stat [path]: no such file",
		"copy from \\\\nas\\share\\x failed":                           "copy from [path] failed",
		"login failed for s3cr3t-db-pass":                              "login failed for [hidden]",
		"POST https://discord.com/api/webhooks/123/abcdef?wait=1: 404": "POST [link to discord.com] 404",
		"token=abc123 sent":                                            "token=[hidden] sent",
		"Authorization: Bearer xyz":                                    "Authorization: Bearer [hidden]",
		"id 0123456789abcdef0123456789abcdef01 rejected":               "id [hidden] rejected",
		"user deniz can't write; Deniz again; denizcan stays":          "user [user] can't write; [user] again; denizcan stays",
		"Players: 3/32, port 27015":                                    "Players: 3/32, port 27015",
	}
	for in, want := range cases {
		if got := r.clean(in); got != want {
			t.Errorf("clean(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// The summary is built from a real panel: nothing secret, no folder and no user name gets into it.
func TestSupportSummaryHasNoSecrets(t *testing.T) {
	data := t.TempDir()
	a, err := New(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "arcane-srv")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte(`{"port": 27016, "server-token": "MH-TOKEN-1234-5678"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sealed, err := secret.Seal("hunter2-db-password")
	if err != nil {
		t.Fatal(err)
	}
	err = a.Store.Update(func(st *store.State) error {
		st.Users = append(st.Users, store.User{ID: "u1", Username: "kingpin"})
		st.Servers = append(st.Servers,
			store.Server{ID: "s1", Name: "Main RP", Game: "arcane-mp", Dir: dir, Port: 27015,
				Env: []store.EnvVar{{Key: "DB_PASSWORD", Value: sealed, Secret: true}, {Key: "DB_USER", Value: "plainuser"}}},
			store.Server{ID: "s2", Name: "Hidden One", Game: "arcane-mp", Dir: filepath.Join(t.TempDir(), "other"), Port: 27016})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a.PanelPort = 40120
	// Errors that would leak if pasted as they are.
	now := time.Now()
	a.loops.register(LoopVersionCheck, time.Minute, time.Second, now)
	a.loops.fail(LoopVersionCheck, "open "+filepath.Join(dir, "x.json")+": kingpin can't read hunter2-db-password or plainuser or MH-TOKEN-1234-5678", now)
	a.Store.Audit("kingpin", "game.updateFailed", "Main RP", map[string]string{"error": "write " + filepath.Join(data, "tmp") + ": disk full"})
	a.Store.Audit("kingpin", "game.updateFailed", "Hidden One", map[string]string{"error": "Hidden One failed"})

	d := a.Diagnose(context.Background(), func(id string) bool { return id == "s1" }, false)
	sum := d.Summary
	for _, bad := range []string{dir, data, "hunter2-db-password", "plainuser", "MH-TOKEN-1234-5678", "kingpin", "Hidden One", "arcane-srv"} {
		if strings.Contains(strings.ToLower(sum), strings.ToLower(bad)) {
			t.Errorf("summary contains %q:\n%s", bad, sum)
		}
	}
	for _, want := range []string{"Main RP", "port 27016 (panel 27015)", "server.json uses port 27016", "is also set for another server in this panel", "Version check", "Game update of Main RP", "[panel folder]"} {
		if !strings.Contains(sum, want) {
			t.Errorf("summary is missing %q:\n%s", want, sum)
		}
	}
	if len(d.Servers) != 1 || d.Servers[0].ID != "s1" {
		t.Fatalf("only the servers the user sees are listed: %+v", d.Servers)
	}
	if c := d.Servers[0].Clashes; len(c) != 1 || !c[0].Hidden || c[0].Name != "" || c[0].ServerID != "" {
		t.Fatalf("a clash with a hidden server names nothing: %+v", c)
	}
	if !d.Servers[0].Token {
		t.Fatal("the token is found")
	}
}

func TestLoopErrorsHiddenFromScopedUsers(t *testing.T) {
	hidden := []string{"Server B"}
	for _, c := range []struct {
		id, text string
		want     bool
	}{
		{LoopScriptUpdates, "myscript on Server A: timeout", true}, // script errors can hold a server's folder
		{LoopStatusBoards, "Public board: unknown webhook", true},  // a board can show any server
		{LoopVersionCheck, "Server B is not reachable", true},
		{LoopVersionCheck, "GitHub answered 503", false},
		{LoopScriptUpdates, "", false},
	} {
		if got := loopErrorHidden(c.id, c.text, hidden); got != c.want {
			t.Errorf("%s %q: %v, want %v", c.id, c.text, got, c.want)
		}
	}
}
