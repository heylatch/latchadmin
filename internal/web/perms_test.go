package web

import (
	"strings"
	"testing"

	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
)

// addUser gives the panel a user with these permissions on server s1.
func addUser(t *testing.T, s *Server, id string, perms ...string) {
	t.Helper()
	if err := s.App.Store.Update(func(st *store.State) error {
		st.Users = append(st.Users, store.User{ID: id, Username: "user-" + id, Permissions: perms, Servers: []string{"s1"}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The Latch account and script updates together don't put new code on a server.
func TestNewScriptNeedsManageResources(t *testing.T) {
	s := testPanel(t)
	sealed, err := secret.Seal("lta_test")
	if err != nil {
		t.Fatal(err)
	}
	_ = s.App.Store.Update(func(st *store.State) error { st.Latch = store.Latch{Key: sealed}; return nil })
	addUser(t, s, "x", "panel.latch", "updates.scripts")
	w := asUser(t, s, "x", "POST", "/api/servers/s1/scripts/sc1/install", `{"Restart":true}`)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "Manage resources") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// Turning the resource off lifts every ban and lets everyone join, so it needs the permissions for that.
func TestResourceOffNeedsPlayerPermissions(t *testing.T) {
	s := testPanel(t)
	addUser(t, s, "x", "server.settings")
	addUser(t, s, "ban", "server.settings", "players.ban")
	addUser(t, s, "both", "server.settings", "players.ban", "players.whitelist")
	off := func(uid string) int {
		code := asUser(t, s, uid, "PATCH", "/api/servers/s1", `{"NoticesOff":true}`).Code
		_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = false; return nil })
		return code
	}
	if code := off("x"); code != 200 {
		t.Fatalf("no bans, everyone may join: %d", code)
	}
	if w := asUser(t, s, "u1", "POST", "/api/servers/s1/bans", `{"accountId":"`+accPlayer+`","reason":"cheats"}`); w.Code >= 300 {
		t.Fatalf("ban: %d %s", w.Code, w.Body)
	}
	if a, b := off("x"), off("ban"); a != 403 || b != 200 {
		t.Fatalf("with a ban: %d without the permission, %d with it", a, b)
	}
	if w := asUser(t, s, "u1", "PUT", "/api/servers/s1/whitelist", `{"mode":"whitelist"}`); w.Code != 200 {
		t.Fatalf("whitelist: %d %s", w.Code, w.Body)
	}
	if a, b := off("ban"), off("both"); a != 403 || b != 200 {
		t.Fatalf("with a whitelist: %d without the permission, %d with it", a, b)
	}
	// Everything else on the page can still be saved, also once somebody else turned the resource off.
	if w := asUser(t, s, "x", "PATCH", "/api/servers/s1", `{"NoticesOff":false,"NoticeLang":"tr"}`); w.Code != 200 {
		t.Fatalf("other settings: %d %s", w.Code, w.Body)
	}
	_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = true; return nil })
	if w := asUser(t, s, "x", "PATCH", "/api/servers/s1", `{"NoticesOff":true,"NoticeLang":"en"}`); w.Code != 200 {
		t.Fatalf("already off: %d %s", w.Code, w.Body)
	}
}
