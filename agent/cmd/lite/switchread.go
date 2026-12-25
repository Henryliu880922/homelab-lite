package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	snmpPort       = "161"
	portsEvery     = 5 * time.Second
	placesEvery    = 30 * time.Second
	maxLearned     = 1024 // address table entries to read
	ethernetCsmacd = 6
)

var (
	oidType     = parseOID("1.3.6.1.2.1.2.2.1.3")
	oidSpeed    = parseOID("1.3.6.1.2.1.2.2.1.5")
	oidOper     = parseOID("1.3.6.1.2.1.2.2.1.8")
	oidIn32     = parseOID("1.3.6.1.2.1.2.2.1.10")
	oidOut32    = parseOID("1.3.6.1.2.1.2.2.1.16")
	oidIn64     = parseOID("1.3.6.1.2.1.31.1.1.1.6")
	oidOut64    = parseOID("1.3.6.1.2.1.31.1.1.1.10")
	oidMbps     = parseOID("1.3.6.1.2.1.31.1.1.1.15")
	oidBridge   = parseOID("1.3.6.1.2.1.17.1.4.1.2")     // bridge port to interface
	oidLearned  = parseOID("1.3.6.1.2.1.17.4.3.1.2")     // MAC to bridge port
	oidLearnedQ = parseOID("1.3.6.1.2.1.17.7.1.2.2.1.2") // the same by VLAN
	oidEgress   = parseOID("1.3.6.1.2.1.17.7.1.4.3.1.2")
	oidUntagged = parseOID("1.3.6.1.2.1.17.7.1.4.3.1.4")
)

// SwitchPort is one socket as the switch reports it.
type SwitchPort struct {
	N     int      `json:"n"`
	Up    bool     `json:"up"`
	Speed int      `json:"speed"` // Mbps
	RxBps *float64 `json:"rxBps"` // into the switch
	TxBps *float64 `json:"txBps"`
}

// SwitchLive is what the switch itself says. Places entered by hand win over it.
type SwitchLive struct {
	OK       bool           `json:"ok"`
	Error    string         `json:"error,omitempty"`
	Ports    []SwitchPort   `json:"ports"`
	Uplink   int            `json:"uplink"` // socket the router is on, 0 if not known
	Networks map[string]int `json:"networks"`
	Devices  map[string]int `json:"devices"`
	Source   string         `json:"source,omitempty"` // "mac", "vlan" or empty
}

// switchReader asks the switches, and only while somebody looks at the console.
type switchReader struct {
	root string
	cfg  *Config
	port string // UDP port, changed by tests

	mu    sync.Mutex
	polls map[string]*switchPoll
}

type switchPoll struct {
	target    string // address and community it belongs to
	busy      bool
	at        time.Time
	placesAt  time.Time
	counters  map[int]counter
	live      SwitchLive
	hasResult bool
	missing   map[string]bool // columns this switch does not answer
}

func newSwitchReader(root string, cfg *Config) *switchReader {
	return &switchReader{root: root, cfg: cfg, port: snmpPort, polls: map[string]*switchPoll{}}
}

// view returns the last answers and starts the next round when they are old. It never waits.
func (r *switchReader) view(switches map[string]Switch) map[string]SwitchLive {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]SwitchLive{}
	for port := range r.polls {
		if switches[port].Address == "" {
			delete(r.polls, port)
		}
	}
	for port, sw := range switches {
		if sw.Address == "" {
			continue
		}
		target := sw.Address + " " + sw.Community
		p := r.polls[port]
		if p == nil || p.target != target {
			p = &switchPoll{target: target}
			r.polls[port] = p
		}
		if !p.busy && time.Since(p.at) >= portsEvery {
			p.busy = true
			go r.refresh(p, sw)
		}
		if p.hasResult {
			out[port] = p.live
		}
	}
	return out
}

