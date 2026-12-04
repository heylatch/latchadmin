package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestValidNameCountsCharacters(t *testing.T) {
	if err := validName(strings.Repeat("ş", 60)); err != nil {
		t.Errorf("60 Turkish letters refused: %v", err)
	}
	if err := validName(strings.Repeat("ş", 61)); err == nil {
		t.Error("61 characters accepted")
	}
	if err := validName("   "); err == nil {
		t.Error("blank name accepted")
	}
}

func TestInstallClashCatchesNesting(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Servers")
	a := &App{installing: map[string]bool{strings.ToLower(filepath.Join(root, "main")): true}}
	for _, dir := range []string{filepath.Join(root, "main"), filepath.Join(root, "main", "inner"), root} {
		if a.installClash(dir) == nil {
			t.Errorf("%s: no clash with the install in %s", dir, filepath.Join(root, "main"))
		}
	}
	for _, dir := range []string{filepath.Join(root, "main2"), filepath.Join(root, "other")} {
		if err := a.installClash(dir); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
	}
}
