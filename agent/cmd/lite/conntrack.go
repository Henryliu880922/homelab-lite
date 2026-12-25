package main

import (
	"bufio"
	"bytes"
	"errors"
	"hash/maphash"
	"io"
	"net/netip"
	"strconv"
)

// flowMeter turns the byte counters of the connection table into rates per LAN device.
type flowMeter struct {
	seed  maphash.Seed
	flows map[uint64]flowBytes
	gen   uint32
}

type flowBytes struct {
	up, down uint64
	gen      uint32
}

type clientUsage struct {
	Up, Down uint64 // bytes since the previous scan
	Conns    int
}

const maxFlows = 16384 // a flood must not eat the router's memory

type tuple struct {
	src, dst     []byte
	sport, dport []byte
	bytes        uint64
	hasBytes     bool
}

// parseLine reads both directions of one /proc/net/nf_conntrack line.
func parseLine(line []byte) (proto []byte, orig, reply tuple, ok bool) {
	dir := -1
	n := 0
	for len(line) > 0 {
		var tok []byte
		tok, line, _ = bytes.Cut(line, []byte{' '})
		if len(tok) == 0 {
			continue
		}
		n++
		if n == 3 {
			proto = tok
		}
		key, val, found := bytes.Cut(tok, []byte{'='})
		if !found {
			continue
		}
		if string(key) == "src" {
			dir++
		}
		if dir < 0 || dir > 1 {
			continue
		}
		t := &orig
		if dir == 1 {
			t = &reply
		}
		switch string(key) {
		case "src":
			t.src = val
		case "dst":
			t.dst = val
		case "sport":
			t.sport = val
		case "dport":
			t.dport = val
		case "bytes":
			v, err := strconv.ParseUint(string(val), 10, 64)
			t.bytes, t.hasBytes = v, err == nil
		}
	}
	return proto, orig, reply, dir >= 1 && orig.src != nil && reply.src != nil && orig.dst != nil
}

var errNoAccounting = errors.New("connection byte counters are off")

// scan returns usage per LAN address. Only traffic with the internet counts: a flow between
// two local networks, or with the router itself, is not. The first scan sets the baseline.
func (m *flowMeter) scan(r io.Reader, isLocal func(netip.Addr) bool) (map[netip.Addr]clientUsage, int, error) {
	baseline := m.flows == nil
	if baseline {
		m.flows = make(map[uint64]flowBytes)
		m.seed = maphash.MakeSeed()
	}
	m.gen++
	out := make(map[netip.Addr]clientUsage)
	total, counted := 0, 0
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	var h maphash.Hash
	h.SetSeed(m.seed)
	for sc.Scan() {
		total++
		proto, orig, reply, ok := parseLine(sc.Bytes())
		if !ok {
			continue
		}
		oSrc, e1 := netip.ParseAddr(string(orig.src))
		oDst, e2 := netip.ParseAddr(string(orig.dst))
		rSrc, e3 := netip.ParseAddr(string(reply.src))
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		var client netip.Addr
		var up, down uint64
		switch {
		case isLocal(oSrc) && !isLocal(oDst) && !isLocal(rSrc):
			client, up, down = oSrc, orig.bytes, reply.bytes
		case !isLocal(oSrc) && isLocal(rSrc): // forwarded in from outside
			client, up, down = rSrc, reply.bytes, orig.bytes
		default:
			continue
		}
		if orig.hasBytes {
			counted++
		}
		u := out[client]
		u.Conns++
		h.Reset()
		for _, part := range [][]byte{proto, orig.src, orig.sport, orig.dst, orig.dport} {
			_, _ = h.Write(part)
			_ = h.WriteByte(0)
		}
		key := h.Sum64()
		prev, known := m.flows[key]
		if known || len(m.flows) < maxFlows {
			m.flows[key] = flowBytes{up, down, m.gen}
			if !baseline {
				// A smaller counter means the port pair was used again.
				if up < prev.up || down < prev.down {
					prev = flowBytes{}
				}
				u.Up += up - prev.up
				u.Down += down - prev.down
			}
		}
		out[client] = u
	}
	for k, f := range m.flows {
		if f.gen != m.gen {
			delete(m.flows, k)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	if len(out) > 0 && counted == 0 {
		return out, total, errNoAccounting
	}
	return out, total, nil
}

func (m *flowMeter) reset() { m.flows = nil }
