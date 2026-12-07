package app

import (
	"slices"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/store"
)

var testZone = time.FixedZone("test", 3*3600)

// at is a time on Monday 7 December 2026 (or days later), in the test zone.
func at(day, h, m int) time.Time { return time.Date(2026, 12, 7+day, h, m, 0, 0, testZone) }

func daily(times ...string) []store.Restart {
	var out []store.Restart
	for _, t := range times {
		out = append(out, store.Restart{At: t})
	}
	return out
}

func TestNextRestartAcrossMidnight(t *testing.T) {
	if at(0, 0, 0).Weekday() != time.Monday {
		t.Fatal("test dates are off")
	}
	sv := store.Server{Restarts: daily("00:30", "12:00")}
	n := nextRestart(sv, at(0, 23, 50), time.Time{})
	if n == nil || !n.At.Equal(at(1, 0, 30)) || n.Kind != RestartScheduled || n.Skip != "" {
		t.Fatalf("next = %+v, want tomorrow 00:30", n)
	}
	// Exactly at a restart time, the next one is the following.
	if n := nextRestart(sv, at(0, 12, 0), time.Time{}); !n.At.Equal(at(1, 0, 30)) {
		t.Errorf("at 12:00 next = %v", n.At)
	}
	if nextRestart(store.Server{}, at(0, 9, 0), time.Time{}) != nil {
		t.Error("a server without restarts has a next restart")
	}
}

func TestNextRestartWeekdays(t *testing.T) {
	sv := store.Server{Restarts: []store.Restart{{At: "04:00", Days: []int{int(time.Saturday)}}, {At: "06:00", Days: []int{int(time.Wednesday), int(time.Friday)}}}}
	n := nextRestart(sv, at(0, 5, 0), time.Time{})
	if n == nil || !n.At.Equal(at(2, 6, 0)) {
		t.Fatalf("next = %+v, want Wednesday 06:00", n)
	}
	list := occurrences(sv, at(0, 5, 0), at(7, 5, 0), time.Time{})
	var got []time.Time
	for _, o := range list {
		got = append(got, o.At)
	}
	want := []time.Time{at(2, 6, 0), at(4, 6, 0), at(5, 4, 0)}
	if !slices.EqualFunc(got, want, time.Time.Equal) {
		t.Errorf("week = %v, want %v", got, want)
	}
}

func TestSkipNextRestart(t *testing.T) {
	sv := store.Server{Restarts: daily("04:00", "16:00")}
	now := at(0, 3, 0)
	skip, ok := NextScheduled(sv, now)
	if !ok || !skip.Equal(at(0, 4, 0)) {
		t.Fatalf("next scheduled = %v %v", skip, ok)
	}
	sv.SkipRestart = skip
	n := nextRestart(sv, now, time.Time{})
	if n == nil || !n.At.Equal(at(0, 4, 0)) || n.Skip != SkipNext {
		t.Fatalf("next = %+v, want 04:00 skipped", n)
	}
	if n.Then == nil || !n.Then.At.Equal(at(0, 16, 0)) || n.Then.Skip != "" {
		t.Fatalf("then = %+v, want 16:00", n.Then)
	}
	// Only that one: the same time tomorrow runs.
	for _, o := range occurrences(sv, now, at(2, 0, 0), time.Time{}) {
		if (o.Skip != "") != o.At.Equal(at(0, 4, 0)) {
			t.Errorf("%v skip = %q", o.At, o.Skip)
		}
	}
	// The scheduler sees it skipped when it comes due.
	due := occurrences(sv, at(0, 4, 0).Add(-40*time.Second), at(0, 4, 0).Add(20*time.Second), time.Time{})
	if len(due) != 1 || due[0].Skip != SkipNext {
		t.Errorf("due = %+v", due)
	}
	if _, ok := NextScheduled(store.Server{RestartOnce: at(0, 5, 0)}, now); ok {
		t.Error("a one-off restart counted as a daily one")
	}
}

