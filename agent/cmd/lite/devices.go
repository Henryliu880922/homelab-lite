package main

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
)

type Device struct {
	MAC   string `json:"mac"`
	IP    string `json:"ip"`
	Name  string `json:"name"`
	Alias string `json:"alias,omitempty"`
	// Announced marks a name the device gave in answer to a question, not in DHCP.
	Announced bool     `json:"announced,omitempty"`
	Vendor    string   `json:"vendor,omitempty"`     // maker of the network card
	Private   bool     `json:"privateMac,omitempty"` // made-up address, the maker is not known
	Switch    bool     `json:"switch,omitempty"`     // one of the switches in layout.json
	Network   string   `json:"network"`
	Online    bool     `json:"online"`
	Static    bool     `json:"static"`
	WiFi      string   `json:"wifi,omitempty"` // radio interface of the router itself
	Signal    *int     `json:"signal,omitempty"`
	Port      string   `json:"port,omitempty"` // where the bridge last heard the device
	Conns     int      `json:"conns"`
	UpBps     *float64 `json:"upBps"`
	DownBps   *float64 `json:"downBps"`
}

type neighbor struct {
	ip     netip.Addr
	dev    string
	mac    string
	active bool // answered recently
	stale  bool // was here, silent since
}

func normMAC(s string) string {
	hw, err := net.ParseMAC(strings.TrimSpace(s))
	if err != nil || len(hw) != 6 {
		return ""
	}
	return strings.ToUpper(hw.String())
}

// parseNeighbors reads `ip neigh show`, IPv4 and IPv6.
func parseNeighbors(out string) []neighbor {
	var list []neighbor
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		ip, err := netip.ParseAddr(f[0])
		if err != nil {
			continue
		}
		n := neighbor{ip: ip.Unmap()}
		for i := 1; i+1 < len(f); i++ {
			switch f[i] {
			case "dev":
				n.dev = f[i+1]
			case "lladdr":
				n.mac = normMAC(f[i+1])
			}
		}
		switch f[len(f)-1] {
		case "REACHABLE", "DELAY", "PROBE":
			n.active = true
		case "STALE":
			n.stale = true
		}
		if n.mac != "" && (n.active || n.stale) {
			list = append(list, n)
		}
	}
	return list
}

type lease struct {
	mac, name string
	ip        netip.Addr
}

// parseLeases reads /tmp/dhcp.leases. 0 is a lease without an end.
func parseLeases(raw string, now int64) []lease {
	var out []lease
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		exp, err := strconv.ParseInt(f[0], 10, 64)
		ip, err2 := netip.ParseAddr(f[2])
		mac := normMAC(f[1])
		if err != nil || err2 != nil || mac == "" || !ip.Is4() || exp != 0 && exp < now {
			continue
		}
		name := f[3]
		if name == "*" {
			name = ""
		}
		out = append(out, lease{mac, name, ip})
	}
	return out
}

// parseStaticHosts reads the names of fixed leases from /etc/config/dhcp.
func parseStaticHosts(raw string) map[string]string {
	out := map[string]string{}
	inHost, name := false, ""
	var macs []string
	flush := func() {
		if inHost {
			for _, m := range macs {
				out[m] = name
			}
		}
		name, macs = "", nil
	}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if f[0] == "config" {
			flush()
			inHost = strings.Trim(f[1], `'"`) == "host"
			continue
		}
		if !inHost || len(f) < 3 {
			continue
		}
		val := strings.Trim(strings.TrimSpace(strings.SplitN(strings.TrimSpace(line), f[1], 2)[1]), `'"`)
		switch strings.Trim(f[1], `'"`) {
		case "name":
			name = val
		case "mac":
			for _, m := range strings.Fields(val) {
				if m = normMAC(m); m != "" {
					macs = append(macs, m)
				}
			}
		}
	}
	flush()
	return out
}

type station struct {
	iface  string
	signal int
}

type deviceSources struct {
	cfg     *Config
	leases  []lease
	neigh   []neighbor
	static  map[string]string
	aliases map[string]string
	asked   map[string]string // names from nameFinder
	wifi    map[string]station
	ports   map[string]string
	usage   map[netip.Addr]clientUsage
	seconds float64 // between the two scans, 0 when there is no rate yet
}

// buildDevices joins everything by MAC. WAN neighbours (the carrier) are left out.
func buildDevices(s deviceSources) []Device {
	byDev := map[string]string{}
	for _, n := range s.cfg.Networks {
		byDev[n.Device] = n.Name
	}
	networkOf := func(ip netip.Addr) string {
		for i, p := range s.cfg.lan {
			if p.Contains(ip) {
				return s.cfg.Networks[i].Name
			}
		}
		return ""
	}
	index := map[string]int{}
	owners := map[string][]netip.Addr{}
	stale := map[string]bool{}
	list := []Device{}
	get := func(mac string) *Device {
		i, ok := index[mac]
		if !ok {
			i = len(list)
			index[mac] = i
			list = append(list, Device{MAC: mac})
		}
		return &list[i]
	}
	addOwner := func(mac string, ip netip.Addr) {
		for _, have := range owners[mac] {
			if have == ip {
				return
			}
		}
		owners[mac] = append(owners[mac], ip)
	}
	for _, n := range s.neigh {
		network, ok := byDev[n.dev]
		if !ok {
			continue
		}
		d := get(n.mac)
		addOwner(n.mac, n.ip)
		// An answering address wins over a leftover from another network.
		if n.ip.Is4() && (d.IP == "" || n.active && !d.Online) {
			d.IP, d.Network = n.ip.String(), network
		}
		if d.Network == "" {
			d.Network = network
		}
		if n.active {
			d.Online = true
		}
		stale[n.mac] = stale[n.mac] || n.stale
	}
	for _, l := range s.leases {
		d := get(l.mac)
		d.Name = l.name
		if d.IP == "" {
			d.IP = l.ip.String()
		}
		if network := networkOf(l.ip); d.Network == "" {
			d.Network = network
		}
		addOwner(l.mac, l.ip)
	}
	for i := range list {
		d := &list[i]
		if name, ok := s.static[d.MAC]; ok {
			d.Static = true
			if name != "" {
				d.Name = name
			}
		}
		if name := s.asked[d.MAC]; d.Name == "" && name != "" {
			d.Name, d.Announced = name, true
		}
		d.Vendor, d.Private = vendorOf(d.MAC), privateMAC(d.MAC)
		d.Alias = s.aliases[d.MAC]
		d.Port = s.ports[d.MAC]
		if st, ok := s.wifi[d.MAC]; ok {
			d.WiFi, d.Online = st.iface, true
			if st.signal < 0 {
				v := st.signal
				d.Signal = &v
			}
		}
		var up, down uint64
		for _, ip := range owners[d.MAC] {
			u := s.usage[ip]
			up, down, d.Conns = up+u.Up, down+u.Down, d.Conns+u.Conns
		}
		if stale[d.MAC] && d.Conns > 0 {
			d.Online = true
		}
		if s.usage != nil && s.seconds > 0 && d.Online {
			u, dn := float64(up)*8/s.seconds, float64(down)*8/s.seconds
			d.UpBps, d.DownBps = &u, &dn
		}
	}
	return list
}
