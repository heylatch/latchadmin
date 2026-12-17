package frameworks

import (
	"archive/zip"
	"bytes"
	"errors"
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

// Files the owner put deeper into a folder the release also has (pictures in sb-billboards/images/) are kept.
func TestKeepIsRecursive(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "resources", "sb-core")
	write(t, filepath.Join(core, "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(core, "dist", "server.js"), "old")
	write(t, filepath.Join(core, "images", "mine.png"), "picture")
	write(t, filepath.Join(core, "config", "owner.txt"), "note")

	res, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(core, "dist", "server.js")); got != "new" {
		t.Fatalf("release file = %q", got)
	}
	if got := read(t, filepath.Join(core, "images", "mine.png")); got != "picture" {
		t.Fatalf("picture = %q", got)
	}
	if got := read(t, filepath.Join(core, "config", "owner.txt")); got != "note" {
		t.Fatalf("note = %q", got)
	}
	if !equal(res.Kept, []string{"sb-core/config", "sb-core/images"}) {
		t.Fatalf("kept %v", res.Kept)
	}
}

// When a step after the swap fails (here: data/ is a file, so the example configs can't be copied), the new folders
// go back out and the old ones back in.
func TestRollbackAfterSwap(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "resources", "hmp-core")
	write(t, filepath.Join(core, "package.json"), `{"version":"1.0.0"}`)
	write(t, filepath.Join(core, "config", "core.json"), "mine")
	write(t, filepath.Join(dir, "data"), "not a folder")

	res, err := Foundations.install(foundationsZip(t, "1.1.0"), dir, "1.1.0", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") || errors.Is(err, ErrNotRestored) || !res.RolledBack {
		t.Fatalf("err = %v, result %+v", err, res)
	}
	if v := Foundations.Installed(dir); v != "1.0.0" {
		t.Fatalf("installed %q after a rollback", v)
	}
	if got := read(t, filepath.Join(core, "config", "core.json")); got != "mine" {
		t.Fatalf("config = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", "hmp-lib")); err == nil {
		t.Fatal("a resource new in the release stayed")
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "backups")); len(entries) != 0 {
		t.Fatalf("backup left behind: %v", entries)
	}
}

// Only the core folder makes a framework present: a lone hmp-discord doesn't.
func TestPresentNeedsCore(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources", "hmp-discord"), 0o755); err != nil {
		t.Fatal(err)
	}
	if Foundations.Present(dir) {
		t.Fatal("hmp-discord alone counts as Foundations")
	}
	write(t, filepath.Join(dir, "resources", "HMP-Core", "package.json"), "{}")
	if !Foundations.Present(dir) {
		t.Fatal("HMP-Core not found")
	}
	if c := SpellBox.Conflicts(dir); len(c) != 2 {
		t.Fatalf("conflicts %v", c)
	}
}

// A folder named in another case is replaced by the release's folder and kept in the backup under its own name.
func TestCaseInsensitiveReplace(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "resources", "SB-Core")
	write(t, filepath.Join(old, "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(old, "config", "core.json"), "mine")

	res, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "resources"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !equal(names, []string{"sb-core", "sb-ui"}) {
		t.Fatalf("resources %v", names)
	}
	if got := read(t, filepath.Join(dir, "resources", "sb-core", "config", "core.json")); got != "mine" {
		t.Fatalf("config = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups", res.Backup, "SB-Core", "package.json")); err != nil {
		t.Fatal("backup doesn't hold SB-Core")
	}
}

// Two folders that differ only in case (Linux) are refused before anything moves.
func TestCaseDuplicatesRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows folders can't differ only in case")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "resources", "sb-core", "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(dir, "resources", "SB-Core", "package.json"), `{"version":"0.2.30"}`)
	_, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "differ only in upper and lower case") {
		t.Fatalf("err = %v", err)
	}
}

