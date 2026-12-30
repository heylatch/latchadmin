package fsx

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Go's file modes don't restrict who can read a file on Windows. These functions do it with access lists: the panel's
// own user, SYSTEM and Administrators get full access, everything inside inherits that, and nothing comes from the
// folder above.

// access lists for the folder itself, and for folders and files inside it as they look when they inherit from it. The
// last entry is for the panel's user.
const (
	rootACL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;%s)"
	dirACL  = "D:ARAI(A;OICIID;FA;;;SY)(A;OICIID;FA;;;BA)(A;OICIID;FA;;;%s)"
	fileACL = "D:ARAI(A;ID;FA;;;SY)(A;ID;FA;;;BA)(A;ID;FA;;;%s)"
)

func currentUser() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid, nil
}

func aclFor(list string) (*windows.SECURITY_DESCRIPTOR, error) {
	me, err := currentUser()
	if err != nil {
		return nil, err
	}
	return windows.SecurityDescriptorFromString(fmt.Sprintf(list, me))
}

// Private restricts a folder and everything in it. An error says what couldn't be restricted; the panel can use the
// folder in any case: when it couldn't afterwards, the old access list comes back.
//
// Until now other accounts may have been able to write in the folder, so nothing in it is trusted. The folder itself
// comes first, and every folder inside before its entries: once a folder is restricted nobody else can swap an entry
// for a link, which is why the entries can be opened by path. Each is then checked and changed through one handle that
// doesn't follow links. A file with several names (hard links) is replaced by a copy of its own, so another name outside
// the folder doesn't lead to it any more. Links and anything the panel's user can't change stay as they are and are
// counted in the error; a folder that couldn't be restricted isn't walked into. Windows' own way of passing a change on to everything inside (SetNamedSecurityInfo) works by
// path and isn't used.
func Private(dir string) error {
	dir, err := realDir(dir)
	if err != nil {
		return err
	}
	if err := canRestrict(dir); err != nil {
		return err
	}
	h, _, err := openEntry(dir, windows.READ_CONTROL|windows.WRITE_DAC)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	old, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	rootErr := restrict(dir, rootACL)
	if err := tryWrite(dir); err != nil {
		_ = old.SetControl(windows.SE_DACL_AUTO_INHERIT_REQ, windows.SE_DACL_AUTO_INHERIT_REQ)
		_ = windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION, old)
		return fmt.Errorf("the panel couldn't write there afterwards, so the old permissions are back: %w", err)
	}
	if rootErr != nil {
		return rootErr // others can still change what is in it, so nothing inside is safe to touch
	}
	var first error
	count := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if p == dir {
			return err
		}
		switch {
		case err != nil:
		case d.IsDir():
			err = restrict(p, dirACL)
		case strings.HasPrefix(d.Name(), copyPrefix):
			err = os.Remove(p) // left by a start that was cut off
		default:
			if err = restrict(p, fileACL); errors.Is(err, errNames) {
				if err = ownCopy(p); err == nil {
					err = restrict(p, fileACL)
				}
			}
		}
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if count++; count == 1 {
			rel, _ := filepath.Rel(dir, p)
			first = fmt.Errorf("%s: %w", rel, err)
		}
		if d != nil && d.IsDir() {
			return fs.SkipDir // for the same reason
		}
		return nil
	})
	if first != nil {
		return fmt.Errorf("entries in it that couldn't be protected: %d, the first is %w", count, first)
	}
	return nil
}

const copyPrefix = ".latchadmin-copy-"

// ownCopy puts a copy of a file in its place. The copy is new and inherits the access list of its folder, which is
// already restricted; the file's other names keep the old one.
func ownCopy(path string) (err error) {
	h, err := openRaw(path, windows.GENERIC_READ)
	if err != nil {
		return err
	}
	src := os.NewFile(uintptr(h), path)
	defer src.Close()
	if dir, err := checkEntry(h); dir || !errors.Is(err, errNames) {
		return errors.New("it changed meanwhile")
	}
	info, err := src.Stat()
	if err != nil {
		return err
	}
	dst, err := os.CreateTemp(filepath.Dir(path), copyPrefix)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(dst.Name())
		}
	}()
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	_ = os.Chtimes(dst.Name(), info.ModTime(), info.ModTime())
	_ = src.Close()
	return os.Rename(dst.Name(), path)
}

