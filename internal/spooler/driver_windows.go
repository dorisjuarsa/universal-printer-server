//go:build windows

package spooler

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const maxDriverZipBytes = 150 * 1024 * 1024 // 150 MB safety cap

// ExportDriverZip locates the signed Windows DriverStore package for driverName
// (or a custom override zip under customDriversDir) and returns it as a ZIP archive.
func ExportDriverZip(printerName, driverName, customDriversDir string) ([]byte, string, error) {
	if customZip, name, ok := findCustomDriverZip(printerName, driverName, customDriversDir); ok {
		return customZip, name, nil
	}

	drv := strings.TrimSpace(driverName)
	if drv == "" {
		return nil, "", fmt.Errorf("nama driver printer kosong untuk %q", printerName)
	}

	infPath, err := lookupWindowsDriverInfPath(drv)
	if err != nil {
		return nil, "", err
	}

	pkgDir := filepath.Dir(infPath)
	normDir := strings.ToLower(filepath.Clean(pkgDir))
	if !strings.Contains(normDir, `\driverstore\filerepository\`) {
		return nil, "", fmt.Errorf("paket driver %q tidak berada di Windows DriverStore (%s)", drv, pkgDir)
	}

	zipBytes, err := zipDirectory(pkgDir)
	if err != nil {
		return nil, "", fmt.Errorf("gagal mengemas paket driver %q: %w", drv, err)
	}
	return zipBytes, filepath.Base(pkgDir) + ".zip", nil
}

func lookupWindowsDriverInfPath(driverName string) (string, error) {
	esc := strings.ReplaceAll(driverName, "'", "''")
	psScript := fmt.Sprintf(
		"$d = Get-PrinterDriver -Name '%s' -ErrorAction SilentlyContinue | Select-Object -First 1; if ($d -and $d.InfPath) { Write-Output $d.InfPath }",
		esc,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gagal membaca lokasi driver %q dari Windows: %w", driverName, err)
	}
	infPath := strings.TrimSpace(string(out))
	if infPath == "" {
		return "", fmt.Errorf("InfPath tidak ditemukan untuk driver %q (kemungkinan driver built-in Windows)", driverName)
	}
	if _, err := os.Stat(infPath); err != nil {
		return "", fmt.Errorf("file INF driver tidak ditemukan di %s: %w", infPath, err)
	}
	return infPath, nil
}

func findCustomDriverZip(printerName, driverName, dir string) ([]byte, string, bool) {
	if strings.TrimSpace(dir) == "" {
		return nil, "", false
	}
	candidates := []string{
		sanitizeDriverFile(driverName) + ".zip",
		sanitizeDriverFile(printerName) + ".zip",
	}
	for _, name := range candidates {
		if name == ".zip" {
			continue
		}
		full := filepath.Join(dir, name)
		if data, err := os.ReadFile(full); err == nil && len(data) > 4 {
			return data, name, true
		}
	}
	return nil, "", false
}

func sanitizeDriverFile(s string) string {
	s = strings.TrimSpace(s)
	repl := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_")
	return repl.Replace(s)
}

func zipDirectory(root string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	var total int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > maxDriverZipBytes {
			return fmt.Errorf("ukuran paket driver melebihi batas 150 MB")
		}

		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate

		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		_ = f.Close()
		return copyErr
	})
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
