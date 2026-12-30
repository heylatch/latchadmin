// Package logfile keeps JSON line logs from growing without limit: past a size a log moves to <name>.1, the one before
// to .2 and so on, the oldest goes, and a new file starts. Logs are read from their end, newest line first. Callers do
// their own locking.
package logfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/heylatch/latchadmin/internal/fsx"
)

// DefaultLimit is the size at which a log starts a new file.
const DefaultLimit = 10 << 20

// maxLine is the longest line Back returns. Longer ones are skipped.
const maxLine = 1 << 20

// MaxKeep is the most older files a log can have.
const MaxKeep = 9

func older(path string, i int) string { return fmt.Sprintf("%s.%d", path, i) }

// Append adds a line to the log at path. When the line would take the file past limit, a new one starts first and the
// newest keep older ones stay (1 to MaxKeep), so a log takes at most (keep+1)*limit bytes. While another program holds
// a file and it can't be moved, the log may grow by another tenth; then lines are refused.
func Append(path string, line []byte, limit int64, keep int) error {
	line = append(line[:len(line):len(line)], '\n')
	if fi, err := os.Stat(path); err == nil && fi.Size() > 0 && fi.Size()+int64(len(line)) > limit {
		if err := rotate(path, fi.Size(), limit, keep); err != nil && fi.Size()+int64(len(line)) > slack(limit) {
			return err
		}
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

func slack(limit int64) int64 { return limit + limit/10 }

// rename is replaced in tests.
var rename = fsx.Rename

// rotate moves the log to .1 and the older files up by one, only as far as the first free place: when a step fails,
// the next try goes on from there and no file is pushed out for nothing.
func rotate(path string, size, limit int64, keep int) error {
	if size > slack(limit) {
		// Written before there was a limit: only its newest part stays.
		if err := trim(path, limit); err != nil {
			return err
		}
	}
	free := 1
	for ; free < keep; free++ {
		if _, err := os.Stat(older(path, free)); errors.Is(err, os.ErrNotExist) {
			break
		}
	}
	for i := free; i > 1; i-- {
		if err := rename(older(path, i-1), older(path, i)); err != nil {
			return err
		}
	}
	return rename(path, older(path, 1))
}

func trim(path string, n int64) error {
	raw, err := tail(path, n)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err = os.WriteFile(tmp, raw, 0o600); err == nil {
		err = rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// tail is the last n bytes of a file, from the start of a line.
func tail(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Seek(-n, io.SeekEnd); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, n))
	if err != nil {
		return nil, err
	}
	_, raw, _ = bytes.Cut(raw, []byte("\n"))
	return raw, nil
}

// Back hands the lines of the log at path to fn from the last to the first, going on with the older files. It stops
// when fn returns false and reports whether it did. Only what is in a file when it is opened is read.
func Back(path string, fn func(line []byte) bool) bool {
	if backFile(path, fn) {
		return true
	}
	for i := 1; i <= MaxKeep; i++ {
		if backFile(older(path, i), fn) {
			return true
		}
	}
	return false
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
