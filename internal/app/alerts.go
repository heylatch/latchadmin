package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/metrics"
	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// Threshold alerts: the collect loop reads CPU, memory, disk and resource time, and each enabled rule is checked
// against them every round. A rule trips once its value stays past the threshold for the rule's minutes, sends one
// alert, and one "back to normal" message when it recovers. One thing (a server, a drive, a resource) gets at most
// one alert per cooldown; a trip inside the cooldown stays quiet, and so does its recovery.

const (
	// alertCalm is how long a value must stay back under the threshold to count as recovered, so a value hovering
	// at the line doesn't post every round.
	alertCalm = time.Minute
	// alertStale drops a tripped alert quietly when its thing gives no readings this long (server stopped, drive or
	// resource gone): the stop or crash has its own message.
	alertStale = 10 * time.Minute
	// resmonFresh is how old the latest resource table may be to count as a reading.
	resmonFresh = 3 * time.Minute
	// driveRefresh is how often the drive of each folder is looked up again.
	driveRefresh = 10 * time.Minute
)

// alertReading is one value of one thing a rule watches.
type alertReading struct {
	Key      string  // what is measured: a server id, "host", a drive key, or "<server id>/<resource>"
	ServerID string  // the server it belongs to ("" for the machine and drives)
	Server   string  // server name
	Subject  string  // drive label ("" for a network drive) or resource name
	Value    float64 // percent, GB or ms per tick, as the rule's threshold
	// Drives: the servers whose folder is on it, and whether the panel's data folder is.
	Servers []string
	Names   []string
	Panel   bool
}

type alertAction int

const (
	alertNone alertAction = iota
	alertTrip
	alertRecover
)

// alertTrack is the state of one rule for one thing.
type alertTrack struct {
	overSince time.Time // first reading past the threshold in the current run (zero = not past it)
	okSince   time.Time // first reading back under it while tripped
	firing    bool
	trippedAt time.Time
	notified  bool      // the alert for this trip went out
	lastAlert time.Time // last alert sent, for the cooldown
	lastSeen  time.Time
	last      alertReading
}

// step feeds one reading (have = false when the thing gave none this round) and says what to send.
func (t *alertTrack) step(have, over bool, now time.Time, hold, cooldown time.Duration) alertAction {
	if !have {
		t.overSince, t.okSince = time.Time{}, time.Time{}
		if t.firing && now.Sub(t.lastSeen) >= alertStale {
			t.firing, t.notified = false, false
		}
		return alertNone
	}
	t.lastSeen = now
	if over {
		t.okSince = time.Time{}
		if t.overSince.IsZero() {
			t.overSince = now
		}
		if !t.firing && now.Sub(t.overSince) >= hold {
			t.firing, t.notified, t.trippedAt = true, false, now
		}
		// A trip inside the cooldown waits: if it's still on once the cooldown is over, it's sent then.
		if t.firing && !t.notified && (t.lastAlert.IsZero() || now.Sub(t.lastAlert) >= cooldown) {
			t.notified, t.lastAlert = true, now
			return alertTrip
		}
		return alertNone
	}
	t.overSince = time.Time{}
	if !t.firing {
		return alertNone
	}
	if t.okSince.IsZero() {
		t.okSince = now
	}
	if now.Sub(t.okSince) < alertCalm {
		return alertNone
	}
	sent := t.notified
	t.firing, t.notified, t.okSince = false, false, time.Time{}
	if sent {
		return alertRecover
	}
	return alertNone
}

// idle reports whether the track holds nothing worth keeping.
func (t *alertTrack) idle(now time.Time, cooldown time.Duration) bool {
	return !t.firing && t.overSince.IsZero() && (t.lastAlert.IsZero() || now.Sub(t.lastAlert) >= cooldown)
}

// alertFire is a message to send.
type alertFire struct {
	Rule      store.AlertRule
	Reading   alertReading
	Recovered bool
	Lasted    time.Duration // recoveries: how long it was tripped
	// Others are the server's other resources that tripped (or recovered) in the same round, slowest first; they
	// share one message with Reading, the slowest.
	Others []alertReading
}

