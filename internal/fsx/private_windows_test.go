package fsx

import (
	"errors"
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
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
	if protected {
		info = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func junction(t *testing.T, link, target string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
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
	junction(t, filepath.Join(dir, "link"), filepath.Dir(outside))
	before, beforeDir := access(t, outside), access(t, filepath.Dir(outside))
	for range 2 { // the second start finds the rest done
		if err := Private(dir); err == nil || !strings.HasPrefix(err.Error(), "entries in it that couldn't be protected: 1, the first is link: it is a link") {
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

// A file that has another name outside the folder gets a copy of its own; the outside one stays as it was.
func TestPrivateReplacesHardLinks(t *testing.T) {
	root := t.TempDir()
	open(t, root, false)
	outside := write(t, filepath.Join(root, "outside.key"))
	if err := os.WriteFile(outside, []byte("the content"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "data")
	leftover := write(t, filepath.Join(dir, "sub", copyPrefix+"1"))
	inside := filepath.Join(dir, "sub", "secret.key")
	if err := os.Link(outside, inside); err != nil {
		t.Fatal(err)
	}
	before := access(t, outside)
	for range 2 {
		if err := Private(dir); err != nil {
			t.Fatal(err)
		}
	}
	onlyPrivate(t, inside)
	if a := access(t, outside); a != before {
		t.Errorf("outside: %s, was %s", a, before)
	}
	for _, p := range []string{inside, outside} {
		if h, _, err := openEntry(p, windows.READ_CONTROL); err != nil { // refuses a file with several names
			t.Errorf("%s: %v", p, err)
		} else {
			_ = windows.CloseHandle(h)
		}
	}
	// Writing to one no longer reaches the other.
	if err := os.WriteFile(outside, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(inside); err != nil || string(raw) != "the content" {
		t.Errorf("inside: %q, %v", raw, err)
	}
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("leftover: %v", err)
	}
	// A copy that fails leaves the file and no temporary one behind, and is reported.
	again := filepath.Join(dir, "again.key")
	if err := os.Link(outside, again); err != nil {
		t.Fatal(err)
	}
	name, _ := windows.UTF16PtrFromString(again)
	held, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = Private(dir)
	_ = windows.CloseHandle(held)
	if err == nil || !strings.Contains(err.Error(), "couldn't be protected: 1, the first is again.key") {
		t.Errorf("held file: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, copyPrefix+"*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if raw, _ := os.ReadFile(again); string(raw) != "changed" {
		t.Errorf("held file now holds %q", raw)
	}
}

// A folder that couldn't be restricted isn't walked into: others could still swap what is in it.
func TestPrivateSkipsWhatItCantProtect(t *testing.T) {
	root := t.TempDir()
	open(t, root, false)
	file := write(t, filepath.Join(root, "data", "sub", "x.json"))
	next := write(t, filepath.Join(root, "data", "y.json"))
	before := access(t, file)
	defer func(f func(string) (bool, error)) { ownerStep = f }(ownerStep)
	ownerStep = func(path string) (bool, error) {
		if filepath.Base(path) == "sub" {
			return false, os.ErrPermission
		}
		return takeOwner(path)
	}
	err := Private(filepath.Join(root, "data"))
	if err == nil || !strings.HasPrefix(err.Error(), "entries in it that couldn't be protected: 1, the first is sub: another account owns it") {
		t.Fatal(err)
	}
	if access(t, file) != before {
		t.Error("went into a folder that isn't protected")
	}
	onlyPrivate(t, next)
	ownerStep = func(string) (bool, error) { return false, os.ErrPermission }
	open(t, next, false)
	before = access(t, next)
	if err := Private(filepath.Join(root, "data")); !errors.Is(err, errOwner) {
		t.Fatal(err)
	}
	if access(t, next) != before {
		t.Error("the folder itself isn't protected, but its entries were changed")
	}
}

// A data folder that is a link: the folder it stands for is restricted, with everything in it.
func TestPrivateThroughJunction(t *testing.T) {
	root := t.TempDir()
	open(t, root, false)
	file := write(t, filepath.Join(root, "real", "sub", "x.json"))
	link := filepath.Join(root, "link")
	junction(t, link, filepath.Join(root, "real"))
	if err := Private(link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, filepath.Dir(file), filepath.Join(root, "real")} {
		onlyPrivate(t, p)
	}
}

// What another account owns goes to the panel's user: an owner could change the permissions back.
func TestPrivateTakesOwnership(t *testing.T) {
	// Giving something to another account needs a privilege only administrators have.
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	priv := windows.Tokenprivileges{PrivilegeCount: 1}
	name, _ := windows.UTF16PtrFromString("SeRestorePrivilege")
	if err := windows.LookupPrivilegeValue(nil, name, &priv.Privileges[0].Luid); err != nil {
		t.Fatal(err)
	}
	priv.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.AdjustTokenPrivileges(tok, false, &priv, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	defer func() {
		priv.Privileges[0].Attributes = 0
		_ = windows.AdjustTokenPrivileges(tok, false, &priv, 0, nil, nil)
	}()
	root := t.TempDir()
	open(t, root, false)
	file := write(t, filepath.Join(root, "data", "x.json"))
	dir := filepath.Dir(file)
	other, _ := windows.StringToSid("S-1-5-19") // LOCAL SERVICE
	for _, p := range []string{file, dir} {
		if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, other, nil, nil, nil); err != nil {
			t.Skipf("can't give a file to another account: %v", err)
		}
	}
	if err := Private(dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{file, dir} {
		onlyPrivate(t, p)
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		if owner, _, _ := sd.Owner(); owner.Equals(other) {
			t.Errorf("%s still belongs to %s", filepath.Base(p), owner)
		}
	}
}

// The same without another account at hand: an owner that isn't trusted is replaced by the panel's user.
func TestTakeOwner(t *testing.T) {
	file := write(t, filepath.Join(t.TempDir(), "x.json"))
	defer func(f func(owner, me *windows.SID) bool) { trustedOwner = f }(trustedOwner)
	trustedOwner = func(_, _ *windows.SID) bool { return false }
	if ok, err := takeOwner(file); !ok || err != nil {
		t.Fatal(ok, err)
	}
	me, err := currentUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if owner, _, _ := sd.Owner(); !owner.Equals(me) {
		t.Errorf("owned by %s", owner)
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
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	if home, err = realDir(home); err != nil {
		t.Fatal(err)
	}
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
