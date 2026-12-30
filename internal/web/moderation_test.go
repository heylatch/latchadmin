package web

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/store"
)

type step struct {
	who          func(string, string, string) (int, []byte)
	method, path string
	body         string
	want         int
	has          string
}

func run(t *testing.T, steps []step) {
	t.Helper()
	for i, st := range steps {
		code, body := st.who(st.method, st.path, st.body)
		if code != st.want || (st.has != "" && !strings.Contains(string(body), st.has)) {
			t.Errorf("step %d %s %s %s: %d %s", i, st.method, st.path, st.body, code, body)
		}
	}
}

// as signs a test user in with these permissions, on the servers they already have. They're set again before every
// request, so one user can appear with different ones.
func as(t *testing.T, s *Server, id string, set ...string) func(string, string, string) (int, []byte) {
	t.Helper()
	send := session(t, s, id)
	return func(method, path, body string) (int, []byte) {
		_ = s.App.Store.Update(func(st *store.State) error {
			for i := range st.Users {
				if st.Users[i].ID == id {
					st.Users[i].Permissions = set
				}
			}
			return nil
		})
		return send(method, path, body)
	}
}

func TestModerationSettings(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	mod := as(t, s, "u2", "server.settings", "players.ban", "players.whitelist")
	noBan := as(t, s, "u2", "server.settings", "players.kick")
	noJoin := as(t, s, "u2", "server.settings", "players.ban")
	sv, _ := s.App.Store.Server("s1")
	run(t, []step{
		{owner, "GET", "/api/servers/s1", "", 200, `"reports":false,"reportCommand":"report","queue":{"on":false,"reserved":0,"max":300},"autoBan":{"warnings":0,"days":0,"hours":0}`},
		{owner, "GET", "/api/servers/s1", "", 200, `"reports":{"on":false,"open":0}`},
		{mod, "PATCH", "/api/servers/s2", `{"reports":true}`, 404, ""},
		{as(t, s, "u3", "players.ban"), "PATCH", "/api/servers/s2", `{"reports":true}`, 403, ""},
		{mod, "PATCH", "/api/servers/s1", `{"reports":true,"reportCommand":"ihbar"}`, 200, `"reports":true,"reportCommand":"ihbar"`},
		{mod, "PATCH", "/api/servers/s1", `{"reportCommand":"latchadmin"}`, 400, "badReportCommand"},
		{mod, "PATCH", "/api/servers/s1", `{"reportCommand":"/report"}`, 400, "without the slash"},
		{mod, "PATCH", "/api/servers/s1", `{"reportCommand":""}`, 400, "badReportCommand"},
		// The queue decides who gets in, so it takes the same right as the join mode and the priority list.
		{noJoin, "PATCH", "/api/servers/s1", `{"queue":{"on":true}}`, 403, "Manage who can join permission"},
		{noJoin, "PATCH", "/api/servers/s1", `{"reports":false,"queue":{"max":10}}`, 403, "forbidden"},
		{noJoin, "GET", "/api/servers/s1", "", 200, `"reports":true,"reportCommand":"ihbar","queue":{"on":false,"reserved":0,"max":300}`},
		{as(t, s, "u2", "players.whitelist"), "PATCH", "/api/servers/s1", `{"queue":{"on":true}}`, 403, ""},
		// While the slots are unknown a reserved number is taken as it is, and the answer says it may be cut.
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"on":true,"reserved":64,"max":0}}`, 200, `"queue":{"on":true,"reserved":64,"max":300}`},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"reserved":63}}`, 200, `"notice":{"code":"reservedUnchecked","message":"The server's slots aren't known yet, so the 63 reserved slots`},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"reserved":64}}`, 200, `cut to fit: one slot always stays open to everyone."}`},
		{mod, "GET", "/api/servers/s1", "", 200, `"queue":{"on":true,"reserved":64,"max":300}`},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"reserved":65}}`, 400, "badReserved"},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"reserved":-1}}`, 400, "badReserved"},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"max":1001}}`, 400, "badQueueMax"},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"size":1}}`, 400, "unknown field"},
		{noBan, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":3}}`, 403, "forbidden"},
		{mod, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":1}}`, 400, "badAutoBan"},
		{mod, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":11}}`, 400, "badAutoBan"},
		{mod, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":3,"days":366}}`, 400, "badAutoBan"},
		{mod, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":3,"hours":8761}}`, 400, "badAutoBan"},
		{mod, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":3,"days":30,"hours":24}}`, 200, `"autoBan":{"warnings":3,"days":30,"hours":24}`},
		{mod, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":0}}`, 200, `"autoBan":{"warnings":0,"days":30,"hours":24}`},
	})
	// Reserved slots stay below the server's slots once they're known; turning the queue off always works.
	if err := os.WriteFile(filepath.Join(sv.Dir, "server.json"), []byte(`{"maxplayers":10}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, []step{
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"max":50}}`, 400, "below the server's 10 slots"},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"on":false,"reserved":64,"max":50}}`, 200, `"queue":{"on":false,"reserved":64,"max":50}`},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"on":true,"reserved":10}}`, 400, "badReserved"},
		{mod, "PATCH", "/api/servers/s1", `{"queue":{"on":true,"reserved":9}}`, 200, `"queue":{"on":true,"reserved":9,"max":50}`},
	})
	// Nothing to say about a number that was checked, that is 0, or in an answer to something else.
	for _, body := range []string{`{"queue":{"on":true,"reserved":9}}`, `{"reports":true}`} {
		if code, got := mod("PATCH", "/api/servers/s1", body); code != 200 || strings.Contains(string(got), `"notice"`) {
			t.Errorf("%s: %d %s", body, code, got)
		}
	}
	if err := os.Remove(filepath.Join(sv.Dir, "server.json")); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"queue":{"on":true,"reserved":0}}`, `{"queue":{"on":false,"reserved":0}}`, `{"reports":true}`} {
		if code, got := mod("PATCH", "/api/servers/s1", body); code != 200 || strings.Contains(string(got), `"notice"`) {
			t.Errorf("%s with unknown slots: %d %s", body, code, got)
		}
	}
	if _, got := mod("GET", "/api/servers/s1", ""); strings.Contains(string(got), `"notice"`) {
		t.Errorf("a notice outside the answer to a change: %s", got)
	}
}

// The activity log says what the settings that let players in, ban them or take their reports were set to; other
// settings changes stay a plain entry.
func TestSettingsChangesAreLogged(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	last := func() map[string]string {
		t.Helper()
		e := s.App.Store.AuditTail(1)[0]
		if e.Action != "server.settings" || e.User != "owner" || e.Target != "Main" {
			t.Fatalf("entry = %+v", e)
		}
		return e.Detail
	}
	for _, c := range []struct {
		body string
		want map[string]string
	}{
		{`{"autoStart":true}`, nil},
		{`{"reports":true,"reportCommand":"ihbar"}`, map[string]string{"reports": "on", "reportCommand": "ihbar"}},
		{`{"reports":false}`, map[string]string{"reports": "off"}},
		{`{"queue":{"on":true,"reserved":4}}`, map[string]string{"queue": "on, 4 reserved, 300 in line"}},
		{`{"queue":{"on":false,"max":50}}`, map[string]string{"queue": "off, 4 reserved, 50 in line"}},
		{`{"autoBan":{"warnings":3,"days":30,"hours":24}}`, map[string]string{"autoBan": "3 warnings in 30 days, banned for 24 hours"}},
		{`{"autoBan":{"days":0,"hours":0},"name":"Main"}`, map[string]string{"autoBan": "3 warnings, banned for good"}},
		{`{"autoBan":{"warnings":0}}`, map[string]string{"autoBan": "off"}},
	} {
		if code, body := owner("PATCH", "/api/servers/s1", c.body); code != 200 {
			t.Fatalf("%s: %d %s", c.body, code, body)
		}
		if got := last(); !maps.Equal(got, c.want) {
			t.Errorf("%s: detail %v, want %v", c.body, got, c.want)
		}
	}
	// A change that was refused leaves no entry.
	if code, _ := owner("PATCH", "/api/servers/s1", `{"autoBan":{"warnings":99}}`); code != 400 {
		t.Fatal(code)
	}
	if got := last(); !maps.Equal(got, map[string]string{"autoBan": "off"}) {
		t.Errorf("after a refused change: %v", got)
	}
}

func TestReportsREST(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	owner := session(t, s, "u1")
	mod := as(t, s, "u2", "players.reports", "server.settings")
	other := as(t, s, "u3", "players.reports")
	owner("PATCH", "/api/servers/s1", `{"reports":true}`)
	join(t, h, accPlayer)
	got := call(t, h, "report", accPlayer, map[string]any{"text": "he is cheating", "nearby": []map[string]any{{"accountId": accMod, "name": "Mod", "distance": 7}}})
	var made struct {
		ReportID string `json:"reportId"`
	}
	if !got.OK || json.Unmarshal(got.Data, &made) != nil || made.ReportID == "" {
		t.Fatalf("report = %+v", got)
	}
	at := "/api/servers/s1/reports/" + made.ReportID
	run(t, []step{
		{mod, "GET", "/api/servers/s1", "", 200, `"reports":{"on":true,"open":1}`},
		{mod, "GET", "/api/servers/s1/reports", "", 200, `"nearby":[{"accountId":"` + accMod + `","name":"Mod","distance":7}]`},
		{mod, "GET", "/api/servers/s1/reports?status=closed", "", 200, "[]"},
		{mod, "GET", "/api/servers/s1/reports?status=x", "", 400, "open, closed or all"},
		{mod, "GET", "/api/servers/s2/reports", "", 404, ""},
		{other, "GET", "/api/servers/s1/reports", "", 404, ""},
		{other, "POST", "/api/servers/s2/reports/" + made.ReportID + "/claim", "", 404, ""}, // on another server
		{mod, "POST", at + "/claim", "", 200, `"status":"claimed","claimedBy":"mod"`},
		{owner, "POST", at + "/claim", "", 200, `"claimedBy":"owner"`},
		{mod, "POST", at + "/reopen", "", 400, "isn't closed"},
		{mod, "POST", at + "/close", `{"outcome":"` + strings.Repeat("x", 201) + `"}`, 400, "under 200"},
		{mod, "POST", at + "/close", `{"outcome":"warned him"}`, 200, `"outcome":"warned him"`},
		{mod, "POST", at + "/close", `{}`, 400, "closed already"},
		{mod, "POST", at + "/claim", "", 400, "Reopen it first"},
		{mod, "GET", "/api/servers/s1/reports?status=open", "", 200, "[]"},
		{mod, "GET", "/api/servers/s1", "", 200, `"reports":{"on":true,"open":0}`},
		{mod, "POST", at + "/reopen", "", 200, `"status":"open"`},
		{mod, "POST", "/api/servers/s1/reports/nope/claim", "", 404, ""},
	})
	// Without the permission: no list, no actions and no count.
	mod = as(t, s, "u2", "players.view", "players.kick", "players.ban", "players.whitelist")
	run(t, []step{
		{mod, "GET", "/api/servers/s1/reports", "", 403, ""},
		{mod, "POST", at + "/claim", "", 403, ""},
		{mod, "POST", at + "/close", `{}`, 403, ""},
		{mod, "POST", at + "/reopen", "", 403, ""},
		{mod, "GET", "/api/servers/s1", "", 200, `"reports":{"on":true,"open":0}`},
	})
	if _, body := mod("GET", "/api/servers/s1/player-log", ""); strings.Contains(string(body), "cheating") {
		t.Errorf("the player log shows the report's text: %s", body)
	}
}

func TestNotesREST(t *testing.T) {
	s := testPanel(t)
	owner, mod := session(t, s, "u1"), as(t, s, "u2", "players.kick")
	at := "/api/servers/s1/players/" + accPlayer + "/notes"
	add := func(who func(string, string, string) (int, []byte)) string {
		t.Helper()
		code, body := who("POST", at, `{"text":"watch him"}`)
		var n struct{ ID, By string }
		if code != 201 || json.Unmarshal(body, &n) != nil || n.ID == "" || n.By == "" {
			t.Fatalf("add: %d %s", code, body)
		}
		return n.ID
	}
	mine, theirs := add(mod), add(owner)
	bridgeReq(t, s.BridgeHandler(), "POST", "/bridge/report", bridgeKey, `{"events":[{"type":"join","accountId":"`+accPlayer+`","name":"Ann"}]}`)
	run(t, []step{
		{mod, "POST", at, `{"text":""}`, 400, "Write the note"},
		{mod, "POST", "/api/servers/s2/players/" + accPlayer + "/notes", `{"text":"x"}`, 404, ""},
		{mod, "POST", "/api/servers/s1/players/" + accOwner + "/notes", `{"text":"x"}`, 403, "protected"},
		{owner, "GET", "/api/servers/s1/players/" + accPlayer, "", 200, `"notes":[{"id":"` + theirs},
		{owner, "GET", "/api/servers/s1/players/history", "", 200, `"notes":2`},
		{mod, "DELETE", at + "/" + theirs, "", 403, "who wrote a note"},
		{mod, "DELETE", "/api/servers/s1/players/" + accOther + "/notes/" + mine, "", 404, ""},
		{mod, "DELETE", at + "/" + mine, "", 200, ""},
		{mod, "DELETE", at + "/" + mine, "", 404, ""},
		{as(t, s, "u2", "players.view"), "DELETE", at + "/" + theirs, "", 403, ""},
		{as(t, s, "u2", "players.view"), "POST", at, `{"text":"x"}`, 403, ""},
		{as(t, s, "u2", "players.ban"), "DELETE", at + "/" + theirs, "", 200, ""},
		{owner, "GET", "/api/servers/s1/players/" + accPlayer, "", 200, `"notes":[]`},
	})
	// An account known only from a note has a page.
	code, _ := owner("POST", "/api/servers/s1/players/"+accNobody+"/notes", `{"text":"x"}`)
	if got, _ := owner("GET", "/api/servers/s1/players/"+accNobody, ""); code != 201 || got != 200 {
		t.Errorf("unknown account with a note: %d %d", code, got)
	}
}

