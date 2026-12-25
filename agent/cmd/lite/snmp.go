package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A small SNMP v2c client. It can only read: there is no code for a set request.

type oid []uint32

func parseOID(s string) oid {
	var out oid
	for _, part := range strings.Split(s, ".") {
		n, _ := strconv.ParseUint(part, 10, 32)
		out = append(out, uint32(n))
	}
	return out
}

// suffix returns the part of o below base.
func (o oid) suffix(base oid) (oid, bool) {
	if len(o) <= len(base) || !slices.Equal(o[:len(base)], base) {
		return nil, false
	}
	return o[len(base):], true
}

// snmpValue holds a number or the bytes of a string. Kind is the tag of the reply.
type snmpValue struct {
	kind byte
	num  uint64
	raw  []byte
}

type varbind struct {
	name  oid
	value snmpValue
}

const (
	tagInt      = 0x02
	tagOctets   = 0x04
	tagNull     = 0x05
	tagOID      = 0x06
	tagSequence = 0x30
	tagCounter  = 0x41
	tagGauge    = 0x42
	tagTicks    = 0x43
	tagCount64  = 0x46
	tagGetNext  = 0xa1
	tagResponse = 0xa2
	tagEnd      = 0x82
)

var (
	errSNMPReply  = errors.New("snmp: malformed reply")
	errSNMPSilent = errors.New("snmp: no answer")
)

func tlv(tag byte, body []byte) []byte {
	n := len(body)
	switch {
	case n < 0x80:
		return append([]byte{tag, byte(n)}, body...)
	case n < 0x100:
		return append([]byte{tag, 0x81, byte(n)}, body...)
	}
	return append([]byte{tag, 0x82, byte(n >> 8), byte(n)}, body...)
}

func encodeInt(n uint32) []byte {
	b := []byte{0, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	for len(b) > 1 && b[0] == 0 && b[1] < 0x80 {
		b = b[1:]
	}
	return tlv(tagInt, b)
}

func encodeOID(o oid) []byte {
	b := []byte{byte(o[0]*40 + o[1])}
	for _, n := range o[2:] {
		part := []byte{byte(n & 0x7f)}
		for n >>= 7; n > 0; n >>= 7 {
			part = append([]byte{byte(n&0x7f) | 0x80}, part...)
		}
		b = append(b, part...)
	}
	return tlv(tagOID, b)
}

func encodeSNMP(community string, pdu byte, id uint32, vars []varbind) []byte {
	var list []byte
	for _, v := range vars {
		value := v.value.raw
		if value == nil {
			value = []byte{}
		}
		kind := v.value.kind
		if kind == 0 {
			kind = tagNull
		}
		list = append(list, tlv(tagSequence, append(encodeOID(v.name), tlv(kind, value)...))...)
	}
	body := slices.Concat(encodeInt(id), encodeInt(0), encodeInt(0), tlv(tagSequence, list))
	return tlv(tagSequence, slices.Concat(encodeInt(1), tlv(tagOctets, []byte(community)), tlv(pdu, body)))
}

// next cuts one element off b.
func next(b []byte) (tag byte, body, rest []byte, err error) {
	if len(b) < 2 {
		return 0, nil, nil, errSNMPReply
	}
	tag, n, at := b[0], int(b[1]), 2
	if n >= 0x80 {
		size := n & 0x7f
		if size == 0 || size > 2 || len(b) < 2+size {
			return 0, nil, nil, errSNMPReply
		}
		n = 0
		for _, c := range b[2 : 2+size] {
			n = n<<8 | int(c)
		}
		at += size
	}
	if len(b) < at+n {
		return 0, nil, nil, errSNMPReply
	}
	return tag, b[at : at+n], b[at+n:], nil
}

func expect(b []byte, want byte) (body, rest []byte, err error) {
	tag, body, rest, err := next(b)
	if err == nil && tag != want {
		err = errSNMPReply
	}
	return body, rest, err
}

func number(b []byte) uint64 {
	var n uint64
	for _, c := range b {
		n = n<<8 | uint64(c)
	}
	return n
}

func decodeOID(b []byte) (oid, error) {
	if len(b) == 0 || b[len(b)-1]&0x80 != 0 {
		return nil, errSNMPReply
	}
	first := uint32(b[0])
	top := min(first/40, 2)
	out := oid{top, first - top*40}
	var n uint32
	for _, c := range b[1:] {
		n = n<<7 | uint32(c&0x7f)
		if c&0x80 == 0 {
			out, n = append(out, n), 0
		}
	}
	return out, nil
}

// decodeSNMP returns the request id, the error status and the values of a message.
func decodeSNMP(b []byte, pdu byte) (id uint32, status uint64, vars []varbind, err error) {
	fail := func(e error) (uint32, uint64, []varbind, error) { return 0, 0, nil, e }
	msg, _, err := expect(b, tagSequence)
	if err != nil {
		return fail(err)
	}
	if _, msg, err = expect(msg, tagInt); err != nil {
		return fail(err)
	}
	if _, msg, err = expect(msg, tagOctets); err != nil {
		return fail(err)
	}
	if msg, _, err = expect(msg, pdu); err != nil {
		return fail(err)
	}
	head := [3]uint64{}
	for i := range head {
		var part []byte
		if part, msg, err = expect(msg, tagInt); err != nil {
			return fail(err)
		}
		head[i] = number(part)
	}
	list, _, err := expect(msg, tagSequence)
	if err != nil {
		return fail(err)
	}
	for len(list) > 0 {
		var item, name, value []byte
		var kind byte
		if item, list, err = expect(list, tagSequence); err != nil {
			return fail(err)
		}
		if name, item, err = expect(item, tagOID); err != nil {
			return fail(err)
		}
		if kind, value, _, err = next(item); err != nil {
			return fail(err)
		}
		v := varbind{value: snmpValue{kind: kind, raw: slices.Clone(value)}}
		if v.name, err = decodeOID(name); err != nil {
			return fail(err)
		}
		switch kind {
		case tagInt, tagCounter, tagGauge, tagTicks, tagCount64:
			v.value.num = number(value)
		}
		vars = append(vars, v)
	}
	return uint32(head[0]), head[1], vars, nil
}

type snmpClient struct {
	conn      net.Conn
	community string
	timeout   time.Duration
	missing   map[string]bool
}

func dialSNMP(addr, community string, timeout time.Duration) (*snmpClient, error) {
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		return nil, err
	}
	return &snmpClient{conn: conn, community: community, timeout: timeout}, nil
}

