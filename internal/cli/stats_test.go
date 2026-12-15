package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestStatsJSON(t *testing.T) {
	r := run(t, runOpts{prep: seedHistory(t)}, "stats", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	var got statsReport
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("decode %q: %v", r.stdout, err)
	}
	if got.TotalPlays != 2 || got.TotalSeconds != 180 {
		t.Errorf("totals = %d plays, %d s", got.TotalPlays, got.TotalSeconds)
	}
	if len(got.TopTracks) != 2 || len(got.TopArtists) != 2 {
		t.Fatalf("top tracks/artists = %d/%d", len(got.TopTracks), len(got.TopArtists))
	}
	if got.TopTracks[0].Title != "Genesis" || got.TopTracks[0].Artist != "Justice" || got.TopTracks[0].ListenedSeconds != 90 {
		t.Errorf("top track = %+v", got.TopTracks[0])
	}
	if got.TopArtists[0].Artist != "Daft Punk" || got.TopArtists[1].Artist != "Justice" {
		t.Errorf("top artists = %+v", got.TopArtists)
	}
	if len(got.ByDay) != 1 || got.ByDay[0].Date != time.Now().Format("2006-01-02") || got.ByDay[0].Plays != 2 {
		t.Errorf("by_day = %+v", got.ByDay)
	}
}

func TestStatsPipedIsPlain(t *testing.T) {
	r := run(t, runOpts{prep: seedHistory(t)}, "stats")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if strings.Contains(r.stdout, "\x1b[") {
		t.Errorf("piped output carries ANSI: %q", r.stdout)
	}
	for _, want := range []string{"2 plays", "3 m 00 s", "Daft Punk", "Justice", "Top tracks", "Top artists"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output missing %q:\n%s", want, r.stdout)
		}
	}
}

func TestStatsEmpty(t *testing.T) {
	r := run(t, runOpts{tty: true}, "stats")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "Nothing played yet") {
		t.Errorf("output = %q", r.stdout)
	}
	r = run(t, runOpts{}, "stats", "--json")
	if strings.TrimSpace(r.stdout) != `{"total_plays":0,"total_seconds":0,"top_tracks":[],"top_artists":[],"by_day":[]}` {
		t.Errorf("json = %s", r.stdout)
	}
}