func TestQueueREST(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	mod := as(t, s, "u2", "players.whitelist")
	kicker := as(t, s, "u3", "players.kick")
	at := "/api/servers/s1/queue"
	run(t, []step{
		{mod, "GET", at, "", 200, `{"on":false,"reserved":0,"max":300,"slots":0,"supported":true,"waiting":[],"total":0,"priority":[]}`},
		{mod, "GET", "/api/servers/s2/queue", "", 404, ""},
		{kicker, "GET", "/api/servers/s2/queue", "", 403, ""},
		{kicker, "POST", "/api/servers/s2/queue/priority", `{"accountId":"` + accPlayer + `"}`, 403, ""},
		{mod, "POST", at + "/priority", `{"accountId":"nope"}`, 400, "32 characters"},
		{mod, "POST", at + "/priority", `{"accountId":"` + accPlayer + `","note":"` + strings.Repeat("x", 201) + `"}`, 400, "under 200"},
		{mod, "POST", at + "/priority", `{"accountId":"` + strings.ToUpper(accPlayer) + `","name":"Ann","note":"donor"}`, 200, `"priority":[{"accountId":"` + accPlayer + `","name":"Ann","note":"donor","addedBy":"mod"`},
		{mod, "DELETE", at + "/priority/" + accOther, "", 404, ""},
		{mod, "DELETE", at + "/priority/" + accPlayer, "", 200, `"priority":[]`},
		{owner, "PATCH", "/api/servers/s1", `{"queue":{"on":true,"reserved":2}}`, 200, ""},
	})
	bridgeReq(t, s.BridgeHandler(), "POST", "/bridge/report", bridgeKey, `{"events":[{"type":"hello","caps":{"connecting":true}},{"type":"queue","total":1,"waiting":[{"accountId":"`+accPlayer+`","name":"Ann","position":1,"priority":false,"since":"2026-01-02T03:04:05.000Z"}]}]}`)
	run(t, []step{{mod, "GET", at, "", 200, `"waiting":[{"accountId":"` + accPlayer + `","name":"Ann","position":1,"priority":false,"since":"2026-01-02T03:04:05Z"}],"total":1`}})
	var actions []string
	for _, e := range s.App.Store.AuditTail(10) {
		actions = append(actions, e.Action)
	}
	if !slices.Contains(actions, "priority.add") || !slices.Contains(actions, "priority.remove") {
		t.Errorf("audit = %v", actions)
	}
}

