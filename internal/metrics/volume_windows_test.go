//go:build windows

package metrics

import "testing"

func TestDriveOfShowsTheLetterOnly(t *testing.T) {
	if d, ok := DriveOf(`d:\games\arcane`); !ok || d.Label != "D:" || d.Key != "D:" {
		t.Errorf("local drive: %+v %v", d, ok)
	}
	if d, ok := DriveOf(`\\nas\share\servers\m2o`); !ok || d.Label != "" || !d.Network {
		t.Errorf("share: %+v %v", d, ok)
	}
}
