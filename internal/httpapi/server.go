package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dorisjuarsa/universal-printer-server/internal/audit"
	"github.com/dorisjuarsa/universal-printer-server/internal/config"
	"github.com/dorisjuarsa/universal-printer-server/internal/spooler"
	"github.com/dorisjuarsa/universal-printer-server/internal/tcpbridge"
	"github.com/dorisjuarsa/universal-printer-server/internal/transport"
	"github.com/dorisjuarsa/universal-printer-server/internal/updater"
)

// Server exposes the Local HTTP JSON Print API (Cloudflare CORS + PNA ready)
// and serves the Embedded Web UI.
type Server struct {
	cfgMgr    *config.Manager
	router    *transport.Router
	bridge    *tcpbridge.Bridge
	auditLog  *audit.Logger
	checker   *updater.Checker
	uiFS         fs.FS
	driversDir   string
	startedAt    time.Time
	onRestart    func()
	onSelfUpdate func(newExePath string)
	onHTTPRebind func(newAddr string) error
}

// SetSelfUpdateHandler registers a callback executed after a new binary is staged to disk.
func (s *Server) SetSelfUpdateHandler(fn func(newExePath string)) {
	s.onSelfUpdate = fn
}

// SetHTTPRebindHandler registers a callback executed when HTTP bind/port changes so it applies live without app restart.
func (s *Server) SetHTTPRebindHandler(fn func(newAddr string) error) {
	s.onHTTPRebind = fn
}

// SetDriversDir sets an optional directory containing pre-packaged custom driver ZIPs.
func (s *Server) SetDriversDir(dir string) {
	s.driversDir = dir
}

// New creates an HTTP API + Embedded UI server.
func New(
	cfgMgr *config.Manager,
	router *transport.Router,
	bridge *tcpbridge.Bridge,
	auditLog *audit.Logger,
	checker *updater.Checker,
	uiFS fs.FS,
	onRestart func(),
) *Server {
	if checker == nil {
		checker = updater.New(updater.CurrentVersion, "")
	}
	return &Server{
		cfgMgr:    cfgMgr,
		router:    router,
		bridge:    bridge,
		auditLog:  auditLog,
		checker:   checker,
		uiFS:      uiFS,
		startedAt: time.Now(),
		onRestart: onRestart,
	}
}

// Handler returns the root http.Handler with CORS/PNA middleware and routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/version", s.handleVersion)
	mux.HandleFunc("/api/version/check", s.handleVersionCheck)
	mux.HandleFunc("/api/version/apply", s.handleVersionApply)
	mux.HandleFunc("/api/printers", s.handlePrinters)
	mux.HandleFunc("/api/print/raw", s.handlePrintRaw)
	mux.HandleFunc("/api/print/test", s.handlePrintTest)
	mux.HandleFunc("/api/bridge/restart", s.handleBridgeRestart)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/logs", s.handleLogs)

	// LAN Client Auto-Connect Portal & Driver Exporter (safe read-only for LAN PCs)
	mux.HandleFunc("/connect/printers", s.handleConnectPrinters)
	mux.HandleFunc("/connect/script/", s.handleConnectScript)
	mux.HandleFunc("/connect/driver/", s.handleConnectDriver)
	mux.HandleFunc("/connect", s.handleConnectPage)

	if s.uiFS != nil {
		fileServer := http.FileServer(http.FS(s.uiFS))
		mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "endpoint tidak ditemukan"})
				return
			}
			// Non-loopback LAN clients hitting "/" automatically get the read-only Client Connect Portal
			if !isLoopbackRemote(r.RemoteAddr) {
				switch r.URL.Path {
				case "/", "/index.html":
					s.handleConnectPage(w, r)
					return
				case "/style.css", "/connect.js", "/connect.html":
					w.Header().Set("Cache-Control", "no-store")
					fileServer.ServeHTTP(w, r)
					return
				default:
					http.Redirect(w, r, "/connect", http.StatusTemporaryRedirect)
					return
				}
			}
			w.Header().Set("Cache-Control", "no-store")
			fileServer.ServeHTTP(w, r)
		}))
	}

	return s.corsAndAuthMiddleware(mux)
}

