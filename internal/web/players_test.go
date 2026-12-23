package web

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/app"
	"github.com/heylatch/latchadmin/internal/auth"
	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
)

const (
	accOwner  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	accMod    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	accOther  = "cccccccccccccccccccccccccccccccc"
	accPlayer = "0123456789abcdef0123456789abcdef"
)

var bridgeKey = strings.Repeat("k1", 32)

// testPanel is a panel with server s1 (key bridgeKey) and s2, and users: owner (everything, linked), mod (players.kick
// on s1, linked), other (players.ban on s2 only, linked) and fresh (everything, not linked).
func testPanel(t *testing.T) *Server {
	t.Helper()
	a, err := app.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := secret.Seal(bridgeKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Update(func(st *store.State) error {
		st.Servers = append(st.Servers, store.Server{ID: "s1", Name: "Main", Game: "arcane-mp", Dir: t.TempDir(), BridgeKey: sealed},
			store.Server{ID: "s2", Name: "Other", Game: "arcane-mp", Dir: t.TempDir()})
		st.Users = append(st.Users,
			store.User{ID: "u1", Username: "owner", Permissions: []string{perms.All}, AllServers: true, GameAccountID: accOwner},
			store.User{ID: "u2", Username: "mod", Permissions: []string{"players.kick"}, Servers: []string{"s1"}, GameAccountID: accMod},
			store.User{ID: "u3", Username: "other", Permissions: []string{"players.ban"}, Servers: []string{"s2"}, GameAccountID: accOther},
			store.User{ID: "u4", Username: "fresh", Permissions: []string{perms.All}, AllServers: true},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Store.Update(func(st *store.State) error { st.Users[0].PasswordHash = hash; return nil })
	return New(a, nil)
}

const ownerPassword = "correct horse battery staple"

func bridgeReq(t *testing.T, h http.Handler, method, path, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

type callAnswer struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error string          `json:"error"`
	Code  string          `json:"code"`
}

func call(t *testing.T, h http.Handler, op, actor string, args any) callAnswer {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"op": op, "actor": map[string]string{"accountId": actor, "name": "P"}, "args": args})
	w := bridgeReq(t, h, "POST", "/bridge/call", bridgeKey, string(body))
	if w.Code != 200 {
		t.Fatalf("%s: status %d %s", op, w.Code, w.Body)
	}
	var out callAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBridgeAuth(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	wrong := strings.Repeat("x", 64)
	cases := []struct {
		name, method, path, key, body string
		want                          int
	}{
		{"poll no key", "GET", "/bridge/poll?v=2", "", "", 401},
		{"poll short key", "GET", "/bridge/poll?v=2", "short", "", 401},
		{"poll wrong key", "GET", "/bridge/poll?v=2", wrong, "", 401},
		{"v1 poll wrong key", "GET", "/bridge/poll", wrong, "", 401},
		{"report wrong key", "POST", "/bridge/report", wrong, `{"events":[]}`, 401},
		{"call wrong key", "POST", "/bridge/call", wrong, `{"op":"lists"}`, 401},
		{"report bad body", "POST", "/bridge/report", bridgeKey, `{"events":`, 400},
		{"report too big", "POST", "/bridge/report", bridgeKey, `{"events":["` + strings.Repeat("x", maxReportBody) + `"]}`, 413},
		{"call too big", "POST", "/bridge/call", bridgeKey, `{"op":"` + strings.Repeat("x", maxCallBody) + `"}`, 400},
		{"report ok", "POST", "/bridge/report", bridgeKey, `{"events":[{"type":"hello","caps":{"kick":true}}]}`, 204},
		{"poll v2 new rev", "GET", "/bridge/poll?v=2&rev=old", bridgeKey, "", 200},
	}
	for _, c := range cases {
		if w := bridgeReq(t, h, c.method, c.path, c.key, c.body); w.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, w.Body)
		}
	}
	var poll struct {
		Notices  []any `json:"notices"`
		Commands []any `json:"commands"`
		Sync     *struct {
			Rev     string `json:"rev"`
			MenuKey string `json:"menuKey"`
			Admins  []any  `json:"admins"`
		} `json:"sync"`
	}
	w := bridgeReq(t, h, "GET", "/bridge/poll?v=2&rev=old", bridgeKey, "")
	if err := json.Unmarshal(w.Body.Bytes(), &poll); err != nil || poll.Sync == nil || poll.Sync.MenuKey != "F10" || poll.Notices == nil || poll.Commands == nil || len(poll.Sync.Admins) != 2 {
		t.Fatalf("poll = %s", w.Body)
	}
	// The resource turned off: 410 everywhere, so it stops asking.
	_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = true; return nil })
	for _, c := range [][3]string{{"GET", "/bridge/poll?v=2", ""}, {"GET", "/bridge/poll", ""}, {"POST", "/bridge/report", `{"events":[]}`}, {"POST", "/bridge/call", `{"op":"lists"}`}} {
		if w := bridgeReq(t, h, c[0], c[1], bridgeKey, c[2]); w.Code != 410 {
			t.Errorf("%s %s with the resource off: %d", c[0], c[1], w.Code)
		}
	}
}

