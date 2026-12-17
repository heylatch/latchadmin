package app

import (
	"os"
	"path/filepath"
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

// A server with one framework can't get the other one, but its own framework still updates.
func TestRivalInstalled(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources", "hmp-core"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := rivalInstalled(frameworks.SpellBox, dir); err == nil {
		t.Fatal("Spell-Box installed next to Foundations")
	}
	if err := rivalInstalled(frameworks.Foundations, dir); err != nil {
		t.Fatalf("Foundations update refused: %v", err)
	}
	if err := rivalInstalled(frameworks.SpellBox, t.TempDir()); err != nil {
		t.Fatalf("empty server refused: %v", err)
	}
}

// A lone hmp-discord (a single resource someone added) doesn't count as Foundations being installed.
func TestRivalNeedsCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources", "hmp-discord"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := rivalInstalled(frameworks.SpellBox, dir); err != nil {
		t.Fatalf("Spell-Box refused next to hmp-discord: %v", err)
	}
}
