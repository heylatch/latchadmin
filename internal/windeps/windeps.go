// Package windeps checks what a game server needs from Windows before it can start: the Microsoft Visual C++
// runtime, and the other DLLs its binary asks for. It also installs the runtime, from Microsoft only.
package windeps

import (
	"context"
	"debug/pe"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/heylatch/latchadmin/internal/netx"
)

// RedistURL is Microsoft's permanent link to the newest Visual C++ 2015–2022 Redistributable (x64).
const RedistURL = "https://aka.ms/vs/17/release/vc_redist.x64.exe"

// States of the Visual C++ runtime.
const (
	OK      = "ok" // also outside Windows, where servers don't need it
	Missing = "missing"
	Old     = "old"
)

// Runtime is the Visual C++ runtime found on this machine.
type Runtime struct {
	State   string `json:"state"`
	Version string `json:"version,omitempty"` // of msvcp140.dll, when it could be read
	Min     string `json:"min"`
	URL     string `json:"url"`
}

// runtimeDLLs are the files of the Visual C++ runtime that the game servers load.
var runtimeDLLs = []string{"msvcp140.dll", "msvcp140_atomic_wait.dll", "vcruntime140.dll", "vcruntime140_1.dll"}

// Servers are built with Visual Studio 2022 17.10 or newer, whose programs need at least this runtime.
const minMajor, minMinor = 14, 40

// checkRuntime looks for the runtime in dir. A version that can't be read counts as fine: a wrong guess here would
// keep someone from installing a server.
func checkRuntime(dir string, version func(path string) (major, minor, build int, err error)) Runtime {
	r := Runtime{State: OK, Min: fmt.Sprintf("%d.%d", minMajor, minMinor), URL: RedistURL}
	for _, n := range runtimeDLLs {
		if _, err := os.Stat(filepath.Join(dir, n)); errors.Is(err, os.ErrNotExist) {
			r.State = Missing
			return r
		}
	}
	major, minor, build, err := version(filepath.Join(dir, "msvcp140.dll"))
	if err != nil {
		return r
	}
	r.Version = fmt.Sprintf("%d.%d.%d", major, minor, build)
	if major < minMajor || (major == minMajor && minor < minMinor) {
		r.State = Old
	}
	return r
}

// Exit codes Windows gives a program it couldn't load.
const (
	exitDLLNotFound        = 0xC0000135 // STATUS_DLL_NOT_FOUND
	exitEntryPointNotFound = 0xC0000139 // STATUS_ENTRYPOINT_NOT_FOUND: a DLL is there, but an older one than needed
)

// Failure says why Windows couldn't load a server's binary.
type Failure struct {
	// DLLs are the missing files, as the binary names them. Empty when they couldn't be worked out.
	DLLs []string `json:"dlls"`
	// VisualCpp is set when installing the Visual C++ runtime fixes it.
	VisualCpp bool `json:"visualCpp"`
}

// Explain reports what kept Windows from loading exe, or nil when code means something else. The code only says that
// a DLL is missing, so the files the binary asks for are looked up one by one.
func Explain(code int, exe string) *Failure {
	return explain(code, exe, searchDirs(), Check)
}

func explain(code int, exe string, dirs []string, check func() Runtime) *Failure {
	switch uint32(code) {
	case exitDLLNotFound:
		f := &Failure{DLLs: missingDLLs(exe, dirs)}
		f.VisualCpp = slices.ContainsFunc(f.DLLs, isRuntimeDLL) || (len(f.DLLs) == 0 && check().State != OK)
		return f
	case exitEntryPointNotFound:
		if check().State != OK {
			return &Failure{DLLs: []string{}, VisualCpp: true}
		}
	}
	return nil
}

// Short is the reason in a few words, for the exit note.
func (f *Failure) Short() string {
	switch {
	case len(f.DLLs) > 0:
		return strings.Join(f.DLLs, ", ") + " not found"
	case f.VisualCpp:
		return "Visual C++ is missing or too old"
	}
	return "a DLL is missing"
}

