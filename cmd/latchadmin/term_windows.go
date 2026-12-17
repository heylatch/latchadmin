package main

import (
	"os"
	"os/exec"

	"golang.org/x/sys/windows"
)

// setupTerminal turns on UTF-8 output and ANSI colors in a Windows console. It reports false when the output
// isn't a console (redirected to a file, or running as a service).
func setupTerminal() bool {
	// QuickEdit selects text on a click and freezes every write to the console until Enter or Escape: the panel and
	// its game servers would hang on their next log line. Selecting still works from the window menu (Edit, Mark).
	if in := windows.Handle(os.Stdin.Fd()); in != 0 {
		var mode uint32
		if windows.GetConsoleMode(in, &mode) == nil {
			_ = windows.SetConsoleMode(in, mode&^windows.ENABLE_QUICK_EDIT_MODE|windows.ENABLE_EXTENDED_FLAGS)
		}
	}
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return false
	}
	_ = windows.SetConsoleOutputCP(65001) // UTF-8
	return windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}

// openBrowser opens a link in the default browser (first start only, so setup is one click away).
func openBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
