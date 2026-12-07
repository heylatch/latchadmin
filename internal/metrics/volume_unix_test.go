//go:build !windows

package metrics

import "testing"

func TestDriveInPicksTheDeepestMountAndHidesPaths(t *testing.T) {
	info := `22 1 8:1 / / rw,relatime shared:1 - ext4 /dev/sda1 rw
30 22 8:17 / /srv/games rw,relatime shared:2 - ext4 /dev/sdb1 rw
31 22 0:45 / /srv/games\040data rw,relatime - zfs tank/games rw
32 22 0:50 / /srv/gamesx rw - xfs /dev/sdc1 rw
`
	cases := []struct{ path, label string }{
		{"/home/me/server", "/"},
		{"/srv/games/arcane", "sdb1"},
		{"/srv/games", "sdb1"},
		{"/srv/games data/m2o", "zfs"},
		{"/srv/gamesx/one", "sdc1"},
	}
	for _, c := range cases {
		d, ok := driveIn(info, c.path)
		if !ok || d.Label != c.label {
			t.Errorf("%s: got %+v %v, want label %q", c.path, d, ok, c.label)
		}
	}
}
