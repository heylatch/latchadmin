package release

import (
	"os"
	"path/filepath"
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

// A server on 2.0 with a kept 1.0: switching installs 1.0's runtime, keeps today's server.json and data/, and
// keeps 2.0 so it can switch back.
func TestSwitch(t *testing.T) {
	dir := t.TempDir()
	runtime := []string{"Server.exe", "libnode.dll"}
	write(t, filepath.Join(dir, "Server.exe"), "exe 1.0")
	write(t, filepath.Join(dir, "libnode.dll"), "node 1.0")
	write(t, filepath.Join(dir, "server.json"), `{"port":1}`)
	write(t, filepath.Join(dir, "data", "a.json"), "old data")
	old, err := makeBackup(dir, "1.0", runtime, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	write(t, filepath.Join(dir, "Server.exe"), "exe 2.0")
	write(t, filepath.Join(dir, "libnode.dll"), "node 2.0")
	write(t, filepath.Join(dir, "server.json"), `{"port":2}`)
	write(t, filepath.Join(dir, "data", "a.json"), "new data")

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

	// And back, this time with the settings of that moment.
	if _, v, err = Switch(dir, cur.Name, "1.0", nil, 0, true); err != nil || v != "2.0" {
		t.Fatalf("switch back: %q %v", v, err)
	}
	if got := read(t, filepath.Join(dir, "libnode.dll")); got != "node 2.0" {
		t.Fatalf("libnode = %q", got)
	}
	if got := read(t, filepath.Join(dir, "data", "a.json")); got != "new data" {
		t.Fatalf("data = %q", got)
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

// Pruning keeps the newest ones and never the version being switched to.
func TestPruneProtects(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	var names []string
	for _, v := range []string{"1", "2", "3", "4"} {
		b, err := makeBackup(dir, v, []string{"Server.exe"}, 10, "")
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, b.Name)
		time.Sleep(1100 * time.Millisecond) // backup names carry the second
	}
	pruneBackups(dir, 2, names[0])
	left := map[string]bool{}
	for _, b := range Backups(dir) {
		left[b.Name] = true
	}
	if len(left) != 3 || !left[names[0]] || !left[names[3]] || !left[names[2]] || left[names[1]] {
		t.Fatalf("left %v", left)
	}
}

// Only the newest backup of a version is kept: switching back and forth doesn't fill the list with copies.
func TestPruneOnePerVersion(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "Server.exe"), "x")
	var names []string
	for _, v := range []string{"1", "2", "1"} {
		b, err := makeBackup(dir, v, []string{"Server.exe"}, 10, "")
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, b.Name)
		time.Sleep(1100 * time.Millisecond)
	}
	left := map[string]bool{}
	for _, b := range Backups(dir) {
		left[b.Name] = true
	}
	if len(left) != 2 || left[names[0]] || !left[names[1]] || !left[names[2]] {
		t.Fatalf("left %v", left)
	}
}
