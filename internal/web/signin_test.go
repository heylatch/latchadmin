package web

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// asUser runs a request through the panel with a fresh session of the user.
func asUser(t *testing.T, s *Server, uid, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	if err := s.newSession(w, httptest.NewRequest("GET", "/", nil), uid); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-LatchAdmin", "1")
	r.AddCookie(w.Result().Cookies()[0])
	out := httptest.NewRecorder()
	s.ServeHTTP(out, r)
	return out
}

func signIn(s *Server, remote string, header http.Header, body io.Reader) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/login", body)
	r.RemoteAddr = remote
	for k, v := range header {
		r.Header[k] = v
	}
	r.Header.Set("X-LatchAdmin", "1")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// A sign-in is small, and past the address limit it isn't even read. A right password gives its try back.
func TestSignInBody(t *testing.T) {
	s := testPanel(t)
	big := &countingReader{r: strings.NewReader(`{"Username":"` + strings.Repeat("a", 1<<20) + `"}`)}
	if w := signIn(s, "203.0.113.9:1", nil, big); w.Code != 400 || big.n > 2*maxPublicBody {
		t.Fatalf("big sign-in: %d, %d bytes read", w.Code, big.n)
	}
	for i := 0; i < 15; i++ {
		if w := signIn(s, "203.0.113.10:1", nil, strings.NewReader(`{"Username":"owner","Password":"`+ownerPassword+`"}`)); w.Code != 200 {
			t.Fatalf("sign-in %d: %d %s", i, w.Code, w.Body)
		}
	}
	for i := 0; i < 9; i++ {
		signIn(s, "203.0.113.9:1", nil, strings.NewReader(`{"Username":"owner","Password":"wrong"}`))
	}
	unread := &countingReader{r: strings.NewReader(`{"Username":"owner","Password":"x"}`)}
	if w := signIn(s, "203.0.113.9:1", nil, unread); w.Code != 429 || unread.n != 0 {
		t.Fatalf("past the limit: %d, %d bytes read", w.Code, unread.n)
	}
}

// listen serves the panel for real, with short body times.
func listen(t *testing.T, s *Server) string {
	t.Helper()
	a, b := strangerBodyTime, bodyTime
	strangerBodyTime, bodyTime = 300*time.Millisecond, 600*time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	t.Cleanup(func() { _ = hs.Close(); strangerBodyTime, bodyTime = a, b })
	return ln.Addr().String()
}

func TestBodyDeadline(t *testing.T) {
	s := testPanel(t)
	addr := listen(t, s)
	w := httptest.NewRecorder()
	if err := s.newSession(w, httptest.NewRequest("GET", "/", nil), "u1"); err != nil {
		t.Fatal(err)
	}
	cookie := cookieName + "=" + w.Result().Cookies()[0].Value
	// Requests that announce a body and never send all of it don't keep the connection.
	for _, path := range []string{"POST /api/login", "POST /api/servers", "POST /"} {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		fmt.Fprintf(c, "%s HTTP/1.1\r\nHost: x\r\nX-LatchAdmin: 1\r\nContent-Length: 4000\r\n\r\n{\"Username\":", path)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.Copy(io.Discard, c); err != nil {
			t.Errorf("%s: still open: %v", path, err)
		}
	}
	// An upload may take longer than any of the limits.
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	body := "--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"x.zip\"\r\n\r\nnot a zip\r\n--b--\r\n"
	fmt.Fprintf(c, "POST /api/servers/s1/resources HTTP/1.1\r\nHost: x\r\nX-LatchAdmin: 1\r\nCookie: %s\r\nContent-Type: multipart/form-data; boundary=b\r\nContent-Length: %d\r\n\r\n", cookie, len(body))
	for _, part := range []string{body[:20], body[20:60], body[60:]} {
		time.Sleep(500 * time.Millisecond)
		_, _ = io.WriteString(c, part)
	}
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	res, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(res.Body); !strings.Contains(string(b), "isn't a zip") {
		t.Fatalf("slow upload: %d %s", res.StatusCode, b)
	}
}

