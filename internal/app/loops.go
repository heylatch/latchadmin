package app

import (
	"sync"
	"time"
)

// Background loop tracking, for the Diagnostics page: when each loop last ran, how long it took and the last error
// it hit. Kept in memory only; a panel restart starts it over.

// Loop ids, in the order the Diagnostics page shows them.
const (
	LoopScheduler     = "scheduler"
	LoopCollector     = "collector"
	LoopVersionCheck  = "versionCheck"
	LoopLatchReport   = "latchReport"
	LoopScriptUpdates = "scriptUpdates"
	LoopStatusBoards  = "statusBoards"
	LoopMetricsSave   = "metricsSave"
)

var loopOrder = []string{LoopScheduler, LoopCollector, LoopVersionCheck, LoopLatchReport, LoopScriptUpdates, LoopStatusBoards, LoopMetricsSave}

// LoopStatus is one background loop as the Diagnostics page shows it.
type LoopStatus struct {
	ID    string `json:"id"`
	Every int    `json:"every"` // seconds between runs
	// LastRun is when the last run finished; zero until the first one does.
	LastRun time.Time `json:"lastRun,omitzero"`
	TookMs  int64     `json:"tookMs"`
	// RunningSince is set while a run is going on.
	RunningSince time.Time `json:"runningSince,omitzero"`
	// OK: the last run finished without an error.
	OK bool `json:"ok"`
	// Off says why the last run had nothing to do ("notLinked", "noBoards"); empty when it did its work.
	Off       string    `json:"off,omitempty"`
	LastError string    `json:"lastError,omitempty"`
	ErrorAt   time.Time `json:"errorAt,omitzero"`
	// Late: no run finished for three periods, so the loop may be stuck.
	Late bool `json:"late"`
}

type loopState struct {
	every   time.Duration
	first   time.Duration
	started time.Time // when the loop was started (Run)
	running time.Time
	lastRun time.Time
	took    time.Duration
	failed  bool // the current (or last) run hit an error
	off     string
	err     string
	errAt   time.Time
}

type loopTracker struct {
	mu sync.Mutex
	m  map[string]*loopState
}

func (t *loopTracker) get(id string) *loopState {
	if t.m == nil {
		t.m = map[string]*loopState{}
	}
	s, ok := t.m[id]
	if !ok {
		s = &loopState{}
		t.m[id] = s
	}
	return s
}

// register notes a loop's period when it is started.
func (t *loopTracker) register(id string, every, first time.Duration, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.get(id)
	s.every, s.first, s.started = every, first, now
}

func (t *loopTracker) begin(id string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.get(id)
	s.running, s.failed, s.off = now, false, ""
}

func (t *loopTracker) end(id string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.get(id)
	if !s.running.IsZero() {
		s.took = now.Sub(s.running)
	}
	s.running, s.lastRun = time.Time{}, now
}

// fail records an error. Called during a run, it also marks that run as failed; outside one (a button that does a
// loop's work), only the last error changes.
func (t *loopTracker) fail(id, msg string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.get(id)
	s.err, s.errAt = msg, now
	if !s.running.IsZero() {
		s.failed = true
	}
}

// idle records that the current run had nothing to do, and why.
func (t *loopTracker) idle(id, why string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.get(id).off = why
}

// snapshot lists the loops in display order. Only started loops are listed.
func (t *loopTracker) snapshot(now time.Time) []LoopStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []LoopStatus{}
	for _, id := range loopOrder {
		s, ok := t.m[id]
		if !ok || s.started.IsZero() {
			continue
		}
		out = append(out, s.status(id, now))
	}
	return out
}

func (s *loopState) status(id string, now time.Time) LoopStatus {
	ls := LoopStatus{ID: id, Every: int(s.every / time.Second), LastRun: s.lastRun, TookMs: s.took.Milliseconds(), RunningSince: s.running,
		OK: !s.lastRun.IsZero() && !s.failed, Off: s.off, LastError: s.err, ErrorAt: s.errAt}
	ls.Late = loopLate(s.started, s.lastRun, s.first, s.every, now)
	return ls
}

// loopLate reports a loop with no finished run for three of its periods (after its first run was due).
func loopLate(started, lastRun time.Time, first, every time.Duration, now time.Time) bool {
	if started.IsZero() || every <= 0 {
		return false
	}
	from := lastRun
	if from.IsZero() {
		from = started.Add(first)
	}
	return now.Sub(from) > 3*every
}

// loopFailed records an error of a background loop for the Diagnostics page.
func (a *App) loopFailed(id string, err error) {
	if err == nil {
		return
	}
	a.loops.fail(id, err.Error(), time.Now())
}
