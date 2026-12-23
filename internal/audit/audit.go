package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Entry records a single print job or system event.
type Entry struct {
	ID         int64  `json:"id"`
	Timestamp  string `json:"timestamp"`
	Source     string `json:"source"`      // e.g. "TCP:9100 (192.168.1.5)", "HTTP API (127.0.0.1)", "SYSTEM"
	TargetType string `json:"target_type"` // "spooler", "serial", "tcp", "system"
	Target     string `json:"target"`
	Protocol   string `json:"protocol"` // "ZPL", "TSPL", "ESCPOS", "ESCP", "RAW", "INFO"
	Bytes      int    `json:"bytes"`
	Copies     int    `json:"copies"`
	DurationMs int64  `json:"duration_ms"`
	Status     string `json:"status"` // "OK", "ERROR", "BLOCKED"
	Message    string `json:"message,omitempty"`
}

// Logger stores recent entries in memory and appends them to a daily log file.
type Logger struct {
	mu         sync.RWMutex
	dir        string
	maxEntries int
	entries    []Entry
	seq        atomic.Int64
	totalOK    atomic.Int64
	totalErr   atomic.Int64
}

// New creates an audit logger writing daily logs under dir.
func New(dir string, maxEntries int) *Logger {
	if maxEntries <= 0 {
		maxEntries = 500
	}
	if dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	return &Logger{
		dir:        dir,
		maxEntries: maxEntries,
		entries:    make([]Entry, 0, maxEntries),
	}
}

// Record appends an audit entry to memory and the daily file log.
func (l *Logger) Record(e Entry) Entry {
	e.ID = l.seq.Add(1)
	if e.Timestamp == "" {
		e.Timestamp = time.Now().Format("2006-01-02 15:04:05")
	}

	if e.TargetType != "system" {
		if e.Status == "OK" {
			l.totalOK.Add(1)
		} else if e.Status == "ERROR" || e.Status == "BLOCKED" {
			l.totalErr.Add(1)
		}
	}

	l.mu.Lock()
	if len(l.entries) >= l.maxEntries {
		// Drop oldest 10% to keep append amortized O(1)
		drop := l.maxEntries / 10
		if drop < 1 {
			drop = 1
		}
		l.entries = append(l.entries[:0], l.entries[drop:]...)
	}
	l.entries = append(l.entries, e)
	l.writeFileLocked(e)
	l.mu.Unlock()

	return e
}

func (l *Logger) writeFileLocked(e Entry) {
	if l.dir == "" {
		return
	}
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return
	}
	filename := fmt.Sprintf("print-%s.log", time.Now().Format("2006-01-02"))
	path := filepath.Join(l.dir, filename)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()

	line, err := json.Marshal(e)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
}

// List returns the most recent entries in reverse-chronological order (newest first).
func (l *Logger) List(limit int) []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()

	n := len(l.entries)
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]Entry, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		out = append(out, l.entries[i])
	}
	return out
}

// Clear empties the in-memory log buffer (file logs remain untouched).
func (l *Logger) Clear() {
	l.mu.Lock()
	l.entries = l.entries[:0]
	l.mu.Unlock()
}

// Stats returns cumulative print counts since process startup.
func (l *Logger) Stats() (okCount int64, errCount int64) {
	return l.totalOK.Load(), l.totalErr.Load()
}
