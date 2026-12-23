package tcpbridge

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dorisjuarsa/universal-printer-server/internal/audit"
	"github.com/dorisjuarsa/universal-printer-server/internal/config"
	"github.com/dorisjuarsa/universal-printer-server/internal/transport"
)

const maxJobBytes = 64 * 1024 * 1024 // 64 MB safety cap per TCP print job

// ListenerStatus describes the live status of a configured TCP RAW port mapping.
type ListenerStatus struct {
	Port      int    `json:"port"`
	Printer   string `json:"printer"`
	Label     string `json:"label"`
	Enabled   bool   `json:"enabled"`
	Listening bool   `json:"listening"`
	Address   string `json:"address,omitempty"`
	Error     string `json:"error,omitempty"`
}

type activeListener struct {
	cfg      config.TCPMapping
	listener net.Listener
	done     chan struct{}
}

// Bridge manages multiple RAW TCP 9100+ listeners and routes payloads to local printers.
type Bridge struct {
	mu             sync.RWMutex
	router         *transport.Router
	auditLog       *audit.Logger
	cfg            config.TCPBridgeConfig
	listeners      map[int]*activeListener
	statuses       []ListenerStatus
	onStatusChange func([]ListenerStatus)
}

// New creates a new RAW TCP Print Bridge.
func New(router *transport.Router, auditLog *audit.Logger) *Bridge {
	return &Bridge{
		router:    router,
		auditLog:  auditLog,
		listeners: make(map[int]*activeListener),
		statuses:  []ListenerStatus{},
	}
}

// SetStatusCallback registers a callback invoked whenever listener statuses change.
func (b *Bridge) SetStatusCallback(fn func([]ListenerStatus)) {
	b.mu.Lock()
	b.onStatusChange = fn
	b.mu.Unlock()
}

// Start applies cfg and opens all enabled TCP RAW listeners.
func (b *Bridge) Start(cfg config.TCPBridgeConfig) []ListenerStatus {
	return b.Restart(cfg)
}

// Stop closes all active TCP RAW listeners.
func (b *Bridge) Stop() {
	b.mu.Lock()
	old := b.listeners
	b.listeners = make(map[int]*activeListener)
	b.statuses = []ListenerStatus{}
	cb := b.onStatusChange
	b.mu.Unlock()

	closeListeners(old)
	if cb != nil {
		cb([]ListenerStatus{})
	}
}

// Restart stops any existing listeners and re-binds all enabled port mappings cleanly.
func (b *Bridge) Restart(cfg config.TCPBridgeConfig) []ListenerStatus {
	b.mu.Lock()
	old := b.listeners
	b.listeners = make(map[int]*activeListener)
	b.cfg = cfg
	b.mu.Unlock()

	closeListeners(old)

	newListeners := make(map[int]*activeListener)
	newStatuses := make([]ListenerStatus, 0, len(cfg.Mappings))

	bindHost := strings.TrimSpace(cfg.Bind)
	if bindHost == "" {
		bindHost = "0.0.0.0"
	}

	for _, mp := range cfg.Mappings {
		st := ListenerStatus{
			Port:    mp.Port,
			Printer: mp.Printer,
			Label:   mp.Label,
			Enabled: mp.Enabled && cfg.Enabled,
		}
		if !cfg.Enabled || !mp.Enabled {
			newStatuses = append(newStatuses, st)
			continue
		}

		addr := net.JoinHostPort(bindHost, fmt.Sprintf("%d", mp.Port))
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			st.Listening = false
			st.Error = err.Error()
			newStatuses = append(newStatuses, st)
			if b.auditLog != nil {
				b.auditLog.Record(audit.Entry{
					Source:     "SYSTEM",
					TargetType: "system",
					Target:     fmt.Sprintf("TCP:%d -> %s", mp.Port, mp.Printer),
					Protocol:   "TCP",
					Status:     "ERROR",
					Message:    fmt.Sprintf("Gagal membuka port %s: %v", addr, err),
				})
			}
			continue
		}

		al := &activeListener{
			cfg:      mp,
			listener: ln,
			done:     make(chan struct{}),
		}
		newListeners[mp.Port] = al
		st.Listening = true
		st.Address = ln.Addr().String()
		newStatuses = append(newStatuses, st)

		go b.acceptLoop(al)
	}

	sort.Slice(newStatuses, func(i, j int) bool {
		return newStatuses[i].Port < newStatuses[j].Port
	})

	b.mu.Lock()
	b.listeners = newListeners
	b.statuses = newStatuses
	cb := b.onStatusChange
	b.mu.Unlock()

	if cb != nil {
		cb(cloneStatuses(newStatuses))
	}
	return cloneStatuses(newStatuses)
}

