package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/spotify"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

type fakeSpotify struct {
	playlists map[string]spotify.Playlist
	calls     []string
}

func (f *fakeSpotify) Extract(_ context.Context, url string) (spotify.Playlist, error) {
	f.calls = append(f.calls, url)
	return f.playlists[url], nil
}

func typeText(h pbHarness, s string) {
	for _, r := range s {
		h.keys(ch(r))
	}
}

func spotifyModel(t *testing.T, f spotify.Fetcher) (pbHarness, *fakeAPI) {
	t.Helper()
	fa := newFakeAPI()
	fa.search = []ytmusic.SearchResult{
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "v1", Title: "Song One", Artists: []ytmusic.Artist{{Name: "Artist A"}}}},
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "v2", Title: "Song One (Live)", Artists: []ytmusic.Artist{{Name: "Artist A"}}}},
	}
	h := newPB(t, func(o *Options) {
		o.Spotify = f
		o.API = fa
	})
	return h, fa
}

func TestSpotifyImportSingle(t *testing.T) {
	url := "https://open.spotify.com/playlist/PL1"
	f := &fakeSpotify{playlists: map[string]spotify.Playlist{
		url: {Name: "Road Trip", Tracks: []spotify.Track{
			{Title: "Song One", Artist: "Artist A"},
			{Title: "Unknown Tune", Artist: "Nobody"},
		}},
	}}
	h, _ := spotifyModel(t, f)
	h.keys(ch('I'))
	p, ok := h.m.popup.(*spotifyImport)
	if !ok || p.phase != siInput || p.mode != siSingle {
		t.Fatalf("popup = %#v", h.m.popup)
	}
	typeText(h, url)
	h.keys(kEnter)
	if p.phase != siDisambig || len(p.queue) != 1 {
		t.Fatalf("phase=%v queue=%v results=%+v", p.phase, p.queue, p.results)
	}
	if out := plain(h.m); !strings.Contains(out, "Unknown Tune") || !strings.Contains(out, "Song One") {
		t.Fatalf("picker view:\n%s", out)
	}
	h.keys(ch('j'), kEnter)
	if p.results[1].Selected == nil || p.results[1].Selected.VideoID != "v2" {
		t.Fatalf("selected = %+v", p.results[1].Selected)
	}
	if p.phase != siSummary {
		t.Fatalf("phase after pick = %v", p.phase)
	}
	if string(p.name) != "Road Trip" {
		t.Fatalf("default name = %q", string(p.name))
	}
	h.keys(kEnter)
	if p.phase != siDone || p.createdID != "PLnew" {
		t.Fatalf("phase=%v id=%q err=%q", p.phase, p.createdID, p.err)
	}
	got := edits(h)
	if !contains(got, "create Road Trip PRIVATE [v1 v2]") {
		t.Fatalf("edits = %v", got)
	}
	h.keys(kEnter)
	if h.m.popup != nil {
		t.Fatal("enter on done did not close the popup")
	}
}

func TestSpotifyImportMulti(t *testing.T) {
	u1 := "https://open.spotify.com/playlist/P1"
	u2 := "https://open.spotify.com/album/A2"
	f := &fakeSpotify{playlists: map[string]spotify.Playlist{
		u1: {Name: "Part One", Tracks: []spotify.Track{{Title: "Song One", Artist: "Artist A"}}},
		u2: {Name: "Part Two", Tracks: []spotify.Track{{Title: "Song One", Artist: "Artist A"}}},
	}}
	h, _ := spotifyModel(t, f)
	h.keys(ch('I'), kTab)
	p := h.m.popup.(*spotifyImport)
	if p.mode != siMulti {
		t.Fatalf("mode = %v", p.mode)
	}
	typeText(h, "Combined")
	h.keys(kEnter)
	if p.phase != siMultiURLs {
		t.Fatalf("phase = %v", p.phase)
	}
	typeText(h, u1+" "+u2)
	h.keys(kEnter)
	if p.phase != siSummary {
		t.Fatalf("phase=%v err=%q", p.phase, p.err)
	}
	if string(p.name) != "Imported Playlist" {
		t.Fatalf("multi default name = %q", string(p.name))
	}
	h.keys(kEnter)
	if p.phase != siDone || p.createdID != "PLnew" {
		t.Fatalf("phase=%v err=%q", p.phase, p.err)
	}
	got := edits(h)
	want := "create Imported Playlist PRIVATE [v1 v1]"
	if !contains(got, want) {
		t.Fatalf("edits = %v", got)
	}
}

func TestSpotifyImportUnavailable(t *testing.T) {
	h, _ := spotifyModel(t, nil)
	h.keys(ch('I'))
	p := h.m.popup.(*spotifyImport)
	typeText(h, "https://open.spotify.com/playlist/PL1")
	h.keys(kEnter)
	if p.err == "" || p.phase != siInput {
		t.Fatalf("phase=%v err=%q", p.phase, p.err)
	}
	h.keys(kEsc)
	if h.m.popup != nil {
		t.Fatal("esc did not close")
	}
}

func TestSpotifyImportInvalidURL(t *testing.T) {
	h, _ := spotifyModel(t, &fakeSpotify{})
	h.keys(ch('I'))
	p := h.m.popup.(*spotifyImport)
	typeText(h, "https://example.com/nope")
	h.keys(kEnter)
	if p.err == "" || p.phase != siInput {
		t.Fatalf("phase=%v err=%q", p.phase, p.err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
