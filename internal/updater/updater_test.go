package updater

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckerStates(t *testing.T) {
	srvUpdate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			Version:    "1.2.0",
			ReleasedAt: "2026-12-25",
			ExeURL:     "https://example.com/UniversalPrinterServer.exe",
			ExeSHA256:  "abcd1234",
			Highlights: []string{"Fitur baru"},
		})
	}))
	defer srvUpdate.Close()

	c1 := New("1.0.5", srvUpdate.URL)
	st1 := c1.CheckNow()
	if st1.State != "update_available" || st1.LatestVersion != "1.2.0" || st1.ExeSHA256 != "abcd1234" {
		t.Fatalf("expected update_available 1.2.0, got %+v", st1)
	}

	c2 := New("1.2.0", srvUpdate.URL)
	st2 := c2.CheckNow()
	if st2.State != "latest" {
		t.Fatalf("expected latest, got %+v", st2)
	}

	c3 := New("1.0.5", "http://127.0.0.1:1/unreachable")
	st3 := c3.CheckNow()
	if st3.State != "offline" {
		t.Fatalf("expected offline, got %+v", st3)
	}
}

func TestDownloadAndVerifyExe(t *testing.T) {
	fakePE := make([]byte, 8192)
	fakePE[0] = 'M'
	fakePE[1] = 'Z'
	sum := sha256.Sum256(fakePE)
	goodHash := hex.EncodeToString(sum[:])

	srvGood := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(fakePE)
	}))
	defer srvGood.Close()

	// Valid PE + valid SHA-256 -> PASS
	got, err := DownloadAndVerifyExe(srvGood.URL, goodHash)
	if err != nil || len(got) != len(fakePE) {
		t.Fatalf("expected valid download, got err=%v len=%d", err, len(got))
	}

	// Wrong SHA-256 -> FAIL
	if _, err := DownloadAndVerifyExe(srvGood.URL, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}

	// Non-PE payload (e.g. HTML error page) -> FAIL
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>Not an exe</html>"))
	}))
	defer srvBad.Close()
	if _, err := DownloadAndVerifyExe(srvBad.URL, ""); err == nil {
		t.Fatalf("expected invalid PE header error")
	}
}
