package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

func TestParseURL(t *testing.T) {
	cases := []struct {
		in   string
		kind Kind
		id   string
		ok   bool
	}{
		{"https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M", KindPlaylist, "37i9dQZF1DXcBWIGoYBM5M", true},
		{"https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M?si=abc", KindPlaylist, "37i9dQZF1DXcBWIGoYBM5M", true},
		{"https://open.spotify.com/intl-de/album/4aawyAB9vmqN3uQ7FjRGTy", KindAlbum, "4aawyAB9vmqN3uQ7FjRGTy", true},
		{"https://open.spotify.com/embed/playlist/abc123", KindPlaylist, "abc123", true},
		{"spotify:album:xyz789", KindAlbum, "xyz789", true},
		{"https://open.spotify.com/track/abc", "", "", false},
		{"https://example.com/playlist/abc", "", "", false},
		{"https://open.spotify.com/playlist/", "", "", false},
		{"not a url", "", "", false},
	}
	for _, c := range cases {
		k, id, err := ParseURL(c.in)
		if c.ok {
			if err != nil || k != c.kind || id != c.id {
				t.Errorf("ParseURL(%q) = %q, %q, %v", c.in, k, id, err)
			}
		} else if !errors.Is(err, ErrInvalidURL) {
			t.Errorf("ParseURL(%q) err = %v, want ErrInvalidURL", c.in, err)
		}
	}
}

const embedHTML = `<html><head><script id="__NEXT_DATA__" type="application/json">` +
	`{"props":{"pageProps":{"state":{"data":{"entity":{"type":"playlist","name":"Road Trip","title":"Road Trip",` +
	`"trackList":[{"uri":"spotify:track:t1","title":"Stop The Wedding!","subtitle":"Ashe","duration":198840,"entityType":"track"},` +
	`{"uri":"spotify:track:t2","title":"Global Warming (feat. Sensato)","subtitle":"Pitbull,\u00a0Sensato","duration":85400,"entityType":"track"}]}}}}}}` +
	`</script></head></html>`

func TestExtractorScraper(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(embedHTML))
	}))
	defer srv.Close()
	e := NewExtractor(Options{HTTP: srv.Client(), BaseURL: srv.URL, ConfigDir: t.TempDir()})
	pl, err := e.Extract(context.Background(), "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/embed/playlist/37i9dQZF1DXcBWIGoYBM5M" {
		t.Fatalf("path = %q", gotPath)
	}
	if pl.Name != "Road Trip" || len(pl.Tracks) != 2 {
		t.Fatalf("playlist = %+v", pl)
	}
	if pl.Tracks[0].Title != "Stop The Wedding!" || pl.Tracks[0].Artist != "Ashe" || pl.Tracks[0].Duration != 198840*time.Millisecond {
		t.Fatalf("track 0 = %+v", pl.Tracks[0])
	}
	if pl.Tracks[1].Artist != "Pitbull, Sensato" {
		t.Fatalf("track 1 artist = %q", pl.Tracks[1].Artist)
	}
	if pl.Tracks[1].ID != "t2" {
		t.Fatalf("track 1 id = %q", pl.Tracks[1].ID)
	}
}

