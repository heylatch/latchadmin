// Package notify sends panel events to Discord webhooks, as Components V2 messages (the same layout Latch uses).
//
// Only Discord webhook URLs are accepted (discord.com / discordapp.com /api/webhooks/...), so this can't be used to
// send data anywhere else. Messages carry the event, the server's name and figures like versions or player counts,
// never config, keys or console output. The moderation events, which a webhook has to pick, also carry player names,
// reasons and the text of player reports, never an account, Steam, Discord or hardware ID.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/netx"
)

// Events a webhook can subscribe to, grouped for the settings page.
var Groups = []struct {
	ID     string   `json:"id"`
	Events []string `json:"events"`
}{
	{ID: "servers", Events: []string{"server.crash", "server.ready", "server.stop", "server.restart"}},
	{ID: "alerts", Events: []string{"alert", "server.crashLoop"}},
	{ID: "updates", Events: []string{"game.available", "game.updated", "game.failed", "panel.available", "script.updated"}},
	{ID: "players", Events: []string{"players.record"}},
	{ID: "moderation", Events: []string{"player.kick", "player.warn", "player.ban", "player.unban", "player.evade", "report.new"}},
	{ID: "latch", Events: []string{"latch.lost"}},
}

// EventPerms are the events about players: whoever sends one to a webhook must be allowed to see the same in the panel.
var EventPerms = map[string]string{
	"player.kick": "players.view", "player.warn": "players.view", "player.ban": "players.view",
	"player.unban": "players.view", "player.evade": "players.view", "report.new": "players.reports",
}

// More stands in for the moderation events of a server that came faster than they're posted. A webhook can't pick it:
// each one gets it for the events it would have got.
const More = "moderation.more"

// Moderation reports whether an event is one of the moderation group. Players and server scripts raise those, as
// often as they like.
func Moderation(kind string) bool {
	for _, g := range Groups {
		if g.ID == "moderation" {
			return slices.Contains(g.Events, kind)
		}
	}
	return false
}

// ValidEvent reports whether e is a known event.
func ValidEvent(e string) bool {
	for _, g := range Groups {
		for _, x := range g.Events {
			if x == e {
				return true
			}
		}
	}
	return false
}

var webhookRe = regexp.MustCompile(`^https://(?:(?:canary|ptb)\.)?(?:discord\.com|discordapp\.com)/api/webhooks/\d{5,30}/[\w-]{20,120}$`)

// ValidURL accepts Discord webhook URLs only.
func ValidURL(u string) bool { return webhookRe.MatchString(strings.TrimSpace(u)) }

// MaskURL shows enough of a webhook URL to recognise it; the last part is a secret.
func MaskURL(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(p.Path, "/"), "/")
	if len(parts) < 4 {
		return p.Host
	}
	tok := parts[3]
	if len(tok) > 4 {
		tok = tok[len(tok)-4:]
	}
	return fmt.Sprintf("%s/api/webhooks/%s/••••••%s", p.Host, parts[2], tok)
}

// Field is one detail line: Label is a phrase key ("f.exit"), Value the text (or "@phrase" / "@phrase|name=value",
// with more "|name=value" pairs as needed). Text someone typed (a player name, a reason) goes in through Plain.
type Field struct {
	Label string
	Value string
}

// Event is something to tell the owner about.
type Event struct {
	Kind     string // one of the events above, or "test"
	ServerID string // "" for panel-wide events
	Server   string // server name
	Vars     map[string]string
	Fields   []Field
	Link     string // path in the panel ("/servers/<id>") for the "Open in panel" button
	At       time.Time
	// Unless skips webhooks that also get this other event, which tells the same thing in more detail.
	Unless string
	// Phrase is the text key when it isn't Kind: one event a webhook picks ("alert") with several messages.
	Phrase string
	// Skipped is set on More: how many events of each kind weren't posted.
	Skipped map[string]int
}

