package main

import (
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeSwitch answers GETNEXT from a table, like the agent of a small switch.
func fakeSwitch(t *testing.T, community string, table map[string]snmpValue) string {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	var rows []varbind
	for name, v := range table {
		rows = append(rows, varbind{parseOID(name), v})
	}
	slices.SortFunc(rows, func(a, b varbind) int { return slices.Compare(a.name, b.name) })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			id, _, asked, err := decodeSNMP(buf[:n], tagGetNext)
			if err != nil || !strings.Contains(string(buf[:n]), community) {
				continue
			}
			for i, q := range asked {
				asked[i].value = snmpValue{kind: tagEnd}
				for _, row := range rows {
					if slices.Compare(row.name, q.name) > 0 {
						asked[i] = row
						break
					}
				}
			}
			_, _ = conn.WriteTo(encodeSNMP(community, tagResponse, id, asked), peer)
		}
	}()
	_, port, _ := net.SplitHostPort(conn.LocalAddr().String())
	return port
}

func num(kind byte, n uint64) snmpValue {
	b := []byte{byte(n >> 56), byte(n >> 48), byte(n >> 40), byte(n >> 32), byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	return snmpValue{kind: kind, raw: b}
}

// Socket 1 and 2 carry one VLAN each, 5 is the cable to the router, 3 and 4 are empty.
func fivePorts() map[string]snmpValue {
	table := map[string]snmpValue{}
	for i, up := range []bool{true, true, false, false, true} {
		id := string(rune('1' + i))
		state := uint64(2)
		if up {
			state = 1
		}
		table["1.3.6.1.2.1.2.2.1.3."+id] = num(tagInt, 6)
		table["1.3.6.1.2.1.2.2.1.8."+id] = num(tagInt, state)
		table["1.3.6.1.2.1.31.1.1.1.6."+id] = num(tagCount64, 5<<32)
		table["1.3.6.1.2.1.31.1.1.1.10."+id] = num(tagCount64, 1000)
		table["1.3.6.1.2.1.31.1.1.1.15."+id] = num(tagGauge, 1000)
	}
	table["1.3.6.1.2.1.2.2.1.3.99"] = num(tagInt, 24) // loopback
	table["1.3.6.1.2.1.2.2.1.8.99"] = num(tagInt, 1)
	return table
}

func switchFixture(t *testing.T, table map[string]snmpValue) (*switchReader, Switch) {
	root := t.TempDir()
	write(t, root, "sys/class/net/br-lan.30/address", "02:00:00:00:00:fe\n")
	cfg := &Config{Networks: []Network{{Name: "lan", Device: "br-lan.1"}, {Name: "Office", Device: "br-lan.20"}, {Name: "Guest", Device: "br-lan.30"}}}
	r := newSwitchReader(root, cfg)
	r.port = fakeSwitch(t, "watcher", table)
	return r, Switch{Ports: 5, Address: "127.0.0.1", Community: "watcher"}
}

func TestSwitchPlacesFromVLANs(t *testing.T) {
	table := fivePorts()
	set := func(vlan string, egress, untagged byte) {
		table["1.3.6.1.2.1.17.7.1.4.3.1.2."+vlan] = snmpValue{kind: tagOctets, raw: []byte{egress}}
		table["1.3.6.1.2.1.17.7.1.4.3.1.4."+vlan] = snmpValue{kind: tagOctets, raw: []byte{untagged}}
	}
	set("1", 0b00011000, 0b00010000)
	set("20", 0b01101000, 0b01100000)
	set("30", 0b10001000, 0b10000000)
	r, sw := switchFixture(t, table)
	live, _, _, err := r.read(sw, map[string]bool{}, SwitchLive{}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(live.Ports) != 5 || !live.Ports[0].Up || live.Ports[2].Up || live.Ports[2].Speed != 0 || live.Ports[4].Speed != 1000 {
		t.Errorf("ports %+v", live.Ports)
	}
	if live.Source != "vlan" || live.Uplink != 5 || len(live.Networks) != 2 || live.Networks["Guest"] != 1 || live.Networks["Office"] != 2 {
		t.Errorf("places %+v", live)
	}
}

func TestSwitchPlacesFromAddresses(t *testing.T) {
	table := fivePorts()
	table["1.3.6.1.2.1.17.7.1.2.2.1.2.30.2.0.0.0.0.10"] = num(tagInt, 1)
	table["1.3.6.1.2.1.17.7.1.2.2.1.2.30.2.0.0.0.0.254"] = num(tagInt, 5) // the router
	table["1.3.6.1.2.1.17.7.1.2.2.1.2.30.2.0.0.0.0.200"] = num(tagInt, 5) // beyond the router
	r, sw := switchFixture(t, table)
	live, _, _, err := r.read(sw, map[string]bool{}, SwitchLive{}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if live.Source != "mac" || live.Uplink != 5 || len(live.Devices) != 1 || live.Devices["02:00:00:00:00:0A"] != 1 {
		t.Errorf("%+v", live)
	}
}

func TestSwitchViewRatesAndSilence(t *testing.T) {
	r, sw := switchFixture(t, fivePorts())
	wait := func(list map[string]Switch) SwitchLive {
		for range 400 {
			if got, ok := r.view(list)["lan1"]; ok {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no result")
		return SwitchLive{}
	}
	list := map[string]Switch{"lan1": sw}
	if got := wait(list); !got.OK || got.Ports[0].RxBps != nil {
		t.Errorf("first round %+v", got)
	}
	r.mu.Lock()
	p := r.polls["lan1"]
	p.at = time.Time{}
	p.counters[1] = counter{rx: 5<<32 - 1000, tx: 0, at: time.Now().Add(-time.Second), ok: true}
	r.mu.Unlock()
	for range 200 {
		if got := wait(list); got.Ports[0].RxBps != nil {
			if *got.Ports[0].RxBps < 4000 || *got.Ports[0].RxBps > 8100 {
				t.Errorf("rate %v", *got.Ports[0].RxBps)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	sw.Community = "wrong"
	if got := wait(map[string]Switch{"lan1": sw}); got.OK || got.Error == "" {
		t.Errorf("wrong community %+v", got)
	}
	if len(r.view(nil)) != 0 || len(r.polls) != 0 {
		t.Error("a removed switch is still asked")
	}
}

func TestSNMPSurvivesGarbage(t *testing.T) {
	good := encodeSNMP("x", tagResponse, 7, []varbind{{parseOID("1.3.6.1.2.1.2.2.1.8.1"), num(tagInt, 1)}})
	for cut := range good {
		if _, _, _, err := decodeSNMP(good[:cut], tagResponse); err == nil {
			t.Errorf("cut at %d was accepted", cut)
		}
		for _, b := range []byte{0, 0x7f, 0x80, 0x84, 0xff} {
			bad := slices.Clone(good)
			bad[cut] = b
			_, _, _, _ = decodeSNMP(bad, tagResponse)
		}
	}
}

func TestCommunityStaysOnTheRouter(t *testing.T) {
	_, s := newTestServer(t)
	s.cfg.Ports = []string{"lan1"}
	s.cfg.Networks = []Network{{Name: "Guest", Device: "br-lan.30", Subnet: "192.168.10.0/24"}}
	if err := s.cfg.prepare(); err != nil {
		t.Fatal(err)
	}
	post := func(body string) int {
		w := httptest.NewRecorder()
		s.handleSwitch(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return w.Code
	}
	for body, want := range map[string]int{
		`{"port":"lan1","switch":{"ports":5,"address":"192.168.10.2"}}`:                         400, // no community
		`{"port":"lan1","switch":{"ports":5,"address":"203.0.113.9","community":"watcher"}}`:    400, // outside
		`{"port":"lan1","switch":{"ports":5,"address":"192.168.10.2","community":"two words"}}`: 400,
	} {
		if got := post(body); got != want {
			t.Errorf("%s: %d", body, got)
		}
	}
	if got := post(`{"port":"lan1","switch":{"ports":5,"address":"192.168.10.2","community":"watcher"}}`); got != 200 {
		t.Fatal(got)
	}
	if got := post(`{"port":"lan1","switch":{"name":"new","ports":5,"address":"192.168.10.2"}}`); got != 200 {
		t.Fatal(got)
	}
	if got := s.layout.all()["lan1"]; got.Community != "watcher" || got.Name != "new" {
		t.Errorf("%+v", got)
	}
	if got := s.layout.public()["lan1"]; got.Community != "" || got.Address == "" {
		t.Errorf("shown to the page: %+v", got)
	}
}
