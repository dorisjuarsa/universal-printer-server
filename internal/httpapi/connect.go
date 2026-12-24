package httpapi

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/dorisjuarsa/universal-printer-server/internal/spooler"
	"github.com/dorisjuarsa/universal-printer-server/internal/tcpbridge"
)

type sharedPrinterItem struct {
	Port         int    `json:"port"`
	Printer      string `json:"printer"`
	DisplayName  string `json:"display_name"`
	Label        string `json:"label"`
	Driver       string `json:"driver"`
	Listening    bool   `json:"listening"`
	ServerIP     string `json:"server_ip"`
	APIPort      int    `json:"api_port"`
	BatURL       string `json:"bat_url"`
	PS1URL       string `json:"ps1_url"`
	DriverZipURL string `json:"driver_zip_url"`
	OneLinerPS   string `json:"one_liner_ps"`
}

func (s *Server) resolvePublicHost(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	lower := strings.ToLower(host)
	if host == "" || lower == "localhost" || lower == "127.0.0.1" || lower == "::1" {
		lanIPs := detectLANIPs()
		if len(lanIPs) > 0 {
			return lanIPs[0]
		}
		return "127.0.0.1"
	}
	return host
}

func (s *Server) listSharedPrinters(r *http.Request) []sharedPrinterItem {
	cfg := s.cfgMgr.Get()
	apiPort := cfg.HTTPAPI.Port
	serverIP := s.resolvePublicHost(r)

	printers, _ := s.router.ListPrinters()
	driverByName := make(map[string]string, len(printers))
	for _, p := range printers {
		driverByName[strings.ToLower(strings.TrimSpace(p.Name))] = p.Driver
	}

	statuses := s.bridge.Statuses()
	items := make([]sharedPrinterItem, 0, len(statuses))
	for _, st := range statuses {
		if !st.Enabled || !st.Listening {
			continue
		}
		// Skip raw serial mappings from Windows spooler auto-driver connect
		if strings.HasPrefix(strings.ToLower(st.Printer), "serial:") {
			continue
		}

		drv := driverByName[strings.ToLower(strings.TrimSpace(st.Printer))]
		if drv == "" {
			drv = st.Printer
		}
		displayName := strings.TrimSpace(st.Label)
		if displayName == "" {
			displayName = fmt.Sprintf("%s (LAN %d)", st.Printer, st.Port)
		}

		base := fmt.Sprintf("http://%s:%d", serverIP, apiPort)
		ps1URL := fmt.Sprintf("%s/connect/script/%d.ps1", base, st.Port)
		batURL := fmt.Sprintf("%s/connect/script/%d.bat", base, st.Port)
		drvURL := fmt.Sprintf("%s/connect/driver/%d.zip", base, st.Port)

		items = append(items, sharedPrinterItem{
			Port:         st.Port,
			Printer:      st.Printer,
			DisplayName:  displayName,
			Label:        st.Label,
			Driver:       drv,
			Listening:    st.Listening,
			ServerIP:     serverIP,
			APIPort:      apiPort,
			BatURL:       batURL,
			PS1URL:       ps1URL,
			DriverZipURL: drvURL,
			OneLinerPS:   fmt.Sprintf("irm '%s' | iex", ps1URL),
		})
	}
	return items
}

func (s *Server) findSharedByPort(r *http.Request, port int) (sharedPrinterItem, bool) {
	for _, item := range s.listSharedPrinters(r) {
		if item.Port == port {
			return item, true
		}
	}
	return sharedPrinterItem{}, false
}

func (s *Server) handleConnectPrinters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	cfg := s.cfgMgr.Get()
	serverIP := s.resolvePublicHost(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"server_ip": serverIP,
		"api_port":  cfg.HTTPAPI.Port,
		"printers":  s.listSharedPrinters(r),
	})
}

