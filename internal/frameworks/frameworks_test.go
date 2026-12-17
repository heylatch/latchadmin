package frameworks

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A server whose hmp-* folders are junctions into a checkout is reported, with where they point.
func TestLinked(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows only")
	}
	checkout := filepath.Join(t.TempDir(), "foundations", "resources")
	server := t.TempDir()
	for _, d := range []string{filepath.Join(checkout, "hmp-core"), filepath.Join(server, "resources", "hmp-lib"), filepath.Join(server, "resources", "other")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if names, _ := Foundations.Linked(server); len(names) != 0 {
		t.Fatalf("plain folders reported as links: %v", names)
	}
	if err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(server, "resources", "hmp-core"), filepath.Join(checkout, "hmp-core")).Run(); err != nil {
		t.Skipf("mklink /J: %v", err)
	}
	names, target := Foundations.Linked(server)
	if len(names) != 1 || names[0] != "hmp-core" {
		t.Fatalf("names = %v", names)
	}
	if target != checkout {
		t.Fatalf("target = %q, want %q", target, checkout)
	}
}

// A server whose resources/ folder itself is a link into a checkout is refused before anything moves.
func TestLinkedResourcesFolder(t *testing.T) {
	checkout := filepath.Join(t.TempDir(), "resources")
	server := t.TempDir()
	if err := os.MkdirAll(filepath.Join(checkout, "sb-core"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(server, "resources")
	if runtime.GOOS == "windows" {
		if err := exec.Command("cmd", "/c", "mklink", "/J", link, checkout).Run(); err != nil {
			t.Skipf("mklink /J: %v", err)
		}
	} else if err := os.Symlink(checkout, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	_, err := SpellBox.install(spellBoxZip(t, "0.2.34"), server, "0.2.34", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "resources/ in this server is a link") {
		t.Fatalf("err = %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(checkout)); len(entries) != 1 {
		t.Fatalf("checkout changed: %v", entries)
	}
}