func TestBridgeCalls(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	bridgeReq(t, h, "POST", "/bridge/report", bridgeKey, `{"events":[{"type":"join","accountId":"`+accPlayer+`","name":"Ann","steamId":"765"}]}`)
	// A call is refused from someone the panel doesn't see on the server.
	if got := call(t, h, "lists", accOwner, nil); got.OK || got.Code != "notOnline" {
		t.Fatalf("offline actor: %+v", got)
	}
	join(t, h, accOwner, accMod, accOther)

	cases := []struct {
		name, op, actor string
		args            any
		ok              bool
		code            string
	}{
		{"unknown op", "format", accOwner, nil, false, "unknownOp"},
		{"no actor", "lists", "", nil, false, "invalid"},
		{"not linked", "kick", accPlayer, map[string]string{"accountId": accPlayer, "reason": "x"}, false, "notLinked"},
		{"mod can't ban", "ban", accMod, map[string]any{"accountId": accPlayer, "reason": "x"}, false, "forbidden"},
		{"other server's admin", "ban", accOther, map[string]any{"accountId": accPlayer, "reason": "x"}, false, "forbidden"},
		{"mod can't whitelist", "whitelist.set", accMod, map[string]string{"mode": "admins"}, false, "forbidden"},
		{"mod can't see history", "history", accMod, map[string]string{"accountId": accPlayer}, false, "forbidden"},
		{"mod warns", "warn", accMod, map[string]string{"accountId": accPlayer, "reason": "language"}, true, ""},
		{"kick needs a reason", "kick", accMod, map[string]string{"accountId": accPlayer}, false, "invalid"},
		{"kick offline", "kick", accMod, map[string]string{"accountId": accNobody, "reason": "x"}, false, "invalid"},
		{"mod can't kick the owner", "kick", accMod, map[string]string{"accountId": accOwner, "reason": "x"}, false, "protected"},
		{"mod can't warn the owner", "warn", accMod, map[string]string{"accountId": accOwner, "reason": "x"}, false, "protected"},
		{"a user without access to this server has no rank here", "warn", accMod, map[string]string{"accountId": accOther, "reason": "x"}, true, ""},
		{"owner whitelists", "whitelist.add", accOwner, map[string]string{"accountId": strings.ToUpper(accPlayer), "name": "Ann"}, true, ""},
		{"ban with a bad ident kind", "ban", accOwner, map[string]any{"accountId": accPlayer, "reason": "x", "idents": []map[string]string{{"kind": "ip", "value": "1.2.3.4"}}}, false, "invalid"},
		{"ban with a placeholder ident", "ban", accOwner, map[string]any{"accountId": accPlayer, "reason": "x", "idents": []map[string]string{{"kind": "discordId", "value": "0"}}}, false, "invalid"},
		{"owner bans", "ban", accOwner, map[string]any{"accountId": accPlayer, "reason": "cheats", "hours": 24, "idents": []map[string]string{{"kind": "steamId", "value": "765"}}}, true, ""},
		{"unban unknown", "unban", accOwner, map[string]string{"banId": "nope"}, false, "notFound"},
		{"bad args", "kick", accOwner, "string", false, "invalid"},
	}
	for _, c := range cases {
		got := call(t, h, c.op, c.actor, c.args)
		if got.OK != c.ok || got.Code != c.code {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	time.Sleep(time.Second) // past the per-second call limit
	if got := call(t, h, "whitelist.set", accOwner, map[string]string{"mode": "nobody"}); got.OK || !strings.Contains(got.Error, "who can join") {
		t.Errorf("unknown join mode: %+v", got)
	}
	if got := call(t, h, "whitelist.set", accOwner, map[string]string{"mode": "admins"}); !got.OK {
		t.Errorf("admins only: %+v", got)
	}
	// The mod sees only what players.kick allows; the owner sees everything.
	if got := call(t, h, "lists", accMod, nil); !got.OK || string(got.Data) != "{}" {
		t.Errorf("mod lists = %s", got.Data)
	}
	var lists struct {
		Whitelist struct {
			Mode    string
			Entries []struct{ AccountID string } `json:"entries"`
		} `json:"whitelist"`
		Bans []struct {
			AccountID string `json:"accountId"`
			SteamID   string `json:"steamId"`
		} `json:"bans"`
		Log []struct{ Action string } `json:"log"`
	}
	got := call(t, h, "lists", accOwner, nil)
	if err := json.Unmarshal(got.Data, &lists); err != nil || lists.Whitelist.Mode != "admins" || len(lists.Whitelist.Entries) != 1 || len(lists.Bans) != 1 || lists.Bans[0].SteamID != "765" || len(lists.Log) == 0 {
		t.Fatalf("owner lists = %s", got.Data)
	}
	// history: identifiers with their trust, for the ban form (players.ban alone gets only those).
	got = call(t, h, "history", accOwner, map[string]string{"accountId": accPlayer})
	if !got.OK || !strings.Contains(string(got.Data), `"idents":[{"kind":"steamId","value":"765","sessions":1,"trusted":false,"sharedWithOthers":false}]`) {
		t.Fatalf("history = %s", got.Data)
	}
	// The ban kicked the player (the warnings went first).
	var poll struct{ Commands []app.Command }
	w := bridgeReq(t, h, "GET", "/bridge/poll?v=2", bridgeKey, "")
	_ = json.Unmarshal(w.Body.Bytes(), &poll)
	// (Plus the warning for the user who has no rank on this server.)
	if len(poll.Commands) != 3 || poll.Commands[0].Type != "warn" || poll.Commands[1].AccountID != accOther || poll.Commands[2].Type != "kick" || !strings.Contains(poll.Commands[2].Reason, "cheats") {
		t.Fatalf("commands = %+v", poll.Commands)
	}
	// Panel audit has the in-game actions, marked as such.
	found := false
	for _, e := range s.App.Store.AuditTail(20) {
		if e.Action == "player.ban" && e.User == "owner" && e.Detail["via"] == "game" {
			found = true
		}
	}
	if !found {
		t.Error("in-game ban not in the audit log")
	}
}

func TestBridgeLink(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	code, _ := s.App.NewGameLinkCode("u4")
	if len(code) != 6 || strings.ContainsAny(code, "01IO") {
		t.Fatalf("code %q", code)
	}
	// Linking needs the player on the server.
	if got := call(t, h, "link", accPlayer, map[string]string{"code": code}); got.Code != "notOnline" {
		t.Fatalf("link while offline: %+v", got)
	}
	join(t, h, accPlayer, accOwner, accMod)
	if got := call(t, h, "link", accPlayer, map[string]string{"code": "AAAAAA"}); got.OK || got.Code != "badCode" {
		t.Fatalf("wrong code: %+v", got)
	}
	got := call(t, h, "link", accPlayer, map[string]string{"code": strings.ToLower(code)})
	if !got.OK || string(got.Data) != `{"user":"fresh"}` {
		t.Fatalf("link: %+v", got)
	}
	if got := call(t, h, "link", accPlayer, map[string]string{"code": code}); got.Code != "badCode" {
		t.Fatalf("code used twice: %+v", got)
	}
	if got := call(t, h, "lists", accPlayer, nil); !got.OK {
		t.Fatalf("linked user can't use the menu: %+v", got)
	}
	// Linking the owner's account to fresh moves it: one account, one user.
	code, _ = s.App.NewGameLinkCode("u4")
	if got := call(t, h, "link", accOwner, map[string]string{"code": code}); !got.OK {
		t.Fatal(got)
	}
	s.App.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if (u.Username == "owner" && u.GameAccountID != "") || (u.Username == "fresh" && u.GameAccountID != accOwner) {
				t.Errorf("%s linked to %q", u.Username, u.GameAccountID)
			}
		}
	})
	// Wrong codes are limited per account (5 in 10 minutes); another account still gets its own tries.
	join(t, h, accNobody)
	for i := range 6 {
		got := call(t, h, "link", accNobody, map[string]string{"code": "ZZZZZZ"})
		if (i < 5 && got.Code != "badCode") || (i == 5 && got.Code != "rateLimited") {
			t.Fatalf("try %d: %+v", i+1, got)
		}
	}
	if got := call(t, h, "link", accMod, map[string]string{"code": "ZZZZZZ"}); got.Code != "badCode" {
		t.Fatalf("another account limited too: %+v", got)
	}
}

