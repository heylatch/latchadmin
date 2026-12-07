//go:build windows

package metrics

import (
	"path/filepath"
	"strings"
)

// DriveOf returns the drive a folder is on: its letter, or no label for a share (messages say "a network drive").
func DriveOf(dir string) (Drive, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Drive{}, false
	}
	vol := filepath.VolumeName(abs)
	if vol == "" {
		return Drive{}, false
	}
	if strings.HasPrefix(vol, `\\`) {
		return Drive{Key: strings.ToLower(vol), Network: true}, true
	}
	return Drive{Key: strings.ToUpper(vol), Label: strings.ToUpper(vol)}, true
}