func TestPresetsREST(t *testing.T) {
	s := testPanel(t)
	owner, mod := session(t, s, "u1"), session(t, s, "u2")
	run(t, []step{
		{mod, "GET", "/api/presets", "", 200, "[]"},
		{mod, "PUT", "/api/presets", `[]`, 403, ""},
		{owner, "PUT", "/api/presets", `[{"label":"Rdm","reason":"Random kills","action":"ban","hours":24}]`, 200, `"label":"Rdm","reason":"Random kills","action":"ban","hours":24}]`},
		{owner, "PUT", "/api/presets", `[{"label":"Rdm","reason":"","action":"ban"}]`, 400, "Rdm: Write a reason"},
		{owner, "PUT", "/api/presets", `{"presets":[]}`, 400, ""},
		{mod, "GET", "/api/presets", "", 200, `"label":"Rdm"`},
		{as(t, s, "u3", "players.view"), "GET", "/api/presets", "", 403, ""},
		{as(t, s, "u3", "panel.settings"), "GET", "/api/presets", "", 200, `"label":"Rdm"`},
	})
	// The panel's settings, which every user gets, leave them out.
	if _, body := owner("GET", "/api/panel", ""); strings.Contains(string(body), "Rdm") {
		t.Errorf("panel = %s", body)
	}
}