const accNobody = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

// join reports players on s1, so they may call the panel from the game.
func join(t *testing.T, h http.Handler, accounts ...string) {
	t.Helper()
	for _, acc := range accounts {
		if w := bridgeReq(t, h, "POST", "/bridge/report", bridgeKey, `{"events":[{"type":"join","accountId":"`+acc+`","name":"P"}]}`); w.Code != 204 {
			t.Fatalf("join: %d", w.Code)
		}
	}
}

func TestBridgeCallRateLimit(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	join(t, h, accOwner)
	limited := 0
	for range 30 {
		if got := call(t, h, "lists", accOwner, nil); got.Code == "rateLimited" {
			limited++
		}
	}
	if limited < 5 {
		t.Fatalf("%d of 30 calls limited", limited)
	}
}

// session signs a user in and returns a function that sends requests as them.
func session(t *testing.T, s *Server, userID string) func(method, path, body string) (int, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := s.newSession(rec, httptest.NewRequest("GET", "/", nil), userID); err != nil {
		t.Fatal(err)
	}
	cookie := rec.Result().Cookies()[0]
	return func(method, path, body string) (int, []byte) {
		r := httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
		r.AddCookie(cookie)
		r.Header.Set("X-LatchAdmin", "1")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		b, _ := io.ReadAll(w.Body)
		return w.Code, b
	}
}

