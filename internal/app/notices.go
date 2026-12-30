package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/heylatch/latchadmin/internal/bridge"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// In-game notices: announcements and restart warnings shown on players' screens through the latchadmin resource
// (which also brings the admin menu, whitelist and bans, see ingame.go). The resource asks for them over a
// loopback-only address (BridgeURL) with its server's own key; nothing outside this machine can reach that address.

// DefaultRestartWarnings are the minutes before a scheduled restart when players are warned.
var DefaultRestartWarnings = []int{10, 5, 1}

type queuedNotice struct {
	n  bridge.Notice
	at time.Time
}

type noticeHub struct {
	mu    sync.Mutex
	queue map[string][]queuedNotice
	wake  map[string]chan struct{}
	seen  map[string]time.Time
	// armed: the server's current run has the bridge (installed and given a key at start, and not told since
	// that notices are off).
	armed map[string]bool
}

func (h *noticeHub) setArmed(id string, on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.armed == nil {
		h.armed = map[string]bool{}
	}
	h.armed[id] = on
}

func (h *noticeHub) isArmed(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.armed[id]
}

// forget drops what is kept for a server removed from the panel.
func (h *noticeHub) forget(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.queue, id)
	delete(h.wake, id)
	delete(h.seen, id)
	delete(h.armed, id)
}

func (h *noticeHub) wakeChan(id string) chan struct{} {
	if h.wake == nil {
		h.wake = map[string]chan struct{}{}
	}
	c, ok := h.wake[id]
	if !ok {
		c = make(chan struct{}, 1)
		h.wake[id] = c
	}
	return c
}

func (h *noticeHub) push(id string, n bridge.Notice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.queue == nil {
		h.queue = map[string][]queuedNotice{}
	}
	q := append(h.queue[id], queuedNotice{n: n, at: time.Now()})
	if len(q) > 20 {
		q = q[len(q)-20:]
	}
	h.queue[id] = q
	select {
	case h.wakeChan(id) <- struct{}{}:
	default:
	}
}

// take returns the queued notices that are still fresh (a notice older than two minutes is stale).
func (h *noticeHub) take(id string) []bridge.Notice {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []bridge.Notice
	for _, q := range h.queue[id] {
		if time.Since(q.at) < 2*time.Minute {
			n := q.n
			if n.Kind == "restart" && n.Seconds > 0 {
				// Waited in the queue: count that time off.
				n.Seconds -= int(time.Since(q.at).Seconds())
				if n.Seconds < 1 {
					continue
				}
			}
			out = append(out, n)
		}
	}
	delete(h.queue, id)
	return out
}

// NoticesConnected reports whether the server's bridge asked for notices recently (it keeps a request open).
func (a *App) NoticesConnected(id string) bool {
	a.notices.mu.Lock()
	defer a.notices.mu.Unlock()
	return time.Since(a.notices.seen[id]) < 45*time.Second
}

// ErrNoticesOff answers a bridge whose server had the latchadmin resource turned off while it ran: it stops asking
// until the server's next start (which removes it).
var ErrNoticesOff = errors.New("the latchadmin resource is off for this server")

