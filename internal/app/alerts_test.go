package app

import (
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/store"
)

// alertRun feeds a rule one round of readings every 15 seconds, like the collect loop, and returns what it sent
// with the round's time.
type alertRun struct {
	tracks map[string]*alertTrack
	rule   store.AlertRule
	now    time.Time
	sent   []string
}

func newAlertRun(r store.AlertRule) *alertRun {
	return &alertRun{tracks: map[string]*alertTrack{}, rule: r, now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
}

// feed runs rounds for d, each with the readings fn returns (nil = no reading).
func (ar *alertRun) feed(d time.Duration, fn func() []alertReading) {
	for end := ar.now.Add(d); ar.now.Before(end); ar.now = ar.now.Add(15 * time.Second) {
		for _, f := range evalRule(ar.tracks, ar.rule, fn(), ar.now) {
			s := "trip " + f.Reading.Key
			if f.Recovered {
				s = "ok " + f.Reading.Key
			}
			ar.sent = append(ar.sent, s)
		}
	}
}

func cpu(id string, v float64) func() []alertReading {
	return func() []alertReading { return []alertReading{{Key: id, ServerID: id, Server: id, Value: v}} }
}

func none() []alertReading { return nil }

func TestAlertTripsOnlyAfterTheDuration(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 3})
	ar.feed(3*time.Minute, cpu("a", 95)) // rounds up to 2:45
	if len(ar.sent) != 0 {
		t.Fatalf("tripped early: %v", ar.sent)
	}
	ar.feed(15*time.Second, cpu("a", 95))
	if strings.Join(ar.sent, ",") != "trip a" {
		t.Fatalf("got %v", ar.sent)
	}
	ar.feed(10*time.Minute, cpu("a", 99))
	if len(ar.sent) != 1 {
		t.Fatalf("sent again while still high: %v", ar.sent)
	}
}

func TestAlertDipResetsTheDurationWindow(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 3})
	ar.feed(2*time.Minute, cpu("a", 95))
	ar.feed(15*time.Second, cpu("a", 50))
	ar.feed(2*time.Minute, cpu("a", 95))
	if len(ar.sent) != 0 {
		t.Fatalf("a dip should start the window over: %v", ar.sent)
	}
	ar.feed(time.Minute+15*time.Second, cpu("a", 95))
	if len(ar.sent) != 1 {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertZeroMinutesTripsOnTheFirstReading(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerMem, Enabled: true, Threshold: 4, Minutes: 0})
	ar.feed(15*time.Second, cpu("a", 4.5))
	if strings.Join(ar.sent, ",") != "trip a" {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertRecoversAfterACalmMinute(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1})
	ar.feed(2*time.Minute, cpu("a", 95))
	// Back under, but bouncing over the line before a calm minute passes: no recovery yet.
	ar.feed(45*time.Second, cpu("a", 80))
	ar.feed(15*time.Second, cpu("a", 92))
	ar.feed(45*time.Second, cpu("a", 80))
	if strings.Join(ar.sent, ",") != "trip a" {
		t.Fatalf("got %v", ar.sent)
	}
	ar.feed(30*time.Second, cpu("a", 80))
	if strings.Join(ar.sent, ",") != "trip a,ok a" {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertCooldownKeepsAFlappingValueQuiet(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1, Cooldown: 30})
	for i := 0; i < 5; i++ { // five spikes within 25 minutes
		ar.feed(2*time.Minute, cpu("a", 95))
		ar.feed(3*time.Minute, cpu("a", 50))
	}
	if strings.Join(ar.sent, ",") != "trip a,ok a" {
		t.Fatalf("only the first trip and its recovery should go out: %v", ar.sent)
	}
	// Still high when the cooldown runs out: it's sent then, without waiting for a new trip.
	ar.feed(10*time.Minute, cpu("a", 95))
	if strings.Join(ar.sent, ",") != "trip a,ok a,trip a" {
		t.Fatalf("got %v", ar.sent)
	}
	ar.feed(2*time.Minute, cpu("a", 50))
	if strings.Join(ar.sent, ",") != "trip a,ok a,trip a,ok a" {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertQuietTripHasNoRecovery(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1, Cooldown: 60})
	ar.feed(2*time.Minute, cpu("a", 95))
	ar.feed(2*time.Minute, cpu("a", 50))
	ar.feed(2*time.Minute, cpu("a", 95)) // inside the cooldown
	ar.feed(2*time.Minute, cpu("a", 50))
	if strings.Join(ar.sent, ",") != "trip a,ok a" {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertMissingReadingsDropAnAlertQuietly(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1, Cooldown: 30})
	ar.feed(2*time.Minute, cpu("a", 95))
	ar.feed(alertStale+time.Minute, none) // the server stopped
	if strings.Join(ar.sent, ",") != "trip a" {
		t.Fatalf("got %v", ar.sent)
	}
	if tr := ar.tracks[store.AlertServerCPU+"|a"]; tr == nil || tr.firing {
		t.Fatalf("the cooldown should be kept, the trip dropped: %+v", tr)
	}
	// Back up and fine: nothing to send. Once the cooldown is over the track is forgotten.
	ar.feed(time.Minute, cpu("a", 40))
	ar.feed(30*time.Minute, none)
	if len(ar.sent) != 1 || len(ar.tracks) != 0 {
		t.Fatalf("sent %v, tracks %d", ar.sent, len(ar.tracks))
	}
}