// Advice is what to do about it, for the console.
func (f *Failure) Advice() string {
	switch {
	case f.VisualCpp:
		return "Windows couldn't load the server: the Microsoft Visual C++ Redistributable is missing or too old. Install it from this server's page or from " + RedistURL + ", then start the server"
	case len(f.DLLs) > 0:
		return "Windows couldn't load the server: " + f.Short() + ". Put it back into the server folder (an antivirus may have removed it), then start the server"
	}
	return "Windows couldn't load the server: a DLL it needs is missing. Run the server program by hand once: Windows then names the file"
}

// isRuntimeDLL reports whether name comes with the Visual C++ Redistributable.
func isRuntimeDLL(name string) bool {
	name = strings.ToLower(name)
	for _, p := range []string{"msvcp140", "vcruntime140", "concrt140", "vccorlib140", "vcomp140", "mfc140"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// missingDLLs lists the DLLs exe needs that are neither next to it nor in dirs, following the DLLs next to it (they
// have needs of their own). It returns an empty list when the binary can't be read.
func missingDLLs(exe string, dirs []string) []string {
	home := filepath.Dir(exe)
	out := []string{}
	seen := map[string]bool{}
	var visit func(path string)
	visit = func(path string) {
		for _, name := range imports(path) {
			key := strings.ToLower(name)
			// API sets are names Windows resolves by itself, not files.
			if seen[key] || strings.HasPrefix(key, "api-ms-") || strings.HasPrefix(key, "ext-ms-") {
				continue
			}
			seen[key] = true
			if local := filepath.Join(home, name); isFile(local) {
				visit(local)
				continue
			}
			if !slices.ContainsFunc(dirs, func(d string) bool { return isFile(filepath.Join(d, name)) }) {
				out = append(out, name)
			}
		}
	}
	visit(exe)
	return out
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// imports lists the DLLs a binary loads at start.
func imports(path string) []string {
	f, err := pe.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	syms, err := f.ImportedSymbols() // "function:file.dll"
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range syms {
		// Only a plain file name: it is joined to folders.
		if _, dll, ok := strings.Cut(s, ":"); ok && dll != "" && !strings.ContainsAny(dll, `/\:`) && !slices.Contains(out, dll) {
			out = append(out, dll)
		}
	}
	return out
}

// ErrNotWindows is returned where the runtime isn't needed.
var ErrNotWindows = errors.New("Visual C++ is only needed on Windows")

// maxInstaller is far above the installer's real size (about 25 MB).
const maxInstaller = 200 << 20

// fetch downloads the installer to path.
func fetch(ctx context.Context, url, path string, progress func(done, total int64)) error {
	res, err := netx.Get(ctx, url, nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Microsoft answered HTTP %d", res.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.TeeReader(io.LimitReader(res.Body, maxInstaller+1), &counter{total: res.ContentLength, report: progress}))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return err
	case n > maxInstaller:
		return errors.New("the download is larger than expected")
	case res.ContentLength > 0 && n != res.ContentLength:
		return errors.New("the download was cut short")
	}
	return nil
}

type counter struct {
	done, total int64
	report      func(done, total int64)
}

func (c *counter) Write(b []byte) (int, error) {
	c.done += int64(len(b))
	c.report(c.done, max(c.total, 0))
	return len(b), nil
}

// installerResult turns the installer's exit code into an error, or reports that Windows has to restart to finish.
func installerResult(code int) (reboot bool, err error) {
	c := uint32(code)
	if c&0xFFFF0000 == 0x80070000 { // a Windows error code wrapped in an HRESULT
		c &= 0xFFFF
	}
	switch c {
	case 0, 1638: // installed, or a newer version already is
		return false, nil
	case 3010, 1641:
		return true, nil
	case 5, 740, 1223, 1602, 1925:
		return false, errors.New("Windows didn't get permission to install it. Accept the Windows prompt on the machine LatchAdmin runs on, or run LatchAdmin as administrator and try again")
	case 1618:
		return false, errors.New("another installation is running on this machine; try again when it's done")
	}
	return false, fmt.Errorf("Microsoft's installer failed (code %d). Install it by hand from %s", code, RedistURL)
}