func TestWarnAnswer(t *testing.T) {
	s := testPanel(t)
	owner, mod := session(t, s, "u1"), session(t, s, "u2")
	at := "/api/servers/s1/players/" + accPlayer + "/warn"
	run(t, []step{
		{owner, "PATCH", "/api/servers/s1", `{"autoBan":{"warnings":2,"hours":0}}`, 200, ""},
		{mod, "POST", at, `{"reason":"one"}`, 200, `"banned":false,"delivered":false,"until":"","warning":{`},
		{mod, "POST", "/api/servers/s1/bans", `{"accountId":"` + accPlayer + `","reason":"x"}`, 403, ""}, // may not ban
		{mod, "POST", at, `{"reason":"two"}`, 200, `"banned":true,"delivered":false,"until":"","warning":{`},
		{owner, "GET", "/api/servers/s1/bans", "", 200, `"reason":"2 warnings: two","by":"mod"`},
		{owner, "GET", "/api/servers/s1/bans", "", 200, `"auto":true`}, // so the list can tell it from a ban the mod chose
		{mod, "POST", at, `{"reason":"three"}`, 200, `"banned":false`}, // banned already
	})
}

func TestScriptsStayOut(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.Reports = true; return nil })
	for _, op := range []string{"report", "reports", "report.claim", "report.close", "report.reopen", "note.add", "note.remove", "priority.add", "presets", "queue"} {
		got := scriptCall(t, h, op, map[string]string{"script": "x"}, map[string]string{"accountId": accPlayer, "text": "hello there", "reportId": "r1"})
		if got.OK || (got.Code != "forbidden" && got.Code != "unknownOp") {
			t.Errorf("%s: %+v", op, got)
		}
	}
}