// Statuses returns a snapshot of all configured TCP mappings and their listening states.
func (b *Bridge) Statuses() []ListenerStatus {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return cloneStatuses(b.statuses)
}

// ActivePorts returns the sorted list of currently listening TCP ports.
func (b *Bridge) ActivePorts() []int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	ports := make([]int, 0, len(b.statuses))
	for _, st := range b.statuses {
		if st.Listening {
			ports = append(ports, st.Port)
		}
	}
	sort.Ints(ports)
	return ports
}

func closeListeners(m map[int]*activeListener) {
	for _, al := range m {
		_ = al.listener.Close()
		<-al.done
	}
}

func cloneStatuses(in []ListenerStatus) []ListenerStatus {
	out := make([]ListenerStatus, len(in))
	copy(out, in)
	return out
}

func (b *Bridge) acceptLoop(al *activeListener) {
	defer close(al.done)
	for {
		conn, err := al.listener.Accept()
		if err != nil {
			return
		}
		go b.handleConn(al.cfg, conn)
	}
}

func (b *Bridge) handleConn(mp config.TCPMapping, conn net.Conn) {
	defer conn.Close()

	remote := conn.RemoteAddr().String()
	b.mu.RLock()
	allowedIPs := append([]string(nil), b.cfg.AllowedIPs...)
	idleMs := b.cfg.IdleTimeoutMs
	b.mu.RUnlock()

	if idleMs < 200 {
		idleMs = 2000
	}
	idleTimeout := time.Duration(idleMs) * time.Millisecond

	if !config.IsIPAllowed(remote, allowedIPs) {
		if b.auditLog != nil {
			b.auditLog.Record(audit.Entry{
				Source:     fmt.Sprintf("TCP:%d (%s)", mp.Port, remote),
				TargetType: "spooler",
				Target:     mp.Printer,
				Protocol:   "RAW",
				Status:     "BLOCKED",
				Message:    "IP pengirim tidak terdaftar pada whitelist LAN",
			})
		}
		return
	}

	var buf bytes.Buffer
	tmp := make([]byte, 32*1024)
	firstChunk := true

	for {
		wait := idleTimeout
		if firstChunk {
			// Give client up to 10s to send first byte after TCP handshake
			if wait < 10*time.Second {
				wait = 10 * time.Second
			}
		}
		_ = conn.SetReadDeadline(time.Now().Add(wait))

		n, err := conn.Read(tmp)
		if n > 0 {
			firstChunk = false
			if buf.Len()+n > maxJobBytes {
				if b.auditLog != nil {
					b.auditLog.Record(audit.Entry{
						Source:     fmt.Sprintf("TCP:%d (%s)", mp.Port, remote),
						TargetType: "spooler",
						Target:     mp.Printer,
						Protocol:   "RAW",
						Bytes:      buf.Len() + n,
						Status:     "ERROR",
						Message:    "Ukuran job cetak melebihi batas maksimum 64 MB",
					})
				}
				return
			}
			buf.Write(tmp[:n])
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				break
			}
			break
		}
	}

	payload := buf.Bytes()
	if len(payload) == 0 {
		return
	}

	targetType := "spooler"
	target := mp.Printer
	if strings.HasPrefix(strings.ToLower(target), "serial:") {
		targetType = "serial"
		target = strings.TrimSpace(target[len("serial:"):])
	}

	docName := fmt.Sprintf("TCP-%d from %s", mp.Port, remote)
	res, err := b.router.SendRaw(targetType, target, "RAW", docName, payload, 1, 9600)

	entry := audit.Entry{
		Source:     fmt.Sprintf("TCP:%d (%s)", mp.Port, remote),
		TargetType: targetType,
		Target:     target,
		Protocol:   "RAW",
		Bytes:      len(payload),
		Copies:     1,
		DurationMs: res.DurationMs,
		Status:     "OK",
	}
	if err != nil {
		entry.Status = "ERROR"
		entry.Message = err.Error()
	}
	if b.auditLog != nil {
		b.auditLog.Record(entry)
	}
}
