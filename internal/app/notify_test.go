package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/secret"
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
	// An event that fit the budget but not the moderation line is counted too, and a full moderation line keeps no
	// other event out.
	for range cap(a.modNotes) {
		a.modNotes <- notify.Event{Kind: "player.warn", ServerID: "s9"}
	}
	mod("player.kick", "s2", t1)
	a.notifyAt(notify.Event{Kind: "server.crash", ServerID: "s2"}, t1)
	if got := kinds(events(a)); got["s2 server.crash"] != 1 || got["s2 player.kick"] != 0 {
		t.Fatalf("with a full moderation line: %v", got)
	}
	a.tidyNotes(t1.Add(modWindow))
	if full := events(a); len(full) != 1 || full[0].ServerID != "s2" || full[0].Skipped["player.kick"] != 1 {
		t.Fatalf("after a full line: %+v", full)
	}
	// A removed server leaves nothing behind.
	mod("player.kick", "s2", t1.Add(2*modWindow))
	a.budget.forget("s2")
	if len(a.budget.servers) != 1 {
		t.Errorf("windows = %v", a.budget.servers)
	}
}

// hookApp is a panel with Discord webhooks that each get these events, and a record of what was posted to them
// ("<webhook> <heading>") in place of Discord. onPost, when set, runs before each post is recorded.
func hookApp(t *testing.T, events []string, names ...string) (a *App, posted func() []string, onPost *func(string)) {
	t.Helper()
	a = gameApp(t)
	none := time.Duration(0)
	a.hookPause = &none
	byURL := map[string]string{}
	err := a.Store.Update(func(st *store.State) error {
		for i, name := range names {
			url := fmt.Sprintf("https://discord.com/api/webhooks/1234567%d/%040d", i, i)
			sealed, err := secret.Seal(url)
			if err != nil {
				return err
			}
			byURL[url] = name
			st.Webhooks = append(st.Webhooks, store.Webhook{ID: name, Name: name, URL: sealed, Lang: "en", Events: events, Enabled: true})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var log []string
	onPost = new(func(string))
	a.PostWebhook = func(_ context.Context, url string, msg map[string]any) error {
		head := msg["components"].([]map[string]any)[0]["components"].([]map[string]any)[0]["content"].(string)
		line := byURL[url] + " " + head
		if *onPost != nil {
			(*onPost)(line)
		}
		mu.Lock()
		defer mu.Unlock()
		log = append(log, line)
		return nil
	}
	return a, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(log) }, onPost
}

// kindsOf shortens posted lines to "<webhook> <crash|warn>".
func kindsOf(lines []string) []string {
	var out []string
	for _, l := range lines {
		hook, head, _ := strings.Cut(l, " ")
		switch {
		case strings.Contains(head, "crashed"):
			out = append(out, hook+" crash")
		case strings.Contains(head, "was warned"):
			out = append(out, hook+" warn")
		default:
			out = append(out, l)
		}
	}
	return out
}

// A crash goes out ahead of the moderation messages that were queued before it, and one that comes while a
// moderation message is on its way to several webhooks goes to all of them before that message reaches the next.
func TestCrashIsDeliveredAheadOfModeration(t *testing.T) {
	a, posted, _ := hookApp(t, []string{"server.crash", "player.warn"}, "one", "two")
	warn := notify.Event{Kind: "player.warn", ServerID: "s1", Server: "Main", Vars: map[string]string{"player": "x"}}
	crash := notify.Event{Kind: "server.crash", ServerID: "s1", Server: "Main", Vars: map[string]string{"restart": "@noRestart"}}
	for range 3 {
		a.Notify(warn)
	}
	a.Notify(crash)
	ctx := context.Background()
	never := make(chan time.Time)
	for range 4 {
		a.deliverNext(ctx, never)
	}
	want := []string{"one crash", "two crash", "one warn", "two warn", "one warn", "two warn", "one warn", "two warn"}
	if got := kindsOf(posted()); !slices.Equal(got, want) {
		t.Fatalf("posted %v, want %v", got, want)
	}
	// The crash happens while the first webhook is getting a warning.
	a, posted, onPost := hookApp(t, []string{"server.crash", "player.warn"}, "one", "two")
	fired := false
	*onPost = func(line string) {
		if !fired && strings.Contains(line, "was warned") {
			fired = true
			a.Notify(crash)
		}
	}
	a.Notify(warn)
	a.deliverNext(ctx, never)
	want = []string{"one warn", "one crash", "two crash", "two warn"}
	if got := kindsOf(posted()); !slices.Equal(got, want) {
		t.Fatalf("posted %v, want %v", got, want)
	}
	if left := events(a); len(left) != 0 {
		t.Fatalf("left in line: %+v", left)
	}
}

// The loop itself: everything queued is delivered, the summary of a moderation window included, and it stops with
// its context.
func TestDeliverLoop(t *testing.T) {
	a, posted, _ := hookApp(t, []string{"server.crash", "player.warn"}, "one")
	t0 := time.Now().Add(-2 * modWindow)
	for range modPerWindow + 3 {
		a.notifyAt(notify.Event{Kind: "player.warn", ServerID: "s1", Server: "Main", Vars: map[string]string{"player": "x"}}, t0)
	}
	a.Notify(notify.Event{Kind: "server.crash", ServerID: "s1", Server: "Main", Vars: map[string]string{"restart": "@noRestart"}})
	a.tidyNotes(time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.deliverLoop(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(posted()) < modPerWindow+2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop didn't stop")
	}
	got := posted()
	if len(got) != modPerWindow+2 || !strings.Contains(got[0], "crashed") || !strings.Contains(got[len(got)-1], "more moderation messages than are posted") {
		t.Fatalf("posted %d: first %q, last %q", len(got), got[0], got[len(got)-1])
	}
}

// A delivered message doesn't rewrite latchadmin.json just for its time: that waits up to a minute, in memory, where
// the Notifications page still gets it. A webhook that starts or stops failing is written at once.
func TestWebhookOutcomesAreWrittenSparingly(t *testing.T) {
	a, _, _ := hookApp(t, []string{"server.crash"}, "one", "two")
	file := filepath.Join(a.DataDir, "latchadmin.json")
	disk := func() []byte {
		t.Helper()
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	stored := func(id string) (w store.Webhook) {
		a.Store.Read(func(st *store.State) {
			for _, x := range st.Webhooks {
				if x.ID == id {
					w = x
				}
			}
		})
		return w
	}
	// check compares what latchadmin.json has and what the page shows for webhook "one".
	check := func(step string, fileAt, shownAt time.Time, fileErr, shownErr string) {
		t.Helper()
		w, now := stored("one"), a.WebhookNow(stored("one"))
		if !w.LastSentAt.Equal(fileAt) || w.LastError != fileErr {
			t.Errorf("%s: the file has %v %q, want %v %q", step, w.LastSentAt, w.LastError, fileAt, fileErr)
		}
		if !now.LastSentAt.Equal(shownAt) || now.LastError != shownErr {
			t.Errorf("%s: the page shows %v %q, want %v %q", step, now.LastSentAt, now.LastError, shownAt, shownErr)
		}
	}
	t0 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	down := errors.New("Discord answered HTTP 500: see https://discord.com/api/webhooks/1/secret")
	var never time.Time

	a.noteWebhook("one", nil, at(0)) // the first one ever is written
	check("first", at(0), at(0), "", "")
	before := disk()
	for s := 1; s <= 50; s++ {
		a.noteWebhook("one", nil, at(s))
		a.tidyNotes(at(s))
	}
	check("a busy minute", at(0), at(50), "", "")
	if !bytes.Equal(before, disk()) {
		t.Fatal("latchadmin.json was rewritten for a message's time")
	}
	a.tidyNotes(at(60)) // the minute is over
	check("after a minute", at(50), at(50), "", "")

	// It starts failing: written at once, with the time of the last message that arrived. The link is cut out.
	a.noteWebhook("one", nil, at(70))
	a.noteWebhook("one", down, at(71))
	check("failing", at(70), at(70), "Discord answered HTTP 500: see [link]", "Discord answered HTTP 500: see [link]")
	before = disk()
	a.noteWebhook("one", down, at(72))
	a.noteWebhook("one", errors.New("couldn't reach Discord: timeout"), at(73))
	check("still failing", at(70), at(70), "Discord answered HTTP 500: see [link]", "couldn't reach Discord: timeout")
	if !bytes.Equal(before, disk()) {
		t.Fatal("latchadmin.json was rewritten while the webhook kept failing")
	}
	// A new URL clears the error that waits, as it clears the stored one.
	a.WebhookRepointed("one")
	if w := a.WebhookNow(stored("one")); w.LastError != "" || !w.LastSentAt.Equal(at(70)) {
		t.Errorf("after a new URL: %+v", w)
	}
	a.noteWebhook("one", down, at(74))
	// It works again: written at once.
	a.noteWebhook("one", nil, at(75))
	check("recovered", at(75), at(75), "", "")
	if len(a.hooks.pending) != 0 {
		t.Errorf("still waiting: %v", a.hooks.pending)
	}

	// The other webhook's times were never mixed in, and a webhook removed meanwhile is left alone.
	if w := a.WebhookNow(stored("two")); !w.LastSentAt.Equal(never) || w.LastError != "" {
		t.Errorf("the other webhook: %+v", w)
	}
	a.noteWebhook("two", nil, at(80))
	a.noteWebhook("gone", nil, at(80))
	_ = a.Store.Update(func(st *store.State) error { st.Webhooks = st.Webhooks[:1]; return nil })
	a.tidyNotes(at(200))
	if len(a.hooks.pending) != 0 {
		t.Errorf("waiting after its webhook was removed: %v", a.hooks.pending)
	}

	// Shutting down writes what waits; and a real delivery goes through the same record.
	a.noteWebhook("one", nil, at(210))
	a.noteWebhook("one", nil, at(220))
	check("before shutdown", at(75), at(220), "", "")
	a.Shutdown()
	check("after shutdown", at(220), at(220), "", "")
	a.PostWebhook = func(context.Context, string, map[string]any) error { return down }
	a.deliver(context.Background(), notify.Event{Kind: "server.crash", ServerID: "s1", Server: "Main", Vars: map[string]string{"restart": "@noRestart"}})
	check("a failed delivery", at(220), at(220), "Discord answered HTTP 500: see [link]", "Discord answered HTTP 500: see [link]")
}