func (s *Server) handleConnectPage(w http.ResponseWriter, r *http.Request) {
	if s.uiFS == nil {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.uiFS, "connect.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) corsAndAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}

		cfg := s.cfgMgr.Get()
		origin := strings.TrimSpace(r.Header.Get("Origin"))

		// Always emit Vary & Private Network Access header so HTTPS Cloudflare sites
		// can reach http://127.0.0.1:9191 without Chrome/Edge PNA blocking.
		w.Header().Add("Vary", "Origin")
		w.Header().Add("Vary", "Access-Control-Request-Private-Network")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key")

		if origin != "" {
			matched, ok := config.MatchCORSOrigin(origin, cfg.HTTPAPI.CORSAllowedOrigins, cfg.HTTPAPI.Port)
			if !ok {
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				writeJSON(w, http.StatusForbidden, map[string]any{
					"ok":    false,
					"error": fmt.Sprintf("Origin %q tidak diizinkan pada whitelist CORS", origin),
				})
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", matched)
		}

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// When listening on 0.0.0.0:9191 for LAN Client Portal, lock all Admin /api/* endpoints to loopback (127.0.0.1).
		// Non-loopback LAN clients can only call /api/health (or /api/print/raw if an explicit API key is configured).
		if !isLoopbackRemote(r.RemoteAddr) && r.URL.Path != "/api/health" {
			allowLANPrint := r.URL.Path == "/api/print/raw" && cfg.HTTPAPI.APIKey != "" && strings.TrimSpace(r.Header.Get("X-API-Key")) == cfg.HTTPAPI.APIKey
			if !allowLANPrint {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"ok":    false,
					"error": "Akses API Admin hanya diizinkan dari PC Server (127.0.0.1). Gunakan Portal Koneksi Printer di root URL.",
				})
				return
			}
		}

		// Protect config mutations & log clearing so external websites cannot modify local server settings.
		if isLocalOnlyAdminMutation(r) && !isLocalOrigin(origin, cfg.HTTPAPI.Port) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"ok":    false,
				"error": "Perubahan konfigurasi hanya diizinkan dari Dashboard lokal (127.0.0.1)",
			})
			return
		}

		// Optional API Key check (skip for /api/health, /api/version, and same-origin local dashboard UI)
		if cfg.HTTPAPI.APIKey != "" &&
			r.URL.Path != "/api/health" &&
			r.URL.Path != "/api/version" &&
			!isSameOriginDashboard(r, cfg.HTTPAPI.Port) {
			provided := strings.TrimSpace(r.Header.Get("X-API-Key"))
			if provided != cfg.HTTPAPI.APIKey {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"ok":    false,
					"error": "X-API-Key tidak valid atau belum disertakan",
				})
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func isLocalOnlyAdminMutation(r *http.Request) bool {
	if r.URL.Path == "/api/config" && (r.Method == http.MethodPut || r.Method == http.MethodPost) {
		return true
	}
	if r.URL.Path == "/api/logs" && r.Method == http.MethodDelete {
		return true
	}
	if r.URL.Path == "/api/version/apply" && r.Method == http.MethodPost {
		return true
	}
	return false
}

func isLocalOrigin(origin string, apiPort int) bool {
	if origin == "" {
		// Direct same-origin or local CLI request without cross-origin browser header
		return true
	}
	lo := strings.ToLower(strings.TrimRight(origin, "/"))
	local1 := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	local2 := fmt.Sprintf("http://localhost:%d", apiPort)
	return lo == local1 || lo == local2
}

func isSameOriginDashboard(r *http.Request, apiPort int) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	local1 := fmt.Sprintf("http://127.0.0.1:%d", apiPort)
	local2 := fmt.Sprintf("http://localhost:%d", apiPort)
	if origin != "" {
		lo := strings.ToLower(strings.TrimRight(origin, "/"))
		return lo == local1 || lo == local2
	}
	ref := strings.ToLower(strings.TrimSpace(r.Header.Get("Referer")))
	return strings.HasPrefix(ref, local1+"/") || strings.HasPrefix(ref, local2+"/")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	cfg := s.cfgMgr.Get()
	okCount, errCount := s.auditLog.Stats()
	lanIPs := detectLANIPs()
	primaryIP := "127.0.0.1"
	if len(lanIPs) > 0 {
		primaryIP = lanIPs[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"status":           "online",
		"app":              "Universal Printer Server",
		"version":          updater.CurrentVersion,
		"os":               runtime.GOOS,
		"arch":             runtime.GOARCH,
		"uptime_seconds":   int64(time.Since(s.startedAt).Seconds()),
		"started_at":       s.startedAt.Format(time.RFC3339),
		"api_address":      fmt.Sprintf("http://%s:%d", cfg.HTTPAPI.Bind, cfg.HTTPAPI.Port),
		"primary_ip":       primaryIP,
		"lan_ips":          lanIPs,
		"tcp_enabled":      cfg.TCPBridge.Enabled,
		"active_tcp_ports": s.bridge.ActivePorts(),
		"stats": map[string]int64{
			"print_ok":    okCount,
			"print_error": errCount,
		},
	})
}

func detectLANIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}
	}

	type scoredIP struct {
		ip    string
		score int
	}
	seen := make(map[string]struct{})
	scored := make([]scoredIP, 0)

	for _, iface := range ifaces {
		if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
			continue
		}
		lname := strings.ToLower(iface.Name)
		isVirtual := strings.Contains(lname, "docker") ||
			strings.Contains(lname, "vethernet") ||
			strings.Contains(lname, "wsl") ||
			strings.Contains(lname, "virtual") ||
			strings.Contains(lname, "vmware") ||
			strings.Contains(lname, "vbox") ||
			strings.Contains(lname, "br-") ||
			strings.Contains(lname, "tailscale") ||
			strings.Contains(lname, "zerotier") ||
			strings.Contains(lname, "tun") ||
			strings.Contains(lname, "tap")

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
				continue
			}
			s := ip4.String()
			if _, dup := seen[s]; dup {
				continue
			}
			seen[s] = struct{}{}

			// Prioritize physical LAN private subnets (192.168.x.x, 10.x.x.x, 172.16-31.x.x)
			sc := 50
			if isVirtual {
				sc += 100
			}
			if ip4[0] == 192 && ip4[1] == 168 {
				sc -= 30
			} else if ip4[0] == 10 {
				sc -= 20
			} else if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
				sc -= 10
			}
			scored = append(scored, scoredIP{ip: s, score: sc})
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score < scored[j].score
		}
		return scored[i].ip < scored[j].ip
	})

	out := make([]string, 0, len(scored))
	for _, item := range scored {
		out = append(out, item.ip)
	}
	return out
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": s.checker.Status(),
	})
}

func (s *Server) handleVersionCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	st := s.checker.CheckNow()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": st,
	})
}

func (s *Server) handleVersionApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	st := s.checker.CheckNow()
	if st.State == "offline" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "Tidak dapat terhubung ke GitHub (sedang offline)"})
		return
	}
	if st.State != "update_available" {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"updated": false,
			"message": fmt.Sprintf("Aplikasi sudah menggunakan versi terbaru (v%s)", st.CurrentVersion),
		})
		return
	}

	exePath, err := updater.StageSelfUpdate(st.ExeURL, st.ExeSHA256)
	if err != nil {
		s.auditLog.Record(audit.Entry{
			Source:     "UPDATER",
			TargetType: "system",
			Target:     "UniversalPrinterServer.exe",
			Protocol:   "UPDATE",
			Status:     "ERROR",
			Message:    err.Error(),
		})
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	s.auditLog.Record(audit.Entry{
		Source:     "UPDATER",
		TargetType: "system",
		Target:     "UniversalPrinterServer.exe",
		Protocol:   "UPDATE",
		Status:     "OK",
		Message:    fmt.Sprintf("Update ke v%s berhasil diunduh & diverifikasi SHA-256 — restart otomatis", st.LatestVersion),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"updated": true,
		"version": st.LatestVersion,
		"message": fmt.Sprintf("Update v%s berhasil diverifikasi — aplikasi sedang restart otomatis...", st.LatestVersion),
	})

	if s.onSelfUpdate != nil {
		go func() {
			time.Sleep(350 * time.Millisecond)
			s.onSelfUpdate(exePath)
		}()
	}
}

func (s *Server) handlePrinters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}
	printers, pErr := s.router.ListPrinters()
	serialPorts, sErr := s.router.ListSerialPorts()

	var warnings []string
	if pErr != nil {
		warnings = append(warnings, pErr.Error())
	}
	if sErr != nil {
		warnings = append(warnings, sErr.Error())
	}
	if printers == nil {
		printers = []spooler.PrinterInfo{}
	}
	if serialPorts == nil {
		serialPorts = []transport.SerialPortInfo{}
	}

	cfg := s.cfgMgr.Get()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"printers":     printers,
		"serial_ports": serialPorts,
		"tcp_mappings": s.bridge.Statuses(),
		"profiles":     cfg.HTTPAPI.Profiles,
		"warnings":     warnings,
	})
}

