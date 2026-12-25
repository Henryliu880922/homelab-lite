package main

import (
	"net"
	"net/netip"
	"testing"
	"time"
)

func TestVendor(t *testing.T) {
	// Only the maker's public prefix matters, so no address of a real device is written here.
	const rest = ":00:00:01"
	for prefix, want := range map[string]string{"1C:61:B4": "TP-Link", "C0:2E:5F": "Zyxel", "00:00:00": "XEROX", "02:00:00": "", "junk": ""} {
		if got := vendorOf(prefix + rest); got != want {
			t.Errorf("%s: %q", prefix, got)
		}
	}
	if !privateMAC("02:00:00"+rest) || privateMAC("1C:61:B4"+rest) {
		t.Error("private addresses")
	}
}

// answer is a reply that points back into the question for the owner name.
func answer(question []byte, host string) []byte {
	msg := append([]byte{}, question...)
	msg[2], msg[7] = 0x84, 1
	msg = append(msg, 0xc0, 12, 0, dnsPTR, 0x80, dnsIN, 0, 0, 0, 120, 0, byte(len(host)+8), byte(len(host)))
	msg = append(msg, host...)
	return append(msg, 5, 'l', 'o', 'c', 'a', 'l', 0)
}

func TestDevicesAreAskedForTheirName(t *testing.T) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	questions := make(chan struct{}, 9)
	go func() {
		buf := make([]byte, 1500)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			questions <- struct{}{}
			_, _ = conn.WriteTo([]byte("junk"), peer)
			_, _ = conn.WriteTo(answer(buf[:n], "Living-Room"), peer)
		}
	}()
	f := newNameFinder()
	f.port = uint16(conn.LocalAddr().(*net.UDPAddr).Port)
	list := []Device{
		{MAC: "02:00:00:00:00:01", IP: "127.0.0.1", Online: true},
		{MAC: "02:00:00:00:00:02", IP: "127.0.0.1", Online: true, Name: "from DHCP"},
		{MAC: "02:00:00:00:00:03", IP: "127.0.0.1", Online: true, Alias: "mine"},
		{MAC: "02:00:00:00:00:04", IP: "127.0.0.1"},
	}
	f.ask(list)
	for range 300 {
		if len(f.names()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := f.names(); len(got) != 1 || got["02:00:00:00:00:01"] != "Living-Room" {
		t.Errorf("%v", got)
	}
	time.Sleep(20 * time.Millisecond)
	f.ask(list)
	time.Sleep(50 * time.Millisecond)
	if len(questions) != 1 {
		t.Errorf("%d questions", len(questions))
	}
}

func TestAnnouncedNameSurvivesGarbage(t *testing.T) {
	ip := netip.MustParseAddr("192.0.2.7")
	good := answer(reverseQuestion(9, ip), "Desk")
	if got := announcedName(good, 9, ip); got != "Desk" {
		t.Fatalf("%q", got)
	}
	if announcedName(good, 8, ip) != "" || announcedName(good, 9, netip.MustParseAddr("192.0.2.8")) != "" {
		t.Error("an answer to another question was taken")
	}
	for cut := range good {
		if got := announcedName(good[:cut], 9, ip); got != "" {
			t.Errorf("cut at %d: %q", cut, got)
		}
		for _, b := range []byte{0, 1, 0x3f, 0xc0, 0xff} {
			bad := append([]byte{}, good...)
			bad[cut] = b
			_ = announcedName(bad, 9, ip)
		}
	}
	for _, name := range []string{"Android", "192-0-2-7", "\x00"} {
		if usableName(name) != "" {
			t.Errorf("%q kept", name)
		}
	}
}

func TestSwitchIsMarked(t *testing.T) {
	list := []Device{{IP: "192.0.2.5"}, {IP: "192.0.2.6"}}
	got := markSwitches(list, map[string]Switch{"lan1": {Name: "Desk", Address: "192.0.2.5"}, "lan2": {}})
	if !got[0].Switch || got[0].Name != "Desk" || got[1].Switch || list[0].Switch {
		t.Errorf("%+v %+v", got, list)
	}
}
