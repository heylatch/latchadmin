package frameworks

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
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