func resolveProfileTarget(cfg config.Config, targetType, target, protocol string, baudRate int) (resolvedType, resolvedTarget, resolvedProto string, resolvedBaud int, aliasNote string, err error) {
	tt := strings.ToLower(strings.TrimSpace(targetType))
	t := strings.TrimSpace(target)
	p := strings.TrimSpace(protocol)
	b := baudRate

	if t == "" {
		prof, ok := cfg.ResolveProfile("default")
		if !ok {
			return tt, "", p, b, "", fmt.Errorf("target printer kosong dan profil API 'default' belum diatur di Tab Pengaturan API")
		}
		if p == "" {
			p = prof.Protocol
		}
		if b <= 0 {
			b = prof.BaudRate
		}
		return prof.TargetType, prof.Target, p, b, fmt.Sprintf("Profil 'default' -> %s", prof.Target), nil
	}

	// Resolve logical alias (e.g. "label", "struk", "dokumen", "default") when target_type is empty, "profile", or "spooler"
	if tt == "" || tt == "profile" || tt == "spooler" {
		if prof, ok := cfg.ResolveProfile(t); ok {
			if p == "" {
				p = prof.Protocol
			}
			if b <= 0 {
				b = prof.BaudRate
			}
			return prof.TargetType, prof.Target, p, b, fmt.Sprintf("Profil '%s' -> %s", prof.Alias, prof.Target), nil
		}
		if tt == "profile" {
			return tt, t, p, b, "", fmt.Errorf("profil API %q belum diarahkan ke printer fisik di Tab Pengaturan API", t)
		}
	}

	if tt == "" {
		tt = "spooler"
	}
	return tt, t, p, b, "", nil
}

func (s *Server) handlePrintRaw(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 32*1024*1024))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "gagal membaca body permintaan"})
		return
	}

	var req transport.PrintRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("JSON tidak valid: %v", err)})
		return
	}

	cfg := s.cfgMgr.Get()
	rt, rTarget, rProto, rBaud, aliasNote, resolveErr := resolveProfileTarget(cfg, req.TargetType, req.Target, req.Protocol, req.BaudRate)
	if resolveErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": resolveErr.Error()})
		return
	}
	req.TargetType = rt
	req.Target = rTarget
	req.Protocol = rProto
	req.BaudRate = rBaud

	res, sendErr := s.router.Send(req)

	source := fmt.Sprintf("HTTP API (%s)", r.RemoteAddr)
	if origin := r.Header.Get("Origin"); origin != "" {
		source = fmt.Sprintf("Web API (%s)", origin)
	}
	entry := audit.Entry{
		Source:     source,
		TargetType: res.TargetType,
		Target:     res.Target,
		Protocol:   res.Protocol,
		Bytes:      res.Bytes,
		Copies:     res.Copies,
		DurationMs: res.DurationMs,
		Status:     "OK",
		Message:    aliasNote,
	}
	if entry.TargetType == "" {
		entry.TargetType = req.TargetType
	}
	if entry.Target == "" {
		entry.Target = req.Target
	}
	if entry.Protocol == "" {
		entry.Protocol = strings.ToUpper(req.Protocol)
		if entry.Protocol == "" {
			entry.Protocol = "RAW"
		}
	}
	if sendErr != nil {
		entry.Status = "ERROR"
		entry.Message = sendErr.Error()
		s.auditLog.Record(entry)
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok":    false,
			"error": sendErr.Error(),
		})
		return
	}

	s.auditLog.Record(entry)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"result": res,
	})
}

type testPrintRequest struct {
	TargetType string `json:"target_type"`
	Target     string `json:"target"`
	TestType   string `json:"test_type"` // "RAW", "ZPL", "ESCPOS"
	BaudRate   int    `json:"baud_rate"`
}

func (s *Server) handlePrintTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	var req testPrintRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1*1024*1024)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("JSON tidak valid: %v", err)})
		return
	}

	cfg := s.cfgMgr.Get()
	rt, rTarget, rProto, rBaud, aliasNote, resolveErr := resolveProfileTarget(cfg, req.TargetType, req.Target, req.TestType, req.BaudRate)
	if resolveErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": resolveErr.Error()})
		return
	}

	proto, payload := transport.BuildTestPayload(rProto, rTarget)
	res, err := s.router.SendRaw(rt, rTarget, proto, "UniversalPrinterServer Test Print", payload, 1, rBaud)

	msg := fmt.Sprintf("Test print %s", proto)
	if aliasNote != "" {
		msg = msg + " (" + aliasNote + ")"
	}
	entry := audit.Entry{
		Source:     "Test Print",
		TargetType: res.TargetType,
		Target:     res.Target,
		Protocol:   proto,
		Bytes:      len(payload),
		Copies:     1,
		DurationMs: res.DurationMs,
		Status:     "OK",
		Message:    msg,
	}
	if entry.TargetType == "" {
		entry.TargetType = rt
	}
	if entry.Target == "" {
		entry.Target = rTarget
	}
	if err != nil {
		entry.Status = "ERROR"
		entry.Message = err.Error()
		s.auditLog.Record(entry)
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	s.auditLog.Record(entry)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"result": res,
	})
}

