package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRealResource runs the built game-side resource (testdata/resource.js stubs the game around it) against the real
// bridge and REST handlers, so both sides of the protocol are checked together. Skipped without Node.
func TestRealResource(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	// The build with the hook this test reaches inside through, when the resource's build made one; else the
	// resource itself, which used to carry the hook.
	script, err := filepath.Abs("../bridge/testdata/server.test.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(script); err != nil {
		if script, err = filepath.Abs("../bridge/resource/dist/server.js"); err != nil {
			t.Fatal(err)
		}
	}
	s := testPanel(t)
	sv, _ := s.App.Store.Server("s1")
	if err := os.WriteFile(filepath.Join(sv.Dir, "server.json"), []byte(`{"maxplayers":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	owner := session(t, s, "u1")
	h := s.BridgeHandler()
	mux := http.NewServeMux()
	mux.Handle("/bridge/", h)
	mux.HandleFunc("/ctl", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		code, out := owner(r.URL.Query().Get("m"), r.URL.Query().Get("p"), string(b))
		w.Header().Set("X-Code", http.StatusText(code))
		_, _ = w.Write(out)
	})
	srv := httptest.NewServer(mux)
	defer srv.CloseClientConnections()
	cmd := exec.Command(node, "testdata/resource.js", script)
	cmd.Env = append(os.Environ(), "PANEL="+srv.URL, "KEY="+bridgeKey, "OWNER="+accOwner, "MOD="+accMod, "PLAYER="+accPlayer)
	out, err := cmd.CombinedOutput()
	t.Logf("\n%s", out)
	if err != nil || strings.Contains(string(out), "FAIL") {
		t.Fatalf("the resource and the panel disagree: %v", err)
	}
}
