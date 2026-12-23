//go:build !windows

package windeps

import "context"

// Check reports the Visual C++ runtime; servers only need it on Windows.
func Check() Runtime { return Runtime{State: OK} }

func searchDirs() []string { return nil }

// Install is only for Windows.
func Install(context.Context, string, func(stage string, done, total int64)) (reboot bool, err error) {
	return false, ErrNotWindows
}
