package app

import (
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/latch"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// counts are player counts read a minute apart, the last one at `last`; -1 is a count that couldn't be read.
func counts(last time.Time, ns ...int) []playerSample {
	var out []playerSample
	for i, n := range ns {
		out = append(out, playerSample{At: last.Add(-time.Duration(len(ns)-1-i) * time.Minute), N: max(n, 0), OK: n >= 0})
	}
	return out
}

func TestIsEmptyNeedsTwoZeroCountsInARow(t *testing.T) {
	now := at(0, 3, 0)
	started := at(0, 1, 0)
	cases := []struct {
		name    string
		samples []playerSample
		want    bool
	}{
		{"two zeros", counts(now, 0, 0), true},
		{"players, then two zeros", counts(now, 4, 0, 0), true},
		{"one zero", counts(now, 0), false},
		{"zero after players", counts(now, 3, 0), false},
		{"players now", counts(now, 0, 0, 1), false},
		{"last count missing", counts(now, 0, 0, -1), false},
		{"a missing count between", counts(now, 0, -1, 0), false},
		{"nothing read", nil, false},
		{"stale", counts(now.Add(-5*time.Minute), 0, 0), false},
		{"from before the start", counts(at(0, 1, 0), 0, 0), false},
		{"too far apart", []playerSample{{At: now.Add(-10 * time.Minute), OK: true}, {At: now, OK: true}}, false},
		{"too close together", []playerSample{{At: now.Add(-5 * time.Second), OK: true}, {At: now, OK: true}}, false},
	}
	for _, c := range cases {
		if got := isEmpty(c.samples, started, now); got != c.want {
			t.Errorf("%s: empty = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDecideWait(t *testing.T) {
	now := at(0, 3, 0)
	started := at(0, 1, 0)
	deadline := at(0, 4, 0)
	running := supervisor.Status{State: supervisor.Running, StartedAt: started}
	cases := []struct {
		name     string
		st       supervisor.Status
		samples  []playerSample
		deadline time.Time
		want     string
	}{
		{"players on", running, counts(now, 2, 3), deadline, waitKeep},
		{"empty", running, counts(now, 2, 0, 0), deadline, waitEmpty},
		{"count unknown", running, counts(now, -1, -1), deadline, waitKeep},
		{"deadline passed", running, counts(now, 2, 3), now, waitDeadline},
		{"count unknown at the deadline", running, counts(now, -1, -1), now, waitDeadline},
		{"empty at the deadline", running, counts(now, 0, 0), now, waitEmpty},
		{"stopped", supervisor.Status{State: supervisor.Stopped}, nil, deadline, waitStopped},
		{"crashed for good", supervisor.Status{State: supervisor.Crashed}, nil, deadline, waitStopped},
		{"crash restart coming", supervisor.Status{State: supervisor.Crashed, NextStart: now.Add(10 * time.Second)}, nil, now, waitKeep},
		{"starting past the deadline", supervisor.Status{State: supervisor.Starting, StartedAt: now}, nil, now, waitKeep},
		{"updating", supervisor.Status{State: supervisor.Updating}, nil, now, waitKeep},
	}
	for _, c := range cases {
		if got := decideWait(c.st, c.samples, c.deadline, now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSelfUpdateNow(t *testing.T) {
	ready := at(0, 1, 0)
	soon := ready.Add(30 * time.Minute)
	// Without "only when empty": no server up, or a scheduled restart.
	if !selfUpdateNow(false, false, ready, soon, 0, 0, false) {
		t.Error("no server up: not installed")
	}
	if selfUpdateNow(false, false, ready, soon, 2, 0, false) {
		t.Error("servers up, no restart: installed")
	}
	if !selfUpdateNow(false, false, ready, soon, 2, 2, true) {
		t.Error("at a scheduled restart: not installed")
	}
	// With it: once every running server is empty, even without a restart; never while one has players.
	if !selfUpdateNow(true, false, ready, soon, 2, 0, false) {
		t.Error("every server empty: not installed")
	}
	if selfUpdateNow(true, false, ready, soon, 2, 1, true) {
		t.Error("another server has players: installed at a restart")
	}
	// After 6 hours the usual rules again.
	late := ready.Add(selfEmptyMax)
	if !selfUpdateNow(true, false, ready, late, 2, 1, true) {
		t.Error("6 hours on, at a restart: not installed")
	}
	if selfUpdateNow(true, false, ready, late, 2, 1, false) {
		t.Error("6 hours on, servers up, no restart: installed")
	}
	// An urgent release waits one hour only.
	if selfUpdateNow(true, true, ready, ready.Add(59*time.Minute), 1, 1, true) {
		t.Error("urgent, 59 minutes: installed")
	}
	if !selfUpdateNow(true, true, ready, ready.Add(time.Hour), 1, 1, true) {
		t.Error("urgent, an hour on, at a restart: not installed")
	}
	if !selfUpdateNow(true, true, ready, ready.Add(2*time.Hour), 0, 0, false) {
		t.Error("urgent, no server up: not installed")
	}
}

func testApp(t *testing.T, sv store.Server) *App {
	t.Helper()
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Console logs stay open; the temporary folder can't be removed on Windows until they're closed.
	t.Cleanup(func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, p := range a.procs {
			p.CloseLog()
		}
	})
	if err := a.Store.Update(func(st *store.State) error { st.Servers = append(st.Servers, sv); return nil }); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestStepWaitRestart(t *testing.T) {
	sv := store.Server{ID: "s1", Game: "arcane-mp", Version: "1.0.0", RestartWhenEmpty: true, EmptyWait: 2}
	a := testApp(t, sv)
	started := at(0, 1, 0)
	running := supervisor.Status{State: supervisor.Running, StartedAt: started}
	a.Proc(sv.ID) // so the console lines have somewhere to go
	a.waitRestart(sv, at(0, 4, 0), at(0, 4, 0))
	w := a.Waiting(sv.ID)
	if w == nil || !w.Deadline.Equal(at(0, 6, 0)) || !w.Restart.Equal(at(0, 4, 0)) {
		t.Fatalf("wait = %+v, want the 04:00 restart until 06:00", w)
	}
	a.waits.mu.Lock()
	a.waits.waits[sv.ID].started = started
	a.waits.mu.Unlock()

	// Players on: it keeps waiting.
	a.waits.addSample(sv.ID, playerSample{At: at(0, 4, 30), N: 3, OK: true})
	if w, why := a.stepWait(sv, running, at(0, 4, 31)); w != nil || why != waitKeep {
		t.Fatalf("with players: %+v %q", w, why)
	}
	// Two zero counts: it ends, and the wait is gone.
	a.waits.addSample(sv.ID, playerSample{At: at(0, 4, 31), N: 0, OK: true})
	a.waits.addSample(sv.ID, playerSample{At: at(0, 4, 32), N: 0, OK: true})
	w, why := a.stepWait(sv, running, at(0, 4, 32))
	if w == nil || why != waitEmpty || w.Restart.IsZero() {
		t.Fatalf("empty: %+v %q", w, why)
	}
	if a.Waiting(sv.ID) != nil {
		t.Error("the wait is still there")
	}

	// A restart in between (another start time) means the waiting restart already happened.
	a.waitRestart(sv, at(1, 4, 0), at(1, 4, 0))
	again := supervisor.Status{State: supervisor.Running, StartedAt: at(1, 4, 10)}
	if w, why := a.stepWait(sv, again, at(1, 4, 20)); w != nil || why != waitKeep || a.Waiting(sv.ID) != nil {
		t.Fatalf("after a restart: %+v %q, still waiting: %v", w, why, a.Waiting(sv.ID) != nil)
	}
}

func TestStepWaitGameUpdate(t *testing.T) {
	sv := store.Server{ID: "s1", Game: "arcane-mp", Version: "1.0.0", GameUpdate: "empty", EmptyWait: 3}
	a := testApp(t, sv)
	latest := "1.1.0"
	a.versions.products = map[string]latch.Product{"arcane-mp": {Latest: &latest}}
	started := at(0, 1, 0)
	running := supervisor.Status{State: supervisor.Running, StartedAt: started}
	now := at(0, 2, 0)

	// A new version on a running server with players: a wait starts, with the server's own limit.
	a.waits.addSample(sv.ID, playerSample{At: now, N: 5, OK: true})
	if w, why := a.stepWait(sv, running, now); w != nil || why != waitKeep {
		t.Fatalf("players on: %+v %q", w, why)
	}
	w := a.Waiting(sv.ID)
	if w == nil || w.Game != "1.1.0" || !w.Deadline.Equal(now.Add(3*time.Hour)) {
		t.Fatalf("wait = %+v", w)
	}
	// Still players at the deadline: restart anyway.
	a.waits.addSample(sv.ID, playerSample{At: now.Add(3 * time.Hour), N: 5, OK: true})
	if w, why := a.stepWait(sv, running, now.Add(3*time.Hour)); w == nil || why != waitDeadline || w.Game != "1.1.0" {
		t.Fatalf("deadline: %+v %q", w, why)
	}

	// A stopped server gets it right away, but a failed try isn't repeated for a while.
	stopped := supervisor.Status{State: supervisor.Stopped, StartedAt: started}
	later := now.Add(4 * time.Hour)
	if w, why := a.stepWait(sv, stopped, later); w == nil || why != waitStopped || w.Game != "1.1.0" {
		t.Fatalf("stopped: %+v %q", w, why)
	}
	a.waits.mu.Lock()
	a.waits.gameTried = map[string]time.Time{sv.ID: later}
	a.waits.mu.Unlock()
	if w, _ := a.stepWait(sv, stopped, later.Add(10*time.Minute)); w != nil {
		t.Fatal("tried again ten minutes after the last try")
	}
	if w, why := a.stepWait(sv, stopped, later.Add(gameRetry)); w == nil || why != waitStopped {
		t.Fatalf("after the retry pause: %+v %q", w, why)
	}

	// A cancelled version isn't waited for again; a newer one is.
	a.waits.mu.Lock()
	a.waits.dismissed = map[string]string{sv.ID: "1.1.0"}
	a.waits.mu.Unlock()
	if w, _ := a.stepWait(sv, running, later.Add(time.Hour)); w != nil || a.Waiting(sv.ID) != nil {
		t.Fatal("waits for a cancelled version")
	}
	newer := "1.2.0"
	a.versions.products = map[string]latch.Product{"arcane-mp": {Latest: &newer}}
	a.stepWait(sv, running, later.Add(time.Hour))
	if w := a.Waiting(sv.ID); w == nil || w.Game != "1.2.0" {
		t.Fatalf("newer version: wait = %+v", w)
	}

	// Policy back to manual: nothing waits.
	sv.GameUpdate = "manual"
	if w, _ := a.stepWait(sv, running, later.Add(time.Hour)); w != nil || a.Waiting(sv.ID) != nil {
		t.Fatal("still waiting after the policy changed")
	}
}

func TestStepWaitDoesNotRetryAFailedGameUpdate(t *testing.T) {
	sv := store.Server{ID: "s1", Game: "arcane-mp", Version: "1.0.0", GameUpdate: "empty", EmptyWait: 2}
	a := testApp(t, sv)
	latest := "1.1.0"
	a.versions.products = map[string]latch.Product{"arcane-mp": {Latest: &latest}}
	a.Proc(sv.ID)
	started := at(0, 1, 0)
	running := supervisor.Status{State: supervisor.Running, StartedAt: started}
	stopped := supervisor.Status{State: supervisor.Stopped, StartedAt: started}
	now := at(0, 2, 0)

	// The update to 1.1.0 failed (a full disk, a locked file): it isn't waited for again, however long it's been,
	// on a stopped server (no new download every half hour) or a busy one (no warned restart every few hours).
	a.waits.gameResult(sv.ID, "1.1.0", false)
	for _, later := range []time.Duration{gameRetry, 3 * time.Hour, 24 * time.Hour} {
		if w, _ := a.stepWait(sv, stopped, now.Add(later)); w != nil {
			t.Fatalf("stopped, %v later: tried again", later)
		}
		if w, _ := a.stepWait(sv, running, now.Add(later)); w != nil || a.Waiting(sv.ID) != nil {
			t.Fatalf("running, %v later: waiting again", later)
		}
	}
	// "The latest" failing by hand doesn't clear the mark; a newer version is waited for.
	a.waits.gameResult(sv.ID, "", false)
	if w, _ := a.stepWait(sv, stopped, now.Add(25*time.Hour)); w != nil {
		t.Fatal("tried again after an unnamed failure")
	}
	newer := "1.2.0"
	a.versions.products = map[string]latch.Product{"arcane-mp": {Latest: &newer}}
	if w, why := a.stepWait(sv, stopped, now.Add(26*time.Hour)); w == nil || why != waitStopped || w.Game != "1.2.0" {
		t.Fatalf("newer version: %+v %q", w, why)
	}
	// A successful update (by hand) clears the mark.
	a.waits.gameResult(sv.ID, "1.2.0", false)
	a.waits.gameResult(sv.ID, "1.2.0", true)
	a.waits.mu.Lock()
	_, marked := a.waits.failed[sv.ID]
	a.waits.mu.Unlock()
	if marked {
		t.Error("a successful update left the failure mark")
	}
}

func TestSchedWindowIgnoresRestartsBeforeThePanelStarted(t *testing.T) {
	sv := store.Server{ID: "s1", Restarts: []store.Restart{{At: "04:00"}}}
	// The 04:00 restart installed a panel update at 04:00:05; the panel came back at 04:00:20 and ticks at 04:00:50.
	panel := at(0, 4, 0).Add(20 * time.Second)
	tick := at(0, 4, 0).Add(50 * time.Second)
	if list := occurrences(sv, schedWindow(tick, panel), tick, time.Time{}); len(list) != 0 {
		t.Fatalf("the 04:00 restart runs again after the panel restart: %+v", list)
	}
	// A panel that started before the restart time still runs it.
	if list := occurrences(sv, schedWindow(tick, at(0, 3, 59)), tick, time.Time{}); len(list) != 1 {
		t.Fatalf("the 04:00 restart was missed: %+v", list)
	}
	// Long after the start, the window is the last minute.
	if got := schedWindow(tick, at(0, 1, 0)); !got.Equal(tick.Add(-time.Minute)) {
		t.Fatalf("window starts at %v", got)
	}
}

func TestApplyWaitNeedsGamePermissionForAGameUpdate(t *testing.T) {
	sv := store.Server{ID: "s1", Game: "arcane-mp", Version: "1.0.0", GameUpdate: "empty"}
	a := testApp(t, sv)
	a.Proc(sv.ID)
	a.waits.mu.Lock()
	a.waits.ensure(sv.ID, time.Time{}, time.Now(), time.Now().Add(time.Hour)).Game = "1.1.0"
	a.waits.mu.Unlock()
	if err := a.ApplyWait(t.Context(), sv.ID, "helper", false); err != errWaitGame {
		t.Fatalf("without updates.game: %v", err)
	}
	if a.Waiting(sv.ID) == nil {
		t.Fatal("a refused Apply now ended the wait")
	}
}
