//go:build windows

package windeps

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func checkSignature(t *testing.T, path string) error {
	t.Helper()
	name, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	return signedByMicrosoft(path, h)
}

func TestFileVersion(t *testing.T) {
	dir, _ := windows.GetSystemDirectory()
	major, _, build, err := fileVersion(filepath.Join(dir, "kernel32.dll"))
	if err != nil || major < 6 || build == 0 {
		t.Errorf("kernel32.dll: major %d, build %d, %v", major, build, err)
	}
	if r := Check(); r.State != OK && r.State != Missing && r.State != Old {
		t.Errorf("Check: %+v", r)
	} else {
		t.Logf("Visual C++ here: %+v", r)
	}
}

// The real installer is checked, never run.
func TestSignatureOfRealInstaller(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vc_redist.x64.exe")
	if err := fetch(t.Context(), RedistURL, path, func(int64, int64) {}); err != nil {
		t.Skipf("can't download it here: %v", err)
	}
	if err := checkSignature(t, path); err != nil {
		t.Errorf("Microsoft's installer was refused: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2]++
	changed := filepath.Join(t.TempDir(), "changed.exe")
	if err := os.WriteFile(changed, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkSignature(t, changed); err == nil {
		t.Error("a changed installer was accepted")
	}
}

func TestUnsignedFileRefused(t *testing.T) {
	self, err := os.Executable() // this test binary: a program nobody signed
	if err != nil {
		t.Fatal(err)
	}
	if err := checkSignature(t, self); err == nil {
		t.Error("an unsigned program was accepted")
	}
}
