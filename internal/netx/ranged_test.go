package netx

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A block that fails a few times (a 503, a connection cut mid-body) is fetched again instead of failing the download.
func TestRangedRetries(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 1000)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var from, to int
		fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to)
		switch calls.Add(1) {
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case 3:
			// Promise the whole range, send half and drop the connection.
			w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[from : from+(to-from)/2])
			hj, _ := w.(http.Hijacker)
			c, _, _ := hj.Hijack()
			c.Close()
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(data[from : to+1])
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	AllowTestHost(u.Host)
	retryWait = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	defer func() { retryWait = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second} }()

	f, err := OpenRanged(context.Background(), func(context.Context) (string, error) { return srv.URL, nil })
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("data differs")
	}
}

// A 404 isn't tried again.
func TestRangedNoRetryOnNotFound(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	AllowTestHost(u.Host)
	if _, err := OpenRanged(context.Background(), func(context.Context) (string, error) { return srv.URL, nil }); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("%v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("%d calls", calls.Load())
	}
}

// GitHub's rate limit answer becomes a plain sentence, and JSON bodies show only their message.
func TestHTTPErrorText(t *testing.T) {
	body := []byte(`{"message":"API rate limit exceeded for 1.2.3.4. (But here's the good news: ...)","documentation_url":"https://docs.github.com"}`)
	req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/repos/x/y/releases/latest", nil)
	res := &http.Response{StatusCode: http.StatusForbidden, Request: req, Header: http.Header{"X-Ratelimit-Remaining": {"0"}}}
	e := &HTTPError{Status: 403, Body: body, RateLimited: gitHubLimited(res, body)}
	if e.Error() != ErrGitHubLimit {
		t.Fatalf("%v", e)
	}
	other, _ := http.NewRequest(http.MethodGet, "https://api.heylatch.app/x", nil)
	res.Request = other
	if gitHubLimited(res, body) {
		t.Fatal("not GitHub")
	}
	if got := (&HTTPError{Status: 404, Body: []byte(`{"message":"Not Found","documentation_url":"x"}`)}).Error(); got != "HTTP 404: Not Found" {
		t.Fatal(got)
	}
	if got := (&HTTPError{Status: 500, Body: []byte("oops\n")}).Error(); got != "HTTP 500: oops" {
		t.Fatal(got)
	}
}
