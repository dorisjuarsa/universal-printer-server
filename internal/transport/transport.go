package transport

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/dorisjuarsa/universal-printer-server/internal/spooler"
)

// SerialPortInfo describes an available Bluetooth/USB-Serial COM port.
type SerialPortInfo struct {
	Port   string `json:"port"`
	Device string `json:"device,omitempty"`
}

// PrintRequest describes a protocol-agnostic print dispatch request.
type PrintRequest struct {
	TargetType string `json:"target_type"` // "spooler" (default), "serial", "tcp"
	Target     string `json:"target"`      // Printer name, COM port, or host:port
	Protocol   string `json:"protocol"`    // "ZPL", "TSPL", "ESCPOS", "ESCP", "RAW"
	Encoding   string `json:"encoding"`    // "text" (default), "base64", "hex"
	Copies     int    `json:"copies"`      // default 1
	BaudRate   int    `json:"baud_rate"`   // optional for serial, default 9600
	DocName    string `json:"doc_name"`    // optional spooler document title
	Data       string `json:"data"`
}

// PrintResult summarizes a completed dispatch.
type PrintResult struct {
	TargetType string `json:"target_type"`
	Target     string `json:"target"`
	Protocol   string `json:"protocol"`
	Bytes      int    `json:"bytes"`
	Copies     int    `json:"copies"`
	DurationMs int64  `json:"duration_ms"`
}

// Router dispatches RAW print bytes to OS Spooler, Serial/Bluetooth COM, or LAN TCP Relay
// while guaranteeing per-target serialization via KeyedLocker.
type Router struct {
	spooler    spooler.Spooler
	locker     *spooler.KeyedLocker
	tcpTimeout time.Duration
}

// NewRouter creates a Universal Print Router.
func NewRouter(sp spooler.Spooler, locker *spooler.KeyedLocker) *Router {
	if locker == nil {
		locker = spooler.NewKeyedLocker()
	}
	return &Router{
		spooler:    sp,
		locker:     locker,
		tcpTimeout: 5 * time.Second,
	}
}

// ListPrinters returns OS printers from the underlying spooler.
func (r *Router) ListPrinters() ([]spooler.PrinterInfo, error) {
	return r.spooler.ListPrinters()
}

// ListSerialPorts returns detected serial/Bluetooth COM ports for the current OS.
func (r *Router) ListSerialPorts() ([]SerialPortInfo, error) {
	return listOSSerialPorts()
}

// DecodePayload decodes text, base64, or hex data into raw bytes.
func DecodePayload(encoding, data string) ([]byte, error) {
	enc := strings.ToLower(strings.TrimSpace(encoding))
	if enc == "" || enc == "text" || enc == "utf8" || enc == "utf-8" || enc == "raw" {
		return []byte(data), nil
	}
	switch enc {
	case "base64", "b64":
		cleaned := strings.TrimSpace(data)
		out, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			// Fallback to RawStdEncoding if padding was omitted
			out2, err2 := base64.RawStdEncoding.DecodeString(cleaned)
			if err2 != nil {
				return nil, fmt.Errorf("payload base64 tidak valid: %w", err)
			}
			return out2, nil
		}
		return out, nil
	case "hex":
		cleaned := strings.NewReplacer(" ", "", "\n", "", "\r", "", "\t", "", ":", "").Replace(data)
		out, err := hex.DecodeString(cleaned)
		if err != nil {
			return nil, fmt.Errorf("payload hex tidak valid: %w", err)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("encoding tidak dikenal: %q (gunakan text, base64, atau hex)", encoding)
	}
}

// SendRaw dispatches raw bytes directly to a target ("spooler", "serial", or "tcp").
func (r *Router) SendRaw(targetType, target, protocol, docName string, raw []byte, copies, baudRate int) (PrintResult, error) {
	start := time.Now()

	tt := strings.ToLower(strings.TrimSpace(targetType))
	if tt == "" {
		tt = "spooler"
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return PrintResult{}, fmt.Errorf("target printer/port tidak boleh kosong")
	}
	if len(raw) == 0 {
		return PrintResult{}, fmt.Errorf("data cetak kosong")
	}
	if copies <= 0 {
		copies = 1
	}
	if copies > 100 {
		return PrintResult{}, fmt.Errorf("jumlah copies maksimal 100 per permintaan")
	}
	proto := strings.ToUpper(strings.TrimSpace(protocol))
	if proto == "" {
		proto = "RAW"
	}
	if docName == "" {
		docName = fmt.Sprintf("UniversalPrinterServer (%s)", proto)
	}

	var err error
	switch tt {
	case "spooler":
		// QueuedSpooler already locks per printer; still loop copies cleanly.
		for i := 0; i < copies; i++ {
			if err = r.spooler.WriteRaw(target, docName, raw); err != nil {
				break
			}
		}
	case "serial":
		unlock := r.locker.Lock("serial:" + target)
		defer unlock()
		for i := 0; i < copies; i++ {
			if err = writeOSSerial(target, baudRate, raw); err != nil {
				break
			}
		}
	case "tcp":
		addr := normalizeTCPTarget(target)
		unlock := r.locker.Lock("tcp:" + addr)
		defer unlock()
		for i := 0; i < copies; i++ {
			if err = r.writeTCP(addr, raw); err != nil {
				break
			}
		}
		target = addr
	default:
		return PrintResult{}, fmt.Errorf("target_type tidak dikenal: %q (gunakan spooler, serial, atau tcp)", targetType)
	}

	res := PrintResult{
		TargetType: tt,
		Target:     target,
		Protocol:   proto,
		Bytes:      len(raw) * copies,
		Copies:     copies,
		DurationMs: time.Since(start).Milliseconds(),
	}
	if err != nil {
		return res, err
	}
	return res, nil
}

