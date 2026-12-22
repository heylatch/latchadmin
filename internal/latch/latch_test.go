package latch

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/heylatch/latchadmin/internal/netx"
	"github.com/heylatch/latchadmin/internal/resources"
)

func pkg(t *testing.T, version string, files map[string]string) *zip.Reader {
	t.Helper()
	data := pkgBytes(t, version, files)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

func pkgBytes(t *testing.T, version string, files map[string]string) []byte {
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
	return buf.Bytes()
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

func item(latest, build *string) LibraryItem {
	var it LibraryItem
	it.Script.ID, it.Script.Slug, it.Script.Name, it.Script.Ecosystem = "s1", "shop", "Shop", "mafiahub"
	it.Script.LatestVersion, it.Script.LatestBuild = latest, build
	it.Status = "active"
	return it
}

func ptr(s string) *string { return &s }

// A version keeps its number when Latch repackages it; the build named in latch.json and by the Library tells the
// two packages apart. Without a build from Latch only the version number counts.
func TestRepackaged(t *testing.T) {
	for _, c := range []struct {
		name            string
		installed       *resources.Latch
		latest, latestB *string
		want            bool
	}{
		{"same version, same build", &resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, ptr("1.0.0"), ptr("aaaa1111bbbb2222"), false},
		{"same version, another build", &resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, ptr("1.0.0"), ptr("cccc3333dddd4444"), true},
		{"same version, installed before packages had a build", &resources.Latch{Version: "1.0.0"}, ptr("1.0.0"), ptr("aaaa1111bbbb2222"), true},
		{"same version, Latch names no build", &resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, ptr("1.0.0"), nil, false},
		{"same version, no build on either side", &resources.Latch{Version: "1.0.0"}, ptr("1.0.0"), nil, false},
		{"same version, Latch sends an empty build", &resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, ptr("1.0.0"), ptr(""), false},
		{"newer version out: the version rule decides", &resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, ptr("1.1.0"), ptr("cccc3333dddd4444"), false},
		{"older version on Latch", &resources.Latch{Version: "1.1.0"}, ptr("1.0.0"), ptr("cccc3333dddd4444"), false},
		{"nothing published", &resources.Latch{Version: "1.0.0"}, nil, ptr("cccc3333dddd4444"), false},
		{"not installed", nil, ptr("1.0.0"), ptr("cccc3333dddd4444"), false},
	} {
		if got := item(c.latest, c.latestB).Repackaged(c.installed); got != c.want {
			t.Errorf("%s: Repackaged = %v, want %v", c.name, got, c.want)
		}
	}
}

// latchServer answers the download call of the Library with a link to the package it was given last.
type latchServer struct {
	downloads atomic.Int32
	pkg       atomic.Value // []byte
}

func newLatchServer(t *testing.T) *latchServer {
	t.Helper()
	ls := &latchServer{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/me/library/shop/versions/") && strings.HasSuffix(r.URL.Path, "/download"):
			ls.downloads.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]string{"fileName": "shop.zip", "url": srv.URL + "/package"})
		case r.Method == http.MethodGet && r.URL.Path == "/package":
			_, _ = w.Write(ls.pkg.Load().([]byte))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	netx.AllowTestHost(u.Host)
	SetBaseForTest(srv.URL)
	t.Cleanup(func() { SetBaseForTest(base) })
	return ls
}

func stamped(t *testing.T, version, build string) []byte {
	t.Helper()
	meta := map[string]string{"scriptId": "s1", "version": version, "slug": "shop"}
	if build != "" {
		meta["build"] = build
	}
	raw, _ := json.Marshal(meta)
	return pkgBytes(t, version, map[string]string{"shop/latch.json": string(raw), "shop/server.latch": "code " + version + " " + build})
}

// Install downloads a version that is already installed again when Latch repackaged it, and only then.
func TestInstallRepackagedVersion(t *testing.T) {
	ls := newLatchServer(t)
	dir := t.TempDir()
	ctx := context.Background()
	code := filepath.Join(dir, "resources", "shop", "server.latch")
	installedBuild := func() string { return Installed(dir)["s1"].Latch.Build }
	// Backups are named by version and second, and this test replaces the same version several times in one second.
	clearBackups := func() {
		if err := os.RemoveAll(filepath.Join(dir, "backups")); err != nil {
			t.Fatal(err)
		}
	}

	// The copy on the server was downloaded before packages carried a build.
	ls.pkg.Store(stamped(t, "1.0.0", ""))
	res, err := Install(ctx, "lta_test", dir, item(ptr("1.0.0"), nil), "1.0.0")
	if err != nil || res.UpToDate || res.Repackaged || ls.downloads.Load() != 1 || installedBuild() != "" {
		t.Fatalf("first install: %+v, %v, %d downloads, build %q", res, err, ls.downloads.Load(), installedBuild())
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "shop", "config.json"), []byte(`{"mine":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Latch names no build (an older API): the same version is up to date, whatever the installed copy says.
	res, err = Install(ctx, "lta_test", dir, item(ptr("1.0.0"), nil), "1.0.0")
	if err != nil || !res.UpToDate || res.Folder != "shop" || ls.downloads.Load() != 1 {
		t.Fatalf("no latestBuild: %+v, %v, %d downloads", res, err, ls.downloads.Load())
	}

	// Latch names a build and the installed copy has none: downloaded again, the owner's files kept.
	ls.pkg.Store(stamped(t, "1.0.0", "aaaa1111bbbb2222"))
	res, err = Install(ctx, "lta_test", dir, item(ptr("1.0.0"), ptr("aaaa1111bbbb2222")), "1.0.0")
	if err != nil || res.UpToDate || !res.Repackaged || !res.Updated || res.Backup == "" || ls.downloads.Load() != 2 {
		t.Fatalf("installed build missing: %+v, %v, %d downloads", res, err, ls.downloads.Load())
	}
	if installedBuild() != "aaaa1111bbbb2222" || read(t, code) != "code 1.0.0 aaaa1111bbbb2222" {
		t.Fatalf("installed build %q, code %q", installedBuild(), read(t, code))
	}
	if got := read(t, filepath.Join(dir, "resources", "shop", "config.json")); got != `{"mine":true}` {
		t.Fatalf("config.json = %q", got)
	}
	if got := read(t, filepath.Join(dir, "backups", "scripts", filepath.FromSlash(res.Backup), "server.latch")); got != "code 1.0.0 " {
		t.Fatalf("backup = %q", got)
	}

	// Same version and same build: nothing to do.
	res, err = Install(ctx, "lta_test", dir, item(ptr("1.0.0"), ptr("aaaa1111bbbb2222")), "1.0.0")
	if err != nil || !res.UpToDate || res.Repackaged || ls.downloads.Load() != 2 {
		t.Fatalf("same build: %+v, %v, %d downloads", res, err, ls.downloads.Load())
	}

	// Same version, another build: downloaded again.
	clearBackups()
	ls.pkg.Store(stamped(t, "1.0.0", "cccc3333dddd4444"))
	res, err = Install(ctx, "lta_test", dir, item(ptr("1.0.0"), ptr("cccc3333dddd4444")), "1.0.0")
	if err != nil || res.UpToDate || !res.Repackaged || ls.downloads.Load() != 3 || installedBuild() != "cccc3333dddd4444" {
		t.Fatalf("another build: %+v, %v, %d downloads, build %q", res, err, ls.downloads.Load(), installedBuild())
	}

	// Latch names no build again: the same version stays, a newer one is installed as before.
	res, err = Install(ctx, "lta_test", dir, item(ptr("1.0.0"), nil), "1.0.0")
	if err != nil || !res.UpToDate || ls.downloads.Load() != 3 {
		t.Fatalf("no latestBuild, same version: %+v, %v, %d downloads", res, err, ls.downloads.Load())
	}
	clearBackups()
	ls.pkg.Store(stamped(t, "1.1.0", ""))
	res, err = Install(ctx, "lta_test", dir, item(ptr("1.1.0"), nil), "1.1.0")
	if err != nil || res.UpToDate || res.Repackaged || ls.downloads.Load() != 4 || Installed(dir)["s1"].Latch.Version != "1.1.0" {
		t.Fatalf("no latestBuild, newer version: %+v, %v, %d downloads", res, err, ls.downloads.Load())
	}
}
