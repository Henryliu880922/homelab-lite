package main

import (
	"net"
	"net/netip"
	"sync"
)

const (
	maxConns      = 32 // each one costs memory
	maxConnsPerIP = 10 // a browser opens six
)

// gate lets in connections from the console networks only. The others are closed before the
// TLS handshake, so they cannot use up the places or the processor.
type gate struct {
	net.Listener
	cfg   *Config
	slots chan struct{}

	mu   sync.Mutex
	open map[netip.Addr]int
}

func newGate(l net.Listener, cfg *Config) *gate {
	return &gate{Listener: l, cfg: cfg, slots: make(chan struct{}, maxConns), open: map[netip.Addr]int{}}
}

func (g *gate) Accept() (net.Conn, error) {
	for {
		c, err := g.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if done := g.admit(c); done != nil {
			return &gatedConn{Conn: c, done: done}, nil
		}
		_ = c.Close()
	}
}

// admit returns what gives the place back, or nil when there is none for this peer.
func (g *gate) admit(c net.Conn) func() {
	peer, err := netip.ParseAddrPort(c.RemoteAddr().String())
	if err != nil {
		return nil
	}
	ip := peer.Addr().Unmap()
	if !containsAddr(g.cfg.console, ip) {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open[ip] >= maxConnsPerIP {
		return nil
	}
	select {
	case g.slots <- struct{}{}:
	default:
		return nil
	}
	g.open[ip]++
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.open[ip]--; g.open[ip] <= 0 {
			delete(g.open, ip)
		}
		<-g.slots
	}
}

type gatedConn struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *gatedConn) Close() error {
	c.once.Do(c.done)
	return c.Conn.Close()
}
