//go:build darwin

package app

import (
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/macos"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

func TestToMacOS(t *testing.T) {
	s := ui.MediaSnapshot{
		Status: ui.MediaPlaying, Position: 2 * time.Second, Duration: 3 * time.Minute,
		VideoID: "abc", Title: "T", Artists: []string{"A", "B"}, Album: "Al",
	}
	got := toMacOS(s)
	if got.Status != macos.StatusPlaying || got.Position != 2*time.Second {
		t.Errorf("snapshot = %+v", got)
	}
	if tr := got.Track; tr == nil || tr.VideoID != "abc" || tr.Title != "T" || tr.Album != "Al" ||
		tr.Duration != 3*time.Minute || len(tr.Artists) != 2 {
		t.Errorf("track = %+v", tr)
	}

	stopped := toMacOS(ui.MediaSnapshot{Status: ui.MediaStopped})
	if stopped.Status != macos.StatusStopped || stopped.Track != nil {
		t.Errorf("stopped = %+v", stopped)
	}
	paused := toMacOS(ui.MediaSnapshot{Status: ui.MediaPaused, VideoID: "x"})
	if paused.Status != macos.StatusPaused || paused.Track == nil {
		t.Errorf("paused = %+v", paused)
	}
}
