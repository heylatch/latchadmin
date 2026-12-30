package web

import (
	"net/http/httptest"
	"testing"
)

func TestForwardedHeaders(t *testing.T) {
	if err := TrustProxies("10.0.0.0/24, 127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = TrustProxies("") }()
	for _, c := range []struct {
		name, peer string
		xff, proto []string
		ip         string
		local      bool
		https      bool
	}{
		{"direct", "203.0.113.9:1", nil, nil, "203.0.113.9", false, false},
		{"headers of a stranger", "203.0.113.9:1", []string{"127.0.0.1"}, []string{"https"}, "203.0.113.9", false, false},
		{"this machine", "127.0.0.1:1", nil, nil, "127.0.0.1", true, false},
		{"this machine, IPv6", "[::1]:1", nil, nil, "::1", true, false},
		{"one line", "10.0.0.2:1", []string{"127.0.0.7, 198.51.100.7"}, []string{"https"}, "198.51.100.7", false, true},
		{"the proxy's own line", "10.0.0.2:1", []string{"127.0.0.7", "198.51.100.7"}, []string{"https", "http"}, "198.51.100.7", false, false},
		{"two trusted proxies", "10.0.0.2:1", []string{"1.1.1.1, 198.51.100.7, 10.0.0.3"}, []string{"http", "https"}, "198.51.100.7", false, true},
		{"a loopback address passed on", "10.0.0.2:1", []string{"127.0.0.7"}, nil, "127.0.0.7", false, false},
		{"loopback through the local proxy", "127.0.0.1:1", []string{"127.0.0.1"}, nil, "127.0.0.1", false, false},
		{"not an address", "10.0.0.2:1", []string{"198.51.100.7, unknown"}, nil, "10.0.0.2", false, false},
		{"no header", "10.0.0.2:1", nil, nil, "10.0.0.2", false, false},
		{"link-local", "[fe80::1%eth0]:1234", nil, nil, "fe80::1", false, false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		r.Header["X-Forwarded-For"], r.Header["X-Forwarded-Proto"] = c.xff, c.proto
		if ip, local, https := clientIP(r), isLocal(r), isHTTPS(r); ip != c.ip || local != c.local || https != c.https {
			t.Errorf("%s: got %s local=%v https=%v, want %s %v %v", c.name, ip, local, https, c.ip, c.local, c.https)
		}
	}
}