const isComponentsV2 = 1 << 15
const avatarURL = "https://cdn.heylatch.app/brand/mark-bg-512.png"

// esc keeps names and other free text from changing the message: no line breaks, no markdown, no links.
var controlChars = regexp.MustCompile("[\u0000-\u001f\u007f  ]+")
var mdChars = regexp.MustCompile(`([\\*_~` + "`" + `|>#\[\]()<:.])`)

func esc(s string, max int) string {
	s = controlChars.ReplaceAllString(s, " ")
	if len([]rune(s)) > max {
		s = string([]rune(s)[:max])
	}
	return mdChars.ReplaceAllString(s, `\$1`)
}

func phrases(lang string) map[string]string {
	if t, ok := texts[lang]; ok {
		return t
	}
	return texts["en"]
}

// Message builds the Components V2 payload for an event in a language ("en" or "tr"). panelURL, when set, is the
// panel's public address for the "Open in panel" button.
func Message(e Event, lang, panel, panelURL string) map[string]any {
	tr := phrases(lang)
	// In one pass: a name that contains a placeholder isn't filled in again.
	fill := func(s string, bold bool) string {
		name := esc(e.Server, 60)
		if bold {
			name = "**" + name + "**"
		}
		pairs := []string{"{server}", name}
		for k, v := range e.Vars {
			pairs = append(pairs, "{"+k+"}", esc(resolve(lang, v), 200))
		}
		return strings.NewReplacer(pairs...).Replace(s)
	}
	key := e.Kind
	if e.Phrase != "" {
		key = e.Phrase
	}
	title := fill(tr[key+".title"], false)
	text := fill(tr[key+".text"], true)

	blocks := []map[string]any{{"type": 10, "content": "### " + title + "\n" + text}}
	var lines []string
	for _, f := range e.Fields {
		if v := resolve(lang, f.Value); v != "" {
			lines = append(lines, fmt.Sprintf("**%s:** %s", tr[f.Label], esc(v, 400)))
		}
	}
	if len(lines) > 0 {
		blocks = append(blocks, map[string]any{"type": 10, "content": strings.Join(lines, "\n")})
	}
	blocks = append(blocks,
		map[string]any{"type": 14},
		map[string]any{"type": 10, "content": fmt.Sprintf("-# LatchAdmin · %s · <t:%d:f>", esc(panel, 60), e.At.Unix())},
	)
	if panelURL != "" {
		link := strings.TrimRight(panelURL, "/") + e.Link
		blocks = append(blocks, map[string]any{"type": 1, "components": []map[string]any{{"type": 2, "style": 5, "label": tr["openPanel"], "url": link}}})
	}
	return map[string]any{
		"username":         "LatchAdmin",
		"avatar_url":       avatarURL,
		"flags":            isComponentsV2,
		"allowed_mentions": map[string]any{"parse": []string{}},
		"components":       []map[string]any{{"type": 17, "components": blocks}},
	}
}

// Send posts one message. Discord's rate limit (429) is honoured once.
func Send(ctx context.Context, webhook string, msg map[string]any) error {
	if !ValidURL(webhook) {
		return errors.New("not a Discord webhook URL")
	}
	// Plain channel webhooks may send non-interactive components (link buttons included) with this flag.
	return call(ctx, http.MethodPost, strings.TrimSpace(webhook)+"?with_components=true", msg, nil)
}

// ErrUnknownMessage means the message to edit was deleted in Discord.
var ErrUnknownMessage = errors.New("the message was deleted in Discord")

