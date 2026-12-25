// homelab-lite is a read-only console for small routers. It has no database, installs no
// firewall rules and changes no router setting. What it needs is read when a page asks.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/sysx"
)

const Version = "1.0.0-lite.7"

func main() {
	data := flag.String("data", "/etc/homelab-lite", "configuration directory")
	static := flag.String("static", "/opt/homelab-lite/dist", "web files")
	root := flag.String("root", "/", "file system root, for tests")
	showConfig := flag.Bool("detect", false, "print a configuration for this router and exit")
	setPassword := flag.Bool("set-password", false, "read the console password from stdin and exit")
	check := flag.Bool("check", false, "read everything once, print a summary and exit")
	flag.Parse()
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(16 << 20)
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(40)
	}
	if os.Getenv("GOMAXPROCS") == "" {
		runtime.GOMAXPROCS(1)
	}
	var err error
	switch {
	case *showConfig:
		err = printConfig(*root)
	case *setPassword:
		err = initPassword(os.Stdin, filepath.Join(*data, "auth.json"))
	case *check:
		err = printCheck(*root, *data)
	default:
		err = serve(*root, *data, *static)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// initPassword stores the console password read from in.
func initPassword(in io.Reader, path string) error {
	raw, err := io.ReadAll(io.LimitReader(in, 4096))
	if err != nil {
		return err
	}
	password := strings.TrimRight(string(raw), "\r\n")
	if utf8.RuneCountInString(password) < 8 {
		return errors.New("密碼至少要 8 個字元")
	}
	return auth.RunInitFromReader(strings.NewReader(password), path, "")
}

func printConfig(root string) error {
	dump, err := exec.Command("ubus", "call", "network.interface", "dump").Output()
	if err != nil {
		return fmt.Errorf("ubus: %w", err)
	}
	cfg, err := detect(root, dump)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(cfg)
}

func printCheck(root, data string) error {
	cfg, err := loadConfig(filepath.Join(data, "lite.json"))
	if err != nil {
		return err
	}
	s := newSampler(root, cfg, &aliasStore{})
	s.pingAll()
	s.Snapshot()
	time.Sleep(liveEvery + 100*time.Millisecond)
	st := s.Snapshot()
	online := 0
	for _, d := range st.Devices {
		if d.Online {
			online++
		}
	}
	yes := map[bool]string{true: "正常", false: "未連線"}
	fmt.Printf("路由器：%s，%s\n", st.System.Model, st.System.Version)
	for _, w := range st.WANs {
		latency := "沒有回應"
		if w.LatencyMs != nil {
			latency = fmt.Sprintf("%.1f ms", *w.LatencyMs)
		}
		fmt.Printf("外網 %s（%s）：%s，延遲 %s，網速計數 %s\n", w.Name, w.Device, yes[w.Up], latency, map[bool]string{true: "可讀", false: "讀不到"}[w.UpBps != nil])
	}
	for _, p := range st.Ports {
		fmt.Printf("網路孔 %s：%s %d Mbps\n", p.Name, yes[p.Up], p.Speed)
	}
	fmt.Printf("裝置：%d 台在線，共 %d 台；連線數 %d\n", online, len(st.Devices), st.System.Connections)
	for _, n := range st.Notes {
		fmt.Println("注意：" + n)
	}
	if layout, err := openLayout(filepath.Join(data, "layout.json")); err == nil {
		printSwitches(newSwitchReader(root, cfg), layout.all())
	}
	fmt.Printf("本程式使用記憶體：%.1f MB；路由器可用：%.1f MB\n", float64(st.System.SelfMem)/(1<<20), float64(st.System.MemAvail)/(1<<20))
	return nil
}

func serve(root, data, static string) error {
	cfg, err := loadConfig(filepath.Join(data, "lite.json"))
	if err != nil {
		return err
	}
	aliases, err := openAliases(filepath.Join(data, "aliases.json"))
	if err != nil {
		return fmt.Errorf("aliases.json: %w", err)
	}
	layout, err := openLayout(filepath.Join(data, "layout.json"))
	if err != nil {
		return fmt.Errorf("layout.json: %w", err)
	}
	host, _, _ := net.SplitHostPort(cfg.Listen)
	cert, err := loadCert(filepath.Join(data, "console.pem"), host)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(data, "auth.json")); err != nil {
		log.Print("還沒有控制台密碼，請在安裝檔的資料夾執行 sh install.sh password")
	}
	protectRouter()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	s := &server{cfg: cfg, auth: auth.NewManager(data), sampler: newSampler(root, cfg, aliases), aliases: aliases, layout: layout, static: static, reader: newSwitchReader(root, cfg)}
	go s.sampler.background(ctx)
	listener, err := net.Listen("tcp4", cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           s.handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
		// Browsers abort the handshake on every visit until the certificate is trusted.
		ErrorLog: log.New(io.Discard, "", 0),
	}
	go func() {
		defer sysx.RecoverTask("shutdown")
		<-ctx.Done()
		quit, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(quit)
	}()
	log.Printf("homelab-lite %s on https://%s", Version, cfg.Listen)
	err = srv.Serve(tls.NewListener(newGate(listener, cfg), &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