// groupResourceFires folds one server's resource alerts of one round into one message. A hitch on a busy server
// pushes every resource past the limit at once, and a message per resource would flood the channel and could fill
// the notification queue, which then drops events such as a crash.
func groupResourceFires(fires []alertFire) []alertFire {
	var out []alertFire
	at := map[string]int{}
	for _, f := range fires {
		if f.Rule.Kind != store.AlertResource {
			out = append(out, f)
			continue
		}
		key := fmt.Sprintf("%s|%t", f.Reading.ServerID, f.Recovered)
		i, ok := at[key]
		if !ok {
			at[key] = len(out)
			out = append(out, f)
			continue
		}
		g := &out[i]
		if f.Reading.Value > g.Reading.Value {
			g.Reading, f.Reading = f.Reading, g.Reading
		}
		g.Others = append(g.Others, f.Reading)
		g.Lasted = max(g.Lasted, f.Lasted)
	}
	for i := range out {
		sort.SliceStable(out[i].Others, func(a, b int) bool { return out[i].Others[a].Value > out[i].Others[b].Value })
	}
	return out
}

// alertOver reports whether a value is past a rule's threshold: under it for free disk space, over it otherwise.
func alertOver(r store.AlertRule, v float64) bool {
	if r.Kind == store.AlertDiskFree {
		return v < r.Threshold
	}
	return v > r.Threshold
}

// alertInScope reports whether a rule covers a reading: every server, or one of the chosen ones. A drive is covered
// when the panel's data folder or a chosen server's folder is on it; the machine always is.
func alertInScope(r store.AlertRule, rd alertReading) bool {
	if len(r.Servers) == 0 || !store.AlertLimits[r.Kind].PerServer {
		return true
	}
	if rd.ServerID != "" {
		return slices.Contains(r.Servers, rd.ServerID)
	}
	if rd.Panel {
		return true
	}
	for _, id := range rd.Servers {
		if slices.Contains(r.Servers, id) {
			return true
		}
	}
	return false
}

// evalRule steps every thing a rule watches with this round's readings and returns what to send. Things that gave
// no reading (or left the rule's scope) are stepped as missing, and forgotten once there's nothing to remember.
func evalRule(tracks map[string]*alertTrack, r store.AlertRule, readings []alertReading, now time.Time) []alertFire {
	prefix := r.Kind + "|"
	if !r.Enabled {
		for k := range tracks {
			if strings.HasPrefix(k, prefix) {
				delete(tracks, k)
			}
		}
		return nil
	}
	hold := time.Duration(r.Minutes) * time.Minute
	cooldown := time.Duration(r.CooldownMinutes()) * time.Minute
	var out []alertFire
	seen := map[string]bool{}
	for _, rd := range readings {
		if !alertInScope(r, rd) {
			continue
		}
		key := prefix + rd.Key
		seen[key] = true
		t := tracks[key]
		if t == nil {
			t = &alertTrack{}
			tracks[key] = t
		}
		t.last = rd
		trippedAt := t.trippedAt
		switch t.step(true, alertOver(r, rd.Value), now, hold, cooldown) {
		case alertTrip:
			out = append(out, alertFire{Rule: r, Reading: rd})
		case alertRecover:
			out = append(out, alertFire{Rule: r, Reading: rd, Recovered: true, Lasted: now.Sub(trippedAt)})
		}
	}
	for k, t := range tracks {
		if !strings.HasPrefix(k, prefix) || seen[k] {
			continue
		}
		t.step(false, false, now, hold, cooldown)
		if t.idle(now, cooldown) {
			delete(tracks, k)
		}
	}
	return out
}

// alertHub keeps the alert state in memory: a panel restart starts it over.
type alertHub struct {
	mu       sync.Mutex
	tracks   map[string]*alertTrack
	drives   map[string]metrics.Drive // folder → its drive
	drivesAt time.Time
}

// ActiveAlert is a tripped alert, for the alert rules card.
type ActiveAlert struct {
	Kind     string    `json:"kind"`
	ServerID string    `json:"serverId,omitempty"`
	Server   string    `json:"server,omitempty"`
	Subject  string    `json:"subject,omitempty"`
	Value    float64   `json:"value"`
	Since    time.Time `json:"since"`
}

