package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/heylatch/latchadmin/internal/bridge"
	"github.com/heylatch/latchadmin/internal/resources"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// Idle refuses while a job (an install, a game or framework update, a version switch, a script install) runs on
// the server: what the owner changes now could be replaced or cut off by it.
func (a *App) Idle(id string) error {
	if a.Jobs.Active(id) != nil {
		return errBusy
	}
	return nil
}

// ErrManagedResource refuses to stop, disable or remove the latchadmin resource like any other: bans and who can join
// depend on it, and turning it off is a setting with its own checks.
var ErrManagedResource = errors.New("this is LatchAdmin's own resource, and bans and who can join depend on it. Turn it off under In-game features on the server's Settings tab")

// ManagedResource reports whether stopping or moving a resource would hit LatchAdmin's own one: it is that folder (in
// any spelling Windows accepts), or the server knows it by the same name.
func ManagedResource(dir, folder string) bool {
	if !bridge.Installed(dir) {
		return false
	}
	if strings.EqualFold(folder, bridge.Folder) || strings.EqualFold(resourceNameOf(dir, folder), bridge.Folder) {
		return true
	}
	own, err := os.Stat(filepath.Join(dir, "resources", bridge.Folder))
	if err != nil {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, "resources", folder))
	return err == nil && os.SameFile(own, fi)
}

// DisableResource moves a resource to resources-disabled/, stopping it first on a running server.
func (a *App) DisableResource(id, dir, folder string) error {
	return a.withResourceStopped(id, dir, folder, func() error { return resources.SetEnabled(dir, folder, false) })
}

// RemoveResource moves a resource to backups/removed-resources, stopping it first on a running server. It returns
// where the folder went.
func (a *App) RemoveResource(id, dir, folder string) (string, error) {
	var dst string
	err := a.withResourceStopped(id, dir, folder, func() (err error) {
		dst, err = resources.Remove(dir, folder)
		return err
	})
	return dst, err
}

// withResourceStopped runs move with the resource stopped. The server needs a moment to let go of its files, and
// the move waits a few seconds for that (fsx.Rename). If the folder still can't move, the resource is started again
// so it isn't left stopped without anyone noticing.
func (a *App) withResourceStopped(id, dir, folder string, move func() error) error {
	p := a.Proc(id)
	running := p.Status().State == supervisor.Running
	name := resourceNameOf(dir, folder)
	if running {
		_ = p.Send("stop " + name)
	}
	err := move()
	if err != nil && running {
		_ = p.Send("ensure " + name)
		p.Panelf("Started %s again: its folder couldn't be moved (%v)", name, err)
	}
	return err
}

// resourceNameOf is the name the server knows a resource by: its package.json name, else its folder.
func resourceNameOf(dir, folder string) string {
	if list, err := resources.List(dir); err == nil {
		for _, r := range list {
			if r.Folder == folder && r.Name != "" {
				return r.Name
			}
		}
	}
	return folder
}
