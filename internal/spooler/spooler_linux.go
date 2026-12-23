//go:build !windows

package spooler

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

type linuxSpooler struct{}

// NewOS returns the Linux/macOS CUPS Spooler backed by lpstat & lp -o raw.
func NewOS() Spooler {
	return &linuxSpooler{}
}

func (l *linuxSpooler) ListPrinters() ([]PrinterInfo, error) {
	if _, err := exec.LookPath("lpstat"); err != nil {
		return []PrinterInfo{}, nil
	}

	defaultPrinter := ""
	if out, err := exec.Command("lpstat", "-d").Output(); err == nil {
		line := strings.TrimSpace(string(out))
		if idx := strings.LastIndex(line, ":"); idx >= 0 {
			defaultPrinter = strings.TrimSpace(line[idx+1:])
		}
	}

	ports := make(map[string]string)
	if out, err := exec.Command("lpstat", "-v").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			// Example: device for Zebra_ZD220: usb://Zebra/...
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "device for ") {
				rest := strings.TrimPrefix(line, "device for ")
				if colon := strings.Index(rest, ":"); colon > 0 {
					name := strings.TrimSpace(rest[:colon])
					uri := strings.TrimSpace(rest[colon+1:])
					ports[name] = uri
				}
			}
		}
	}

	out, err := exec.Command("lpstat", "-p").Output()
	if err != nil {
		return []PrinterInfo{}, nil
	}

	printers := make([]PrinterInfo, 0)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "printer ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[1]
		lower := strings.ToLower(line)
		online := !strings.Contains(lower, "disabled") && !strings.Contains(lower, "offline")
		status := "Online"
		if !online {
			status = "Offline"
		}
		printers = append(printers, PrinterInfo{
			Name:      name,
			Port:      ports[name],
			Status:    status,
			Online:    online,
			IsDefault: name == defaultPrinter,
			IsVirtual: DetectVirtualPrinter(name, ports[name], ""),
		})
	}
	return printers, nil
}

func (l *linuxSpooler) WriteRaw(printerName, docName string, data []byte) error {
	if strings.TrimSpace(printerName) == "" {
		return fmt.Errorf("nama printer kosong")
	}
	if len(data) == 0 {
		return nil
	}
	if _, err := exec.LookPath("lp"); err != nil {
		return fmt.Errorf("perintah CUPS 'lp' tidak ditemukan di sistem ini")
	}

	args := []string{"-d", printerName, "-o", "raw"}
	if strings.TrimSpace(docName) != "" {
		args = append(args, "-t", docName)
	}
	cmd := exec.Command("lp", args...)
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("CUPS lp gagal (%s): %w", strings.TrimSpace(stderr.String()), err)
	}
	return nil
}
