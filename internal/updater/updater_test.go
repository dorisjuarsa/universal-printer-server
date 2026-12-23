package updater

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckerStates(t *testing.T) {
	// 1. Update Available
	srvUpdate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Manifest{
			Version:    "1.2.0",
			ReleasedAt: "2026-12-25",
			Highlights: []string{"Fitur baru"},
		})
	}))
	defer srvUpdate.Close()

	c1 := New("1.0.1", srvUpdate.URL)
	st1 := c1.CheckNow()
	if st1.State != "update_available" || st1.LatestVersion != "1.2.0" {
		t.Fatalf("expected update_available 1.2.0, got %+v", st1)
	}

	// 2. Latest
	c2 := New("1.2.0", srvUpdate.URL)
	st2 := c2.CheckNow()
	if st2.State != "latest" {
		t.Fatalf("expected latest, got %+v", st2)
	}

	// 3. Offline / unreachable
	c3 := New("1.0.1", "http://127.0.0.1:1/unreachable")
	st3 := c3.CheckNow()
	if st3.State != "offline" {
		t.Fatalf("expected offline, got %+v", st3)
	}
}
