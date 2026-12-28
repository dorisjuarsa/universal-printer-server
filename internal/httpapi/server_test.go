package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func TestLANConnectPortalAndLoopbackGuard(t *testing.T) {
	dir := t.TempDir()
	driversDir := filepath.Join(dir, "drivers")
	if err := os.MkdirAll(driversDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Pre-packaged fake driver zip for custom override test
	if err := os.WriteFile(filepath.Join(driversDir, "Zebra ZD220 (USB).zip"), []byte("PK\x03\x04FAKEZIPDATA"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	mock := &mockSpooler{}
	locker := spooler.NewKeyedLocker()
	router := transport.NewRouter(spooler.NewQueued(mock, locker), locker)
	auditLog := audit.New("", 100)
	bridge := tcpbridge.New(router, auditLog)
	bridge.Start(config.TCPBridgeConfig{
		Enabled: true,
		Bind:    "127.0.0.1",
		Mappings: []config.TCPMapping{
			{Port: freePort, Printer: "Zebra ZD220 (USB)", Label: "LAB ZEBRA", Enabled: true},
		},
	})
	defer bridge.Stop()

	apiSrv := New(mgr, router, bridge, auditLog, updater.New("1.0.6", "http://127.0.0.1:1/unused"), webui.FS(), nil)
	apiSrv.SetDriversDir(driversDir)
	handler := apiSrv.Handler()

	// 1. Non-loopback LAN client visiting "/" gets Client Connect Portal (NOT Admin Dashboard)
	reqPortal := httptest.NewRequest(http.MethodGet, "http://192.168.18.101:9191/", nil)
	reqPortal.RemoteAddr = "192.168.18.55:54321"
	recPortal := httptest.NewRecorder()
	handler.ServeHTTP(recPortal, reqPortal)
	if recPortal.Code != http.StatusOK || !strings.Contains(recPortal.Body.String(), "Portal Koneksi Printer Kantor") {
		t.Fatalf("expected Portal Connect HTML for LAN client, got %d", recPortal.Code)
	}

	// 2. Non-loopback LAN client trying to access Admin /api/config MUST be blocked (403)
	reqAdmin := httptest.NewRequest(http.MethodGet, "http://192.168.18.101:9191/api/config", nil)
	reqAdmin.RemoteAddr = "192.168.18.55:54321"
	recAdmin := httptest.NewRecorder()
	handler.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for LAN client accessing /api/config, got %d", recAdmin.Code)
	}

	// 3. Non-loopback LAN client can fetch /connect/script/{port}.ps1, .bat, and driver .zip
	reqPS1 := httptest.NewRequest(http.MethodGet, "http://192.168.18.101:9191/connect/script/"+strconv.Itoa(freePort)+".ps1", nil)
	reqPS1.RemoteAddr = "192.168.18.55:54321"
	recPS1 := httptest.NewRecorder()
	handler.ServeHTTP(recPS1, reqPS1)
	if recPS1.Code != http.StatusOK {
		t.Fatalf("expected 200 for .ps1, got %d: %s", recPS1.Code, recPS1.Body.String())
	}
	psBody := recPS1.Body.String()
	for _, want := range []string{"192.168.18.101", "LAB ZEBRA", "Set-Printer", `'printui.dll,PrintUIEntry /q /Xs /n "' + $DisplayName + '" attributes -EnableBidi'`, "pnputil.exe"} {
		if !strings.Contains(psBody, want) {
			t.Errorf("generated .ps1 missing expected snippet %q", want)
		}
	}

	reqBAT := httptest.NewRequest(http.MethodGet, "http://192.168.18.101:9191/connect/script/"+strconv.Itoa(freePort)+".bat", nil)
	reqBAT.RemoteAddr = "192.168.18.55:54321"
	recBAT := httptest.NewRecorder()
	handler.ServeHTTP(recBAT, reqBAT)
	if recBAT.Code != http.StatusOK || !strings.Contains(recBAT.Body.String(), "-Verb RunAs") {
		t.Fatalf("expected 200 auto-UAC .bat, got %d", recBAT.Code)
	}

	reqZip := httptest.NewRequest(http.MethodGet, "http://192.168.18.101:9191/connect/driver/"+strconv.Itoa(freePort)+".zip", nil)
	reqZip.RemoteAddr = "192.168.18.55:54321"
	recZip := httptest.NewRecorder()
	handler.ServeHTTP(recZip, reqZip)
	if recZip.Code != http.StatusOK || !bytes.HasPrefix(recZip.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("expected 200 driver zip, got %d", recZip.Code)
	}
}

func TestHTTPManagerHotRebind(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("pong"))
	})

	mgr := NewHTTPManager(mux)
	defer mgr.Stop()

	if err := mgr.Start("127.0.0.1:0"); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	addr1 := mgr.Addr()

	resp1, err := http.Get("http://" + addr1 + "/ping")
	if err != nil || resp1.StatusCode != http.StatusOK {
		t.Fatalf("GET before rebind failed: err=%v", err)
	}
	resp1.Body.Close()

	// Find a second free port and hot-rebind without stopping the process
	ln2, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr2 := ln2.Addr().String()
	_ = ln2.Close()

	if err := mgr.Rebind(addr2); err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}

	resp2, err := http.Get("http://" + addr2 + "/ping")
	if err != nil || resp2.StatusCode != http.StatusOK {
		t.Fatalf("GET after rebind failed: err=%v", err)
	}
	resp2.Body.Close()
}
