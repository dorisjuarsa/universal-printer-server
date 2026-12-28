package httpapi

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

// HTTPManager manages a live http.Server that supports hot-rebinding to a new
// bind address or port (e.g. 127.0.0.1:9191 <-> 0.0.0.0:9191) without restarting the app.
type HTTPManager struct {
	mu      sync.Mutex
	handler http.Handler
	addr    string
	srv     *http.Server
}

// NewHTTPManager creates a hot-rebindable HTTP server wrapper.
func NewHTTPManager(handler http.Handler) *HTTPManager {
	return &HTTPManager{handler: handler}
}

// Start binds addr and starts serving HTTP traffic in the background.
func (m *HTTPManager) Start(addr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startLocked(addr)
}

func (m *HTTPManager) startLocked(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("gagal bind HTTP ke %s: %w", addr, err)
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           m.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	m.srv = srv
	m.addr = ln.Addr().String()

	go func(s *http.Server, l net.Listener) {
		_ = s.Serve(l)
	}(srv, ln)
	return nil
}

// Rebind gracefully shuts down the active HTTP listener and immediately binds newAddr.
// If binding newAddr fails, it rolls back to the previous address.
func (m *HTTPManager) Rebind(newAddr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	oldAddr := m.addr
	if oldAddr == newAddr && m.srv != nil {
		return nil
	}

	if m.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = m.srv.Shutdown(ctx)
		cancel()
		m.srv = nil
	}

	// Small pause so Windows releases the socket cleanly when switching 127.0.0.1 <-> 0.0.0.0 on the same port
	time.Sleep(120 * time.Millisecond)

	if err := m.startLocked(newAddr); err != nil {
		if oldAddr != "" {
			_ = m.startLocked(oldAddr)
		}
		return err
	}
	return nil
}

// Addr returns the currently bound network address.
func (m *HTTPManager) Addr() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.addr
}

// Stop gracefully shuts down the active HTTP server.
func (m *HTTPManager) Stop() {
	m.mu.Lock()
	srv := m.srv
	m.srv = nil
	m.mu.Unlock()

	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}
