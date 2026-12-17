package release

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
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

func names(dir string) map[string]string {
	out := map[string]string{}
	for _, b := range Backups(dir) {
		out[b.Name] = b.Version
	}
	return out
}

// backupAt makes a backup with a creation time apart from the others (names carry the second, so a real clock
// would need a second between them).
func backupAt(t *testing.T, dir, version string, files []string, at time.Time) Backup {
	t.Helper()
	b, err := makeBackup(dir, version, files)
	if err != nil {
		t.Fatal(err)
	}
	nb := b
	nb.Name = "pre-" + version + "-" + at.UTC().Format("20060102-150405")
	nb.CreatedAt = at
	if err := os.Rename(filepath.Join(dir, backupDir, b.Name), filepath.Join(dir, backupDir, nb.Name)); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, backupDir, nb.Name, "backup.json"), `{"name":"`+nb.Name+`","version":"`+version+`","createdAt":"`+at.UTC().Format(time.RFC3339)+`","files":["`+strings.Join(nb.Files, `","`)+`"]}`)
	return nb
}

// A server on 2.0 with a kept 1.0: switching installs 1.0's runtime, keeps today's server.json and data/, and
// keeps 2.0 so it can switch back.
func TestSwitch(t *testing.T) {
	dir := t.TempDir()
	runtime := []string{"Server.exe", "libnode.dll"}
	write(t, filepath.Join(dir, "Server.exe"), "exe 1.0")
	write(t, filepath.Join(dir, "libnode.dll"), "node 1.0")
	write(t, filepath.Join(dir, "server.json"), `{"port":1}`)
	write(t, filepath.Join(dir, "data", "a.json"), "old data")
	old := backupAt(t, dir, "1.0", runtime, time.Now().Add(-time.Hour))
	write(t, filepath.Join(dir, "Server.exe"), "exe 2.0")
	write(t, filepath.Join(dir, "libnode.dll"), "node 2.0")
	write(t, filepath.Join(dir, "server.json"), `{"port":2}`)
	write(t, filepath.Join(dir, "data", "a.json"), "new data")
	write(t, filepath.Join(dir, "data", "added.json"), "added in 2.0")

	cur, v, err := Switch(dir, old.Name, "2.0", nil, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if v != "1.0" || cur.Version != "2.0" {
		t.Fatalf("switched to %q, kept %q", v, cur.Version)
	}
	if got := read(t, filepath.Join(dir, "Server.exe")); got != "exe 1.0" {
		t.Fatalf("exe = %q", got)
	}
	if got := read(t, filepath.Join(dir, "server.json")); got != `{"port":2}` {
		t.Fatalf("server.json changed: %q", got)
	}
	if got := read(t, filepath.Join(dir, "data", "a.json")); got != "new data" {
		t.Fatalf("data changed: %q", got)
	}

	// Back to 1.0's settings of that moment: data/ is as it was then, the file added later is gone (it is in the
	// backup of 2.0).
	if _, v, err = Switch(dir, old.Name, "1.0", nil, 0, true); err != nil || v != "1.0" {
		t.Fatalf("switch with data: %q %v", v, err)
	}
	if got := read(t, filepath.Join(dir, "data", "a.json")); got != "old data" {
		t.Fatalf("data = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "added.json")); err == nil {
		t.Fatal("data/ was merged, not replaced")
	}
	if got := read(t, filepath.Join(dir, "server.json")); got != `{"port":1}` {
		t.Fatalf("server.json = %q", got)
	}
	if got := read(t, filepath.Join(dir, backupDir, cur.Name, "data", "added.json")); got != "added in 2.0" {
		t.Fatalf("2.0's data not kept: %q", got)
	}
	// Nothing is left beside data/.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Fatalf("left %s", e.Name())
		}
	}
}

func TestSwitchRefusesBadNames(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"", "..", "../x", `a\b`, "missing"} {
		if _, _, err := Switch(dir, name, "1.0", nil, 0, false); err == nil {
			t.Fatalf("%q accepted", name)
		}
	}
}

