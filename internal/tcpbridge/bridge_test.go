package tcpbridge

import (
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/dorisjuarsa/universal-printer-server/internal/audit"
	"github.com/dorisjuarsa/universal-printer-server/internal/config"
	"github.com/dorisjuarsa/universal-printer-server/internal/spooler"
	"github.com/dorisjuarsa/universal-printer-server/internal/transport"
)

type fakeSpooler struct {
	mu           sync.Mutex
	activeWrites int
	maxOverlap   int
	received     []string
}

func (f *fakeSpooler) ListPrinters() ([]spooler.PrinterInfo, error) {
	return []spooler.PrinterInfo{{Name: "EPSON LX-310", Port: "USB001", Status: "Online", Online: true}}, nil
}

func (f *fakeSpooler) WriteRaw(_, _ string, data []byte) error {
	f.mu.Lock()
	f.activeWrites++
	if f.activeWrites > f.maxOverlap {
		f.maxOverlap = f.activeWrites
	}
	f.mu.Unlock()

	time.Sleep(40 * time.Millisecond)

	f.mu.Lock()
	f.received = append(f.received, string(data))
	f.activeWrites--
	f.mu.Unlock()
	return nil
}

func getFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestTCPBridgeConcurrentSerialization(t *testing.T) {
	port := getFreePort(t)
	fake := &fakeSpooler{}
	locker := spooler.NewKeyedLocker()
	router := transport.NewRouter(spooler.NewQueued(fake, locker), locker)
	auditLog := audit.New("", 100)
	bridge := New(router, auditLog)

	statuses := bridge.Start(config.TCPBridgeConfig{
		Enabled:       true,
		Bind:          "127.0.0.1",
		IdleTimeoutMs: 300,
		AllowedIPs:    []string{"127.0.0.1"},
		Mappings: []config.TCPMapping{
			{Port: port, Printer: "EPSON LX-310", Label: "Kasir", Enabled: true},
		},
	})
	defer bridge.Stop()

	if len(statuses) != 1 || !statuses[0].Listening {
		t.Fatalf("expected listener on port %d, got %+v", port, statuses)
	}

	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
			if err != nil {
				t.Errorf("dial failed: %v", err)
				return
			}
			_, _ = conn.Write([]byte(fmt.Sprintf("JOB-%d-PAYLOAD", idx)))
			_ = conn.Close()
		}(i)
	}
	wg.Wait()

	// Wait for jobs to finish writing
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		fake.mu.Lock()
		n := len(fake.received)
		fake.mu.Unlock()
		if n == 3 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.received) != 3 {
		t.Fatalf("expected 3 received jobs, got %d", len(fake.received))
	}
	if fake.maxOverlap > 1 {
		t.Fatalf("expected per-printer mutex serialization (maxOverlap=1), got %d", fake.maxOverlap)
	}
}
