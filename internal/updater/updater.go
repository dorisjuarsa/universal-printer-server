package updater

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// CurrentVersion is the running application version.
	CurrentVersion = "1.0.3"
	// DefaultManifestURL points to the public GitHub version.json manifest.
	DefaultManifestURL = "https://raw.githubusercontent.com/dorisjuarsa/universal-printer-server/main/version.json"
	// DefaultRepoURL is the public repository URL.
	DefaultRepoURL = "https://github.com/dorisjuarsa/universal-printer-server"
)

// Manifest matches version.json published in the GitHub repository.
type Manifest struct {
	Version      string   `json:"version"`
	ReleasedAt   string   `json:"released_at"`
	RepoURL      string   `json:"repo_url"`
	DownloadURL  string   `json:"download_url"`
	ChangelogURL string   `json:"changelog_url"`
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

	req, err := http.NewRequest(http.MethodGet, c.manifestURL, nil)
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

	st := Status{
		CurrentVersion: c.currentVersion,
		LatestVersion:  strings.TrimPrefix(strings.TrimSpace(mf.Version), "v"),
		ReleasedAt:     mf.ReleasedAt,
		RepoURL:        repoURL,
		DownloadURL:    dlURL,
		ChangelogURL:   clURL,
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

// CompareVersions compares two semver strings (e.g. "1.0.2" vs "1.0.1").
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
