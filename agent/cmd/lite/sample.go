package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"homelab-agent/internal/sysx"
)

const (
	liveEvery    = 2 * time.Second  // shortest distance between two connection scans
	slowEvery    = 6 * time.Second  // neighbour table and leases
	rareEvery    = 20 * time.Second // Wi-Fi clients and services
	liveGap      = 15 * time.Second // after this nobody was watching: start over
	idleSample   = 10 * time.Second
	pingEvery    = 60 * time.Second
	bucketLength = 300 // seconds per point of the 24 hour chart
	bucketCount  = 288
	recentCount  = 90
)

type WANState struct {
	Name      string   `json:"name"`
	Device    string   `json:"device"`
	Up        bool     `json:"up"`
	IP        string   `json:"ip"`
	UptimeSec int64    `json:"uptimeSec"`
	LatencyMs *float64 `json:"latencyMs"`
	UpBps     *float64 `json:"upBps"`
	DownBps   *float64 `json:"downBps"`
}

type PortState struct {
	Name    string   `json:"name"`
	Up      bool     `json:"up"`
	Speed   int      `json:"speed"`
	RxBps   *float64 `json:"rxBps"`
	TxBps   *float64 `json:"txBps"`
	RxBytes uint64   `json:"rxBytes"`
	TxBytes uint64   `json:"txBytes"`
	Errors  uint64   `json:"errors"`
}

type SystemState struct {
	Host        string   `json:"host"`
	Model       string   `json:"model"`
	Version     string   `json:"version"`
	UptimeSec   int64    `json:"uptimeSec"`
	CPUPct      *float64 `json:"cpuPct"`
	Load1       float64  `json:"load1"`
	MemTotal    uint64   `json:"memTotal"`
	MemAvail    uint64   `json:"memAvail"`
	SwapTotal   uint64   `json:"swapTotal"`
	SwapFree    uint64   `json:"swapFree"`
	DiskTotal   uint64   `json:"diskTotal"`
	DiskFree    uint64   `json:"diskFree"`
	TempC       *float64 `json:"tempC"`
	Connections int      `json:"connections"`
	SelfMem     uint64   `json:"selfMem"`
}

type ServiceState struct {
	Name  string `json:"name"`
	State string `json:"state"` // running, stopped, loaded or unloaded
}

// Radio is one Wi-Fi network of the router itself.
type Radio struct {
	Iface   string `json:"iface"`
	SSID    string `json:"ssid"`
	Band    string `json:"band"` // "2.4", "5", "6" or empty
	Channel int    `json:"channel"`
	Mode    string `json:"mode"`
	Clients int    `json:"clients"`
}

type State struct {
	At       int64          `json:"at"`
	System   SystemState    `json:"system"`
	WANs     []WANState     `json:"wans"`
	Ports    []PortState    `json:"ports"`
	Networks []Network      `json:"networks"`
	Radios   []Radio        `json:"radios"`
	Devices  []Device       `json:"devices"`
	Services []ServiceState `json:"services"`
	Notes    []string       `json:"notes"`
	// Switches is filled in by the server, the sampler does not know about them.
	Switches   map[string]Switch     `json:"switches"`
	SwitchLive map[string]SwitchLive `json:"switchLive"`
}

type counter struct {
	rx, tx uint64
	at     time.Time
	ok     bool
}

// RatePoint is one background sample over all WAN lines, for the short chart.
type RatePoint struct {
	At   int64   `json:"at"`
	Up   float64 `json:"up"`
	Down float64 `json:"down"`
}

// Bucket holds the bytes of all WAN lines in five minutes.
type Bucket struct {
	At   int64  `json:"at"`
	Up   uint64 `json:"up"`
	Down uint64 `json:"down"`
}

// Sampler reads the router. Between requests only the WAN counters and one ping per line run.
type Sampler struct {
	root string
	cfg  *Config
	run  func(ctx context.Context, name string, args ...string) ([]byte, error)
	now  func() time.Time

	mu       sync.Mutex // one sampling at a time, whatever the number of open pages
	state    State
	lastLive time.Time
	lastSlow time.Time
	lastRare time.Time
	lastScan time.Time
	meter    flowMeter
	neigh    []neighbor
	leases   []lease
	static   map[string]string
	wifi     map[string]station
	radios   []Radio
	heard    map[string]string
	services []ServiceState
	usage    map[netip.Addr]clientUsage
	seconds  float64
	conns    int
	scanNote string
	netif    map[string]WANState
	live     map[string]counter
	cpu      [2]uint64
	model    string
	version  string
	offload  bool

	hist    sync.Mutex // background data
	idle    map[string]counter
	latency map[string]*float64
	recent  []RatePoint
	buckets []Bucket

	aliases *aliasStore
	finder  *nameFinder
}

