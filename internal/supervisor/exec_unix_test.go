//go:build !windows

package supervisor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A binary without its exec bit gets a message that says what to check, not just "permission denied".
func TestStartNotExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "GameServer")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := New("t", filepath.Join(dir, "console"), func() (Spec, error) { return Spec{Exe: exe, Dir: dir}, nil })
	err := p.Start()
	if err == nil || !strings.Contains(err.Error(), "isn't executable") || !strings.Contains(err.Error(), "chmod +x "+exe) {
		t.Fatalf("%v", err)
	}
}
