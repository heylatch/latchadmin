package app

import (
	"strings"
	"testing"

	"github.com/heylatch/latchadmin/internal/dbsetup"
	"github.com/heylatch/latchadmin/internal/frameworks"
	"github.com/heylatch/latchadmin/internal/store"
)

func TestFrameworkFor(t *testing.T) {
	if f, err := FrameworkFor("spellbox", "arcane-mp"); err != nil || f != frameworks.SpellBox {
		t.Fatalf("spellbox: %v, %v", f, err)
	}
	if _, err := FrameworkFor("spellbox", "mafia2-online"); err == nil || !strings.Contains(err.Error(), "Arcane MP") {
		t.Fatalf("wrong game: %v", err)
	}
	if _, err := FrameworkFor("nope", "arcane-mp"); err == nil {
		t.Fatal("unknown framework accepted")
	}
}

// Foundations' database comes from the server's variables, Spell-Box's from sb-core's config file.
func TestDatabaseInfoPerFramework(t *testing.T) {
	dir := t.TempDir()
	env, err := databaseEnv(nil, dbsetup.Conn{Host: "db", Port: 3306, User: "arcanemp", Password: "pw", Database: "arcanemp"})
	if err != nil {
		t.Fatal(err)
	}
	sv := store.Server{Dir: dir, Env: env}
	if d := databaseInfo(sv, frameworks.Foundations); d == nil || d.Host != "db" || d.Database != "arcanemp" {
		t.Fatalf("Foundations: %+v", d)
	}
	if d := databaseInfo(sv, frameworks.SpellBox); d != nil {
		t.Fatalf("Spell-Box without core.json: %+v", d)
	}
	if err := frameworks.SpellBox.WriteDatabase(dir, dbsetup.Conn{Host: "127.0.0.1", Port: 3307, User: "spellbox", Password: "pw", Database: "spellbox"}); err != nil {
		t.Fatal(err)
	}
	if d := databaseInfo(sv, frameworks.SpellBox); d == nil || d.Host != "127.0.0.1" || d.Port != "3307" || d.User != "spellbox" || d.Database != "spellbox" {
		t.Fatalf("Spell-Box: %+v", d)
	}
}
