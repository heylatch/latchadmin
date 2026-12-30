//go:build windows

package windeps

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/heylatch/latchadmin/internal/fsx"
)

// Check looks for the Visual C++ runtime in Windows' own folder, where the Redistributable puts it.
func Check() Runtime {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return Runtime{State: OK}
	}
	return checkRuntime(dir, fileVersion)
}

func fileVersion(path string) (major, minor, build int, err error) {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	if size == 0 {
		return 0, 0, 0, errors.New("no version information")
	}
	buf := make([]byte, size)
	if err := windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&buf[0])); err != nil {
		return 0, 0, 0, err
	}
	var info *windows.VS_FIXEDFILEINFO
	var n uint32
	if err := windows.VerQueryValue(unsafe.Pointer(&buf[0]), `\`, unsafe.Pointer(&info), &n); err != nil {
		return 0, 0, 0, err
	}
	if info == nil || n < uint32(unsafe.Sizeof(*info)) {
		return 0, 0, 0, errors.New("no version information")
	}
	return int(info.FileVersionMS >> 16), int(info.FileVersionMS & 0xFFFF), int(info.FileVersionLS >> 16), nil
}

// searchDirs are the folders Windows looks in for a program's DLLs, besides the program's own.
func searchDirs() []string {
	var dirs []string
	if d, err := windows.GetSystemDirectory(); err == nil {
		dirs = append(dirs, d)
	}
	if d, err := windows.GetWindowsDirectory(); err == nil {
		dirs = append(dirs, d, filepath.Join(d, "System"))
	}
	return append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
}

// Install downloads the Redistributable into dir, checks that Microsoft signed it and runs it without a window.
// Windows itself asks for permission when the panel doesn't run as administrator.
func Install(ctx context.Context, dir string, progress func(stage string, done, total int64)) (reboot bool, err error) {
	// Only the panel's user and administrators get into the folder: the installer runs with administrator rights, and
	// would load a DLL somebody put next to it.
	tmp, err := fsx.MkdirPrivate(dir, "vc-redist-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(tmp)
	path := filepath.Join(tmp, "vc_redist.x64.exe")
	progress("download", 0, 0)
	if err := fetch(ctx, RedistURL, path, func(done, total int64) { progress("download", done, total) }); err != nil {
		return false, fmt.Errorf("download Visual C++ from Microsoft: %w", err)
	}
	progress("install", 0, 0)
	// Held open without sharing writes or deletes from the check until the installer ends, so what runs is the file
	// that was checked.
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h) // before RemoveAll above
	if err := signedByMicrosoft(path, h); err != nil {
		return false, fmt.Errorf("the download was refused: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	err = exec.CommandContext(ctx, path, "/install", "/quiet", "/norestart").Run()
	if ctx.Err() != nil {
		return false, errors.New("Microsoft's installer didn't finish in 20 minutes. Look for a Windows prompt on the machine LatchAdmin runs on")
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return installerResult(ee.ExitCode())
	}
	return false, err
}

var (
	wintrust                = windows.NewLazySystemDLL("wintrust.dll")
	provDataFromStateData   = wintrust.NewProc("WTHelperProvDataFromStateData")
	getProvSignerFromChain  = wintrust.NewProc("WTHelperGetProvSignerFromChain")
	getProvCertFromChain    = wintrust.NewProc("WTHelperGetProvCertFromChain")
	errNotSignedByMicrosoft = errors.New("Microsoft didn't sign it")
)

// cryptProviderCert is the start of CRYPT_PROVIDER_CERT.
type cryptProviderCert struct {
	size uint32
	cert *windows.CertContext
}

// signedByMicrosoft checks the Authenticode signature of an open file, and that its signer is Microsoft.
func signedByMicrosoft(path string, h windows.Handle) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	data := &windows.WinTrustData{
		Size:             uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:         windows.WTD_UI_NONE,
		RevocationChecks: windows.WTD_REVOKE_NONE,
		UnionChoice:      windows.WTD_CHOICE_FILE,
		StateAction:      windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&windows.WinTrustFileInfo{
			Size:     uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})),
			FilePath: name,
			File:     h,
		}),
	}
	err = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	}()
	if err != nil {
		return fmt.Errorf("its signature isn't valid (%w)", err)
	}
	prov, _, _ := provDataFromStateData.Call(uintptr(data.StateData))
	if prov == 0 {
		return errNotSignedByMicrosoft
	}
	signer, _, _ := getProvSignerFromChain.Call(prov, 0, 0, 0)
	if signer == 0 {
		return errNotSignedByMicrosoft
	}
	p, _, _ := getProvCertFromChain.Call(signer, 0) // the first certificate of the chain is the signer's own
	if p == 0 {
		return errNotSignedByMicrosoft
	}
	pc := *(**cryptProviderCert)(unsafe.Pointer(&p)) // memory of wintrust.dll, valid until the state is closed
	if pc.cert == nil || certName(pc.cert) != "Microsoft Corporation" {
		return errNotSignedByMicrosoft
	}
	return nil
}

func certName(c *windows.CertContext) string {
	buf := make([]uint16, 256)
	windows.CertGetNameString(c, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &buf[0], uint32(len(buf)))
	return windows.UTF16ToString(buf)
}
