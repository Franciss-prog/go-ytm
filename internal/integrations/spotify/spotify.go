// Package spotify extracts playlist and album tracks from Spotify and
// matches them against YouTube Music search results.
//
// Extraction follows ytm-player's services/spotify_import.py: the Web API
// (client credentials from <config>/spotify.json) is tried first, then the
// public embed page as a fallback. Matching weights title 60% and artist
// 40% with a 85% auto-accept threshold.
package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Default endpoints.
const (
	DefaultBaseURL     = "https://open.spotify.com"
	DefaultAPIBaseURL  = "https://api.spotify.com"
	DefaultAccountsURL = "https://accounts.spotify.com"
)

// Kind is the Spotify entity kind an import URL names.
type Kind string

// Supported kinds.
const (
	KindPlaylist Kind = "playlist"
	KindAlbum    Kind = "album"
)

// ErrInvalidURL means the argument is not a Spotify playlist or album URL.
var ErrInvalidURL = errors.New("spotify: expected a playlist or album URL")

// Track is one Spotify track normalized for matching.
type Track struct {
	ID       string        `json:"id,omitempty"`
	Title    string        `json:"title"`
	Artist   string        `json:"artist"`
	Album    string        `json:"album,omitempty"`
	Duration time.Duration `json:"-"`
}

// Playlist is the extracted source: a playlist or album with its tracks.
type Playlist struct {
	Name   string  `json:"name"`
	Kind   Kind    `json:"kind,omitempty"`
	ID     string  `json:"id,omitempty"`
	Tracks []Track `json:"tracks"`
}

// ParseURL returns the kind and id of a Spotify playlist or album link.
// Accepts open.spotify.com URLs (with intl-xx prefixes and query strings),
// embed URLs and spotify:playlist:<id> URIs.
func ParseURL(raw string) (Kind, string, error) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "spotify:") {
		parts := strings.Split(s, ":")
		if len(parts) == 3 && (Kind(parts[1]) == KindPlaylist || Kind(parts[1]) == KindAlbum) && isID(parts[2]) {
			return Kind(parts[1]), parts[2], nil
		}
		return "", "", ErrInvalidURL
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", ErrInvalidURL
	}
	if h := strings.ToLower(u.Host); h != "open.spotify.com" && !strings.HasSuffix(h, ".open.spotify.com") {
		return "", "", ErrInvalidURL
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Skip an intl-xx prefix and the optional embed segment.
	i := 0
	if len(segs) > 0 && strings.HasPrefix(segs[0], "intl-") {
		i++
	}
	if i < len(segs) && segs[i] == "embed" {
		i++
	}
	if i+1 >= len(segs) {
		return "", "", ErrInvalidURL
	}
	k := Kind(segs[i])
	if (k != KindPlaylist && k != KindAlbum) || !isID(segs[i+1]) {
		return "", "", ErrInvalidURL
	}
	return k, segs[i+1], nil
}

func isID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// Credentials are the Spotify Web API client credentials.
type Credentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// LoadCredentials reads <dir>/spotify.json. A missing or invalid file
// returns nil (the scraper fallback is used).
func LoadCredentials(dir string) *Credentials {
	if dir == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(dir, "spotify.json"))
	if err != nil {
		return nil
	}
	var c Credentials
	if json.Unmarshal(b, &c) != nil || c.ClientID == "" || c.ClientSecret == "" {
		return nil
	}
	return &c
}

// Options configure an Extractor.
type Options struct {
	HTTP        *http.Client // default http.DefaultClient
	ConfigDir   string       // holds spotify.json
	BaseURL     string       // default DefaultBaseURL (embed scraper)
	APIBaseURL  string       // default DefaultAPIBaseURL
	AccountsURL string       // default DefaultAccountsURL
	Log         *slog.Logger
}

// Extractor fetches playlists and albums from Spotify.
type Extractor struct {
	http        *http.Client
	creds       *Credentials
	base        string
	apiBase     string
	accountsURL string
	log         *slog.Logger
}

// NewExtractor builds an extractor from o.
func NewExtractor(o Options) *Extractor {
	e := &Extractor{
		http: o.HTTP, creds: LoadCredentials(o.ConfigDir),
		base: o.BaseURL, apiBase: o.APIBaseURL, accountsURL: o.AccountsURL, log: o.Log,
	}
	if e.http == nil {
		e.http = http.DefaultClient
	}
	if e.base == "" {
		e.base = DefaultBaseURL
	}
	if e.apiBase == "" {
		e.apiBase = DefaultAPIBaseURL
	}
	if e.accountsURL == "" {
		e.accountsURL = DefaultAccountsURL
	}
	if e.log == nil {
		e.log = slog.New(slog.DiscardHandler)
	}
	return e
}

// Fetcher extracts playlists and albums (*Extractor implements it).
type Fetcher interface {
	Extract(ctx context.Context, rawURL string) (Playlist, error)
}

// Extract fetches the playlist or album at rawURL. With credentials it
// tries the Web API first and falls back to the embed scraper on error.
func (e *Extractor) Extract(ctx context.Context, rawURL string) (Playlist, error) {
	kind, id, err := ParseURL(rawURL)
	if err != nil {
		return Playlist{}, err
	}
	if e.creds != nil {
		pl, err := e.extractAPI(ctx, kind, id)
		if err == nil {
			return pl, nil
		}
		e.log.Warn("spotify api extraction failed, falling back to scraper", "err", err)
	}
	pl, err := e.extractScraper(ctx, kind, id)
	if err != nil {
		return Playlist{}, err
	}
	return pl, nil
}

