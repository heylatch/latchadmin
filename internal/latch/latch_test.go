package latch

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func pkg(t *testing.T, version string, files map[string]string) *zip.Reader {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	all := map[string]string{
		"shop/latch.json":   `{"scriptId":"s1","version":"` + version + `","slug":"shop"}`,
		"shop/package.json": `{"name":"shop","version":"` + version + `"}`,
		"shop/server.latch": "code " + version,
	}
	for k, v := range files {
		all[k] = v
	}
	for name, body := range all {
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

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An update swaps the whole folder, keeps the owner's config and data, and keeps the old version as a backup.
func TestInstallUpdateKeepsOwnerFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := install(pkg(t, "1.0.0", map[string]string{"shop/config.json": `{"default":true}`, "shop/old-only.js": "stale"}), dir, "s1", "shop", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "resources", "shop")
	if err := os.WriteFile(filepath.Join(target, "config.json"), []byte(`{"mine":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "data", "save.json"), []byte("rows"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := install(pkg(t, "1.1.0", map[string]string{"shop/config.json": `{"default":true}`}), dir, "s1", "shop", "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Updated || res.Folder != "shop" || res.Backup == "" || len(res.Kept) != 2 {
		t.Fatalf("result %+v", res)
	}
	if got := read(t, filepath.Join(target, "server.latch")); got != "code 1.1.0" {
		t.Fatalf("server.latch = %q", got)
	}
	if got := read(t, filepath.Join(target, "config.json")); got != `{"mine":true}` {
		t.Fatalf("config.json = %q", got)
	}
	if got := read(t, filepath.Join(target, "data", "save.json")); got != "rows" {
		t.Fatalf("data = %q", got)
	}
	if _, err := os.Stat(filepath.Join(target, "old-only.js")); err == nil {
		t.Fatal("a file of the old version stayed")
	}
	if got := read(t, filepath.Join(dir, "backups", "scripts", filepath.FromSlash(res.Backup), "server.latch")); got != "code 1.0.0" {
		t.Fatalf("backup = %q", got)
	}
	if v := Installed(dir)["s1"].Latch.Version; v != "1.1.0" {
		t.Fatalf("installed %q", v)
	}
	if _, err := os.Stat(filepath.Join(dir, stagingDir)); err == nil {
		t.Fatal("staging left behind")
	}
}

// A locked file in the installed copy leaves it exactly as it was: never new latch.json next to old code.
func TestInstallLockedLeavesOldCopy(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("an open file only blocks moving its folder on Windows")
	}
	dir := t.TempDir()
	if _, err := install(pkg(t, "1.0.0", nil), dir, "s1", "shop", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Open(filepath.Join(dir, "resources", "shop", "server.latch"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	_, err = install(pkg(t, "1.1.0", nil), dir, "s1", "shop", "1.1.0")
	if err == nil || !strings.Contains(err.Error(), "in use") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("err = %v", err)
	}
	if v := Installed(dir)["s1"].Latch.Version; v != "1.0.0" {
		t.Fatalf("latch.json says %q", v)
	}
	if got := read(t, filepath.Join(dir, "resources", "shop", "server.latch")); got != "code 1.0.0" {
		t.Fatalf("server.latch = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, stagingDir)); err == nil {
		t.Fatal("staging left behind")
	}
}

// Only the newest three replaced versions of a script are kept.
func TestInstallPrunesBackups(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "backups", "scripts", "shop")
	for _, n := range []string{"0.1.0-20250101-000000", "0.2.0-20250102-000000", "0.3.0-20250103-000000"} {
		if err := os.MkdirAll(filepath.Join(old, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := install(pkg(t, "1.0.0", nil), dir, "s1", "shop", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	res, err := install(pkg(t, "1.1.0", nil), dir, "s1", "shop", "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(old)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 3 || names[0] != "0.2.0-20250102-000000" || "shop/"+names[2] != res.Backup {
		t.Fatalf("backups %v (new %s)", names, res.Backup)
	}
}

// A folder that isn't a Latch package is never replaced.
func TestInstallRefusesForeignFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources", "shop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "shop", "index.js"), []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := install(pkg(t, "1.0.0", nil), dir, "s1", "shop", "1.0.0"); err == nil || !strings.Contains(err.Error(), "isn't a Latch package") {
		t.Fatalf("err = %v", err)
	}
	if got := read(t, filepath.Join(dir, "resources", "shop", "index.js")); got != "theirs" {
		t.Fatal("their folder was changed")
	}
}
