package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRenameOverReadOnly(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "new"), filepath.Join(dir, "old")
	if err := os.WriteFile(from, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, []byte("old"), 0o444); err != nil {
		t.Fatal(err)
	}
	ClearReadOnly(to)
	if err := Rename(from, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
}

// A file held open for a moment (a virus scanner, a server that just exited) doesn't fail the move.
func TestRenameWaitsForHolder(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(from, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(400 * time.Millisecond); f.Close() }()
	if err := Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

func TestInUseMessage(t *testing.T) {
	var held error
	if runtime.GOOS == "windows" {
		held = &os.LinkError{Op: "rename", Old: `C:\s\a`, New: `C:\s\b`, Err: fs.ErrPermission}
	} else {
		held = &os.LinkError{Op: "rename", Old: "/s/a", New: "/s/b", Err: syscall.ETXTBSY}
	}
	err := InUse("ArcaneMPServer", held)
	if !strings.Contains(err.Error(), "ArcaneMPServer is in use") || !errors.Is(err, held.(*os.LinkError).Err) || !IsInUse(err) {
		t.Fatalf("%v", err)
	}
	if runtime.GOOS != "windows" {
		denied := InUse("data", &fs.PathError{Op: "open", Path: "/srv/game/data/x.json", Err: syscall.EACCES})
		if !strings.Contains(denied.Error(), "permission denied") || !strings.Contains(denied.Error(), "chown -R") || !strings.Contains(denied.Error(), "/srv/game/data") || IsInUse(denied) {
			t.Fatalf("%v", denied)
		}
	}
	other := InUse("x", errors.New("disk full"))
	if other.Error() != "x: disk full" || IsInUse(other) {
		t.Fatalf("%v", other)
	}
	if InUse("x", nil) != nil {
		t.Fatal("nil error wrapped")
	}
}
