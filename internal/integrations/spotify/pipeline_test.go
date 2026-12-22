package spotify

import (
	"context"
	"errors"
	"testing"

	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

type scriptSearcher struct{}

func (s *scriptSearcher) Search(_ context.Context, q string, _ ytmusic.SearchFilter, _ int) (ytmusic.SearchResults, error) {
	if q == "Missing Artist" {
		return ytmusic.SearchResults{}, errors.New("no")
	}
	return ytmusic.SearchResults{Items: []ytmusic.SearchResult{
		{Type: ytmusic.TypeSong, Track: &ytmusic.Track{VideoID: q, Title: q}},
	}}, nil
}

func TestMatchAllOrderAndProgress(t *testing.T) {
	api := &scriptSearcher{}
	tracks := []Track{
		{Title: "A", Artist: "x"},
		{Title: "Missing", Artist: "Artist"},
		{Title: "C", Artist: "y"},
	}
	progress := 0
	results := MatchAll(context.Background(), api, tracks, func(done, total int) {
		if total != 3 || done < 1 || done > 3 {
			t.Errorf("progress = %d/%d", done, total)
		}
		progress++
	})
	if progress != 3 {
		t.Fatalf("progress calls = %d", progress)
	}
	if len(results) != 3 || results[0].Track.Title != "A" || results[1].Track.Title != "Missing" || results[2].Track.Title != "C" {
		t.Fatalf("results = %+v", results)
	}
	if results[1].Type != MatchNone {
		t.Fatalf("missing = %+v", results[1])
	}
}

func TestMatchAllEmpty(t *testing.T) {
	if r := MatchAll(context.Background(), nil, nil, nil); len(r) != 0 {
		t.Fatalf("results = %+v", r)
	}
}

type fakeCreator struct {
	created string
	desc    string
	privacy string
	batches [][]string
	failAdd bool
}

func (f *fakeCreator) CreatePlaylist(_ context.Context, title, desc, privacy string, ids []string) (string, error) {
	f.created, f.desc, f.privacy = title, desc, privacy
	f.batches = append(f.batches, ids)
	return "PL1", nil
}

func (f *fakeCreator) AddPlaylistItems(_ context.Context, _ string, ids []string, _ bool) error {
	if f.failAdd {
		return errors.New("add failed")
	}
	f.batches = append(f.batches, ids)
	return nil
}

func TestCreatePlaylistBatches(t *testing.T) {
	ids := make([]string, 250)
	for i := range ids {
		ids[i] = "v"
	}
	c := &fakeCreator{}
	id, err := CreatePlaylist(context.Background(), c, "Name", "Source", ids)
	if err != nil || id != "PL1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if c.privacy != ytmusic.PrivacyPrivate || c.desc != "Imported from Spotify: Source" {
		t.Fatalf("privacy=%q desc=%q", c.privacy, c.desc)
	}
	if len(c.batches) != 3 || len(c.batches[0]) != 100 || len(c.batches[1]) != 100 || len(c.batches[2]) != 50 {
		t.Fatalf("batches = %d: %v", len(c.batches), []int{len(c.batches[0]), len(c.batches[1]), len(c.batches[2])})
	}
	c = &fakeCreator{failAdd: true}
	if _, err := CreatePlaylist(context.Background(), c, "N", "S", ids); err == nil {
		t.Fatal("expected add error")
	}
}
