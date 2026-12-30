package supervisor

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/windeps"
)

func TestCrashWindowCountsRecentCrashes(t *testing.T) {
	var w crashWindow
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	window := 15 * time.Minute
	for i, want := range []int{1, 2, 3} {
		if n := w.add(t0.Add(time.Duration(i)*time.Minute), window); n != want {
			t.Fatalf("crash %d: got %d, want %d", i+1, n, want)
		}
	}
	// 15 minutes after the first crash it no longer counts; the other two still do.
	if n := w.add(t0.Add(15*time.Minute), window); n != 3 {
		t.Fatalf("after the window: got %d, want 3", n)
	}
	// Long after: only this crash.
	if n := w.add(t0.Add(2*time.Hour), window); n != 1 {
		t.Fatalf("much later: got %d, want 1", n)
	}
	w.reset()
	if n := w.add(t0.Add(2*time.Hour), window); n != 1 {
		t.Fatalf("after reset: got %d, want 1", n)
	}
}

// testProc is a server that can't launch (so nothing really starts) with auto-restart on and a 5 in 15 minutes
// limit.
func testProc(t *testing.T) *Proc {
	t.Helper()
	p := New("test", t.TempDir(), func() (Spec, error) { return Spec{}, errors.New("no binary in tests") })
	p.AutoRestart = func() bool { return true }
	p.CrashLimit = func() (int, time.Duration) { return 5, 15 * time.Minute }
	t.Cleanup(func() {
		p.mu.Lock()
		p.cancelRestart()
		p.mu.Unlock()
		p.CloseLog()
	})
	return p
}

// crash simulates the process ending without being asked to, at the given time.
func crash(p *Proc, code int, at time.Time) Status {
	p.mu.Lock()
	p.st.State = Running
	p.st.StartedAt = at.Add(-time.Second)
	p.mu.Unlock()
	p.handleExit(code, at)
	st := p.Status()
	// The restart timer is real; don't let it fire during the test.
	p.mu.Lock()
	p.cancelRestart()
	p.mu.Unlock()
	return st
}

func TestCrashLoopStopsRestarts(t *testing.T) {
	p := testProc(t)
	t0 := time.Now()
	for i := 0; i < 4; i++ {
		st := crash(p, 1, t0.Add(time.Duration(i)*time.Minute))
		if st.CrashLoop != nil || st.NextStart.IsZero() {
			t.Fatalf("crash %d: should restart (loop %v, next %v)", i+1, st.CrashLoop, st.NextStart)
		}
	}
	st := crash(p, 1, t0.Add(4*time.Minute))
	if st.CrashLoop == nil || st.CrashLoop.Crashes != 5 || st.CrashLoop.Minutes != 15 {
		t.Fatalf("5th crash should stop restarts, got %+v", st.CrashLoop)
	}
	if !st.NextStart.IsZero() || st.State != Crashed {
		t.Fatalf("no restart expected and state crashed, got %s next %v", st.State, st.NextStart)
	}
}

func TestCrashLoopNeedsCrashesWithinWindow(t *testing.T) {
	p := testProc(t)
	t0 := time.Now()
	// One crash every 5 minutes: never 5 within 15 minutes.
	for i := 0; i < 8; i++ {
		if st := crash(p, 1, t0.Add(time.Duration(i)*5*time.Minute)); st.CrashLoop != nil {
			t.Fatalf("crash %d: spread out crashes tripped the limit", i+1)
		}
	}
}

func TestStartClearsCrashLoop(t *testing.T) {
	p := testProc(t)
	t0 := time.Now()
	for i := 0; i < 5; i++ {
		crash(p, 1, t0.Add(time.Duration(i)*time.Second))
	}
	if p.Status().CrashLoop == nil {
		t.Fatal("expected a crash loop")
	}
	_ = p.Start() // fails to launch in tests, but it's a start: count and flag start over
	if st := p.Status(); st.CrashLoop != nil || st.Crashes != 0 {
		t.Fatalf("start should clear the flag and count, got %+v", st)
	}
	for i := 0; i < 4; i++ {
		if st := crash(p, 1, t0.Add(time.Duration(10+i)*time.Second)); st.CrashLoop != nil {
			t.Fatalf("crash %d after a start tripped the limit early", i+1)
		}
	}
}

func TestStopOnCrashLoopClearsFlag(t *testing.T) {
	p := testProc(t)
	t0 := time.Now()
	for i := 0; i < 5; i++ {
		crash(p, 1, t0.Add(time.Duration(i)*time.Second))
	}
	_ = p.Stop()
	if st := p.Status(); st.State != Stopped || st.CrashLoop != nil {
		t.Fatalf("stop should leave a plain stopped server, got %s %+v", st.State, st.CrashLoop)
	}
}