func (s *Server) handleBridgeRestart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	_ = s.cfgMgr.Reload()
	cfg := s.cfgMgr.Get()
	statuses := s.bridge.Restart(cfg.TCPBridge)
	printers, _ := s.router.ListPrinters()
	serialPorts, _ := s.router.ListSerialPorts()

	if s.onRestart != nil {
		s.onRestart()
	}

	s.auditLog.Record(audit.Entry{
		Source:     "SYSTEM",
		TargetType: "system",
		Target:     "Print Bridge",
		Protocol:   "INFO",
		Status:     "OK",
		Message:    fmt.Sprintf("Print Bridge direstart (%d port TCP aktif, %d printer terdeteksi)", len(s.bridge.ActivePorts()), len(printers)),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"message":      "Print Bridge berhasil direstart dan daftar printer diperbarui",
		"tcp_mappings": statuses,
		"printers":     printers,
		"serial_ports": serialPorts,
	})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"config":     s.cfgMgr.Get(),
			"local_path": s.cfgMgr.LocalPath(),
		})
	case http.MethodPut, http.MethodPost:
		var next config.Config
		if err := json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024)).Decode(&next); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": fmt.Sprintf("JSON konfigurasi tidak valid: %v", err)})
			return
		}
		prev := s.cfgMgr.Get()
		if err := s.cfgMgr.SaveLocal(next); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}

		saved := s.cfgMgr.Get()
		statuses := s.bridge.Restart(saved.TCPBridge)
		if s.onRestart != nil {
			s.onRestart()
		}

		httpChanged := prev.HTTPAPI.Bind != saved.HTTPAPI.Bind || prev.HTTPAPI.Port != saved.HTTPAPI.Port
		rebound := httpChanged && s.onHTTPRebind != nil
		needAppRestart := httpChanged && s.onHTTPRebind == nil

		msg := "Konfigurasi berhasil disimpan ke config.local.json"
		if rebound {
			msg = fmt.Sprintf("Konfigurasi disimpan & HTTP server otomatis pindah ke %s:%d", saved.HTTPAPI.Bind, saved.HTTPAPI.Port)
		}

		s.auditLog.Record(audit.Entry{
			Source:     "SYSTEM",
			TargetType: "system",
			Target:     "config.local.json",
			Protocol:   "INFO",
			Status:     "OK",
			Message:    msg,
		})

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"config":           saved,
			"tcp_mappings":     statuses,
			"rebound":          rebound,
			"new_port":         saved.HTTPAPI.Port,
			"need_app_restart": needAppRestart,
			"message":          msg,
		})

		if rebound {
			newAddr := fmt.Sprintf("%s:%d", saved.HTTPAPI.Bind, saved.HTTPAPI.Port)
			go func(addr string) {
				time.Sleep(250 * time.Millisecond)
				if err := s.onHTTPRebind(addr); err != nil {
					s.auditLog.Record(audit.Entry{
						Source:     "SYSTEM",
						TargetType: "system",
						Target:     addr,
						Protocol:   "HTTP",
						Status:     "ERROR",
						Message:    fmt.Sprintf("Hot-rebind HTTP ke %s gagal: %v", addr, err),
					})
				}
			}(newAddr)
		}
	default:
		methodNotAllowed(w)
	}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit := 200
		if raw := r.URL.Query().Get("limit"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1000 {
				limit = parsed
			}
		}
		okCount, errCount := s.auditLog.Stats()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"logs": s.auditLog.List(limit),
			"stats": map[string]int64{
				"print_ok":    okCount,
				"print_error": errCount,
			},
		})
	case http.MethodDelete:
		s.auditLog.Clear()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Log tampilan dibersihkan"})
	default:
		methodNotAllowed(w)
	}
}

func methodNotAllowed(w http.ResponseWriter) {
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "metode HTTP tidak diizinkan"})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
