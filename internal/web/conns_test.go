package web

import (
	"net"
	"testing"
	"time"
)

// fakeListener hands out connections that seem to come from any address.
type fakeListener struct{ conns chan net.Conn }

func (l *fakeListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l *fakeListener) Close() error   { return nil }
func (l *fakeListener) Addr() net.Addr { return &net.TCPAddr{} }

type fakeConn struct {
	net.Conn
	from   string
	closed bool
}

func (c *fakeConn) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.ParseIP(c.from), Port: 1} }
func (c *fakeConn) Close() error         { c.closed = true; return nil }

func TestLimitConns(t *testing.T) {
	if err := TrustProxies("10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = TrustProxies("") }()
	fl := &fakeListener{conns: make(chan net.Conn, 1)}
	l := LimitConns(fl).(*limitedListener)
	l.perAddr, l.total = 2, 3
	// accept reports the connection the server gets, or nil when it was turned away.
	accept := func(from string) net.Conn {
		c := &fakeConn{from: from}
		fl.conns <- c
		next := make(chan net.Conn, 1)
		go func() { got, _ := l.Accept(); next <- got }()
		select {
		case got := <-next:
			return got
		case <-time.After(100 * time.Millisecond):
			if !c.closed {
				t.Errorf("%s: turned away but left open", from)
			}
			fl.conns <- &fakeConn{from: "127.0.0.1"} // ends the waiting Accept
			<-next
			return nil
		}
	}
	first := accept("203.0.113.1")
	if first == nil || accept("203.0.113.1") == nil || accept("203.0.113.1") != nil {
		t.Fatal("the limit per address doesn't hold")
	}
	if accept("2001:db8::1") == nil || accept("198.51.100.1") != nil {
		t.Fatal("the limit for all addresses doesn't hold")
	}
	for i := 0; i < 5; i++ {
		if accept("127.0.0.1") == nil || accept("10.0.0.2") == nil {
			t.Fatal("this machine or a trusted proxy was limited")
		}
	}
	_ = first.Close()
	_ = first.Close() // counted once
	if accept("203.0.113.1") == nil || accept("198.51.100.1") != nil {
		t.Fatal("a closed connection didn't give its place back exactly once")
	}
}