// realDir follows links to the folder dir stands for.
func realDir(dir string) (string, error) {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if int(n) > len(buf) {
		return "", errors.New("its path is too long")
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// canRestrict refuses places where the access list would do nothing, or far too much. dir comes from realDir.
func canRestrict(dir string) error {
	if strings.HasPrefix(dir, `\\?\UNC\`) {
		return errors.New("it is on a network drive, where the share decides who gets in")
	}
	home, _ := os.UserHomeDir()
	for _, d := range []string{filepath.VolumeName(dir) + `\`, home} {
		a, err1 := os.Stat(dir)
		b, err2 := os.Stat(d)
		if err1 == nil && err2 == nil && os.SameFile(a, b) {
			return errors.New("it is a whole drive or a user's home folder")
		}
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	root := make([]uint16, windows.MAX_LONG_PATH)
	if err := windows.GetVolumePathName(name, &root[0], uint32(len(root))); err != nil {
		return err
	}
	var flags uint32
	if err := windows.GetVolumeInformation(&root[0], nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return err
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return errors.New("its drive isn't NTFS and keeps no permissions")
	}
	return nil
}

var (
	errLink  = errors.New("it is a link")
	errNames = errors.New("it has another name elsewhere (a hard link)")
	errOwner = errors.New("another account owns it and can change its permissions")
)

// openEntry opens a file or folder itself, never what a link in its place points to: a link gives errLink, a file with
// several names errNames. Other reparse points, like files a cloud drive keeps online, are opened like any file.
func openEntry(path string, access uint32) (h windows.Handle, dir bool, err error) {
	if h, err = openRaw(path, access); err != nil {
		return 0, false, err
	}
	if dir, err = checkEntry(h); err != nil {
		_ = windows.CloseHandle(h)
		return 0, false, err
	}
	return h, dir, nil
}

func openRaw(path string, access uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(name, access|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
}

func checkEntry(h windows.Handle) (dir bool, err error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return false, err
	}
	dir = info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		var tag struct{ attributes, tag uint32 } // FILE_ATTRIBUTE_TAG_INFO
		if err := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&tag)), uint32(unsafe.Sizeof(tag))); err != nil {
			return false, err
		}
		if tag.tag&0x20000000 != 0 { // a name surrogate: it stands for something elsewhere
			return false, errLink
		}
	}
	if !dir && info.NumberOfLinks > 1 {
		return false, errNames
	}
	return dir, nil
}

// restrict gives one file or folder this access list. An owner can always change the list, so one that isn't the
// panel's user, SYSTEM or Administrators is replaced too, before the list or, when only the new list allows it, after.
func restrict(path, list string) error {
	owned, err := ownerStep(path)
	if errors.Is(err, errLink) || errors.Is(err, errNames) {
		return err
	}
	if err := setACL(path, list); err != nil {
		return err
	}
	if owned {
		return nil
	}
	if _, err := ownerStep(path); err != nil {
		return fmt.Errorf("%w: %w", errOwner, err)
	}
	return setACL(path, list)
}

// ownerStep is replaced in tests.
var ownerStep = takeOwner

func setACL(path, list string) error {
	h, dir, err := openEntry(path, windows.READ_CONTROL|windows.WRITE_DAC)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if dir != (list != fileACL) {
		return errors.New("it isn't an ordinary file or folder")
	}
	want, err := aclFor(list)
	if err != nil {
		return err
	}
	cur, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if sameACL(cur, want) {
		return nil
	}
	return windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION, want)
}

func sameACL(a, b *windows.SECURITY_DESCRIPTOR) bool {
	ca, _, err1 := a.Control()
	cb, _, err2 := b.Control()
	_, la, ok := strings.Cut(a.String(), "(")
	_, lb, _ := strings.Cut(b.String(), "(")
	return err1 == nil && err2 == nil && (ca^cb)&windows.SE_DACL_PROTECTED == 0 && ok && la == lb
}

// trustedOwner is replaced in tests.
var trustedOwner = func(owner, me *windows.SID) bool {
	return owner != nil && (owner.Equals(me) || owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid))
}

// takeOwner makes the panel's user the owner of what another account owns. ok: nobody else owns it (now).
func takeOwner(path string) (ok bool, err error) {
	h, _, err := openEntry(path, windows.READ_CONTROL)
	if err != nil {
		return false, err
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	_ = windows.CloseHandle(h)
	if err != nil {
		return false, err
	}
	me, err := currentUser()
	if err != nil {
		return false, err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return false, err
	}
	if trustedOwner(owner, me) {
		return true, nil
	}
	if h, _, err = openEntry(path, windows.WRITE_OWNER); err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	mine, err := windows.SecurityDescriptorFromString("O:" + me.String())
	if err != nil {
		return false, err
	}
	err = windows.SetKernelObjectSecurity(h, windows.OWNER_SECURITY_INFORMATION, mine)
	return err == nil, err
}

// tryWrite checks that the panel can still use the folder. Replaced in tests.
var tryWrite = func(dir string) error {
	f, err := os.CreateTemp(dir, ".access-")
	if err != nil {
		return err
	}
	_ = f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	_, err = os.ReadDir(dir)
	return err
}

// MkdirPrivate makes a new folder in dir that is restricted from the start.
func MkdirPrivate(dir, prefix string) (string, error) {
	sd, err := aclFor(rootACL)
	if err != nil {
		return "", err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	for i := 0; ; i++ {
		id, err := windows.GenerateGUID()
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, prefix+id.String()[1:9])
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return "", err
		}
		err = windows.CreateDirectory(name, sa)
		if err == nil {
			return path, nil
		}
		if i == 10 || !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return "", &fs.PathError{Op: "mkdir", Path: path, Err: err}
		}
	}
}