// A webhook can't carry messages about players its editor may not see in the panel, and one that already does can't be
// pointed elsewhere by them.
func TestWebhookModerationEvents(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	u := as(t, s, "u4", "panel.settings", "players.view")
	hook := func(n, events string) string {
		return `{"Name":"Staff","URL":"https://discord.com/api/webhooks/1234567` + n + `/` + strings.Repeat("a", 40) + `","Lang":"en","Events":[` + events + `],"Servers":[],"Enabled":true}`
	}
	run(t, []step{
		{u, "POST", "/api/webhooks", hook("1", `"player.ban"`), 200, "player.ban"},
		{u, "POST", "/api/webhooks", hook("2", `"server.crash","report.new"`), 403, "eventForbidden"},
		{owner, "POST", "/api/webhooks", hook("3", `"report.new"`), 200, "report.new"},
		{owner, "GET", "/api/webhooks", "", 200, `"report.new":"players.reports"`},
	})
	id := ""
	s.App.Store.Read(func(st *store.State) { id = st.Webhooks[len(st.Webhooks)-1].ID })
	run(t, []step{{u, "PATCH", "/api/webhooks/" + id, hook("4", `"report.new"`), 403, "eventForbidden"}})
}

// The refusal names the permission that's missing. A webhook that already sends moderation messages its editor may
// not see can still be renamed, turned off and given other events, as long as it keeps its channel and its servers.
// Turning it back on takes the permissions.
func TestWebhookKeepsItsModerationEvents(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	u := as(t, s, "u4", "panel.settings", "players.view")
	none := as(t, s, "u4", "panel.settings")
	url := "https://discord.com/api/webhooks/12345670/" + strings.Repeat("a", 40)
	hook := func(name, url, events, servers string, on bool) string {
		raw, _ := json.Marshal(map[string]any{"Name": name, "URL": url, "Lang": "en", "Events": strings.Split(events, ","), "Servers": strings.Fields(servers), "Enabled": on})
		return string(raw)
	}
	const needsReports = "This webhook's moderation messages need the Handle reports permission: a webhook can only send what you may see in the panel yourself."
	run(t, []step{
		{u, "POST", "/api/webhooks", hook("Staff", url, "report.new", "", true), 403, needsReports},
		{none, "POST", "/api/webhooks", hook("Staff", url, "player.ban,report.new,player.kick", "", true), 403, "need the See players and Handle reports permissions:"},
		{owner, "POST", "/api/webhooks", hook("Staff", url, "report.new,server.crash", "", true), 200, "report.new"},
	})
	id := ""
	s.App.Store.Read(func(st *store.State) { id = st.Webhooks[0].ID })
	at := "/api/webhooks/" + id
	run(t, []step{
		// Renamed, the URL left out or sent as it is.
		{u, "PATCH", at, hook("Reports", "", "report.new,server.crash", "", true), 200, `"name":"Reports"`},
		{u, "PATCH", at, hook("Reports", " "+url+" ", "server.crash,report.new", "", true), 200, `"enabled":true`},
		// Turned off, and still renamed while it's off. On again only by someone who may see the reports.
		{u, "PATCH", at, hook("Reports", "", "report.new,server.crash", "", false), 200, `"enabled":false`},
		{u, "PATCH", at, hook("Off", "", "report.new,server.crash", "", false), 200, `"name":"Off"`},
		{u, "PATCH", at, hook("Reports", "", "report.new,server.crash", "", true), 403, needsReports},
		{u, "PATCH", at, hook("Reports", "", "server.crash", "", true), 200, `"events":["server.crash"]`},
		{owner, "PATCH", at, hook("Reports", "", "report.new,server.crash", "", true), 200, `"enabled":true`},
		// Other events come and go; a moderation event the user may see too.
		{u, "PATCH", at, hook("Reports", "", "report.new,server.ready,player.ban", "", true), 200, `"events":["report.new","server.ready","player.ban"]`},
		{none, "PATCH", at, hook("Reports", "", "report.new,player.ban", "", true), 200, ""},
		{none, "PATCH", at, hook("Reports", "", "report.new,player.ban,player.kick", "", true), 403, "need the See players permission:"},
		// Another channel or other servers: only for someone who may see the reports.
		{u, "PATCH", at, hook("Reports", strings.Replace(url, "12345670", "12345671", 1), "report.new,player.ban", "", true), 403, needsReports},
		{u, "PATCH", at, hook("Reports", "", "report.new,player.ban", "s1", true), 403, needsReports},
		// Without the report messages either is fine, and they don't come back.
		{u, "PATCH", at, hook("Reports", "", "player.ban", "s1", true), 200, `"servers":["s1"]`},
		{u, "PATCH", at, hook("Reports", "", "player.ban,report.new", "s1", true), 403, needsReports},
		{owner, "PATCH", at, hook("Reports", "", "player.ban,report.new", "s1", true), 200, "report.new"},
		{u, "PATCH", at, hook("Reports", "", "player.ban,report.new", "s1 s2", true), 403, needsReports},
		{u, "PATCH", at, hook("Reports", "", "player.ban,report.new", "", true), 403, needsReports},
		{u, "PATCH", at, hook("Mods", "", "report.new", "s1", true), 200, `"name":"Mods"`},
	})
	var h store.Webhook
	s.App.Store.Read(func(st *store.State) { h = st.Webhooks[0] })
	if h.Name != "Mods" || !slices.Equal(h.Events, []string{"report.new"}) || !slices.Equal(h.Servers, []string{"s1"}) {
		t.Errorf("webhook = %+v", h)
	}
}

