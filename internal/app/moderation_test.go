package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

var (
	byOwner = Actor{User: "owner", UserID: "u1", Source: players.SourcePanel}
	byMod   = Actor{User: "mod", UserID: "u2", Source: players.SourcePanel}
)

func setServer(t *testing.T, a *App, fn func(sv *store.Server)) {
	t.Helper()
	if err := a.Store.UpdateServer("s1", func(sv *store.Server) error { fn(sv); return nil }); err != nil {
		t.Fatal(err)
	}
}

// events takes the Discord events queued so far: the ones that go out first, then the moderation ones.
func events(a *App) []notify.Event {
	var out []notify.Event
	for {
		select {
		case e := <-a.notes:
			out = append(out, e)
			continue
		default:
		}
		select {
		case e := <-a.modNotes:
			out = append(out, e)
		default:
			return out
		}
	}
}

func joinAs(t *testing.T, a *App, acc, name string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"type": "join", "accountId": acc, "name": name})
	report(t, a, string(raw))
}

// say makes a call as a player, past the per-second call limit.
func say(t *testing.T, a *App, op, acc string, args any) CallResult {
	t.Helper()
	raw, _ := json.Marshal(args)
	for {
		res, err := a.BridgeCall(testKey, op, CallActor{AccountID: acc, Name: "Typed"}, raw)
		if err != nil {
			t.Fatal(err)
		}
		if res.Code == "rateLimited" && strings.HasPrefix(res.Error, "Too many requests") {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		return res
	}
}

func TestReportCall(t *testing.T) {
	a := gameApp(t)
	args := func(text string) map[string]any { return map[string]any{"text": text} }
	if res := say(t, a, "report", accPlayer, args("he is cheating")); res.Code != "notOnline" {
		t.Fatalf("offline: %+v", res)
	}
	joinAs(t, a, accPlayer, "Ann")
	if res := say(t, a, "report", accPlayer, args("he is cheating")); res.Code != "reportsOff" {
		t.Fatalf("reports off: %+v", res)
	}
	setServer(t, a, func(sv *store.Server) { sv.Reports = true })
	for _, c := range []struct{ name, text, code string }{
		{"empty", "", "tooShort"},
		{"short", " hey \n", "tooShort"},
		{"only control characters", "\u202e\u0001\u0002\n\t\u2066", "tooShort"},
		{"too long", strings.Repeat("ş", 301), "invalid"},
		{"zero-width spaces", strings.Repeat("\u200b", 6), "tooShort"},
		{"other characters that show nothing", "\u200c\u200d\u200e\u200f\u2060\ufeff\u00ad\u2063\u3164\u2800\U000e0041", "tooShort"},
		{"a letter between invisible ones", "\u200b\u200b\u200ba\u2060\u2060\ufeff", "tooShort"},
		{"a pile of accents on one letter", "a" + strings.Repeat("\u0301", 40), "tooShort"},
		{"accents split by invisible characters", "a" + strings.Repeat("\u0301\u200b", 40), "tooShort"},
		{"accents with nothing under them", strings.Repeat("\u0301\u0302 ", 3), "tooShort"},
	} {
		if res := say(t, a, "report", accPlayer, args(c.text)); res.OK || res.Code != c.code {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
	// It opens nothing else to a player without a panel user.
	for op := range callPerms {
		if op == "report" || op == "link" {
			continue
		}
		if res := say(t, a, op, accPlayer, map[string]string{"accountId": accPlayer, "reason": "x", "text": "x"}); res.Code != "notLinked" {
			t.Errorf("%s as an unlinked player: %+v", op, res)
		}
	}
	// Nearby players are checked: no reporter, no repeats, no broken ids, five at most.
	near := []map[string]any{
		{"accountId": accPlayer, "name": "Me", "distance": 0}, {"accountId": strings.ToUpper(accMod), "name": " Mod\n", "distance": 12.7},
		{"accountId": accMod, "name": "Again", "distance": 13}, {"accountId": "nope", "name": "X", "distance": 1}, {"accountId": accOther, "name": strings.Repeat("n", 90), "distance": -4},
	}
	for i := range 8 {
		near = append(near, map[string]any{"accountId": fmt.Sprintf("%032x", i+1), "name": "P", "distance": 1e12})
	}
	res := say(t, a, "report", accPlayer, map[string]any{"text": " he is\ncheating\u202e ", "nearby": near})
	if !res.OK {
		t.Fatalf("report: %+v", res)
	}
	list, err := a.Reports("s1", "all")
	if err != nil || len(list) != 1 {
		t.Fatalf("reports: %v %v", list, err)
	}
	r := list[0]
	if r.ID != res.Data.(map[string]string)["reportId"] || r.Name != "Ann" || r.Text != "he is cheating" || r.Status != "open" || r.AccountID != accPlayer {
		t.Fatalf("report = %+v", r)
	}
	if len(r.Nearby) != 5 || r.Nearby[0] != (players.ReportPlayer{AccountID: accMod, Name: "Mod", Distance: 12}) || r.Nearby[1].Distance != 0 || len(r.Nearby[1].Name) != 64 || r.Nearby[2].Distance != maxNearbyDistance {
		t.Fatalf("nearby = %+v", r.Nearby)
	}
	// Both logs have it, without its text; the audit entry can't pass for a panel user.
	if l := a.Players.LogTail("s1", players.LogQuery{Limit: 1}); l[0].Action != "report" || l[0].ActorID != accPlayer || strings.Contains(l[0].Detail, "cheating") {
		t.Errorf("log = %+v", l)
	}
	if e := a.Store.AuditTail(1); e[0].Action != "report" || e[0].User != "player Ann" || strings.Contains(fmt.Sprint(e[0].Detail), "cheating") {
		t.Errorf("audit = %+v", e)
	}
	// Five open reports per account.
	for range 4 {
		if res := say(t, a, "report", accPlayer, args("again and again")); !res.OK {
			t.Fatalf("%+v", res)
		}
	}
	// The sixth is refused with its own code, not the server-wide one, and claimed reports still count.
	if res := say(t, a, "report", accPlayer, args("again and again")); res.Code != "tooManyOpen" || res.Error != "You already have 5 reports waiting. You can send another when one is closed." {
		t.Fatalf("sixth: %+v", res)
	}
	if _, err := a.ClaimReport("s1", byOwner, r.ID); err != nil {
		t.Fatal(err)
	}
	setServer(t, a, func(sv *store.Server) { sv.NoticeLang = "tr" })
	if res := say(t, a, "report", accPlayer, args("again and again")); res.Code != "tooManyOpen" || res.Error != "Bekleyen 5 raporun var. Biri kapatılınca yenisini gönderebilirsin." {
		t.Fatalf("sixth, one claimed: %+v", res)
	}
	if _, err := a.CloseReport("s1", byOwner, r.ID, ""); err != nil {
		t.Fatal(err)
	}
	if res := say(t, a, "report", accPlayer, args("again and again")); !res.OK {
		t.Fatalf("after one was closed: %+v", res)
	}
	// A linked admin reports like anyone.
	joinAs(t, a, accMod, "Mod")
	if res := say(t, a, "report", accMod, args("something broke")); !res.OK {
		t.Fatalf("admin's report: %+v", res)
	}
	// 30 per server in ten minutes; refused ones didn't count.
	ok := 7
	for i := range 40 {
		acc := fmt.Sprintf("%032x", i+100)
		joinAs(t, a, acc, "P")
		res := say(t, a, "report", acc, args("hello there"))
		if res.OK {
			ok++
		} else if res.Code != "rateLimited" || !strings.Contains(res.Error, "This server got too many reports") {
			t.Fatalf("%+v", res)
		}
	}
	if ok != newReportsPerServer {
		t.Fatalf("%d reports taken", ok)
	}
}

// A report is in the server's player file once the player is told it was sent: a hard stop right after must not lose
// what the player log and the Discord message point at. One that can't be written isn't acknowledged, and the answer
// the player reads in chat names no file.
func TestReportIsSavedAtOnce(t *testing.T) {
	a := gameApp(t)
	a.Logf = t.Logf
	setServer(t, a, func(sv *store.Server) { sv.Reports = true })
	joinAs(t, a, accPlayer, "Ann")
	res := say(t, a, "report", accPlayer, map[string]any{"text": "he is cheating"})
	if !res.OK {
		t.Fatalf("report: %+v", res)
	}
	id := res.Data.(map[string]string)["reportId"]
	file := filepath.Join(a.DataDir, "players", "s1.json")
	raw, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(raw), `"`+id+`"`) {
		t.Fatalf("the report isn't on disk yet: %v\n%s", err, raw)
	}
	_ = events(a)
	// The file can't be replaced while a folder stands where its temporary copy goes.
	if err := os.MkdirAll(file+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	setServer(t, a, func(sv *store.Server) { sv.NoticeLang = "de" })
	res = say(t, a, "report", accPlayer, map[string]any{"text": "and again he is"})
	if res.OK || res.Code != "failed" || res.Error != gameTexts["de"]["reportFailed"] || strings.Contains(res.Error, "players") || strings.Contains(res.Error, a.DataDir) {
		t.Fatalf("unwritable: %+v", res)
	}
	if list, _ := a.Reports("s1", "all"); len(list) != 1 {
		t.Errorf("a report that wasn't saved is listed: %+v", list)
	}
	if got := events(a); len(got) != 0 {
		t.Errorf("a report that wasn't saved was announced: %+v", got)
	}
	if l := a.Players.LogTail("s1", players.LogQuery{}); len(l) != 2 || l[0].Action != "report" || l[0].Detail != id || l[1].Action != "join" {
		t.Errorf("log = %+v", l)
	}
}

// What a reader can't see is dropped from a report's text, and marks don't count towards its length; text that
// needs its accents keeps them.
func TestReportTextCleaning(t *testing.T) {
	for _, c := range []struct {
		in, want string
		shown    int
	}{
		{" he is\ncheating\u202e ", "he is cheating", 14},
		{"he\u200b is\ufeff che\u2060ating", "he is cheating", 14},
		{"\u200b\u200b\u200b\u200b\u200b\u200b", "", 0},
		{"Tiếng Việt: hắn gian lận", "Tiếng Việt: hắn gian lận", 24},
		{"ha\u0306\u0301n gian la\u0323\u0302n", "ha\u0306\u0301n gian la\u0323\u0302n", 12},
		{"z" + strings.Repeat("\u0335", 30) + "algo", "z" + strings.Repeat("\u0335", maxMarks) + "algo", 5},
		{"z" + strings.Repeat("\u0335\u200d", 30) + "algo", "z" + strings.Repeat("\u0335", maxMarks) + "algo", 5},
		{"سلام\u200cعلیکم", "سلامعلیکم", 9},
	} {
		got := oneLine(c.in)
		if got != c.want || shownLen(got) != c.shown {
			t.Errorf("%q: %q with %d characters shown, want %q with %d", c.in, got, shownLen(got), c.want, c.shown)
		}
	}
}

func TestReportHandling(t *testing.T) {
	a := gameApp(t)
	setServer(t, a, func(sv *store.Server) { sv.Reports, sv.NoticeLang = true, "de" })
	_ = a.Store.Update(func(st *store.State) error { st.Users[1].Permissions = []string{"players.reports"}; return nil })
	joinAs(t, a, accPlayer, "Ann")
	joinAs(t, a, accMod, "Mod")
	joinAs(t, a, accOther, "Other")
	id := say(t, a, "report", accPlayer, map[string]any{"text": "he is cheating"}).Data.(map[string]string)["reportId"]
	arg := map[string]string{"reportId": id, "outcome": "warned him"}
	if res := say(t, a, "report.claim", accOther, arg); res.Code != "forbidden" {
		t.Fatalf("another server's admin: %+v", res)
	}
	if res, _ := a.BridgeCall(testKey, "report.claim", CallActor{Script: "x"}, nil); res.Code != "forbidden" {
		t.Fatalf("script: %+v", res)
	}
	_ = a.game.takeCommands("s1")
	res := say(t, a, "report.claim", accMod, arg)
	if !res.OK || res.Data.(map[string]any)["report"].(players.Report).ClaimedBy != "mod" {
		t.Fatalf("claim: %+v", res)
	}
	cmds := a.game.takeCommands("s1")
	if len(cmds) != 1 || cmds[0].Type != "tell" || cmds[0].AccountID != accPlayer || cmds[0].Text != "mod kümmert sich um deine Meldung." || cmds[0].ReportID != id || cmds[0].Event != "claimed" || cmds[0].Source != "game" {
		t.Fatalf("commands = %+v", cmds)
	}
	raw, _ := json.Marshal(cmds[0])
	if strings.Contains(string(raw), `"reason"`) {
		t.Errorf("tell carries a reason: %s", raw)
	}
	if res := say(t, a, "report.claim", accMod, arg); !res.OK || len(a.game.takeCommands("s1")) != 0 {
		t.Fatalf("claiming your own again: %+v", res)
	}
	if r, err := a.ClaimReport("s1", byOwner, id); err != nil || r.ClaimedBy != "owner" || len(a.game.takeCommands("s1")) != 1 {
		t.Fatalf("take over: %+v %v", r, err)
	}
	if res := say(t, a, "lists", accMod, nil); !res.OK || *res.Data.(ListsData).Reports != (ReportsInfo{On: true, Open: 1}) || res.Data.(ListsData).Bans != nil {
		t.Fatalf("lists: %+v", res)
	}
	// The player hears it's closed, not the outcome.
	if res := say(t, a, "report.close", accMod, arg); !res.OK {
		t.Fatalf("close: %+v", res)
	}
	cmds = a.game.takeCommands("s1")
	if len(cmds) != 1 || cmds[0].Event != "closed" || strings.Contains(fmt.Sprintf("%+v", cmds[0]), "warned him") {
		t.Fatalf("close commands = %+v", cmds)
	}
	for _, c := range []struct {
		op   string
		args map[string]string
		code string
	}{
		{"report.close", arg, "invalid"},
		{"report.claim", arg, "invalid"},
		{"report.close", map[string]string{"reportId": "nope"}, "notFound"},
		{"report.close", map[string]string{"reportId": id, "outcome": strings.Repeat("x", 201)}, "invalid"},
		{"reports", map[string]string{"status": "some"}, "invalid"},
		{"reports", map[string]string{"status": "closed"}, ""},
		{"report.reopen", arg, ""},
		{"report.reopen", arg, "invalid"},
	} {
		if res := say(t, a, c.op, accMod, c.args); res.OK != (c.code == "") || res.Code != c.code {
			t.Errorf("%s %v: %+v", c.op, c.args, res)
		}
	}
	// Nobody to tell once the player left.
	report(t, a, `{"type":"leave","accountId":"`+accPlayer+`","name":"Ann"}`)
	if _, err := a.CloseReport("s1", byOwner, id, ""); err != nil || len(a.game.takeCommands("s1")) != 0 {
		t.Fatalf("close while the player is away: %v", err)
	}
	var got []string
	for _, e := range a.Players.LogTail("s1", players.LogQuery{}) {
		if strings.HasPrefix(e.Action, "report") {
			got = append(got, e.Action)
		}
	}
	if strings.Join(got, ",") != "report.close,report.reopen,report.close,report.claim,report.claim,report" {
		t.Errorf("log = %v", got)
	}
}

func TestNotes(t *testing.T) {
	a := gameApp(t)
	joinAs(t, a, accMod, "Mod")
	joinAs(t, a, accOwner, "Owner")
	add := func(acc, text string) CallResult {
		return say(t, a, "note.add", accMod, map[string]string{"accountId": acc, "text": text})
	}
	for _, c := range []struct{ name, acc, text, code string }{
		{"empty", accPlayer, " \n ", "invalid"},
		{"too long", accPlayer, strings.Repeat("x", 501), "invalid"},
		{"bad account", "nope", "x", "invalid"},
		{"someone above them", accOwner, "x", "protected"},
	} {
		if res := add(c.acc, c.text); res.Code != c.code {
			t.Errorf("%s: %+v", c.name, res)
		}
	}
	res := add(accPlayer, " two\nlines ")
	if !res.OK {
		t.Fatalf("%+v", res)
	}
	mine := res.Data.(map[string]any)["note"].(players.Note)
	if mine.Text != "two\nlines" || mine.By != "mod" {
		t.Fatalf("note = %+v", mine)
	}
	theirs, err := a.AddNote("s1", byOwner, accPlayer, "from the owner")
	if err != nil {
		t.Fatal(err)
	}
	aboutOwner, err := a.AddNote("s1", byOwner, accOwner, "myself")
	if err != nil {
		t.Fatal(err)
	}
	kick, ban := []string{"players.kick"}, []string{"players.ban"}
	for _, c := range []struct {
		name string
		set  []string
		acc  string
		note string
		want error
	}{
		{"someone else's with players.kick", kick, accPlayer, theirs.ID, ErrNoteOwner},
		{"your own without players.kick", []string{"players.view"}, accPlayer, mine.ID, ErrNoteOwner},
		{"another player's page", kick, accOther, mine.ID, store.ErrNotFound},
		{"about someone above them", ban, accOwner, aboutOwner.ID, ErrProtected},
		{"your own", kick, accPlayer, mine.ID, nil},
		{"gone", kick, accPlayer, mine.ID, store.ErrNotFound},
		{"anyone's with players.ban", ban, accPlayer, theirs.ID, nil},
	} {
		if _, err := a.RemoveNote("s1", byMod, c.set, c.acc, c.note); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// history has them for users who may look at players; the logs don't have the text.
	if res := say(t, a, "history", accOwner, map[string]string{"accountId": accOwner}); len(res.Data.(HistoryData).Notes) != 1 {
		t.Errorf("history = %+v", res)
	}
	for _, e := range a.Players.LogTail("s1", players.LogQuery{}) {
		if strings.HasPrefix(e.Action, "note.") && e.Detail != "" {
			t.Errorf("log entry %+v", e)
		}
	}
	for _, e := range a.Store.AuditTail(50) {
		if strings.HasPrefix(e.Action, "note.") && strings.Contains(fmt.Sprint(e.Detail), "lines") {
			t.Errorf("audit entry %+v", e)
		}
	}
	for range players.MaxNotesPerPlayer {
		_, err = a.AddNote("s1", byOwner, accPlayer, "x")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.AddNote("s1", byOwner, accPlayer, "x"); !IsInput(err) || !strings.Contains(err.Error(), "Remove one") {
		t.Fatalf("over the cap: %v", err)
	}
}

func TestAutoBan(t *testing.T) {
	day := 24 * time.Hour
	warned := func(ago ...time.Duration) (out []players.Warning) {
		for i, d := range ago {
			out = append(out, players.Warning{ID: fmt.Sprint("old", i), AccountID: accPlayer, Reason: "old", By: "owner", At: time.Now().Add(-d)})
		}
		return out
	}
	cases := []struct {
		name string
		rule store.AutoBan
		old  []players.Warning
		bans []players.Ban
		want bool
	}{
		{"off", store.AutoBan{}, warned(day, day, day), nil, false},
		{"not enough", store.AutoBan{Warnings: 3}, warned(day), nil, false},
		{"reached", store.AutoBan{Warnings: 3, Hours: 24}, warned(2*day, day), nil, true},
		{"past it", store.AutoBan{Warnings: 2}, warned(3*day, 2*day, day), nil, true},
		{"outside the window", store.AutoBan{Warnings: 3, Days: 7}, warned(8*day, day), nil, false},
		{"inside the window", store.AutoBan{Warnings: 3, Days: 7}, warned(6*day, day), nil, true},
		{"ever", store.AutoBan{Warnings: 3}, warned(900*day, 800*day), nil, true},
		{"the last ban resets it", store.AutoBan{Warnings: 3}, warned(5*day, 4*day), []players.Ban{{ID: "b1", AccountID: accPlayer, At: time.Now().Add(-3 * day), Until: time.Now().Add(-2 * day)}}, false},
		{"a lifted one too", store.AutoBan{Warnings: 3}, warned(5*day, 4*day), []players.Ban{{ID: "b1", AccountID: accPlayer, At: time.Now().Add(-3 * day), LiftedAt: time.Now().Add(-3 * day)}}, false},
		{"warnings after it count", store.AutoBan{Warnings: 2}, warned(5*day, day), []players.Ban{{ID: "b1", AccountID: accPlayer, At: time.Now().Add(-3 * day), LiftedAt: time.Now().Add(-3 * day)}}, true},
		{"already banned for longer", store.AutoBan{Warnings: 2, Hours: 1}, warned(day), []players.Ban{{ID: "b1", AccountID: accPlayer, At: time.Now().Add(-3 * day)}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := gameApp(t)
			setServer(t, a, func(sv *store.Server) { sv.AutoBan = c.rule })
			_ = a.Players.Update("s1", func(b *players.Book) error { b.Warnings, b.Bans = c.old, c.bans; return nil })
			w, err := a.WarnPlayer("s1", byMod, accPlayer, "rdm")
			if err != nil || (w.Ban != nil) != c.want {
				t.Fatalf("banned %v, %v", w.Ban, err)
			}
			_ = a.Players.Read("s1", func(b *players.Book) {
				if len(b.Warnings) != len(c.old)+1 {
					t.Error("the warning wasn't stored")
				}
				n := len(c.bans)
				if c.want {
					n++
				}
				if len(b.Bans) != n {
					t.Errorf("%d bans", len(b.Bans))
				}
				// Only the ban the rule made is marked as automatic.
				for i, x := range b.Bans {
					if x.Auto != (c.want && i == len(b.Bans)-1) {
						t.Errorf("ban %d: auto %v", i, x.Auto)
					}
				}
			})
		})
	}
}

// A ban the warning rule made is stored as automatic and written to the player log with a marker the panel reads; a
// ban someone chose has neither, whoever made it.
func TestAutomaticBanIsMarked(t *testing.T) {
	a := gameApp(t)
	logged := func() string {
		t.Helper()
		for _, e := range a.Players.LogTail("s1", players.LogQuery{}) {
			if e.Action == "ban" {
				return e.Detail
			}
		}
		t.Fatal("no ban in the player log")
		return ""
	}
	last := func() (ban players.Ban) {
		_ = a.Players.Read("s1", func(b *players.Book) { ban = b.Bans[len(b.Bans)-1] })
		return ban
	}
	for _, c := range []struct {
		hours  int
		detail string
	}{
		{24, "24h, automatic: 2 warnings: second"},
		{0, "permanent, automatic: 2 warnings: second"},
	} {
		setServer(t, a, func(sv *store.Server) { sv.AutoBan = store.AutoBan{Warnings: 2, Hours: c.hours} })
		if _, err := a.WarnPlayer("s1", byMod, accPlayer, "first"); err != nil {
			t.Fatal(err)
		}
		w, err := a.WarnPlayer("s1", byMod, accPlayer, "second")
		if err != nil || w.Ban == nil || !w.Ban.Auto {
			t.Fatalf("%d hours: %+v, %v", c.hours, w.Ban, err)
		}
		if ban := last(); !ban.Auto || ban.By != "mod" || ban.ID != w.Ban.ID {
			t.Errorf("%d hours: stored %+v", c.hours, ban)
		}
		if got := logged(); got != c.detail {
			t.Errorf("%d hours: the player log says %q, want %q", c.hours, got, c.detail)
		}
		if _, err := a.LiftBan("s1", byOwner, w.Ban.ID); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(a.DataDir, "players", "s1.json"))
	if err != nil || strings.Count(string(raw), `"auto":true`) != 2 {
		t.Fatalf("players file: %v\n%s", err, raw)
	}
	// A ban by hand.
	ban, err := a.BanPlayer("s1", byOwner, BanInput{AccountID: accOther, Reason: "cheats", Hours: 24})
	if err != nil || ban.Auto || last().Auto {
		t.Fatalf("%+v, %v", ban, err)
	}
	if got := logged(); got != "24h: cheats" {
		t.Errorf("the player log says %q", got)
	}
	raw, _ = os.ReadFile(filepath.Join(a.DataDir, "players", "s1.json"))
	if strings.Count(string(raw), `"auto"`) != 2 {
		t.Errorf("a ban by hand is written with the field:\n%s", raw)
	}
}

func TestAutoBanResult(t *testing.T) {
	a := gameApp(t)
	setServer(t, a, func(sv *store.Server) {
		sv.AutoBan, sv.NoticeLang = store.AutoBan{Warnings: 2, Days: 30, Hours: 48}, "tr"
	})
	joinAs(t, a, accPlayer, "Ann")
	joinAs(t, a, accMod, "Mod")
	joinAs(t, a, accOwner, "Owner")
	// The mod can't ban, and still can't touch the owner: the warning itself is refused, so nothing counts.
	if res := say(t, a, "ban", accMod, map[string]string{"accountId": accPlayer, "reason": "x"}); res.Code != "forbidden" {
		t.Fatalf("the mod may ban: %+v", res)
	}
	for range 3 {
		if res := say(t, a, "warn", accMod, map[string]string{"accountId": accOwner, "reason": "x"}); res.Code != "protected" {
			t.Fatalf("warned the owner: %+v", res)
		}
	}
	first := say(t, a, "warn", accMod, map[string]string{"accountId": accPlayer, "reason": "rdm"})
	if d := first.Data.(map[string]any); d["banned"] != false || d["until"] != "" {
		t.Fatalf("first: %+v", first)
	}
	_ = a.game.takeCommands("s1")
	_ = events(a)
	second := say(t, a, "warn", accMod, map[string]string{"accountId": accPlayer, "reason": "{count} again"})
	d := second.Data.(map[string]any)
	if !second.OK || d["banned"] != true || d["until"] == "" || d["warnId"] == "" || d["banReason"] != "2 uyarı: {count} again" {
		t.Fatalf("second: %+v", second)
	}
	var ban players.Ban
	_ = a.Players.Read("s1", func(b *players.Book) { ban, _ = b.BanOf(accPlayer, time.Now()) })
	if ban.ID != d["banId"] || ban.By != "mod" || ban.IDs != (players.IDs{}) || ban.Name != "Ann" || ban.Until.Sub(ban.At) != 48*time.Hour {
		t.Fatalf("ban = %+v", ban)
	}
	cmds := a.game.takeCommands("s1")
	if len(cmds) != 2 || cmds[0].Type != "warn" || cmds[1].Type != "kick" || cmds[1].Ban == nil || !cmds[1].Ban.Auto || cmds[1].Source != "game" {
		t.Fatalf("commands = %+v", cmds)
	}
	if l := a.Players.LogTail("s1", players.LogQuery{Limit: 1})[0]; l.Action != "ban" || l.Actor != "mod" || l.Detail != "48h, automatic: 2 uyarı: {count} again" {
		t.Errorf("log = %+v", l)
	}
	if e := a.Store.AuditTail(1)[0]; e.Action != "player.ban" || e.Detail["automatic"] != "true" || e.Detail["via"] != "game" {
		t.Errorf("audit = %+v", e)
	}
	if ev := events(a); len(ev) != 2 || ev[0].Kind != "player.warn" || ev[1].Kind != "player.ban" || ev[1].Phrase != "player.ban.auto" {
		t.Errorf("events = %+v", ev)
	}
	// A long last reason is cut to what a ban's reason may hold; a script's warnings count too.
	acc := accViewer[:31] + "0"
	for range 2 {
		w, err := a.WarnPlayer("s1", ScriptActor("anticheat"), acc, strings.Repeat("r", 200))
		if err != nil {
			t.Fatal(err)
		}
		if w.Ban != nil && (len([]rune(w.Ban.Reason)) != players.MaxReason || w.Ban.By != "script anticheat") {
			t.Fatalf("ban = %+v", w.Ban)
		}
		first.OK = w.Ban != nil
	}
	if !first.OK {
		t.Error("the script's second warning didn't ban")
	}
}

func TestSyncModeration(t *testing.T) {
	a := gameApp(t)
	sync := func() Sync {
		t.Helper()
		s, err := a.BuildSync(server(t, a, "s1"), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := sync()
	raw, _ := json.Marshal(s)
	for _, want := range []string{`"queue":{"on":false,"slots":0,"reserved":0,"max":300,"priority":[]}`, `"reports":{"on":false,"command":"report"}`, `"presets":[]`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("%s not in %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "autoBan") {
		t.Error("the automatic ban text is in the sync")
	}
	prev := s.Rev
	step := func(name string, change func()) Sync {
		t.Helper()
		change()
		x := sync()
		if x.Rev == prev || x.Rev != sync().Rev {
			t.Fatalf("%s: rev %s after %s", name, x.Rev, prev)
		}
		prev = x.Rev
		return x
	}
	// The queue stays off until the slots are known, and one slot always stays open to everyone.
	step("queue without slots", func() {
		setServer(t, a, func(sv *store.Server) { sv.Queue = store.Queue{On: true, Reserved: 8, Max: 20} })
	})
	if x := sync(); x.Queue.On || x.Queue.Slots != 0 {
		t.Fatalf("queue = %+v", x.Queue)
	}
	cfg := filepath.Join(server(t, a, "s1").Dir, "server.json")
	x := step("slots", func() { _ = os.WriteFile(cfg, []byte(`{"maxplayers":4}`), 0o600) })
	if !x.Queue.On || x.Queue.Slots != 4 || x.Queue.Reserved != 3 || x.Queue.Max != 20 {
		t.Fatalf("queue = %+v", x.Queue)
	}
	x = step("priority", func() {
		for _, acc := range []string{accPlayer, accOther, accMod} {
			if err := a.AddPriority("s1", byOwner, acc, "", ""); err != nil {
				t.Fatal(err)
			}
		}
	})
	if !slices.Equal(x.Queue.Priority, []string{accPlayer, accMod, accOther}) {
		t.Fatalf("priority = %v", x.Queue.Priority)
	}
	step("priority removed", func() { _ = a.RemovePriority("s1", byOwner, accMod) })
	if err := a.RemovePriority("s1", byOwner, accMod); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removed twice: %v", err)
	}
	x = step("reports", func() {
		setServer(t, a, func(sv *store.Server) { sv.Reports, sv.ReportCommand = true, "ihbar" })
	})
	if x.Reports != (SyncReports{On: true, Command: "ihbar"}) {
		t.Fatalf("reports = %+v", x.Reports)
	}
	x = step("presets", func() {
		if _, err := a.SavePresets("owner", []store.Preset{{Label: "B", Reason: "b", Action: "ban", Hours: 24}, {Label: "A", Reason: "a", Action: "warn"}}); err != nil {
			t.Fatal(err)
		}
	})
	if len(x.Presets) != 2 || x.Presets[0].Label != "B" || x.Presets[0].ID == "" {
		t.Fatalf("presets = %+v", x.Presets)
	}
	// Every language has every text, with the same placeholders.
	holders := func(s string) string {
		var out []string
		for _, w := range []string{"{reason}", "{until}", "{by}", "{position}", "{total}", "{command}", "{name}", "{count}"} {
			if strings.Contains(s, w) {
				out = append(out, w)
			}
		}
		return strings.Join(out, "")
	}
	for _, lang := range NoticeLangs {
		if len(gameTexts[lang]) != len(gameTexts["en"]) || holders(autoBanTexts[lang]) != "{reason}{count}" {
			t.Errorf("%s: %d texts, automatic ban %q", lang, len(gameTexts[lang]), autoBanTexts[lang])
		}
		for k, en := range gameTexts["en"] {
			if v := gameTexts[lang][k]; v == "" || holders(v) != holders(en) {
				t.Errorf("%s %s: %q", lang, k, v)
			}
		}
	}
	for _, k := range []string{"queueWait", "queueFull", "reportSent", "reportClaimed", "reportClosed", "reportTooShort", "reportTooMany", "reportTooManyOpen", "reportFailed", "reportUsage", "reportAlert"} {
		if gameTexts["en"][k] == "" {
			t.Errorf("no text %s", k)
		}
	}
}

func TestConfigSlots(t *testing.T) {
	dir := t.TempDir()
	if n := configSlots(dir, "arcane-mp"); n != 0 {
		t.Fatalf("no file: %d", n)
	}
	for _, c := range []struct {
		raw, game string
		want      int
	}{
		{`{"maxplayers":64}`, "arcane-mp", 64},
		{`{"maxplayers":64.0}`, "arcane-mp", 64},
		{`{"maxplayers":6.4e1}`, "arcane-mp", 64},
		{"\xef\xbb\xbf" + `{"maxplayers":5}`, "arcane-mp", 5},
		{`{"maxplayers":500}`, "arcane-mp", 128}, // the game runs with 128 then
		{`{"maxplayers":500}`, "mafia2-online", 500},
		{`{"maxplayers":1e300}`, "mafia2-online", anySlots},
		{`{"maxplayers":0}`, "arcane-mp", 0},
		{`{"maxplayers":-5}`, "arcane-mp", 0},
		{`{"maxplayers":"64"}`, "arcane-mp", 0}, // the game won't start with it
		{`{"maxplayers":null}`, "arcane-mp", 0},
		{`{"MaxPlayers":64}`, "arcane-mp", 0}, // keys are case-sensitive
		{`{"port":1}`, "arcane-mp", 0},
		{`{`, "arcane-mp", 0},
	} {
		_ = os.WriteFile(filepath.Join(dir, "server.json"), []byte(c.raw), 0o600)
		if n := configSlots(dir, c.game); n != c.want {
			t.Errorf("%s: %d, want %d", c.raw, n, c.want)
		}
	}
}

// A server's slots are read again at every start.
func TestSlotsReadAtStart(t *testing.T) {
	a := gameApp(t)
	t.Cleanup(a.Proc("s1").CloseLog)
	sv := server(t, a, "s1")
	exe := filepath.Join(sv.Dir, "ArcaneMPServer")
	for _, n := range []string{exe, exe + ".exe"} {
		_ = os.WriteFile(n, []byte("x"), 0o700)
	}
	for _, n := range []int{10, 20} {
		_ = os.WriteFile(filepath.Join(sv.Dir, "server.json"), []byte(fmt.Sprintf(`{"maxplayers":%d}`, n)), 0o600)
		if _, err := a.spec("s1"); err != nil {
			t.Fatal(err)
		}
		if a.game.slots["s1"] != n {
			t.Fatalf("slots = %d, want %d", a.game.slots["s1"], n)
		}
	}
	if a.Proc("s1").Status().State != supervisor.Stopped {
		t.Fatal("started")
	}
}

func TestQueueReport(t *testing.T) {
	a := gameApp(t)
	view := func() QueueView {
		t.Helper()
		v, err := a.QueueOf(server(t, a, "s1"))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := view(); v.On || !v.Supported || v.Waiting == nil || v.Priority == nil {
		t.Fatalf("%+v", v)
	}
	setServer(t, a, func(sv *store.Server) { sv.Queue.On = true })
	since := time.Now().Add(-time.Minute).UTC().Truncate(time.Millisecond)
	report(t, a, fmt.Sprintf(`{"type":"queue","total":70,"waiting":[
		{"accountId":"%s","name":"Ann\n","position":1,"priority":true,"since":%q},
		{"accountId":"%s","name":"Again","position":2,"since":0},
		{"accountId":"nope","name":"X","position":2},
		{"accountId":"%s","name":"Zero","position":0},
		"junk",
		{"accountId":"%s","name":"Bob","position":3,"since":%d},
		{"accountId":"%s","name":"Cid","position":4,"since":"2999-01-01T00:00:00Z"}]}`,
		accPlayer, since.Format(time.RFC3339Nano), accPlayer, accViewer, accMod, since.UnixMilli(), accOther))
	v := view()
	if len(v.Waiting) != 3 || v.Total != 70 || v.Waiting[0].Name != "Ann" || !v.Waiting[0].Priority || !v.Waiting[0].Since.Equal(since) || !v.Waiting[1].Since.Equal(since) || v.Waiting[2].Since.After(time.Now()) {
		t.Fatalf("queue = %+v", v)
	}
	var rows []string
	for i := range 80 {
		rows = append(rows, fmt.Sprintf(`{"accountId":"%032x","name":"P","position":%d}`, i+1, i+1))
	}
	report(t, a, `{"type":"queue","total":80,"waiting":[`+strings.Join(rows, ",")+`]}`)
	if v := view(); len(v.Waiting) != maxQueueRows || v.Total != 80 {
		t.Fatalf("%d rows of %d", len(v.Waiting), v.Total)
	}
	// Nothing is shown while the queue or the resource is off, nor after a restart of the resource or the server.
	setServer(t, a, func(sv *store.Server) { sv.NoticesOff = true })
	if v := view(); len(v.Waiting) != 0 || v.Total != 0 {
		t.Fatal("resource off")
	}
	setServer(t, a, func(sv *store.Server) { sv.NoticesOff = false })
	report(t, a, `{"type":"hello","caps":{"connecting":false}}`)
	if v := view(); len(v.Waiting) != 0 || v.Supported {
		t.Fatalf("after hello: %+v", v)
	}
	report(t, a, `{"type":"queue","total":1,"waiting":[`+rows[0]+`]}`)
	a.gameStopped("s1")
	report(t, a, `{"type":"queue","total":1,"waiting":[`+rows[0]+`]}`)
	if v := view(); len(v.Waiting) != 0 {
		t.Fatal("a late report brought the queue back")
	}
}

func TestSavePresets(t *testing.T) {
	a := gameApp(t)
	ok := store.Preset{Label: "Cheats", Reason: "Cheating", Action: "ban", Hours: 0}
	many := slices.Repeat([]store.Preset{ok}, store.MaxPresets+1)
	for _, c := range []struct {
		name string
		in   []store.Preset
	}{
		{"too many", many},
		{"no label", []store.Preset{{Reason: "x", Action: "warn"}}},
		{"long label", []store.Preset{{Label: strings.Repeat("x", 41), Reason: "x", Action: "warn"}}},
		{"no reason", []store.Preset{{Label: "x", Action: "warn"}}},
		{"long reason", []store.Preset{{Label: "x", Reason: strings.Repeat("x", 201), Action: "warn"}}},
		{"action", []store.Preset{{Label: "x", Reason: "x", Action: "freeze"}}},
		{"hours", []store.Preset{{Label: "x", Reason: "x", Action: "ban", Hours: 8761}}},
		{"negative hours", []store.Preset{{Label: "x", Reason: "x", Action: "ban", Hours: -1}}},
	} {
		if _, err := a.SavePresets("owner", c.in); !IsInput(err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	list, err := a.SavePresets("owner", []store.Preset{ok, {Label: "Afk", Reason: "Afk", Action: "kick", Hours: 5}, {ID: "../x", Label: "C", Reason: "c", Action: "warn"}})
	if err != nil || len(list) != 3 || list[1].Hours != 0 || !presetID(list[0].ID) || !presetID(list[2].ID) {
		t.Fatalf("%+v %v", list, err)
	}
	// Known ids stay, a repeated one is replaced.
	again, err := a.SavePresets("owner", []store.Preset{list[1], list[0], list[0]})
	if err != nil || again[0].ID != list[1].ID || again[1].ID != list[0].ID || again[2].ID == list[0].ID {
		t.Fatalf("%+v %v", again, err)
	}
	if e := a.Store.AuditTail(1)[0]; e.Action != "presets.save" || e.Detail["count"] != "3" {
		t.Errorf("audit = %+v", e)
	}
	if list, err := a.SavePresets("owner", nil); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("clearing: %v %v", list, err)
	}
}

// text is everything a Discord message says, in both languages.
func text(e notify.Event) string {
	en, _ := json.Marshal(notify.Message(e, "en", "Panel", "https://p.example"))
	tr, _ := json.Marshal(notify.Message(e, "tr", "Panel", "https://p.example"))
	var out strings.Builder
	for _, b := range [][]byte{en, tr} {
		s := string(b)
		for from, to := range map[string]string{`\u003c`: "<", `\u003e`: ">", `\u0026`: "&"} {
			s = strings.ReplaceAll(s, from, to)
		}
		out.WriteString(s)
	}
	return out.String()
}

func TestModerationMessages(t *testing.T) {
	a := gameApp(t)
	setServer(t, a, func(sv *store.Server) { sv.Reports = true })
	const steam, discord, hw = "76561198000000001", "555000111222333444", "hw-secret-1"
	name := "**Ann** <@1>"
	raw, _ := json.Marshal(map[string]string{"type": "join", "accountId": accPlayer, "name": name, "steamId": steam, "discordId": discord, "hardwareId": hw})
	report(t, a, string(raw))
	_ = events(a)

	if err := a.KickPlayer("s1", byOwner, accPlayer, "@everyone [x](https://a.b)"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WarnPlayer("s1", ScriptActor("anticheat"), accPlayer, "speed"); err != nil {
		t.Fatal(err)
	}
	ban, err := a.BanPlayer("s1", byOwner, BanInput{AccountID: accPlayer, Reason: "cheats", Hours: 72, Idents: []players.IdentRef{{Kind: "steamId", Value: steam}, {Kind: "hardwareId", Value: hw}}})
	if err != nil {
		t.Fatal(err)
	}
	evade := `{"type":"rejected","accountId":"` + accOther + `","name":"Ann2","steamId":"` + steam + `","why":"ban","banId":"` + ban.ID + `","matchedBy":"steamId"}`
	report(t, a, evade, evade, evade)
	report(t, a, strings.ReplaceAll(evade, accOther, accNew)) // another account
	report(t, a, `{"type":"rejected","accountId":"`+accPlayer+`","name":"Ann","why":"ban","banId":"`+ban.ID+`","matchedBy":"accountId"}`)
	if _, err := a.LiftBan("s1", byOwner, ban.ID); err != nil {
		t.Fatal(err)
	}
	if res := say(t, a, "report", accPlayer, map[string]any{"text": "**he** did it", "nearby": []map[string]any{{"accountId": accMod, "name": "`Mod`", "distance": 3}, {"accountId": accOther, "name": accOther, "distance": 4}}}); !res.OK {
		t.Fatalf("%+v", res)
	}
	// The name typed for an unknown player may be the account ID itself.
	if _, err := a.BanPlayer("s1", byOwner, BanInput{AccountID: accNew, Name: accNew, Reason: "x"}); err != nil {
		t.Fatal(err)
	}

	got := events(a)
	want := []struct {
		kind, view string
		has        []string
	}{
		{"player.kick", "log", []string{`\\*\\*Ann\\*\\* \\<@1\\>`, "**By:** owner", `@everyone \\[x\\]\\(https\\://a\\.b\\)`}},
		{"player.warn", "log", []string{"**By:** script anticheat", "**Reason:** speed"}},
		{"player.ban", "bans", []string{"**Length:** 3 days", "**Süre:** 3 gün", "**Until:** ", "cheats"}},
		{"player.evade", "log", []string{"Ann2 may be evading a ban", "**What matched:** Steam ID", `**Banned player:** \\*\\*Ann`}},
		{"player.evade", "log", nil},
		{"player.unban", "bans", []string{"**Reason of the ban:** cheats"}},
		{"report.new", "reports", []string{`**Report:** \\*\\*he\\*\\* did it`, "**Players nearby:** \\\\`Mod\\\\`"}},
		{"player.ban", "bans", []string{"an unknown player was banned", "**Length:** Permanent"}},
	}
	if len(got) != len(want) {
		t.Fatalf("%d events: %+v", len(got), got)
	}
	for i, w := range want {
		e, s := got[i], text(got[i])
		if e.Kind != w.kind || e.ServerID != "s1" || e.Link != "/servers/s1/players?view="+w.view {
			t.Errorf("event %d = %+v", i, e)
		}
		for _, h := range w.has {
			if !strings.Contains(s, h) {
				t.Errorf("%s: no %q in %s", e.Kind, h, s)
			}
		}
		for _, id := range []string{accPlayer, accOther, accMod, accNew, steam, discord, hw, ban.ID} {
			if strings.Contains(s, id) {
				t.Errorf("%s: the message has the ID %s", e.Kind, id)
			}
		}
	}
	// Only webhooks that picked an event get it.
	if wants(store.Webhook{Enabled: true, Events: []string{"alert", "server.crash"}}, got[0]) || !wants(store.Webhook{Enabled: true, Events: []string{"player.kick"}}, got[0]) {
		t.Error("wants")
	}
}

const accNew = "ffffffffffffffffffffffffffffff01"

func TestEvadeThrottle(t *testing.T) {
	var h gameHub
	now := time.Now()
	for _, c := range []struct {
		key  string
		at   time.Duration
		want bool
	}{{"s1|a", 0, true}, {"s1|a", 9 * time.Minute, false}, {"s2|a", 9 * time.Minute, true}, {"s1|a", 10 * time.Minute, true}, {"s1|a", 11 * time.Minute, false}} {
		if got := h.mayTellEvade(c.key, now.Add(c.at)); got != c.want {
			t.Errorf("%s after %v: %v", c.key, c.at, got)
		}
	}
	for i := range maxEvaded + 50 {
		h.mayTellEvade(fmt.Sprint(i), now.Add(12*time.Minute))
	}
	if len(h.evaded) > maxEvaded {
		t.Fatalf("%d remembered", len(h.evaded))
	}
	if !h.mayTellEvade("later", now.Add(time.Hour)) || len(h.evaded) != 1 {
		t.Fatalf("old ones kept: %d", len(h.evaded))
	}
}
