package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Config represents the merged configuration from config.json and config.local.json.
type Config struct {
	HTTPAPI   HTTPAPIConfig   `json:"http_api"`
	TCPBridge TCPBridgeConfig `json:"tcp_bridge"`
	Logging   LoggingConfig   `json:"logging"`
}

// PrinterProfile maps a logical API alias (e.g. "default", "label", "struk", "dokumen")
// to a concrete local printer, Bluetooth/Serial COM port, or LAN TCP Relay target.
type PrinterProfile struct {
	Alias      string `json:"alias"`
	TargetType string `json:"target_type"` // "spooler", "serial", "tcp"
	Target     string `json:"target"`
	Protocol   string `json:"protocol"` // "ZPL", "TSPL", "ESCPOS", "ESCP", "RAW"
	BaudRate   int    `json:"baud_rate,omitempty"`
}

// HTTPAPIConfig configures the local HTTP JSON Print API & Embedded Web UI.
type HTTPAPIConfig struct {
	Bind               string           `json:"bind"`
	Port               int              `json:"port"`
	APIKey             string           `json:"api_key"`
	CORSAllowedOrigins []string         `json:"cors_allowed_origins"` // Empty = allow all origins for print API
	Profiles           []PrinterProfile `json:"profiles"`
}

// TCPBridgeConfig configures the RAW TCP 9100+ Print Server.
type TCPBridgeConfig struct {
	Enabled       bool         `json:"enabled"`
	Bind          string       `json:"bind"`
	IdleTimeoutMs int          `json:"idle_timeout_ms"`
	AllowedIPs    []string     `json:"allowed_ips"` // Empty = delegated to OS Firewall / LAN
	Mappings      []TCPMapping `json:"mappings"`
}

// TCPMapping binds a TCP port (e.g. 9100) to a local OS printer or serial port.
type TCPMapping struct {
	Port    int    `json:"port"`
	Printer string `json:"printer"`
	Label   string `json:"label"`
	Enabled bool   `json:"enabled"`
}

// LoggingConfig configures audit log storage.
type LoggingConfig struct {
	Dir              string `json:"dir"`
	MaxMemoryEntries int    `json:"max_memory_entries"`
}

// DefaultProfiles returns standard logical aliases for Web LIS / office print APIs.
func DefaultProfiles() []PrinterProfile {
	return []PrinterProfile{
		{Alias: "default", TargetType: "spooler", Target: "", Protocol: "RAW"},
		{Alias: "label", TargetType: "spooler", Target: "", Protocol: "ZPL"},
		{Alias: "struk", TargetType: "spooler", Target: "", Protocol: "ESCPOS"},
		{Alias: "dokumen", TargetType: "spooler", Target: "", Protocol: "RAW"},
	}
}

// DefaultConfig returns clean default settings safe for public repositories.
func DefaultConfig() Config {
	return Config{
		HTTPAPI: HTTPAPIConfig{
			Bind:               "127.0.0.1",
			Port:               9191,
			APIKey:             "",
			CORSAllowedOrigins: []string{},
			Profiles:           DefaultProfiles(),
		},
		TCPBridge: TCPBridgeConfig{
			Enabled:       true,
			Bind:          "0.0.0.0",
			IdleTimeoutMs: 2000,
			AllowedIPs:    []string{},
			Mappings:      []TCPMapping{},
		},
		Logging: LoggingConfig{
			Dir:              "logs",
			MaxMemoryEntries: 500,
		},
	}
}

// Manager provides thread-safe access to the loaded configuration and persists
// local overrides strictly to config.local.json.
type Manager struct {
	mu        sync.RWMutex
	basePath  string
	localPath string
	cfg       Config
}

// Load reads config.json (if present) and overlays config.local.json (if present).
func Load(baseDir string) (*Manager, error) {
	m := &Manager{
		basePath:  filepath.Join(baseDir, "config.json"),
		localPath: filepath.Join(baseDir, "config.local.json"),
		cfg:       DefaultConfig(),
	}

	if err := m.Reload(); err != nil {
		return nil, err
	}
	return m, nil
}

// Reload re-reads config.json and config.local.json from disk.
func (m *Manager) Reload() error {
	cfg := DefaultConfig()

	if err := overlayFile(m.basePath, &cfg); err != nil {
		return fmt.Errorf("load %s: %w", m.basePath, err)
	}
	if err := overlayFile(m.localPath, &cfg); err != nil {
		return fmt.Errorf("load %s: %w", m.localPath, err)
	}

	sanitize(&cfg)
	if err := Validate(cfg); err != nil {
		return err
	}

	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
	return nil
}

func overlayFile(path string, target *Config) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return json.Unmarshal(raw, target)
}