// A webhook for one server is turned off when that server is removed, and its empty list then stands for every
// server. Turning it on again would send every server's moderation messages, so that takes their permissions.
func TestEmptiedWebhookStaysOffWithoutPermission(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	u := as(t, s, "u4", "panel.settings", "players.view") // on every server
	hook := func(name string, on bool) string {
		raw, _ := json.Marshal(map[string]any{"Name": name, "URL": "", "Lang": "en", "Events": []string{"report.new"}, "Servers": []string{}, "Enabled": on})
		return string(raw)
	}
	made := `{"Name":"Other","URL":"https://discord.com/api/webhooks/12345670/` + strings.Repeat("a", 40) + `","Lang":"en","Events":["report.new"],"Servers":["s2"],"Enabled":true}`
	run(t, []step{{owner, "POST", "/api/webhooks", made, 200, `"servers":["s2"]`}})
	if err := s.App.DeleteServer("s2"); err != nil {
		t.Fatal(err)
	}
	var h store.Webhook
	s.App.Store.Read(func(st *store.State) { h = st.Webhooks[0] })
	if h.Enabled || len(h.Servers) != 0 {
		t.Fatalf("after its server was removed: %+v", h)
	}
	at := "/api/webhooks/" + h.ID
	run(t, []step{
		{u, "PATCH", at, hook("Other", true), 403, "Handle reports permission"},
		{u, "PATCH", at, hook("Old", false), 200, `"name":"Old"`},
		{u, "PATCH", at, hook("Old", true), 403, "eventForbidden"},
		{owner, "PATCH", at, hook("Old", true), 200, `"enabled":true`},
	})
}

