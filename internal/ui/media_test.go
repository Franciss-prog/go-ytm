package ui

import (
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/player"
	"github.com/Franciss-Prog/go-ytm/internal/queue"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

type fakeMedia struct {
	mu    sync.Mutex
	snaps []MediaSnapshot
}

func (f *fakeMedia) Publish(s MediaSnapshot) {
	f.mu.Lock()
	f.snaps = append(f.snaps, s)
	f.mu.Unlock()
}

func (f *fakeMedia) last() (MediaSnapshot, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.snaps) == 0 {
		return MediaSnapshot{}, false
	}
	return f.snaps[len(f.snaps)-1], true
}

func mediaTrack() ytmusic.Track {
	return ytmusic.Track{
		VideoID: "abc", Title: "Instant Crush", Duration: 337 * time.Second,
		Artists:      []ytmusic.Artist{{Name: "Daft Punk"}},
		Album:        &ytmusic.AlbumRef{Name: "Random Access Memories"},
		ThumbnailURL: "https://i.ytimg.com/vi/abc/hqdefault.jpg",
	}
}

func TestMediaSnapshotAndDedup(t *testing.T) {
	fm := &fakeMedia{}
	m, _ := newTestModel(t, 80, 24, func(o *Options) { o.Media = fm })
	m.Queue().Add(mediaTrack())
	m.Queue().JumpTo(0)
	m.Update(PlayerEventMsg{playerState(playing)})

	s, ok := fm.last()
	if !ok {
		t.Fatal("nothing published")
	}
	if s.Status != MediaPlaying || s.VideoID != "abc" || s.Title != "Instant Crush" ||
		s.Album != "Random Access Memories" || len(s.Artists) != 1 || s.Artists[0] != "Daft Punk" ||
		s.Duration != 337*time.Second || s.Position != 133*time.Second ||
		s.Volume != 0.8 || s.URL != "https://music.youtube.com/watch?v=abc" {
		t.Errorf("snapshot = %+v", s)
	}
	if s.ArtURL == "" {
		t.Error("no art URL")
	}

	n := len(fm.snaps)
	m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	if len(fm.snaps) != n {
		t.Errorf("unchanged state republished (%d → %d)", n, len(fm.snaps))
	}

	paused := playing
	paused.Paused = true
	m.Update(PlayerEventMsg{playerState(paused)})
	if s, _ := fm.last(); s.Status != MediaPaused {
		t.Errorf("paused status = %q", s.Status)
	}
}

func TestMediaCommands(t *testing.T) {
	fm := &fakeMedia{}
	m, fp := newTestModel(t, 80, 24, func(o *Options) { o.Media = fm })
	m.Update(PlayerEventMsg{playerState(playing)})

	m.Update(MediaCommandMsg{Command: "toggle"})
	m.Update(MediaCommandMsg{Command: "pause"})
	m.Update(MediaCommandMsg{Command: "volume", Volume: 0.5})
	m.Update(MediaCommandMsg{Command: "seek", Offset: -5 * time.Second})
	m.Update(MediaCommandMsg{Command: "position", Position: 10 * time.Second})
	m.Update(MediaCommandMsg{Command: "stop"})
	m.Update(MediaCommandMsg{Command: "loop", Loop: "all"})
	m.Update(MediaCommandMsg{Command: "shuffle", Shuffle: true})

	if got := m.Queue().Repeat(); got != queue.RepeatAll {
		t.Errorf("repeat = %v", got)
	}
	if !m.Queue().Shuffle() {
		t.Error("shuffle not set")
	}
	if s, _ := fm.last(); !s.Shuffle || s.Repeat != "all" {
		t.Errorf("published flags shuffle=%v repeat=%q", s.Shuffle, s.Repeat)
	}
	calls := fp.Calls()
	want := []string{"toggle_pause", "pause", "volume", "seek", "seek", "pause", "seek"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("calls = %v, want %v", calls, want)
		}
	}
	if s, _ := fm.last(); s.Volume != 0.5 {
		t.Errorf("volume snapshot = %v", s.Volume)
	}
	// stop pauses then seeks to 0; position seek came before.
	if fp.modes[1] != player.SeekAbsolute || fp.seeks[1] != 10*time.Second {
		t.Errorf("absolute seek = %v %v", fp.seeks[1], fp.modes[1])
	}
	if fp.modes[2] != player.SeekAbsolute || fp.seeks[2] != 0 {
		t.Errorf("stop seek = %v %v", fp.seeks[2], fp.modes[2])
	}
}
