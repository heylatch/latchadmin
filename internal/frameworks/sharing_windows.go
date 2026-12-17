package frameworks

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isSharingViolation reports a file that another process has open without sharing (Windows).
func isSharingViolation(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
