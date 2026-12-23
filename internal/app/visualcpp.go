package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/heylatch/latchadmin/internal/supervisor"
	"github.com/heylatch/latchadmin/internal/windeps"
)

// Replaced in tests.
var (
	checkVisualCpp = windeps.Check
	runVisualCpp   = windeps.Install
)

// VisualCpp reports the Visual C++ runtime on this machine and the install job, if one is running.
func (a *App) VisualCpp() (windeps.Runtime, *Job) {
	a.mu.Lock()
	j := a.visualCpp
	a.mu.Unlock()
	if j != nil && j.Snapshot().Finished {
		j = nil
	}
	return checkVisualCpp(), j
}

// NeedVisualCpp refuses a new server while the runtime it needs is missing or too old.
func (a *App) NeedVisualCpp() error {
	switch rt := checkVisualCpp(); rt.State {
	case windeps.Missing:
		return fmt.Errorf("Microsoft Visual C++ is missing on this machine, and game servers don't start without it. Install it first (version %s or newer)", rt.Min)
	case windeps.Old:
		return fmt.Errorf("Microsoft Visual C++ on this machine is too old (%s), and game servers need %s or newer. Install the new version first", rt.Version, rt.Min)
	}
	return nil
}

// InstallVisualCpp installs the runtime from Microsoft. While an install runs, it returns that one.
func (a *App) InstallVisualCpp(user string) (*Job, error) {
	if checkVisualCpp().State == windeps.OK {
		return nil, errors.New("Visual C++ is already installed")
	}
	// Servers built for an older runtime may be running on it: its files can't be replaced under them.
	for _, sv := range a.Store.Servers() {
		switch a.Proc(sv.ID).Status().State {
		case supervisor.Running, supervisor.Starting, supervisor.Stopping:
			return nil, errors.New("stop the running game servers first: the installer can't replace files they use")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.visualCpp != nil && !a.visualCpp.Snapshot().Finished {
		return a.visualCpp, nil
	}
	j, err := a.Jobs.Start("visualCpp", "", func(ctx context.Context, j *Job) (any, error) {
		reboot, err := runVisualCpp(ctx, a.DataDir, j.Set)
		if err != nil {
			return nil, err
		}
		rt := checkVisualCpp()
		if rt.State != windeps.OK {
			if reboot {
				return nil, errors.New("restart Windows to finish installing Visual C++")
			}
			return nil, fmt.Errorf("the installer finished, but Visual C++ still isn't there. Install it by hand from %s", windeps.RedistURL)
		}
		a.Store.Audit(user, "visualcpp.install", rt.Version, nil)
		return map[string]any{"version": rt.Version, "reboot": reboot}, nil
	})
	if err != nil {
		return nil, err
	}
	a.visualCpp = j
	return j, nil
}
