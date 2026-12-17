package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/heylatch/latchadmin/internal/dbsetup"
	"github.com/heylatch/latchadmin/internal/frameworks"
	"github.com/heylatch/latchadmin/internal/store"
)

// While a job runs on a server, changes that it could replace or cut off are refused.
func TestBusyServerRefusesChanges(t *testing.T) {
	dir := t.TempDir()
	a := testApp(t, store.Server{ID: "s1", Name: "Main", Game: "arcane-mp", Dir: dir})
	release := make(chan struct{})
	done := make(chan struct{})
	if _, err := a.Jobs.Start("test", "s1", func(context.Context, *Job) (any, error) {
		<-release
		close(done)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Idle("s1"); !errors.Is(err, errBusy) {
		t.Fatalf("Idle = %v", err)
	}
	if err := a.SetDatabase("s1", frameworks.SpellBox, dbsetup.Conn{Host: "127.0.0.1", Port: 3306, User: "u", Database: "d"}, "me"); !errors.Is(err, errBusy) {
		t.Fatalf("SetDatabase = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, frameworks.SpellBox.DBFile)); err == nil {
		t.Fatal("database file written during a job")
	}
	close(release)
	<-done
	a.Jobs.Wait(5e9)
	if err := a.Idle("s1"); err != nil {
		t.Fatalf("Idle after the job = %v", err)
	}
}

// Disabling and removing a resource of a stopped server moves its folder.
func TestDisableAndRemoveResource(t *testing.T) {
	dir := t.TempDir()
	a := testApp(t, store.Server{ID: "s1", Name: "Main", Game: "arcane-mp", Dir: dir})
	if err := os.MkdirAll(filepath.Join(dir, "resources", "shop"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "shop", "package.json"), []byte(`{"name":"shop"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.DisableResource("s1", dir, "shop"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resources-disabled", "shop", "package.json")); err != nil {
		t.Fatal("not disabled")
	}
	dst, err := a.RemoveResource("s1", dir, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "package.json")); err != nil {
		t.Fatal("not moved to the backup")
	}
}