func (s *Server) handleConnectScript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	tail := strings.TrimPrefix(r.URL.Path, "/connect/script/")
	switch {
	case strings.HasSuffix(tail, ".ps1"):
		portStr := strings.TrimSuffix(tail, ".ps1")
		port, err := strconv.Atoi(portStr)
		if err != nil {
			http.Error(w, "Port tidak valid", http.StatusBadRequest)
			return
		}
		item, ok := s.findSharedByPort(r, port)
		if !ok {
			http.Error(w, "Printer sharing untuk port tersebut tidak aktif", http.StatusNotFound)
			return
		}
		if customName := strings.TrimSpace(r.URL.Query().Get("name")); customName != "" {
			item.DisplayName = customName
		}
		script := generateConnectPS1(item)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(script))

	case strings.HasSuffix(tail, ".bat"):
		portStr := strings.TrimSuffix(tail, ".bat")
		port, err := strconv.Atoi(portStr)
		if err != nil {
			http.Error(w, "Port tidak valid", http.StatusBadRequest)
			return
		}
		item, ok := s.findSharedByPort(r, port)
		if !ok {
			http.Error(w, "Printer sharing untuk port tersebut tidak aktif", http.StatusNotFound)
			return
		}
		if customName := strings.TrimSpace(r.URL.Query().Get("name")); customName != "" {
			item.DisplayName = customName
			item.PS1URL = item.PS1URL + "?name=" + urlQueryEscape(customName)
		}
		filename := fmt.Sprintf("Connect-%s-%d.bat", sanitizeFileSlug(item.DisplayName), item.Port)
		bat := generateConnectBAT(item)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(bat))

	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleConnectDriver(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	tail := strings.TrimPrefix(r.URL.Path, "/connect/driver/")
	if !strings.HasSuffix(tail, ".zip") {
		http.NotFound(w, r)
		return
	}
	portStr := strings.TrimSuffix(tail, ".zip")
	port, err := strconv.Atoi(portStr)
	if err != nil {
		http.Error(w, "Port tidak valid", http.StatusBadRequest)
		return
	}

	// Look up mapping (even if checking driver info)
	var targetPrinter string
	for _, st := range s.bridge.Statuses() {
		if st.Port == port && st.Enabled {
			targetPrinter = st.Printer
			break
		}
	}
	if targetPrinter == "" {
		http.Error(w, "Port printer tidak ditemukan", http.StatusNotFound)
		return
	}

	driverName := targetPrinter
	if list, err := s.router.ListPrinters(); err == nil {
		for _, p := range list {
			if strings.EqualFold(p.Name, targetPrinter) && strings.TrimSpace(p.Driver) != "" {
				driverName = p.Driver
				break
			}
		}
	}

	zipBytes, zipName, err := spooler.ExportDriverZip(targetPrinter, driverName, s.driversDir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, zipName))
	w.Header().Set("Content-Length", strconv.Itoa(len(zipBytes)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(zipBytes)
}

func psQuote(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func urlQueryEscape(s string) string {
	return url.QueryEscape(s)
}

func sanitizeFileSlug(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "Printer"
	}
	return out
}

func generateConnectPS1(item sharedPrinterItem) string {
	return fmt.Sprintf(`$ErrorActionPreference = 'Stop'

$ServerIP    = '%s'
$TcpPort     = %d
$DisplayName = '%s'
$DriverName  = '%s'
$DriverZip   = '%s'
$PortName    = "UPS_${ServerIP}_${TcpPort}"

Write-Host "==============================================" -ForegroundColor Cyan
Write-Host "  Universal Printer Server - Auto Connect" -ForegroundColor Cyan
Write-Host "  Printer : $DisplayName"
Write-Host "  Driver  : $DriverName"
Write-Host "  Server  : ${ServerIP}:${TcpPort}"
Write-Host "==============================================" -ForegroundColor Cyan
Write-Host ""

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host "[ERROR] Skrip ini membutuhkan hak Administrator." -ForegroundColor Red
    Write-Host "Silakan jalankan PowerShell 'Run as Administrator' atau klik ganda file .bat." -ForegroundColor Yellow
    exit 1
}

# 1. Pastikan driver printer tersedia (cek lokal dulu, jika belum ada tarik otomatis dari Server!)
Write-Host "[1/4] Memeriksa driver '$DriverName'..." -ForegroundColor White
$drv = Get-PrinterDriver -Name $DriverName -ErrorAction SilentlyContinue
if (-not $drv) {
    try {
        Add-PrinterDriver -Name $DriverName -ErrorAction Stop
        $drv = Get-PrinterDriver -Name $DriverName -ErrorAction SilentlyContinue
    } catch {}
}

if (-not $drv) {
    Write-Host "      Driver belum terpasang di PC ini. Mengunduh paket driver dari Server..." -ForegroundColor Yellow
    $tmpRoot = Join-Path $env:TEMP ("ups_drv_" + $TcpPort + "_" + (Get-Random))
    $zipFile = Join-Path $tmpRoot "driver.zip"
    $extDir  = Join-Path $tmpRoot "extracted"
    New-Item -ItemType Directory -Path $extDir -Force | Out-Null
    try {
        Invoke-WebRequest -Uri $DriverZip -OutFile $zipFile -UseBasicParsing -TimeoutSec 120
        Write-Host "      Mengekstrak paket driver..." -ForegroundColor Gray
        Expand-Archive -Path $zipFile -DestinationPath $extDir -Force
        Write-Host "      Memasang driver ke Windows Driver Store (pnputil)..." -ForegroundColor Gray
        $infFiles = Get-ChildItem -Path $extDir -Filter *.inf -Recurse
        if (-not $infFiles) {
            throw "File .inf tidak ditemukan di dalam paket driver."
        }
        & pnputil.exe /add-driver (Join-Path $extDir "*.inf") /subdirs /install | Out-Null
        Add-PrinterDriver -Name $DriverName -ErrorAction Stop
        Write-Host "      Driver '$DriverName' berhasil dipasang dari Server!" -ForegroundColor Green
    } catch {
        Write-Host "[ERROR] Gagal memasang driver otomatis: $($_.Exception.Message)" -ForegroundColor Red
        Write-Host "        Pastikan PC Client sama-sama Windows 64-bit, atau install driver '$DriverName' secara manual lalu jalankan skrip ini lagi." -ForegroundColor Yellow
        exit 1
    } finally {
        Remove-Item -Path $tmpRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
} else {
    Write-Host "      Driver sudah tersedia di PC ini. OK" -ForegroundColor Green
}

# 2. Buat Standard TCP/IP Port (RAW, SNMP=Off)
Write-Host "[2/4] Menyiapkan Standard TCP/IP Port ($PortName -> ${ServerIP}:${TcpPort}, SNMP=Off)..." -ForegroundColor White
$existingPort = Get-PrinterPort -Name $PortName -ErrorAction SilentlyContinue
if (-not $existingPort) {
    Add-PrinterPort -Name $PortName -PrinterHostAddress $ServerIP -PortNumber $TcpPort -ErrorAction Stop
}
Write-Host "      Port TCP/IP siap. OK" -ForegroundColor Green

# 3. Tambah printer baru ATAU perbarui port jika printer sudah ada (anti-duplikat!)
Write-Host "[3/4] Mendaftarkan printer '$DisplayName'..." -ForegroundColor White
$existingPrinter = Get-Printer -Name $DisplayName -ErrorAction SilentlyContinue
if ($existingPrinter) {
    Set-Printer -Name $DisplayName -PortName $PortName -DriverName $DriverName -ErrorAction Stop
    Write-Host "      Printer sudah ada -> Port berhasil diperbarui ke ${ServerIP}:${TcpPort}. OK" -ForegroundColor Green
} else {
    Add-Printer -Name $DisplayName -DriverName $DriverName -PortName $PortName -ErrorAction Stop
    Write-Host "      Printer baru berhasil ditambahkan. OK" -ForegroundColor Green
}

# 4. Matikan Enable Bidirectional Support (wajib untuk Epson / Dot-Matrix RAW TCP)
Write-Host "[4/4] Menonaktifkan Enable Bidirectional Support..." -ForegroundColor White
try {
    $puiArgs = 'printui.dll,PrintUIEntry /q /Xs /n "' + $DisplayName + '" attributes -EnableBidi'
    Start-Process -FilePath 'rundll32.exe' -ArgumentList $puiArgs -Wait -NoNewWindow
    $regPath = "HKLM:\SYSTEM\CurrentControlSet\Control\Print\Printers\$DisplayName"
    if (Test-Path $regPath) {
        $curAttr = (Get-ItemProperty -Path $regPath -Name Attributes -ErrorAction SilentlyContinue).Attributes
        if ($null -ne $curAttr) {
            $newAttr = [int]$curAttr -band (-bnot 0x0800)
            Set-ItemProperty -Path $regPath -Name Attributes -Value $newAttr -ErrorAction SilentlyContinue
        }
    }
    Write-Host "      Bidirectional Support dimatikan. OK" -ForegroundColor Green
} catch {
    Write-Host "      [Info] Lewati pengaturan Bidirectional: $($_.Exception.Message)" -ForegroundColor Yellow
}

Write-Host ""
Write-Host "==============================================" -ForegroundColor Green
Write-Host "  BERHASIL! Printer '$DisplayName' siap dipakai!" -ForegroundColor Green
Write-Host "  (Jalur: ${ServerIP}:${TcpPort} — Tanpa SMB 445)" -ForegroundColor Green
Write-Host "==============================================" -ForegroundColor Green
Write-Host ""
Write-Host "Detail printer terdaftar di Windows ini:" -ForegroundColor Cyan
Get-Printer -Name $DisplayName | Format-Table Name, PortName, DriverName, PrinterStatus -AutoSize
Write-Host "Tips: Cari nama '$DisplayName' di menu Print (Ctrl+P) atau Settings -> Printers & scanners." -ForegroundColor Gray
`,
		psQuote(item.ServerIP),
		item.Port,
		psQuote(item.DisplayName),
		psQuote(item.Driver),
		psQuote(item.DriverZipURL),
	)
}

func generateConnectBAT(item sharedPrinterItem) string {
	lines := []string{
		"@echo off",
		"chcp 65001 >nul",
		fmt.Sprintf("title Universal Printer Server - Connect %s", item.DisplayName),
		"",
		":: Auto-elevate UAC (Run as Administrator)",
		"net session >nul 2>&1",
		"if %errorlevel% neq 0 (",
		"    echo Meminta izin Administrator untuk memasang printer...",
		`    powershell -NoProfile -Command "Start-Process -FilePath '%~f0' -Verb RunAs"`,
		"    exit /b",
		")",
		"",
		fmt.Sprintf(`powershell -NoProfile -ExecutionPolicy Bypass -Command "irm '%s' | iex"`, item.PS1URL),
		"echo.",
		"pause",
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}

// isLoopbackRemote checks whether r.RemoteAddr originates from 127.0.0.1 or ::1.
func isLoopbackRemote(remoteAddr string) bool {
	host := strings.TrimSpace(remoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// Keep reference to tcpbridge package clear for future helpers
var _ = tcpbridge.ListenerStatus{}
