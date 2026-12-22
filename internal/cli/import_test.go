package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/spotify"
	"github.com/Franciss-Prog/go-ytm/internal/style"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

type importFakeFetcher struct {
	playlists map[string]spotify.Playlist
	err       error
}

func (f importFakeFetcher) Extract(_ context.Context, url string) (spotify.Playlist, error) {
	if f.err != nil {
		return spotify.Playlist{}, f.err
	}
	if pl, ok := f.playlists[url]; ok {
		return pl, nil
	}
	return spotify.Playlist{}, errors.New("not found")
}

type importFakeYT struct {
	ytmusic.Client
	createdName string
	createdDesc string
	privacy     string
	batches     [][]string
	searchErr   map[string]error
}

func (f *importFakeYT) Search(_ context.Context, q string, _ ytmusic.SearchFilter, _ int) (ytmusic.SearchResults, error) {
	if err := f.searchErr[q]; err != nil {
		return ytmusic.SearchResults{}, err
	}
	exact := map[string][2]string{
		"Exact Song Artist A": {"Exact Song", "Artist A"},
		"Exact One Artist A":  {"Exact One", "Artist A"},
		"Exact Two Artist B":  {"Exact Two", "Artist B"},
	}
	if pair, ok := exact[q]; ok {
		return ytmusic.SearchResults{Items: []ytmusic.SearchResult{
			{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "vid-exact", Title: pair[0], Artists: []ytmusic.Artist{{Name: pair[1]}}}},
		}}, nil
	}
	if q == "Nothing Song Artist C" {
		return ytmusic.SearchResults{}, errors.New("search failed")
	}
	return ytmusic.SearchResults{Items: []ytmusic.SearchResult{
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: "vid-other", Title: "Totally Unrelated", Artists: []ytmusic.Artist{{Name: "Nobody"}}}},
	}}, nil
}

func (f *importFakeYT) CreatePlaylist(_ context.Context, title, desc, privacy string, ids []string) (string, error) {
	f.createdName, f.createdDesc, f.privacy = title, desc, privacy
	f.batches = append(f.batches, ids)
	return "PLnew", nil
}

func (f *importFakeYT) AddPlaylistItems(_ context.Context, _ string, ids []string, _ bool) error {
	f.batches = append(f.batches, ids)
	return nil
}

func withImportFakes(t *testing.T, fetcher spotify.Fetcher, yt *importFakeYT) {
	t.Helper()
	prevYT, prevF := YTMusicFactory, SpotifyExtractorFactory
	YTMusicFactory = func(ytmusic.Options) ytmusic.Client { return yt }
	SpotifyExtractorFactory = func(spotify.Options) spotify.Fetcher { return fetcher }
	t.Cleanup(func() { YTMusicFactory, SpotifyExtractorFactory = prevYT, prevF })
}

func importTestPlaylist(name string, tracks ...spotify.Track) spotify.Playlist {
	return spotify.Playlist{Name: name, Tracks: tracks}
}

func TestImportJSON(t *testing.T) {
	url := "https://open.spotify.com/playlist/PL1"
	fetcher := importFakeFetcher{playlists: map[string]spotify.Playlist{
		url: importTestPlaylist("Road Trip",
			spotify.Track{Title: "Exact Song", Artist: "Artist A"},
			spotify.Track{Title: "Ambiguous Song", Artist: "Artist B"},
			spotify.Track{Title: "Nothing Song", Artist: "Artist C"},
		),
	}}
	yt := &importFakeYT{}
	withImportFakes(t, fetcher, yt)
	r := run(t, runOpts{prep: saveSession(t, "__Secure-3PAPISID=good")}, "import", "--yes", "--json", url)
	if r.code != 0 {
		t.Fatalf("code=%d stderr=%s", r.code, r.stderr)
	}
	assertNoANSI(t, r.stdout)
	var rep importReport
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatalf("%v\n%s", err, r.stdout)
	}
	if rep.Matched != 1 || rep.Skipped != 2 || rep.NeedsInput != 1 {
		t.Fatalf("report counts = %+v", rep)
	}
	if rep.Playlist == nil || rep.Playlist.ID != "PLnew" || rep.Playlist.Name != "Road Trip" {
		t.Fatalf("playlist = %+v", rep.Playlist)
	}
	if yt.createdName != "Road Trip" || yt.createdDesc != "Imported from Spotify: Road Trip" || yt.privacy != ytmusic.PrivacyPrivate {
		t.Fatalf("create = %q %q %q", yt.createdName, yt.createdDesc, yt.privacy)
	}
	if len(yt.batches) != 1 || len(yt.batches[0]) != 1 || yt.batches[0][0] != "vid-exact" {
		t.Fatalf("batches = %v", yt.batches)
	}
	if len(rep.Tracks) != 3 || rep.Tracks[0].VideoID != "vid-exact" || rep.Tracks[1].Match != spotify.MatchMultiple || rep.Tracks[2].Match != spotify.MatchNone {
		t.Fatalf("tracks = %+v", rep.Tracks)
	}
}

