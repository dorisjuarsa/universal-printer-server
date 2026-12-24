package updater

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// CurrentVersion is the running application version.
	CurrentVersion = "1.0.6"
	// DefaultManifestURL points to the public GitHub version.json manifest.
	DefaultManifestURL = "https://raw.githubusercontent.com/dorisjuarsa/universal-printer-server/main/version.json"
	// DefaultExeURL is the fallback raw download URL for UniversalPrinterServer.exe.
	DefaultExeURL = "https://github.com/dorisjuarsa/universal-printer-server/raw/main/dist/UniversalPrinterServer.exe"
	// DefaultRepoURL is the public repository URL.
	DefaultRepoURL = "https://github.com/dorisjuarsa/universal-printer-server"

	maxDownloadBytes = 50 * 1024 * 1024 // 50 MB safety limit
)

// Manifest matches version.json published in the GitHub repository.
type Manifest struct {
	Version      string   `json:"version"`
	ReleasedAt   string   `json:"released_at"`
	RepoURL      string   `json:"repo_url"`
	DownloadURL  string   `json:"download_url"`
	ChangelogURL string   `json:"changelog_url"`
	ExeURL       string   `json:"exe_url"`
	ExeSHA256    string   `json:"exe_sha256"`
	Highlights   []string `json:"highlights"`
}

// Status represents the latest version-check state exposed to the Web UI.
type Status struct {
	CurrentVersion string   `json:"current_version"`
	LatestVersion  string   `json:"latest_version,omitempty"`
	State          string   `json:"state"` // "checking", "latest", "update_available", "offline"
	ReleasedAt     string   `json:"released_at,omitempty"`
	RepoURL        string   `json:"repo_url"`
	DownloadURL    string   `json:"download_url"`
	ChangelogURL   string   `json:"changelog_url"`
	ExeURL         string   `json:"exe_url,omitempty"`
	ExeSHA256      string   `json:"exe_sha256,omitempty"`
	Highlights     []string `json:"highlights,omitempty"`
	CheckedAt      string   `json:"checked_at,omitempty"`
	Message        string   `json:"message,omitempty"`
}

// Checker performs non-blocking TLS 1.2+ version scans with a strict 3-second timeout.
type Checker struct {
	mu             sync.RWMutex
	currentVersion string
	manifestURL    string
	client         *http.Client
	status         Status
}

// New creates a version Checker.
func New(currentVersion, manifestURL string) *Checker {
	if strings.TrimSpace(currentVersion) == "" {
		currentVersion = CurrentVersion
	}
	if strings.TrimSpace(manifestURL) == "" {
		manifestURL = DefaultManifestURL
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
	}

	return &Checker{
		currentVersion: currentVersion,
		manifestURL:    manifestURL,
		client: &http.Client{
			Timeout:   3 * time.Second,
			Transport: transport,
		},
		status: Status{
			CurrentVersion: currentVersion,
			State:          "checking",
			RepoURL:        DefaultRepoURL,
			DownloadURL:    DefaultRepoURL + "/releases",
			ChangelogURL:   DefaultRepoURL + "/blob/main/CHANGELOG.md",
			Message:        "Memindai versi terbaru...",
		},
	}
}

// CheckAsync triggers a non-blocking version check in a background goroutine.
func (c *Checker) CheckAsync() {
	go func() {
		_ = c.CheckNow()
	}()
}

