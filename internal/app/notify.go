package app

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/buildinfo"
	"github.com/heylatch/latchadmin/internal/games"
	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
)

// Moderation events come from players and server scripts, as fast as those like. Each server gets modPerWindow of
// them posted per modWindow; the others are counted, and when the window ends one message says how many there were.
const (
	modPerWindow = 20
	modWindow    = time.Minute
)

// modCount is one server's moderation events in the window that began at start.
type modCount struct {
	start   time.Time
	name    string // the server's, for the summary
	posted  int
	skipped map[string]int // by event kind
}

// modBudget limits the moderation events queued for each server.
type modBudget struct {
	mu      sync.Mutex
	servers map[string]*modCount
}

// summary is the message about what a window left out, nil when it left nothing out.
func (c *modCount) summary(id string, now time.Time) *notify.Event {
	if len(c.skipped) == 0 {
		return nil
	}
	return &notify.Event{Kind: notify.More, ServerID: id, Server: c.name, Link: "/servers/" + id + "/players?view=log", At: now,
		Vars: map[string]string{"limit": strconv.Itoa(modPerWindow)}, Skipped: c.skipped}
}

// take reports whether a moderation event still fits its server's window, and counts it as left out when it doesn't.
// before is the summary of the server's previous window, when that one ended with events left out.
func (b *modBudget) take(e notify.Event, now time.Time) (ok bool, before *notify.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.servers[e.ServerID]
	if c != nil && now.Sub(c.start) >= modWindow {
		before, c = c.summary(e.ServerID, now), nil
	}
	if c == nil {
		if b.servers == nil {
			b.servers = map[string]*modCount{}
		}
		c = &modCount{start: now}
		b.servers[e.ServerID] = c
	}
	c.name = e.Server
	if c.posted < modPerWindow {
		c.posted++
		return true, before
	}
	b.skipLocked(c, e.Kind)
	return false, before
}

func (b *modBudget) skipLocked(c *modCount, kind string) {
	if c.skipped == nil {
		c.skipped = map[string]int{}
	}
	c.skipped[kind]++
}

// skip counts an event that fit the window but found the queue full, so the summary tells about it too.
func (b *modBudget) skip(e notify.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.servers[e.ServerID]; c != nil {
		b.skipLocked(c, e.Kind)
	}
}

// ended returns the summaries of the windows that are over, and forgets those windows.
func (b *modBudget) ended(now time.Time) []notify.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []notify.Event
	for id, c := range b.servers {
		if now.Sub(c.start) < modWindow {
			continue
		}
		if e := c.summary(id, now); e != nil {
			out = append(out, *e)
		}
		delete(b.servers, id)
	}
	return out
}

func (b *modBudget) forget(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.servers, id)
}

// Notify queues an event for the Discord webhooks that asked for it. It never blocks: if its line is full (Discord
// down for a long time), the event is dropped. Moderation events have a line of their own, so they can't fill the one
// a crash waits in, and past their server's budget they aren't queued at all.
func (a *App) Notify(e notify.Event) { a.notifyAt(e, time.Now()) }

func (a *App) notifyAt(e notify.Event, now time.Time) {
	if e.At.IsZero() {
		e.At = now
	}
	if a.notes == nil {
		return
	}
	if !notify.Moderation(e.Kind) || e.ServerID == "" {
		a.queue(e)
		return
	}
	ok, before := a.budget.take(e, now)
	if before != nil {
		a.queue(*before)
	}
	if ok && !a.queue(e) {
		a.budget.skip(e)
	}
}

// lowPriority reports whether an event waits behind the others: the moderation events and their summary. There can
// be many of them, and none is as urgent as a crash.
func lowPriority(e notify.Event) bool { return notify.Moderation(e.Kind) || e.Kind == notify.More }

// queue puts an event in line for delivery, unless its line is full.
func (a *App) queue(e notify.Event) bool {
	line := a.notes
	if lowPriority(e) {
		line = a.modNotes
	}
	select {
	case line <- e:
		return true
	default:
		return false
	}
}

// tidyEvery is how often the delivery loop looks for moderation windows that ended and outcomes to write.
const tidyEvery = 5 * time.Second

// hookPause is the wait after each message, to stay well under Discord's per-webhook limit.
const hookPause = 500 * time.Millisecond

