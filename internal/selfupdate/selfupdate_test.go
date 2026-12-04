package selfupdate

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifySumsRejectsWrongKeyAndTampering(t *testing.T) {
	sums := []byte("# latchadmin 1.0.0\naa11  latchadmin-windows-amd64.exe\nbb22  latchadmin-linux-amd64\n")
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(other, sums))
	if _, err := VerifySums(sums, []byte(sig), "1.0.0", "latchadmin-linux-amd64"); err == nil {
		t.Fatal("signature from another key was accepted")
	}
	if _, err := VerifySums(sums, []byte("not base64!"), "1.0.0", "latchadmin-linux-amd64"); err == nil {
		t.Fatal("garbage signature was accepted")
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"1.2.3", "1.2.3", 0}, {"1.10.0", "1.9.9", 1}, {"v0.1.0", "0.2.0", -1}, {"1.0.0-beta", "1.0.0", 0}, {"0.0.0-dev", "0.1.0", -1}}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s,%s)=%d", c.a, c.b, got)
		}
	}
}

func TestCleanOldRemovesDownloads(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "latchadmin.exe")
	keep := []string{"latchadmin.exe", "latchadmin.exe.newer", "other.exe.new-123"}
	gone := []string{"latchadmin.exe.old", "latchadmin.exe.new", "latchadmin.exe.new-123", "latchadmin.exe.new-abc"}
	for _, n := range append(append([]string{}, keep...), gone...) {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cleanOld(exe)
	for _, n := range keep {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s was removed", n)
		}
	}
	for _, n := range gone {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			t.Errorf("%s was left", n)
		}
	}
}

func TestSwapRemovesTamperedDownload(t *testing.T) {
	next := filepath.Join(t.TempDir(), "latchadmin.exe.new-1")
	if err := os.WriteFile(next, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Swap(next, []byte("not the hash")); err == nil {
		t.Fatal("a file with the wrong hash was swapped in")
	}
	if _, err := os.Stat(next); err == nil {
		t.Fatal("the refused download was left on disk")
	}
}
