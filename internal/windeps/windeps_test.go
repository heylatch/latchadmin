package windeps

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/heylatch/latchadmin/internal/netx"
)

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckRuntime(t *testing.T) {
	version := func(major, minor int, err error) func(string) (int, int, int, error) {
		return func(string) (int, int, int, error) { return major, minor, 35211, err }
	}
	full, partial := t.TempDir(), t.TempDir()
	touch(t, full, runtimeDLLs...)
	touch(t, partial, "msvcp140.dll", "vcruntime140.dll") // a runtime from before 2019
	for _, c := range []struct {
		name, dir string
		version   func(string) (int, int, int, error)
		want      string
	}{
		{"nothing there", t.TempDir(), version(14, 44, nil), Missing},
		{"some files", partial, version(14, 16, nil), Missing},
		{"too old", full, version(14, 38, nil), Old},
		{"just new enough", full, version(14, 40, nil), OK},
		{"next major", full, version(15, 0, nil), OK},
		{"unreadable version", full, version(0, 0, errors.New("no")), OK},
	} {
		if r := checkRuntime(c.dir, c.version); r.State != c.want || r.Min != "14.40" || r.URL != RedistURL {
			t.Errorf("%s: got %+v, want %s", c.name, r, c.want)
		}
	}
}

func TestExplain(t *testing.T) {
	ok, missing := func() Runtime { return Runtime{State: OK} }, func() Runtime { return Runtime{State: Missing} }
	exe := filepath.Join(t.TempDir(), "Server.exe") // not readable as a program: which file is missing stays unknown
	for _, code := range []int{0, 1, -1, 139, 0xC0000005} {
		if f := explain(code, exe, nil, missing); f != nil {
			t.Errorf("code %d: got %+v, want nothing", code, f)
		}
	}
	if f := explain(3221225781, exe, nil, missing); f == nil || !f.VisualCpp {
		t.Errorf("runtime missing: got %+v", f)
	}
	if f := explain(3221225781, exe, nil, ok); f == nil || f.VisualCpp || f.Short() != "a DLL is missing" {
		t.Errorf("runtime there: got %+v", f)
	}
	if f := explain(0xC0000139, exe, nil, missing); f == nil || !f.VisualCpp {
		t.Errorf("old runtime: got %+v", f)
	}
	if f := explain(0xC0000139, exe, nil, ok); f != nil {
		t.Errorf("entry point missing with a good runtime: got %+v, want nothing", f)
	}
}

func TestIsRuntimeDLL(t *testing.T) {
	for n, want := range map[string]bool{"MSVCP140.dll": true, "VCRUNTIME140_1.dll": true, "libnode.dll": false, "msvcrt.dll": false} {
		if isRuntimeDLL(n) != want {
			t.Errorf("%s: want %v", n, want)
		}
	}
}

func TestFetch(t *testing.T) {
	body := strings.Repeat("a", 1<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ok" {
			http.Error(w, "no", 503)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	netx.AllowTestHost(strings.TrimPrefix(srv.URL, "http://"))
	path := filepath.Join(t.TempDir(), "x.exe")
	var last int64
	if err := fetch(context.Background(), srv.URL+"/ok", path, func(done, _ int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != body || last != int64(len(body)) {
		t.Errorf("got %d bytes, progress %d, want %d", len(b), last, len(body))
	}
	if err := fetch(context.Background(), srv.URL+"/down", path, func(int64, int64) {}); err == nil {
		t.Error("an error page was taken for the installer")
	}
}

func TestInstallerResult(t *testing.T) {
	for _, c := range []struct {
		code         int
		reboot, fail bool
	}{{0, false, false}, {1638, false, false}, {3010, true, false}, {1602, false, true}, {0x800704C7, false, true}, {1618, false, true}, {1603, false, true}} {
		if reboot, err := installerResult(c.code); reboot != c.reboot || (err != nil) != c.fail {
			t.Errorf("code %d: got %v, %v", c.code, reboot, err)
		}
	}
}

// TestRealServer runs against a real server folder: LATCHADMIN_TEST_SERVER=<folder>/ArcaneMPServer.exe.
func TestRealServer(t *testing.T) {
	exe := os.Getenv("LATCHADMIN_TEST_SERVER")
	if exe == "" {
		t.Skip("LATCHADMIN_TEST_SERVER not set")
	}
	all := missingDLLs(exe, nil)
	t.Logf("needs: %v", all)
	if !slices.ContainsFunc(all, isRuntimeDLL) {
		t.Error("the Visual C++ runtime isn't among them")
	}
}