func newSampler(root string, cfg *Config, aliases *aliasStore) *Sampler {
	s := &Sampler{root: root, cfg: cfg, aliases: aliases, finder: newNameFinder(), now: time.Now, live: map[string]counter{},
		idle: map[string]counter{}, latency: map[string]*float64{}, netif: map[string]WANState{}}
	s.run = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).Output()
	}
	s.model = s.read("tmp/sysinfo/model")
	for _, line := range strings.Split(s.read("etc/openwrt_release"), "\n") {
		if v, ok := strings.CutPrefix(line, "DISTRIB_DESCRIPTION="); ok {
			s.version = strings.Trim(v, `'"`)
		}
	}
	return s
}

func (s *Sampler) read(path string) string {
	raw, _ := os.ReadFile(filepath.Join(s.root, path))
	return strings.TrimSpace(strings.TrimRight(string(raw), "\x00"))
}

func (s *Sampler) command(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return s.run(ctx, name, args...)
}

func (s *Sampler) counters(dev string) counter {
	base := "sys/class/net/" + dev + "/statistics/"
	rx, e1 := strconv.ParseUint(s.read(base+"rx_bytes"), 10, 64)
	tx, e2 := strconv.ParseUint(s.read(base+"tx_bytes"), 10, 64)
	return counter{rx, tx, s.now(), e1 == nil && e2 == nil}
}

// rate returns bits per second, or nil when the pair says nothing (restart, redial, long gap).
func rate(prev, cur counter, maxGap time.Duration) (rx, tx *float64) {
	dt := cur.at.Sub(prev.at)
	if !prev.ok || !cur.ok || dt <= 0 || dt > maxGap || cur.rx < prev.rx || cur.tx < prev.tx {
		return nil, nil
	}
	r, t := float64(cur.rx-prev.rx)*8/dt.Seconds(), float64(cur.tx-prev.tx)*8/dt.Seconds()
	return &r, &t
}

// Snapshot refreshes what is due and returns the result.
func (s *Sampler) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if now.Sub(s.lastLive) < liveEvery {
		// A name given a moment ago must show. The old list may still be on its way to a browser.
		st, names := s.state, s.aliases.all()
		st.Devices = append([]Device{}, st.Devices...)
		for i := range st.Devices {
			st.Devices[i].Alias = names[st.Devices[i].MAC]
		}
		return st
	}
	if now.Sub(s.lastRare) >= rareEvery {
		s.readWiFi()
		s.readServices()
		s.static = parseStaticHosts(s.read("etc/config/dhcp"))
		s.offload = hardwareOffload(s.read("etc/config/firewall"))
		s.lastRare = now
	}
	if now.Sub(s.lastSlow) >= slowEvery {
		if out, err := s.command("ip", "neigh", "show"); err == nil {
			s.neigh = parseNeighbors(string(out))
		}
		s.heard = s.readBridge()
		s.leases = parseLeases(s.read("tmp/dhcp.leases"), now.Unix())
		s.readNetifd()
		s.lastSlow = now
	}
	s.scanFlows()
	st := State{At: s.now().UnixMilli(), System: s.readSystem(), Networks: s.cfg.Networks, Radios: s.radios, Services: s.services, Notes: []string{}}
	st.Ports = []PortState{}
	for _, name := range s.cfg.Ports {
		cur := s.counters(name)
		p := PortState{Name: name, RxBytes: cur.rx, TxBytes: cur.tx}
		p.Up = s.read("sys/class/net/"+name+"/carrier") == "1"
		if v, err := strconv.Atoi(s.read("sys/class/net/" + name + "/speed")); err == nil && v > 0 && p.Up {
			p.Speed = v
		}
		p.Errors, _ = strconv.ParseUint(s.read("sys/class/net/"+name+"/statistics/rx_errors"), 10, 64)
		p.RxBps, p.TxBps = rate(s.live[name], cur, liveGap)
		s.live[name] = cur
		st.Ports = append(st.Ports, p)
	}
	st.WANs = []WANState{}
	for _, w := range s.cfg.WANs {
		cur := s.counters(w.Device)
		out := s.netif[w.Name]
		out.Name, out.Device = w.Name, w.Device
		out.DownBps, out.UpBps = rate(s.live[w.Device], cur, liveGap)
		s.live[w.Device] = cur
		s.hist.Lock()
		out.LatencyMs = s.latency[w.Device]
		s.hist.Unlock()
		if !out.Up {
			out.LatencyMs = nil
		}
		st.WANs = append(st.WANs, out)
	}
	st.Devices = buildDevices(deviceSources{cfg: s.cfg, leases: s.leases, neigh: s.neigh, static: s.static,
		aliases: s.aliases.all(), asked: s.finder.names(), wifi: s.wifi, ports: s.heard, usage: s.usage, seconds: s.seconds})
	s.finder.ask(st.Devices)
	if s.offload {
		st.Notes = append(st.Notes, "防火牆已開啟硬體流量分載，網路孔和線路的網速可能偏低，因為部分流量不經過處理器。")
	}
	if s.scanNote != "" {
		st.Notes = append(st.Notes, s.scanNote)
	}
	s.state, s.lastLive = st, now
	return st
}

