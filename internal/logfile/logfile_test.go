package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendAndBack(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	for i := 0; i < 25; i++ {
		if err := Append(p, fmt.Appendf(nil, "line %02d", i), 100, 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{p, p + ".1"} {
		if fi, err := os.Stat(f); err != nil || fi.Size() > 100 {
			t.Fatalf("%s: %v, %v", f, fi, err)
		}
	}
	var got []string
	if Back(p, func(l []byte) bool { got = append(got, string(l)); return true }) {
		t.Fatal("stopped by itself")
	}
	// 12 lines of 7 bytes and a line break fit in 100 bytes: the newest file has 1, the one before 12.
	if len(got) != 13 || got[0] != "line 24" || got[12] != "line 12" {
		t.Fatalf("got %q", got)
	}
	n := 0
	if !Back(p, func([]byte) bool { n++; return n < 5 }) || n != 5 {
		t.Fatalf("read %d lines", n)
	}
}

func TestBackLongLines(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	for _, long := range []int{70 << 10, maxLine + 300<<10, 3 * maxLine} {
		raw := "first\n" + strings.Repeat("a", long) + "\nmiddle\n" + strings.Repeat("b", long) + "\nlast\n"
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		want := "last middle first"
		if long < maxLine {
			want = fmt.Sprintf("last b%d middle a%d first", long, long)
		}
		var got []string
		Back(p, func(l []byte) bool {
			if len(l) > 10 {
				got = append(got, fmt.Sprintf("%c%d", l[0], len(l)))
			} else {
				got = append(got, string(l))
			}
			return true
		})
		if strings.Join(got, " ") != want {
			t.Errorf("%d: got %q, want %q", long, got, want)
		}
	}
	// A file that is one long line without a line break before it.
	if err := os.WriteFile(p, []byte(strings.Repeat("a", 2*maxLine)+"\nlast\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	n := 0
	Back(p, func(l []byte) bool { n++; return string(l) == "last" })
	if n != 1 {
		t.Fatalf("%d lines", n)
	}
}

func TestAppendKeepsSeveralFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.jsonl")
	// A file from before the limit: only its newest part is kept.
	if err := os.WriteFile(p, []byte(strings.Repeat("old old\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	size := func() (n int64, files int) {
		list, _ := os.ReadDir(filepath.Dir(p))
		for _, e := range list {
			fi, _ := e.Info()
			n += fi.Size()
		}
		return n, len(list)
	}
	for i := 0; i < 100; i++ {
		if err := Append(p, fmt.Appendf(nil, "line %02d", i), 100, 3); err != nil {
			t.Fatal(err)
		}
		if n, files := size(); n > 400 || files > 4 {
			t.Fatalf("after line %d: %d bytes in %d files", i, n, files)
		}
		if i == 0 {
			var got []string
			Back(p, func(l []byte) bool { got = append(got, string(l)); return true })
			if len(got) != 13 || got[0] != "line 00" || got[1] != "old old" {
				t.Fatalf("after the first line: %q", got)
			}
		}
	}
	n := 99
	Back(p, func(l []byte) bool {
		if string(l) != fmt.Sprintf("line %02d", n) {
			t.Fatalf("got %q, want line %02d", l, n)
		}
		n--
		return true
	})
	if n != 99-40 { // 4 lines in the newest file, 12 in each of the three before
		t.Fatalf("read down to line %d", n)
	}
}

// A step that fails again and again pushes nothing out: once it works, every line is still there.
func TestRotateSurvivesFailingSteps(t *testing.T) {
	defer func(f func(from, to string) error) { rename = f }(rename)
	real := rename
	lines := func(from, to int) (s string) {
		for i := from; i <= to; i++ {
			s += fmt.Sprintf("line %03d\n", i)
		}
		return s
	}
	for _, blocked := range []string{"x.jsonl", "x.jsonl.1", "x.jsonl.2"} {
		p := filepath.Join(t.TempDir(), "x.jsonl")
		for name, body := range map[string]string{p + ".3": lines(1, 10), p + ".2": lines(11, 20), p + ".1": lines(21, 30), p: lines(31, 130)} {
			if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		fails := 0
		rename = func(from, to string) error {
			if filepath.Base(from) == blocked {
				fails++
				return os.ErrPermission
			}
			return real(from, to)
		}
		for i := 131; i <= 136; i++ {
			if i == 136 {
				rename = real
			}
			if err := Append(p, fmt.Appendf(nil, "line %03d", i), 900, 4); err != nil {
				t.Fatal(err)
			}
		}
		n := 136
		Back(p, func(l []byte) bool {
			if string(l) != fmt.Sprintf("line %03d", n) {
				t.Fatalf("%s: got %q, want line %03d", blocked, l, n)
			}
			n--
			return true
		})
		if fails != 5 || n != 0 {
			t.Errorf("%s: %d failures, read down to line %d", blocked, fails, n+1)
		}
	}
	// A file far over the limit stays as it is until its newest part has been saved.
	p := filepath.Join(t.TempDir(), "x.jsonl")
	if err := os.WriteFile(p, []byte(lines(1, 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	rename = func(string, string) error { return os.ErrPermission }
	if err := Append(p, []byte("line 201"), 900, 4); err == nil {
		t.Error("a file that can't be cut grew further")
	}
	if raw, _ := os.ReadFile(p); string(raw) != lines(1, 200) {
		t.Errorf("%d bytes left", len(raw))
	}
}
