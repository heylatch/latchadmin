package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/heylatch/latchadmin/internal/latch"
	"github.com/heylatch/latchadmin/internal/netx"
	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/resources"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
)

func libraryItem(latest, build *string) latch.LibraryItem {
	var it latch.LibraryItem
	it.Script.ID, it.Script.Slug, it.Script.Name, it.Script.Ecosystem = "s1", "shop", "Shop", "mafiahub"
	it.Script.LatestVersion, it.Script.LatestBuild = latest, build
	it.Status = "active"
	return it
}

func str(s string) *string { return &s }

// A script is downloaded when a higher version is out, or when the installed version was repackaged under the same
// number. Without a build from Latch (an older API) only the version number decides, in both directions.
func TestScriptOutdated(t *testing.T) {
	for _, c := range []struct {
		name            string
		installed       resources.Latch
		latest, latestB *string
		want            bool
	}{
		{"same version, same build", resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, str("1.0.0"), str("aaaa1111bbbb2222"), false},
		{"same version, another build", resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, str("1.0.0"), str("cccc3333dddd4444"), true},
		{"same version, installed build missing", resources.Latch{Version: "1.0.0"}, str("1.0.0"), str("aaaa1111bbbb2222"), true},
		{"no latestBuild, same version", resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, str("1.0.0"), nil, false},
		{"no latestBuild, same version, no installed build", resources.Latch{Version: "1.0.0"}, str("1.0.0"), nil, false},
		{"no latestBuild, higher version out", resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, str("1.1.0"), nil, true},
		{"no latestBuild, lower version on Latch", resources.Latch{Version: "1.1.0", Build: "aaaa1111bbbb2222"}, str("1.0.0"), nil, false},
		{"higher version out, with builds", resources.Latch{Version: "1.0.0", Build: "aaaa1111bbbb2222"}, str("1.1.0"), str("cccc3333dddd4444"), true},
		{"lower version on Latch, another build", resources.Latch{Version: "1.1.0", Build: "aaaa1111bbbb2222"}, str("1.0.0"), str("cccc3333dddd4444"), false},
	} {
		if got := scriptOutdated(libraryItem(c.latest, c.latestB), &c.installed); got != c.want {
			t.Errorf("%s: outdated = %v, want %v", c.name, got, c.want)
		}
	}
	revoked := libraryItem(str("1.0.0"), str("cccc3333dddd4444"))
	revoked.Status = "revoked"
	if scriptOutdated(revoked, &resources.Latch{Version: "1.0.0"}) {
		t.Error("revoked access: outdated")
	}
	if scriptOutdated(libraryItem(str("1.0.0"), str("cccc3333dddd4444")), nil) {
		t.Error("not installed: outdated")
	}
}

// fakeLatch is a Latch API with one Library script. It names latestVersion and latestBuild as set, and sends a
// package stamped with sendBuild.
type fakeLatch struct {
	mu                   sync.Mutex
	version, latestBuild string
	sendBuild            string
	downloads            int
}

func (f *fakeLatch) set(version, latestBuild, sendBuild string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version, f.latestBuild, f.sendBuild = version, latestBuild, sendBuild
}

func (f *fakeLatch) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.downloads
}