func (s *Sampler) isLocal(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast()
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return true
	}
	for _, n := range s.neigh {
		if n.ip == ip {
			return true
		}
	}
	return false
}

func (s *Sampler) scanFlows() {
	f, err := os.Open(filepath.Join(s.root, "proc/net/nf_conntrack"))
	if err != nil {
		s.usage, s.scanNote = nil, "讀不到連線表，無法顯示各裝置的網速。"
		return
	}
	defer f.Close()
	now := s.now()
	if now.Sub(s.lastScan) > liveGap {
		s.meter.reset()
	}
	first := s.meter.flows == nil
	usage, total, err := s.meter.scan(f, s.isLocal)
	s.scanNote = ""
	if err == errNoAccounting {
		s.scanNote = "系統沒有開啟連線流量計數，無法顯示各裝置的網速。"
	} else if err != nil {
		s.usage = nil
		return
	}
	s.usage, s.conns, s.seconds = usage, total, 0
	if !first && err == nil {
		s.seconds = now.Sub(s.lastScan).Seconds()
	}
	s.lastScan = now
}

func (s *Sampler) readNetifd() {
	out, err := s.command("ubus", "call", "network.interface", "dump")
	if err != nil {
		return
	}
	var st netifStatus
	if json.Unmarshal(out, &st) != nil {
		return
	}
	next := map[string]WANState{}
	for _, i := range st.Interface {
		w := WANState{Up: i.Up, UptimeSec: i.Uptime}
		if len(i.IPv4) > 0 {
			w.IP = i.IPv4[0].Address
		}
		next[i.Name] = w
	}
	s.netif = next
}

func (s *Sampler) readWiFi() {
	next, networks := map[string]station{}, []Radio{}
	radios, _ := filepath.Glob(filepath.Join(s.root, "sys/class/net/*/phy80211"))
	for _, path := range radios {
		iface := filepath.Base(filepath.Dir(path))
		if !ifaceName.MatchString(iface) {
			continue
		}
		device := `{"device":"` + iface + `"}`
		if out, err := s.command("ubus", "call", "iwinfo", "info", device); err == nil {
			if r, ok := parseRadio(iface, out); ok {
				networks = append(networks, r)
			}
		}
		out, err := s.command("ubus", "call", "iwinfo", "assoclist", device)
		if err != nil {
			continue
		}
		var list struct {
			Results []struct {
				MAC    string `json:"mac"`
				Signal int    `json:"signal"`
			} `json:"results"`
		}
		if json.Unmarshal(out, &list) != nil {
			continue
		}
		for _, r := range list.Results {
			if mac := normMAC(r.MAC); mac != "" {
				next[mac] = station{iface, r.Signal}
			}
		}
	}
	for i := range networks {
		for _, st := range next {
			if st.iface == networks[i].Iface {
				networks[i].Clients++
			}
		}
	}
	s.wifi, s.radios = next, networks
}

func parseRadio(iface string, raw []byte) (Radio, bool) {
	var info struct {
		SSID      string `json:"ssid"`
		Mode      string `json:"mode"`
		Channel   int    `json:"channel"`
		Frequency int    `json:"frequency"` // MHz
		HTMode    string `json:"htmode"`
	}
	if json.Unmarshal(raw, &info) != nil || info.Mode != "" && info.Mode != "Master" {
		return Radio{}, false
	}
	r := Radio{Iface: iface, SSID: info.SSID, Channel: info.Channel, Mode: info.HTMode}
	switch f := info.Frequency; {
	case f >= 2400 && f < 2500:
		r.Band = "2.4"
	case f >= 5925:
		r.Band = "6"
	case f >= 4900:
		r.Band = "5"
	}
	return r, true
}

