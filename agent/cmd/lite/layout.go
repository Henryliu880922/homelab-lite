package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
)

// Switch is what the user says about a switch behind a socket of the router. The router
// cannot see inside it, so the places of networks and devices are entered on the page.
type Switch struct {
	Name     string         `json:"name"`
	Ports    int            `json:"ports"`
	Networks map[string]int `json:"networks"` // socket of the switch by network name
	Devices  map[string]int `json:"devices"`  // by MAC, stronger than the network
	Uplink   int            `json:"uplink"`   // socket the router is on, 0 if not told
	// Address and Community are set when the switch is to be asked over SNMP (read-only).
	Address   string `json:"address,omitempty"`
	Community string `json:"community,omitempty"`
}

// layoutStore keeps the switches by router socket, in layout.json.
type layoutStore struct {
	mu       sync.Mutex
	path     string
	switches map[string]Switch
}

func openLayout(path string) (*layoutStore, error) {
	s := &layoutStore{path: path, switches: map[string]Switch{}}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal(raw, &s.switches)
}

// all returns the current map. set replaces it as a whole, so readers may keep it.
func (s *layoutStore) all() map[string]Switch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.switches
}

// public is all without the community strings, which never leave the router.
func (s *layoutStore) public() map[string]Switch {
	out := map[string]Switch{}
	for port, sw := range s.all() {
		sw.Community = ""
		out[port] = sw
	}
	return out
}

// set stores the switch behind port. nil removes it.
func (s *layoutStore) set(port string, sw *Switch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make(map[string]Switch, len(s.switches)+1)
	for k, v := range s.switches {
		next[k] = v
	}
	if sw == nil {
		delete(next, port)
	} else {
		next[port] = *sw
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := sysx.Replace(s.path, raw, 0o600, true); err != nil {
		return err
	}
	s.switches = next
	return nil
}

// markSwitches gives a switch that is also in the device list its own name. The list may be
// shared with other requests, so it is copied first.
func markSwitches(list []Device, switches map[string]Switch) []Device {
	out := slices.Clone(list)
	for _, sw := range switches {
		for i := range out {
			if d := &out[i]; sw.Address != "" && d.IP == sw.Address {
				d.Switch = true
				if d.Name == "" || d.Announced {
					d.Name = sw.Name
				}
			}
		}
	}
	return out
}

var errSwitch = errors.New("invalid switch")

// clean checks what came from the page and returns it in stored form.
func (sw Switch) clean(cfg *Config) (*Switch, error) {
	out := &Switch{Name: cleanName(sw.Name), Ports: sw.Ports, Uplink: sw.Uplink, Networks: map[string]int{}, Devices: map[string]int{}}
	if utf8.RuneCountInString(out.Name) > 40 || sw.Ports < 2 || sw.Ports > 64 || sw.Uplink < 0 || sw.Uplink > sw.Ports || len(sw.Devices) > 256 {
		return nil, errSwitch
	}
	var err error
	if out.Address, err = switchAddress(cfg, sw.Address); err != nil {
		return nil, err
	}
	if out.Address != "" {
		out.Community = sw.Community
		if len(sw.Community) > 64 || strings.ContainsFunc(sw.Community, func(r rune) bool { return r <= ' ' || r > '~' }) {
			return nil, errSwitch
		}
	}
	for name, n := range sw.Networks {
		known := slices.ContainsFunc(cfg.Networks, func(x Network) bool { return x.Name == name })
		if !known || n < 1 || n > sw.Ports {
			return nil, errSwitch
		}
		out.Networks[name] = n
	}
	for raw, n := range sw.Devices {
		mac := normMAC(raw)
		if mac == "" || n < 1 || n > sw.Ports {
			return nil, errSwitch
		}
		out.Devices[mac] = n
	}
	return out, nil
}

func (s *server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Port   string  `json:"port"`
		Switch *Switch `json:"switch"`
	}
	if err := httpx.DecodeJSONBody(w, r, &body, maxBody); err != nil {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeInvalidJSON, "請求格式錯誤")
		return
	}
	var err error
	if !slices.Contains(s.cfg.Ports, body.Port) {
		err = errSwitch
	} else if body.Switch != nil {
		// The page never gets the community string back, so an empty one means unchanged.
		if body.Switch.Community == "" {
			body.Switch.Community = s.layout.all()[body.Port].Community
		}
		if body.Switch, err = body.Switch.clean(s.cfg); err == nil && body.Switch.Address != "" && body.Switch.Community == "" {
			err = errSwitch
		}
	}
	if err != nil {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "交換器的設定不正確")
		return
	}
	if err := s.layout.set(body.Port, body.Switch); err != nil {
		httpx.WriteAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "交換器的設定沒有存起來")
		return
	}
	httpx.WriteJSON(w, map[string]any{"ok": true})
}
