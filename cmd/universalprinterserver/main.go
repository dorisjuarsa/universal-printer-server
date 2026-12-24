package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dorisjuarsa/universal-printer-server/internal/audit"
	"github.com/dorisjuarsa/universal-printer-server/internal/config"
	"github.com/dorisjuarsa/universal-printer-server/internal/httpapi"
	"github.com/dorisjuarsa/universal-printer-server/internal/spooler"
	"github.com/dorisjuarsa/universal-printer-server/internal/tcpbridge"
	"github.com/dorisjuarsa/universal-printer-server/internal/transport"
	"github.com/dorisjuarsa/universal-printer-server/internal/tray"
	"github.com/dorisjuarsa/universal-printer-server/internal/updater"
	"github.com/dorisjuarsa/universal-printer-server/internal/webui"
)

func main() {
	updater.CleanupOldBinary()

	baseDirFlag := flag.String("dir", "", "Direktori kerja (lokasi config.json & config.local.json)")
	flag.Parse()

	baseDir := resolveBaseDir(*baseDirFlag)

	cfgMgr, err := config.Load(baseDir)
	if err != nil {
		log.Fatalf("Gagal memuat konfigurasi: %v", err)
	}
	cfg := cfgMgr.Get()

	logDir := cfg.Logging.Dir
	if !filepath.IsAbs(logDir) {
		logDir = filepath.Join(baseDir, logDir)
	}
	auditLog := audit.New(logDir, cfg.Logging.MaxMemoryEntries)

	locker := spooler.NewKeyedLocker()
	sp := spooler.NewQueued(spooler.NewOS(), locker)
	router := transport.NewRouter(sp, locker)
	bridge := tcpbridge.New(router, auditLog)

	dashboardURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.HTTPAPI.Port)
	if cfg.HTTPAPI.Bind != "127.0.0.1" && cfg.HTTPAPI.Bind != "0.0.0.0" && cfg.HTTPAPI.Bind != "" {
		dashboardURL = fmt.Sprintf("http://%s:%d", cfg.HTTPAPI.Bind, cfg.HTTPAPI.Port)
	}

	var trayCtrl tray.Controller
	formatTrayStatus := func() string {
		ports := bridge.ActivePorts()
		if len(ports) == 0 {
			return fmt.Sprintf("Status: Online (API :%d)", cfgMgr.Get().HTTPAPI.Port)
		}
		parts := make([]string, len(ports))
		for i, p := range ports {
			parts[i] = strconv.Itoa(p)
		}
		return fmt.Sprintf("Status: Online (Port %s)", strings.Join(parts, ", "))
	}

	bridge.SetStatusCallback(func(_ []tcpbridge.ListenerStatus) {
		if trayCtrl != nil {
			trayCtrl.SetStatus(formatTrayStatus())
		}
	})

	checker := updater.New(updater.CurrentVersion, updater.DefaultManifestURL)
	checker.CheckAsync()

	apiSrv := httpapi.New(cfgMgr, router, bridge, auditLog, checker, webui.FS(), func() {
		if trayCtrl != nil {
			trayCtrl.SetStatus(formatTrayStatus())
		}
	})
	apiSrv.SetDriversDir(filepath.Join(baseDir, "drivers"))

	httpAddr := fmt.Sprintf("%s:%d", cfg.HTTPAPI.Bind, cfg.HTTPAPI.Port)
	srv := &http.Server{
		Addr:              httpAddr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	apiSrv.SetSelfUpdateHandler(func(newExePath string) {
		bridge.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		_ = updater.LaunchUpdated(newExePath)
		if trayCtrl != nil {
			trayCtrl.Quit()
		}
	})

	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			auditLog.Record(audit.Entry{
				Source:     "SYSTEM",
				TargetType: "system",
				Target:     httpAddr,
				Protocol:   "HTTP",
				Status:     "ERROR",
				Message:    fmt.Sprintf("HTTP API gagal start di %s: %v", httpAddr, err),
			})
			log.Printf("HTTP API gagal start di %s: %v", httpAddr, err)
		}
	}()

	bridge.Start(cfg.TCPBridge)
	auditLog.Record(audit.Entry{
		Source:     "SYSTEM",
		TargetType: "system",
		Target:     "Universal Printer Server",
		Protocol:   "INFO",
		Status:     "OK",
		Message:    fmt.Sprintf("Server aktif di %s (%d port TCP aktif)", dashboardURL, len(bridge.ActivePorts())),
	})

	trayCtrl = tray.New(tray.Callbacks{
		DashboardURL: dashboardURL,
		OnRestart: func() string {
			_ = cfgMgr.Reload()
			cur := cfgMgr.Get()
			bridge.Restart(cur.TCPBridge)
			auditLog.Record(audit.Entry{
				Source:     "SYSTEM TRAY",
				TargetType: "system",
				Target:     "Print Bridge",
				Protocol:   "INFO",
				Status:     "OK",
				Message:    "Print Bridge direstart melalui menu System Tray",
			})
			return formatTrayStatus()
		},
		OnQuit: func() {
			bridge.Stop()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		},
	})
	trayCtrl.SetStatus(formatTrayStatus())

	if err := trayCtrl.Run(); err != nil {
		log.Fatalf("Tray error: %v", err)
	}
}

func resolveBaseDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(exeDir, "config.json")); err == nil {
			return exeDir
		}
		if _, err := os.Stat(filepath.Join(exeDir, "config.local.json")); err == nil {
			return exeDir
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}
