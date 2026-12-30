package bridge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var newFiles = []string{"package.json", "dist/server.js", "dist/client.js", "web/index.html", "web/app.js", "web/style.css", "web/fonts/geist.woff2", "web/fonts/geist-mono.woff2", "web/fonts/OFL.txt", "types/latchadmin.d.ts"}

func TestInstallUpdateRemove(t *testing.T) {
	dir := t.TempDir()
	changed, err := Install(dir)
	if err != nil || !changed {
		t.Fatalf("first install: %v %v", changed, err)
	}
	for _, f := range newFiles {
		if _, err := os.Stat(filepath.Join(dir, "resources", Folder, filepath.FromSlash(f))); err != nil {
			t.Fatalf("missing %s", f)
		}
	}
	if changed, _ := Install(dir); changed {
		t.Fatal("second install changed an up-to-date resource")
	}
	// A hand-edited file is put back.
	_ = os.WriteFile(filepath.Join(dir, "resources", Folder, "dist", "server.js"), []byte("// edited"), 0o644)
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
	// every notice language has every text, and an unknown one falls back to English
	for lang, tx := range texts {
		for key := range texts["en"] {
			if tx[key] == "" {
				t.Errorf("%s: %s missing", lang, key)
			}
		}
		if r := RestartWarning(lang, 120); strings.Contains(r.Title, "%") || !strings.Contains(r.Title, "2") {
			t.Errorf("%s: %q", lang, r.Title)
		}
		if a := Announcement(lang, "", "", "ada"); !strings.Contains(a.Label, "ada") {
			t.Errorf("%s: %q", lang, a.Label)
		}
	}
	if r := RestartWarning("xx", 60); r.Title != "The server restarts in 1 minute" {
		t.Fatalf("%q", r.Title)
	}
	for n, want := range map[int]string{1: "1 минуту", 2: "2 минуты", 5: "5 минут", 11: "11 минут", 21: "21 минуту", 22: "22 минуты", 14: "14 минут"} {
		if got := RestartWarning("ru", n*60); got.Title != fmt.Sprintf("Сервер перезапустится через %s", want) {
			t.Errorf("ru %d: %q", n, got.Title)
		}
	}
}

// Updating from 1.0.2 (server.js, client.js, ui/index.html) leaves only the new layout behind.
func TestUpgradeFromV1(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "resources", Folder)
	_ = os.MkdirAll(filepath.Join(target, "ui"), 0o755)
	_ = os.WriteFile(filepath.Join(target, "package.json"), []byte(`{"name":"latchadmin","version":"1.0.2","latchadmin":{"managed":true}}`), 0o644)
	for _, f := range []string{"server.js", "client.js", "ui/index.html"} {
		_ = os.WriteFile(filepath.Join(target, filepath.FromSlash(f)), []byte("// 1.0.2"), 0o644)
	}
	if changed, err := Install(dir); err != nil || !changed {
		t.Fatalf("upgrade: %v %v", changed, err)
	}
	for _, f := range []string{"server.js", "client.js", "ui"} {
		if _, err := os.Stat(filepath.Join(target, f)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("old %s left behind", f)
		}
	}
	if !complete(target) || Version() != "2.2.0" {
		t.Fatal("not complete after the upgrade")
	}
}

// A new-layout folder an update cut off (no package.json, a half-written file) is repaired, not refused.
func TestRepairsHalfWrittenNewFolder(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "resources", Folder)
	_ = os.MkdirAll(filepath.Join(target, "dist"), 0o755)
	_ = os.MkdirAll(filepath.Join(target, "web", "fonts"), 0o755)
	_ = os.WriteFile(filepath.Join(target, "dist", "server.js"), []byte("// half"), 0o644)
	_ = os.WriteFile(filepath.Join(target, "web", "app.js.latchadmin-tmp"), []byte("half"), 0o644)
	if !ours(target) {
		t.Fatal("half-written new folder not recognised")
	}
	if changed, err := Install(dir); err != nil || !changed || !complete(target) {
		t.Fatalf("repair: %v %v", changed, err)
	}
	// someone else's file inside dist/ still makes it theirs
	other := t.TempDir()
	theirs := filepath.Join(other, "resources", Folder)
	_ = os.MkdirAll(filepath.Join(theirs, "dist"), 0o755)
	_ = os.WriteFile(filepath.Join(theirs, "dist", "server.js"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(theirs, "dist", "extra.js"), []byte("x"), 0o644)
	if _, err := Install(other); !errors.Is(err, ErrNotOurs) {
		t.Fatalf("someone else's folder: %v", err)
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
	_ = os.WriteFile(filepath.Join(target, "dist", "client.js"), []byte("// edited"), 0o644)
	lock, err := os.Open(filepath.Join(target, "dist", "server.js"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := Install(dir); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("err = %v", err)
	}
	for _, f := range newFiles {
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