func TestImportPlain(t *testing.T) {
	url := "https://open.spotify.com/playlist/PL1"
	fetcher := importFakeFetcher{playlists: map[string]spotify.Playlist{
		url: importTestPlaylist("Road Trip", spotify.Track{Title: "Exact Song", Artist: "Artist A"}),
	}}
	withImportFakes(t, fetcher, &importFakeYT{})
	r := run(t, runOpts{prep: saveSession(t, "__Secure-3PAPISID=good")}, "import", "--yes", url)
	if r.code != 0 {
		t.Fatalf("code=%d stderr=%s", r.code, r.stderr)
	}
	assertNoANSI(t, r.stdout)
	if !strings.Contains(r.stdout, "Exact Song — Artist A") || !strings.Contains(r.stdout, "Created “Road Trip” with 1 tracks") {
		t.Fatalf("output:\n%s", r.stdout)
	}
}

func TestImportMultiName(t *testing.T) {
	u1 := "https://open.spotify.com/playlist/PL1"
	u2 := "https://open.spotify.com/album/AL2"
	fetcher := importFakeFetcher{playlists: map[string]spotify.Playlist{
		u1: importTestPlaylist("Part One", spotify.Track{Title: "Exact One", Artist: "Artist A"}),
		u2: importTestPlaylist("Part Two", spotify.Track{Title: "Exact Two", Artist: "Artist B"}),
	}}
	yt := &importFakeYT{}
	withImportFakes(t, fetcher, yt)
	r := run(t, runOpts{prep: saveSession(t, "__Secure-3PAPISID=good")}, "import", "--multi", "--name", "Combined", "--yes", "--json", u1, u2)
	if r.code != 0 {
		t.Fatalf("code=%d stderr=%s", r.code, r.stderr)
	}
	var rep importReport
	if err := json.Unmarshal([]byte(r.stdout), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Matched != 2 || rep.Playlist == nil || rep.Playlist.Name != "Combined" || len(rep.Sources) != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if yt.createdDesc != "Imported from Spotify: Part One, Part Two" {
		t.Fatalf("desc = %q", yt.createdDesc)
	}
	if len(yt.batches) != 1 || len(yt.batches[0]) != 2 {
		t.Fatalf("batches = %v", yt.batches)
	}
}

func TestImportErrors(t *testing.T) {
	withImportFakes(t, importFakeFetcher{}, &importFakeYT{})
	r := run(t, runOpts{}, "import", "https://example.com/playlist/x")
	if r.code != ExitUsage {
		t.Fatalf("invalid url code = %d", r.code)
	}
	r = run(t, runOpts{prep: saveSession(t, "__Secure-3PAPISID=good")}, "import", "--yes", "https://open.spotify.com/playlist/A", "https://open.spotify.com/playlist/B")
	if r.code != ExitUsage {
		t.Fatalf("multiple urls without --multi code = %d", r.code)
	}
	r = run(t, runOpts{}, "import", "--yes", "https://open.spotify.com/playlist/A")
	if r.code != ExitUnauth {
		t.Fatalf("signed out code = %d stderr=%s", r.code, r.stderr)
	}
	fetcher := importFakeFetcher{err: errors.New("network down")}
	withImportFakes(t, fetcher, &importFakeYT{})
	r = run(t, runOpts{prep: saveSession(t, "__Secure-3PAPISID=good")}, "import", "--yes", "https://open.spotify.com/playlist/A")
	if r.code != ExitFailure || !strings.Contains(r.stderr, "fetch the Spotify playlist") {
		t.Fatalf("fetch error: code=%d stderr=%s", r.code, r.stderr)
	}
}

func keyMsg(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: code, Text: text})
}

