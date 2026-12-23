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
	"github.com/dorisjuarsa/universal-printer-server/internal/webui"
)

type mockSpooler struct {
	mu      sync.Mutex
	writes  [][]byte
	targets []string
}

func (m *mockSpooler) ListPrinters() ([]spooler.PrinterInfo, error) {
	return []spooler.PrinterInfo{
		{Name: "Zebra ZD220 (USB)", Port: "USB001", Status: "Online", Online: true, IsDefault: true},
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

func newTestServer(t *testing.T) (*httptest.Server, *mockSpooler) {
	t.Helper()
	dir := t.TempDir()
	mgr, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := mgr.Get()
	cfg.HTTPAPI.CORSAllowedOrigins = []string{"https://lis.cloudflare-app.id"}
	if err := mgr.SaveLocal(cfg); err != nil {
		t.Fatal(err)
	}

	mock := &mockSpooler{}
	locker := spooler.NewKeyedLocker()
	router := transport.NewRouter(spooler.NewQueued(mock, locker), locker)
	auditLog := audit.New("", 100)
	bridge := tcpbridge.New(router, auditLog)

	apiSrv := New(mgr, router, bridge, auditLog, webui.FS(), nil)
	ts := httptest.NewServer(apiSrv.Handler())
	t.Cleanup(func() {
		bridge.Stop()
		ts.Close()
	})
	return ts, mock
}

func TestCloudflareCORSPreflightPNA(t *testing.T) {
	ts, _ := newTestServer(t)

	// Allowed Cloudflare HTTPS origin -> 204 + PNA header
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/print/raw", nil)
	req.Header.Set("Origin", "https://lis.cloudflare-app.id")
	req.Header.Set("Access-Control-Request-Private-Network", "true")
	req.Header.Set("Access-Control-Request-Method", "POST")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 No Content, got %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Private-Network"); got != "true" {
		t.Fatalf("missing PNA header, got %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://lis.cloudflare-app.id" {
		t.Fatalf("unexpected Allow-Origin: %q", got)
	}

	// Disallowed origin -> 403
	reqBad, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/print/raw", nil)
	reqBad.Header.Set("Origin", "https://unknown-site.example")
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unlisted origin, got %d", respBad.StatusCode)
	}
}

func TestPrintRawSpoolerBase64AndTCPRelay(t *testing.T) {
	ts, mock := newTestServer(t)

	// 1. Spooler ZPL text with copies=2
	bodyZPL := `{"target_type":"spooler","target":"Zebra ZD220 (USB)","protocol":"ZPL","encoding":"text","copies":2,"data":"^XA^FDLAB1^FS^XZ"}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/print/raw", bytes.NewBufferString(bodyZPL))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://lis.cloudflare-app.id")

	resp, err := http.DefaultClient.Do(req)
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