func TestPlayersREST(t *testing.T) {
	s := testPanel(t)
	owner, mod := session(t, s, "u1"), session(t, s, "u2")
	bridgeReq(t, s.BridgeHandler(), "POST", "/bridge/report", bridgeKey, `{"events":[{"type":"hello","caps":{"kick":true}},{"type":"join","accountId":"`+accPlayer+`","name":"Ann","discordName":"ann","hardwareId":"HW"}]}`)

	steps := []struct {
		who          func(string, string, string) (int, []byte)
		method, path string
		body         string
		want         int
		has          string
	}{
		{owner, "GET", "/api/me", "", 200, `"game":{"accountId":"` + accOwner},
		{mod, "GET", "/api/servers/s1/players", "", 403, ""},
		{mod, "GET", "/api/servers/s2/bans", "", 403, ""},
		{owner, "GET", "/api/servers/s1/players", "", 200, `"menuKey":"F10"`},
		{owner, "GET", "/api/servers/s1/players", "", 200, `"caps":{"kick":true}`},
		{owner, "GET", "/api/servers/s1", "", 200, `"onlineCount":1`},
		{owner, "PATCH", "/api/servers/s1", `{"menuKey":"F13"}`, 400, "F1 to F12"},
		{owner, "PATCH", "/api/servers/s1", `{"menuKey":"F6","noticeLang":"de"}`, 200, `"menuKey":"F6"`},
		{owner, "PATCH", "/api/servers/s1", `{"noticeLang":"xx"}`, 400, ""},
		{owner, "POST", "/api/servers/s1/whitelist", `{"accountId":"nope"}`, 400, "32 characters"},
		{owner, "POST", "/api/servers/s1/whitelist", `{"accountId":"` + accOther + `","name":"Cid","note":"friend"}`, 200, `"note":"friend"`},
		{owner, "PUT", "/api/servers/s1/whitelist", `{"mode":"whitelist"}`, 200, `"mode":"whitelist"`},
		{owner, "PUT", "/api/servers/s1/whitelist", `{"mode":"admins"}`, 200, `"mode":"admins"`},
		{owner, "PUT", "/api/servers/s1/whitelist", `{"mode":"nobody"}`, 400, "who can join"},
		{owner, "PUT", "/api/servers/s1/whitelist", `{}`, 400, "who can join"},
		{owner, "DELETE", "/api/servers/s1/whitelist/" + accOther, "", 200, `"entries":[]`},
		{owner, "DELETE", "/api/servers/s1/whitelist/" + accOther, "", 404, ""},
		{owner, "POST", "/api/servers/s1/whitelist/requests/" + accOther, "", 404, ""},
		{owner, "POST", "/api/servers/s1/bans", `{"accountId":"` + accPlayer + `","reason":"cheats","hours":2,"steamId":"765"}`, 400, "unknown field"},
		{owner, "POST", "/api/servers/s1/bans", `{"accountId":"` + accPlayer + `","reason":"cheats","hours":2,"idents":[{"kind":"discordId","value":"x"},{"kind":"discordId","value":"y"}]}`, 400, "one value per kind"},
		{owner, "POST", "/api/servers/s1/bans", `{"accountId":"` + accPlayer + `","reason":"cheats","hours":2,"idents":[{"kind":"steamId","value":"765"}]}`, 201, `"steamId":"765"`},
		{owner, "GET", "/api/servers/s1/bans", "", 200, `"active":true`},
		{owner, "GET", "/api/servers/s1/players/history?q=ann", "", 200, `"banned":true`},
		{owner, "GET", "/api/servers/s1/players/history?q=ann", "", 200, `"idents":[{"kind":"hardwareId","value":"hw","sessions":1,"trusted":false,"sharedWithOthers":false}]`},
		{owner, "GET", "/api/servers/s1/players", "", 200, `"idents":[{"kind":"hardwareId","value":"hw"`},
		{owner, "GET", "/api/servers/s1/players/" + accPlayer, "", 200, `"steamId":"765"`},
		{owner, "GET", "/api/servers/s1/players/" + accOther, "", 404, ""},
		{owner, "GET", "/api/servers/s1/player-log?q=cheats", "", 200, `"action":"ban"`},
		{owner, "GET", "/api/servers/s1/player-log?before=yesterday", "", 400, ""},
		{mod, "POST", "/api/servers/s1/players/" + accPlayer + "/warn", `{"reason":"language"}`, 200, `"delivered":true`},
		{mod, "POST", "/api/servers/s1/players/" + accNobody + "/kick", `{"reason":"afk"}`, 400, "isn't online"},
		{mod, "POST", "/api/servers/s1/players/" + accOther + "/warn", `{"reason":"afk"}`, 200, ""},
		{mod, "POST", "/api/servers/s1/players/" + accOwner + "/warn", `{"reason":"afk"}`, 403, `"code":"protected"`},
		{owner, "POST", "/api/servers/s1/players/" + accMod + "/warn", `{"reason":"afk"}`, 200, ""},
		{owner, "POST", "/api/me/game-link", "", 400, "Invalid request"},
		{owner, "POST", "/api/me/game-link", `{}`, 400, "passwordRequired"},
		{owner, "POST", "/api/me/game-link", `{"password":"wrong"}`, 400, "badPassword"},
		{owner, "POST", "/api/me/game-link", `{"password":"` + ownerPassword + `"}`, 200, `"code":"`},
		{owner, "DELETE", "/api/me/game-link", "", 200, ""},
		{owner, "GET", "/api/users", "", 200, `"game":null`},
		{mod, "DELETE", "/api/users/u1/game-link", "", 403, ""},
	}
	for i, st := range steps {
		code, body := st.who(st.method, st.path, st.body)
		if code != st.want || (st.has != "" && !strings.Contains(string(body), st.has)) {
			t.Errorf("step %d %s %s: %d %s", i, st.method, st.path, code, body)
		}
	}
	// Lifting the ban.
	var bans []struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
	}
	_, body := owner("GET", "/api/servers/s1/bans", "")
	_ = json.Unmarshal(body, &bans)
	if code, body := owner("DELETE", "/api/servers/s1/bans/"+bans[0].ID, ""); code != 200 || !strings.Contains(string(body), `"active":false`) {
		t.Fatalf("lift: %d %s", code, body)
	}
	if code, _ := owner("DELETE", "/api/servers/s1/bans/"+bans[0].ID, ""); code != 400 {
		t.Fatalf("lift twice: %d", code)
	}
	// Server removal deletes its player files.
	if code, body := owner("DELETE", "/api/servers/s1", ""); code != 200 {
		t.Fatalf("remove: %d %s", code, body)
	}
	if entries := s.App.Players.LogTail("s1", players.LogQuery{}); len(entries) != 0 {
		t.Fatalf("log kept after removal: %d entries", len(entries))
	}
}

