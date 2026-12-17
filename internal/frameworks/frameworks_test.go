package frameworks

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
