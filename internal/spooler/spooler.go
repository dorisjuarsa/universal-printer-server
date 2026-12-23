package spooler

import (
	"strings"
	"sync"
)

// PrinterInfo describes a local printer exposed by the operating system spooler.
type PrinterInfo struct {
	Name      string `json:"name"`
	Port      string `json:"port"`
	Driver    string `json:"driver,omitempty"`
	Status    string `json:"status"` // "Online", "Offline", "Paused", "Error", "Unknown"
	IsDefault bool   `json:"is_default"`
	Online    bool   `json:"online"`
	IsVirtual bool   `json:"is_virtual"`
}

// DetectVirtualPrinter returns true for software/virtual printers such as
// OneNote, Microsoft Print to PDF, XPS Document Writer, Fax, Adobe PDF, etc.
func DetectVirtualPrinter(name, port, driver string) bool {
	ln := strings.ToLower(strings.TrimSpace(name))
	lp := strings.ToLower(strings.TrimSpace(port))
	ld := strings.ToLower(strings.TrimSpace(driver))

	if ln == "fax" || strings.HasPrefix(ln, "fax ") || strings.HasSuffix(ln, " fax") {
		return true
	}

	virtualNames := []string{
		"onenote",
		"microsoft print to pdf",
		"microsoft xps document writer",
		"microsoft shared fax",
		"windows fax",
		"adobe pdf",
		"foxit pdf",
		"foxit reader pdf",
		"cutepdf",
		"bullzip pdf",
		"nitro pdf",
		"pdfcreator",
		"pdf24",
		"anydesk printer",
		"teamviewer",
		"snagit",
		"primopdf",
		"dopdf",
		"novapdf",
	}
	for _, kw := range virtualNames {
		if strings.Contains(ln, kw) || strings.Contains(ld, kw) {
			return true
		}
	}

	virtualPorts := []string{
		"portprompt:",
		"shrfax:",
		"file:",
		"nul:",
		"xpsport:",
		"microsoft.office.onenote",
		"onenote",
		"pdf",
		"anydesk",
	}
	for _, vp := range virtualPorts {
		if lp == vp || strings.HasPrefix(lp, vp) || strings.Contains(lp, "onenote") {
			return true
		}
	}

	return false
}

// Spooler abstracts raw printing across operating systems (Windows winspool.drv, Linux CUPS).
type Spooler interface {
	ListPrinters() ([]PrinterInfo, error)
	WriteRaw(printerName, docName string, data []byte) error
}

// KeyedLocker provides a per-printer/per-target mutex queue so simultaneous print jobs
// to the same physical printer never interleave, while different printers execute in parallel.
type KeyedLocker struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewKeyedLocker creates a new per-target mutex registry.
func NewKeyedLocker() *KeyedLocker {
	return &KeyedLocker{
		locks: make(map[string]*sync.Mutex),
	}
}

// Lock acquires the mutex for the normalized key and returns an unlock function.
func (k *KeyedLocker) Lock(key string) func() {
	norm := strings.ToLower(strings.TrimSpace(key))
	k.mu.Lock()
	m, ok := k.locks[norm]
	if !ok {
		m = &sync.Mutex{}
		k.locks[norm] = m
	}
	k.mu.Unlock()

	m.Lock()
	return m.Unlock
}

// QueuedSpooler wraps a Spooler with per-printer mutex serialization.
type QueuedSpooler struct {
	inner  Spooler
	locker *KeyedLocker
}

// NewQueued creates a Spooler wrapped with per-printer mutex serialization.
func NewQueued(inner Spooler, locker *KeyedLocker) *QueuedSpooler {
	if locker == nil {
		locker = NewKeyedLocker()
	}
	return &QueuedSpooler{
		inner:  inner,
		locker: locker,
	}
}

func (q *QueuedSpooler) ListPrinters() ([]PrinterInfo, error) {
	return q.inner.ListPrinters()
}

func (q *QueuedSpooler) WriteRaw(printerName, docName string, data []byte) error {
	unlock := q.locker.Lock("spooler:" + printerName)
	defer unlock()
	return q.inner.WriteRaw(printerName, docName, data)
}