// Folders with the prefix that the release doesn't have stay, and are named.
func TestNotInRelease(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "resources", "sb-core", "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(dir, "resources", "sb-old", "package.json"), `{}`)
	write(t, filepath.Join(dir, "resources", "sb-mine", "package.json"), `{}`)
	res, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if !equal(res.NotInRelease, []string{"sb-mine", "sb-old"}) {
		t.Fatalf("not in release %v", res.NotInRelease)
	}
	for _, n := range res.NotInRelease {
		if _, err := os.Stat(filepath.Join(dir, "resources", n, "package.json")); err != nil {
			t.Fatalf("%s was moved", n)
		}
	}
}

// Only the newest three backups of a framework are kept; another framework's and unfinished ones are left alone.
func TestPruneBackups(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"spellbox-0.2.30-20260101-000000", "spellbox-0.2.31-20260102-000000", "spellbox-0.2.32-20260103-000000", "foundations-1.0.0-20250101-000000"} {
		write(t, filepath.Join(dir, "backups", n, "sb-core", "package.json"), "{}")
	}
	write(t, filepath.Join(dir, "backups", "spellbox-0.2.29-20251201-000000", journalName), "{}")
	write(t, filepath.Join(dir, "resources", "sb-core", "package.json"), `{"version":"0.2.33"}`)
	res, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{"foundations-1.0.0-20250101-000000", "spellbox-0.2.29-20251201-000000", "spellbox-0.2.31-20260102-000000", "spellbox-0.2.32-20260103-000000", res.Backup}
	if !equal(names, want) {
		t.Fatalf("backups %v, want %v", names, want)
	}
}

