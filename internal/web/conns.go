package web

import (
	"net"
	"sync"
)

// How many connections the panel keeps open at once: per address (IPv6 per /64) and for all addresses together. A
// browser holds six per page (more only over a page left open in many tabs), so this leaves room for everybody behind
// one office address or an undeclared reverse proxy, and still bounds what strangers can make the panel hold.
const (
	maxConnsPerAddress = 256
	maxConns           = 2048
)

// LimitConns closes new connections past those limits. This machine and the trusted proxies are neither limited nor
// counted, so the owner always gets in locally. Call it after TrustProxies.
func LimitConns(ln net.Listener) net.Listener {
	return &limitedListener{Listener: ln, perAddr: maxConnsPerAddress, total: maxConns, open: map[string]int{}}
}

type limitedListener struct {
	net.Listener
	perAddr, total int
	mu             sync.Mutex
	open           map[string]int
	all            int
}

func (l *limitedListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		a, ok := c.RemoteAddr().(*net.TCPAddr)
		if !ok || a.IP.IsLoopback() || isTrusted(a.IP) {
			return c, nil
		}
		key := limitKey(a.IP.String())
		if !l.take(key) {
			_ = c.Close()
			continue
		}
		return &limitedConn{Conn: c, done: sync.OnceFunc(func() { l.release(key) })}, nil
	}
}

func (l *limitedListener) take(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.all >= l.total || l.open[key] >= l.perAddr {
		return false
	}
	l.all++
	l.open[key]++
	return true
}

func (l *limitedListener) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all--
	if l.open[key]--; l.open[key] <= 0 {
		delete(l.open, key)
	}
}

type limitedConn struct {
	net.Conn
	done func()
}

func (c *limitedConn) Close() error {
	defer c.done()
	return c.Conn.Close()
}

// CloseWrite lets the web server end its side first, so a client still sending reads the whole answer.
func (c *limitedConn) CloseWrite() error {
	if t, ok := c.Conn.(*net.TCPConn); ok {
		return t.CloseWrite()
	}
	return nil
}