// call sends one request to a webhook URL (or one of its message URLs) and turns Discord's answers into errors
// that never contain the URL. Discord's rate limit (429) is honoured once.
func call(ctx context.Context, method, target string, body, out any) error {
	for attempt := 0; attempt < 2; attempt++ {
		err := netx.JSON(ctx, method, target, nil, body, out)
		// Transport errors quote the request URL, and a webhook URL is a secret: keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			return errors.New("couldn't reach Discord: " + Redact(ue.Err.Error()))
		}
		var he *netx.HTTPError
		if errors.As(err, &he) && he.Status == http.StatusTooManyRequests && attempt == 0 {
			time.Sleep(2 * time.Second)
			continue
		}
		if errors.As(err, &he) {
			var res struct {
				Code int `json:"code"`
			}
			_ = json.Unmarshal(he.Body, &res)
			switch {
			case res.Code == 10008:
				return ErrUnknownMessage
			case he.Status == http.StatusNotFound, he.Status == http.StatusUnauthorized:
				return errors.New("Discord says this webhook doesn't exist anymore")
			}
			return fmt.Errorf("Discord answered HTTP %d: %s", he.Status, Redact(string(he.Body)))
		}
		return err
	}
	return errors.New("Discord rate limit")
}

var linkRe = regexp.MustCompile(`https?://\S+`)