// A release tagged with a suffix installs like any other.
func TestSuffixVersion(t *testing.T) {
	dir := t.TempDir()
	if _, err := SpellBox.install(spellBoxZip(t, "0.3.0-beta.1"), dir, "0.3.0-beta.1", func(string) {}); err != nil {
		t.Fatal(err)
	}
	if v := SpellBox.Installed(dir); v != "0.3.0-beta.1" {
		t.Fatalf("installed %q", v)
	}
	for _, v := range []string{"0.3.0", "0.3.0-beta.1", "1.2.3-rc1"} {
		if !versionRe.MatchString(v) {
			t.Errorf("%s refused", v)
		}
	}
	for _, v := range []string{"0.3", "0.3.0-", "0.3.0-../x", "0.3.0-a/b", "0.3.0 beta"} {
		if versionRe.MatchString(v) {
			t.Errorf("%s accepted", v)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"0.3.0", "0.3.0-beta.1", 1},
		{"0.3.0-beta.1", "0.3.0", -1},
		{"0.3.0-beta.2", "0.3.0-beta.10", -1},
		{"0.3.0-alpha", "0.3.0-beta", -1},
		{"0.3.0-beta.1", "0.2.9", 1},
		{"0.10.0", "0.9.0", 1},
		{"1.0.0", "1.0.0", 0},
		{"0.3.0-beta", "0.3.0-beta.1", -1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// An update cut off halfway (the panel stopped) is undone at the next start: the old folders come back.
func TestRecoverUndoesHalfSwap(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, "backups", "spellbox-0.2.33-20260101-000000")
	write(t, filepath.Join(backup, "sb-core", "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(backup, "sb-ui", "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(dir, "resources", "sb-core", "package.json"), `{"version":"0.2.34"}`)
	if err := writeJournal(backup, swapJournal{Framework: "spellbox", Version: "0.2.34", Previous: "0.2.33",
		Moved: []swapPair{{"sb-core", "sb-core"}, {"sb-ui", "sb-ui"}}, New: []string{"sb-core", "sb-ui", "sb-new"}}); err != nil {
		t.Fatal(err)
	}
	lines := RecoverSwaps(dir)
	if len(lines) != 1 || !strings.Contains(lines[0], "put back") {
		t.Fatalf("lines %v", lines)
	}
	if v := SpellBox.Installed(dir); v != "0.2.33" {
		t.Fatalf("installed %q", v)
	}
	if got := read(t, filepath.Join(dir, "resources", "sb-ui", "package.json")); got != `{"version":"0.2.33"}` {
		t.Fatalf("sb-ui = %q", got)
	}
	if _, err := os.Stat(backup); err == nil {
		t.Fatal("backup and journal left behind")
	}
	if again := RecoverSwaps(dir); len(again) != 0 {
		t.Fatalf("second run: %v", again)
	}
}

// A swap that had finished moving gets the owner's files copied over and its journal removed.
func TestRecoverFinishesSwap(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, "backups", "spellbox-0.2.33-20260101-000000")
	write(t, filepath.Join(backup, "sb-core", "package.json"), `{"version":"0.2.33"}`)
	write(t, filepath.Join(backup, "sb-core", "config", "core.json"), "mine")
	write(t, filepath.Join(dir, "resources", "sb-core", "package.json"), `{"version":"0.2.34"}`)
	if err := writeJournal(backup, swapJournal{Framework: "spellbox", Version: "0.2.34", Previous: "0.2.33",
		Moved: []swapPair{{"sb-core", "sb-core"}}, New: []string{"sb-core"}}); err != nil {
		t.Fatal(err)
	}
	lines := RecoverSwaps(dir)
	if len(lines) != 1 || !strings.Contains(lines[0], "finished") {
		t.Fatalf("lines %v", lines)
	}
	if v := SpellBox.Installed(dir); v != "0.2.34" {
		t.Fatalf("installed %q", v)
	}
	if got := read(t, filepath.Join(dir, "resources", "sb-core", "config", "core.json")); got != "mine" {
		t.Fatalf("config = %q", got)
	}
	if _, err := os.Stat(filepath.Join(backup, journalName)); err == nil {
		t.Fatal("journal left behind")
	}
	if _, err := os.Stat(filepath.Join(backup, "sb-core")); err != nil {
		t.Fatal("backup removed")
	}
}

// An install first undoes an earlier one that was cut off, then runs on the restored folders.
func TestInstallFinishesPendingSwap(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, "backups", "spellbox-0.2.32-20260101-000000")
	write(t, filepath.Join(backup, "sb-core", "package.json"), `{"version":"0.2.32"}`)
	write(t, filepath.Join(backup, "sb-core", "config", "core.json"), "mine")
	if err := writeJournal(backup, swapJournal{Framework: "spellbox", Version: "0.2.33", Previous: "0.2.32",
		Moved: []swapPair{{"sb-core", "sb-core"}}, New: []string{"sb-core", "sb-ui"}}); err != nil {
		t.Fatal(err)
	}
	res, err := SpellBox.install(spellBoxZip(t, "0.2.34"), dir, "0.2.34", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Recovered) != 1 || res.Previous != "0.2.32" {
		t.Fatalf("result %+v", res)
	}
	if got := read(t, filepath.Join(dir, "resources", "sb-core", "config", "core.json")); got != "mine" {
		t.Fatalf("config = %q", got)
	}
}

// The old build's dist/ files aren't carried into the new version; the owner's files elsewhere are.
func TestKeepSkipsOldBuild(t *testing.T) {
	oldDir, newDir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(oldDir, "dist", "old-chunk.js"), "old")
	write(t, filepath.Join(oldDir, "images", "mine.png"), "mine")
	write(t, filepath.Join(newDir, "dist", "server.js"), "new")
	write(t, filepath.Join(newDir, "images", "welcome.png"), "ship")
	kept, err := keepRuntimeFiles(oldDir, newDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(newDir, "dist", "old-chunk.js")); err == nil {
		t.Fatal("old build file carried over")
	}
	if got := read(t, filepath.Join(newDir, "images", "mine.png")); got != "mine" {
		t.Fatalf("owner picture lost: %q", got)
	}
	if !equal(kept, []string{"images/mine.png"}) {
		t.Fatalf("kept %v", kept)
	}
}