func latchPackage(t *testing.T, version, build string) []byte {
	t.Helper()
	meta := map[string]string{"scriptId": "s1", "version": version, "slug": "shop"}
	if build != "" {
		meta["build"] = build
	}
	raw, _ := json.Marshal(meta)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range map[string]string{"shop/latch.json": string(raw), "shop/package.json": `{"name":"shop","version":"` + version + `"}`, "shop/server.latch": "code " + version + " " + build} {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newFakeLatch(t *testing.T) *fakeLatch {
	t.Helper()
	f := &fakeLatch{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/me/library":
			script := map[string]any{"id": "s1", "slug": "shop", "name": "Shop", "ecosystem": "mafiahub", "latestVersion": f.version}
			if f.latestBuild != "" {
				script["latestBuild"] = f.latestBuild // an older API has no such field
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"script": script, "workspace": map[string]string{"slug": "crest", "name": "Crest"}, "status": "active", "own": false}}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/download"):
			f.downloads++
			_ = json.NewEncoder(w).Encode(map[string]string{"fileName": "shop.zip", "url": srv.URL + "/package"})
		case r.Method == http.MethodGet && r.URL.Path == "/package":
			_, _ = w.Write(latchPackage(t, f.version, f.sendBuild))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	netx.AllowTestHost(u.Host)
	latch.SetBaseForTest(srv.URL)
	t.Cleanup(func() { latch.SetBaseForTest("https://api.heylatch.app/public/v1") })
	return f
}

// linkedApp is a panel linked to Latch with one server that has shop 1.0.0 installed, without a build in its
// latch.json (downloaded before packages carried one).
func linkedApp(t *testing.T, policy string) (*App, store.Server) {
	t.Helper()
	dir := t.TempDir()
	res := filepath.Join(dir, "resources", "shop")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"latch.json": `{"scriptId":"s1","version":"1.0.0","slug":"shop"}`, "package.json": `{"name":"shop","version":"1.0.0"}`, "server.latch": "code 1.0.0 "} {
		if err := os.WriteFile(filepath.Join(res, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sv := store.Server{ID: "sv1", Name: "Main", Game: "arcane-mp", Dir: dir, ScriptPolicy: map[string]string{"s1": policy}}
	a := testApp(t, sv)
	sealed, err := secret.Seal("lta_test")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Store.Update(func(st *store.State) error { st.Latch = store.Latch{Key: sealed, AccountID: "LA-TEST"}; return nil }); err != nil {
		t.Fatal(err)
	}
	return a, sv
}

func installedBuild(sv store.Server) string { return latch.Installed(sv.Dir)["s1"].Latch.Build }

func rowOf(t *testing.T, a *App, sv store.Server) ScriptOnServer {
	t.Helper()
	rows, err := a.Library(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("library: %v, %d rows", err, len(rows))
	}
	return rows[0].Servers[sv.ID]
}

func nextEvent(a *App) *notify.Event {
	select {
	case e := <-a.notes:
		return &e
	default:
		return nil
	}
}

// The automatic update downloads a version again when Latch repackaged it under the same number, says so in the
// notification, and leaves a copy that is already that build alone.
func TestAutoScriptsDownloadsRepackagedVersion(t *testing.T) {
	f := newFakeLatch(t)
	a, sv := linkedApp(t, store.ScriptRestart)
	ctx := context.Background()
	// Backups are named by version and second, and this test replaces the same version several times in one second.
	clearBackups := func() {
		if err := os.RemoveAll(filepath.Join(sv.Dir, "backups")); err != nil {
			t.Fatal(err)
		}
	}

	// An older API names no build: the same version is up to date.
	f.set("1.0.0", "", "")
	if row := rowOf(t, a, sv); row.Installed != "1.0.0" || row.Repackaged {
		t.Fatalf("no latestBuild: row %+v", row)
	}
	a.autoScripts(ctx)
	if f.count() != 0 || nextEvent(a) != nil {
		t.Fatalf("no latestBuild: %d downloads", f.count())
	}

	// Latch names a build, the installed copy has none: downloaded again.
	f.set("1.0.0", "aaaa1111bbbb2222", "aaaa1111bbbb2222")
	if row := rowOf(t, a, sv); !row.Repackaged {
		t.Fatalf("installed build missing: row %+v", row)
	}
	a.autoScripts(ctx)
	if f.count() != 1 || installedBuild(sv) != "aaaa1111bbbb2222" {
		t.Fatalf("installed build missing: %d downloads, build %q", f.count(), installedBuild(sv))
	}
	e := nextEvent(a)
	if e == nil || e.Kind != "script.updated" || e.Phrase != "script.repackaged" || len(e.Fields) != 1 || e.Fields[0].Value != "1.0.0" || e.Vars["applies"] != "@appliesRestart" {
		t.Fatalf("event %+v", e)
	}
	for _, lang := range []string{"en", "tr"} {
		if notify.Text(lang, "script.repackaged.title") == "" || notify.Text(lang, "script.repackaged.text") == "" {
			t.Errorf("%s: no text for a repackaged download", lang)
		}
	}
	lines, _, stop := a.Proc(sv.ID).Subscribe()
	stop()
	if n := len(lines); n == 0 || !strings.Contains(lines[n-1].Text, "Downloaded shop 1.0.0 from Latch again") {
		t.Fatalf("console %+v", lines)
	}

	// Same version and same build: nothing to do.
	if row := rowOf(t, a, sv); row.Repackaged {
		t.Fatalf("same build: row %+v", row)
	}
	a.autoScripts(ctx)
	if f.count() != 1 || nextEvent(a) != nil {
		t.Fatalf("same build: %d downloads", f.count())
	}

	// Repackaged once more: downloaded again.
	clearBackups()
	f.set("1.0.0", "cccc3333dddd4444", "cccc3333dddd4444")
	a.autoScripts(ctx)
	if f.count() != 2 || installedBuild(sv) != "cccc3333dddd4444" || nextEvent(a) == nil {
		t.Fatalf("another build: %d downloads, build %q", f.count(), installedBuild(sv))
	}

	// A higher version is an update as before, with the previous version in the message.
	clearBackups()
	f.set("1.1.0", "eeee5555ffff6666", "eeee5555ffff6666")
	a.autoScripts(ctx)
	e = nextEvent(a)
	if f.count() != 3 || e == nil || e.Phrase != "" || len(e.Fields) != 2 || e.Fields[0].Value != "1.0.0" || e.Fields[1].Value != "1.1.0" {
		t.Fatalf("higher version: %d downloads, event %+v", f.count(), e)
	}
}

// A package that still isn't the build Latch names is downloaded automatically once, not every round.
func TestAutoScriptsTriesAMismatchedBuildOnce(t *testing.T) {
	f := newFakeLatch(t)
	a, sv := linkedApp(t, store.ScriptRestart)
	ctx := context.Background()
	f.set("1.0.0", "aaaa1111bbbb2222", "9999000099990000")
	a.autoScripts(ctx)
	if f.count() != 1 || installedBuild(sv) != "9999000099990000" {
		t.Fatalf("first round: %d downloads, build %q", f.count(), installedBuild(sv))
	}
	a.autoScripts(ctx)
	a.autoScripts(ctx)
	if f.count() != 1 {
		t.Fatalf("later rounds: %d downloads", f.count())
	}
	// The Scripts tab still offers it, and Latch naming another build starts over.
	if row := rowOf(t, a, sv); !row.Repackaged {
		t.Fatalf("row %+v", row)
	}
	if err := os.RemoveAll(filepath.Join(sv.Dir, "backups")); err != nil {
		t.Fatal(err)
	}
	f.set("1.0.0", "cccc3333dddd4444", "cccc3333dddd4444")
	a.autoScripts(ctx)
	if f.count() != 2 || installedBuild(sv) != "cccc3333dddd4444" {
		t.Fatalf("another build: %d downloads, build %q", f.count(), installedBuild(sv))
	}
}

// With updates by hand nothing is downloaded; the Scripts tab shows the version as repackaged and Update fetches it.
func TestRepackagedVersionWithManualUpdates(t *testing.T) {
	f := newFakeLatch(t)
	a, sv := linkedApp(t, store.ScriptManual)
	ctx := context.Background()
	f.set("1.0.0", "aaaa1111bbbb2222", "aaaa1111bbbb2222")
	a.autoScripts(ctx)
	if f.count() != 0 {
		t.Fatalf("%d downloads with updates by hand", f.count())
	}
	if row := rowOf(t, a, sv); !row.Repackaged {
		t.Fatalf("row %+v", row)
	}
	res, err := a.InstallScript(ctx, sv.ID, "s1", "owner", false, false)
	if err != nil || res.UpToDate || !res.Repackaged || f.count() != 1 || installedBuild(sv) != "aaaa1111bbbb2222" {
		t.Fatalf("update: %+v, %v, %d downloads, build %q", res, err, f.count(), installedBuild(sv))
	}
	if row := rowOf(t, a, sv); row.Repackaged {
		t.Fatalf("after the update: row %+v", row)
	}
	res, err = a.InstallScript(ctx, sv.ID, "s1", "owner", false, false)
	if err != nil || !res.UpToDate || f.count() != 1 {
		t.Fatalf("second click: %+v, %v, %d downloads", res, err, f.count())
	}
}

// Without the right to add scripts only one that is on the server is updated, whatever the linked account offers.
func TestInstallScriptOnlyUpdatesWithoutAdd(t *testing.T) {
	f := newFakeLatch(t)
	a, sv := linkedApp(t, store.ScriptManual)
	ctx := context.Background()
	f.set("1.1.0", "", "")
	if res, err := a.InstallScript(ctx, sv.ID, "s1", "mod", false, false); err != nil || res.Version != "1.1.0" {
		t.Fatalf("update: %+v, %v", res, err)
	}
	if err := os.RemoveAll(filepath.Join(sv.Dir, "resources", "shop")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.InstallScript(ctx, sv.ID, "s1", "mod", false, false); !errors.Is(err, ErrNotOnServer) || f.count() != 1 {
		t.Fatalf("a script that isn't there: %v, %d downloads", err, f.count())
	}
	if _, err := a.InstallScript(ctx, sv.ID, "s1", "owner", false, true); err != nil || latch.Installed(sv.Dir)["s1"].Folder != "shop" {
		t.Fatalf("install: %v", err)
	}
}
