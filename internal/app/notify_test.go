package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/store"
)

func TestWantsSkipsReplacedEvent(t *testing.T) {
	crashOnly := store.Webhook{Enabled: true, Events: []string{"server.crash"}}
	both := store.Webhook{Enabled: true, Events: []string{"server.crash", "server.crashLoop"}}
	loopOnly := store.Webhook{Enabled: true, Events: []string{"server.crashLoop"}, Servers: []string{"a"}}
	crash := notify.Event{Kind: "server.crash", ServerID: "a", Unless: "server.crashLoop"}
	loop := notify.Event{Kind: "server.crashLoop", ServerID: "a"}
	// Each channel hears about the crash loop exactly once.
	for _, c := range []struct {
		name        string
		w           store.Webhook
		crash, loop bool
	}{
		{"crash only", crashOnly, true, false},
		{"both", both, false, true},
		{"loop only", loopOnly, false, true},
	} {
		if got := wants(c.w, crash); got != c.crash {
			t.Errorf("%s: crash event %v, want %v", c.name, got, c.crash)
		}
		if got := wants(c.w, loop); got != c.loop {
			t.Errorf("%s: loop event %v, want %v", c.name, got, c.loop)
		}
	}
	// A plain crash still reaches a channel that has both.
	if !wants(both, notify.Event{Kind: "server.crash", ServerID: "a"}) {
		t.Error("plain crash skipped")
	}
	// Other servers and turned off webhooks don't get it.
	if wants(loopOnly, notify.Event{Kind: "server.crashLoop", ServerID: "b"}) {
		t.Error("server filter ignored")
	}
	off := both
	off.Enabled = false
	if wants(off, loop) {
		t.Error("disabled webhook got an event")
	}
}

func TestMachineWideAlertsSkipScopedWebhooks(t *testing.T) {
	all := store.Webhook{Enabled: true, Events: []string{"alert", "panel.available"}}
	scoped := store.Webhook{Enabled: true, Events: []string{"alert", "panel.available"}, Servers: []string{"a"}}
	disk := notify.Event{Kind: "alert", Phrase: "alert.diskFree"}
	if !wants(all, disk) {
		t.Error("an all-servers webhook missed a disk alert")
	}
	// A drive's message names every server on it, also ones outside the webhook's list.
	if wants(scoped, disk) {
		t.Error("a scoped webhook got a machine-wide alert")
	}
	if !wants(scoped, notify.Event{Kind: "alert", Phrase: "alert.serverCpu", ServerID: "a"}) {
		t.Error("a scoped webhook missed its own server's alert")
	}
	if !wants(scoped, notify.Event{Kind: "panel.available"}) {
		t.Error("a scoped webhook missed a panel-wide event")
	}
}

// Players and scripts can raise moderation events as fast as they like: each server gets 20 of them posted a minute,
// and one message afterwards says how many more there were. Other events, and other servers, aren't held back.
func TestModerationBudget(t *testing.T) {
	a := gameApp(t)
	t0 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	mod := func(kind, server string, at time.Time) {
		a.notifyAt(notify.Event{Kind: kind, ServerID: server, Server: "Server " + server, Vars: map[string]string{"player": "x"}}, at)
	}
	kinds := func(list []notify.Event) map[string]int {
		out := map[string]int{}
		for _, e := range list {
			out[e.ServerID+" "+e.Kind]++
		}
		return out
	}
	for i := range 30 {
		mod("player.warn", "s1", t0.Add(time.Duration(i)*time.Second))
	}
	for range 7 {
		mod("report.new", "s1", t0.Add(40*time.Second))
	}
	for range 5 {
		mod("player.kick", "s2", t0.Add(40*time.Second))
		a.notifyAt(notify.Event{Kind: "server.crash", ServerID: "s1"}, t0.Add(40*time.Second))
	}
	got := kinds(events(a))
	if want := map[string]int{"s1 player.warn": modPerWindow, "s2 player.kick": 5, "s1 server.crash": 5}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("queued %v, want %v", got, want)
	}
	// Nothing is said while the minute runs; when it's over, one message for the server that went past its budget.
	a.tidyNotes(t0.Add(59 * time.Second))
	if left := events(a); len(left) != 0 {
		t.Fatalf("before the minute is over: %+v", left)
	}
	a.tidyNotes(t0.Add(61 * time.Second))
	more := events(a)
	if len(more) != 1 || more[0].Kind != notify.More || more[0].ServerID != "s1" || more[0].Server != "Server s1" || more[0].Link != "/servers/s1/players?view=log" ||
		more[0].Vars["limit"] != "20" || fmt.Sprint(more[0].Skipped) != fmt.Sprint(map[string]int{"player.warn": 10, "report.new": 7}) {
		t.Fatalf("summary = %+v", more)
	}
	a.tidyNotes(t0.Add(2 * time.Minute))
	if left := events(a); len(left) != 0 {
		t.Fatalf("said twice: %+v", left)
	}
	// Each webhook hears how many of the events it picked were left out, in its own language; one that picked none
	// of them, covers another server or is off hears nothing.
	for _, c := range []struct {
		name string
		w    store.Webhook
		want string
	}{
		{"everything", store.Webhook{Enabled: true, Events: []string{"player.warn", "report.new", "server.crash"}}, "17"},
		{"reports only", store.Webhook{Enabled: true, Events: []string{"report.new"}, Servers: []string{"s1"}}, "7"},
		{"kicks only", store.Webhook{Enabled: true, Events: []string{"player.kick", "server.crash"}}, ""},
		{"another server", store.Webhook{Enabled: true, Events: []string{"report.new"}, Servers: []string{"s2"}}, ""},
		{"off", store.Webhook{Events: []string{"report.new"}}, ""},
	} {
		e, ok := forWebhook(c.w, more[0])
		if ok != (c.want != "") || (ok && (len(e.Fields) != 1 || e.Fields[0] != notify.Field{Label: "f.notPosted", Value: c.want})) {
			t.Errorf("%s: %v %+v", c.name, ok, e.Fields)
		}
	}
	if len(more[0].Fields) != 0 {
		t.Error("one webhook's number stayed on the event")
	}
	// The next minute starts over. Without a tidy in between, the summary comes ahead of the next event.
	t1 := t0.Add(3 * time.Minute)
	for range modPerWindow + 2 {
		mod("player.ban", "s1", t1)
	}
	if got := kinds(events(a)); got["s1 player.ban"] != modPerWindow || len(got) != 1 {
		t.Fatalf("second minute: %v", got)
	}
	mod("player.unban", "s1", t1.Add(modWindow))
	next := events(a)
	if len(next) != 2 || next[0].Kind != notify.More || next[0].Skipped["player.ban"] != 2 || next[1].Kind != "player.unban" {
		t.Fatalf("after the second minute: %+v", next)
	}
	// An event that fit the budget but not the queue is counted too.
	for range cap(a.notes) {
		a.notifyAt(notify.Event{Kind: "server.ready", ServerID: "s2"}, t1)
	}
	mod("player.kick", "s2", t1)
	_ = events(a)
	a.tidyNotes(t1.Add(modWindow))
	if full := events(a); len(full) != 1 || full[0].ServerID != "s2" || full[0].Skipped["player.kick"] != 1 {
		t.Fatalf("after a full queue: %+v", full)
	}
	// A removed server leaves nothing behind.
	mod("player.kick", "s2", t1.Add(2*modWindow))
	a.budget.forget("s2")
	if len(a.budget.servers) != 1 {
		t.Errorf("windows = %v", a.budget.servers)
	}
}
