// Package logfile keeps JSON line logs from growing without limit: past a size a log moves to <name>.1, replacing the
// one before, and a new file starts. Logs are read from their end, newest line first. Callers do their own locking.
package logfile

import (
	"bytes"
	"errors"
	"io"
	"os"

	"github.com/heylatch/latchadmin/internal/fsx"
)

// DefaultLimit is the size at which a log starts a new file.
const DefaultLimit = 10 << 20

// maxLine is the longest line Back returns. Longer ones are skipped.
const maxLine = 1 << 20

// Append adds a line to the log at path, moving the log to path.1 first when the line would take it past limit.
func Append(path string, line []byte, limit int64) error {
	line = append(line[:len(line):len(line)], '\n')
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 && fi.Size()+int64(len(line)) > limit {
		_ = os.Remove(path + ".1")
		_ = fsx.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(line)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Back hands the lines of the log at path to fn from the last to the first, going on with path.1. It stops when fn
// returns false and reports whether it did. Only what is in a file when it is opened is read.
func Back(path string, fn func(line []byte) bool) bool {
	return backFile(path, fn) || backFile(path+".1", fn)
}

func backFile(path string, fn func(line []byte) bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	const chunk = 64 << 10
	buf := make([]byte, chunk)
	var carry []byte // the start of a line cut by the chunk before
	long := false    // that line is over maxLine: skipped up to its start
	for end := fi.Size(); end > 0; {
		n := min(int64(chunk), end)
		start := end - n
		if _, err := f.ReadAt(buf[:n], start); err != nil && !errors.Is(err, io.EOF) {
			return false
		}
		lines := bytes.Split(append(append([]byte(nil), buf[:n]...), carry...), []byte("\n"))
		first := 0
		carry = nil
		if long {
			if len(lines) == 1 && start > 0 {
				end = start
				continue
			}
			lines, long = lines[:len(lines)-1], false
		}
		if start > 0 && len(lines) > 0 {
			if carry, first = lines[0], 1; len(carry) > maxLine {
				carry, long = nil, true
			}
		}
		for i := len(lines) - 1; i >= first; i-- {
			if len(bytes.TrimSpace(lines[i])) == 0 {
				continue
			}
			if !fn(lines[i]) {
				return true
			}
		}
		end = start
	}
	return false
}
