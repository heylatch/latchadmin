package resources

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A file held open in a resource (Windows) makes disabling it fail with a plain message; the folder stays.
func TestSetEnabledInUse(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("an open file only blocks moving its folder on Windows")
	}
	dir := t.TempDir()
	res := filepath.Join(dir, "resources", "shop")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(res, "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock, err := os.Open(filepath.Join(res, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := SetEnabled(dir, "shop", false); err == nil || !strings.Contains(err.Error(), "resources/shop is in use") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Remove(dir, "shop"); err == nil || !strings.Contains(err.Error(), "resources/shop is in use") {
		t.Fatalf("remove err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(res, "package.json")); err != nil {
		t.Fatal("folder moved")
	}
}