func TestImportModelPickerAndName(t *testing.T) {
	api := &importFakeYT{}
	r := style.New(style.Options{})
	m := newImportModel(context.Background(), []string{"u"}, importOpts{}, importFakeFetcher{}, api, r)
	m.pls = []spotify.Playlist{importTestPlaylist("Src")}
	m.results = []spotify.Result{
		{
			Track: spotify.Track{Title: "Amb", Artist: "A"}, Type: spotify.MatchMultiple,
			Candidates: []ytmusic.Track{
				{VideoID: "v1", Title: "Candidate One", Artists: []ytmusic.Artist{{Name: "A"}}},
				{VideoID: "v2", Title: "Candidate Two", Artists: []ytmusic.Artist{{Name: "A"}}},
			},
		},
	}
	if cmd := m.afterMatch(); cmd != nil {
		t.Fatal("picker should not return a command")
	}
	if m.phase != phasePick {
		t.Fatalf("phase = %v", m.phase)
	}
	m.Update(keyMsg('j', "j"))
	m.Update(keyMsg(tea.KeyEnter, ""))
	if m.results[0].Selected == nil || m.results[0].Selected.VideoID != "v2" || m.results[0].Type != spotify.MatchExact {
		t.Fatalf("selected = %+v", m.results[0])
	}
	if m.phase != phaseName {
		t.Fatalf("phase after pick = %v", m.phase)
	}
	// Name input starts with the source name; replace it with "My List".
	_, _ = m.Update(keyMsg(tea.KeyBackspace, ""))
	_, _ = m.Update(keyMsg(tea.KeyBackspace, ""))
	_, _ = m.Update(keyMsg(tea.KeyBackspace, ""))
	_, _ = m.Update(keyMsg('M', "M"))
	_, _ = m.Update(keyMsg('y', "y"))
	_, _ = m.Update(keyMsg(tea.KeyEnter, ""))
	if m.phase != phaseCreate || m.name != "My" {
		t.Fatalf("phase=%v name=%q", m.phase, m.name)
	}
	// Create now (the command returns a message through tea; call directly).
	msg := m.startCreate()()
	if _, ok := msg.(importCreatedMsg); !ok {
		t.Fatalf("msg = %T", msg)
	}
	_, _ = m.Update(msg)
	if m.phase != phaseDone || m.created == nil || m.created.ID != "PLnew" || api.createdName != "My" {
		t.Fatalf("phase=%v created=%+v name=%q", m.phase, m.created, api.createdName)
	}
	if len(api.batches) != 1 || api.batches[0][0] != "v2" {
		t.Fatalf("batches = %v", api.batches)
	}
}

func TestImportModelYesSkipsPicker(t *testing.T) {
	api := &importFakeYT{}
	m := newImportModel(context.Background(), []string{"u"}, importOpts{yes: true}, importFakeFetcher{}, api, style.New(style.Options{}))
	m.pls = []spotify.Playlist{importTestPlaylist("Src")}
	m.results = []spotify.Result{
		{Track: spotify.Track{Title: "Amb"}, Type: spotify.MatchMultiple, Candidates: []ytmusic.Track{{VideoID: "v1"}}},
		{Track: spotify.Track{Title: "Exact"}, Type: spotify.MatchExact, Selected: &ytmusic.Track{VideoID: "v2"}},
	}
	cmd := m.afterMatch()
	if m.phase != phaseCreate || cmd == nil {
		t.Fatalf("phase=%v cmd=%v", m.phase, cmd)
	}
	if m.name != "Src" {
		t.Fatalf("name = %q", m.name)
	}
}

func TestImportModelSkip(t *testing.T) {
	m := newImportModel(context.Background(), []string{"u"}, importOpts{name: "N"}, importFakeFetcher{}, &importFakeYT{}, style.New(style.Options{}))
	m.pls = []spotify.Playlist{importTestPlaylist("Src")}
	m.results = []spotify.Result{
		{Track: spotify.Track{Title: "Amb"}, Type: spotify.MatchMultiple, Candidates: []ytmusic.Track{{VideoID: "v1"}}},
		{Track: spotify.Track{Title: "Exact"}, Type: spotify.MatchExact, Selected: &ytmusic.Track{VideoID: "v2"}},
	}
	m.afterMatch()
	_, _ = m.Update(keyMsg('s', "s"))
	// advancePicker returned the create command via Update? Update discards it in this direct call;
	// check state instead: with a name set it moves straight to creation.
	if m.phase != phaseCreate {
		t.Fatalf("phase = %v", m.phase)
	}
	if m.results[0].Selected != nil {
		t.Fatalf("skipped track selected: %+v", m.results[0])
	}
}