// readBridge tells which port every device was last heard on. It reads the forwarding
// table of each bridge from sysfs, in records of 16 bytes: address, port, local flag.
func (s *Sampler) readBridge() map[string]string {
	ports := map[string]string{}
	numbers, _ := filepath.Glob(filepath.Join(s.root, "sys/class/net/*/brport/port_no"))
	for _, path := range numbers {
		raw, _ := os.ReadFile(path)
		n, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 0, 16)
		member := filepath.Dir(filepath.Dir(path))
		bridge, err2 := os.Readlink(filepath.Join(member, "master"))
		if err == nil && err2 == nil {
			ports[filepath.Base(bridge)+"/"+strconv.FormatUint(n, 10)] = filepath.Base(member)
		}
	}
	out := map[string]string{}
	tables, _ := filepath.Glob(filepath.Join(s.root, "sys/class/net/*/brforward"))
	for _, path := range tables {
		s.readForwarding(path, ports, out)
	}
	return out
}

func (s *Sampler) readForwarding(path string, ports, out map[string]string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	bridge := filepath.Base(filepath.Dir(path))
	buf := make([]byte, 4096) // the kernel wants whole records
	for total := 0; total < 1<<18; {
		n, err := f.Read(buf)
		total += n
		for rec := buf[:n]; len(rec) >= 16; rec = rec[16:] {
			number := uint64(rec[6]) | uint64(rec[12])<<8
			if port := ports[bridge+"/"+strconv.FormatUint(number, 10)]; rec[7] == 0 && port != "" {
				out[strings.ToUpper(net.HardwareAddr(rec[:6]).String())] = port
			}
		}
		if err != nil || n == 0 {
			return
		}
	}
}

func (s *Sampler) readServices() {
	s.services = []ServiceState{}
	out, err := s.command("ubus", "call", "service", "list")
	if err != nil {
		return
	}
	var all map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
		} `json:"instances"`
	}
	if json.Unmarshal(out, &all) != nil {
		return
	}
	for _, name := range s.cfg.Services {
		if svc, ok := all[name]; ok && len(svc.Instances) > 0 {
			running := true
			for _, i := range svc.Instances {
				running = running && i.Running
			}
			s.services = append(s.services, ServiceState{name, pick(running, "running", "stopped")})
		} else if state := s.quietService(name); state != "" {
			s.services = append(s.services, ServiceState{name, state})
		}
	}
}

func pick(ok bool, yes, no string) string {
	if ok {
		return yes
	}
	return no
}

// pbr keeps no process. While it is active its rules are in this file.
const pbrRules = "usr/share/nftables.d/ruleset-post/30-pbr.nft"

// quietService judges a service procd knows no process of. It returns "" for one that is
// not installed, or that is neither running nor started at boot.
func (s *Sampler) quietService(name string) string {
	if !ifaceName.MatchString(name) {
		return ""
	}
	script := s.read("etc/init.d/" + name)
	if script == "" {
		return ""
	}
	links, _ := filepath.Glob(filepath.Join(s.root, "etc/rc.d/S[0-9][0-9]"+name))
	atBoot := len(links) > 0
	if name == "pbr" {
		_, err := os.Stat(filepath.Join(s.root, pbrRules))
		if err != nil && !atBoot {
			return ""
		}
		return pick(err == nil, "loaded", "unloaded")
	}
	// Scripts like php8-fpm start their daemon without procd: look for the process.
	if !strings.Contains(script, "USE_PROCD=1") && s.hasProcess(name) {
		return "running"
	}
	return pick(atBoot, "stopped", "")
}

// hasProcess looks for a process called name. php8-fpm may also run as php-fpm.
func (s *Sampler) hasProcess(name string) bool {
	plain := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, name)
	paths, _ := filepath.Glob(filepath.Join(s.root, "proc/[0-9]*/comm"))
	for _, path := range paths {
		raw, _ := os.ReadFile(path)
		if comm := strings.TrimSpace(string(raw)); comm == name || comm == plain {
			return true
		}
	}
	return false
}

func hardwareOffload(firewall string) bool {
	for _, line := range strings.Split(firewall, "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "option" && strings.Trim(f[1], `'"`) == "flow_offloading_hw" {
			return strings.Trim(f[2], `'"`) == "1"
		}
	}
	return false
}

