package main

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/sysx"
)

// ouiTable is made by deploy/lite/make-oui.py. As a string it stays in the program file, and
// only the pages that a lookup touches take memory.
//
//go:embed oui.bin
var ouiTable string

const ouiRecord = 5

// vendorOf names the maker of a network card. Private addresses have none.
func vendorOf(mac string) string {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 || privateMAC(mac) {
		return ""
	}
	count := int(binary.BigEndian.Uint32([]byte(ouiTable[:4])))
	records, names := ouiTable[4:4+count*ouiRecord], ouiTable[4+count*ouiRecord:]
	want := string(hw[:3])
	i := sort.Search(count, func(i int) bool { return records[i*ouiRecord:i*ouiRecord+3] >= want })
	if i == count || records[i*ouiRecord:i*ouiRecord+3] != want {
		return ""
	}
	for n := int(records[i*ouiRecord+3])<<8 | int(records[i*ouiRecord+4]); n > 0; n-- {
		_, names, _ = strings.Cut(names, "\n")
	}
	name, _, _ := strings.Cut(names, "\n")
	return name
}

// privateMAC tells whether the device made its address up, as phones do for each network.
func privateMAC(mac string) bool {
	hw, err := net.ParseMAC(mac)
	return err == nil && len(hw) == 6 && hw[0]&2 != 0
}

const (
	mdnsPort   = 5353
	askWait    = 2 * time.Second
	askSoon    = time.Minute // the first retry, a phone may have been asleep
	askLater   = 15 * time.Minute
	askAgain   = 24 * time.Hour // for a known name, it can change
	maxAsked   = 512
	maxPerTurn = 32
)

// nameFinder asks devices that are online and gave no name in DHCP what they are called, with
// one mDNS question sent to that device alone. It never looks for devices.
type nameFinder struct {
	port uint16 // changed by tests

	mu    sync.Mutex
	busy  bool
	known map[string]*askedDevice
}

type askedDevice struct {
	name  string
	tries int
	next  time.Time
}

func newNameFinder() *nameFinder {
	return &nameFinder{port: mdnsPort, known: map[string]*askedDevice{}}
}

func (f *nameFinder) names() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]string{}
	for mac, a := range f.known {
		if a.name != "" {
			out[mac] = a.name
		}
	}
	return out
}

// ask starts a round for the devices that are due. It returns at once.
func (f *nameFinder) ask(list []Device) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy {
		return
	}
	now := time.Now()
	due := map[netip.Addr]string{}
	for _, d := range list {
		ip, err := netip.ParseAddr(d.IP)
		if err != nil || !ip.Is4() || !d.Online || d.Alias != "" || d.Name != "" && !d.Announced || len(due) >= maxPerTurn {
			continue
		}
		a := f.known[d.MAC]
		if a == nil {
			if len(f.known) >= maxAsked {
				continue
			}
			a = &askedDevice{}
			f.known[d.MAC] = a
		}
		if now.Before(a.next) {
			continue
		}
		a.tries++
		a.next = now.Add(askLater)
		if a.tries == 1 {
			a.next = now.Add(askSoon)
		}
		due[ip] = d.MAC
	}
	if len(due) > 0 {
		f.busy = true
		go f.round(due)
	}
}

func (f *nameFinder) round(due map[netip.Addr]string) {
	defer func() {
		f.mu.Lock()
		f.busy = false
		f.mu.Unlock()
	}()
	defer sysx.RecoverTask("names")
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return
	}
	defer conn.Close()
	id := uint16(rand.Uint32())
	for ip := range due {
		_, _ = conn.WriteToUDPAddrPort(reverseQuestion(id, ip), netip.AddrPortFrom(ip, f.port))
	}
	_ = conn.SetReadDeadline(time.Now().Add(askWait))
	buf := make([]byte, 1500)
	for len(due) > 0 {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			var timeout net.Error
			if errors.As(err, &timeout) && !timeout.Timeout() {
				continue // one device refused, the others may still answer
			}
			return
		}
		ip := from.Addr().Unmap()
		mac, asked := due[ip]
		if !asked || from.Port() != f.port {
			continue
		}
		name := announcedName(buf[:n], id, ip)
		if name == "" {
			continue
		}
		delete(due, ip)
		f.mu.Lock()
		f.known[mac].name, f.known[mac].next = name, time.Now().Add(askAgain)
		f.mu.Unlock()
	}
}