func (c *snmpClient) getNext(names []oid) ([]varbind, error) {
	vars := make([]varbind, len(names))
	for i, n := range names {
		vars[i].name = n
	}
	id := rand.Uint32() >> 1
	packet := encodeSNMP(c.community, tagGetNext, id, vars)
	buf := make([]byte, 4096)
	for range 2 {
		if _, err := c.conn.Write(packet); err != nil {
			return nil, err
		}
		deadline := time.Now().Add(c.timeout)
		_ = c.conn.SetReadDeadline(deadline)
		for {
			n, err := c.conn.Read(buf)
			if err != nil {
				var timeout net.Error
				if errors.As(err, &timeout) && timeout.Timeout() {
					break
				}
				return nil, fmt.Errorf("%w: %w", errSNMPSilent, err)
			}
			got, status, reply, err := decodeSNMP(buf[:n], tagResponse)
			if err != nil {
				return nil, err
			}
			if got != id {
				continue // a late answer to an earlier try
			}
			if status != 0 {
				return nil, fmt.Errorf("snmp: error status %d", status)
			}
			if len(reply) != len(names) {
				return nil, errSNMPReply
			}
			return reply, nil
		}
	}
	return nil, errSNMPSilent
}

// walk reads one column. A column the device does not have comes back empty.
func (c *snmpClient) walk(base oid, limit int, each func(index oid, v snmpValue)) error {
	at := base
	for range limit {
		reply, err := c.getNext([]oid{at})
		if err != nil {
			return err
		}
		index, ok := reply[0].name.suffix(base)
		if !ok || reply[0].value.kind >= 0x80 || slices.Compare(reply[0].name, at) <= 0 {
			return nil
		}
		each(index, reply[0].value)
		at = reply[0].name
	}
	return nil
}

// optional is walk for a column that small switches may leave unanswered. One that stays
// silent is not asked again, or every round would wait for it.
func (c *snmpClient) optional(base oid, limit int, each func(index oid, v snmpValue)) {
	key := fmt.Sprint(base)
	if c.missing[key] {
		return
	}
	if err := c.walk(base, limit, each); err != nil {
		c.missing[key] = true
	}
}