func TestAlertShortGapDoesNotRecoverOrRetrip(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1})
	ar.feed(2*time.Minute, cpu("a", 95))
	ar.feed(time.Minute, none)
	ar.feed(5*time.Minute, cpu("a", 95))
	if strings.Join(ar.sent, ",") != "trip a" {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertScopeAndThingsAreSeparate(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1, Servers: []string{"a"}})
	ar.feed(2*time.Minute, func() []alertReading {
		return []alertReading{{Key: "a", ServerID: "a", Value: 95}, {Key: "b", ServerID: "b", Value: 99}}
	})
	if strings.Join(ar.sent, ",") != "trip a" {
		t.Fatalf("only the chosen server: %v", ar.sent)
	}
	// Each server has its own cooldown.
	ar.rule.Servers = nil
	ar.feed(2*time.Minute, func() []alertReading {
		return []alertReading{{Key: "a", ServerID: "a", Value: 95}, {Key: "b", ServerID: "b", Value: 99}}
	})
	if strings.Join(ar.sent, ",") != "trip a,trip b" {
		t.Fatalf("got %v", ar.sent)
	}
}

func TestAlertDriveScope(t *testing.T) {
	r := store.AlertRule{Kind: store.AlertDiskFree, Threshold: 5, Servers: []string{"a"}}
	cases := []struct {
		rd   alertReading
		want bool
	}{
		{alertReading{Servers: []string{"a", "b"}}, true},
		{alertReading{Servers: []string{"b"}}, false},
		{alertReading{Servers: []string{"b"}, Panel: true}, true},
	}
	for i, c := range cases {
		if got := alertInScope(r, c.rd); got != c.want {
			t.Errorf("%d: got %v", i, got)
		}
	}
	// Machine-wide rules ignore a server list.
	if !alertInScope(store.AlertRule{Kind: store.AlertHostMem, Servers: []string{"a"}}, alertReading{Key: "host"}) {
		t.Error("host memory should always be in scope")
	}
	if !alertOver(r, 4.9) || alertOver(r, 5.1) {
		t.Error("free disk space alerts below the threshold")
	}
}

func TestAlertTurningARuleOffForgetsIt(t *testing.T) {
	ar := newAlertRun(store.AlertRule{Kind: store.AlertServerCPU, Enabled: true, Threshold: 90, Minutes: 1})
	ar.feed(2*time.Minute, cpu("a", 95))
	ar.rule.Enabled = false
	ar.feed(time.Minute, cpu("a", 50))
	if strings.Join(ar.sent, ",") != "trip a" || len(ar.tracks) != 0 {
		t.Fatalf("sent %v, tracks %d", ar.sent, len(ar.tracks))
	}
}