// Send decodes a PrintRequest and routes it to the target output.
func (r *Router) Send(req PrintRequest) (PrintResult, error) {
	raw, err := DecodePayload(req.Encoding, req.Data)
	if err != nil {
		return PrintResult{}, err
	}
	return r.SendRaw(req.TargetType, req.Target, req.Protocol, req.DocName, raw, req.Copies, req.BaudRate)
}

func (r *Router) writeTCP(addr string, data []byte) error {
	conn, err := net.DialTimeout("tcp", addr, r.tcpTimeout)
	if err != nil {
		return fmt.Errorf("gagal konek TCP relay ke %s: %w", addr, err)
	}
	defer conn.Close()

	_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	written := 0
	for written < len(data) {
		n, werr := conn.Write(data[written:])
		if werr != nil {
			return fmt.Errorf("gagal mengirim data ke %s: %w", addr, werr)
		}
		written += n
	}
	return nil
}

func normalizeTCPTarget(target string) string {
	t := strings.TrimSpace(target)
	if _, _, err := net.SplitHostPort(t); err == nil {
		return t
	}
	// If user passed an IP/hostname without port, default to RAW port 9100
	return net.JoinHostPort(t, "9100")
}

// BuildTestPayload generates a safe test print payload for RAW text, ZPL label, or ESC/POS receipt.
func BuildTestPayload(testType, target string) (protocol string, payload []byte) {
	now := time.Now().Format("2006-01-02 15:04:05")
	switch strings.ToUpper(strings.TrimSpace(testType)) {
	case "ZPL":
		zpl := fmt.Sprintf(
			"^XA\r\n"+
				"^PW400\r\n"+
				"^FO24,24^A0N,28,28^FDUNIVERSAL PRINTER SERVER^FS\r\n"+
				"^FO24,60^A0N,22,22^FDTest Label ZPL OK^FS\r\n"+
				"^FO24,90^BY2,2,55^BCN,,Y,N,N^FDTEST-9191^FS\r\n"+
				"^FO24,180^A0N,18,18^FD%s^FS\r\n"+
				"^XZ\r\n",
			now,
		)
		return "ZPL", []byte(zpl)

	case "ESCPOS", "ESC/POS", "THERMAL":
		var b []byte
		// ESC @ (Initialize), ESC a 1 (Center)
		b = append(b, 0x1B, 0x40, 0x1B, 0x61, 0x01)
		// ESC E 1 (Bold on)
		b = append(b, 0x1B, 0x45, 0x01)
		b = append(b, []byte("UNIVERSAL PRINTER SERVER\n")...)
		// ESC E 0 (Bold off)
		b = append(b, 0x1B, 0x45, 0x00)
		b = append(b, []byte("Test Struk ESC/POS\n")...)
		b = append(b, []byte("--------------------------------\n")...)
		// ESC a 0 (Left)
		b = append(b, 0x1B, 0x61, 0x00)
		b = append(b, []byte(fmt.Sprintf("Target : %s\n", target))...)
		b = append(b, []byte(fmt.Sprintf("Waktu  : %s\n", now))...)
		b = append(b, []byte("Status : Koneksi OK\n")...)
		b = append(b, []byte("--------------------------------\n\n\n")...)
		// GS V 66 0 (Partial cut with feed — safely ignored by printers without cutter)
		b = append(b, 0x1D, 0x56, 0x42, 0x00)
		return "ESCPOS", b

	default:
		txt := fmt.Sprintf(
			"========================================\r\n"+
				"   UNIVERSAL PRINTER SERVER - TEST OK   \r\n"+
				"========================================\r\n"+
				"Target : %s\r\n"+
				"Waktu  : %s\r\n"+
				"Mode   : RAW Passthrough (Tanpa SMB 445)\r\n"+
				"========================================\r\n\f",
			target,
			now,
		)
		return "RAW", []byte(txt)
	}
}
