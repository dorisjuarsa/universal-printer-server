//go:build !windows

package updater

import "errors"

// CleanupOldBinary is a no-op on non-Windows platforms.
func CleanupOldBinary() {}

// StageSelfUpdate is currently supported for Windows .exe binaries.
func StageSelfUpdate(_, _ string) (string, error) {
	return "", errors.New("auto-update 1-klik saat ini hanya tersedia untuk binary Windows (.exe)")
}

// LaunchUpdated is a no-op on non-Windows platforms.
func LaunchUpdated(_ string) error {
	return errors.New("auto-restart update hanya tersedia untuk Windows")
}
