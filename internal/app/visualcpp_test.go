package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/windeps"
)

func TestInstallNeedsVisualCpp(t *testing.T) {
	a := testApp(t, store.Server{ID: "s1", Name: "Main", Dir: t.TempDir()})
	state, ran := windeps.Missing, 0
	var fail error
	oldCheck, oldRun := checkVisualCpp, runVisualCpp
	t.Cleanup(func() { checkVisualCpp, runVisualCpp = oldCheck, oldRun })
	checkVisualCpp = func() windeps.Runtime { return windeps.Runtime{State: state, Version: "14.44.1", Min: "14.40"} }
	runVisualCpp = func(context.Context, string, func(string, int64, int64)) (bool, error) {
		ran++
		if fail == nil {
			state = windeps.OK
		}
		return false, fail
	}
	install := func() *Job {
		t.Helper()
		j, err := a.InstallVisualCpp("owner")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; !j.Snapshot().Finished && i < 200; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		return j
	}

	dir := filepath.Join(t.TempDir(), "new")
	for _, s := range []string{windeps.Missing, windeps.Old} {
		state = s
		if _, err := a.InstallServer(NewServer{Game: "arcane-mp", Name: "New", Dir: dir}, nil, "owner", nil); err == nil {
			t.Fatalf("%s: a server install started", s)
		}
	}
	if len(a.installing) != 0 {
		t.Error("the refused install still holds its folder")
	}
	fail = errors.New("no permission")
	if s := install().Snapshot(); s.Error != "no permission" {
		t.Errorf("failed install says %q", s.Error)
	}
	fail = nil
	if s := install().Snapshot(); s.Error != "" || ran != 2 {
		t.Errorf("install: %q, ran %d times", s.Error, ran)
	}
	if err := a.NeedVisualCpp(); err != nil {
		t.Errorf("still refused after the install: %v", err)
	}
	if _, err := a.InstallVisualCpp("owner"); err == nil || ran != 2 {
		t.Error("installed again although it's there")
	}
}
