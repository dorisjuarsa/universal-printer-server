package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOverlayAndSaveLocal(t *testing.T) {
	dir := t.TempDir()

	baseJSON := `{
  "http_api": { "bind": "127.0.0.1", "port": 9191, "cors_allowed_origins": [] },
  "tcp_bridge": { "enabled": true, "bind": "0.0.0.0", "idle_timeout_ms": 2000, "allowed_ips": [], "mappings": [] }
}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(baseJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	localJSON := `{
  "http_api": {
    "cors_allowed_origins": ["https://lis.example.com"],
    "profiles": [{"alias": "label", "target_type": "spooler", "target": "Zebra ZD220", "protocol": "ZPL"}]
  },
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
	if prof, ok := got.ResolveProfile("LABEL"); !ok || prof.Target != "Zebra ZD220" {
		t.Fatalf("expected profile 'label' -> Zebra ZD220, got %+v %v", prof, ok)
	}
	if len(got.TCPBridge.Mappings) != 1 || got.TCPBridge.Mappings[0].Printer != "EPSON LX-310" {
		t.Fatalf("unexpected TCP mappings: %+v", got.TCPBridge.Mappings)
	}

	// Duplicate TCP ports must be rejected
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
}

func TestIsIPAllowed(t *testing.T) {
	// Empty whitelist delegates filtering to OS Firewall -> allows all
	if !IsIPAllowed("192.168.50.10:12345", nil) {
		t.Error("empty IP whitelist should allow all LAN IPs (delegated to OS Firewall)")
	}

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
		t.Error("non-matching IP should be denied when explicit rules are set")
	}
}

func TestMatchCORSOrigin(t *testing.T) {
	// Empty whitelist -> zero-config mode allows any origin for print endpoints
	if got, ok := MatchCORSOrigin("https://any-lis.cloudflare.id", nil, 9191); !ok || got != "https://any-lis.cloudflare.id" {
		t.Errorf("empty CORS whitelist should allow any origin, got %q %v", got, ok)
	}

	allowed := []string{"https://lis.rs.id", "https://*.klinik.co.id"}
	if got, ok := MatchCORSOrigin("https://lis.rs.id", allowed, 9191); !ok || got != "https://lis.rs.id" {
		t.Errorf("exact origin should match, got %q %v", got, ok)
	}
	if got, ok := MatchCORSOrigin("https://lab.klinik.co.id", allowed, 9191); !ok || got != "https://lab.klinik.co.id" {
		t.Errorf("wildcard subdomain should match, got %q %v", got, ok)
	}
	if _, ok := MatchCORSOrigin("https://evil.example.com", allowed, 9191); ok {
		t.Error("unlisted origin should be blocked when explicit whitelist is configured")
	}
	if _, ok := MatchCORSOrigin("http://127.0.0.1:9191", allowed, 9191); !ok {
		t.Error("local dashboard origin should always be allowed")
	}
}