func (r *switchReader) refresh(p *switchPoll, sw Switch) {
	defer sysx.RecoverTask("switch")
	// busy is only ever set by view, so the fields read here have no other writer.
	r.mu.Lock()
	old, counters, placesAt, first, missing := p.live, p.counters, p.placesAt, !p.hasResult, p.missing
	r.mu.Unlock()
	if missing == nil {
		missing = map[string]bool{}
	}
	live, now, placed, err := r.read(sw, missing, old, counters, time.Since(placesAt) >= placesEvery)
	if err != nil {
		if old.OK || first {
			log.Printf("switch %s: %v", sw.Address, err)
		}
		// The cables are most likely still where they were.
		live = SwitchLive{Error: switchProblem(err), Uplink: old.Uplink, Networks: old.Networks, Devices: old.Devices, Source: old.Source}
		missing = nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	p.live, p.counters, p.hasResult, p.busy, p.at, p.missing = live, now, true, false, time.Now(), missing
	if err != nil {
		p.placesAt = time.Time{}
	} else if placed {
		p.placesAt = p.at
	}
}

func switchProblem(err error) string {
	if errors.Is(err, errSNMPSilent) {
		return "交換器沒有回應。請確認 SNMP 已經啟用，位址和讀取字串都正確。"
	}
	return "交換器的回應看不懂。"
}

func (r *switchReader) read(sw Switch, missing map[string]bool, old SwitchLive, before map[int]counter, places bool) (SwitchLive, map[int]counter, bool, error) {
	c, err := dialSNMP(net.JoinHostPort(sw.Address, r.port), sw.Community, 1500*time.Millisecond)
	if err != nil {
		return SwitchLive{}, nil, false, err
	}
	defer c.conn.Close()
	c.missing = missing
	ports, index, counters, err := readPorts(c, sw.Ports)
	if err != nil {
		return SwitchLive{}, nil, false, err
	}
	for i := range ports {
		n := ports[i].N
		ports[i].RxBps, ports[i].TxBps = rate(before[n], counters[n], 30*time.Second)
	}
	live := SwitchLive{OK: true, Ports: ports, Uplink: old.Uplink, Networks: old.Networks, Devices: old.Devices, Source: old.Source}
	if places || !old.OK {
		places = true
		r.readPlaces(c, &live, index)
	}
	return live, counters, places, nil
}

// readPorts returns the sockets in the order of the switch's interface list, and which
// interface number belongs to which socket.
func readPorts(c *snmpClient, limit int) ([]SwitchPort, map[uint32]int, map[int]counter, error) {
	columns := map[string]map[uint32]uint64{}
	for _, col := range []struct {
		name string
		base oid
	}{{"oper", oidOper}, {"type", oidType}, {"mbps", oidMbps}, {"speed", oidSpeed}, {"in", oidIn64}, {"out", oidOut64}, {"in32", oidIn32}, {"out32", oidOut32}} {
		// The narrow counters are only needed where the wide ones are missing.
		if wide, ok := strings.CutSuffix(col.name, "32"); ok && len(columns[wide]) > 0 {
			continue
		}
		if col.name == "speed" && len(columns["mbps"]) > 0 {
			continue
		}
		values := map[uint32]uint64{}
		keep := func(i oid, v snmpValue) {
			if len(i) == 1 {
				values[i[0]] = v.num
			}
		}
		if col.name != "oper" {
			c.optional(col.base, 128, keep)
		} else if err := c.walk(col.base, 128, keep); err != nil {
			return nil, nil, nil, err
		}
		columns[col.name] = values
	}
	var ids []uint32
	for id := range columns["oper"] {
		if kind, ok := columns["type"][id]; !ok || kind == ethernetCsmacd || kind == 117 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil, nil, errors.New("snmp: no ports in the answer")
	}
	slices.Sort(ids)
	ids = ids[:min(len(ids), limit)]
	now := time.Now()
	ports, index, counters := []SwitchPort{}, map[uint32]int{}, map[int]counter{}
	for i, id := range ids {
		p := SwitchPort{N: i + 1, Up: columns["oper"][id] == 1}
		if p.Up {
			p.Speed = int(columns["mbps"][id])
			if p.Speed == 0 {
				p.Speed = int(columns["speed"][id] / 1e6)
			}
		}
		in, okIn := pickCounter(columns, "in", id)
		out, okOut := pickCounter(columns, "out", id)
		counters[p.N] = counter{rx: in, tx: out, at: now, ok: okIn && okOut}
		ports, index[id] = append(ports, p), p.N
	}
	return ports, index, counters, nil
}

func pickCounter(columns map[string]map[uint32]uint64, name string, id uint32) (uint64, bool) {
	if v, ok := columns[name][id]; ok {
		return v, true
	}
	v, ok := columns[name+"32"][id]
	return v, ok
}

// readPlaces finds out what is on which socket: from the addresses the switch has learned,
// or else from its VLANs. A switch may offer neither, then the places stay as entered.
func (r *switchReader) readPlaces(c *snmpClient, live *SwitchLive, index map[uint32]int) {
	live.Uplink, live.Networks, live.Devices, live.Source = 0, map[string]int{}, map[string]int{}, ""
	bridge := map[uint32]int{}
	c.optional(oidBridge, 128, func(i oid, v snmpValue) {
		if n := index[uint32(v.num)]; len(i) == 1 && n > 0 {
			bridge[i[0]] = n
		}
	})
	socket := func(port uint32) int {
		if n, ok := bridge[port]; ok || len(bridge) > 0 {
			return n
		}
		return index[port]
	}
	learned := map[string]int{}
	add := func(i oid, v snmpValue) {
		n := socket(uint32(v.num))
		if len(i) < 6 || n == 0 {
			return
		}
		mac := make(net.HardwareAddr, 6)
		for k, part := range i[len(i)-6:] {
			mac[k] = byte(part)
		}
		learned[normMAC(mac.String())] = n
	}
	for _, base := range []oid{oidLearnedQ, oidLearned} {
		if len(learned) > 0 {
			break
		}
		c.optional(base, maxLearned, add)
	}
	for _, n := range r.cfg.Networks {
		mac := r.address(n.Device)
		if at := learned[mac]; mac != "" && at > 0 {
			live.Uplink = at
		}
	}
	egress, untagged := map[uint32][]byte{}, map[uint32][]byte{}
	for base, into := range map[*oid]map[uint32][]byte{&oidEgress: egress, &oidUntagged: untagged} {
		c.optional(*base, 256, func(i oid, v snmpValue) {
			if len(i) == 1 && v.kind == tagOctets {
				into[i[0]] = v.raw
			}
		})
	}
	member := func(set []byte, port int) bool {
		return (port-1)/8 < len(set) && set[(port-1)/8]&(0x80>>((port-1)%8)) != 0
	}
	trunk := map[int]bool{}
	for vlan, set := range egress {
		for _, p := range live.Ports {
			trunk[p.N] = trunk[p.N] || member(set, p.N) && !member(untagged[vlan], p.N)
		}
	}
	if live.Uplink == 0 {
		var up []int
		for _, p := range live.Ports {
			if p.Up && trunk[p.N] {
				up = append(up, p.N)
			}
		}
		if len(up) == 1 {
			live.Uplink = up[0]
		}
	}
	if len(learned) > 0 {
		live.Source = "mac"
		for mac, n := range learned {
			if n != live.Uplink {
				live.Devices[mac] = n
			}
		}
	}
	for _, n := range r.cfg.Networks {
		vlan := vlanOf(n.Device)
		var at []int
		for _, p := range live.Ports {
			if p.Up && !trunk[p.N] && p.N != live.Uplink && member(untagged[vlan], p.N) {
				at = append(at, p.N)
			}
		}
		// Only a VLAN with a single socket in use says where its devices are.
		if vlan > 0 && len(at) == 1 {
			live.Networks[n.Name] = at[0]
			if live.Source == "" {
				live.Source = "vlan"
			}
		}
	}
}

// address returns the router's own MAC on a network.
func (r *switchReader) address(device string) string {
	raw, _ := os.ReadFile(filepath.Join(r.root, "sys/class/net", device, "address"))
	return normMAC(string(raw))
}

func vlanOf(device string) uint32 {
	_, id, _ := strings.Cut(device, ".")
	n, _ := strconv.ParseUint(id, 10, 12)
	return uint32(n)
}

// switchAddress accepts an address inside the router's own networks and nothing else.
func switchAddress(cfg *Config, raw string) (string, error) {
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", nil
	}
	ip, err := netip.ParseAddr(raw)
	if err != nil || !ip.Is4() || !containsAddr(cfg.lan, ip) {
		return "", errSwitch
	}
	return ip.String(), nil
}

// printSwitches shows on the terminal what each switch answers.
func printSwitches(r *switchReader, switches map[string]Switch) {
	for port, sw := range switches {
		if sw.Address == "" {
			continue
		}
		live, _, _, err := r.read(sw, map[string]bool{}, SwitchLive{}, nil, true)
		if err != nil {
			fmt.Printf("%s 的交換器 %s：%s（%v）\n", port, sw.Address, switchProblem(err), err)
			continue
		}
		fmt.Printf("%s 的交換器 %s：讀到 %d 孔\n", port, sw.Address, len(live.Ports))
		for _, p := range live.Ports {
			fmt.Printf("  第 %d 孔：%s %d Mbps\n", p.N, map[bool]string{true: "有接", false: "沒接"}[p.Up], p.Speed)
		}
		source := map[string]string{"mac": "依學到的 MAC", "vlan": "依 VLAN", "": "交換器沒有提供，請手動填"}[live.Source]
		fmt.Printf("  裝置位置：%s；裝置 %d 台，網段 %v，路由器在第 %d 孔\n", source, len(live.Devices), live.Networks, live.Uplink)
	}
}