// Redact removes links (webhook URLs, signed download links) from text that is stored or sent, and caps it.
func Redact(s string) string {
	s = linkRe.ReplaceAllString(s, "[link]")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// Text returns a phrase in a language.
func Text(lang, key string) string { return phrases(lang)[key] }

// plainMark starts a value that is shown as it is. Text from people can't hold it: control characters are dropped.
const plainMark = "\x00"

// Plain marks text someone typed, so a leading "@" isn't taken for a phrase.
func Plain(s string) string { return plainMark + s }

// resolve turns "@key" or "@key|name=value|name=value" into a phrase in the webhook's language.
func resolve(lang, v string) string {
	if s, ok := strings.CutPrefix(v, plainMark); ok {
		return s
	}
	if !strings.HasPrefix(v, "@") {
		return v
	}
	parts := strings.Split(v[1:], "|")
	out := Text(lang, parts[0])
	for _, arg := range parts[1:] {
		name, val, _ := strings.Cut(arg, "=")
		out = strings.ReplaceAll(out, "{"+name+"}", val)
	}
	return out
}

var texts = map[string]map[string]string{
	"en": {
		"server.crash.title":             "{server} crashed",
		"server.crash.text":              "The server stopped unexpectedly. {restart}",
		"server.crashLoop.title":         "{server} keeps crashing",
		"server.crashLoop.text":          "It crashed {crashes} times in {minutes} minutes, so LatchAdmin stopped restarting it. It stays down until someone starts it from the panel.",
		"server.ready.title":             "{server} is online",
		"server.ready.text":              "The server started and accepts players.",
		"server.stop.title":              "{server} stopped",
		"server.stop.text":               "Someone stopped the server from the panel. It stays off until it's started again.",
		"server.restart.title":           "{server}: scheduled restart",
		"server.restart.text":            "The daily restart is starting. Players are disconnected for a moment.",
		"server.restart.once.title":      "{server}: one-off restart",
		"server.restart.once.text":       "A one-off restart set in the panel is starting. Players are disconnected for a moment.",
		"server.restart.empty.title":     "{server}: restarting while empty",
		"server.restart.empty.text":      "No one is playing, so the restart or update that waited for an empty server runs now.",
		"server.restart.deadline.title":  "{server}: restarting after the wait",
		"server.restart.deadline.text":   "The server didn't empty in time, so the waiting restart or update runs now. Players were warned and are disconnected for a moment.",
		"server.restart.manual.title":    "{server}: restarting now",
		"server.restart.manual.text":     "Someone applied the waiting restart or update from the panel. Players are disconnected for a moment.",
		"game.available.title":           "{game} {version} is out",
		"game.available.text":            "A new game version is available for {server}. {urgent}Players' launchers update too, so update the server soon.",
		"game.updated.title":             "{server} updated to {version}",
		"game.updated.text":              "The new runtime is installed. A backup of the previous version was made first.",
		"game.failed.title":              "{server}: update failed",
		"game.failed.text":               "The update didn't go through and the previous version was put back.",
		"panel.available.title":          "LatchAdmin {version} is out",
		"panel.available.text":           "A new panel version is available. {urgent}",
		"script.updated.title":           "{script} updated on {server}",
		"script.updated.text":            "A new version was installed from Latch automatically. {applies}",
		"script.repackaged.title":        "{script} downloaded again on {server}",
		"script.repackaged.text":         "Latch repackaged this version, so its package was downloaded again automatically. The version number is the same. {applies}",
		"players.record.title":           "{server}: new player record",
		"players.record.text":            "More players are online than ever before on this server.",
		"latch.lost.title":               "Latch link stopped working",
		"latch.lost.text":                "The account key was revoked on heylatch.app. Installed scripts keep running, but won't update until the panel is linked again from its Latch page.",
		"player.kick.title":              "{server}: {player} was kicked",
		"player.kick.text":               "The player was removed from the server and can join again.",
		"player.warn.title":              "{server}: {player} was warned",
		"player.warn.text":               "The player has to confirm the warning in the game.",
		"player.ban.title":               "{server}: {player} was banned",
		"player.ban.text":                "The player can't join until the ban ends or someone lifts it.",
		"player.ban.auto.title":          "{server}: {player} was banned automatically",
		"player.ban.auto.text":           "The player reached the number of warnings this server bans for.",
		"player.unban.title":             "{server}: {player} was unbanned",
		"player.unban.text":              "The ban was lifted, so the player can join again.",
		"player.evade.title":             "{server}: {player} may be evading a ban",
		"player.evade.text":              "The player was turned away: their game reported an ID that belongs to a ban. IDs can be faked or shared, so check before you ban this account too.",
		"report.new.title":               "{server}: new report from {player}",
		"report.new.text":                "A player reported something in the game. Claim it in the panel or the in-game menu.",
		"moderation.more.title":          "{server}: more moderation messages than are posted",
		"moderation.more.text":           "At most {limit} moderation messages a minute are posted for a server. The others are in the player log in the panel.",
		"f.notPosted":                    "Not posted",
		"unknownPlayer":                  "an unknown player",
		"permanent":                      "Permanent",
		"hour":                           "{n} hour",
		"hours":                          "{n} hours",
		"day":                            "{n} day",
		"days":                           "{n} days",
		"match.steamId":                  "Steam ID",
		"match.discordId":                "Discord ID",
		"match.hardwareId":               "Hardware ID",
		"f.by":                           "By",
		"f.reason":                       "Reason",
		"f.length":                       "Length",
		"f.until":                        "Until",
		"f.banReason":                    "Reason of the ban",
		"f.bannedPlayer":                 "Banned player",
		"f.matched":                      "What matched",
		"f.report":                       "Report",
		"f.nearby":                       "Players nearby",
		"alert.serverCpu.title":          "{server}: high CPU",
		"alert.serverCpu.text":           "The server has used more than {limit} of one core for a while. Players may notice lag.",
		"alert.serverCpu.ok.title":       "{server}: CPU back to normal",
		"alert.serverCpu.ok.text":        "CPU use is back under {limit}.",
		"alert.serverMem.title":          "{server}: high memory use",
		"alert.serverMem.text":           "The server uses more than {limit} of memory.",
		"alert.serverMem.ok.title":       "{server}: memory back to normal",
		"alert.serverMem.ok.text":        "Memory use is back under {limit}.",
		"alert.resourceMs.title":         "{server}: {subject} is slow",
		"alert.resourceMs.text":          "The resource {subject} has taken more than {limit} per tick for a while. Players may notice lag.",
		"alert.resourceMs.ok.title":      "{server}: {subject} back to normal",
		"alert.resourceMs.ok.text":       "{subject} is back under {limit} per tick.",
		"alert.resourceMs.many.title":    "{server}: {count} resources are slow",
		"alert.resourceMs.many.text":     "{count} resources have taken more than {limit} per tick for a while. The slowest: {subject}. Players may notice lag.",
		"alert.resourceMs.many.ok.title": "{server}: {count} resources back to normal",
		"alert.resourceMs.many.ok.text":  "{count} resources, {subject} among them, are back under {limit} per tick.",
		"alert.hostMem.title":            "Machine memory is running low",
		"alert.hostMem.text":             "The machine uses more than {limit} of its memory. Servers can slow down or crash when it runs out.",
		"alert.hostMem.ok.title":         "Machine memory back to normal",
		"alert.hostMem.ok.text":          "Memory use on the machine is back under {limit}.",
		"alert.diskFree.title":           "Low disk space on {subject}",
		"alert.diskFree.text":            "Less than {limit} is free on {subject}. Updates, backups and logs fail once it's full.",
		"alert.diskFree.ok.title":        "Disk space on {subject} back to normal",
		"alert.diskFree.ok.text":         "More than {limit} is free on {subject} again.",
		"drive":                          "drive {name}",
		"networkDrive":                   "a network drive",
		"minutes":                        "{n} min",
		"test.title":                     "LatchAdmin is connected",
		"test.text":                      "This channel is set up. The events you picked will show up here.",
		"urgent":                         "The Latch team marked it urgent. ",
		"restartIn":                      "LatchAdmin restarts it in {in}.",
		"noRestart":                      "Crash restarts are off, so it stays down.",
		"loadFailure":                    "Windows couldn't load it because a file is missing, so it stays down. The server's page in the panel says what to do.",
		"loopStop":                       "It crashed {crashes} times in {minutes} minutes, so LatchAdmin stopped restarting it.",
		"appliesNow":                     "The resource was reloaded.",
		"appliesRestart":                 "It runs from the next server restart.",
		"appliesEmpty":                   "It's reloaded once the server is empty.",
		"openPanel":                      "Open in panel",
		"board.summary":                  "**{online}** of {total} servers online",
		"board.players":                  "**{n}** players",
		"board.player":                   "**{n}** player",
		"board.state.online":             "Online",
		"board.state.starting":           "Starting",
		"board.state.restarting":         "Restarting",
		"board.state.stopping":           "Shutting down",
		"board.state.updating":           "Updating",
		"board.state.offline":            "Offline",
		"board.f.players":                "Players",
		"board.f.address":                "Connect",
		"board.f.since":                  "Started",
		"board.updated":                  "Updated",
		"allServers":                     "All",
		"f.server":                       "Server",
		"f.game":                         "Game",
		"f.version":                      "Version",
		"f.exit":                         "Exit",
		"f.uptime":                       "Ran for",
		"f.players":                      "Players online",
		"f.crashes":                      "Crashes in a row",
		"f.port":                         "Port",
		"f.capacity":                     "Slots",
		"f.startup":                      "Started in",
		"f.installed":                    "Installed",
		"f.latest":                       "New",
		"f.backup":                       "Backup",
		"f.target":                       "Target version",
		"f.error":                        "Error",
		"f.note":                         "Note",
		"seeConsole":                     "The details are in the server's console.",
		"f.previous":                     "Previous version",
		"f.record":                       "New record",
		"f.previousRecord":               "Previous record",
		"f.time":                         "Time",
		"f.events":                       "Events",
		"f.servers":                      "Servers",
		"f.now":                          "Now",
		"f.limit":                        "Limit",
		"f.for":                          "Past the limit for",
		"f.lasted":                       "Lasted",
		"f.usedBy":                       "Used by",
	},
	"tr": {
		"server.crash.title":             "{server} çöktü",
		"server.crash.text":              "Sunucu beklenmedik şekilde durdu. {restart}",
		"server.crashLoop.title":         "{server} sürekli çöküyor",
		"server.crashLoop.text":          "{minutes} dakikada {crashes} kez çöktüğü için LatchAdmin yeniden başlatmayı bıraktı. Panelden başlatılana kadar kapalı kalır.",
		"server.ready.title":             "{server} açık",
		"server.ready.text":              "Sunucu başladı ve oyuncu kabul ediyor.",
		"server.stop.title":              "{server} durdu",
		"server.stop.text":               "Sunucu panelden durduruldu. Yeniden başlatılana kadar kapalı kalır.",
		"server.restart.title":           "{server}: planlı yeniden başlatma",
		"server.restart.text":            "Günlük yeniden başlatma başlıyor. Oyuncuların bağlantısı kısa süre kesilir.",
		"server.restart.once.title":      "{server}: tek seferlik yeniden başlatma",
		"server.restart.once.text":       "Panelde ayarlanan tek seferlik yeniden başlatma başlıyor. Oyuncuların bağlantısı kısa süre kesilir.",
		"server.restart.empty.title":     "{server}: boşken yeniden başlatılıyor",
		"server.restart.empty.text":      "Kimse oynamadığı için boş sunucuyu bekleyen yeniden başlatma ya da güncelleme şimdi yapılıyor.",
		"server.restart.deadline.title":  "{server}: bekleme bitti, yeniden başlatılıyor",
		"server.restart.deadline.text":   "Sunucu zamanında boşalmadı, bu yüzden bekleyen yeniden başlatma ya da güncelleme şimdi yapılıyor. Oyuncular uyarıldı, bağlantıları kısa süre kesilir.",
		"server.restart.manual.title":    "{server}: şimdi yeniden başlatılıyor",
		"server.restart.manual.text":     "Bekleyen yeniden başlatma ya da güncelleme panelden hemen uygulandı. Oyuncuların bağlantısı kısa süre kesilir.",
		"game.available.title":           "{game} {version} çıktı",
		"game.available.text":            "{server} için yeni oyun sürümü var. {urgent}Oyuncuların launcher'ı da güncelleneceği için sunucuyu yakında güncelle.",
		"game.updated.title":             "{server} {version} sürümüne güncellendi",
		"game.updated.text":              "Yeni sürüm kuruldu. Önce eski sürümün yedeği alındı.",
		"game.failed.title":              "{server}: güncelleme başarısız",
		"game.failed.text":               "Güncelleme tamamlanamadı ve önceki sürüm geri yüklendi.",
		"panel.available.title":          "LatchAdmin {version} çıktı",
		"panel.available.text":           "Yeni bir panel sürümü var. {urgent}",
		"script.updated.title":           "{script}, {server} sunucusunda güncellendi",
		"script.updated.text":            "Latch'ten otomatik olarak yeni sürüm kuruldu. {applies}",
		"script.repackaged.title":        "{script}, {server} sunucusunda yeniden indirildi",
		"script.repackaged.text":         "Latch bu sürümü yeniden paketledi, bu yüzden paketi otomatik olarak yeniden indirildi. Sürüm numarası aynı. {applies}",
		"players.record.title":           "{server}: yeni oyuncu rekoru",
		"players.record.text":            "Bu sunucuda şimdiye kadarki en yüksek çevrimiçi oyuncu sayısına ulaşıldı.",
		"latch.lost.title":               "Latch bağlantısı çalışmıyor",
		"latch.lost.text":                "Hesap anahtarı heylatch.app'te iptal edilmiş. Kurulu script'ler çalışmaya devam eder ama panel Latch sayfasından yeniden bağlanana kadar güncellenmez.",
		"player.kick.title":              "{server}: {player} atıldı",
		"player.kick.text":               "Oyuncu sunucudan çıkarıldı, yeniden girebilir.",
		"player.warn.title":              "{server}: {player} uyarıldı",
		"player.warn.text":               "Oyuncunun uyarıyı oyunda onaylaması gerekiyor.",
		"player.ban.title":               "{server}: {player} banlandı",
		"player.ban.text":                "Ban bitene ya da biri kaldırana kadar oyuncu sunucuya giremez.",
		"player.ban.auto.title":          "{server}: {player} otomatik olarak banlandı",
		"player.ban.auto.text":           "Oyuncu, bu sunucunun ban için belirlediği uyarı sayısına ulaştı.",
		"player.unban.title":             "{server}: {player} için ban kaldırıldı",
		"player.unban.text":              "Ban kaldırıldı, oyuncu yeniden girebilir.",
		"player.evade.title":             "{server}: {player} banı aşmaya çalışıyor olabilir",
		"player.evade.text":              "Oyuncu içeri alınmadı: oyunu, bir bana ait bir kimlik bildirdi. Kimlikler taklit edilebilir ya da ortak olabilir, bu hesabı da banlamadan önce kontrol et.",
		"report.new.title":               "{server}: {player} yeni bir rapor gönderdi",
		"report.new.text":                "Bir oyuncu oyundan bir şey bildirdi. Panelden ya da oyun içi menüden üstlenebilirsin.",
		"moderation.more.title":          "{server}: moderasyon mesajlarının hepsi gönderilmedi",
		"moderation.more.text":           "Bir sunucu için dakikada en fazla {limit} moderasyon mesajı gönderilir. Diğerleri paneldeki oyuncu kaydında.",
		"f.notPosted":                    "Gönderilmeyen",
		"unknownPlayer":                  "bilinmeyen bir oyuncu",
		"permanent":                      "Kalıcı",
		"hour":                           "{n} saat",
		"hours":                          "{n} saat",
		"day":                            "{n} gün",
		"days":                           "{n} gün",
		"match.steamId":                  "Steam kimliği",
		"match.discordId":                "Discord kimliği",
		"match.hardwareId":               "Donanım kimliği",
		"f.by":                           "Yapan",
		"f.reason":                       "Sebep",
		"f.length":                       "Süre",
		"f.until":                        "Bitiş",
		"f.banReason":                    "Yasağın nedeni",
		"f.bannedPlayer":                 "Yasaklı oyuncu",
		"f.matched":                      "Eşleşen",
		"f.report":                       "Rapor",
		"f.nearby":                       "Yakındaki oyuncular",
		"alert.serverCpu.title":          "{server}: yüksek CPU",
		"alert.serverCpu.text":           "Sunucu bir süredir bir çekirdeğin {limit} kadarından fazlasını kullanıyor. Oyuncular kasma hissedebilir.",
		"alert.serverCpu.ok.title":       "{server}: CPU normale döndü",
		"alert.serverCpu.ok.text":        "CPU kullanımı yeniden {limit} altında.",
		"alert.serverMem.title":          "{server}: yüksek bellek kullanımı",
		"alert.serverMem.text":           "Sunucu {limit} üzerinde bellek kullanıyor.",
		"alert.serverMem.ok.title":       "{server}: bellek normale döndü",
		"alert.serverMem.ok.text":        "Bellek kullanımı yeniden {limit} altında.",
		"alert.resourceMs.title":         "{server}: {subject} yavaş",
		"alert.resourceMs.text":          "{subject} resource'u bir süredir tick başına {limit} üzerinde süre harcıyor. Oyuncular kasma hissedebilir.",
		"alert.resourceMs.ok.title":      "{server}: {subject} normale döndü",
		"alert.resourceMs.ok.text":       "{subject} yeniden tick başına {limit} altında.",
		"alert.resourceMs.many.title":    "{server}: {count} resource yavaş",
		"alert.resourceMs.many.text":     "{count} resource bir süredir tick başına {limit} üzerinde süre harcıyor. En yavaşları: {subject}. Oyuncular kasma hissedebilir.",
		"alert.resourceMs.many.ok.title": "{server}: {count} resource normale döndü",
		"alert.resourceMs.many.ok.text":  "Aralarında {subject} olan {count} resource yeniden tick başına {limit} altında.",
		"alert.hostMem.title":            "Makinenin belleği azalıyor",
		"alert.hostMem.text":             "Makine belleğinin {limit} kadarından fazlası kullanımda. Bellek biterse sunucular yavaşlayabilir ya da çökebilir.",
		"alert.hostMem.ok.title":         "Makinenin belleği normale döndü",
		"alert.hostMem.ok.text":          "Makinedeki bellek kullanımı yeniden {limit} altında.",
		"alert.diskFree.title":           "{subject} sürücüsünde yer azaldı",
		"alert.diskFree.text":            "{subject} sürücüsünde {limit} altında boş yer kaldı. Dolunca güncellemeler, yedekler ve loglar yazılamaz.",
		"alert.diskFree.ok.title":        "{subject} sürücüsündeki yer normale döndü",
		"alert.diskFree.ok.text":         "{subject} sürücüsünde yeniden {limit} üzerinde boş yer var.",
		"drive":                          "{name}",
		"networkDrive":                   "ağ",
		"minutes":                        "{n} dk",
		"test.title":                     "LatchAdmin bağlandı",
		"test.text":                      "Bu kanal hazır. Seçtiğin olaylar burada görünecek.",
		"urgent":                         "Latch ekibi bu sürümü acil olarak işaretledi. ",
		"restartIn":                      "LatchAdmin {in} sonra yeniden başlatacak.",
		"noRestart":                      "Çökme sonrası yeniden başlatma kapalı, sunucu kapalı kalır.",
		"loadFailure":                    "Bir dosya eksik olduğu için Windows sunucuyu açamadı, sunucu kapalı kalır. Ne yapılacağı panelde sunucunun sayfasında yazıyor.",
		"loopStop":                       "{minutes} dakikada {crashes} kez çöktüğü için LatchAdmin yeniden başlatmayı bıraktı.",
		"appliesNow":                     "Resource yeniden yüklendi.",
		"appliesRestart":                 "Bir sonraki sunucu yeniden başlatmasında devreye girer.",
		"appliesEmpty":                   "Sunucu boşalınca yeniden yüklenir.",
		"openPanel":                      "Panelde aç",
		"board.summary":                  "{total} sunucudan **{online}** tanesi açık",
		"board.players":                  "**{n}** oyuncu",
		"board.player":                   "**{n}** oyuncu",
		"board.state.online":             "Açık",
		"board.state.starting":           "Başlıyor",
		"board.state.restarting":         "Yeniden başlıyor",
		"board.state.stopping":           "Kapanıyor",
		"board.state.updating":           "Güncelleniyor",
		"board.state.offline":            "Kapalı",
		"board.f.players":                "Oyuncular",
		"board.f.address":                "Bağlan",
		"board.f.since":                  "Açıldı",
		"board.updated":                  "Güncellendi",
		"allServers":                     "Tümü",
		"f.server":                       "Sunucu",
		"f.game":                         "Oyun",
		"f.version":                      "Sürüm",
		"f.exit":                         "Çıkış",
		"f.uptime":                       "Çalışma süresi",
		"f.players":                      "Çevrimiçi oyuncu",
		"f.crashes":                      "Art arda çökme",
		"f.port":                         "Port",
		"f.capacity":                     "Slot",
		"f.startup":                      "Açılış süresi",
		"f.installed":                    "Kurulu",
		"f.latest":                       "Yeni",
		"f.backup":                       "Yedek",
		"f.target":                       "Hedef sürüm",
		"f.error":                        "Hata",
		"f.note":                         "Not",
		"seeConsole":                     "Ayrıntılar sunucunun konsolunda.",
		"f.previous":                     "Önceki sürüm",
		"f.record":                       "Yeni rekor",
		"f.previousRecord":               "Önceki rekor",
		"f.time":                         "Saat",
		"f.events":                       "Olaylar",
		"f.servers":                      "Sunucular",
		"f.now":                          "Şu an",
		"f.limit":                        "Sınır",
		"f.for":                          "Sınırı aştığı süre",
		"f.lasted":                       "Sürdü",
		"f.usedBy":                       "Kullananlar",
	},
}
