package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// Discord messages for moderation. They carry names, reasons and report texts, never an account, Steam, Discord or
// hardware ID. What a player can choose goes in as notify.Plain, so it's shown as typed and nothing in it is looked up.

// evadeEvery is how often one account's ban evasion attempts post at most.
const evadeEvery = 10 * time.Minute

// shownName is a player's name for a message. A name that is itself an account ID (typed in for an unknown player)
// counts as unknown.
func shownName(name string) string {
	name = strings.TrimSpace(name)
	if _, isID := players.AccountID(name); isID || name == "" {
		return "@unknownPlayer"
	}
	return notify.Plain(name)
}

// notifyModeration sends one moderation event about a player.
func (a *App) notifyModeration(sv store.Server, kind, phrase, name, view string, fields ...notify.Field) {
	a.Notify(notify.Event{Kind: kind, Phrase: phrase, ServerID: sv.ID, Server: sv.Name, Link: "/servers/" + sv.ID + "/players?view=" + view,
		Vars: map[string]string{"player": shownName(name)}, Fields: fields})
}

func byField(by string) notify.Field { return notify.Field{Label: "f.by", Value: notify.Plain(by)} }
func reasonField(why string) notify.Field {
	return notify.Field{Label: "f.reason", Value: notify.Plain(why)}
}

func (a *App) notifyBan(sv store.Server, b players.Ban, hours int, auto bool) {
	phrase, length := "", "@permanent"
	if auto {
		phrase = "player.ban.auto"
	}
	unit, n := "hour", hours
	if hours%24 == 0 {
		unit, n = "day", hours/24
	}
	if n > 1 {
		unit += "s"
	}
	fields := []notify.Field{byField(b.By), reasonField(b.Reason)}
	if hours > 0 {
		length = fmt.Sprintf("@%s|n=%d", unit, n)
	}
	fields = append(fields, notify.Field{Label: "f.length", Value: length})
	if !b.Until.IsZero() {
		fields = append(fields, notify.Field{Label: "f.until", Value: b.Until.UTC().Format("2006-01-02 15:04") + " UTC"})
	}
	a.notifyModeration(sv, "player.ban", phrase, b.Name, "bans", fields...)
}

// maxEvaded is how many accounts' evasion messages are remembered; past it new ones wait until older ones run out.
const maxEvaded = 1000

// mayTellEvade reports whether an account's evasion attempt may post now, and remembers that it did.
func (h *gameHub) mayTellEvade(key string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.init()
	if at, ok := h.evaded[key]; ok && now.Sub(at) < evadeEvery {
		return false
	}
	if len(h.evaded) >= maxEvaded {
		for k, at := range h.evaded {
			if now.Sub(at) >= evadeEvery {
				delete(h.evaded, k)
			}
		}
		if len(h.evaded) >= maxEvaded {
			return false
		}
	}
	h.evaded[key] = now
	return true
}

// notifyEvade tells about a banned player's identifier on another account, at most once per account in evadeEvery.
func (a *App) notifyEvade(sv store.Server, p players.Player, banID, matched string) {
	if !a.game.mayTellEvade(sv.ID+"|"+p.AccountID, time.Now()) {
		return
	}
	banned := ""
	_ = a.Players.Read(sv.ID, func(b *players.Book) {
		for _, x := range b.Bans {
			if x.ID == banID {
				banned = x.Name
			}
		}
	})
	a.notifyModeration(sv, "player.evade", "", p.Name, "log",
		notify.Field{Label: "f.bannedPlayer", Value: shownName(banned)}, notify.Field{Label: "f.matched", Value: "@match." + matched})
}

func (a *App) notifyReport(sv store.Server, r players.Report) {
	fields := []notify.Field{{Label: "f.report", Value: notify.Plain(r.Text)}}
	var near []string
	for _, n := range r.Nearby {
		if _, isID := players.AccountID(n.Name); n.Name != "" && !isID {
			near = append(near, n.Name)
		}
	}
	if len(near) > 0 {
		fields = append(fields, notify.Field{Label: "f.nearby", Value: notify.Plain(strings.Join(near, ", "))})
	}
	a.notifyModeration(sv, "report.new", "", r.Name, "reports", fields...)
}
