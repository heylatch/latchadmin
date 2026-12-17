package frameworks

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestLiveInstall downloads the real latest Foundations release. It runs only with LATCHADMIN_LIVE=1 (it needs the
// internet).
func TestLiveInstall(t *testing.T) {
	if os.Getenv("LATCHADMIN_LIVE") == "" {
		t.Skip("set LATCHADMIN_LIVE=1 to download the real Foundations release")
	}
	ctx := context.Background()
	rel, err := Foundations.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// An existing config must survive, and an old resource folder must move to backups/.
	_ = os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "data", "hmp-core.json"), []byte(`{"mine":true}`), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "resources", "hmp-core"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "resources", "hmp-core", "package.json"), []byte(`{"version":"0.0.1"}`), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "resources", "charselect"), 0o755)

	res, err := Foundations.Install(ctx, dir, rel, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("installed %s over %s: %d resources, %d configs, backup %s", res.Version, res.Previous, res.Resources, len(res.Configs), res.Backup)
	if res.Resources < 20 || Foundations.Installed(dir) != rel.Version || res.Previous != "0.0.1" || res.Backup == "" {
		t.Fatalf("unexpected result %+v, installed %q", res, Foundations.Installed(dir))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "data", "hmp-core.json")); string(b) != `{"mine":true}` {
		t.Fatal("an existing config was overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "hmp-mysql.json")); err != nil {
		t.Fatal("example config not copied")
	}
	if c := Foundations.Conflicts(dir); len(c) != 1 || c[0] != "charselect" {
		t.Fatalf("conflicts %v", c)
	}
}

// TestLiveSpellBox downloads the real latest Spell-Box release (LATCHADMIN_LIVE=1 only) over an older install with
// a config/ folder, which must survive.
func TestLiveSpellBox(t *testing.T) {
	if os.Getenv("LATCHADMIN_LIVE") == "" {
		t.Skip("set LATCHADMIN_LIVE=1 to download the real Spell-Box release")
	}
	ctx := context.Background()
	rel, err := SpellBox.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	core := filepath.Join(dir, "resources", "sb-core")
	_ = os.MkdirAll(filepath.Join(core, "config"), 0o755)
	_ = os.WriteFile(filepath.Join(core, "package.json"), []byte(`{"version":"0.0.1"}`), 0o600)
	_ = os.WriteFile(filepath.Join(core, "config", "core.json"), []byte(`{"mine":true}`), 0o600)

	res, err := SpellBox.Install(ctx, dir, rel, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("installed %s over %s: %d resources, kept %v, backup %s", res.Version, res.Previous, res.Resources, res.Kept, res.Backup)
	if res.Resources < 10 || SpellBox.Installed(dir) != rel.Version || res.Previous != "0.0.1" || res.Backup == "" {
		t.Fatalf("unexpected result %+v, installed %q", res, SpellBox.Installed(dir))
	}
	if b, _ := os.ReadFile(filepath.Join(core, "config", "core.json")); string(b) != `{"mine":true}` {
		t.Fatal("sb-core's config was lost")
	}
	for _, p := range []string{"sdk", "examples", filepath.Join("resources", "sdk")} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Fatalf("%s was installed", p)
		}
	}
}
