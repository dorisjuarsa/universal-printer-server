package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/dorisjuarsa/universal-printer-server/internal/audit"
	"github.com/dorisjuarsa/universal-printer-server/internal/config"
	"github.com/dorisjuarsa/universal-printer-server/internal/spooler"
	"github.com/dorisjuarsa/universal-printer-server/internal/tcpbridge"
	"github.com/dorisjuarsa/universal-printer-server/internal/transport"
	"github.com/dorisjuarsa/universal-printer-server/internal/updater"
	"github.com/dorisjuarsa/universal-printer-server/internal/webui"
)

type mockSpooler struct {
	mu      sync.Mutex
	writes  [][]byte
	targets []string
}

func (m *mockSpooler) ListPrinters() ([]spooler.PrinterInfo, error) {
	return []spooler.PrinterInfo{
		{Name: "Zebra ZD220 (USB)", Port: "USB001", Status: "Online", Online: true, IsDefault: true, IsVirtual: false},
		{Name: "Microsoft Print to PDF", Port: "PORTPROMPT:", Status: "Online", Online: true, IsVirtual: true},
	}, nil
}

func (m *mockSpooler) WriteRaw(printerName, _ string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := append([]byte(nil), data...)
	m.writes = append(m.writes, cp)
	m.targets = append(m.targets, printerName)
	return nil
}

func newTestServer(t *testing.T, corsOrigins []string) (*httptest.Server, *mockSpooler) {
	t.Helper()
	dir := t.TempDir()
	mgr, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mgr.Get()
	cfg.HTTPAPI.CORSAllowedOrigins = corsOrigins
	cfg.HTTPAPI.Profiles = []config.PrinterProfile{
		{Alias: "default", TargetType: "spooler", Target: "Zebra ZD220 (USB)", Protocol: "RAW"},
		{Alias: "label", TargetType: "spooler", Target: "Zebra ZD220 (USB)", Protocol: "ZPL"},
	}
	if err := mgr.SaveLocal(cfg); err != nil {
		t.Fatal(err)
	}

	mock := &mockSpooler{}
	locker := spooler.NewKeyedLocker()
	router := transport.NewRouter(spooler.NewQueued(mock, locker), locker)
	auditLog := audit.New("", 100)
	bridge := tcpbridge.New(router, auditLog)
	checker := updater.New("1.0.1", "http://127.0.0.1:1/unused")

	apiSrv := New(mgr, router, bridge, auditLog, checker, webui.FS(), nil)
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(func() {
		bridge.Stop()
		ts.Close()
	})
	return ts, mock
}

func TestCloudflareCORSZeroConfigAndLocalConfigGuard(t *testing.T) {
	// Empty CORS whitelist -> allows any Web LIS origin to print, but blocks cross-origin PUT /api/config
	ts, mock := newTestServer(t, nil)

	reqOpt, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/print/raw", nil)
	reqOpt.Header.Set("Origin", "https://any-lis.cloudflare.id")
	reqOpt.Header.Set("Access-Control-Request-Private-Network", "true")
	respOpt, err := http.DefaultClient.Do(reqOpt)
	if err != nil {
		t.Fatal(err)
	}
	respOpt.Body.Close()
	if respOpt.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", respOpt.StatusCode)
	}
	if respOpt.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Fatalf("expected PNA header true")
	}
	if respOpt.Header.Get("Access-Control-Allow-Origin") != "https://any-lis.cloudflare.id" {
		t.Fatalf("unexpected Allow-Origin: %q", respOpt.Header.Get("Access-Control-Allow-Origin"))
	}

	// Cross-origin print using alias "label" succeeds
	reqPrint, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/print/raw", bytes.NewBufferString(`{"target":"label","data":"^XA^FDALIAS-OK^FS^XZ"}`))
	reqPrint.Header.Set("Content-Type", "application/json")
	reqPrint.Header.Set("Origin", "https://any-lis.cloudflare.id")
	respPrint, err := http.DefaultClient.Do(reqPrint)
	if err != nil {
		t.Fatal(err)
	}
	respPrint.Body.Close()
	if respPrint.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for alias print, got %d", respPrint.StatusCode)
	}
	if len(mock.targets) != 1 || mock.targets[0] != "Zebra ZD220 (USB)" {
		t.Fatalf("expected alias 'label' to resolve to Zebra ZD220 (USB), got %+v", mock.targets)
	}

	// Cross-origin attempt to modify config MUST be blocked (403)
	reqCfg, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/config", bytes.NewBufferString(`{}`))
	reqCfg.Header.Set("Content-Type", "application/json")
	reqCfg.Header.Set("Origin", "https://any-lis.cloudflare.id")
	respCfg, err := http.DefaultClient.Do(reqCfg)
	if err != nil {
		t.Fatal(err)
	}
	respCfg.Body.Close()
	if respCfg.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin PUT /api/config, got %d", respCfg.StatusCode)
	}
}

func TestExplicitCORSWhitelist(t *testing.T) {
	ts, _ := newTestServer(t, []string{"https://lis.cloudflare-app.id"})

	reqBad, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/print/raw", nil)
	reqBad.Header.Set("Origin", "https://unknown-site.example")
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unlisted origin when whitelist is set, got %d", respBad.StatusCode)
	}
}

func TestPrintRawSpoolerBase64AndTCPRelay(t *testing.T) {
	ts, mock := newTestServer(t, nil)

	// 1. Default profile (empty target) with copies=2
	bodyZPL := `{"encoding":"text","copies":2,"data":"^XA^FDLAB1^FS^XZ"}`
	resp, err := http.Post(ts.URL+"/api/print/raw", "application/json", bytes.NewBufferString(bodyZPL))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(raw))
	}
	if len(mock.writes) != 2 {
		t.Fatalf("expected 2 writes for copies=2, got %d", len(mock.writes))
	}

	// 2. Spooler ESC/POS base64 binary
	escpos := []byte{0x1B, 0x40, 'O', 'K', 0x0A, 0x1D, 0x56, 0x42, 0x00}
	b64 := base64.StdEncoding.EncodeToString(escpos)
	payload, _ := json.Marshal(map[string]any{
		"target_type": "spooler",
		"target":      "Zebra ZD220 (USB)",
		"protocol":    "ESCPOS",
		"encoding":    "base64",
		"data":        b64,
	})
	resp2, err := http.Post(ts.URL+"/api/print/raw", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for base64 ESC/POS, got %d", resp2.StatusCode)
	}
	if !bytes.Equal(mock.writes[2], escpos) {
		t.Fatalf("decoded ESC/POS bytes mismatch")
	}

	// 3. LAN TCP Relay from HTTP API to remote TCP 9100 receiver
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	receivedCh := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		b, _ := io.ReadAll(c)
		receivedCh <- b
	}()

	relayPayload, _ := json.Marshal(map[string]any{
		"target_type": "tcp",
		"target":      ln.Addr().String(),
		"protocol":    "ZPL",
		"encoding":    "text",
		"data":        "^XA^FDRELAY-OK^FS^XZ",
	})
	resp3, err := http.Post(ts.URL+"/api/print/raw", "application/json", bytes.NewReader(relayPayload))
	if err != nil {
		t.Fatal(err)
	}
	resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for TCP relay, got %d", resp3.StatusCode)
	}

	gotRelay := <-receivedCh
	if string(gotRelay) != "^XA^FDRELAY-OK^FS^XZ" {
		t.Fatalf("unexpected TCP relay payload: %q", string(gotRelay))
	}
}