// totpNow is the authenticator code of a secret for the current 30-second step (RFC 6238, as auth checks it).
func totpNow(t *testing.T, sec string) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(sec)
	if err != nil {
		t.Fatal(err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/30))
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1_000_000)
}

func TestGameLinkReauth(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	sec := auth.NewTOTPSecret()
	sealed, err := secret.Seal(sec)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.App.Store.Update(func(st *store.State) error { st.Users[0].TOTPSecret = sealed; return nil })
	pw := `"password":"` + ownerPassword + `"`
	if code, body := owner("POST", "/api/me/game-link", `{`+pw+`}`); code != 400 || !strings.Contains(string(body), "codeRequired") {
		t.Fatalf("no code: %d %s", code, body)
	}
	if code, body := owner("POST", "/api/me/game-link", `{`+pw+`,"code":"000000"}`); code != 400 || !strings.Contains(string(body), "badCode") {
		t.Fatalf("wrong code: %d %s", code, body)
	}
	code := totpNow(t, sec)
	if status, body := owner("POST", "/api/me/game-link", `{`+pw+`,"code":"`+code+`"}`); status != 200 || !strings.Contains(string(body), `"code":"`) {
		t.Fatalf("right code: %d %s", status, body)
	}
	// Each authenticator code works once.
	if status, body := owner("POST", "/api/me/game-link", `{`+pw+`,"code":"`+code+`"}`); status != 400 || !strings.Contains(string(body), "badCode") {
		t.Fatalf("code used twice: %d %s", status, body)
	}
}

