//go:build !windows

package metrics

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// DriveOf returns the mount a folder is on (the deepest mount point above it). The label is "/" for the root
// mount, the device name for a disk ("sdb1") and the file system type otherwise ("zfs"), never a mount path.
func DriveOf(dir string) (Drive, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Drive{}, false
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	b, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return Drive{Key: "/", Label: "/"}, true
	}
	return driveIn(string(b), abs)
}

// driveIn finds the mount of path in the text of /proc/self/mountinfo.
func driveIn(mountinfo, path string) (Drive, bool) {
	best, bestLen := Drive{}, -1
	for _, line := range strings.Split(mountinfo, "\n") {
		// id parent major:minor root mountpoint options [optional...] - fstype source superoptions
		head, tail, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		f, t := strings.Fields(head), strings.Fields(tail)
		if len(f) < 5 || len(t) < 2 {
			continue
		}
		mp := unescapeMount(f[4])
		if !under(path, mp) || len(mp) <= bestLen {
			continue
		}
		label := t[0]
		switch {
		case mp == "/":
			label = "/"
		case strings.HasPrefix(t[1], "/dev/"):
			label = filepath.Base(t[1])
		}
		best, bestLen = Drive{Key: f[2] + " " + mp, Label: label}, len(mp)
	}
	return best, bestLen >= 0
}

func under(path, mount string) bool {
	return mount == "/" || path == mount || strings.HasPrefix(path, strings.TrimSuffix(mount, "/")+"/")
}

// unescapeMount undoes mountinfo's octal escapes ("\040" is a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