func (e *Extractor) token(ctx context.Context) (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.accountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(e.creds.ClientID, e.creds.ClientSecret)
	resp, err := e.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("spotify: token: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", fmt.Errorf("spotify: token: HTTP %d", resp.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("spotify: token: %w", err)
	}
	if out.AccessToken == "" {
		return "", errors.New("spotify: token response is empty")
	}
	return out.AccessToken, nil
}

type apiArtist struct {
	Name string `json:"name"`
}

type apiTrack struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Artists    []apiArtist            `json:"artists"`
	Album      *struct{ Name string } `json:"album"`
	DurationMS int                    `json:"duration_ms"`
}

type apiPage struct {
	Items []struct {
		Track *apiTrack `json:"track"`
		// Album track pages put the track fields on the item itself.
		apiTrack
	} `json:"items"`
	Next string `json:"next"`
}

func (e *Extractor) getAPI(ctx context.Context, tok, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	resp, err := e.http.Do(req)
	if err != nil {
		return fmt.Errorf("spotify: api: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("spotify: api: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("spotify: api: %w", err)
	}
	return nil
}

func (e *Extractor) extractAPI(ctx context.Context, kind Kind, id string) (Playlist, error) {
	tok, err := e.token(ctx)
	if err != nil {
		return Playlist{}, err
	}
	var head struct {
		Name   string  `json:"name"`
		Tracks apiPage `json:"tracks"`
	}
	if err := e.getAPI(ctx, tok, e.apiBase+"/v1/"+string(kind)+"s/"+id, &head); err != nil {
		return Playlist{}, err
	}
	pl := Playlist{Name: head.Name, Kind: kind, ID: id}
	page := head.Tracks
	for {
		for _, it := range page.Items {
			tr := it.Track
			if tr == nil {
				tr = &it.apiTrack
			}
			if tr.Name == "" {
				continue
			}
			pl.Tracks = append(pl.Tracks, toTrack(tr))
		}
		if page.Next == "" {
			break
		}
		var next apiPage
		if err := e.getAPI(ctx, tok, page.Next, &next); err != nil {
			return Playlist{}, err
		}
		page = next
	}
	if pl.Name == "" {
		pl.Name = importedName(kind)
	}
	return pl, nil
}

func importedName(k Kind) string {
	if k == KindAlbum {
		return "Imported Album"
	}
	return "Imported Playlist"
}

func toTrack(t *apiTrack) Track {
	names := make([]string, 0, len(t.Artists))
	for _, a := range t.Artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	artist := strings.Join(names, ", ")
	if artist == "" {
		artist = "Unknown"
	}
	album := ""
	if t.Album != nil {
		album = t.Album.Name
	}
	return Track{
		ID: t.ID, Title: t.Name, Artist: artist, Album: album,
		Duration: time.Duration(t.DurationMS) * time.Millisecond,
	}
}

var nextDataRE = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__" type="application/json">(.*?)</script>`)

type embedEntity struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	TrackList []struct {
		Title      string `json:"title"`
		Subtitle   string `json:"subtitle"`
		Duration   int    `json:"duration"`
		EntityType string `json:"entityType"`
		URI        string `json:"uri"`
	} `json:"trackList"`
}

// extractScraper reads the public embed page's __NEXT_DATA__ JSON.
func (e *Extractor) extractScraper(ctx context.Context, kind Kind, id string) (Playlist, error) {
	u := e.base + "/embed/" + string(kind) + "/" + id
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Playlist{}, err
	}
	resp, err := e.http.Do(req)
	if err != nil {
		return Playlist{}, fmt.Errorf("spotify: embed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Playlist{}, fmt.Errorf("spotify: embed: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Playlist{}, fmt.Errorf("spotify: embed: %w", err)
	}
	m := nextDataRE.FindSubmatch(body)
	if m == nil {
		return Playlist{}, errors.New("spotify: embed page has no __NEXT_DATA__")
	}
	var data struct {
		Props struct {
			PageProps struct {
				State struct {
					Data struct {
						Entity embedEntity `json:"entity"`
					} `json:"data"`
				} `json:"state"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal(m[1], &data); err != nil {
		return Playlist{}, fmt.Errorf("spotify: embed json: %w", err)
	}
	ent := data.Props.PageProps.State.Data.Entity
	name := ent.Name
	if name == "" {
		name = ent.Title
	}
	if name == "" {
		name = importedName(kind)
	}
	pl := Playlist{Name: name, Kind: kind, ID: id}
	for _, t := range ent.TrackList {
		if t.Title == "" || (t.EntityType != "" && t.EntityType != "track") {
			continue
		}
		artist := strings.ReplaceAll(t.Subtitle, "\u00a0", " ")
		if artist == "" {
			artist = "Unknown"
		}
		tid := ""
		if parts := strings.Split(t.URI, ":"); len(parts) == 3 {
			tid = parts[2]
		}
		pl.Tracks = append(pl.Tracks, Track{
			ID: tid, Title: t.Title, Artist: artist,
			Duration: time.Duration(t.Duration) * time.Millisecond,
		})
	}
	return pl, nil
}
