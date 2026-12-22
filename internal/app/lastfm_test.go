package app

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/clock"
	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/lastfm"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

type fakeScrobbler struct {
	mu        sync.Mutex
	now       []lastfm.Track
	scrobbles []lastfm.Scrobble
}

func (f *fakeScrobbler) UpdateNowPlaying(_ context.Context, t lastfm.Track) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = append(f.now, t)
	return nil
}

func (f *fakeScrobbler) Scrobble(_ context.Context, s lastfm.Scrobble) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scrobbles = append(f.scrobbles, s)
	return nil
}

func newTestBridge(fc *clock.Fake) (*lastfmBridge, *fakeScrobbler) {
	b := newLastFMBridge(config.LastFM{Enabled: true}, slog.New(slog.DiscardHandler))
	b.clock = fc
	return b, &fakeScrobbler{}
}

func TestLastFMBridgeScrobblesAtHalf(t *testing.T) {
	fc := clock.NewFake(time.Unix(1700000000, 0))
	b, c := newTestBridge(fc)
	ctx := context.Background()
	play := func(id string, pos, dur time.Duration) ui.MediaSnapshot {
		return ui.MediaSnapshot{
			Status: ui.MediaPlaying, VideoID: id, Title: "Song", Artists: []string{"Artist"},
			Album: "Album", Position: pos, Duration: dur,
		}
	}
	b.process(ctx, c, play("a", 0, 200*time.Second))
	if len(c.now) != 1 || c.now[0].Title != "Song" || c.now[0].Artist != "Artist" || c.now[0].Duration != 200*time.Second {
		t.Fatalf("now playing = %+v", c.now)
	}
	b.process(ctx, c, play("a", 90*time.Second, 200*time.Second))
	if len(c.scrobbles) != 0 {
		t.Fatalf("scrobbled early: %+v", c.scrobbles)
	}
	fc.Advance(time.Minute)
	b.process(ctx, c, play("a", 100*time.Second, 200*time.Second))
	if len(c.scrobbles) != 1 {
		t.Fatalf("scrobbles = %+v", c.scrobbles)
	}
	if !c.scrobbles[0].Timestamp.Equal(time.Unix(1700000000, 0)) {
		t.Fatalf("timestamp = %v", c.scrobbles[0].Timestamp)
	}
	b.process(ctx, c, play("a", 150*time.Second, 200*time.Second))
	if len(c.scrobbles) != 1 {
		t.Fatalf("scrobbled twice: %+v", c.scrobbles)
	}
	// Next track resets state.
	b.process(ctx, c, play("b", 0, 10*time.Second))
	b.process(ctx, c, play("b", 5*time.Second, 10*time.Second))
	if len(c.now) != 2 || len(c.scrobbles) != 2 {
		t.Fatalf("next track: now=%d scrobbles=%d", len(c.now), len(c.scrobbles))
	}
	if !c.scrobbles[1].Timestamp.Equal(time.Unix(1700000060, 0)) {
		t.Fatalf("second timestamp = %v", c.scrobbles[1].Timestamp)
	}
}

func TestLastFMBridgeThreshold(t *testing.T) {
	if got := scrobbleThreshold(0); got != 240*time.Second {
		t.Fatalf("zero duration threshold = %v", got)
	}
	if got := scrobbleThreshold(100 * time.Second); got != 50*time.Second {
		t.Fatalf("short threshold = %v", got)
	}
	if got := scrobbleThreshold(600 * time.Second); got != 240*time.Second {
		t.Fatalf("long threshold = %v", got)
	}
}

func TestLastFMBridgePausedBeforePlayIgnored(t *testing.T) {
	fc := clock.NewFake(time.Unix(1700000000, 0))
	b, c := newTestBridge(fc)
	s := ui.MediaSnapshot{Status: ui.MediaPaused, VideoID: "a", Title: "Song", Position: time.Second}
	b.process(context.Background(), c, s)
	if len(c.now) != 0 {
		t.Fatalf("now playing sent while paused: %+v", c.now)
	}
	s.Status = ui.MediaPlaying
	b.process(context.Background(), c, s)
	if len(c.now) != 1 {
		t.Fatalf("now playing not sent: %+v", c.now)
	}
}

func TestLastFMBridgeStartConnects(t *testing.T) {
	b := newLastFMBridge(config.LastFM{Enabled: true}, slog.New(slog.DiscardHandler))
	c := &fakeScrobbler{}
	b.open = func(context.Context) (scrobbler, error) { return c, nil }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wg sync.WaitGroup
	b.Start(ctx, nil, &wg)
	b.Publish(ui.MediaSnapshot{Status: ui.MediaPlaying, VideoID: "a", Title: "Song", Duration: 10 * time.Second})
	deadline := time.After(2 * time.Second)
	for {
		c.mu.Lock()
		n := len(c.now)
		c.mu.Unlock()
		if n > 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("no now-playing call")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	wg.Wait()
}
