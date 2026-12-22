package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/clock"
)

func releaseServer(t *testing.T, tag string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		if r.Header.Get("User-Agent") != "ytm-go update-check" {
			t.Errorf("user agent = %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(`{"tag_name":"` + tag + `"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCheckNewerAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := releaseServer(t, "v0.2.0", &hits)
	clk := clock.NewFake(time.Unix(1_700_000_000, 0))
	path := filepath.Join(t.TempDir(), "update_check.json")
	o := Options{Current: "v0.1.0", CachePath: path, URL: srv.URL, HTTP: srv.Client(), Clock: clk}
	if got := Check(context.Background(), o); got != "v0.2.0" {
		t.Fatalf("Check = %q", got)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
	// Fresh cache: no network request.
	if got := Check(context.Background(), o); got != "v0.2.0" {
		t.Fatalf("cached Check = %q", got)
	}
	if hits.Load() != 1 {
		t.Fatalf("cached hits = %d", hits.Load())
	}
	// After 24h the cache is stale and the API is hit again.
	clk.Advance(24 * time.Hour)
	if got := Check(context.Background(), o); got != "v0.2.0" {
		t.Fatalf("stale Check = %q", got)
	}
	if hits.Load() != 2 {
		t.Fatalf("stale hits = %d", hits.Load())
	}
}

func TestCheckUpToDateAndErrors(t *testing.T) {
	var hits atomic.Int32
	srv := releaseServer(t, "v0.1.0", &hits)
	path := filepath.Join(t.TempDir(), "update_check.json")
	o := Options{Current: "0.1.0", CachePath: path, URL: srv.URL, HTTP: srv.Client()}
	if got := Check(context.Background(), o); got != "" {
		t.Fatalf("same version = %q", got)
	}
	// Cache is written even when no update is newer.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cache not written: %v", err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()
	o2 := Options{Current: "v0.1.0", URL: bad.URL, HTTP: bad.Client()}
	if got := Check(context.Background(), o2); got != "" {
		t.Fatalf("error returned %q", got)
	}
	if got := Check(context.Background(), Options{Current: "dev", URL: srv.URL, HTTP: srv.Client()}); got != "" {
		t.Fatalf("dev returned %q", got)
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.2.0", "v0.1.0", 1},
		{"0.1.0", "v0.1.0", 0},
		{"v0.1.0", "v0.1.1", -1},
		{"v1.0.0", "v0.9.9", 1},
		{"v0.1.0", "v0.1.0-beta.1", 1},
		{"v0.1.0-beta.1", "v0.1.0-beta.2", -1},
	}
	for _, c := range cases {
		got, err := Compare(c.a, c.b)
		if err != nil || got != c.want {
			t.Errorf("Compare(%q,%q) = %d,%v want %d", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := Compare("dev", "v0.1.0"); err == nil {
		t.Error("dev parsed")
	}
}
