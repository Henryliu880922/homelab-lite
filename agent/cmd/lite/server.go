package main

import (
	"compress/gzip"
	"encoding/json"
	"log"
	"net/http"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
)

// aliasStore keeps the names given on the page.
type aliasStore struct {
	mu    sync.Mutex
	path  string
	names map[string]string
}

func openAliases(path string) (*aliasStore, error) {
	s := &aliasStore{path: path, names: map[string]string{}}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(raw, &s.names)
}

func (s *aliasStore) all() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.names))
	for k, v := range s.names {
		out[k] = v
	}
	return out
}

const maxAliases = 512

func (s *aliasStore) set(mac, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]string, len(s.names)+1)
	for k, v := range s.names {
		next[k] = v
	}
	if name == "" {
		delete(next, mac)
	} else {
		if _, ok := next[mac]; !ok && len(next) >= maxAliases {
			return os.ErrInvalid
		}
		next[mac] = name
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := sysx.Replace(s.path, raw, 0o600, true); err != nil {
		return err
	}
	s.names = next
	return nil
}

type server struct {
	cfg     *Config
	auth    *auth.Manager
	sampler *Sampler
	aliases *aliasStore
	layout  *layoutStore
	static  string
	reader  *switchReader
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	deps := auth.Deps{}
	mux.HandleFunc("/api/v1/auth/status", func(w http.ResponseWriter, r *http.Request) { s.auth.HandleStatus(w, r, deps) })
	mux.HandleFunc("/api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) { s.auth.HandleLogin(w, r, deps) })
	mux.HandleFunc("/api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) { s.auth.HandleLogout(w, r, deps) })
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, map[string]any{"ok": true, "version": Version})
	})
	mux.HandleFunc("GET /api/v1/lite/state", func(w http.ResponseWriter, r *http.Request) {
		st := s.sampler.Snapshot()
		st.Switches = s.layout.public()
		st.Devices = markSwitches(st.Devices, st.Switches)
		st.SwitchLive = s.reader.view(s.layout.all())
		writeZipped(w, r, st)
	})
	mux.HandleFunc("GET /api/v1/lite/history", func(w http.ResponseWriter, r *http.Request) {
		recent, day := s.sampler.history()
		writeZipped(w, r, map[string]any{"recent": recent, "day": day, "bucketSec": bucketLength})
	})
	mux.HandleFunc("POST /api/v1/lite/alias", s.handleAlias)
	mux.HandleFunc("POST /api/v1/lite/switch", s.handleSwitch)
	mux.HandleFunc("/", s.handleStatic)
	return s.guard(s.auth.Middleware(mux, deps))
}

const maxBody = 16 << 10

// guard admits only the console networks, the console's own address and same-origin writes.
func (s *server) guard(next http.Handler) http.Handler {
	origin := "https://" + s.cfg.Listen
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !containsAddr(s.cfg.console, peer.Addr().Unmap()) {
			httpx.WriteAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "這個網路不能開啟控制台")
			return
		}
		if r.Host != s.cfg.Listen {
			httpx.WriteAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "unrecognized console host")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("Origin") != origin {
				httpx.WriteAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "cross-origin request blocked")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		// The speed test runs in the browser, against Cloudflare. The router takes no part in it.
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; connect-src 'self' https://speed.cloudflare.com; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		// The connection comes straight from the browser. Forwarding headers can only be made up.
		r.Header.Del("X-Forwarded-For")
		r.Header.Del("X-Forwarded-Proto")
		next.ServeHTTP(w, r)
	})
}

func cleanName(name string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
}

func (s *server) handleAlias(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MAC  string `json:"mac"`
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSONBody(w, r, &body, 4096); err != nil {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeInvalidJSON, "請求格式錯誤")
		return
	}
	mac := normMAC(body.MAC)
	name := cleanName(body.Name)
	if mac == "" || utf8.RuneCountInString(name) > 40 {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "名稱最多 40 個字")
		return
	}
	if err := s.aliases.set(mac, name); err != nil {
		log.Printf("alias: %v", err)
		httpx.WriteAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "名稱沒有存起來")
		return
	}
	httpx.WriteJSON(w, map[string]any{"ok": true})
}

func writeZipped(w http.ResponseWriter, r *http.Request, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		_ = json.NewEncoder(w).Encode(v)
		return
	}
	h.Set("Content-Encoding", "gzip")
	gz := zippers.Get().(*gzip.Writer)
	defer zippers.Put(gz)
	gz.Reset(w)
	_ = json.NewEncoder(gz).Encode(v)
	_ = gz.Close()
}

var zippers = sync.Pool{New: func() any {
	gz, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return gz
}}

var contentTypes = map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8", ".svg": "image/svg+xml"}

// handleStatic serves the build. Text files are stored compressed to save flash and work.
func (s *server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	name := path.Clean("/" + r.URL.Path)
	if name == "/" {
		name = "/index.html"
	}
	kind, ok := contentTypes[path.Ext(name)]
	if !ok || strings.Contains(name, "/.") {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.Join(s.static, filepath.FromSlash(name)+".gz"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "no-cache")
	if strings.HasPrefix(name, "/assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		http.ServeContent(w, r, "", info.ModTime(), f)
		return
	}
	httpx.WriteAPIError(w, http.StatusNotAcceptable, httpx.CodeBadRequest, "gzip required")
}
