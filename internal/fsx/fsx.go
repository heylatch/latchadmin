// Package fsx holds the file moves the panel makes in server folders, and the messages for when one fails because
// another program holds a file (Windows) or the panel's user isn't allowed to change it (Linux).
package fsx

import (
	"fmt"
	"os"
	"time"
)

// Rename moves a file or folder, trying again for a few seconds when the failure can pass: on Windows a virus
// scanner, the search indexer or a server that has just exited can hold a file for a moment; on Linux only a busy
// file (EBUSY, ETXTBSY) is tried again. A read-only target isn't changed here: call ClearReadOnly first.
func Rename(from, to string) error {
	var err error
	for i := 0; i < 6; i++ {
		if err = os.Rename(from, to); err == nil || !retryable(err) {
			return err
		}
		time.Sleep(time.Duration(250*(i+1)) * time.Millisecond)
	}
	return err
}

// inUseError keeps the original error for errors.Is/As while showing the owner a plain message.
type inUseError struct {
	msg string
	err error
}

func (e *inUseError) Error() string { return e.msg }
func (e *inUseError) Unwrap() error { return e.err }

// InUse explains err for what ("resources/foo", "ArcaneMPServer.exe"): a file another program holds open on
// Windows, a permission problem on Linux. Other errors are wrapped as "what: err".
func InUse(what string, err error) error {
	if err == nil {
		return nil
	}
	if msg := explain(what, err); msg != "" {
		return &inUseError{msg: msg, err: err}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// IsInUse reports a file another program holds: a sharing, lock or access-denied error on Windows, EBUSY or ETXTBSY
// on Linux.
func IsInUse(err error) bool { return err != nil && inUse(err) }

// ClearReadOnly makes a file writable again where a read-only file can't be replaced or deleted (Windows). It does
// nothing elsewhere, for links and for files that aren't there.
func ClearReadOnly(path string) { clearReadOnly(path) }

const heldMsg = "%s is in use: another program has a file in it open (a server started outside LatchAdmin, an editor, a terminal or a File Explorer window in that folder). Close it and try again"
