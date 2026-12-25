package main

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Config is lite.json. `homelab-lite --detect` writes a first version from the running router.
type Config struct {
	HostName string `json:"hostName"`
	// Listen is the HTTPS address. It must be a LAN address of the router, never a wildcard.
	Listen string `json:"listen"`
	// ConsoleSubnets are the only networks that may open the console.
	ConsoleSubnets []string  `json:"consoleSubnets"`
	Networks       []Network `json:"networks"`
	WANs           []WAN     `json:"wans"`
	Ports          []string  `json:"ports"`
	PingHost       string    `json:"pingHost"`
	Services       []string  `json:"services"`

	console []netip.Prefix
	lan     []netip.Prefix
}

type Network struct {
	Name   string `json:"name"`
	Device string `json:"device"`
	Subnet string `json:"subnet"`
}

type WAN struct {
	Name   string `json:"name"`
	Device string `json:"device"`
}

var ifaceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,30}$`)

func (c *Config) prepare() error {
	addr, err := netip.ParseAddrPort(c.Listen)
	if err != nil {
		return fmt.Errorf("listen %q: %w", c.Listen, err)
	}
	if ip := addr.Addr(); !ip.IsPrivate() && !ip.IsLoopback() {
		return fmt.Errorf("listen %q must be a private LAN address", c.Listen)
	}
	if ip, err := netip.ParseAddr(c.PingHost); err != nil || !ip.Is4() {
		return fmt.Errorf("pingHost %q must be an IPv4 address", c.PingHost)
	}
	c.console, c.lan = nil, nil
	for _, s := range c.ConsoleSubnets {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return fmt.Errorf("consoleSubnets: %w", err)
		}
		if !p.Addr().IsPrivate() && !p.Addr().IsLoopback() {
			return fmt.Errorf("consoleSubnets %s is not a private network", s)
		}
		c.console = append(c.console, p.Masked())
	}
	if len(c.console) == 0 {
		return fmt.Errorf("consoleSubnets is empty")
	}
	for _, n := range c.Networks {
		p, err := netip.ParsePrefix(n.Subnet)
		if err != nil {
			return fmt.Errorf("network %s: %w", n.Name, err)
		}
		c.lan = append(c.lan, p.Masked())
	}
	names := append([]string(nil), c.Ports...)
	for _, n := range c.Networks {
		names = append(names, n.Device)
	}
	for _, w := range c.WANs {
		names = append(names, w.Device)
	}
	for _, n := range names {
		if !ifaceName.MatchString(n) {
			return fmt.Errorf("invalid interface name %q", n)
		}
	}
	return nil
}

func loadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.prepare()
}

func containsAddr(list []netip.Prefix, ip netip.Addr) bool {
	for _, p := range list {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// netifStatus is the part of `ubus call network.interface dump` that is used here.
type netifStatus struct {
	Interface []struct {
		Name   string `json:"interface"`
		Up     bool   `json:"up"`
		Uptime int64  `json:"uptime"`
		Proto  string `json:"proto"`
		L3     string `json:"l3_device"`
		IPv4   []struct {
			Address string `json:"address"`
			Mask    int    `json:"mask"`
		} `json:"ipv4-address"`
		Route []struct {
			Target string `json:"target"`
			Mask   int    `json:"mask"`
		} `json:"route"`
	} `json:"interface"`
}

var servicesOfInterest = []string{"adguardhome", "dnsmasq", "swanctl", "ipsec", "radiusd", "nginx", "php8-fpm", "pbr"}

// detect describes the router. It only reads.
func detect(root string, dump []byte) (*Config, error) {
	var st netifStatus
	if err := json.Unmarshal(dump, &st); err != nil {
		return nil, fmt.Errorf("network.interface dump: %w", err)
	}
	c := &Config{HostName: "OpenWrt", PingHost: "1.1.1.1", Services: servicesOfInterest}
	if raw, err := os.ReadFile(filepath.Join(root, "proc/sys/kernel/hostname")); err == nil {
		c.HostName = strings.TrimSpace(string(raw))
	}
	seen := map[string]bool{}
	for _, i := range st.Interface {
		defaultRoute := false
		for _, r := range i.Route {
			defaultRoute = defaultRoute || r.Target == "0.0.0.0" && r.Mask == 0
		}
		switch {
		case i.Proto == "pppoe" || i.Proto == "dhcp" && defaultRoute:
			dev := i.L3
			if dev == "" {
				dev = "pppoe-" + i.Name
			}
			c.WANs = append(c.WANs, WAN{Name: i.Name, Device: dev})
		case i.Proto == "static" && i.Up && len(i.IPv4) > 0 && !defaultRoute && i.L3 != "lo" && !seen[i.L3]:
			ip, err := netip.ParseAddr(i.IPv4[0].Address)
			if err != nil || !ip.IsPrivate() {
				continue
			}
			seen[i.L3] = true
			p := netip.PrefixFrom(ip, i.IPv4[0].Mask).Masked()
			c.Networks = append(c.Networks, Network{Name: i.Name, Device: i.L3, Subnet: p.String()})
			// The console answers on "lan" and is reachable from there and from a management network.
			if low := strings.ToLower(i.Name); low == "lan" || strings.HasPrefix(low, "manage") || low == "mgmt" {
				c.ConsoleSubnets = append(c.ConsoleSubnets, p.String())
			}
			if i.Name == "lan" {
				c.Listen = ip.String() + ":4180"
			}
		}
	}
	if c.Listen == "" {
		return nil, fmt.Errorf("no interface named lan with a private IPv4 address")
	}
	c.Ports = detectPorts(root)
	return c, c.prepare()
}

var portName = regexp.MustCompile(`^(wan|lan|eth)\d*$`)

// detectPorts lists sockets. The CPU side of the switch (it has a dsa directory) is not one.
func detectPorts(root string) []string {
	dir := filepath.Join(root, "sys/class/net")
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if !portName.MatchString(e.Name()) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "dsa")); err == nil {
			continue
		}
		out = append(out, e.Name())
	}
	sort.Slice(out, func(i, j int) bool {
		wi, wj := strings.HasPrefix(out[i], "wan"), strings.HasPrefix(out[j], "wan")
		if wi != wj {
			return wi
		}
		return out[i] < out[j]
	})
	return out
}
