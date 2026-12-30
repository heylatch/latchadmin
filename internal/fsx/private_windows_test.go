package fsx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// access is a path's access list in Windows' own notation.
func access(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

// open gives Everyone access to path, with an entry of its own.
func open(t *testing.T, path string, protected bool) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, _ := sd.DACL()
	if err := setACL(path, acl, protected); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func onlyPrivate(t *testing.T, path string) {
	t.Helper()
	a := access(t, path)
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := u.User.Sid.String()
	if strings.Count(a, "(A;") != 3 || !strings.Contains(a, ";SY)") || !strings.Contains(a, ";BA)") || (!strings.Contains(a, sid) && !strings.Contains(a, ";LA)")) {
		t.Errorf("%s: %s (user %s)", filepath.Base(path), a, sid)
	}
}

func TestPrivate(t *testing.T) {
	root := t.TempDir()
	open(t, root, false) // like a folder on a data drive that everybody can read
	dir := filepath.Join(root, "data")
	plain := write(t, filepath.Join(dir, "latchadmin.json"))
	deep := write(t, filepath.Join(dir, "servers", "s1", "console", "x.log"))
	own, locked := write(t, filepath.Join(dir, "own.json")), write(t, filepath.Join(dir, "locked", "x.json"))
	open(t, own, false)
	open(t, filepath.Dir(locked), true)
	// A junction leads out of the folder: what it points to isn't touched.
	outside := write(t, filepath.Join(root, "game", "server.json"))
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "link"), filepath.Dir(outside)).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	before, beforeDir := access(t, outside), access(t, filepath.Dir(outside))
	for range 2 { // the second start finds it done
		if err := Private(dir); err != nil {
			t.Fatal(err)
		}
		later := write(t, filepath.Join(dir, "later.json"))
		for _, p := range []string{dir, plain, deep, filepath.Dir(deep), own, locked, filepath.Dir(locked), later} {
			onlyPrivate(t, p)
		}
	}
	if !strings.HasPrefix(access(t, dir), "D:P") {
		t.Errorf("the folder still inherits: %s", access(t, dir))
	}
	if access(t, outside) != before || access(t, filepath.Dir(outside)) != beforeDir {
		t.Error("a folder behind a link was changed")
	}
	if raw, err := os.ReadFile(deep); err != nil || string(raw) != "x" {
		t.Errorf("the panel can't read its own file: %v", err)
	}
}

// When the panel can't use the folder afterwards, it gets its old permissions back.
func TestPrivateGoesBack(t *testing.T) {
	defer func(f func(string) error) { tryWrite = f }(tryWrite)
	tryWrite = func(string) error { return os.ErrPermission }
	root := t.TempDir()
	open(t, root, false)
	file := write(t, filepath.Join(root, "data", "x.json"))
	dir := filepath.Dir(file)
	before, beforeFile := access(t, dir), access(t, file)
	if err := Private(dir); err == nil {
		t.Fatal("no error")
	}
	if a, b := access(t, dir), access(t, file); a != before || b != beforeFile {
		t.Errorf("now %s and %s\nwas %s and %s", a, b, before, beforeFile)
	}
}

func TestPrivateRefusesTooMuch(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, d := range []string{filepath.VolumeName(home) + `\`, home} {
		if err := canRestrict(d); err == nil {
			t.Errorf("%s would be restricted", d)
		}
	}
}

func TestMkdirPrivate(t *testing.T) {
	root := t.TempDir()
	open(t, root, false)
	dir, err := MkdirPrivate(root, "vc-redist-")
	if err != nil {
		t.Fatal(err)
	}
	onlyPrivate(t, dir)
	onlyPrivate(t, write(t, filepath.Join(dir, "x.exe")))
	if a, err := MkdirPrivate(root, "vc-redist-"); err != nil || a == dir {
		t.Errorf("second folder: %s, %v", a, err)
	}
}