// A webhook with no servers left covers every server, so a list of servers that don't exist isn't a way to one for
// someone who can't access them all.
func TestWebhookForUnknownServersOnly(t *testing.T) {
	s := testPanel(t)
	mod := as(t, s, "u2", "panel.settings") // on s1 only
	hook := func(servers string) string {
		return `{"Name":"Staff","URL":"https://discord.com/api/webhooks/12345670/` + strings.Repeat("a", 40) + `","Lang":"en","Events":["server.crash"],"Servers":[` + servers + `],"Enabled":true}`
	}
	run(t, []step{
		{mod, "POST", "/api/webhooks", hook(``), 403, "cantGrant"},
		{mod, "POST", "/api/webhooks", hook(`"gone"`), 400, "noServers"},
		{mod, "POST", "/api/webhooks", hook(`"gone","s1"`), 200, `"servers":["s1"]`},
	})
	id := ""
	s.App.Store.Read(func(st *store.State) { id = st.Webhooks[0].ID })
	run(t, []step{
		{mod, "PATCH", "/api/webhooks/" + id, hook(`"gone","also-gone"`), 400, "noServers"},
		{mod, "GET", "/api/webhooks", "", 200, `"servers":["s1"]`},
	})
}

// The Notifications page shows when a webhook last sent a message from what the panel holds in memory: the file gets
// it up to a minute later.
func TestWebhookListShowsNewestOutcome(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	s.App.PostWebhook = func(context.Context, string, map[string]any) error { return nil }
	made := `{"Name":"Staff","URL":"https://discord.com/api/webhooks/12345670/` + strings.Repeat("a", 40) + `","Lang":"en","Events":["server.crash"],"Servers":[],"Enabled":true}`
	run(t, []step{{owner, "POST", "/api/webhooks", made, 200, `"lastSentAt":"0001-01-01T00:00:00Z"`}})
	stored := func() (h store.Webhook) {
		s.App.Store.Read(func(st *store.State) { h = st.Webhooks[0] })
		return h
	}
	test := "/api/webhooks/" + stored().ID + "/test"
	run(t, []step{{owner, "POST", test, "", 200, ""}})
	first := stored().LastSentAt
	if first.IsZero() {
		t.Fatal("the first message's time wasn't written")
	}
	time.Sleep(20 * time.Millisecond)
	run(t, []step{{owner, "POST", test, "", 200, ""}})
	if !stored().LastSentAt.Equal(first) {
		t.Fatal("latchadmin.json was rewritten for the second message's time")
	}
	var list struct {
		Webhooks []struct {
			LastSentAt time.Time `json:"lastSentAt"`
		} `json:"webhooks"`
	}
	_, body := owner("GET", "/api/webhooks", "")
	if err := json.Unmarshal(body, &list); err != nil || len(list.Webhooks) != 1 || !list.Webhooks[0].LastSentAt.After(first) {
		t.Fatalf("list = %s (%v), first message at %v", body, err, first)
	}
	// Saving the webhook answers with it too.
	_, body = owner("PATCH", "/api/webhooks/"+stored().ID, strings.Replace(made, "Staff", "Team", 1))
	var saved struct {
		LastSentAt time.Time `json:"lastSentAt"`
	}
	if err := json.Unmarshal(body, &saved); err != nil || !saved.LastSentAt.Equal(list.Webhooks[0].LastSentAt) {
		t.Fatalf("saved = %s (%v)", body, err)
	}
}
