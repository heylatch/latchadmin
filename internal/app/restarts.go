package app

import (
	"sort"
	"time"

	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// Restart kinds.
const (
	RestartScheduled = "scheduled" // one of the daily restart times
	RestartOnce      = "once"      // the one-off restart
	RestartWaited    = "waited"    // the end of a wait for the server to empty (see empty.go)
)

// Why a restart won't run.
const (
	SkipNext   = "skipNext" // someone chose to skip the next scheduled restart
	SkipRecent = "recent"   // the server will have started less than RestartMinUptime hours before it
)

// Occurrence is one coming restart of a server.
type Occurrence struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind"`
	Skip string    `json:"skip,omitempty"` // why it won't run; empty when it will
}

// NextRestart is a server's next restart. When that one is skipped, Then is the first after it that will run.
type NextRestart struct {
	Occurrence
	Then *Occurrence `json:"then,omitempty"`
}

// restartHorizon is how far ahead restarts are looked for: a week covers every weekday choice.
const restartHorizon = 8 * 24 * time.Hour

// occurrences lists sv's restarts after `after` and up to `until`, in order, in after's time zone. It is the one
// place that decides when a server restarts: the scheduler, the restart warnings and the panel all use it.
//
// started is when the running server started (zero when it isn't running). A scheduled restart that comes less
// than RestartMinUptime hours after it is marked skipped, and every restart that does run counts as a new start for
// the ones after it.
func occurrences(sv store.Server, after, until, started time.Time) []Occurrence {
	loc := after.Location()
	var out []Occurrence
	for d := time.Date(after.Year(), after.Month(), after.Day(), 0, 0, 0, 0, loc); !d.After(until); d = d.AddDate(0, 0, 1) {
		for _, r := range sv.Restarts {
			hm, err := time.Parse("15:04", r.At)
			if err != nil || !r.On(d.Weekday()) {
				continue
			}
			t := time.Date(d.Year(), d.Month(), d.Day(), hm.Hour(), hm.Minute(), 0, 0, loc)
			if t.After(after) && !t.After(until) {
				out = append(out, Occurrence{At: t, Kind: RestartScheduled})
			}
		}
	}
	if once := sv.RestartOnce; !once.IsZero() && once.After(after) && !once.After(until) {
		out = append(out, Occurrence{At: once.In(loc), Kind: RestartOnce})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	// Two restarts at the same moment are one restart; the one-off wins, as it can't be skipped.
	merged := out[:0]
	for _, o := range out {
		if n := len(merged); n > 0 && merged[n-1].At.Equal(o.At) {
			if o.Kind == RestartOnce {
				merged[n-1] = o
			}
			continue
		}
		merged = append(merged, o)
	}
	out = merged
	minUp := time.Duration(sv.RestartMinUptime) * time.Hour
	for i := range out {
		o := &out[i]
		if o.Kind == RestartScheduled {
			switch {
			case !sv.SkipRestart.IsZero() && o.At.Equal(sv.SkipRestart):
				o.Skip = SkipNext
			case minUp > 0 && !started.IsZero() && o.At.Sub(started) < minUp:
				o.Skip = SkipRecent
			}
		}
		if o.Skip == "" && !started.IsZero() {
			started = o.At
		}
	}
	return out
}

// nextRestart is sv's next restart after now, or nil when it has none.
func nextRestart(sv store.Server, now, started time.Time) *NextRestart {
	list := occurrences(sv, now, now.Add(restartHorizon), started)
	if len(list) == 0 {
		return nil
	}
	n := &NextRestart{Occurrence: list[0]}
	if n.Skip != "" {
		for _, o := range list[1:] {
			if o.Skip == "" {
				then := o
				n.Then = &then
				break
			}
		}
	}
	return n
}

// NextScheduled is the first daily restart after now, skipped or not: the one "Skip the next restart" skips.
func NextScheduled(sv store.Server, now time.Time) (time.Time, bool) {
	sv.RestartOnce = time.Time{}
	for _, o := range occurrences(sv, now, now.Add(restartHorizon), time.Time{}) {
		if o.Kind == RestartScheduled {
			return o.At, true
		}
	}
	return time.Time{}, false
}

// runningSince is when the server started, or zero when it isn't running.
func (a *App) runningSince(id string) time.Time {
	st := a.Proc(id).Status()
	if st.State != supervisor.Running {
		return time.Time{}
	}
	return st.StartedAt
}

// NextRestart is the server's next restart as the panel shows it, or nil when none is set.
func (a *App) NextRestart(sv store.Server) *NextRestart {
	return nextRestart(sv, time.Now(), a.runningSince(sv.ID))
}

// UpdateWarnings lists problems with how the server gets updates: "noRestartForUpdates" when game updates wait
// for a scheduled restart and "noRestartForScripts" when Latch scripts wait for a restart, but the server has no
// daily restart times.
func UpdateWarnings(sv store.Server) []string {
	if len(sv.Restarts) > 0 {
		return nil
	}
	var out []string
	if sv.GameUpdate == "restart" {
		out = append(out, "noRestartForUpdates")
	}
	for _, p := range sv.ScriptPolicy {
		if p == store.ScriptRestart {
			out = append(out, "noRestartForScripts")
			break
		}
	}
	return out
}
