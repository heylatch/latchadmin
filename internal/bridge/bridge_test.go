package bridge

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstallUpdateRemove(t *testing.T) {
	dir := t.TempDir()
	changed, err := Install(dir)
	if err != nil || !changed {
		t.Fatalf("first install: %v %v", changed, err)
	}
	for _, f := range []string{"package.json", "server.js", "client.js", "ui/index.html"} {
		if _, err := os.Stat(filepath.Join(dir, "resources", Folder, filepath.FromSlash(f))); err != nil {
			t.Fatalf("missing %s", f)
		}
	}
	if changed, _ := Install(dir); changed {
		t.Fatal("second install changed an up-to-date resource")
	}
	// A hand-edited file is put back.
	_ = os.WriteFile(filepath.Join(dir, "resources", Folder, "server.js"), []byte("// edited"), 0o644)
	if changed, _ := Install(dir); !changed {
		t.Fatal("edited file not restored")
	}
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources", Folder)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("not removed")
	}
}

func TestLeavesSomeoneElsesFolderAlone(t *testing.T) {
	dir := t.TempDir()
	theirs := filepath.Join(dir, "resources", Folder)
	_ = os.MkdirAll(theirs, 0o755)
	_ = os.WriteFile(filepath.Join(theirs, "package.json"), []byte(`{"name":"latchadmin","version":"9.9.9"}`), 0o644)
	if _, err := Install(dir); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("install over someone else's folder: %v", err)
	}
	if err := Remove(dir); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("remove someone else's folder: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(theirs, "package.json")); !strings.Contains(string(b), "9.9.9") {
		t.Fatal("their folder was changed")
	}
}

func TestNotices(t *testing.T) {
	n := RestartWarning("tr", 299)
	if n.Kind != "restart" || n.Seconds != 299 || !strings.Contains(n.Title, "5 dakika") {
		t.Fatalf("%+v", n)
	}
	if a := Announcement("en", "Hi", "There", "ilimix"); a.Label != "Announcement from ilimix" {
		t.Fatalf("%+v", a)
	}
}

// What an interrupted update leaves (some of the resource's own files, no package.json) is still LatchAdmin's: it
// is repaired, not reported as someone else's folder.
func TestRepairsPartialFolder(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "resources", Folder)
	_ = os.MkdirAll(filepath.Join(target, "ui"), 0o755)
	_ = os.WriteFile(filepath.Join(target, "server.js"), []byte("// old"), 0o644)
	_ = os.WriteFile(filepath.Join(target, "ui", "index.html.latchadmin-tmp"), []byte("half"), 0o644)
	changed, err := Install(dir)
	if err != nil || !changed {
		t.Fatalf("repair: %v %v", changed, err)
	}
	if !complete(target) {
		t.Fatal("not complete after repair")
	}
	for _, d := range []string{stagingDir, oldDir} {
		if _, err := os.Stat(filepath.Join(dir, d)); err == nil {
			t.Fatalf("%s left behind", d)
		}
	}
	// A folder without package.json that has a file of its own isn't LatchAdmin's.
	other := t.TempDir()
	theirs := filepath.Join(other, "resources", Folder)
	_ = os.MkdirAll(theirs, 0o755)
	_ = os.WriteFile(filepath.Join(theirs, "server.js"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(theirs, "mine.lua"), []byte("x"), 0o644)
	if _, err := Install(other); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("someone else's folder: %v", err)
	}
}

// A file held open in the old copy leaves it whole (Windows): never a half resource that turns notices off.
func TestLockedUpdateKeepsOldCopy(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("an open file only blocks moving its folder on Windows")
	}
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "resources", Folder)
	_ = os.WriteFile(filepath.Join(target, "client.js"), []byte("// edited"), 0o644)
	lock, err := os.Open(filepath.Join(target, "server.js"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := Install(dir); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("err = %v", err)
	}
	for _, f := range []string{"package.json", "server.js", "client.js", "ui/index.html"} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(f))); err != nil {
			t.Fatalf("%s lost", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, stagingDir)); err == nil {
		t.Fatal("staging left behind")
	}
	lock.Close()
	if changed, err := Install(dir); err != nil || !changed {
		t.Fatalf("after unlock: %v %v", changed, err)
	}
}
