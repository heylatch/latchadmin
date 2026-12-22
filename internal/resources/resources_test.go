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

// latch.json names the package's build next to its version; a package from before Latch wrote it has none.
func TestListReadsLatchBuild(t *testing.T) {
	dir := t.TempDir()
	for folder, meta := range map[string]string{
		"shop":  `{"scriptId":"s1","version":"1.0.0","slug":"shop","build":"aaaa1111bbbb2222"}`,
		"bank":  `{"scriptId":"s2","version":"2.0.0","slug":"bank"}`,
		"plain": "",
	} {
		res := filepath.Join(dir, "resources", folder)
		if err := os.MkdirAll(res, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(res, "package.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if meta == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(res, "latch.json"), []byte(meta), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*Latch{}
	for _, r := range list {
		got[r.Folder] = r.Latch
	}
	if l := got["shop"]; l == nil || l.Version != "1.0.0" || l.Build != "aaaa1111bbbb2222" {
		t.Fatalf("shop = %+v", l)
	}
	if l := got["bank"]; l == nil || l.Version != "2.0.0" || l.Build != "" {
		t.Fatalf("bank = %+v", l)
	}
	if got["plain"] != nil {
		t.Fatalf("plain = %+v", got["plain"])
	}
}