// With 10 versions allowed and 8 kept, a switch deletes nothing: the keep setting is the server's, not the default.
func TestSwitchKeepsTen(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	start := time.Now().Add(-24 * time.Hour)
	var kept []Backup
	for i, v := range []string{"1.0.1", "1.0.2", "1.0.3", "1.0.4", "1.0.5", "1.0.6", "1.0.7", "1.0.8"} {
		kept = append(kept, backupAt(t, dir, v, []string{"Server.exe"}, start.Add(time.Duration(i)*time.Minute)))
	}
	if _, _, err := Switch(dir, kept[0].Name, "1.0.9", []string{"Server.exe"}, 10, false); err != nil {
		t.Fatal(err)
	}
	if got := names(dir); len(got) != 9 {
		t.Fatalf("%d left: %v", len(got), got)
	}
}

// The installed version's backup is free: keep counts the versions to go back to.
func TestPruneInstalledFree(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	start := time.Now().Add(-time.Hour)
	var bs []Backup
	for i, v := range []string{"1", "2", "3", "4"} {
		bs = append(bs, backupAt(t, dir, v, []string{"Server.exe"}, start.Add(time.Duration(i)*time.Minute)))
	}
	Prune(dir, 2, "1")
	got := names(dir)
	if len(got) != 3 || got[bs[0].Name] == "" || got[bs[3].Name] == "" || got[bs[2].Name] == "" {
		t.Fatalf("left %v", got)
	}
}

// Pruning keeps the newest ones and never the backup being switched to.
func TestPruneProtects(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	start := time.Now().Add(-time.Hour)
	var bs []Backup
	for i, v := range []string{"1", "2", "3", "4"} {
		bs = append(bs, backupAt(t, dir, v, []string{"Server.exe"}, start.Add(time.Duration(i)*time.Minute)))
	}
	pruneBackups(dir, 2, "", bs[0].Name)
	got := names(dir)
	if len(got) != 3 || got[bs[0].Name] == "" || got[bs[3].Name] == "" || got[bs[2].Name] == "" {
		t.Fatalf("left %v", got)
	}
}

// Only the newest backup of a version is kept: switching back and forth doesn't fill the list with copies.
func TestPruneOnePerVersion(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	start := time.Now().Add(-time.Hour)
	var bs []Backup
	for i, v := range []string{"1", "2", "1"} {
		bs = append(bs, backupAt(t, dir, v, []string{"Server.exe"}, start.Add(time.Duration(i)*time.Minute)))
	}
	Prune(dir, 10, "3")
	got := names(dir)
	if len(got) != 2 || got[bs[0].Name] != "" || got[bs[1].Name] == "" || got[bs[2].Name] == "" {
		t.Fatalf("left %v", got)
	}
}

// makeBackup deletes nothing: a failed update must not cost a kept version.
func TestBackupNeverPrunes(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	start := time.Now().Add(-time.Hour)
	for i := 0; i < 12; i++ {
		backupAt(t, dir, "1.0."+string(rune('a'+i)), []string{"Server.exe"}, start.Add(time.Duration(i)*time.Minute))
	}
	if got := names(dir); len(got) != 12 {
		t.Fatalf("%d left", len(got))
	}
}

// The backup of the running version holds every runtime file: what any kept backup holds, the known companions,
// the binaries and files in sub-folders, but not data/, server.json or LatchAdmin's own folders.
func TestCurrentRuntime(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Server.exe", "Custom.exe", "libnode.dll", "crashpad_handler.exe", "old.dll", "sub/a.pak", "new.dll", "server.json", "data/x.json", "notes.txt"} {
		write(t, filepath.Join(dir, filepath.FromSlash(n)), n)
	}
	backupAt(t, dir, "0.9", []string{"old.dll"}, time.Now().Add(-time.Hour))
	got := currentRuntime(dir, []string{"new.dll", "sub/a.pak", "missing.dll", "data/x.json", "../up", ".latchadmin-staging/x"}, []string{"Server.exe", "Custom.exe", "Other.exe"})
	want := []string{"Custom.exe", "Server.exe", "crashpad_handler.exe", "libnode.dll", "new.dll", "old.dll", "sub/a.pak"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// A failed switch puts the running version back; when that fails too, the message names the files.
func TestRollbackNamesFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	b := backupAt(t, dir, "1.0", []string{"Server.exe"}, time.Now().Add(-time.Hour))
	if err := rollback(dir, b, nil, os.ErrInvalid); err == nil || !strings.Contains(err.Error(), "was put back") {
		t.Fatalf("%v", err)
	}
	os.Remove(filepath.Join(dir, backupDir, b.Name, "Server.exe"))
	err := rollback(dir, b, nil, os.ErrInvalid)
	if err == nil || strings.Contains(err.Error(), "was put back)") || !strings.Contains(err.Error(), "failed too for Server.exe") || !strings.Contains(err.Error(), b.Name) {
		t.Fatalf("%v", err)
	}
}

