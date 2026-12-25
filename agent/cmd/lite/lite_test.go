package main

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"homelab-agent/internal/auth"
)

const dumpFixture = `{"interface":[
{"interface":"lan","up":true,"uptime":10,"proto":"static","l3_device":"br-lan.1","ipv4-address":[{"address":"192.168.1.1","mask":24}],"route":[]},
{"interface":"Management","up":true,"uptime":10,"proto":"static","l3_device":"br-lan.20","ipv4-address":[{"address":"192.168.0.1","mask":24}],"route":[]},
{"interface":"Guest","up":true,"uptime":10,"proto":"static","l3_device":"br-lan.30","ipv4-address":[{"address":"192.168.10.1","mask":24}],"route":[]},
{"interface":"loopback","up":true,"uptime":10,"proto":"static","l3_device":"lo","ipv4-address":[{"address":"127.0.0.1","mask":8}],"route":[]},
{"interface":"wan","up":true,"uptime":9,"proto":"pppoe","l3_device":"pppoe-wan","ipv4-address":[{"address":"203.0.113.7","mask":32}],"route":[{"target":"0.0.0.0","mask":0}]},
{"interface":"wan_2","up":false,"uptime":0,"proto":"pppoe"},
{"interface":"wan_6","up":true,"uptime":9,"proto":"dhcpv6","l3_device":"pppoe-wan"}]}`

