package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dialFrom connects to l from a loopback address of choice and tells whether it was let in.
func dialFrom(t *testing.T, l net.Listener, from string) (net.Conn, bool) {
	t.Helper()
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)}}
	c, err := d.Dial("tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _ := c.Read(make([]byte, 1))
	return c, n == 1
}

func TestGate(t *testing.T) {
	inner, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Listen: "127.0.0.1:4180", PingHost: "192.0.2.1", ConsoleSubnets: []string{"127.0.0.0/24"}}
	if err := cfg.prepare(); err != nil {
		t.Fatal(err)
	}
	g := newGate(inner, cfg)
	t.Cleanup(func() { g.Close() })
	go func() {
		for {
			c, err := g.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("x"))
			go func() { // closes when the peer does
				_, _ = c.Read(make([]byte, 1))
				_ = c.Close()
				_ = c.Close()
			}()
		}
	}()
	for range 2 * maxConns {
		if _, ok := dialFrom(t, g, "127.0.1.1"); ok {
			t.Fatal("a peer outside the console networks was let in")
		}
	}
	var held []net.Conn
	for range maxConnsPerIP {
		c, ok := dialFrom(t, g, "127.0.0.2")
		if !ok {
			t.Fatal("an allowed peer was refused")
		}
		held = append(held, c)
	}
	if _, ok := dialFrom(t, g, "127.0.0.2"); ok {
		t.Error("one address got more than its share")
	}
	if _, ok := dialFrom(t, g, "127.0.0.3"); !ok {
		t.Error("one address kept the others out")
	}
	held[0].Close()
	time.Sleep(50 * time.Millisecond)
	if _, ok := dialFrom(t, g, "127.0.0.2"); !ok {
		t.Error("a closed connection did not give its place back")
	}
}

func TestInitPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := initPassword(strings.NewReader("short\n"), path); err == nil {
		t.Error("a short password was accepted")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a refused password was stored")
	}
	if err := initPassword(bytes.NewBufferString("long enough\n"), path); err != nil {
		t.Error(err)
	}
}