// BridgePoll answers a v1 bridge resource (notices only): it waits up to 25 seconds for notices for the server whose
// key this is.
func (a *App) BridgePoll(ctx context.Context, key string) ([]bridge.Notice, error) {
	sv, err := a.bridgeServer(key)
	if err != nil {
		return nil, err
	}
	id := sv.ID
	a.markSeen(id)
	defer a.markSeen(id)
	if n := a.notices.take(id); len(n) > 0 {
		return n, nil
	}
	a.notices.mu.Lock()
	wake := a.notices.wakeChan(id)
	a.notices.mu.Unlock()
	timer := time.NewTimer(25 * time.Second)
	defer timer.Stop()
	select {
	case <-wake:
	case <-timer.C:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// turned off while waiting: what's queued stays queued
	if cur, ok := a.Store.Server(id); !ok || cur.NoticesOff {
		return nil, ErrNoticesOff
	}
	return a.notices.take(id), nil
}

// prepareBridge runs before a server starts: it installs or removes the bridge resource and returns the variables
// that tell the bridge where to ask and with which key.
func (a *App) prepareBridge(sv store.Server) []string {
	p := a.Proc(sv.ID)
	a.notices.setArmed(sv.ID, false)
	if sv.NoticesOff || a.BridgeURL == "" {
		if err := bridge.Remove(sv.Dir); err != nil && !errors.Is(err, bridge.ErrNotOurs) {
			p.Panelf("Couldn't remove the latchadmin resource: %v", err)
		}
		return nil
	}
	// A new key every start: a key read from an earlier run (by another resource in that process, or from a crash
	// dump) is worth nothing once the server restarts.
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	key := hex.EncodeToString(b)
	sealed, err := secret.Seal(key)
	if err != nil {
		p.Panelf("In-game features are off (notices, admin menu, whitelist and bans): the bridge key can't be sealed: %v", err)
		return nil
	}
	if err := a.Store.UpdateServer(sv.ID, func(x *store.Server) error { x.BridgeKey = sealed; return nil }); err != nil {
		p.Panelf("In-game features are off (notices, admin menu, whitelist and bans): the bridge key can't be saved: %v", err)
		return nil
	}
	a.game.starting(sv.ID)
	if changed, err := bridge.Install(sv.Dir); err != nil {
		p.Panelf("In-game features are off (notices, admin menu, whitelist and bans): %v", err)
		return nil
	} else if changed {
		p.Panelf("Installed the latchadmin resource %s (in-game notices, admin menu, whitelist and bans)", bridge.Version())
	}
	a.notices.setArmed(sv.ID, true)
	return []string{"LATCHADMIN_BRIDGE_URL=" + a.BridgeURL, "LATCHADMIN_BRIDGE_TOKEN=" + key}
}

// Announce shows a message on every player's screen. It reports whether the server's bridge is connected (if it
// isn't, the message waits two minutes for it, then is dropped).
func (a *App) Announce(id, title, text, author string) (bool, error) {
	return a.announce(id, title, text, author, players.SourcePanel)
}

// announce is Announce from a source: the panel, the in-game menu or a server script. The resource raises its
// announce event only for the panel's (the others raised theirs when they asked).
func (a *App) announce(id, title, text, author, source string) (bool, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return false, store.ErrNotFound
	}
	if sv.NoticesOff {
		return false, errors.New("the latchadmin resource is off for this server; turn it on in Settings")
	}
	if a.Proc(id).Status().State != supervisor.Running {
		return false, errors.New("the server isn't running")
	}
	if !a.notices.isArmed(id) {
		// Started with the resource off (or it was turned off while it ran): nothing in the game would show it.
		return false, errors.New("the latchadmin resource starts with the server's next start; restart the server to use in-game features")
	}
	title, text = CleanNotice(title, text)
	if title == "" && text == "" {
		return false, errors.New("write a message")
	}
	n := bridge.Announcement(sv.NoticeLang, title, text, author)
	n.ID = newNoticeID()
	n.Source, n.By = source, author
	a.notices.push(id, n)
	a.Proc(id).Panelf("Announcement: %s", strings.TrimSpace(title+" "+text))
	return a.NoticesConnected(id), nil
}

// CleanNotice is an announcement's title and text as players see them.
func CleanNotice(title, text string) (string, string) { return clean(title, 80), clean(text, 400) }

func clean(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
}

func newNoticeID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// warned remembers sent restart warnings ("<server>|<restart time>|<minutes>"), so each goes out once. Guarded by
// schedMu.
var warned = map[string]time.Time{}

// warnRestarts sends restart warnings for scheduled and one-off restarts coming up, and for the end of a wait
// for the server to empty (it restarts then if players are still on). Called by the scheduler every 30 seconds.
func (a *App) warnRestarts(now time.Time) {
	schedMu.Lock()
	defer schedMu.Unlock()
	for k, at := range warned {
		if now.Sub(at) > 2*time.Hour {
			delete(warned, k)
		}
	}
	for _, sv := range a.Store.Servers() {
		started := a.runningSince(sv.ID)
		if sv.NoticesOff || started.IsZero() || !a.notices.isArmed(sv.ID) {
			continue
		}
		mins := sv.RestartWarnings
		if mins == nil {
			mins = DefaultRestartWarnings
		}
		longest := 0
		for _, m := range mins {
			longest = max(longest, m)
		}
		// The same restarts the scheduler runs: skipped ones get no warning, and neither do daily restarts that
		// wait for the server to empty (if they wait, the warnings come before the end of the wait instead).
		until := now.Add(time.Duration(longest)*time.Minute + time.Minute)
		list := occurrences(sv, now, until, started)
		if dl := a.waitDeadline(sv.ID); dl.After(now) && !dl.After(until) {
			list = append(list, Occurrence{At: dl, Kind: RestartWaited})
		}
		for _, o := range list {
			if o.Skip != "" || (o.Kind == RestartScheduled && sv.RestartWhenEmpty) {
				continue
			}
			left := o.At.Sub(now)
			for _, m := range mins {
				w := time.Duration(m) * time.Minute
				key := fmt.Sprintf("%s|%d|%d", sv.ID, o.At.Unix(), m)
				// The scheduler ticks every 30 seconds, so a warning is due within 45 seconds of its time.
				if left <= w && left > w-45*time.Second && warned[key].IsZero() {
					warned[key] = now
					n := bridge.RestartWarning(sv.NoticeLang, int(left.Seconds()))
					n.ID = newNoticeID()
					a.notices.push(sv.ID, n)
					a.Proc(sv.ID).Panelf("Restart warning sent: %d minute(s) to the restart at %s", m, o.At.Format("15:04"))
				}
			}
		}
	}
}