func TestPasswordResetUnlinks(t *testing.T) {
	s := testPanel(t)
	owner := session(t, s, "u1")
	if code, body := owner("PATCH", "/api/users/u2", `{"permissions":["players.kick"]}`); code != 200 {
		t.Fatalf("plain update: %d %s", code, body)
	}
	if code, body := owner("PATCH", "/api/users/u2", `{"password":"another long password 1"}`); code != 200 {
		t.Fatalf("reset: %d %s", code, body)
	}
	s.App.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if (u.ID == "u2" && u.GameAccountID != "") || (u.ID == "u3" && u.GameAccountID != accOther) {
				t.Errorf("%s linked to %q", u.Username, u.GameAccountID)
			}
		}
	})
}

func TestResourceOffWarnings(t *testing.T) {
	s := testPanel(t)
	s.App.BridgeURL = "http://127.0.0.1:1/bridge"
	owner := session(t, s, "u1")
	warnings := func() string {
		_, body := owner("GET", "/api/servers/s1", "")
		var v struct {
			Warnings []string `json:"warnings"`
			InGame   struct {
				ActiveBans int `json:"activeBans"`
			} `json:"inGame"`
		}
		_ = json.Unmarshal(body, &v)
		return fmt.Sprint(v.Warnings, v.InGame.ActiveBans)
	}
	owner("POST", "/api/servers/s1/bans", `{"accountId":"`+accPlayer+`","reason":"cheats"}`)
	if got := warnings(); got != "[] 1" {
		t.Fatalf("resource on: %s", got)
	}
	_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = true; return nil })
	if got := warnings(); got != "[bansResourceOff] 1" {
		t.Fatalf("resource off: %s", got)
	}
	owner("PUT", "/api/servers/s1/whitelist", `{"mode":"admins"}`)
	_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = false; return nil })
	s.App.BridgeURL = ""
	if got := warnings(); got != "[whitelistResourceOff bansResourceOff] 1" {
		t.Fatalf("no bridge: %s", got)
	}
}