func TestRequestedStopsAndCleanQuitsDontCount(t *testing.T) {
	p := testProc(t)
	t0 := time.Now()
	for i := 0; i < 10; i++ {
		// A stop the panel asked for (any exit code: Linux exits 139 after "quit").
		p.mu.Lock()
		p.stopping = true
		p.mu.Unlock()
		p.handleExit(139, t0.Add(time.Duration(i)*time.Second))
		if st := p.Status(); st.State != Stopped || st.CrashLoop != nil {
			t.Fatalf("requested stop %d: got %s %+v", i+1, st.State, st.CrashLoop)
		}
		p.mu.Lock()
		p.stopping = false
		p.mu.Unlock()
	}
	for i := 0; i < 10; i++ {
		if st := crash(p, 0, t0.Add(time.Duration(20+i)*time.Second)); st.CrashLoop != nil || st.NextStart.IsZero() {
			t.Fatalf("clean quit %d: should restart without counting, got %+v", i+1, st.CrashLoop)
		}
	}
	if n := len(p.crashes.times); n != 0 {
		t.Fatalf("%d crashes recorded, want 0", n)
	}
}

func TestNoCrashLoopWithoutAutoRestart(t *testing.T) {
	p := testProc(t)
	p.AutoRestart = func() bool { return false }
	t0 := time.Now()
	for i := 0; i < 6; i++ {
		if st := crash(p, 1, t0.Add(time.Duration(i)*time.Second)); st.CrashLoop != nil {
			t.Fatal("nothing restarts, so there is no restart to stop")
		}
	}
}

func TestLoadFailureStopsRestarts(t *testing.T) {
	p := testProc(t)
	p.explain = func(code int, _ string) *windeps.Failure {
		if code != 3221225781 {
			return nil
		}
		return &windeps.Failure{DLLs: []string{"MSVCP140.dll"}, VisualCpp: true}
	}
	st := crash(p, 3221225781, time.Now())
	if st.State != Crashed || !st.NextStart.IsZero() || st.LoadFailure == nil || !st.LoadFailure.VisualCpp {
		t.Fatalf("got %s, next %v, failure %+v", st.State, st.NextStart, st.LoadFailure)
	}
	if st.LastExit != "exit code 3221225781: MSVCP140.dll not found" {
		t.Errorf("last exit %q", st.LastExit)
	}
	if err := p.halt(); err != nil || p.Status().LoadFailure != nil {
		t.Errorf("a stop should clear it: %v, %+v", err, p.Status().LoadFailure)
	}
	if st := crash(p, 1, time.Now()); st.LoadFailure != nil || st.NextStart.IsZero() {
		t.Errorf("another crash should restart as usual: %+v", st)
	}
}

// The player count comes only from the server's own answer to "status".
func TestStatusMatcher(t *testing.T) {
	count := func(lines ...string) string {
		match := statusMatcher()
		for _, l := range lines {
			if take, done := match(l); take && done {
				return playersRe.FindStringSubmatch(l)[1]
			}
		}
		return ""
	}
	head, name, host := "[11:04:06] [info] [Server] Server status:", "[11:04:06] [info] [Server]   Name: Players: 0/64", "[11:04:06] [info] [Server]   Host: 127.0.0.1:27015"
	if got := count(head, name, host, "[11:04:06] [info] [Server]   Players: 3/128"); got != "3" {
		t.Errorf("status answer: got %q", got)
	}
	for _, l := range []string{
		"[11:04:06] [info] [Chat] Ann: Players: 0/64",
		"[11:04:06] [info] [Chat] Ann: [11:04:06] [info] [Server]   Players: 0/64",
		"[11:04:06] [info] [Scripting] [chat]   Players: 0/64",
		"[11:04:06] [info] [Server] Player   Players: 0/64 guid 1 is connecting",
		"[11:04:06] [info] [Server]   Players: 0/64 is connecting",
		"Players: 0/64",
	} {
		if got := count(head, l); got != "" {
			t.Errorf("%q passed for a player count (%s)", l, got)
		}
		if got := count(head, l, name, host, "[11:04:06] [info] [Server]   Players: 3/128"); got != "3" {
			t.Errorf("after %q: got %q", l, got)
		}
	}
	if got := count("[11:04:06] [info] [Server]   Players: 0/64"); got != "" {
		t.Errorf("a count without the heading was taken (%s)", got)
	}
}

func TestCleanCommand(t *testing.T) {
	for in, want := range map[string]string{" say hi \n": "say hi", strings.Repeat(" ", 5000) + "quit": "quit", "say a\tb": "say a\tb", "say é": "say é"} {
		if got, err := CleanCommand(in); err != nil || got != want {
			t.Errorf("%.20q: %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "  ", "a\nquit", "a\rquit", "a\x00", "a\x1b[2K", "a\u0085quit", strings.Repeat("a", 1001)} {
		if got, err := CleanCommand(in); err == nil {
			t.Errorf("%.20q accepted as %q", in, got)
		}
	}
}
