package dbsetup

import (
	"context"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	c := Conn{User: "root"}
	if err := c.Validate(false); err != nil || c.Host != "127.0.0.1" || c.Port != 3306 {
		t.Fatalf("defaults: %v %+v", err, c)
	}
	bad := []Conn{
		{Host: "db.example.com", User: "x'; DROP USER root; --"},
		{Host: "db example", User: "root"},
		{Host: "127.0.0.1", Port: 70000, User: "root"},
		{Host: "127.0.0.1", User: ""},
	}
	for _, b := range bad {
		if b.Validate(false) == nil {
			t.Errorf("should refuse %+v", b)
		}
	}
	if (&Conn{User: "u", Database: "game-db"}).Validate(true) == nil {
		t.Error("should refuse a database name with a dash")
	}
}

func TestCreateRefusesUnsafeNames(t *testing.T) {
	// Names go into SQL as identifiers, so anything but letters, numbers and underscores is refused before connecting.
	for _, n := range []string{"a`b", "a'b", "a b", "", strings.Repeat("a", 33)} {
		if _, err := Create(context.Background(), Conn{Host: "127.0.0.1", Port: 1, User: "root"}, n, "user"); err == nil || !strings.Contains(err.Error(), "letters") {
			t.Errorf("database %q: %v", n, err)
		}
	}
}

func TestRandomPassword(t *testing.T) {
	p := randomPassword()
	if len(p) != 24 || strings.ContainsAny(p, `'"\`+"`") {
		t.Fatalf("password %q", p)
	}
	if p == randomPassword() {
		t.Fatal("not random")
	}
}

func TestDefaultName(t *testing.T) {
	for _, c := range []struct{ base, server, want string }{
		{"spellbox", "Main Server", "spellbox_main_server"},
		{"arcanemp", "main-server", "arcanemp_main_server"},
		{"arcanemp", "  Ünlü RP #2 ", "arcanemp_nl_rp_2"},
		{"arcanemp", "", "arcanemp"},
		{"spellbox", "!!!", "spellbox"},
		{"spellbox", "A very long server name that goes on", "spellbox_a_very_long_server_name"},
		{"spellbox", "a very long server_ name", "spellbox_a_very_long_server_name"},
		{"arcanemp", "abcdefghijklmnopqrstuv_ xyz", "arcanemp_abcdefghijklmnopqrstuv"},
	} {
		got := DefaultName(c.base, c.server)
		if got != c.want || !nameRe.MatchString(got) {
			t.Errorf("DefaultName(%q, %q) = %q, want %q", c.base, c.server, got, c.want)
		}
	}
}

func TestExistsMessages(t *testing.T) {
	if msg := (ErrDatabaseExists{"spellbox"}).Error(); !strings.Contains(msg, "spellbox already exists") || !strings.Contains(msg, "Use an existing database") {
		t.Fatal(msg)
	}
	if msg := (ErrUserExists{"spellbox"}).Error(); !strings.Contains(msg, "user named spellbox already exists") {
		t.Fatal(msg)
	}
}
