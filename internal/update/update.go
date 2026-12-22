// Package update checks GitHub releases for a newer ytm-go version.
//
// Results are cached for 24 hours so we hit the API at most once a day.
// Network failures are silent: being offline is not worth surfacing.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/clock"
)

// ReleasesURL is the GitHub API endpoint for the latest release.
const ReleasesURL = "https://api.github.com/repos/Franciss-Prog/go-ytm/releases/latest"

// CheckInterval is how long a cached result is trusted.
const CheckInterval = 24 * time.Hour

// Options configure Check.
type Options struct {
	// Current is the running version (for example "v0.1.0" or "dev").
	Current string
	// CachePath is update_check.json; blank disables caching.
	CachePath string
	// URL overrides ReleasesURL in tests.
	URL string
	// HTTP is the client to use (nil: http.DefaultClient).
	HTTP *http.Client
	// Clock is the time source (nil: clock.Real{}).
	Clock clock.Clock
}

type cacheEntry struct {
	CheckedAt int64  `json:"checked_at"`
	Latest    string `json:"latest"`
}

// Check returns the latest release version if it is strictly newer than
// Current. It returns "" when the cache is fresh and has no newer release,
// when the network fails, or when the version cannot be parsed.
func Check(ctx context.Context, o Options) string {
	clk := o.Clock
	if clk == nil {
		clk = clock.Real{}
	}
	now := clk.Now()
	if o.CachePath != "" {
		if c, ok := readCache(o.CachePath); ok {
			elapsed := now.Sub(time.Unix(c.CheckedAt, 0))
			if elapsed >= 0 && elapsed < CheckInterval {
				if isNewer(c.Latest, o.Current) {
					return c.Latest
				}
				return ""
			}
		}
	}
	latest, err := fetchLatest(ctx, o)
	if err != nil || latest == "" {
		return ""
	}
	if o.CachePath != "" {
		writeCache(o.CachePath, cacheEntry{CheckedAt: now.Unix(), Latest: latest})
	}
	if isNewer(latest, o.Current) {
		return latest
	}
	return ""
}

func fetchLatest(ctx context.Context, o Options) (string, error) {
	url := o.URL
	if url == "" {
		url = ReleasesURL
	}
	client := o.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ytm-go update-check")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update check: HTTP %d", resp.StatusCode)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", err
	}
	return strings.TrimSpace(payload.TagName), nil
}

func readCache(path string) (cacheEntry, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheEntry{}, false
	}
	var c cacheEntry
	if err := json.Unmarshal(data, &c); err != nil || c.Latest == "" {
		return cacheEntry{}, false
	}
	return c, true
}

func writeCache(path string, c cacheEntry) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	data, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o600)
}

// isNewer reports whether latest is strictly newer than current.
// Versions are MAJOR[.MINOR[.PATCH]][-PRERELEASE] with an optional v.
func isNewer(latest, current string) bool {
	la, lok := parse(latest)
	ca, cok := parse(current)
	if !lok || !cok {
		return false
	}
	for i := range la.core {
		if la.core[i] != ca.core[i] {
			return la.core[i] > ca.core[i]
		}
	}
	// Same numeric core: a release is newer than its prerelease.
	if la.pre == "" && ca.pre != "" {
		return true
	}
	if la.pre != "" && ca.pre == "" {
		return false
	}
	return la.pre > ca.pre
}

type version struct {
	core [3]int
	pre  string
}

func parse(s string) (version, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	if s == "" || s == "dev" || strings.Contains(s, "dirty") {
		return version{}, false
	}
	core, pre, _ := strings.Cut(s, "-")
	if i := strings.IndexByte(pre, '+'); i >= 0 {
		pre = pre[:i]
	}
	if i := strings.IndexByte(core, '+'); i >= 0 {
		core = core[:i]
	}
	parts := strings.Split(core, ".")
	if len(parts) > 3 {
		return version{}, false
	}
	var v version
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return version{}, false
		}
		v.core[i] = n
	}
	v.pre = pre
	return v, true
}

// ErrInvalidVersion is returned by Compare when either version is not
// parseable (dev builds, empty strings).
var ErrInvalidVersion = errors.New("invalid version")

// Compare reports -1, 0 or 1 for a vs b, or an error for unparseable input.
func Compare(a, b string) (int, error) {
	va, aok := parse(a)
	vb, bok := parse(b)
	if !aok || !bok {
		return 0, ErrInvalidVersion
	}
	for i := range va.core {
		if va.core[i] < vb.core[i] {
			return -1, nil
		}
		if va.core[i] > vb.core[i] {
			return 1, nil
		}
	}
	switch {
	case va.pre == vb.pre:
		return 0, nil
	case va.pre == "":
		return 1, nil
	case vb.pre == "":
		return -1, nil
	case va.pre < vb.pre:
		return -1, nil
	default:
		return 1, nil
	}
}
