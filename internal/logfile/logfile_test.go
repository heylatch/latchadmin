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
		if err := Append(p, fmt.Appendf(nil, "line %02d", i), 100); err != nil {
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
