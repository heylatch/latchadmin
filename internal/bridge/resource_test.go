package bridge

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The resource scripts run inside the game, so the built ones are checked under Node with each game's globals
// stubbed: Arcane MP (gate, menu, commands, reports, client focus and noclip), Kingdoms Connected (Player.all, no
// client events) and Mafia 2 Online (World.players). See testdata/harness.js. Skipped without Node.
// The checks reach inside the server script through a hook that the installed one doesn't have: they run
// testdata/server.test.js, the same source built with it (`npm run build` writes both). The installed server.js is
// started too, to see that it works and carries no hook.
func TestResourceScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	for _, f := range []string{"server.js", "client.js"} {
		raw, err := files.ReadFile("resource/dist/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h, err := filepath.Abs(filepath.Join("testdata", "harness.js"))
	if err != nil {
		t.Fatal(err)
	}
	testBuild, err := filepath.Abs(filepath.Join("testdata", "server.test.js"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, h, testBuild, filepath.Join(dir, "client.js"), filepath.Join(dir, "server.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "FAIL") || strings.Count(string(out), "ok ") < 50 {
		t.Fatalf("resource scripts:\n%s", out)
	}
}

// The embedded manifest is what the game reads: it must list exactly the built files, and the old 1.x files must be
// gone from the embed.
func TestManifestMatchesFiles(t *testing.T) {
	raw, err := files.ReadFile("resource/package.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := readManifest(raw)
	if err != nil || !m.LatchAdmin.Managed || m.Version != "2.3.0" {
		t.Fatalf("manifest: %+v %v", m, err)
	}
	s := string(raw)
	for _, f := range []string{"dist/server.js", "dist/client.js", "web/index.html", "web/app.js", "web/style.css", "web/fonts/geist.woff2", "web/fonts/geist-mono.woff2", "web/fonts/OFL.txt"} {
		if _, err := files.ReadFile("resource/" + f); err != nil {
			t.Errorf("%s not embedded", f)
		}
		if !strings.Contains(s, `"`+f+`"`) {
			t.Errorf("%s not in the manifest", f)
		}
	}
	for _, f := range []string{"server.js", "client.js", "ui/index.html"} {
		if _, err := files.ReadFile("resource/" + f); err == nil {
			t.Errorf("old %s still embedded", f)
		}
	}
	// The exports other resources use (docs/scripting.md); the harness checks the resource registers exactly these.
	var full struct {
		MafiaHub struct {
			Exports []string `json:"exports"`
		} `json:"mafiahub"`
	}
	if err := json.Unmarshal(raw, &full); err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"isNoclip", "isAdmin", "isGodmode", "hasPermission", "adminOf", "setGodmode", "kick", "ban", "addGuard", "removeGuard", "queue", "queuePosition"} {
		if !slices.Contains(full.MafiaHub.Exports, e) {
			t.Errorf("export %s missing", e)
		}
	}
	if len(full.MafiaHub.Exports) != 37 {
		t.Errorf("%d exports in the manifest", len(full.MafiaHub.Exports))
	}
	// The developers' declarations ship with the resource, but aren't sent to players.
	if _, err := files.ReadFile("resource/types/latchadmin.d.ts"); err != nil {
		t.Error("types/latchadmin.d.ts not embedded")
	}
	if strings.Contains(s, "latchadmin.d.ts") {
		t.Error("the declarations are listed for clients")
	}
}