// scriptCall calls the bridge as a server script with the label it gave.
func scriptCall(t *testing.T, h http.Handler, op string, actor map[string]string, args any) callAnswer {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"op": op, "actor": actor, "args": args})
	w := bridgeReq(t, h, "POST", "/bridge/call", bridgeKey, string(body))
	if w.Code != 200 {
		t.Fatalf("%s: status %d %s", op, w.Code, w.Body)
	}
	var out callAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestBridgeScriptCalls(t *testing.T) {
	s := testPanel(t)
	h := s.BridgeHandler()
	join(t, h, accOwner, accMod, accPlayer)
	script := map[string]string{"script": "anticheat"}
	cases := []struct {
		name, op string
		actor    map[string]string
		args     any
		ok       bool
		code     string
	}{
		{"kicks a player", "kick", script, map[string]string{"accountId": accPlayer, "reason": "speed"}, true, ""},
		{"can't kick the owner", "kick", script, map[string]string{"accountId": accOwner, "reason": "x"}, false, "protected"},
		{"can't warn a moderator", "warn", script, map[string]string{"accountId": accMod, "reason": "x"}, false, "protected"},
		{"can't ban a moderator", "ban", script, map[string]any{"accountId": accMod, "reason": "x"}, false, "protected"},
		{"warns offline", "warn", script, map[string]string{"accountId": accNobody, "reason": "x"}, true, ""},
		{"can't read the lists", "lists", script, nil, false, "forbidden"},
		{"can't see history", "history", script, map[string]string{"accountId": accPlayer}, false, "forbidden"},
		{"can't switch the whitelist", "whitelist.set", script, map[string]string{"mode": "admins"}, false, "forbidden"},
		{"can't approve requests", "request.approve", script, map[string]string{"accountId": accPlayer}, false, "forbidden"},
		{"can't link", "link", script, map[string]string{"code": "AAAAAA"}, false, "forbidden"},
		{"bad label", "kick", map[string]string{"script": "a/b"}, map[string]string{"accountId": accPlayer, "reason": "x"}, false, "invalid"},
		{"label too long", "kick", map[string]string{"script": strings.Repeat("x", 41)}, map[string]string{"accountId": accPlayer, "reason": "x"}, false, "invalid"},
		{"script and player at once", "kick", map[string]string{"script": "x", "accountId": accOwner}, map[string]string{"accountId": accPlayer, "reason": "x"}, false, "invalid"},
		{"whitelists", "whitelist.add", script, map[string]string{"accountId": accNobody, "name": "Nob"}, true, ""},
		{"input still checked", "kick", script, map[string]string{"accountId": accPlayer}, false, "invalid"},
	}
	for _, c := range cases {
		got := scriptCall(t, h, c.op, c.actor, c.args)
		if got.OK != c.ok || got.Code != c.code {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	time.Sleep(time.Second) // past the per-second call limit
	got := scriptCall(t, h, "ban", script, map[string]any{"accountId": accPlayer, "reason": "cheats", "hours": 2})
	var ban struct{ BanID, Until string }
	if !got.OK || json.Unmarshal(got.Data, &ban) != nil || ban.BanID == "" || ban.Until == "" {
		t.Fatalf("ban = %+v", got)
	}
	got = scriptCall(t, h, "unban", script, map[string]string{"banId": ban.BanID})
	var lifted struct{ BanID, AccountID string }
	if !got.OK || json.Unmarshal(got.Data, &lifted) != nil || lifted.AccountID != accPlayer {
		t.Fatalf("unban = %+v", got)
	}
	got = scriptCall(t, h, "whitelist.remove", script, map[string]string{"accountId": accNobody})
	if !got.OK {
		t.Fatalf("whitelist.remove = %+v", got)
	}
	// The player log names the script; the commands say they came from one.
	found := 0
	for _, e := range s.App.Players.LogTail("s1", players.LogQuery{}) {
		if e.Source == "script" && e.Actor == "script anticheat" {
			found++
		}
	}
	if found < 6 {
		t.Errorf("%d script entries in the log", found)
	}
	var poll struct{ Commands []app.Command }
	w := bridgeReq(t, h, "GET", "/bridge/poll?v=2", bridgeKey, "")
	_ = json.Unmarshal(w.Body.Bytes(), &poll)
	if len(poll.Commands) == 0 {
		t.Fatal("no commands")
	}
	for _, c := range poll.Commands {
		if c.Source != "script" || c.By != "script anticheat" {
			t.Errorf("command %+v", c)
		}
	}
}