// CheckNow fetches the remote version.json with a 3-second timeout and updates cached state.
func (c *Checker) CheckNow() Status {
	now := time.Now().Format("2006-01-02 15:04:05")

	// Add cache-buster query param so CDN (raw.githubusercontent.com) returns fresh version.json
	fetchURL := c.manifestURL
	sep := "?"
	if strings.Contains(fetchURL, "?") {
		sep = "&"
	}
	fetchURL = fmt.Sprintf("%s%st=%d", fetchURL, sep, time.Now().Unix())

	req, err := http.NewRequest(http.MethodGet, fetchURL, nil)
	if err != nil {
		return c.setOffline(now, fmt.Sprintf("URL manifest tidak valid: %v", err))
	}
	req.Header.Set("User-Agent", "UniversalPrinterServer/"+c.currentVersion)
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := c.client.Do(req)
	if err != nil {
		return c.setOffline(now, "Tidak dapat terhubung ke GitHub (mode offline / timeout 3 detik)")
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return c.setOffline(now, fmt.Sprintf("Server manifest merespons HTTP %d", resp.StatusCode))
	}

	var mf Manifest
	if err := json.NewDecoder(resp.Body).Decode(&mf); err != nil {
		return c.setOffline(now, fmt.Sprintf("Format version.json tidak valid: %v", err))
	}
	if strings.TrimSpace(mf.Version) == "" {
		return c.setOffline(now, "version.json tidak memuat nomor versi")
	}

	repoURL := mf.RepoURL
	if repoURL == "" {
		repoURL = DefaultRepoURL
	}
	dlURL := mf.DownloadURL
	if dlURL == "" {
		dlURL = repoURL + "/releases"
	}
	clURL := mf.ChangelogURL
	if clURL == "" {
		clURL = repoURL + "/blob/main/CHANGELOG.md"
	}
	exeURL := strings.TrimSpace(mf.ExeURL)
	if exeURL == "" {
		exeURL = DefaultExeURL
	}

	st := Status{
		CurrentVersion: c.currentVersion,
		LatestVersion:  strings.TrimPrefix(strings.TrimSpace(mf.Version), "v"),
		ReleasedAt:     mf.ReleasedAt,
		RepoURL:        repoURL,
		DownloadURL:    dlURL,
		ChangelogURL:   clURL,
		ExeURL:         exeURL,
		ExeSHA256:      strings.ToLower(strings.TrimSpace(mf.ExeSHA256)),
		Highlights:     mf.Highlights,
		CheckedAt:      now,
	}

	if CompareVersions(st.LatestVersion, c.currentVersion) > 0 {
		st.State = "update_available"
		st.Message = fmt.Sprintf("Versi baru v%s tersedia (saat ini v%s)", st.LatestVersion, c.currentVersion)
	} else {
		st.State = "latest"
		st.Message = fmt.Sprintf("Versi v%s sudah paling baru", c.currentVersion)
	}

	c.mu.Lock()
	c.status = st
	c.mu.Unlock()
	return st
}

func (c *Checker) setOffline(checkedAt, msg string) Status {
	st := Status{
		CurrentVersion: c.currentVersion,
		State:          "offline",
		RepoURL:        DefaultRepoURL,
		DownloadURL:    DefaultRepoURL + "/releases",
		ChangelogURL:   DefaultRepoURL + "/blob/main/CHANGELOG.md",
		CheckedAt:      checkedAt,
		Message:        msg,
	}
	c.mu.Lock()
	c.status = st
	c.mu.Unlock()
	return st
}

// Status returns the last cached version check result.
func (c *Checker) Status() Status {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cp := c.status
	cp.Highlights = append([]string(nil), c.status.Highlights...)
	return cp
}

// DownloadAndVerifyExe downloads a Windows PE binary from exeURL and validates its
// MZ header and optional SHA-256 hex digest before returning the raw bytes.
func DownloadAndVerifyExe(exeURL, expectedSHA256 string) ([]byte, error) {
	u := strings.TrimSpace(exeURL)
	if u == "" {
		return nil, errors.New("URL unduhan executable kosong")
	}

	client := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		},
	}

	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("URL unduhan tidak valid: %w", err)
	}
	req.Header.Set("User-Agent", "UniversalPrinterServer/"+CurrentVersion)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gagal mengunduh update: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server unduhan merespons HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("gagal membaca file unduhan: %w", err)
	}
	if len(data) > maxDownloadBytes {
		return nil, errors.New("ukuran file update melebihi batas keamanan 50 MB")
	}
	if len(data) < 4096 || data[0] != 'M' || data[1] != 'Z' {
		return nil, errors.New("file yang diunduh bukan executable Windows (header PE MZ tidak valid)")
	}

	exp := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if exp != "" {
		sum := sha256.Sum256(data)
		actual := hex.EncodeToString(sum[:])
		if actual != exp {
			return nil, fmt.Errorf("verifikasi SHA-256 gagal (diharapkan %s, diterima %s)", exp[:12], actual[:12])
		}
	}

	return data, nil
}

// CompareVersions compares two semver strings (e.g. "1.0.5" vs "1.0.4").
// Returns 1 if a > b, -1 if a < b, 0 if equal.
func CompareVersions(a, b string) int {
	pa := parseSemver(a)
	pb := parseSemver(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseSemver(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err == nil {
			out[i] = n
		}
	}
	return out
}