// A switch that can't write a file puts the version that was running back.
func TestSwitchRollsBack(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "exe 1.0")
	write(t, filepath.Join(dir, "libnode.dll"), "node 1.0")
	old := backupAt(t, dir, "1.0", []string{"Server.exe", "libnode.dll"}, time.Now().Add(-time.Hour))
	write(t, filepath.Join(dir, "Server.exe"), "exe 2.0")
	os.Remove(filepath.Join(dir, "libnode.dll"))
	write(t, filepath.Join(dir, "libnode.dll", "blocker"), "a folder where a file goes")
	_, _, err := Switch(dir, old.Name, "2.0", nil, 0, false)
	if err == nil || !strings.Contains(err.Error(), "was put back") {
		t.Fatalf("%v", err)
	}
	if got := read(t, filepath.Join(dir, "Server.exe")); got != "exe 2.0" {
		t.Fatalf("exe = %q", got)
	}
}

// Read-only files (from a zip, or set by the owner) are replaced, and copies are writable.
func TestCopyOverReadOnly(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	write(t, src, "new")
	if err := os.Chmod(src, 0o444); err != nil {
		t.Fatal(err)
	}
	write(t, dst, "old")
	if err := os.Chmod(dst, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dst)
	if err != nil || info.Mode().Perm()&0o200 == 0 || read(t, dst) != "new" {
		t.Fatalf("%v %v", info.Mode(), err)
	}
	if _, err := os.Stat(dst + ".latchadmin-tmp"); err == nil {
		t.Fatal("temp file left")
	}
}

func TestMakeExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec bits")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "ArcaneMPServer"), "x")
	write(t, filepath.Join(dir, "crashpad_handler"), "x")
	write(t, filepath.Join(dir, "libnode.so"), "x")
	makeExecutable(dir, []string{"ArcaneMPServer", "../x"})
	for n, want := range map[string]bool{"ArcaneMPServer": true, "crashpad_handler": true, "libnode.so": false} {
		info, _ := os.Stat(filepath.Join(dir, n))
		if got := info.Mode().Perm()&0o100 != 0; got != want {
			t.Fatalf("%s: %v", n, info.Mode())
		}
	}
}

// What an update or install cut short leaves is removed at start; real backups stay.
func TestLeftovers(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	real := backupAt(t, dir, "1.0", []string{"Server.exe"}, time.Now().Add(-time.Hour))
	write(t, filepath.Join(dir, ".latchadmin-staging", "Server.exe"), "x")
	write(t, filepath.Join(dir, ".spellbox-staging", "x", "a.lua"), "x")
	write(t, filepath.Join(dir, "resources", "latchadmin.latchadmin-new", "package.json"), "{}")
	write(t, filepath.Join(dir, backupDir, "pre-2.0-20260101-000000", "Server.exe"), "half")
	write(t, filepath.Join(dir, backupDir, "mine", "notes.txt"), "the owner's")
	got := Leftovers(dir)
	slices.Sort(got)
	want := []string{".latchadmin-staging", ".spellbox-staging", "backups/pre-2.0-20260101-000000", "resources/latchadmin.latchadmin-new"}
	if !slices.Equal(got, want) {
		t.Fatalf("removed %v", got)
	}
	if names(dir)[real.Name] == "" {
		t.Fatal("real backup removed")
	}
	if _, err := os.Stat(filepath.Join(dir, backupDir, "mine", "notes.txt")); err != nil {
		t.Fatal("owner's folder removed")
	}
}
