package fsx

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Go's file modes don't restrict who can read a file on Windows. These functions do it with access lists: the panel's
// own user, SYSTEM and Administrators get full access, everything inside inherits that, and nothing comes from the
// folder above.

func privateACL() (*windows.SECURITY_DESCRIPTOR, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + u.User.Sid.String() + ")")
}

// Private restricts a folder and everything in it. When the panel couldn't use the folder afterwards, the old access
// list comes back and an error is returned.
func Private(dir string) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := canRestrict(dir); err != nil {
		return err
	}
	sd, err := privateACL()
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	old, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	// Windows passes the change on to everything inside that inherits its access.
	if err := setACL(dir, acl, true); err != nil {
		return err
	}
	if err := tryWrite(dir); err != nil {
		if was, _, derr := old.DACL(); derr == nil {
			control, _, _ := old.Control()
			_ = setACL(dir, was, control&windows.SE_DACL_PROTECTED != 0)
		}
		return fmt.Errorf("the panel couldn't write there afterwards, so the old permissions are back: %w", err)
	}
	return inheritInside(dir)
}

// canRestrict refuses places where the access list would do nothing, or far too much.
func canRestrict(dir string) error {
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
	if windows.GetDriveType(&root[0]) == windows.DRIVE_REMOTE {
		return errors.New("it is on a network drive, where the share decides who gets in")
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

func setACL(path string, acl *windows.ACL, protected bool) error {
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
	if protected {
		info = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info, nil, nil, acl, nil)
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

// inheritInside makes files and folders with an access list of their own (moved in, or set by hand) inherit too. Links
// are neither changed nor followed.
func inheritInside(dir string) error {
	none, err := windows.SecurityDescriptorFromString("D:")
	if err != nil {
		return err
	}
	empty, _, err := none.DACL()
	if err != nil {
		return err
	}
	var failed error
	count := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if p == dir || (err == nil && d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0) {
			return nil
		}
		if err == nil && !inheritsOnly(p) {
			err = setACL(p, empty, false)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = err
			count++
		}
		return nil
	})
	if failed != nil {
		return fmt.Errorf("%d of the files in it kept their own permissions (%w)", count, failed)
	}
	return nil
}

// inheritsOnly reports whether everything in a file's access list comes from its folder.
func inheritsOnly(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED != 0 {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return false
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil || ace.Header.AceFlags&windows.INHERITED_ACE == 0 {
			return false
		}
	}
	return true
}

// MkdirPrivate makes a new folder in dir that is restricted from the start.
func MkdirPrivate(dir, prefix string) (string, error) {
	sd, err := privateACL()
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
