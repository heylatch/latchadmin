package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// sharing reports a file another process has open without sharing it.
func sharing(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

// On Windows "access denied" for a file the panel wrote itself almost always means another process holds it (or a
// folder in its path) open.
func retryable(err error) bool { return errors.Is(err, fs.ErrPermission) || sharing(err) }

func inUse(err error) bool { return retryable(err) }

func explain(what string, err error) string {
	if inUse(err) {
		return fmt.Sprintf(heldMsg, what)
	}
	return ""
}

func clearReadOnly(path string) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o200 != 0 {
		return
	}
	// On Windows the owner write bit is the read-only attribute.
	_ = os.Chmod(path, info.Mode().Perm()|0o200)
}