// deliverLoop sends queued events one by one, so Discord sees them in order and its rate limit is respected.
// Moderation events go out only when nothing else waits.
func (a *App) deliverLoop(ctx context.Context) {
	tick := time.NewTicker(tidyEvery)
	defer tick.Stop()
	for ctx.Err() == nil {
		a.deliverNext(ctx, tick.C)
	}
}

// deliverNext handles one thing: an event from the first line if there is one, else whatever comes first.
func (a *App) deliverNext(ctx context.Context, tick <-chan time.Time) {
	select {
	case e := <-a.notes:
		a.deliver(ctx, e)
		return
	default:
	}
	select {
	case <-ctx.Done():
	case e := <-a.notes:
		a.deliver(ctx, e)
	case e := <-a.modNotes:
		a.deliver(ctx, e)
	case now := <-tick:
		a.tidyNotes(now)
	}
}

// tidyNotes queues the summaries of the moderation windows that ended with events left out, and writes the webhooks'
// outcomes when it's time.
func (a *App) tidyNotes(now time.Time) {
	for _, e := range a.budget.ended(now) {
		a.queue(e)
	}
	a.saveWebhookOutcomesIfDue(now)
}

func (a *App) deliver(ctx context.Context, e notify.Event) {
	type post struct {
		w store.Webhook
		e notify.Event
	}
	var posts []post
	var panel string
	a.Store.Read(func(st *store.State) {
		panel = st.Settings.PanelName
		for _, w := range st.Webhooks {
			if x, ok := forWebhook(w, e); ok {
				posts = append(posts, post{w, x})
			}
		}
	})
	for _, p := range posts {
		if lowPriority(e) {
			// A crash that came meanwhile doesn't wait for the rest of this message's webhooks.
			a.deliverWaiting(ctx)
		}
		if ctx.Err() != nil {
			return
		}
		a.SendWebhook(ctx, p.w, p.e, panel)
		a.pause(ctx)
	}
}

// deliverWaiting sends the events of the first line that wait right now.
func (a *App) deliverWaiting(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case e := <-a.notes:
			a.deliver(ctx, e)
		default:
			return
		}
	}
}

