//go:build !windows

package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"syscall"
)

// Only a busy file can pass by itself here; a permission error stays until someone changes the owner.
func retryable(err error) bool {
	return errors.Is(err, syscall.EBUSY) || errors.Is(err, syscall.ETXTBSY)
}

func inUse(err error) bool { return retryable(err) }

func explain(what string, err error) string {
	switch {
	case inUse(err):
		return fmt.Sprintf(heldMsg, what)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf("LatchAdmin's user can't change %s (permission denied). Make the panel's user its owner, e.g. chown -R %s %s", what, userName(), folderOf(err))
	}
	return ""
}

func userName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if n := os.Getenv("USER"); n != "" {
		return n
	}
	return "<user>"
}

// folderOf is the folder of the file the error names, for the chown example.
func folderOf(err error) string {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &le):
		return filepath.Dir(le.Old)
	case errors.As(err, &pe):
		return filepath.Dir(pe.Path)
	}
	return "<folder>"
}

func clearReadOnly(string) {}

// Private restricts a folder to the panel's user on Windows, where file modes don't do it.
func Private(string) error { return nil }