func TestAlertEventNamesTheThingWithoutPaths(t *testing.T) {
	e := alertEvent(alertFire{Rule: store.AlertRule{Kind: store.AlertDiskFree, Threshold: 5}, Reading: alertReading{Key: "drive:C:", Subject: "C:", Value: 3.25, Names: []string{"Main"}, Panel: true}}, time.Now())
	if e.Kind != "alert" || e.Phrase != "alert.diskFree" || e.ServerID != "" || e.Vars["subject"] != "@drive|name=C:" || e.Link != "/statistics" {
		t.Fatalf("event %+v", e)
	}
	got := map[string]string{}
	for _, f := range e.Fields {
		got[f.Label] = f.Value
	}
	if got["f.now"] != "3.2 GB" || got["f.limit"] != "5.0 GB" || got["f.usedBy"] != "LatchAdmin, Main" {
		t.Fatalf("fields %v", got)
	}
	ok := alertEvent(alertFire{Rule: store.AlertRule{Kind: store.AlertResource, Threshold: 10, Minutes: 5}, Reading: alertReading{ServerID: "x", Server: "Main", Subject: "chat", Value: 4}, Recovered: true, Lasted: 12 * time.Minute}, time.Now())
	if ok.Phrase != "alert.resourceMs.ok" || ok.Link != "/servers/x/performance" || ok.Fields[len(ok.Fields)-1].Value != "12m 0s" {
		t.Fatalf("recovery %+v", ok)
	}
}

func TestNetworkDriveIsNamedInTheMessageLanguage(t *testing.T) {
	e := alertEvent(alertFire{Rule: store.AlertRule{Kind: store.AlertDiskFree, Threshold: 5}, Reading: alertReading{Key: `drive:\nas\share`, Value: 1}}, time.Now())
	if e.Vars["subject"] != "@networkDrive" {
		t.Fatalf("subject %q", e.Vars["subject"])
	}
	head := func(lang string) string {
		return notify.Message(e, lang, "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)[0]["content"].(string)
	}
	if h := head("en"); !strings.Contains(h, "Low disk space on a network drive") || !strings.Contains(h, "is free on a network drive") {
		t.Errorf("en %q", h)
	}
	if h := head("tr"); !strings.Contains(h, "ağ sürücüsünde yer azaldı") {
		t.Errorf("tr %q", h)
	}
	c := alertEvent(alertFire{Rule: store.AlertRule{Kind: store.AlertDiskFree, Threshold: 5}, Reading: alertReading{Key: "drive:C:", Subject: "C:", Value: 1}}, time.Now())
	if h := notify.Message(c, "en", "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)[0]["content"].(string); !strings.Contains(h, `drive C\:`) {
		t.Errorf("en letter %q", h)
	}
}

func TestResourceAlertsOfOneServerShareAMessage(t *testing.T) {
	rule := store.AlertRule{Kind: store.AlertResource, Threshold: 10, Minutes: 1}
	res := func(server, name string, ms float64, ok bool) alertFire {
		return alertFire{Rule: rule, Reading: alertReading{Key: server + "/" + name, ServerID: server, Server: server, Subject: name, Value: ms}, Recovered: ok}
	}
	cpuFire := alertFire{Rule: store.AlertRule{Kind: store.AlertServerCPU, Threshold: 90}, Reading: alertReading{Key: "a", ServerID: "a", Value: 95}}
	fires := []alertFire{res("a", "chat", 12, false), cpuFire, res("a", "police", 30, false), res("a", "cars", 15, false), res("a", "jobs", 11, false), res("b", "chat", 14, false), res("a", "bank", 3, true)}
	got := groupResourceFires(fires)
	// a's four trips, the CPU alert, b's trip and a's recovery.
	if len(got) != 4 {
		t.Fatalf("%d messages: %+v", len(got), got)
	}
	g := got[0]
	if g.Reading.Subject != "police" || len(g.Others) != 3 || g.Others[0].Subject != "cars" || g.Others[2].Subject != "jobs" {
		t.Fatalf("group %+v", g)
	}
	e := alertEvent(g, time.Now())
	if e.Phrase != "alert.resourceMs.many" || e.Vars["count"] != "4" || e.Vars["subject"] != "police, cars, chat" {
		t.Fatalf("event %+v", e)
	}
	if got[1].Rule.Kind != store.AlertServerCPU || len(got[2].Others) != 0 || !got[3].Recovered {
		t.Fatalf("others %+v", got[1:])
	}
	if p := alertEvent(got[2], time.Now()).Phrase; p != "alert.resourceMs" {
		t.Errorf("single resource phrase %q", p)
	}
}