func sanitize(cfg *Config) {
	cfg.HTTPAPI.Bind = strings.TrimSpace(cfg.HTTPAPI.Bind)
	if cfg.HTTPAPI.Bind == "" {
		cfg.HTTPAPI.Bind = "127.0.0.1"
	}
	if cfg.HTTPAPI.Port <= 0 {
		cfg.HTTPAPI.Port = 9191
	}
	cfg.HTTPAPI.CORSAllowedOrigins = cleanStringSlice(cfg.HTTPAPI.CORSAllowedOrigins)

	if cfg.HTTPAPI.Profiles == nil {
		cfg.HTTPAPI.Profiles = DefaultProfiles()
	} else {
		seenAlias := make(map[string]struct{}, len(cfg.HTTPAPI.Profiles))
		cleaned := make([]PrinterProfile, 0, len(cfg.HTTPAPI.Profiles))
		for _, p := range cfg.HTTPAPI.Profiles {
			alias := strings.ToLower(strings.TrimSpace(p.Alias))
			if alias == "" {
				continue
			}
			if _, dup := seenAlias[alias]; dup {
				continue
			}
			seenAlias[alias] = struct{}{}
			tt := strings.ToLower(strings.TrimSpace(p.TargetType))
			if tt == "" {
				tt = "spooler"
			}
			proto := strings.ToUpper(strings.TrimSpace(p.Protocol))
			if proto == "" {
				proto = "RAW"
			}
			cleaned = append(cleaned, PrinterProfile{
				Alias:      alias,
				TargetType: tt,
				Target:     strings.TrimSpace(p.Target),
				Protocol:   proto,
				BaudRate:   p.BaudRate,
			})
		}
		cfg.HTTPAPI.Profiles = cleaned
	}

	cfg.TCPBridge.Bind = strings.TrimSpace(cfg.TCPBridge.Bind)
	if cfg.TCPBridge.Bind == "" {
		cfg.TCPBridge.Bind = "0.0.0.0"
	}
	if cfg.TCPBridge.IdleTimeoutMs < 200 {
		cfg.TCPBridge.IdleTimeoutMs = 2000
	}
	cfg.TCPBridge.AllowedIPs = cleanStringSlice(cfg.TCPBridge.AllowedIPs)
	if cfg.TCPBridge.Mappings == nil {
		cfg.TCPBridge.Mappings = []TCPMapping{}
	}
	for i := range cfg.TCPBridge.Mappings {
		cfg.TCPBridge.Mappings[i].Printer = strings.TrimSpace(cfg.TCPBridge.Mappings[i].Printer)
		cfg.TCPBridge.Mappings[i].Label = strings.TrimSpace(cfg.TCPBridge.Mappings[i].Label)
	}

	cfg.Logging.Dir = strings.TrimSpace(cfg.Logging.Dir)
	if cfg.Logging.Dir == "" {
		cfg.Logging.Dir = "logs"
	}
	if cfg.Logging.MaxMemoryEntries <= 0 {
		cfg.Logging.MaxMemoryEntries = 500
	}
}

