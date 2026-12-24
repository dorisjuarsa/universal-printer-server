//go:build windows

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// CleanupOldBinary removes any leftover .old executable created during a previous self-update.
func CleanupOldBinary() {
	exePath, err := os.Executable()
	if err != nil {
		return
	}
	oldPath := exePath + ".old"
	_ = os.Remove(oldPath)
}

// StageSelfUpdate downloads & verifies the new Windows executable, swaps the running .exe
// using Windows atomic rename (.exe -> .exe.old, .exe.new -> .exe), and returns the path
// to launch after shutting down listeners.
func StageSelfUpdate(exeURL, expectedSHA256 string) (string, error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("gagal mendeteksi lokasi executable: %w", err)
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		// Fall back to original path if symlink eval fails
		exePath, _ = os.Executable()
	}

	// Verify folder write permission BEFORE downloading
	dir := filepath.Dir(exePath)
	probe := filepath.Join(dir, ".ups_update_probe.tmp")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return "", fmt.Errorf("folder %s tidak bisa ditulis (jalankan sebagai Administrator atau gunakan UniversalPrinterServer-Setup.exe): %w", dir, err)
	}
	_ = os.Remove(probe)

	data, err := DownloadAndVerifyExe(exeURL, expectedSHA256)
	if err != nil {
		return "", err
	}

	newPath := exePath + ".new"
	oldPath := exePath + ".old"

	if err := os.WriteFile(newPath, data, 0o755); err != nil {
		return "", fmt.Errorf("gagal menulis file update sementara: %w", err)
	}

	_ = os.Remove(oldPath)
	if err := os.Rename(exePath, oldPath); err != nil {
		_ = os.Remove(newPath)
		return "", fmt.Errorf("gagal mengganti executable berjalan: %w", err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		// Roll back original executable so app remains usable
		_ = os.Rename(oldPath, exePath)
		_ = os.Remove(newPath)
		return "", fmt.Errorf("gagal memasang executable baru: %w", err)
	}

	return exePath, nil
}

// LaunchUpdated starts the replaced executable in the background.
func LaunchUpdated(exePath string) error {
	// Small pause to ensure old ports are released
	time.Sleep(400 * time.Millisecond)
	cmd := exec.Command(exePath, os.Args[1:]...)
	cmd.Dir = filepath.Dir(exePath)
	return cmd.Start()
}
