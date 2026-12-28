//go:build windows && setupinstaller

package main

import (
	"bytes"
	"compress/gzip"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/dorisjuarsa/universal-printer-server/internal/updater"
)

//go:embed payload/UniversalPrinterServer.exe.gz
//go:embed payload/config.json
var payloadFS embed.FS

const (
	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconQuestion    = 0x00000020
	mbIconInformation = 0x00000040
	mbDefButton1      = 0x00000000
	idYes             = 6

	defaultInstallDir = `C:\UniversalPrinterServer`
	exeFileName       = "UniversalPrinterServer.exe"
	firewallRuleName  = "UniversalPrinterServer LAN"
)

var (
	modUser32       = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = modUser32.NewProc("MessageBoxW")
)

func messageBox(title, text string, flags uint32) int {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	mPtr, _ := syscall.UTF16PtrFromString(text)
	ret, _, _ := procMessageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(mPtr)),
		uintptr(unsafe.Pointer(tPtr)),
		uintptr(flags),
	)
	return int(ret)
}

func main() {
	bundledVer := "v" + updater.CurrentVersion
	targetVer := bundledVer
	var downloadedExe []byte

	// Hybrid Online Check (3s timeout): if GitHub has a newer release, offer to download & verify SHA-256 directly!
	checker := updater.New(updater.CurrentVersion, updater.DefaultManifestURL)
	st := checker.CheckNow()
	if st.State == "update_available" && st.ExeURL != "" {
		askOnline := fmt.Sprintf(
			"Versi lebih baru (v%s) tersedia di GitHub!\n(Installer offline ini membawa %s.)\n\nIngin mengunduh & memasang versi terbaru v%s langsung secara online?\n\n• Pilih YES untuk unduh & pasang v%s (dengan verifikasi SHA-256)\n• Pilih NO untuk tetap memasang versi offline %s",
			st.LatestVersion,
			bundledVer,
			st.LatestVersion,
			st.LatestVersion,
			bundledVer,
		)
		if messageBox("Update Online Tersedia — v"+st.LatestVersion, askOnline, mbYesNo|mbIconQuestion|mbDefButton1) == idYes {
			raw, err := updater.DownloadAndVerifyExe(st.ExeURL, st.ExeSHA256)
			if err == nil {
				downloadedExe = raw
				targetVer = "v" + st.LatestVersion
			} else {
				fbMsg := fmt.Sprintf(
					"Gagal mengunduh versi online v%s:\n%v\n\nTetap lanjutkan memasang versi offline %s?",
					st.LatestVersion,
					err,
					bundledVer,
				)
				if messageBox("Unduhan Online Gagal", fbMsg, mbYesNo|mbIconError|mbDefButton1) != idYes {
					return
				}
			}
		}
	}

	installDir := defaultInstallDir

	// Check if C:\UniversalPrinterServer is writable; if not, offer %LOCALAPPDATA%\UniversalPrinterServer
	if err := ensureDirWritable(installDir); err != nil {
		fallbackDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "UniversalPrinterServer")
		msg := fmt.Sprintf(
			"Tidak memiliki izin tulis ke %s.\n\nIngin memasang ke folder user (%s) saja?\n\n(Pilih No untuk batal lalu jalankan Setup ini sebagai Administrator jika ingin di C:\\UniversalPrinterServer.)",
			installDir,
			fallbackDir,
		)
		if messageBox("Izin Folder Diperlukan", msg, mbYesNo|mbIconQuestion|mbDefButton1) != idYes {
			return
		}
		installDir = fallbackDir
		if err2 := ensureDirWritable(installDir); err2 != nil {
			messageBox("Gagal Instalasi", fmt.Sprintf("Tidak dapat membuat folder instalasi %s:\n%v", installDir, err2), mbOK|mbIconError)
			return
		}
	}

	dstExe := filepath.Join(installDir, exeFileName)
	isUpdate := fileExists(dstExe)

	if isUpdate {
		msg := fmt.Sprintf(
			"Universal Printer Server sudah terpasang di:\n%s\n\nApakah Anda ingin MENUTUP aplikasi yang sedang berjalan dan MENIMPA (Update) ke versi %s?\n\n(Pengaturan config.local.json dan folder logs Anda tetap aman dan tidak dihapus.)",
			installDir,
			targetVer,
		)
		if messageBox("Update Universal Printer Server "+targetVer, msg, mbYesNo|mbIconQuestion|mbDefButton1) != idYes {
			return
		}
	} else {
		msg := fmt.Sprintf(
			"Pasang Universal Printer Server %s ke:\n%s\n\nInstaller akan membuat folder instalasi rapi, shortcut di Desktop & Start Menu, lalu menjalankan aplikasi di System Tray.\n\nLanjutkan instalasi?",
			targetVer,
			installDir,
		)
		if messageBox("Install Universal Printer Server "+targetVer, msg, mbYesNo|mbIconQuestion|mbDefButton1) != idYes {
			return
		}
	}

	// Stop any running UniversalPrinterServer.exe cleanly before replacing
	stopRunningProcess()

	// Ensure logs/ directory exists
	if err := os.MkdirAll(filepath.Join(installDir, "logs"), 0o755); err != nil {
		messageBox("Gagal Instalasi", fmt.Sprintf("Gagal membuat folder logs:\n%v", err), mbOK|mbIconError)
		return
	}

	rawExe := downloadedExe
	if len(rawExe) == 0 {
		var err error
		rawExe, err = readBundledExe()
		if err != nil {
			messageBox("Gagal Instalasi", err.Error(), mbOK|mbIconError)
			return
		}
	}

	if err := writeExeWithRetry(dstExe, rawExe); err != nil {
		messageBox(
			"Gagal Menyalin Aplikasi",
			fmt.Sprintf("Gagal menulis %s:\n%v\n\nPastikan aplikasi lama sudah ditutup dari System Tray lalu coba lagi.", dstExe, err),
			mbOK|mbIconError,
		)
		return
	}

	// Write clean default config.json (NEVER touch config.local.json!)
	if cfgBytes, err := payloadFS.ReadFile("payload/config.json"); err == nil {
		_ = os.WriteFile(filepath.Join(installDir, "config.json"), cfgBytes, 0o644)
	}

	isAdmin := isProcessElevated()

	// Create Desktop & Start Menu shortcuts (All Users if Admin, otherwise Current User)
	if isAdmin {
		if pub := os.Getenv("PUBLIC"); pub != "" {
			_ = createShortcut(filepath.Join(pub, "Desktop", "Universal Printer Server.lnk"), dstExe, installDir)
		} else {
			_ = createShortcut(filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Universal Printer Server.lnk"), dstExe, installDir)
		}
		if pd := os.Getenv("PROGRAMDATA"); pd != "" {
			_ = createShortcut(filepath.Join(pd, "Microsoft", "Windows", "Start Menu", "Programs", "Universal Printer Server.lnk"), dstExe, installDir)
		}
	} else {
		_ = createShortcut(filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Universal Printer Server.lnk"), dstExe, installDir)
		_ = createShortcut(filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Universal Printer Server.lnk"), dstExe, installDir)
	}

	// Auto-Start setup (All Users Startup if Admin so both Service & Operator auto-start!)
	allUsersStartup := filepath.Join(os.Getenv("PROGRAMDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "StartUp", "Universal Printer Server.lnk")
	userStartup := filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "Universal Printer Server.lnk")
	hasAnyStartup := fileExists(allUsersStartup) || fileExists(userStartup)

	if !hasAnyStartup {
		if isAdmin {
			askStartup := "Aktifkan Auto-Start untuk SEMUA akun Windows (Service & Operator) setiap komputer dinyalakan?"
			if messageBox("Aktifkan Auto-Start (Semua Akun)?", askStartup, mbYesNo|mbIconQuestion|mbDefButton1) == idYes {
				_ = createShortcut(allUsersStartup, dstExe, installDir)
			}
		} else {
			askStartup := "Ingin menjalankan Universal Printer Server secara otomatis setiap Windows dinyalakan (Auto-Start)?"
			if messageBox("Aktifkan Auto-Start?", askStartup, mbYesNo|mbIconQuestion|mbDefButton1) == idYes {
				_ = createShortcut(userStartup, dstExe, installDir)
			}
		}
	} else if isAdmin && !fileExists(allUsersStartup) && fileExists(userStartup) {
		// Upgrade per-user startup to All Users startup silently when updating as Admin
		if err := createShortcut(allUsersStartup, dstExe, installDir); err == nil {
			_ = os.Remove(userStartup)
		}
	}

	// Auto-Firewall setup (ask once if rule "UniversalPrinterServer LAN" does not exist yet)
	if !hasFirewallRule() {
		askFW := "Buka Windows Firewall otomatis untuk Portal Kawan (Port 9191) dan Sharing Printer TCP (Port 9100-9110) di jaringan lokal?\n\n(Sangat disarankan agar PC lain di LAN langsung bisa terhubung tanpa setting Firewall manual.)"
		if messageBox("Buka Windows Firewall (Port 9191 & 9100-9110)?", askFW, mbYesNo|mbIconQuestion|mbDefButton1) == idYes {
			if err := configureFirewallRule(isAdmin); err != nil {
				messageBox(
					"Firewall Belum Terpasang Otomatis",
					fmt.Sprintf("Gagal membuka Firewall otomatis:\n%v\n\nAnda tetap bisa membukanya manual lewat menu Panduan di Dashboard.", err),
					mbOK|mbIconInformation,
				)
			}
		}
	}

	// Launch installed UniversalPrinterServer.exe
	launchCmd := exec.Command(dstExe)
	launchCmd.Dir = installDir
	if err := launchCmd.Start(); err != nil {
		messageBox("Terpasang, Gagal Start Otomatis", fmt.Sprintf("File terpasang di %s, tetapi gagal dijalankan otomatis:\n%v", dstExe, err), mbOK|mbIconError)
		return
	}

	time.Sleep(700 * time.Millisecond)

	actionWord := "terpasang"
	if isUpdate {
		actionWord = "diperbarui"
	}
	doneMsg := fmt.Sprintf(
		"Universal Printer Server %s berhasil %s di:\n%s\n\nAplikasi sudah berjalan di System Tray (pojok kanan bawah dekat jam).\n\nBuka Dashboard (http://127.0.0.1:9191) sekarang?",
		targetVer,
		actionWord,
		installDir,
	)
	if messageBox("Selesai — Universal Printer Server "+targetVer, doneMsg, mbYesNo|mbIconInformation|mbDefButton1) == idYes {
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", "http://127.0.0.1:9191").Start()
	}
}

func isProcessElevated() bool {
	cmd := exec.Command("net", "session")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func hasFirewallRule() bool {
	ps := fmt.Sprintf(
		"if (Get-NetFirewallRule -DisplayName '%s' -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }",
		firewallRuleName,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run() == nil
}

func configureFirewallRule(isAdmin bool) error {
	inner := fmt.Sprintf(
		"Remove-NetFirewallRule -DisplayName '%s' -ErrorAction SilentlyContinue; New-NetFirewallRule -DisplayName '%s' -Direction Inbound -Protocol TCP -LocalPort 9191,9100-9110 -Action Allow -Profile Private,Domain,Public | Out-Null",
		firewallRuleName,
		firewallRuleName,
	)
	if isAdmin {
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", inner)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return cmd.Run()
	}
	// Request 1-time UAC elevation to configure Firewall cleanly
	outer := fmt.Sprintf(
		"Start-Process -FilePath 'powershell.exe' -Verb RunAs -WindowStyle Hidden -Wait -ArgumentList @('-NoProfile','-NonInteractive','-WindowStyle','Hidden','-Command',\"%s\")",
		inner,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", outer)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func readBundledExe() ([]byte, error) {
	gzBytes, err := payloadFS.ReadFile("payload/UniversalPrinterServer.exe.gz")
	if err != nil {
		return nil, fmt.Errorf("payload embedded hilang: %w", err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		return nil, fmt.Errorf("gagal membaca gzip payload: %w", err)
	}
	rawExe, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		return nil, fmt.Errorf("gagal dekompresi payload: %w", err)
	}
	if len(rawExe) < 1024 || rawExe[0] != 'M' || rawExe[1] != 'Z' {
		return nil, errors.New("payload executable tidak valid")
	}
	return rawExe, nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func ensureDirWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	probe := filepath.Join(dir, ".write_test.tmp")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return err
	}
	_ = os.Remove(probe)
	return nil
}

func stopRunningProcess() {
	cmd := exec.Command("taskkill", "/IM", exeFileName, "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
	time.Sleep(350 * time.Millisecond)
}

func writeExeWithRetry(dstPath string, rawExe []byte) error {
	tmpPath := dstPath + ".new"
	if err := os.WriteFile(tmpPath, rawExe, 0o755); err != nil {
		return err
	}

	var lastErr error
	for attempt := 0; attempt < 12; attempt++ {
		if fileExists(dstPath) {
			if err := os.Remove(dstPath); err != nil {
				lastErr = err
				if attempt == 2 {
					stopRunningProcess()
				}
				time.Sleep(250 * time.Millisecond)
				continue
			}
		}
		if err := os.Rename(tmpPath, dstPath); err != nil {
			lastErr = err
			time.Sleep(250 * time.Millisecond)
			continue
		}
		return nil
	}
	_ = os.Remove(tmpPath)
	return lastErr
}

func createShortcut(lnkPath, targetExe, workDir string) error {
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}
	esc := func(s string) string {
		return strings.ReplaceAll(s, "'", "''")
	}
	psScript := fmt.Sprintf(
		"$ws = New-Object -ComObject WScript.Shell; $sc = $ws.CreateShortcut('%s'); $sc.TargetPath = '%s'; $sc.WorkingDirectory = '%s'; $sc.IconLocation = '%s,0'; $sc.Description = 'Universal Printer Server'; $sc.Save()",
		esc(lnkPath),
		esc(targetExe),
		esc(workDir),
		esc(targetExe),
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