// pause waits hookPause (or what a test set), less when the panel stops.
func (a *App) pause(ctx context.Context) {
	d := hookPause
	if a.hookPause != nil {
		d = *a.hookPause
	}
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// forWebhook returns an event as one webhook gets it, and whether it gets it at all. The summary of moderation events
// left out goes to each webhook with the number of those it picked.
func forWebhook(w store.Webhook, e notify.Event) (notify.Event, bool) {
	if e.Kind != notify.More {
		return e, wants(w, e)
	}
	if !w.Enabled || (len(w.Servers) > 0 && !slices.Contains(w.Servers, e.ServerID)) {
		return e, false
	}
	n := 0
	for kind, c := range e.Skipped {
		if slices.Contains(w.Events, kind) {
			n += c
		}
	}
	if n == 0 {
		return e, false
	}
	e.Fields = []notify.Field{{Label: "f.notPosted", Value: strconv.Itoa(n)}}
	return e, true
}

// wants reports whether a webhook gets an event: it's on, picked the event (and not the one that replaces it) and
// covers the server. Machine-wide alerts (machine memory, disk space) go only to webhooks for every server: they
// describe the whole machine, and a drive's message names every server on it.
func wants(w store.Webhook, e notify.Event) bool {
	if !w.Enabled || !slices.Contains(w.Events, e.Kind) || (e.Unless != "" && slices.Contains(w.Events, e.Unless)) {
		return false
	}
	if e.ServerID == "" {
		return e.Kind != "alert" || len(w.Servers) == 0
	}
	return len(w.Servers) == 0 || slices.Contains(w.Servers, e.ServerID)
}

// SendWebhook posts one event to one webhook and records the outcome.
func (a *App) SendWebhook(ctx context.Context, w store.Webhook, e notify.Event, panel string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var public string
	a.Store.Read(func(st *store.State) { public = st.Settings.PublicURL })
	post := notify.Send
	if a.PostWebhook != nil {
		post = a.PostWebhook
	}
	err := post(ctx, secret.MustOpen(w.URL), notify.Message(e, w.Lang, panel, public))
	a.noteWebhook(w.ID, err, time.Now())
	return err
}

// hookSaveEvery is how often at most the webhooks' outcomes are written to latchadmin.json while nothing about them
// changes but the time of the last message.
const hookSaveEvery = time.Minute

// hookOutcome is how a webhook's last messages went: when the last one arrived, and the error of the last one that
// didn't ("" after one that did).
type hookOutcome struct {
	sentAt time.Time
	err    string
}

func (o hookOutcome) same(p hookOutcome) bool { return o.err == p.err && o.sentAt.Equal(p.sentAt) }

// hookHub holds the outcomes latchadmin.json doesn't have yet. Every message has one, and rewriting the file for each
// would make a busy server's moderation messages cost a disk write apiece.
type hookHub struct {
	mu      sync.Mutex
	pending map[string]hookOutcome // by webhook id
	saved   time.Time              // when outcomes were last written
}

// noteWebhook records how a message to a webhook went. It's written at once when the webhook starts or stops
// failing, and otherwise with the next write, at most hookSaveEvery later. WebhookNow shows it meanwhile.
func (a *App) noteWebhook(id string, sendErr error, now time.Time) {
	var stored hookOutcome
	found := false
	a.Store.Read(func(st *store.State) {
		for _, w := range st.Webhooks {
			if w.ID == id {
				stored, found = hookOutcome{sentAt: w.LastSentAt, err: w.LastError}, true
			}
		}
	})
	if !found {
		return // removed meanwhile
	}
	a.hooks.mu.Lock()
	was, ok := a.hooks.pending[id]
	if !ok {
		was = stored
	}
	is := hookOutcome{sentAt: now.UTC()}
	if sendErr != nil {
		is = hookOutcome{sentAt: was.sentAt, err: notify.Redact(sendErr.Error())}
	}
	if !is.same(stored) || ok {
		if a.hooks.pending == nil {
			a.hooks.pending = map[string]hookOutcome{}
		}
		a.hooks.pending[id] = is
	}
	due := (was.err == "") != (is.err == "") || now.Sub(a.hooks.saved) >= hookSaveEvery
	a.hooks.mu.Unlock()
	if due {
		a.saveWebhookOutcomes(now)
	}
}

// saveWebhookOutcomes writes the outcomes that wait. What can't be written waits for the next try.
func (a *App) saveWebhookOutcomes(now time.Time) {
	a.hooks.mu.Lock()
	batch := maps.Clone(a.hooks.pending)
	a.hooks.saved = now
	a.hooks.mu.Unlock()
	if len(batch) == 0 {
		return
	}
	err := a.Store.Update(func(st *store.State) error {
		for i := range st.Webhooks {
			if o, ok := batch[st.Webhooks[i].ID]; ok {
				st.Webhooks[i].LastSentAt, st.Webhooks[i].LastError = o.sentAt, o.err
			}
		}
		return nil
	})
	if err != nil {
		a.saved("when the Discord webhooks last sent a message", err)
		return
	}
	a.hooks.mu.Lock()
	defer a.hooks.mu.Unlock()
	for id, o := range batch {
		if a.hooks.pending[id].same(o) {
			delete(a.hooks.pending, id) // nothing newer came while it was written
		}
	}
}

// saveWebhookOutcomesIfDue writes the waiting outcomes once hookSaveEvery has passed since the last write.
func (a *App) saveWebhookOutcomesIfDue(now time.Time) {
	a.hooks.mu.Lock()
	due := len(a.hooks.pending) > 0 && now.Sub(a.hooks.saved) >= hookSaveEvery
	a.hooks.mu.Unlock()
	if due {
		a.saveWebhookOutcomes(now)
	}
}

// WebhookNow returns a webhook with the outcome of its newest message, which latchadmin.json may not have yet.
func (a *App) WebhookNow(w store.Webhook) store.Webhook {
	a.hooks.mu.Lock()
	defer a.hooks.mu.Unlock()
	if o, ok := a.hooks.pending[w.ID]; ok {
		w.LastSentAt, w.LastError = o.sentAt, o.err
	}
	return w
}

// WebhookRepointed forgets a webhook's error that isn't written yet: it has a new URL, and the error was the old
// one's. Its last message's time is kept.
func (a *App) WebhookRepointed(id string) {
	a.hooks.mu.Lock()
	defer a.hooks.mu.Unlock()
	if o, ok := a.hooks.pending[id]; ok {
		o.err = ""
		a.hooks.pending[id] = o
	}
}

// once reports whether key hasn't been notified yet, and marks it.
func (a *App) once(key string) bool {
	first := false
	_ = a.Store.Update(func(st *store.State) error {
		if st.Notified == nil {
			st.Notified = map[string]bool{}
		}
		if !st.Notified[key] {
			st.Notified[key], first = true, true
		}
		return nil
	})
	return first
}

// notifyVersions tells about new game and panel releases, once per version.
func (a *App) notifyVersions() {
	for _, sv := range a.Store.Servers() {
		if sv.Version == "" {
			continue
		}
		info := a.Product(sv.Game, sv.Version)
		if info.Latest == "" || compare(info.Latest, sv.Version) <= 0 || !a.once(fmt.Sprintf("game.available:%s:%s", sv.ID, info.Latest)) {
			continue
		}
		g, _ := games.ByID(sv.Game)
		urgent := ""
		if info.Urgent != nil {
			urgent = "@urgent"
		}
		fields := []notify.Field{{Label: "f.installed", Value: sv.Version}, {Label: "f.latest", Value: info.Latest}}
		if info.Urgent != nil && info.Urgent.Note != nil {
			fields = append(fields, notify.Field{Label: "f.note", Value: *info.Urgent.Note})
		}
		a.Notify(notify.Event{Kind: "game.available", ServerID: sv.ID, Server: sv.Name, Link: "/servers/" + sv.ID + "/updates", Vars: map[string]string{"game": g.Label, "version": info.Latest, "urgent": urgent}, Fields: fields})
	}
	if buildinfo.IsDev() {
		return
	}
	info := a.Product("latchadmin", buildinfo.Version)
	if info.Latest != "" && compare(info.Latest, buildinfo.Version) > 0 && a.once("panel.available:"+info.Latest) {
		urgent := ""
		if info.Urgent != nil {
			urgent = "@urgent"
		}
		fields := []notify.Field{{Label: "f.installed", Value: buildinfo.Version}, {Label: "f.latest", Value: info.Latest}}
		if info.Urgent != nil && info.Urgent.Note != nil {
			fields = append(fields, notify.Field{Label: "f.note", Value: *info.Urgent.Note})
		}
		a.Notify(notify.Event{Kind: "panel.available", Link: "/settings", Vars: map[string]string{"version": info.Latest, "urgent": urgent}, Fields: fields})
	}
}

// recordPlayers sends "new player record" when a server beats its best (from 5 players up, so a test server
// doesn't post every time someone joins).
func (a *App) recordPlayers(sv store.Server, players int) {
	if players < 5 {
		return
	}
	beat, previous := false, 0
	_ = a.Store.Update(func(st *store.State) error {
		if st.PlayerRecords == nil {
			st.PlayerRecords = map[string]int{}
		}
		if previous = st.PlayerRecords[sv.ID]; players > previous {
			st.PlayerRecords[sv.ID], beat = players, true
		}
		return nil
	})
	if beat {
		fields := []notify.Field{{Label: "f.record", Value: fmt.Sprint(players)}}
		if previous > 0 {
			fields = append(fields, notify.Field{Label: "f.previousRecord", Value: fmt.Sprint(previous)})
		}
		if max := a.Proc(sv.ID).Status().MaxPlayers; max > 0 {
			fields = append(fields, notify.Field{Label: "f.capacity", Value: fmt.Sprint(max)})
		}
		a.Notify(notify.Event{Kind: "players.record", ServerID: sv.ID, Server: sv.Name, Link: "/servers/" + sv.ID + "/performance", Fields: fields})
	}
}

// duration writes "2h 13m", "4m 10s" or "12s".
func duration(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	case d >= time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

// gameLine is "Arcane MP 1.12.2" for a server.
func gameLine(sv store.Server) string {
	g, _ := games.ByID(sv.Game)
	if sv.Version == "" {
		return g.Label
	}
	return g.Label + " " + sv.Version
}