// ActiveAlerts lists the alerts that are tripped and were sent, oldest first.
func (a *App) ActiveAlerts() []ActiveAlert {
	a.alerts.mu.Lock()
	defer a.alerts.mu.Unlock()
	out := []ActiveAlert{}
	for k, t := range a.alerts.tracks {
		if !t.firing || !t.notified {
			continue
		}
		kind, _, _ := strings.Cut(k, "|")
		out = append(out, ActiveAlert{Kind: kind, ServerID: t.last.ServerID, Server: t.last.Server, Subject: t.last.Subject, Value: t.last.Value, Since: t.trippedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	return out
}

// checkAlerts runs once per collect round, after the samples are recorded.
func (a *App) checkAlerts(servers []store.Server, host metrics.Sample, info metrics.HostInfo, now time.Time) {
	rules := a.Store.AlertRules()
	if !slices.ContainsFunc(rules, func(r store.AlertRule) bool { return r.Enabled }) {
		a.alerts.mu.Lock()
		a.alerts.tracks = nil
		a.alerts.mu.Unlock()
		return
	}
	readings := a.alertReadings(rules, servers, host, info, now)
	a.alerts.mu.Lock()
	if a.alerts.tracks == nil {
		a.alerts.tracks = map[string]*alertTrack{}
	}
	var fires []alertFire
	for _, r := range rules {
		fires = append(fires, evalRule(a.alerts.tracks, r, readings[r.Kind], now)...)
	}
	a.alerts.mu.Unlock()
	for _, f := range groupResourceFires(fires) {
		a.Notify(alertEvent(f, now))
	}
}

// alertReadings measures what the enabled rules need.
func (a *App) alertReadings(rules []store.AlertRule, servers []store.Server, host metrics.Sample, info metrics.HostInfo, now time.Time) map[string][]alertReading {
	on := map[string]bool{}
	for _, r := range rules {
		on[r.Kind] = r.Enabled
	}
	out := map[string][]alertReading{}
	if on[store.AlertHostMem] && info.MemTotal > 0 && host.Mem > 0 {
		out[store.AlertHostMem] = []alertReading{{Key: "host", Value: float64(host.Mem) / float64(info.MemTotal) * 100}}
	}
	for _, sv := range servers {
		p := a.Proc(sv.ID)
		st := p.Status()
		if st.State != supervisor.Running {
			continue
		}
		base := alertReading{Key: sv.ID, ServerID: sv.ID, Server: sv.Name}
		if on[store.AlertServerCPU] || on[store.AlertServerMem] {
			// CPU is the average of the last minute: single 15-second samples jump around too much.
			var cpu float64
			var n int
			var mem uint64
			for _, s := range a.Metrics.Recent(sv.ID, now.Add(-time.Minute).Unix()) {
				if s.Up {
					cpu, n, mem = cpu+float64(s.CPU), n+1, s.Mem
				}
			}
			if n > 0 {
				c, m := base, base
				c.Value, m.Value = cpu/float64(n), float64(mem)/(1<<30)
				out[store.AlertServerCPU] = append(out[store.AlertServerCPU], c)
				out[store.AlertServerMem] = append(out[store.AlertServerMem], m)
			}
		}
		if on[store.AlertResource] {
			a.resmon.mu.Lock()
			pts := a.resmon.points[sv.ID]
			var last resmonPoint
			if len(pts) > 0 {
				last = pts[len(pts)-1]
			}
			a.resmon.mu.Unlock()
			// Only a table from this run of the server, and a recent one.
			if last.T > 0 && now.Unix()-last.T <= int64(resmonFresh/time.Second) && !time.Unix(last.T, 0).Before(st.StartedAt.Truncate(time.Second)) {
				for _, row := range last.Rows {
					rd := base
					rd.Key, rd.Subject, rd.Value = sv.ID+"/"+row.Name, row.Name, row.MsPerTick
					out[store.AlertResource] = append(out[store.AlertResource], rd)
				}
			}
		}
	}
	if on[store.AlertDiskFree] {
		out[store.AlertDiskFree] = a.driveReadings(servers, now)
	}
	return out
}

// driveReadings measures free space on the panel's drive and on each server's drive, once per drive.
func (a *App) driveReadings(servers []store.Server, now time.Time) []alertReading {
	a.alerts.mu.Lock()
	if a.alerts.drives == nil || now.Sub(a.alerts.drivesAt) >= driveRefresh {
		a.alerts.drives, a.alerts.drivesAt = map[string]metrics.Drive{}, now
	}
	lookup := func(dir string) (metrics.Drive, bool) {
		if d, ok := a.alerts.drives[dir]; ok {
			return d, d.Key != ""
		}
		d, ok := metrics.DriveOf(dir)
		if !ok {
			d = metrics.Drive{}
		}
		a.alerts.drives[dir] = d
		return d, ok
	}
	byKey := map[string]*alertReading{}
	dirOf := map[string]string{}
	var order []string
	add := func(dir string, sv *store.Server) {
		d, ok := lookup(dir)
		if !ok {
			return
		}
		rd := byKey[d.Key]
		if rd == nil {
			rd = &alertReading{Key: "drive:" + d.Key, Subject: d.Label}
			byKey[d.Key], dirOf[d.Key] = rd, dir
			order = append(order, d.Key)
		}
		if sv == nil {
			rd.Panel = true
		} else if !slices.Contains(rd.Servers, sv.ID) {
			rd.Servers, rd.Names = append(rd.Servers, sv.ID), append(rd.Names, sv.Name)
		}
	}
	add(a.DataDir, nil)
	for i := range servers {
		add(servers[i].Dir, &servers[i])
	}
	a.alerts.mu.Unlock()
	var out []alertReading
	for _, k := range order {
		free, _, ok := metrics.DiskFree(dirOf[k])
		if !ok {
			continue
		}
		rd := *byKey[k]
		rd.Value = float64(free) / (1 << 30)
		out = append(out, rd)
	}
	return out
}

// alertValue writes a value the way its rule's threshold reads.
func alertValue(kind string, v float64) string {
	switch kind {
	case store.AlertServerCPU, store.AlertHostMem:
		return fmt.Sprintf("%.0f%%", v)
	case store.AlertResource:
		return fmt.Sprintf("%.1f ms", v)
	}
	return fmt.Sprintf("%.1f GB", v)
}

// alertEvent turns a trip or recovery into a Discord message for the webhooks that picked "Alerts".
func alertEvent(f alertFire, now time.Time) notify.Event {
	r, rd := f.Rule, f.Reading
	phrase := "alert." + r.Kind
	subject := rd.Subject
	vars := map[string]string{"limit": alertValue(r.Kind, r.Threshold)}
	switch {
	case r.Kind == store.AlertDiskFree && subject == "":
		subject = "@networkDrive"
	case r.Kind == store.AlertDiskFree:
		subject = "@drive|name=" + subject
	case len(f.Others) > 0:
		// Several resources: the slowest three by name, and how many there are.
		phrase += ".many"
		names := []string{rd.Subject}
		for _, o := range f.Others[:min(len(f.Others), 2)] {
			names = append(names, o.Subject)
		}
		subject = strings.Join(names, ", ")
		vars["count"] = fmt.Sprint(len(f.Others) + 1)
	}
	if f.Recovered {
		phrase += ".ok"
	}
	vars["subject"] = subject
	e := notify.Event{Kind: "alert", Phrase: phrase, ServerID: rd.ServerID, Server: rd.Server, At: now, Vars: vars}
	e.Link = "/statistics"
	if rd.ServerID != "" {
		e.Link = "/servers/" + rd.ServerID + "/performance"
	}
	e.Fields = append(e.Fields, notify.Field{Label: "f.now", Value: alertValue(r.Kind, rd.Value)}, notify.Field{Label: "f.limit", Value: alertValue(r.Kind, r.Threshold)})
	if f.Recovered {
		e.Fields = append(e.Fields, notify.Field{Label: "f.lasted", Value: duration(f.Lasted)})
	} else if r.Minutes > 0 {
		e.Fields = append(e.Fields, notify.Field{Label: "f.for", Value: fmt.Sprintf("@minutes|n=%d", r.Minutes)})
	}
	if r.Kind == store.AlertDiskFree {
		names := append([]string(nil), rd.Names...)
		if rd.Panel {
			names = append([]string{"LatchAdmin"}, names...)
		}
		e.Fields = append(e.Fields, notify.Field{Label: "f.usedBy", Value: strings.Join(names, ", ")})
	}
	return e
}
