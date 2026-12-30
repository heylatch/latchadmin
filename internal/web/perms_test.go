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
