package app

import (
	"testing"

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
