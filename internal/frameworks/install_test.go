package frameworks

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeZip builds a release zip from name → content (names ending in "/" are folders).
func fakeZip(t *testing.T, files map[string]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func foundationsZip(t *testing.T, version string) *zip.Reader {
	return fakeZip(t, map[string]string{
		"hmp-foundations/foundations.json":                     `{"version":"` + version + `"}`,
		"hmp-foundations/resources/hmp-core/package.json":      `{"version":"` + version + `"}`,
		"hmp-foundations/resources/hmp-core/dist/server.js":    "new",
		"hmp-foundations/resources/hmp-lib/package.json":       `{"version":"` + version + `"}`,
		"hmp-foundations/examples/config/data/hmp-core.json":   `{"example":true}`,
		"hmp-foundations/examples/config/data/hmp-mysql.json":  `{"example":true}`,
		"hmp-foundations/examples/config/data/sub/nested.json": `{}`,
	})
}

// An update keeps what the server and its owner put into a resource folder, and the backup stays complete.
func TestUpdateKeepsRuntimeFiles(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "resources", "hmp-core")
	write(t, filepath.Join(core, "package.json"), `{"version":"1.0.0"}`)
	write(t, filepath.Join(core, "dist", "server.js"), "old")
	write(t, filepath.Join(core, "config", "core.json"), `{"mine":true}`)
	write(t, filepath.Join(core, "data", "install-id"), "abc")
	write(t, filepath.Join(core, "game.db"), "rows")
	write(t, filepath.Join(dir, "data", "hmp-core.json"), `{"mine":true}`)

	res, err := Foundations.install(foundationsZip(t, "1.1.0"), dir, "1.1.0", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Previous != "1.0.0" || res.Version != "1.1.0" || res.Resources != 2 || res.Backup == "" {
		t.Fatalf("result %+v", res)
	}
	if Foundations.Installed(dir) != "1.1.0" {
		t.Fatalf("installed %q", Foundations.Installed(dir))
	}
	if got := read(t, filepath.Join(core, "dist", "server.js")); got != "new" {
		t.Fatalf("release file not replaced: %q", got)
	}
	for path, want := range map[string]string{"config/core.json": `{"mine":true}`, "data/install-id": "abc", "game.db": "rows"} {
		if got := read(t, filepath.Join(core, filepath.FromSlash(path))); got != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
		// Copied, not moved: the backup still has it.
		if got := read(t, filepath.Join(dir, "backups", res.Backup, "hmp-core", filepath.FromSlash(path))); got != want {
			t.Fatalf("backup %s = %q", path, got)
		}
	}
	if got := read(t, filepath.Join(dir, "backups", res.Backup, "hmp-core", "dist", "server.js")); got != "old" {
		t.Fatalf("backup dist = %q", got)
	}
	if len(res.Kept) != 3 {
		t.Fatalf("kept %v", res.Kept)
	}
	// Example configs only fill gaps, and only plain names directly in data/.
	if got := read(t, filepath.Join(dir, "data", "hmp-core.json")); got != `{"mine":true}` {
		t.Fatal("an existing config was overwritten")
	}
	if len(res.Configs) != 1 || res.Configs[0] != "hmp-mysql.json" {
		t.Fatalf("configs %v", res.Configs)
	}
	// The staging folder is gone.
	if _, err := os.Stat(filepath.Join(dir, ".foundations-staging")); err == nil {
		t.Fatal("staging left behind")
	}
}

// A first install has nothing to keep and makes no backup.
func TestFirstInstall(t *testing.T) {
	dir := t.TempDir()
	res, err := Foundations.install(foundationsZip(t, "1.1.0"), dir, "1.1.0", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if res.Previous != "" || res.Backup != "" || len(res.Kept) != 0 || res.Resources != 2 {
		t.Fatalf("result %+v", res)
	}
}

func TestCheckFoundations(t *testing.T) {
	if err := checkFoundations(foundationsZip(t, "1.1.0"), "hmp-foundations/", "1.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := checkFoundations(foundationsZip(t, "1.1.0"), "hmp-foundations/", "1.2.0"); err == nil {
		t.Fatal("wrong version accepted")
	}
	noCore := fakeZip(t, map[string]string{"hmp-foundations/foundations.json": `{"version":"1.1.0"}`})
	if err := checkFoundations(noCore, "hmp-foundations/", "1.1.0"); err == nil {
		t.Fatal("package without hmp-core accepted")
	}
}

func spellBoxZip(t *testing.T, version string) *zip.Reader {
	root := "spell-box-" + version + "/"
	return fakeZip(t, map[string]string{
		root + "VERSION":                             version + "\n",
		root + "README.txt":                          "readme",
		root + "resources/sb-core/package.json":      `{"version":"` + version + `"}`,
		root + "resources/sb-core/dist/server.js":    "new",
		root + "resources/sb-ui/package.json":        `{"version":"` + version + `"}`,
		root + "sdk/package.json":                    `{}`,
		root + "examples/ollivanders/package.json":   `{}`,
		root + "examples/config/data/something.json": `{}`,
	})
}

func TestCheckSpellBox(t *testing.T) {
	if err := checkSpellBox(spellBoxZip(t, "0.2.34"), "spell-box-0.2.34/", "0.2.34"); err != nil {
		t.Fatal(err)
	}
	if err := checkSpellBox(spellBoxZip(t, "0.2.34"), "spell-box-0.2.34/", "0.2.35"); err == nil {
		t.Fatal("wrong version accepted")
	}
	noCore := fakeZip(t, map[string]string{"spell-box-0.2.34/VERSION": "0.2.34", "spell-box-0.2.34/resources/sb-ui/package.json": "{}"})
	if err := checkSpellBox(noCore, "spell-box-0.2.34/", "0.2.34"); err == nil {
		t.Fatal("package without sb-core accepted")
	}
	// A Foundations zip isn't Spell-Box, and the other way round.
	if err := checkSpellBox(foundationsZip(t, "0.2.34"), "spell-box-0.2.34/", "0.2.34"); err == nil {
		t.Fatal("Foundations accepted as Spell-Box")
	}
	if err := checkFoundations(spellBoxZip(t, "1.1.0"), "hmp-foundations/", "1.1.0"); err == nil {
		t.Fatal("Spell-Box accepted as Foundations")
	}
}

// Spell-Box installs only its resources (not the SDK or examples) and keeps the config/ folders it wrote.
func TestSpellBoxUpdate(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "resources", "sb-core")
	write(t, filepath.Join(core, "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(core, "config", "core.json"), `{"database":{"driver":"mysql"}}`)
	write(t, filepath.Join(core, "data", "install-id"), "id")
	write(t, filepath.Join(core, "spellbox.db"), "sqlite")

	res, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if SpellBox.Installed(dir) != "0.2.34" || res.Previous != "0.2.33" || res.Resources != 2 {
		t.Fatalf("result %+v, installed %q", res, SpellBox.Installed(dir))
	}
	if got := read(t, filepath.Join(core, "config", "core.json")); got != `{"database":{"driver":"mysql"}}` {
		t.Fatalf("config lost: %q", got)
	}
	if got := read(t, filepath.Join(core, "spellbox.db")); got != "sqlite" {
		t.Fatalf("database file lost: %q", got)
	}
	for _, p := range []string{"sdk", "examples", "README.txt", "VERSION", filepath.Join("resources", "sdk"), filepath.Join("data", "something.json")} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Fatalf("%s was installed", p)
		}
	}
	if len(res.Configs) != 0 {
		t.Fatalf("Spell-Box copied example configs: %v", res.Configs)
	}
	if want := "spellbox-0.2.33-"; len(res.Backup) < len(want) || res.Backup[:len(want)] != want {
		t.Fatalf("backup %q", res.Backup)
	}
}

// Each framework names the other's folders as a conflict, and only the other's.
func TestConflicts(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"hmp-core", "sb-core", "sb-ui", "charselect", "rp-chat", "spells", "mine"} {
		if err := os.MkdirAll(filepath.Join(dir, "resources", d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := Foundations.Conflicts(dir)
	if want := []string{"charselect", "rp-chat", "sb-core", "sb-ui", "spells"}; !equal(got, want) {
		t.Fatalf("Foundations conflicts %v, want %v", got, want)
	}
	if got, want := SpellBox.Conflicts(dir), []string{"hmp-core"}; !equal(got, want) {
		t.Fatalf("Spell-Box conflicts %v, want %v", got, want)
	}
	if !SpellBox.Present(dir) || !Foundations.Present(dir) {
		t.Fatal("Present")
	}
	empty := t.TempDir()
	if SpellBox.Present(empty) || len(SpellBox.Conflicts(empty)) != 0 {
		t.Fatal("empty server")
	}
}

func TestRegistry(t *testing.T) {
	if fs := ForGame("arcane-mp"); len(fs) != 2 || fs[0] != Foundations || fs[1] != SpellBox {
		t.Fatalf("ForGame = %v", fs)
	}
	if len(ForGame("kcd")) != 0 {
		t.Fatal("frameworks for another game")
	}
	if f, ok := ByID("spellbox"); !ok || f != SpellBox {
		t.Fatal("ByID")
	}
	if _, ok := ByID("nope"); ok {
		t.Fatal("ByID found an unknown id")
	}
	if SpellBox.asset("0.2.34") != "spell-box-0.2.34.zip" || Foundations.asset("1.0.0") != "hmp-foundations-v1.0.0.zip" {
		t.Fatal("asset names")
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A folder that can't be moved (a file in it is open) leaves the server exactly as it was: the folders moved
// before it come back, so it never ends up with half the resources updated.
func TestSwapAllOrNothing(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("an open file only blocks moving its folder on Windows")
	}
	dir := t.TempDir()
	for _, n := range []string{"sb-core", "sb-ui"} {
		write(t, filepath.Join(dir, "resources", n, "package.json"), `{"version":"0.2.33"}`)
	}
	lock, err := os.Open(filepath.Join(dir, "resources", "sb-ui", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	_, err = SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "in use") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if v := SpellBox.Installed(dir); v != "0.2.33" {
		t.Fatalf("sb-core is %q after a failed swap", v)
	}
	if got := read(t, filepath.Join(dir, "resources", "sb-ui", "package.json")); got != `{"version":"0.2.33"}` {
		t.Fatalf("sb-ui = %q", got)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "backups")); len(entries) != 0 {
		t.Fatalf("backup left behind: %v", entries)
	}
}
