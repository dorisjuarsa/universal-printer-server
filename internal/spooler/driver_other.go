//go:build !windows

package spooler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ExportDriverZip checks customDriversDir for a pre-packaged Windows driver zip.
// Live DriverStore auto-export is only available when the server runs on Windows.
func ExportDriverZip(printerName, driverName, customDriversDir string) ([]byte, string, error) {
	if strings.TrimSpace(customDriversDir) != "" {
		repl := strings.NewReplacer("/", "_", "\\", "_", ":", "_")
		for _, base := range []string{repl.Replace(strings.TrimSpace(driverName)), repl.Replace(strings.TrimSpace(printerName))} {
			if base == "" {
				continue
			}
			full := filepath.Join(customDriversDir, base+".zip")
			if data, err := os.ReadFile(full); err == nil && len(data) > 4 {
				return data, base + ".zip", nil
			}
		}
	}
	return nil, "", fmt.Errorf("ekspor otomatis DriverStore hanya tersedia saat server berjalan di Windows")
}
