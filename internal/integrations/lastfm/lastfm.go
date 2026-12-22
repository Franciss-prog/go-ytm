// Package lastfm is a small Last.fm scrobbling client: signed REST calls
// for auth.getMobileSession, track.updateNowPlaying and track.scrobble.
//
// Behaviour follows ytm-player's services/lastfm.py (thresholds live in
// the app bridge) and pylast's request signing and mobile session auth.
package lastfm

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is the Last.fm REST endpoint.
const DefaultBaseURL = "https://ws.audioscrobbler.com/2.0/"

// ErrNotConfigured means the API key or secret is missing.
var ErrNotConfigured = errors.New("lastfm: api_key and api_secret are required")

// APIError is an error response from Last.fm.
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("lastfm: %d: %s", e.Code, e.Message)
}

// Track is the metadata sent with now-playing and scrobble calls.
type Track struct {
	Artist   string
	Title    string
	Album    string
	Duration time.Duration
}

// Scrobble is a played track and when it started.
type Scrobble struct {
	Track
	Timestamp time.Time
}

// Options configure a Client.
type Options struct {
	HTTP         *http.Client // default: http.DefaultClient
	BaseURL      string       // default DefaultBaseURL
	APIKey       string
	APISecret    string
	SessionKey   string // skips auth when set
	Username     string
	PasswordHash string // md5(password) hex, as the original config stores it
}

// Client talks to Last.fm. Methods are safe for concurrent use.
type Client struct {
	http      *http.Client
	base      string
	apiKey    string
	apiSecret string
	username  string
	password  string // md5(password) hex

	mu         sync.Mutex
	sessionKey string
	connected  bool
}

// New returns a client; call Connect before the write methods.
func New(o Options) *Client {
	c := &Client{
		http: o.HTTP, base: o.BaseURL, apiKey: o.APIKey, apiSecret: o.APISecret,
		username: o.Username, password: o.PasswordHash, sessionKey: o.SessionKey,
	}
	if c.http == nil {
		c.http = http.DefaultClient
	}
	if c.base == "" {
		c.base = DefaultBaseURL
	}
	return c
}

// Connect prepares authentication: an existing session key is used as is,
// otherwise username and password_hash fetch one via auth.getMobileSession.
func (c *Client) Connect(ctx context.Context) error {
	if c.apiKey == "" || c.apiSecret == "" {
		return ErrNotConfigured
	}
	c.mu.Lock()
	sk, user, pass := c.sessionKey, c.username, c.password
	c.mu.Unlock()
	if sk != "" {
		c.mu.Lock()
		c.connected = true
		c.mu.Unlock()
		return nil
	}
	if user == "" || pass == "" {
		return errors.New("lastfm: session_key or username and password_hash are required")
	}
	// pylast: authToken = md5(username + md5(password)).
	token := md5Hex(user + pass)
	params := map[string]string{"username": user, "authToken": token}
	var out struct {
		Session struct {
			Key string `json:"key"`
		} `json:"session"`
	}
	if err := c.call(ctx, "auth.getMobileSession", params, &out); err != nil {
		return err
	}
	if out.Session.Key == "" {
		return errors.New("lastfm: auth response has no session key")
	}
	c.mu.Lock()
	c.sessionKey, c.connected = out.Session.Key, true
	c.mu.Unlock()
	return nil
}

// SessionKey returns the current session key ("" before Connect).
func (c *Client) SessionKey() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionKey
}

// UpdateNowPlaying sends a "Now Playing" notification.
func (c *Client) UpdateNowPlaying(ctx context.Context, t Track) error {
	params := trackParams(t)
	return c.call(ctx, "track.updateNowPlaying", params, nil)
}

// Scrobble submits a played track.
func (c *Client) Scrobble(ctx context.Context, s Scrobble) error {
	params := trackParams(s.Track)
	params["timestamp"] = strconv.FormatInt(s.Timestamp.Unix(), 10)
	return c.call(ctx, "track.scrobble", params, nil)
}

func trackParams(t Track) map[string]string {
	p := map[string]string{"artist": t.Artist, "track": t.Title}
	if t.Album != "" {
		p["album"] = t.Album
	}
	if t.Duration > 0 {
		p["duration"] = strconv.Itoa(int(t.Duration / time.Second))
	}
	return p
}

// call POSTs a signed request. out receives the decoded JSON when non-nil.
func (c *Client) call(ctx context.Context, method string, params map[string]string, out any) error {
	if c.apiKey == "" || c.apiSecret == "" {
		return ErrNotConfigured
	}
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("method", method)
	form.Set("api_key", c.apiKey)
	form.Set("format", "json")
	if method != "auth.getMobileSession" {
		sk := c.SessionKey()
		if sk == "" {
			return errors.New("lastfm: not connected")
		}
		form.Set("sk", sk)
	}
	form.Set("api_sig", sign(form, c.apiSecret))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("lastfm: %s: %w", method, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("lastfm: %s: %w", method, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("lastfm: %s: %w", method, err)
	}
	var apiErr struct {
		Error   int    `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &apiErr) == nil && apiErr.Error != 0 {
		return &APIError{Code: apiErr.Error, Message: apiErr.Message}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("lastfm: %s: HTTP %d", method, resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("lastfm: %s: %w", method, err)
		}
	}
	return nil
}

// sign computes api_sig: sorted params concatenated as name+value, the
// secret appended, md5 hex. format and callback are not signed (Last.fm
// API rules; pylast has no format param at all).
func sign(form url.Values, secret string) string {
	keys := make([]string, 0, len(form))
	for k := range form {
		if k == "format" || k == "callback" || k == "api_sig" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(form.Get(k))
	}
	b.WriteString(secret)
	return md5Hex(b.String())
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