func TestExtractorAPIWithPagination(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token":
			if u, p, ok := r.BasicAuth(); !ok || u != "cid" || p != "secret" {
				t.Errorf("basic auth = %q %q %v", u, p, ok)
			}
			if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "client_credentials" {
				t.Errorf("token form: %v", r.PostForm)
			}
			_, _ = w.Write([]byte(`{"access_token":"tok"}`))
		case "/v1/playlists/PL1":
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("auth = %q", r.Header.Get("Authorization"))
			}
			next := srv.URL + "/v1/playlists/PL1/tracks?offset=1"
			_, _ = fmt.Fprintf(w, `{"name":"API List","tracks":{"items":[{"track":{"id":"a","name":"One","artists":[{"name":"A"}],"album":{"name":"Al"},"duration_ms":1000}}],"next":%q}}`, next)
		case "/v1/playlists/PL1/tracks":
			_, _ = w.Write([]byte(`{"items":[{"track":{"id":"b","name":"Two","artists":[{"name":"B"},{"name":"C"}],"duration_ms":2000}}],"next":null}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	creds, _ := json.Marshal(Credentials{ClientID: "cid", ClientSecret: "secret"})
	if err := os.WriteFile(filepath.Join(dir, "spotify.json"), creds, 0o600); err != nil {
		t.Fatal(err)
	}
	e := NewExtractor(Options{HTTP: srv.Client(), ConfigDir: dir, AccountsURL: srv.URL, APIBaseURL: srv.URL, BaseURL: srv.URL})
	pl, err := e.Extract(context.Background(), "https://open.spotify.com/playlist/PL1")
	if err != nil {
		t.Fatal(err)
	}
	if pl.Name != "API List" || len(pl.Tracks) != 2 {
		t.Fatalf("playlist = %+v", pl)
	}
	if pl.Tracks[1].Artist != "B, C" || pl.Tracks[1].Duration != 2*time.Second {
		t.Fatalf("track = %+v", pl.Tracks[1])
	}
}

func TestExtractorAPIFallsBackToScraper(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/token":
			w.WriteHeader(500)
		case "/embed/album/AL1":
			_, _ = w.Write([]byte(embedHTML))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	creds, _ := json.Marshal(Credentials{ClientID: "cid", ClientSecret: "secret"})
	_ = os.WriteFile(filepath.Join(dir, "spotify.json"), creds, 0o600)
	e := NewExtractor(Options{HTTP: srv.Client(), ConfigDir: dir, AccountsURL: srv.URL, APIBaseURL: srv.URL, BaseURL: srv.URL})
	pl, err := e.Extract(context.Background(), "https://open.spotify.com/album/AL1")
	if err != nil {
		t.Fatal(err)
	}
	if pl.Name != "Road Trip" || len(pl.Tracks) != 2 {
		t.Fatalf("playlist = %+v", pl)
	}
}

func TestRatio(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"this is a test", "this is a test!", 97},
		{"abc", "abc", 100},
		{"", "", 100},
		{"abc", "xyz", 0},
		{"get lucky", "get lucky", 100},
	}
	for _, c := range cases {
		if got := ratio(c.a, c.b); got != c.want {
			t.Errorf("ratio(%q, %q) = %d want %d", c.a, c.b, got, c.want)
		}
	}
}

type fakeSearcher struct {
	results ytmusic.SearchResults
	err     error
	query   string
}

func (f *fakeSearcher) Search(_ context.Context, q string, _ ytmusic.SearchFilter, _ int) (ytmusic.SearchResults, error) {
	f.query = q
	return f.results, f.err
}

func TestMatchExact(t *testing.T) {
	api := &fakeSearcher{results: ytmusic.SearchResults{Items: []ytmusic.SearchResult{
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "v1", Title: "Get Lucky", Artists: []ytmusic.Artist{{Name: "Daft Punk"}}}},
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "v2", Title: "Something Else", Artists: []ytmusic.Artist{{Name: "Other"}}}},
	}}}
	r := Match(context.Background(), api, Track{Title: "Get Lucky", Artist: "Daft Punk"})
	if r.Type != MatchExact || r.Selected == nil || r.Selected.VideoID != "v1" || r.Score != 100 {
		t.Fatalf("result = %+v", r)
	}
	if api.query != "Get Lucky Daft Punk" {
		t.Fatalf("query = %q", api.query)
	}
	if ids := VideoIDs([]Result{r}); len(ids) != 1 || ids[0] != "v1" {
		t.Fatalf("ids = %v", ids)
	}
}

func TestMatchMultipleAndNone(t *testing.T) {
	api := &fakeSearcher{results: ytmusic.SearchResults{Items: []ytmusic.SearchResult{
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "v1", Title: "Completely Different", Artists: []ytmusic.Artist{{Name: "Nobody"}}}},
	}}}
	r := Match(context.Background(), api, Track{Title: "Get Lucky", Artist: "Daft Punk"})
	if r.Type != MatchMultiple || r.Selected != nil || len(r.Candidates) != 1 {
		t.Fatalf("result = %+v", r)
	}
	empty := &fakeSearcher{err: errors.New("boom")}
	if r := Match(context.Background(), empty, Track{Title: "x"}); r.Type != MatchNone {
		t.Fatalf("result = %+v", r)
	}
	if r := Match(context.Background(), nil, Track{Title: "x"}); r.Type != MatchNone {
		t.Fatalf("nil searcher: %+v", r)
	}
}

func TestScoreWeights(t *testing.T) {
	sp := Track{Title: "abcdefghij", Artist: "12345"}
	yt := ytmusic.Track{Title: "abcdefghij", Artists: []ytmusic.Artist{{Name: "12345"}}}
	if s := Score(sp, yt); s != 100 {
		t.Fatalf("score = %d", s)
	}
	yt.Artists = []ytmusic.Artist{{Name: "zzzzz"}}
	s := Score(sp, yt)
	if s != 60 {
		t.Fatalf("title-only score = %d", s)
	}
	if strings.Contains(ytArtist(ytmusic.Track{}), "x") {
		t.Fatal("unreachable")
	}
}