func cleanStringSlice(items []string) []string {
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, s := range items {
		v := strings.TrimSpace(s)
		if v == "" {
			continue
		}
		if _, exists := seen[v]; exists {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// Validate checks port ranges, duplicate TCP mapping ports, profiles, and optional IP/CIDR syntax.
func Validate(cfg Config) error {
	if cfg.HTTPAPI.Port < 1 || cfg.HTTPAPI.Port > 65535 {
		return fmt.Errorf("port HTTP API tidak valid: %d", cfg.HTTPAPI.Port)
	}

	for _, p := range cfg.HTTPAPI.Profiles {
		switch p.TargetType {
		case "spooler", "serial", "tcp":
		default:
			return fmt.Errorf("target_type tidak valid untuk alias %q: %s", p.Alias, p.TargetType)
		}
	}

	usedPorts := make(map[int]struct{})
	for _, mp := range cfg.TCPBridge.Mappings {
		if mp.Port < 1 || mp.Port > 65535 {
			return fmt.Errorf("port TCP mapping tidak valid: %d", mp.Port)
		}
		if mp.Port == cfg.HTTPAPI.Port {
			return fmt.Errorf("port TCP %d bentrok dengan port HTTP API", mp.Port)
		}
		if _, dup := usedPorts[mp.Port]; dup {
			return fmt.Errorf("port TCP %d duplikat pada daftar mapping", mp.Port)
		}
		usedPorts[mp.Port] = struct{}{}
		if mp.Enabled && strings.TrimSpace(mp.Printer) == "" {
			return fmt.Errorf("nama printer wajib diisi untuk port TCP %d", mp.Port)
		}
	}

	for _, entry := range cfg.TCPBridge.AllowedIPs {
		if entry == "*" {
			continue
		}
		if strings.Contains(entry, "/") {
			if _, _, err := net.ParseCIDR(entry); err != nil {
				return fmt.Errorf("format CIDR tidak valid (%s): %w", entry, err)
			}
		} else if net.ParseIP(entry) == nil {
			return fmt.Errorf("format IP tidak valid: %s", entry)
		}
	}
	return nil
}

// Get returns a deep copy of the current configuration.
func (m *Manager) Get() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneConfig(m.cfg)
}

// ResolveProfile looks up a configured PrinterProfile by alias (case-insensitive).
// Only returns ok=true if the profile exists AND has a non-empty Target.
func (c Config) ResolveProfile(alias string) (PrinterProfile, bool) {
	key := strings.ToLower(strings.TrimSpace(alias))
	if key == "" {
		key = "default"
	}
	for _, p := range c.HTTPAPI.Profiles {
		if strings.ToLower(strings.TrimSpace(p.Alias)) == key && strings.TrimSpace(p.Target) != "" {
			return p, true
		}
	}
	return PrinterProfile{}, false
}

// SaveLocal validates and writes the updated configuration to config.local.json.
func (m *Manager) SaveLocal(next Config) error {
	sanitize(&next)
	if err := Validate(next); err != nil {
		return err
	}

	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmpPath := m.localPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return fmt.Errorf("gagal menulis %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, m.localPath); err != nil {
		_ = os.Remove(tmpPath)
		if werr := os.WriteFile(m.localPath, data, 0o644); werr != nil {
			return fmt.Errorf("gagal menyimpan %s: %w", m.localPath, werr)
		}
	}

	m.mu.Lock()
	m.cfg = cloneConfig(next)
	m.mu.Unlock()
	return nil
}

// LocalPath returns the path to config.local.json.
func (m *Manager) LocalPath() string {
	return m.localPath
}

func cloneConfig(c Config) Config {
	out := c
	out.HTTPAPI.CORSAllowedOrigins = append([]string(nil), c.HTTPAPI.CORSAllowedOrigins...)
	out.HTTPAPI.Profiles = append([]PrinterProfile(nil), c.HTTPAPI.Profiles...)
	out.TCPBridge.AllowedIPs = append([]string(nil), c.TCPBridge.AllowedIPs...)
	out.TCPBridge.Mappings = append([]TCPMapping(nil), c.TCPBridge.Mappings...)
	return out
}

// IsIPAllowed checks whether remoteAddr (IP or host:port) matches the optional IP whitelist.
// When allowed is empty (default), access control is delegated to the OS Firewall / LAN and all IPs are allowed.
func IsIPAllowed(remoteAddr string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	for _, rule := range allowed {
		r := strings.TrimSpace(rule)
		if r == "" {
			continue
		}
		if r == "*" {
			return true
		}
		if strings.Contains(r, "/") {
			_, cidr, err := net.ParseCIDR(r)
			if err == nil && cidr.Contains(ip) {
				return true
			}
			continue
		}
		if ruleIP := net.ParseIP(r); ruleIP != nil && ruleIP.Equal(ip) {
			return true
		}
	}
	return false
}

// MatchCORSOrigin checks whether an HTTP Origin header is permitted.
// When allowed is empty (default), all origins are permitted for print endpoints (zero-config mode).
// Local dashboard origins on apiPort are always permitted.
func MatchCORSOrigin(origin string, allowed []string, apiPort int) (string, bool) {
	o := strings.TrimSpace(origin)
	if o == "" {
		return "", false
	}
	if len(allowed) == 0 {
		return o, true
	}
	lowerO := strings.ToLower(strings.TrimRight(o, "/"))

	local1 := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	local2 := fmt.Sprintf("http://localhost:%d", apiPort)
	if lowerO == local1 || lowerO == local2 {
		return o, true
	}

	for _, rule := range allowed {
		r := strings.ToLower(strings.TrimRight(strings.TrimSpace(rule), "/"))
		if r == "" {
			continue
		}
		if r == "*" {
			return o, true
		}
		if r == lowerO {
			return o, true
		}
		if strings.Contains(r, "://*.") {
			parts := strings.SplitN(r, "://*.", 2)
			schemePrefix := parts[0] + "://"
			suffix := "." + parts[1]
			if strings.HasPrefix(lowerO, schemePrefix) && strings.HasSuffix(lowerO, suffix) {
				hostPart := strings.TrimPrefix(lowerO, schemePrefix)
				if len(hostPart) > len(suffix) && !strings.Contains(hostPart, "/") {
					return o, true
				}
			}
		}
	}
	return "", false
}
