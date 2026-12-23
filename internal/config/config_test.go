package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOverlayAndSaveLocal(t *testing.T) {
	dir := t.TempDir()

	baseJSON := `{
  "http_api": { "bind": "127.0.0.1", "port": 9191, "cors_allowed_origins": ["http://127.0.0.1:9191"] },
  "tcp_bridge": { "enabled": true, "bind": "0.0.0.0", "idle_timeout_ms": 2000, "allowed_ips": ["192.168.1.0/24"], "mappings": [] }
}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(baseJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	localJSON := `{
  "http_api": { "cors_allowed_origins": ["https://lis.example.com"] },
  "tcp_bridge": { "mappings": [{"port": 9100, "printer": "EPSON LX-310", "label": "Loket", "enabled": true}] }
}`
	if err := os.WriteFile(filepath.Join(dir, "config.local.json"), []byte(localJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := Load(dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	got := mgr.Get()
	if got.HTTPAPI.Port != 9191 {
		t.Fatalf("expected port 9191, got %d", got.HTTPAPI.Port)
	}
	if len(got.HTTPAPI.CORSAllowedOrigins) != 1 || got.HTTPAPI.CORSAllowedOrigins[0] != "https://lis.example.com" {
		t.Fatalf("unexpected CORS origins: %+v", got.HTTPAPI.CORSAllowedOrigins)
	}
	if len(got.TCPBridge.Mappings) != 1 || got.TCPBridge.Mappings[0].Printer != "EPSON LX-310" {
		t.Fatalf("unexpected TCP mappings: %+v", got.TCPBridge.Mappings)
	}

	// SaveLocal must persist cleanly and reject duplicate ports
	got.TCPBridge.Mappings = append(got.TCPBridge.Mappings, TCPMapping{
		Port:    9100,
		Printer: "Duplicate Printer",
		Enabled: true,
	})
	if err := mgr.SaveLocal(got); err == nil {
		t.Fatalf("expected error on duplicate TCP port")
	}

	got.TCPBridge.Mappings[1].Port = 9101
	if err := mgr.SaveLocal(got); err != nil {
		t.Fatalf("SaveLocal failed: %v", err)
	}

	mgr2, err := Load(dir)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if len(mgr2.Get().TCPBridge.Mappings) != 2 {
		t.Fatalf("expected 2 saved mappings, got %d", len(mgr2.Get().TCPBridge.Mappings))
	}
}

func TestIsIPAllowed(t *testing.T) {
	rules := []string{"192.168.10.0/24", "10.0.0.5"}

	if !IsIPAllowed("127.0.0.1:54321", rules) {
		t.Error("loopback should always be allowed")
	}
	if !IsIPAllowed("192.168.10.42:12345", rules) {
		t.Error("CIDR match should be allowed")
	}
	if !IsIPAllowed("10.0.0.5:9999", rules) {
		t.Error("exact IP match should be allowed")
	}
	if IsIPAllowed("192.168.11.42:12345", rules) {
		t.Error("non-matching IP should be denied")
	}
}

func TestMatchCORSOrigin(t *testing.T) {
	allowed := []string{"https://lis.rs.id", "https://*.klinik.co.id"}

	if got, ok := MatchCORSOrigin("https://lis.rs.id", allowed, 9191); !ok || got != "https://lis.rs.id" {
		t.Errorf("exact origin should match, got %q %v", got, ok)
	}
	if got, ok := MatchCORSOrigin("https://lab.klinik.co.id", allowed, 9191); !ok || got != "https://lab.klinik.co.id" {
		t.Errorf("wildcard subdomain should match, got %q %v", got, ok)
	}
	if _, ok := MatchCORSOrigin("https://evil.example.com", allowed, 9191); ok {
		t.Error("unlisted origin should be blocked")
	}
	if _, ok := MatchCORSOrigin("http://127.0.0.1:9191", nil, 9191); !ok {
		t.Error("local dashboard origin should always be allowed")
	}
}
