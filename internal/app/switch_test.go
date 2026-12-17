package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/store"
)

func TestGoesBack(t *testing.T) {
	cases := []struct {
		v, from, latest string
		kept            []string
		want            bool
	}{
		{"1.0.0", "2.0.0", "", nil, true},           // older than the version left, latest unknown
		{"1.1.0", "1.0.0", "2.0.0", nil, true},      // newer than the one left, still behind the latest
		{"2.0.0", "1.0.0", "2.0.0", nil, false},     // the latest
		{"1.5.0", "", "", []string{"2.0.0"}, true},  // nothing known but a newer kept version
		{"2.0.0", "", "", []string{"1.0.0"}, false}, // newest of everything
		{"unknown", "2.0.0", "2.0.0", nil, true},    // a version that isn't known was picked on purpose
		{"1.0.0", "unknown", "", []string{"0.9.0"}, false},
	}
	for _, c := range cases {
		if got := goesBack(c.v, c.from, c.latest, c.kept); got != c.want {
			t.Errorf("goesBack(%q, %q, %q, %v) = %v", c.v, c.from, c.latest, c.kept, got)
		}
	}
}

// waitJob waits for a job and returns its error ("" when it worked).
func waitJob(t *testing.T, j *Job) string {
	t.Helper()
	for i := 0; i < 200; i++ {
		if s := j.Snapshot(); s.Finished {
			return s.Error
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("job didn't finish")
	return ""
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// keptBackup writes a backup as release.makeBackup would.
func keptBackup(t *testing.T, dir, name, version string, at time.Time) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "backups", name, "Custom.exe"), "exe "+version)
	writeFile(t, filepath.Join(dir, "backups", name, "backup.json"), `{"name":"`+name+`","version":"`+version+`","createdAt":"`+at.UTC().Format(time.RFC3339)+`","files":["Custom.exe"]}`)
}

// Switching an imported server back to a backup of an unknown version clears the stored number (the server's own
// answer is shown instead) and turns automatic updates off even when the latest version isn't known.
func TestSwitchVersionUnknown(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Custom.exe"), "exe 2.0.0")
	keptBackup(t, dir, "pre-unknown-20260101-000000", "unknown", time.Now().Add(-time.Hour))
	a := testApp(t, store.Server{ID: "s1", Name: "S", Game: "arcane-mp", Dir: dir, Exe: "Custom.exe", Version: "2.0.0", GameUpdate: "restart"})
	j, err := a.SwitchVersion("s1", "pre-unknown-20260101-000000", false, "test")
	if err != nil {
		t.Fatal(err)
	}
	if e := waitJob(t, j); e != "" {
		t.Fatal(e)
	}
	sv, _ := a.Store.Server("s1")
	if sv.Version != "" || sv.GameUpdate != "manual" {
		t.Fatalf("version %q, updates %q", sv.Version, sv.GameUpdate)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Custom.exe")); string(b) != "exe unknown" {
		t.Fatalf("exe = %q", b)
	}
}

// Going back to an older version turns automatic updates off without a known latest version.
func TestSwitchVersionOlderTurnsUpdatesOff(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Custom.exe"), "exe 2.0.0")
	keptBackup(t, dir, "pre-1.0.0-20260101-000000", "1.0.0", time.Now().Add(-time.Hour))
	a := testApp(t, store.Server{ID: "s1", Name: "S", Game: "arcane-mp", Dir: dir, Exe: "Custom.exe", Version: "2.0.0", GameUpdate: "empty"})
	j, err := a.SwitchVersion("s1", "pre-1.0.0-20260101-000000", false, "test")
	if err != nil {
		t.Fatal(err)
	}
	if e := waitJob(t, j); e != "" {
		t.Fatal(e)
	}
	sv, _ := a.Store.Server("s1")
	if sv.Version != "1.0.0" || sv.GameUpdate != "manual" {
		t.Fatalf("version %q, updates %q", sv.Version, sv.GameUpdate)
	}
}

// What an update or install cut short leaves is removed when the panel starts, and the server's console says so.
func TestBootCleansLeftovers(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".latchadmin-staging", "x"), "x")
	writeFile(t, filepath.Join(dir, "backups", "pre-1.0.0-20260101-000000", "x"), "half")
	a := testApp(t, store.Server{ID: "s1", Name: "S", Game: "arcane-mp", Dir: dir})
	a.Boot()
	for _, p := range []string{".latchadmin-staging", "backups/pre-1.0.0-20260101-000000"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s left", p)
		}
	}
	lines, _, cancel := a.Proc("s1").Subscribe()
	cancel()
	found := false
	for _, l := range lines {
		found = found || strings.Contains(l.Text, "Removed .latchadmin-staging")
	}
	if !found {
		t.Fatalf("not in the console: %v", lines)
	}
}

func TestFilesIn(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b/c", "b/d", "e"} {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(n)), n)
	}
	if got := filesIn(dir, 3); len(got) != 3 || got[0] != "a" || got[1] != "b/c" {
		t.Fatalf("%v", got)
	}
}

// A file another program holds is named, so the owner knows what keeps the folder from being empty.
func TestUndoInstallNamesHeldFiles(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("an open file doesn't stop removal outside Windows")
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Server.exe"), "x")
	writeFile(t, filepath.Join(dir, "data", "held.json"), "x")
	f, err := os.Open(filepath.Join(dir, "data", "held.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	left := undoInstall(dir, false)
	if len(left) != 1 || left[0] != "data/held.json" {
		t.Fatalf("%v", left)
	}
	if _, err := os.Stat(filepath.Join(dir, "Server.exe")); err == nil {
		t.Fatal("the rest wasn't removed")
	}
}