func reverseName(ip netip.Addr) []string {
	b := ip.As4()
	var out []string
	for i := 3; i >= 0; i-- {
		out = append(out, itoa(b[i]))
	}
	return append(out, "in-addr", "arpa")
}

func itoa(b byte) string {
	if b >= 100 {
		return string([]byte{'0' + b/100, '0' + b/10%10, '0' + b%10})
	}
	if b >= 10 {
		return string([]byte{'0' + b/10, '0' + b%10})
	}
	return string([]byte{'0' + b})
}

const (
	dnsPTR = 12
	dnsIN  = 1
)

func reverseQuestion(id uint16, ip netip.Addr) []byte {
	q := []byte{byte(id >> 8), byte(id), 0, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	for _, label := range reverseName(ip) {
		q = append(append(q, byte(len(label))), label...)
	}
	return append(q, 0, 0, dnsPTR, 0, dnsIN)
}

// readName reads a possibly compressed name at at, and where the text after it starts.
func readName(msg []byte, at int) (labels []string, after int, ok bool) {
	after = -1
	for jumps := 0; jumps < 16 && at < len(msg); {
		n := int(msg[at])
		switch {
		case n == 0:
			if after < 0 {
				after = at + 1
			}
			return labels, after, true
		case n >= 0xc0:
			if at+1 >= len(msg) {
				return nil, 0, false
			}
			if after < 0 {
				after = at + 2
			}
			at = (n&0x3f)<<8 | int(msg[at+1])
			jumps++
		case n < 0x40 && at+1+n <= len(msg) && len(labels) < 32:
			labels = append(labels, string(msg[at+1:at+1+n]))
			at += 1 + n
		default:
			return nil, 0, false
		}
	}
	return nil, 0, false
}

// announcedName takes the name out of an answer to reverseQuestion.
func announcedName(msg []byte, id uint16, ip netip.Addr) string {
	// Some devices answer a direct question with id 0, as for a multicast one.
	if len(msg) < 12 || msg[2]&0x80 == 0 || binary.BigEndian.Uint16(msg) != id && binary.BigEndian.Uint16(msg) != 0 {
		return ""
	}
	at, ok := 12, true
	for range binary.BigEndian.Uint16(msg[4:]) {
		if _, at, ok = readName(msg, at); !ok {
			return ""
		}
		at += 4
	}
	want := strings.Join(reverseName(ip), ".")
	for range binary.BigEndian.Uint16(msg[6:]) {
		var owner []string
		if owner, at, ok = readName(msg, at); !ok || at+10 > len(msg) {
			return ""
		}
		kind, size := binary.BigEndian.Uint16(msg[at:]), int(binary.BigEndian.Uint16(msg[at+8:]))
		at += 10
		if at+size > len(msg) {
			return ""
		}
		if kind == dnsPTR && strings.EqualFold(strings.Join(owner, "."), want) {
			if host, _, ok := readName(msg, at); ok && len(host) > 0 {
				return usableName(host[0])
			}
		}
		at += size
	}
	return ""
}

// usableName drops names that say nothing, such as the "Android" of every Android phone.
func usableName(name string) string {
	name = cleanName(strings.ToValidUTF8(name, ""))
	switch strings.ToLower(name) {
	case "", "android", "localhost", "unknown", "(none)":
		return ""
	}
	if _, err := netip.ParseAddr(strings.ReplaceAll(name, "-", ".")); err == nil || utf8.RuneCountInString(name) > 63 {
		return ""
	}
	return name
}
