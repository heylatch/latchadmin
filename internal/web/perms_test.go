package web

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/heylatch/latchadmin/internal/bridge"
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

// Turning the resource off also ends the connection queue and its reserved slots, so while the queue is on it takes
// the permission that changing the queue takes.
func TestResourceOffNeedsQueuePermission(t *testing.T) {
	s := testPanel(t)
	addUser(t, s, "x", "server.settings")
	addUser(t, s, "join", "server.settings", "players.whitelist")
	queue := func(on bool) {
		t.Helper()
		if err := s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.Queue.On, sv.Queue.Reserved = on, 4; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	queue(true)
	w := asUser(t, s, "x", "PATCH", "/api/servers/s1", `{"NoticesOff":true}`)
	if w.Code != 403 || !strings.Contains(w.Body.String(), "connection queue is on") || !strings.Contains(w.Body.String(), "Manage who can join permission") {
		t.Fatalf("queue on, settings only: %d %s", w.Code, w.Body)
	}
	if sv, _ := s.App.Store.Server("s1"); sv.NoticesOff {
		t.Fatal("the resource was turned off")
	}
	// Everything else on the page can still be saved.
	if w := asUser(t, s, "x", "PATCH", "/api/servers/s1", `{"NoticesOff":false,"NoticeLang":"tr"}`); w.Code != 200 {
		t.Fatalf("other settings: %d %s", w.Code, w.Body)
	}
	if w := asUser(t, s, "join", "PATCH", "/api/servers/s1", `{"NoticesOff":true}`); w.Code != 200 {
		t.Fatalf("queue on, with the permission: %d %s", w.Code, w.Body)
	}
	_ = s.App.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = false; return nil })
	queue(false)
	if w := asUser(t, s, "x", "PATCH", "/api/servers/s1", `{"NoticesOff":true}`); w.Code != 200 {
		t.Fatalf("queue off: %d %s", w.Code, w.Body)
	}
}

// The Resources tab doesn't stop, disable or remove the latchadmin resource, under any name. Restarting it is fine, and
// a folder of that name that isn't LatchAdmin's own is an ordinary resource.
func TestManagedResourceStays(t *testing.T) {
	s := testPanel(t)
	sv, _ := s.App.Store.Server("s1")
	if _, err := bridge.Install(sv.Dir); err != nil {
		t.Fatal(err)
	}
	add := func(folder, name string) {
		dir := filepath.Join(sv.Dir, "resources", folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"`+name+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	add("shop", "shop")
	add("copy", "LatchAdmin")
	for i, name := range []string{"latchadmin ", "\u00a0latchadmin", "latchadmin x", `\"latchadmin\"`, "latchadmin\\t", "latchadmin;x"} {
		add(fmt.Sprintf("odd%d", i), name)
	}
	refused := func(method, path string) bool {
		w := asUser(t, s, "u1", method, "/api/servers/s1/resources/"+path, "{}")
		return w.Code == 400 && strings.Contains(w.Body.String(), "In-game features")
	}
	for _, folder := range []string{"latchadmin", "copy", "odd0", "odd1", "odd2", "odd3", "odd4", "odd5"} {
		if !refused("POST", folder+"/stop") || !refused("POST", folder+"/disable") || !refused("DELETE", folder) {
			t.Errorf("%s: not refused", folder)
		}
	}
	// Spellings that aren't a resource of the server don't exist, whatever Windows or the console would make of them.
	for _, folder := range []string{"LATCHADMIN", "latchadmin%20", "%20latchadmin", "latchadmin%C2%A0", "latchadmin%09", "latchadmin%0A", "latchadmin%00", "latchadmin.", "LATCHA~1", "nothing"} {
		for _, c := range [][2]string{{"POST", "/stop"}, {"POST", "/disable"}, {"POST", "/restart"}, {"DELETE", ""}} {
			if w := asUser(t, s, "u1", c[0], "/api/servers/s1/resources/"+folder+c[1], "{}"); w.Code != 404 {
				t.Errorf("%s %s%s: %d %s", c[0], folder, c[1], w.Code, w.Body)
			}
		}
	}
	if refused("POST", "latchadmin/restart") || refused("POST", "shop/stop") {
		t.Error("restart, or another resource, refused")
	}
	if !bridge.Installed(sv.Dir) {
		t.Fatal("the resource is gone")
	}
	if w := asUser(t, s, "u1", "GET", "/api/servers/s1/resources", ""); strings.Count(w.Body.String(), `"managed":true`) != 8 {
		t.Errorf("list: %s", w.Body)
	}
	if w := asUser(t, s, "u1", "DELETE", "/api/servers/s1/resources/shop", ""); w.Code != 200 {
		t.Errorf("remove shop: %d %s", w.Code, w.Body)
	}
	if err := bridge.Remove(sv.Dir); err != nil {
		t.Fatal(err)
	}
	add("latchadmin", "latchadmin")
	if w := asUser(t, s, "u1", "DELETE", "/api/servers/s1/resources/latchadmin", ""); w.Code != 200 {
		t.Errorf("remove someone else's latchadmin: %d %s", w.Code, w.Body)
	}
}

// Seeing the configuration doesn't show the secrets in it; editing data files does.
func TestConfigViewHidesSecrets(t *testing.T) {
	s := testPanel(t)
	sv, _ := s.App.Store.Server("s1")
	if err := os.MkdirAll(filepath.Join(sv.Dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for f, body := range map[string]string{"server.json": `{"web":{"secret":"hidden-1"}}`, "data/db.json": `{"password":"hidden-2"}`} {
		if err := os.WriteFile(filepath.Join(sv.Dir, f), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	addUser(t, s, "view", "config.view")
	addUser(t, s, "edit", "config.edit")
	for _, c := range []struct {
		user, path string
		shown      bool
	}{{"view", "config", false}, {"view", "data/db.json", false}, {"edit", "config", false}, {"edit", "data/db.json", true}} {
		w := asUser(t, s, c.user, "GET", "/api/servers/s1/"+c.path, "")
		if w.Code != 200 || strings.Contains(w.Body.String(), "hidden-") != c.shown {
			t.Errorf("%s %s: %d %s", c.user, c.path, w.Code, w.Body)
		}
	}
}