func (s *Sampler) readSystem() SystemState {
	out := SystemState{Host: s.cfg.HostName, Model: s.model, Version: s.version, Connections: s.conns}
	if f := strings.Fields(s.read("proc/uptime")); len(f) > 0 {
		v, _ := strconv.ParseFloat(f[0], 64)
		out.UptimeSec = int64(v)
	}
	if f := strings.Fields(s.read("proc/loadavg")); len(f) > 0 {
		out.Load1, _ = strconv.ParseFloat(f[0], 64)
	}
	for _, line := range strings.Split(s.read("proc/meminfo"), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			out.MemTotal = v << 10
		case "MemAvailable:":
			out.MemAvail = v << 10
		case "SwapTotal:":
			out.SwapTotal = v << 10
		case "SwapFree:":
			out.SwapFree = v << 10
		}
	}
	first, _, _ := strings.Cut(s.read("proc/stat"), "\n")
	if f := strings.Fields(first); len(f) >= 9 && f[0] == "cpu" {
		var total, idle uint64
		for i, x := range f[1:9] {
			v, _ := strconv.ParseUint(x, 10, 64)
			total += v
			if i == 3 || i == 4 {
				idle += v
			}
		}
		if s.cpu[0] != 0 && total > s.cpu[0] && idle >= s.cpu[1] {
			pct := 100 * (1 - float64(idle-s.cpu[1])/float64(total-s.cpu[0]))
			out.CPUPct = &pct
		}
		s.cpu = [2]uint64{total, idle}
	}
	if v, err := strconv.ParseFloat(s.read("sys/class/thermal/thermal_zone0/temp"), 64); err == nil && v > 0 {
		c := v / 1000
		out.TempC = &c
	}
	var fs syscall.Statfs_t
	if syscall.Statfs(filepath.Join(s.root, "overlay"), &fs) == nil {
		out.DiskTotal, out.DiskFree = fs.Blocks*uint64(fs.Bsize), fs.Bavail*uint64(fs.Bsize)
	}
	// Our own memory, so the page can show what the console itself costs.
	if raw, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if f := strings.Fields(line); len(f) >= 2 && f[0] == "VmRSS:" {
				v, _ := strconv.ParseUint(f[1], 10, 64)
				out.SelfMem = v << 10
			}
		}
	}
	return out
}

// background keeps the WAN charts going while nobody is watching.
func (s *Sampler) background(ctx context.Context) {
	defer sysx.RecoverTask("background")
	tick := time.NewTicker(idleSample)
	defer tick.Stop()
	var lastPing time.Time
	for {
		s.sampleIdle()
		if time.Since(lastPing) >= pingEvery {
			lastPing = time.Now()
			s.pingAll()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (s *Sampler) sampleIdle() {
	s.hist.Lock()
	defer s.hist.Unlock()
	now := s.now()
	var up, down uint64
	var upRate, downRate float64
	any := false
	for _, w := range s.cfg.WANs {
		cur := s.counters(w.Device)
		prev := s.idle[w.Device]
		if rx, tx := rate(prev, cur, 6*idleSample); rx != nil {
			any = true
			down += cur.rx - prev.rx
			up += cur.tx - prev.tx
			downRate += *rx
			upRate += *tx
		}
		s.idle[w.Device] = cur
	}
	if !any {
		return
	}
	s.recent = append(s.recent, RatePoint{now.UnixMilli(), upRate, downRate})
	if n := len(s.recent) - recentCount; n > 0 {
		s.recent = append(s.recent[:0], s.recent[n:]...)
	}
	at := now.Unix() / bucketLength * bucketLength
	if n := len(s.buckets); n == 0 || s.buckets[n-1].At != at {
		s.buckets = append(s.buckets, Bucket{At: at})
		if n := len(s.buckets) - bucketCount; n > 0 {
			s.buckets = append(s.buckets[:0], s.buckets[n:]...)
		}
	}
	b := &s.buckets[len(s.buckets)-1]
	b.Up += up
	b.Down += down
}

func (s *Sampler) pingAll() {
	for _, w := range s.cfg.WANs {
		var ms *float64
		if s.counters(w.Device).ok {
			out, err := s.command("ping", "-c", "1", "-W", "2", "-I", w.Device, s.cfg.PingHost)
			if err == nil {
				ms = parsePing(string(out))
			}
		}
		s.hist.Lock()
		s.latency[w.Device] = ms
		s.hist.Unlock()
	}
}

func parsePing(out string) *float64 {
	_, rest, ok := strings.Cut(out, "time=")
	if !ok {
		return nil
	}
	num, _, _ := strings.Cut(rest, " ")
	v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(num), "ms"), 64)
	if err != nil {
		return nil
	}
	return &v
}

func (s *Sampler) history() ([]RatePoint, []Bucket) {
	s.hist.Lock()
	defer s.hist.Unlock()
	return append([]RatePoint{}, s.recent...), append([]Bucket{}, s.buckets...)
}

// protectRouter makes this process the first one to go when memory runs out.
func protectRouter() {
	if err := os.WriteFile("/proc/self/oom_score_adj", []byte("1000"), 0o644); err != nil {
		log.Printf("cannot lower own memory priority: %v", err)
	}
}