// The deadline ends with the body: a request that takes long afterwards isn't cut off, and neither is a live stream.
func TestLongRequestsOutliveBodyDeadline(t *testing.T) {
	s := testPanel(t)
	s.mux.HandleFunc("POST /api/slow", s.api(signedIn, func(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
		var in struct{ A int }
		if err := decode(r, &in); err != nil {
			return err
		}
		select {
		case <-r.Context().Done():
			return fail(500, "gone", "the request was cancelled")
		case <-time.After(1200 * time.Millisecond):
			writeJSON(w, 200, in.A)
			return nil
		}
	}))
	t.Cleanup(s.App.Proc("s1").CloseLog)
	addr := listen(t, s)
	w := httptest.NewRecorder()
	if err := s.newSession(w, httptest.NewRequest("GET", "/", nil), "u1"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	do := func(method, path, body string) *http.Response {
		r, _ := http.NewRequest(method, "http://"+addr+path, strings.NewReader(body))
		r.Header.Set("X-LatchAdmin", "1")
		r.AddCookie(cookie)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := do("POST", "/api/slow", `{"A":7}`)
	if b, _ := io.ReadAll(res.Body); strings.TrimSpace(string(b)) != "7" {
		t.Fatalf("long request: %s", b)
	}
	res.Body.Close()
	res = do("GET", "/api/servers/s1/console", "")
	defer res.Body.Close()
	time.AfterFunc(1200*time.Millisecond, func() { s.App.Proc("s1").Panelf("still here") })
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		if strings.Contains(sc.Text(), "still here") {
			return
		}
	}
	t.Fatalf("the live console ended: %v", sc.Err())
}

// A name nobody can have is refused like any wrong one, but not written down anywhere.
func TestImpossibleUsername(t *testing.T) {
	s := testPanel(t)
	for _, name := range []string{"", "ab", " owner", strings.Repeat("a", 33), strings.Repeat("<", 4000)} {
		if w := signIn(s, "203.0.113.9:1", nil, strings.NewReader(`{"Username":"`+name+`","Password":"x"}`)); w.Code != 401 || !strings.Contains(w.Body.String(), "badLogin") {
			t.Fatalf("%.20q: %d %s", name, w.Code, w.Body)
		}
	}
	if list := s.App.Store.AuditTail(10); len(list) != 0 {
		t.Fatalf("logged: %.200v", list)
	}
	if w := signIn(s, "203.0.113.9:1", nil, strings.NewReader(`{"Username":"nobody","Password":"x"}`)); w.Code != 401 || len(s.App.Store.AuditTail(10)) != 1 {
		t.Fatalf("an ordinary failed sign-in: %d, %d logged", w.Code, len(s.App.Store.AuditTail(10)))
	}
}

// Whoever holds an open session can't use it to guess the account's password.
func TestPasswordChecksAreLimited(t *testing.T) {
	for _, c := range []struct{ method, path, field string }{
		{"POST", "/api/me/password", "Current"},
		{"DELETE", "/api/me/totp", "Password"},
		{"POST", "/api/me/game-link", "Password"},
	} {
		s := testPanel(t)
		// The new password is too short, so a right one changes nothing and can be sent again.
		next := ""
		if c.field == "Current" {
			next = `,"Next":"short"`
		}
		try := func(uid, pw string) int {
			return asUser(t, s, uid, c.method, c.path, `{"`+c.field+`":"`+pw+`"`+next+`}`).Code
		}
		for i := 0; i < 12; i++ {
			if code := try("u1", ownerPassword); code == 429 {
				t.Fatalf("%s: right password %d refused", c.path, i)
			}
		}
		for i := 0; i < 10; i++ {
			if code := try("u1", "wrong"); code != 400 {
				t.Fatalf("%s: wrong password %d: %d", c.path, i, code)
			}
		}
		if code := try("u1", ownerPassword); code != 429 {
			t.Errorf("%s: past the limit: %d", c.path, code)
		}
		if code := try("u2", "wrong"); code != 400 {
			t.Errorf("%s: another user: %d", c.path, code)
		}
	}
}