func write(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectTwoWANsAndVLANs(t *testing.T) {
	root := t.TempDir()
	for _, n := range []string{"wan", "lan1", "lan2", "eth0/dsa", "br-lan", "pppoe-wan"} {
		write(t, root, "sys/class/net/"+n+"/carrier", "1")
	}
	c, err := detect(root, []byte(dumpFixture))
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "192.168.1.1:4180" || strings.Join(c.ConsoleSubnets, " ") != "192.168.1.0/24 192.168.0.0/24" {
		t.Errorf("listen %s, console %v", c.Listen, c.ConsoleSubnets)
	}
	if len(c.WANs) != 2 || c.WANs[0].Device != "pppoe-wan" || c.WANs[1].Device != "pppoe-wan_2" {
		t.Errorf("wans %+v", c.WANs)
	}
	if len(c.Networks) != 3 || c.Networks[2].Subnet != "192.168.10.0/24" {
		t.Errorf("networks %+v", c.Networks)
	}
	if got := strings.Join(c.Ports, " "); got != "wan lan1 lan2" {
		t.Errorf("ports %q", got)
	}
}

func TestConfigRejectsUnsafeAddresses(t *testing.T) {
	good := func() Config {
		return Config{Listen: "192.168.1.1:4180", PingHost: "1.1.1.1", ConsoleSubnets: []string{"192.168.1.0/24"}}
	}
	for name, change := range map[string]func(*Config){
		"wildcard":       func(c *Config) { c.Listen = "0.0.0.0:4180" },
		"public listen":  func(c *Config) { c.Listen = "203.0.113.7:4180" },
		"public console": func(c *Config) { c.ConsoleSubnets = []string{"0.0.0.0/0"} },
		"no console":     func(c *Config) { c.ConsoleSubnets = nil },
		"device path":    func(c *Config) { c.Ports = []string{"../../etc"} },
		"ping option":    func(c *Config) { c.PingHost = "-f" },
	} {
		c := good()
		change(&c)
		if c.prepare() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	c := good()
	if err := c.prepare(); err != nil {
		t.Error(err)
	}
}

func flow(src, dst, reply string, up, down string) string {
	return "ipv4 2 tcp 6 100 ESTABLISHED src=" + src + " dst=" + dst + " sport=5000 dport=443 packets=1 bytes=" + up +
		" src=" + reply + " dst=203.0.113.7 sport=443 dport=5000 packets=1 bytes=" + down + " [ASSURED] mark=0 zone=0 use=2\n"
}

func TestFlowMeterCountsInternetTrafficOnly(t *testing.T) {
	var m flowMeter
	s := &Sampler{}
	a, server := netip.MustParseAddr("192.168.1.5"), netip.MustParseAddr("192.168.1.9")
	scan := func(raw string) map[netip.Addr]clientUsage {
		t.Helper()
		out, _, err := m.scan(strings.NewReader(raw), s.isLocal)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	local := func(n string) string { return flow("192.168.1.5", "192.168.10.8", "192.168.10.8", n, n) }
	inbound := func(up, down string) string { return flow("198.51.100.4", "203.0.113.7", "192.168.1.9", up, down) }
	first := scan(flow("192.168.1.5", "198.51.100.1", "198.51.100.1", "1000", "9000") + local("5") + inbound("10", "20"))
	if u := first[a]; u.Up != 0 || u.Down != 0 || u.Conns != 1 {
		t.Errorf("baseline %+v", u)
	}
	next := scan(flow("192.168.1.5", "198.51.100.1", "198.51.100.1", "1500", "19000") + local("50000") + inbound("110", "320"))
	if u := next[a]; u.Up != 500 || u.Down != 10000 || u.Conns != 1 {
		t.Errorf("client %+v", u)
	}
	if u := next[server]; u.Up != 300 || u.Down != 100 {
		t.Errorf("port forward %+v", u)
	}
	// The same ports used again: the counter starts over and must not wrap around.
	if u := scan(flow("192.168.1.5", "198.51.100.1", "198.51.100.1", "40", "60"))[a]; u.Up != 40 || u.Down != 60 {
		t.Errorf("reused %+v", u)
	}
}

func TestFlowMeterReportsMissingCounters(t *testing.T) {
	var m flowMeter
	line := "ipv4 2 udp 17 20 src=192.168.1.5 dst=198.51.100.1 sport=1 dport=2 src=198.51.100.1 dst=203.0.113.7 sport=2 dport=1 use=1\n"
	if _, _, err := m.scan(strings.NewReader(line), (&Sampler{}).isLocal); err != errNoAccounting {
		t.Errorf("got %v", err)
	}
}

func TestDevicesJoin(t *testing.T) {
	c := &Config{Listen: "192.168.1.1:4180", PingHost: "1.1.1.1", ConsoleSubnets: []string{"192.168.1.0/24"},
		Networks: []Network{{"lan", "br-lan.1", "192.168.1.0/24"}, {"Guest", "br-lan.30", "192.168.10.0/24"}}}
	if err := c.prepare(); err != nil {
		t.Fatal(err)
	}
	neigh := parseNeighbors("192.168.1.5 dev br-lan.1 lladdr 02:00:00:00:00:01 REACHABLE\n" +
		"192.168.10.5 dev br-lan.30 lladdr 02:00:00:00:00:01 STALE\n" +
		"198.51.100.9 dev pppoe-wan lladdr 02:00:00:00:00:99 REACHABLE\n" +
		"192.168.1.77 dev br-lan.1 FAILED\n")
	leases := parseLeases("0 02:00:00:00:00:01 192.168.1.5 phone *\n50 02:00:00:00:00:02 192.168.1.6 expired *\n999 02:00:00:00:00:03 192.168.10.7 * *", 100)
	static := parseStaticHosts("config host\n\toption name 'Living TV'\n\tlist mac '02:00:00:00:00:01'\n\nconfig dhcp 'lan'\n\toption name 'x'\n")
	got := buildDevices(deviceSources{cfg: c, neigh: neigh, leases: leases, static: static, aliases: map[string]string{"02:00:00:00:00:01": "電視"},
		usage: map[netip.Addr]clientUsage{netip.MustParseAddr("192.168.1.5"): {Up: 250, Down: 1000, Conns: 3}}, seconds: 2})
	if len(got) != 2 {
		t.Fatalf("devices %+v", got)
	}
	by := map[string]Device{}
	for _, d := range got {
		by[d.MAC] = d
	}
	d := by["02:00:00:00:00:01"]
	if d.IP != "192.168.1.5" || d.Network != "lan" || !d.Online || !d.Static || d.Name != "Living TV" || d.Alias != "電視" || d.Conns != 3 {
		t.Errorf("device %+v", d)
	}
	if d.UpBps == nil || *d.UpBps != 1000 || *d.DownBps != 4000 {
		t.Errorf("rates %v %v", d.UpBps, d.DownBps)
	}
	if o := by["02:00:00:00:00:03"]; o.Online || o.Network != "Guest" {
		t.Errorf("offline %+v", o)
	}
}

func TestPing(t *testing.T) {
	if v := parsePing("64 bytes from 1.1.1.1: seq=0 ttl=57 time=4.321 ms\n"); v == nil || *v != 4.321 {
		t.Errorf("got %v", v)
	}
	if parsePing("1 packets transmitted, 0 packets received") != nil {
		t.Error("a lost ping has no time")
	}
}

func newTestServer(t *testing.T) (*httptest.Server, *server) {
	t.Helper()
	data, static := t.TempDir(), t.TempDir()
	gz, err := os.Create(filepath.Join(static, "index.html.gz"))
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(gz)
	_, _ = zw.Write([]byte("<!doctype html>"))
	_ = zw.Close()
	_ = gz.Close()
	aliases, err := openAliases(filepath.Join(data, "aliases.json"))
	if err != nil {
		t.Fatal(err)
	}
	layout, err := openLayout(filepath.Join(data, "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &server{auth: auth.NewManager(data), aliases: aliases, layout: layout, static: static}
	ts := httptest.NewUnstartedServer(nil)
	c := &Config{Listen: ts.Listener.Addr().String(), PingHost: "1.1.1.1", ConsoleSubnets: []string{"127.0.0.0/8"}}
	if err := c.prepare(); err != nil {
		t.Fatal(err)
	}
	s.cfg, s.sampler = c, newSampler(t.TempDir(), c, aliases)
	s.reader = newSwitchReader(t.TempDir(), c)
	ts.Config.Handler = s.handler()
	ts.StartTLS()
	t.Cleanup(ts.Close)
	return ts, s
}

func send(t *testing.T, ts *httptest.Server, method, path, body string, edit func(*http.Request)) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(req)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res
}

func TestGuard(t *testing.T) {
	ts, s := newTestServer(t)
	origin := func(r *http.Request) { r.Header.Set("Origin", ts.URL) }
	if got := send(t, ts, "GET", "/", "", nil); got.StatusCode != 200 || !strings.Contains(got.Header.Get("Content-Security-Policy"), "script-src 'self';") {
		t.Errorf("page: %d", got.StatusCode)
	}
	for _, c := range []struct {
		name, method, path, body string
		edit                     func(*http.Request)
		want                     int
	}{
		{"state needs login", "GET", "/api/v1/lite/state", "", nil, 401},
		{"history needs login", "GET", "/api/v1/lite/history", "", nil, 401},
		{"alias needs login", "POST", "/api/v1/lite/alias", `{"mac":"02:00:00:00:00:01","name":"x"}`, origin, 401},
		{"switch needs login", "POST", "/api/v1/lite/switch", `{"port":"lan1"}`, origin, 401},
		{"foreign host", "GET", "/", "", func(r *http.Request) { r.Host = "evil.example" }, 403},
		{"foreign origin", "POST", "/api/v1/auth/login", `{}`, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, 403},
		{"no origin", "POST", "/api/v1/auth/login", `{}`, nil, 403},
		{"files outside", "GET", "/../auth.json", "", nil, 404},
	} {
		if got := send(t, ts, c.method, c.path, c.body, c.edit); got.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, got.StatusCode, c.want)
		}
	}
	s.cfg.console = []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	if got := send(t, ts, "GET", "/", "", nil); got.StatusCode != 403 {
		t.Errorf("foreign network: %d", got.StatusCode)
	}
}

func TestAliasesSurviveRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aliases.json")
	a, _ := openAliases(path)
	if err := a.set("02:00:00:00:00:01", "電視"); err != nil {
		t.Fatal(err)
	}
	b, err := openAliases(path)
	if err != nil || b.all()["02:00:00:00:00:01"] != "電視" {
		t.Fatalf("%v %v", err, b)
	}
	if err := b.set("02:00:00:00:00:01", ""); err != nil || len(b.all()) != 0 {
		t.Fatal("name not removed")
	}
}

func TestNewNameShowsAtOnce(t *testing.T) {
	_, s := newTestServer(t)
	s.sampler.Snapshot()
	s.sampler.state.Devices = []Device{{MAC: "02:00:00:00:00:01"}}
	if err := s.aliases.set("02:00:00:00:00:01", "TV"); err != nil {
		t.Fatal(err)
	}
	if got := s.sampler.Snapshot().Devices; len(got) != 1 || got[0].Alias != "TV" {
		t.Errorf("devices %+v", got)
	}
}

func TestServicesWithoutProcd(t *testing.T) {
	root := t.TempDir()
	names := []string{"dnsmasq", "nginx", "php8-fpm", "pbr", "swanctl", "ipsec", "radiusd"}
	for _, n := range []string{"dnsmasq", "nginx", "pbr", "swanctl", "ipsec"} {
		write(t, root, "etc/init.d/"+n, "USE_PROCD=1")
	}
	write(t, root, "etc/init.d/php8-fpm", "start() { service_start x; }")
	for _, n := range []string{"S50php8-fpm", "S20pbr", "S90swanctl"} {
		write(t, root, "etc/rc.d/"+n, "")
	}
	write(t, root, "proc/2793/comm", "php8-fpm\n")
	write(t, root, pbrRules, "rules")
	s := newSampler(root, &Config{Services: names}, &aliasStore{})
	s.run = func(context.Context, string, ...string) ([]byte, error) {
		return []byte(`{"dnsmasq":{"instances":{"a":{"running":true}}},"nginx":{"instances":{"a":{"running":false}}},"pbr":{}}`), nil
	}
	states := func() string {
		s.readServices()
		var out []string
		for _, v := range s.services {
			out = append(out, v.Name+"="+v.State)
		}
		return strings.Join(out, " ")
	}
	// ipsec is installed but unused, radiusd is not installed: neither is listed.
	if got := states(); got != "dnsmasq=running nginx=stopped php8-fpm=running pbr=loaded swanctl=stopped" {
		t.Error(got)
	}
	for _, n := range []string{"proc/2793/comm", pbrRules} {
		if err := os.Remove(filepath.Join(root, n)); err != nil {
			t.Fatal(err)
		}
	}
	if got := states(); got != "dnsmasq=running nginx=stopped php8-fpm=stopped pbr=unloaded swanctl=stopped" {
		t.Error(got)
	}
}

func TestRadioInfo(t *testing.T) {
	r, ok := parseRadio("phy1-ap0", []byte(`{"ssid":"Home","mode":"Master","channel":44,"frequency":5220,"htmode":"HE80"}`))
	if !ok || r != (Radio{Iface: "phy1-ap0", SSID: "Home", Band: "5", Channel: 44, Mode: "HE80"}) {
		t.Errorf("%+v", r)
	}
	if _, ok := parseRadio("phy1-sta0", []byte(`{"mode":"Client"}`)); ok {
		t.Error("an uplink is not a network of the router")
	}
}

func TestBridgePorts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sys/class/net/lan1/brport/port_no", "0x1\n")
	write(t, root, "sys/class/net/lan2/brport/port_no", "0x102\n")
	for _, n := range []string{"lan1", "lan2"} {
		if err := os.Symlink("../br-lan", filepath.Join(root, "sys/class/net", n, "master")); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(last, port, local, high byte) string {
		return string([]byte{2, 0, 0, 0, 0, last, port, local, 9, 0, 0, 0, high, 0, 0, 0})
	}
	write(t, root, "sys/class/net/br-lan/brforward", entry(1, 1, 0, 0)+entry(2, 2, 0, 1)+entry(3, 1, 1, 0)+entry(4, 7, 0, 0))
	s := newSampler(root, &Config{}, &aliasStore{})
	got := s.readBridge()
	// The router's own address and an unknown port are left out.
	if len(got) != 2 || got["02:00:00:00:00:01"] != "lan1" || got["02:00:00:00:00:02"] != "lan2" {
		t.Errorf("%v", got)
	}
}

func TestSwitchLayout(t *testing.T) {
	_, s := newTestServer(t)
	s.cfg.Ports = []string{"lan1"}
	s.cfg.Networks = []Network{{Name: "Guest"}}
	post := func(body string) int {
		w := httptest.NewRecorder()
		s.handleSwitch(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return w.Code
	}
	if got := post(`{"port":"lan1","switch":{"name":" Desk\u0007 ","ports":8,"networks":{"Guest":2},"devices":{"02:00:00:00:00:0a":3}}}`); got != 200 {
		t.Fatal(got)
	}
	for _, bad := range []string{
		`{"port":"wan","switch":{"ports":8}}`,
		`{"port":"lan1","switch":{"ports":1}}`,
		`{"port":"lan1","switch":{"ports":8,"networks":{"Guest":9}}}`,
		`{"port":"lan1","switch":{"ports":8,"networks":{"other":1}}}`,
		`{"port":"lan1","switch":{"ports":8,"devices":{"x":1}}}`,
	} {
		if got := post(bad); got != 400 {
			t.Errorf("%s: %d", bad, got)
		}
	}
	again, err := openLayout(s.layout.path)
	if err != nil {
		t.Fatal(err)
	}
	sw := again.all()["lan1"]
	if sw.Name != "Desk" || sw.Ports != 8 || sw.Networks["Guest"] != 2 || sw.Devices["02:00:00:00:00:0A"] != 3 {
		t.Errorf("%+v", sw)
	}
	if got := post(`{"port":"lan1","switch":null}`); got != 200 || len(s.layout.all()) != 0 {
		t.Errorf("not removed: %d", got)
	}
}