func TestOneOffRestart(t *testing.T) {
	sv := store.Server{Restarts: daily("04:00"), RestartOnce: at(0, 3, 30)}
	n := nextRestart(sv, at(0, 1, 0), time.Time{})
	if n == nil || n.Kind != RestartOnce || !n.At.Equal(at(0, 3, 30)) {
		t.Fatalf("next = %+v, want the one-off at 03:30", n)
	}
	// Once its time passed it isn't listed again, and the daily one follows.
	if n := nextRestart(sv, at(0, 3, 30), time.Time{}); n.Kind != RestartScheduled || !n.At.Equal(at(0, 4, 0)) {
		t.Errorf("after it next = %+v", n)
	}
	// A one-off at the same time as a skipped daily restart is one restart, and it runs.
	sv = store.Server{Restarts: daily("04:00"), RestartOnce: at(0, 4, 0), SkipRestart: at(0, 4, 0)}
	list := occurrences(sv, at(0, 1, 0), at(0, 5, 0), time.Time{})
	if len(list) != 1 || list[0].Kind != RestartOnce || list[0].Skip != "" {
		t.Errorf("same time = %+v", list)
	}
	// A server with only a one-off restart.
	if n := nextRestart(store.Server{RestartOnce: at(1, 2, 0)}, at(0, 23, 0), time.Time{}); n == nil || !n.At.Equal(at(1, 2, 0)) {
		t.Errorf("one-off only = %+v", n)
	}
}

func TestStartedRecentlySkipsRestart(t *testing.T) {
	sv := store.Server{Restarts: daily("04:00", "10:00"), RestartMinUptime: 3}
	// Started at 02:00: 04:00 is only 2 hours later, 10:00 runs.
	n := nextRestart(sv, at(0, 3, 0), at(0, 2, 0))
	if n == nil || !n.At.Equal(at(0, 4, 0)) || n.Skip != SkipRecent {
		t.Fatalf("next = %+v, want 04:00 skipped", n)
	}
	if n.Then == nil || !n.Then.At.Equal(at(0, 10, 0)) {
		t.Fatalf("then = %+v, want 10:00", n.Then)
	}
	// A restart that runs is a new start for the ones after it.
	sv = store.Server{Restarts: daily("04:00", "06:00", "12:00"), RestartMinUptime: 3}
	list := occurrences(sv, at(0, 1, 0), at(0, 13, 0), at(0, 0, 0))
	skips := []string{"", SkipRecent, ""}
	if len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
	for i, o := range list {
		if o.Skip != skips[i] {
			t.Errorf("%s skip = %q, want %q", o.At.Format("15:04"), o.Skip, skips[i])
		}
	}
	// A stopped server (no start time) and a one-off restart are never skipped for it.
	if n := nextRestart(sv, at(0, 3, 0), time.Time{}); n.Skip != "" {
		t.Errorf("stopped server: skip = %q", n.Skip)
	}
	sv.RestartOnce = at(0, 2, 30)
	if n := nextRestart(sv, at(0, 2, 0), at(0, 1, 59)); n.Kind != RestartOnce || n.Skip != "" {
		t.Errorf("one-off: %+v", n)
	}
	// 0 turns the rule off.
	sv = store.Server{Restarts: daily("04:00")}
	if n := nextRestart(sv, at(0, 3, 0), at(0, 3, 59)); n.Skip != "" {
		t.Errorf("rule off: skip = %q", n.Skip)
	}
}

func TestUpdateWarnings(t *testing.T) {
	sv := store.Server{GameUpdate: "restart", ScriptPolicy: map[string]string{"a": store.ScriptManual, "b": store.ScriptRestart}}
	if w := UpdateWarnings(sv); !slices.Equal(w, []string{"noRestartForUpdates", "noRestartForScripts"}) {
		t.Errorf("no restarts: %v", w)
	}
	sv.Restarts = daily("04:00")
	if w := UpdateWarnings(sv); w != nil {
		t.Errorf("with restarts: %v", w)
	}
	if w := UpdateWarnings(store.Server{GameUpdate: "manual"}); w != nil {
		t.Errorf("manual: %v", w)
	}
}
