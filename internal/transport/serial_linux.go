//go:build !windows

package transport

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func listOSSerialPorts() ([]SerialPortInfo, error) {
	patterns := []string{
		"/dev/rfcomm*",
		"/dev/ttyUSB*",
		"/dev/ttyACM*",
		"/dev/usb/lp*",
	}
	ports := make([]SerialPortInfo, 0)
	for _, pat := range patterns {
		matches, _ := filepath.Glob(pat)
		for _, m := range matches {
			ports = append(ports, SerialPortInfo{
				Port:   m,
				Device: filepath.Base(m),
			})
		}
	}
	sort.Slice(ports, func(i, j int) bool {
		return ports[i].Port < ports[j].Port
	})
	return ports, nil
}

func writeOSSerial(portName string, _ int, data []byte) error {
	p := strings.TrimSpace(portName)
	if p == "" {
		return fmt.Errorf("nama port serial kosong")
	}
	f, err := os.OpenFile(p, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("gagal membuka %s: %w", p, err)
	}
	defer f.Close()

	written := 0
	for written < len(data) {
		n, werr := f.Write(data[written:])
		if werr != nil {
			return fmt.Errorf("gagal menulis ke %s: %w", p, werr)
		}
		written += n
	}
	return nil
}
