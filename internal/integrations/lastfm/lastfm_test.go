package lastfm

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"
)

// wantSig recomputes the signature independently of the client.
func wantSig(t *testing.T, form map[string]string, secret string) string {
	t.Helper()
	var keys []string
	for k := range form {
		if k == "format" || k == "api_sig" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + form[k])
	}
	b.WriteString(secret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func newServer(t *testing.T, secret string, handle func(method string, form map[string]string) (int, string)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		form := map[string]string{}
		for k := range r.PostForm {
			form[k] = r.PostForm.Get(k)
		}
		if form["api_sig"] != wantSig(t, form, secret) {
			t.Errorf("bad signature for %s: got %s want %s", form["method"], form["api_sig"], wantSig(t, form, secret))
		}
		status, body := handle(form["method"], form)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAuthAndScrobble(t *testing.T) {
	passHash := md5Hex("secretpass")
	var methods []string
	srv := newServer(t, "apisecret", func(method string, form map[string]string) (int, string) {
		methods = append(methods, method)
		switch method {
		case "auth.getMobileSession":
			if form["username"] != "alice" {
				t.Errorf("username = %q", form["username"])
			}
			if form["authToken"] != md5Hex("alice"+passHash) {
				t.Errorf("authToken = %q", form["authToken"])
			}
			if _, ok := form["sk"]; ok {
				t.Error("auth call sent sk")
			}
			return 200, `{"session":{"name":"alice","key":"SESS","subscriber":0}}`
		case "track.updateNowPlaying":
			if form["sk"] != "SESS" || form["artist"] != "A" || form["track"] != "T" || form["album"] != "Al" || form["duration"] != "180" {
				t.Errorf("now playing params: %v", form)
			}
			return 200, `{"nowplaying":{"artist":{"#text":"A"},"track":{"#text":"T"}}}`
		case "track.scrobble":
			if form["sk"] != "SESS" || form["timestamp"] != "1700000000" || form["track"] != "T" {
				t.Errorf("scrobble params: %v", form)
			}
			return 200, `{"scrobbles":{"@attr":{"accepted":1,"ignored":0}}}`
		}
		t.Errorf("unexpected method %q", method)
		return 400, `{}`
	})
	c := New(Options{
		HTTP: srv.Client(), BaseURL: srv.URL, APIKey: "key", APISecret: "apisecret",
		Username: "alice", PasswordHash: passHash,
	})
	ctx := context.Background()
	if err := c.Connect(ctx); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if c.SessionKey() != "SESS" {
		t.Fatalf("SessionKey = %q", c.SessionKey())
	}
	tr := Track{Artist: "A", Title: "T", Album: "Al", Duration: 180 * time.Second}
	if err := c.UpdateNowPlaying(ctx, tr); err != nil {
		t.Fatalf("UpdateNowPlaying: %v", err)
	}
	if err := c.Scrobble(ctx, Scrobble{Track: tr, Timestamp: time.Unix(1700000000, 0)}); err != nil {
		t.Fatalf("Scrobble: %v", err)
	}
	want := []string{"auth.getMobileSession", "track.updateNowPlaying", "track.scrobble"}
	if len(methods) != len(want) {
		t.Fatalf("methods = %v", methods)
	}
	for i := range want {
		if methods[i] != want[i] {
			t.Fatalf("methods = %v", methods)
		}
	}
}

func TestExistingSessionKeySkipsAuth(t *testing.T) {
	srv := newServer(t, "s", func(method string, form map[string]string) (int, string) {
		if method != "track.updateNowPlaying" {
			t.Errorf("unexpected call %q", method)
		}
		if form["sk"] != "SK" {
			t.Errorf("sk = %q", form["sk"])
		}
		return 200, `{}`
	})
	c := New(Options{HTTP: srv.Client(), BaseURL: srv.URL, APIKey: "k", APISecret: "s", SessionKey: "SK"})
	if err := c.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateNowPlaying(context.Background(), Track{Artist: "a", Title: "t"}); err != nil {
		t.Fatal(err)
	}
}

func TestAPIError(t *testing.T) {
	srv := newServer(t, "s", func(string, map[string]string) (int, string) {
		return 403, `{"error":9,"message":"Invalid session key"}`
	})
	c := New(Options{HTTP: srv.Client(), BaseURL: srv.URL, APIKey: "k", APISecret: "s", SessionKey: "bad"})
	err := c.Scrobble(context.Background(), Scrobble{Track: Track{Artist: "a", Title: "t"}})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != 9 {
		t.Fatalf("err = %v", err)
	}
}

func TestNotConfigured(t *testing.T) {
	c := New(Options{})
	if err := c.Connect(context.Background()); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v", err)
	}
	c = New(Options{APIKey: "k", APISecret: "s"})
	if err := c.Connect(context.Background()); err == nil {
		t.Fatal("expected missing credentials error")
	}
}

func TestSignExcludesFormat(t *testing.T) {
	form := url.Values{"method": {"x"}, "api_key": {"k"}, "format": {"json"}, "b": {"2"}, "a": {"1"}}
	got := sign(form, "sec")
	sum := md5.Sum([]byte("a1" + "api_keyk" + "b2" + "methodx" + "sec"))
	if want := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("sign = %s want %s", got, want)
	}
}
