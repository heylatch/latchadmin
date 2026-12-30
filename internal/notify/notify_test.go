package notify

import (
	"strings"
	"testing"
	"time"
)

func TestValidURL(t *testing.T) {
	ok := []string{
		"https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_ABC-123",
		"https://canary.discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discordapp.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
	}
	bad := []string{
		"http://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discord.com.evil.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discord.com/api/users/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://example.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz",
		"https://discord.com/api/webhooks/123/abc?wait=true",
	}
	for _, u := range ok {
		if !ValidURL(u) {
			t.Errorf("should accept %s", u)
		}
	}
	for _, u := range bad {
		if ValidURL(u) {
			t.Errorf("should refuse %s", u)
		}
	}
}

func TestMessage(t *testing.T) {
	e := Event{Kind: "server.crash", Server: "Main*", Vars: map[string]string{"restart": "@restartIn|in=10s"}, Fields: []Field{{Label: "f.exit", Value: "exit code 3"}}, Link: "/servers/x", At: time.Now()}
	msg := Message(e, "en", "Panel", "https://panel.example.com")
	if msg["flags"] != isComponentsV2 {
		t.Fatal("not a Components V2 message")
	}
	box := msg["components"].([]map[string]any)[0]["components"].([]map[string]any)
	head := box[0]["content"].(string)
	if !strings.Contains(head, "### Main\\* crashed") || !strings.Contains(head, "restarts it in 10s") {
		t.Fatalf("head %q", head)
	}
	if !strings.Contains(box[1]["content"].(string), "**Exit:** exit code 3") {
		t.Fatalf("fields %q", box[1]["content"])
	}
	btn := box[len(box)-1]["components"].([]map[string]any)[0]
	if btn["url"] != "https://panel.example.com/servers/x" {
		t.Fatalf("button %v", btn)
	}
	tr := Message(e, "tr", "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)
	if !strings.Contains(tr[0]["content"].(string), "çöktü") || !strings.Contains(tr[0]["content"].(string), "10s sonra") {
		t.Fatalf("tr %q", tr[0]["content"])
	}
	for _, g := range Groups {
		for _, ev := range g.Events {
			if ev == "alert" {
				continue // one event with a message per rule; see TestAlertMessages
			}
			for _, lang := range []string{"en", "tr"} {
				if texts[lang][ev+".title"] == "" || texts[lang][ev+".text"] == "" {
					t.Errorf("%s: missing %s text", lang, ev)
				}
			}
		}
	}
}

func TestStatusMessage(t *testing.T) {
	n := 12
	b := Board{Title: "Our *servers*", Note: "Open the launcher", At: time.Unix(1700000000, 0), Buttons: []Button{{Label: "Discord", URL: "https://discord.gg/x"}},
		Servers: []BoardEntry{
			{Name: "Main", Game: "Arcane MP 1.12.2", State: "online", Players: &n, MaxPlayers: 128, Address: "play.example.com:27015", Since: time.Unix(1699990000, 0)},
			{Name: "Test", Game: "Arcane MP 1.12.2", State: "offline"},
		}}
	msg := StatusMessage(b, "en")
	parts := msg["components"].([]map[string]any)
	if len(parts) != 5 { // header, 2 servers, footer, buttons
		t.Fatalf("parts %d", len(parts))
	}
	head := parts[0]["components"].([]map[string]any)[0]["content"].(string)
	if !strings.Contains(head, `## Our \*servers\*`) || !strings.Contains(head, "**1** of 2 servers online · **12** players") {
		t.Fatalf("head %q", head)
	}
	main := parts[1]["components"].([]map[string]any)[0]["content"].(string)
	if parts[1]["accent_color"] != colorOnline || !strings.Contains(main, "**Players:** 12 / 128") || !strings.Contains(main, "`play.example.com:27015`") {
		t.Fatalf("main %q", main)
	}
	if parts[2]["accent_color"] != colorOffline || strings.Contains(parts[2]["components"].([]map[string]any)[0]["content"].(string), "Players") {
		t.Fatal("offline server shows players")
	}
	// The "updated" time alone doesn't count as a change.
	later := b
	later.At = b.At.Add(time.Hour)
	if BoardHash(b, "en") != BoardHash(later, "en") {
		t.Fatal("hash changes with time")
	}
	m := 13
	later.Servers = append([]BoardEntry{}, b.Servers...)
	later.Servers[0].Players = &m
	if BoardHash(b, "en") == BoardHash(later, "en") {
		t.Fatal("hash ignores players")
	}
	for _, k := range []string{"board.summary", "board.state.online", "board.state.restarting", "board.f.address", "board.updated"} {
		if texts["tr"][k] == "" {
			t.Errorf("tr: missing %s", k)
		}
	}
	if !ValidAddress("[2001:db8::1]:27015") || ValidAddress("play.example.com:27015`") || ValidAddress("a b") {
		t.Fatal("address check")
	}
	if ValidButtonURL("http://example.com") || !ValidButtonURL("https://discord.gg/abc") {
		t.Fatal("button check")
	}
}

func TestCrashLoopTexts(t *testing.T) {
	e := Event{Kind: "server.crash", Server: "Main", Vars: map[string]string{"restart": "@loopStop|crashes=5|minutes=15"}, At: time.Now()}
	head := Message(e, "en", "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)[0]["content"].(string)
	if !strings.Contains(head, "crashed 5 times in 15 minutes") {
		t.Fatalf("crash head %q", head)
	}
	loop := Event{Kind: "server.crashLoop", Server: "Main", Vars: map[string]string{"crashes": "5", "minutes": "15"}, At: time.Now()}
	tr := Message(loop, "tr", "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)[0]["content"].(string)
	if !strings.Contains(tr, "sürekli çöküyor") || !strings.Contains(tr, "15 dakikada 5 kez") {
		t.Fatalf("tr loop %q", tr)
	}
	if !ValidEvent("server.crashLoop") {
		t.Fatal("crash-loop event not selectable")
	}
}

func TestAlertMessagesUseThePhraseAndBothLanguagesHaveEveryText(t *testing.T) {
	for k := range texts["en"] {
		if texts["tr"][k] == "" {
			t.Errorf("tr: missing %s", k)
		}
	}
	for k := range texts["tr"] {
		if texts["en"][k] == "" {
			t.Errorf("en: missing %s", k)
		}
	}
	for _, kind := range []string{"serverCpu", "serverMem", "resourceMs", "hostMem", "diskFree"} {
		for _, p := range []string{"alert." + kind, "alert." + kind + ".ok"} {
			for _, lang := range []string{"en", "tr"} {
				if texts[lang][p+".title"] == "" || texts[lang][p+".text"] == "" {
					t.Errorf("%s: missing %s text", lang, p)
				}
			}
		}
	}
	e := Event{Kind: "alert", Phrase: "alert.resourceMs", Server: "Main", Vars: map[string]string{"limit": "10.0 ms", "subject": "chat"},
		Fields: []Field{{Label: "f.now", Value: "14.2 ms"}, {Label: "f.for", Value: "@minutes|n=5"}}, At: time.Now()}
	box := Message(e, "en", "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)
	head, fields := box[0]["content"].(string), box[1]["content"].(string)
	if !strings.Contains(head, "### Main: chat is slow") || !strings.Contains(head, `10\.0 ms per tick`) {
		t.Fatalf("head %q", head)
	}
	if !strings.Contains(fields, "**Past the limit for:** 5 min") {
		t.Fatalf("fields %q", fields)
	}
	tr := Message(e, "tr", "Panel", "")["components"].([]map[string]any)[0]["components"].([]map[string]any)
	if !strings.Contains(tr[1]["content"].(string), "5 dk") {
		t.Fatalf("tr fields %q", tr[1]["content"])
	}
}

// parts returns a message's heading and its field lines.
func parts(e Event, lang string) (string, string) {
	box := Message(e, lang, "Panel", "https://panel.example.com")["components"].([]map[string]any)[0]["components"].([]map[string]any)
	fields := ""
	if len(e.Fields) > 0 {
		fields = box[1]["content"].(string)
	}
	return box[0]["content"].(string), fields
}

func TestPlainTextIsNeverLookedUpOrFormatted(t *testing.T) {
	names := []struct{ in, want string }{
		{"@seeConsole", "@seeConsole"}, // a phrase key
		{"@nothing", "@nothing"},       // an unknown one would have emptied the name
		{"@minutes|n=5", `@minutes\|n=5`},
		{"@everyone", "@everyone"},
		{"<@123>", `\<@123\>`},
		{"**x** [a](https://b.c)", `\*\*x\*\* \[a\]\(https\://b\.c\)`},
		{"{server} {by}", "{server} {by}"},
		{"a\n# b", `a \# b`},
	}
	for _, n := range names {
		e := Event{Kind: "player.kick", Server: "Main", Vars: map[string]string{"player": Plain(n.in), "by": "x"}, Fields: []Field{{Label: "f.reason", Value: Plain(n.in)}}}
		head, fields := parts(e, "en")
		if !strings.Contains(head, "### Main: "+n.want+" was kicked") {
			t.Errorf("%q: head %q", n.in, head)
		}
		if fields != "**Reason:** "+n.want {
			t.Errorf("%q: field %q", n.in, fields)
		}
	}
	msg := Message(Event{Kind: "report.new"}, "en", "", "")
	if am := msg["allowed_mentions"].(map[string]any); len(am["parse"].([]string)) != 0 || len(am) != 1 {
		t.Fatalf("mentions allowed: %v", am)
	}
}

func TestModerationTexts(t *testing.T) {
	for _, e := range []string{"player.kick", "player.warn", "player.ban", "player.unban", "player.evade", "report.new"} {
		if !ValidEvent(e) {
			t.Errorf("%s can't be picked", e)
		}
	}
	e := Event{Kind: "player.ban", Phrase: "player.ban.auto", Server: "Main", Vars: map[string]string{"player": "@unknownPlayer"}, Fields: []Field{{Label: "f.length", Value: "@days|n=7"}, {Label: "f.length", Value: "@permanent"}}}
	if head, fields := parts(e, "tr"); !strings.Contains(head, "bilinmeyen bir oyuncu otomatik olarak banlandı") || !strings.Contains(fields, "7 gün") || !strings.Contains(fields, "Kalıcı") {
		t.Errorf("tr: %q %q", head, fields)
	}
}

func TestModerationGroupAndItsSummary(t *testing.T) {
	for _, g := range Groups {
		for _, e := range g.Events {
			if Moderation(e) != (g.ID == "moderation") || (EventPerms[e] != "") != (g.ID == "moderation") {
				t.Errorf("%s in %s: moderation %v, permission %q", e, g.ID, Moderation(e), EventPerms[e])
			}
		}
	}
	if Moderation(More) || ValidEvent(More) {
		t.Error("the summary can be picked or counts against the budget")
	}
	e := Event{Kind: More, Server: "Main", Link: "/servers/s1/players?view=log", Vars: map[string]string{"limit": "20"}, Fields: []Field{{Label: "f.notPosted", Value: "37"}}}
	head, fields := parts(e, "en")
	if !strings.Contains(head, "### Main: more moderation messages than are posted") || !strings.Contains(head, "At most 20 moderation messages a minute") || !strings.Contains(head, "player log") || fields != "**Not posted:** 37" {
		t.Errorf("en: %q %q", head, fields)
	}
	head, fields = parts(e, "tr")
	if !strings.Contains(head, "dakikada en fazla 20 moderasyon mesajı") || !strings.Contains(head, "oyuncu kaydında") || fields != "**Gönderilmeyen:** 37" {
		t.Errorf("tr: %q %q", head, fields)
	}
}
