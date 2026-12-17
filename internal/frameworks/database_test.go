package frameworks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/heylatch/latchadmin/internal/dbsetup"
)

var login = dbsetup.Conn{Host: "127.0.0.1", Port: 3307, User: "spellbox", Password: `p"w\d`, Database: "spellbox"}

func coreJSON(dir string) string {
	return filepath.Join(dir, "resources", "sb-core", "config", "core.json")
}

// A missing core.json is created with only the database in it (Spell-Box fills in every other default).
func TestWriteDatabaseNewFile(t *testing.T) {
	dir := t.TempDir()
	if err := SpellBox.WriteDatabase(dir, login); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(read(t, coreJSON(dir))), &got); err != nil {
		t.Fatal(err)
	}
	db := got["database"].(map[string]any)
	m := db["mysql"].(map[string]any)
	if len(got) != 1 || db["driver"] != "mysql" || m["host"] != "127.0.0.1" || m["port"] != float64(3307) || m["user"] != "spellbox" || m["password"] != `p"w\d` || m["database"] != "spellbox" {
		t.Fatalf("core.json = %v", got)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(coreJSON(dir)); info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", info.Mode().Perm())
		}
	}
	c, ok := SpellBox.Database(dir)
	if !ok || c.Host != "127.0.0.1" || c.Port != 3307 || c.User != "spellbox" || c.Database != "spellbox" || c.Password != "" {
		t.Fatalf("Database() = %+v, %v", c, ok)
	}
	// No temporary files left next to it.
	entries, _ := os.ReadDir(filepath.Dir(coreJSON(dir)))
	if len(entries) != 1 {
		t.Fatalf("config folder holds %d entries", len(entries))
	}
}

// An existing core.json keeps its other settings, connectionLimit and its key order.
func TestWriteDatabaseExistingFile(t *testing.T) {
	dir := t.TempDir()
	write(t, coreJSON(dir), "\xef\xbb\xbf"+`{
  "serverName": "My server",
  "counter": { "enabled": false },
  "database": {
    "driver": "sqlite",
    "sqlite": { "file": "spellbox.db" },
    "mysql": { "host": "old", "port": 3306, "user": "u", "password": "x", "database": "d", "connectionLimit": 25 }
  },
  "big": 12345678901234567890
}`)
	if err := SpellBox.WriteDatabase(dir, login); err != nil {
		t.Fatal(err)
	}
	out := read(t, coreJSON(dir))
	for _, want := range []string{`"serverName": "My server"`, `"enabled": false`, `"connectionLimit": 25`, `"file": "spellbox.db"`, `"driver": "mysql"`, `"host": "127.0.0.1"`, `"port": 3307`, `"big": 12345678901234567890`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in\n%s", want, out)
		}
	}
	if strings.Index(out, "serverName") > strings.Index(out, "counter") || strings.Index(out, "counter") > strings.Index(out, "database") || strings.Index(out, `"database": {`) > strings.Index(out, "big") {
		t.Fatalf("key order changed:\n%s", out)
	}
	if strings.Contains(out, `"old"`) || strings.HasPrefix(out, "\xef\xbb\xbf") {
		t.Fatalf("old host or BOM left:\n%s", out)
	}
	if c, ok := SpellBox.Database(dir); !ok || c.Host != "127.0.0.1" {
		t.Fatalf("Database() = %+v, %v", c, ok)
	}
}

// A core.json that isn't valid JSON is left alone and the owner is told to fix it.
func TestWriteDatabaseInvalidFile(t *testing.T) {
	for _, body := range []string{`{"database": {`, `[1, 2]`, `{"a": 1} {"b": 2}`, ``} {
		dir := t.TempDir()
		write(t, coreJSON(dir), body)
		err := SpellBox.WriteDatabase(dir, login)
		if err == nil || !strings.Contains(err.Error(), "isn't valid JSON") {
			t.Fatalf("%q: err = %v", body, err)
		}
		if got := read(t, coreJSON(dir)); got != body {
			t.Fatalf("%q was changed to %q", body, got)
		}
	}
}

// A file without a MySQL login (Spell-Box's SQLite default) has no database to show; Foundations has no file.
func TestDatabaseNotSet(t *testing.T) {
	dir := t.TempDir()
	if _, ok := SpellBox.Database(dir); ok {
		t.Fatal("database without a file")
	}
	write(t, coreJSON(dir), `{"database":{"driver":"sqlite","mysql":{"host":"127.0.0.1","database":"spellbox"}}}`)
	if _, ok := SpellBox.Database(dir); ok {
		t.Fatal("sqlite reported as a MySQL database")
	}
	if err := Foundations.WriteDatabase(dir, login); err == nil {
		t.Fatal("Foundations wrote a database file")
	}
}

// The sample login Spell-Box writes on its first start doesn't count as a database that was set up.
func TestDatabaseSampleLogin(t *testing.T) {
	dir := t.TempDir()
	write(t, coreJSON(dir), `{"database":{"driver":"mysql","mysql":{"host":"127.0.0.1","port":3306,"user":"spellbox","password":"change-me","database":"spellbox"}}}`)
	if _, ok := SpellBox.Database(dir); ok {
		t.Fatal("sample login reported as set up")
	}
	write(t, coreJSON(dir), `{"database":{"driver":"mysql","mysql":{"host":"127.0.0.1","port":3306,"user":"spellbox","password":"s3cret","database":"spellbox"}}}`)
	if c, ok := SpellBox.Database(dir); !ok || c.Password != "" {
		t.Fatalf("real login: ok=%v password leaked=%q", ok, c.Password)
	}
}
