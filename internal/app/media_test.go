package app

import (
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/mpris"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

func TestToMPRIS(t *testing.T) {
	s := ui.MediaSnapshot{
		Status: ui.MediaPaused, Position: 2 * time.Second, Duration: 3 * time.Minute,
		Volume: 0.5, Shuffle: true, Repeat: "one", VideoID: "abc", Title: "T",
		Artists: []string{"A", "B"}, Album: "Al", ArtURL: "https://art", URL: "https://watch",
		CanNext: true,
	}
	got := toMPRIS(s)
	if got.Status != mpris.StatusPaused || got.LoopStatus != mpris.LoopTrack || !got.Shuffle ||
		got.Volume != 0.5 || got.Position != 2*time.Second || !got.CanGoNext || got.CanGoPrevious {
		t.Errorf("snapshot = %+v", got)
	}
	if !got.CanPlay || !got.CanPause || !got.CanSeek {
		t.Errorf("caps = %+v", got)
	}
	if tr := got.Track; tr == nil || tr.VideoID != "abc" || tr.Title != "T" || tr.Album != "Al" ||
		tr.Duration != 3*time.Minute || tr.ArtURL != "https://art" || len(tr.Artists) != 2 {
		t.Errorf("track = %+v", tr)
	}

	stopped := toMPRIS(ui.MediaSnapshot{Status: ui.MediaStopped, Repeat: "all"})
	if stopped.Status != mpris.StatusStopped || stopped.LoopStatus != mpris.LoopPlaylist ||
		stopped.Track != nil || stopped.CanPlay || stopped.CanPause || stopped.CanSeek {
		t.Errorf("stopped = %+v", stopped)
	}
}

func TestMPRISBridgePublishNeverBlocks(t *testing.T) {
	b := newMPRISBridge(discard())
	for i := 0; i < 100; i++ {
		b.Publish(ui.MediaSnapshot{Status: ui.MediaPlaying, VideoID: "x", Position: time.Duration(i) * time.Second})
	}
	if s, ok := b.take(); !ok || s.Position != 99*time.Second {
		t.Errorf("latest = %+v ok=%v", s, ok)
	}
	if _, ok := b.take(); ok {
		t.Error("snapshot taken twice")
	}
	b.Close()
}
