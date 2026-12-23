package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/clock"
	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/discord"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

type fakePresence struct {
	mu      sync.Mutex
	updates []discord.Presence
	clears  int
	fail    error
	closed  bool
}

func (f *fakePresence) Update(_ context.Context, p discord.Presence) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.updates = append(f.updates, p)
	return nil
}

func (f *fakePresence) Clear(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clears++
	return nil
}

func (f *fakePresence) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
	return nil
}

func newDiscordTestBridge(t *testing.T, fc *clock.Fake, c presenceClient, openErr error) *discordBridge {
	t.Helper()
	b := newDiscordBridge(config.Discord{Enabled: true}, slog.New(slog.DiscardHandler))
	b.clock = fc
	b.open = func(context.Context) (presenceClient, error) { return c, openErr }
	return b
}

func TestDiscordBridgeUpdatesAndClears(t *testing.T) {
	fc := clock.NewFake(time.Unix(1700000000, 0))
	c := &fakePresence{}
	b := newDiscordTestBridge(t, fc, c, nil)
	ctx := context.Background()
	play := func(status string, id string, pos time.Duration) ui.MediaSnapshot {
		return ui.MediaSnapshot{
			Status: status, VideoID: id, Title: "Song", Artists: []string{"A", "B"},
			Album: "Album", ArtURL: "https://art", Position: pos, Duration: 200 * time.Second,
		}
	}

	b.process(ctx, play(ui.MediaPlaying, "a", 10*time.Second))
	if len(c.updates) != 1 {
		t.Fatalf("updates = %+v", c.updates)
	}
	got := c.updates[0]
	if got.Details != "Song" || got.State != "A, B" || got.LargeImage != "https://art" ||
		got.LargeText != "Album" || got.Start != 1700000000-10 || got.End != 1700000000-10+200 {
		t.Fatalf("presence = %+v", got)
	}

	// Position ticks do not resend.
	fc.Advance(time.Second)
	b.process(ctx, play(ui.MediaPlaying, "a", 11*time.Second))
	if len(c.updates) != 1 {
		t.Fatalf("resent on position tick: %+v", c.updates)
	}

	// Pause clears, resume sets it again with the same start.
	b.process(ctx, play(ui.MediaPaused, "a", 11*time.Second))
	if c.clears != 1 {
		t.Fatalf("clears = %d", c.clears)
	}
	b.process(ctx, play(ui.MediaPlaying, "a", 11*time.Second))
	if len(c.updates) != 2 || c.updates[1].Start != 1700000000-10 {
		t.Fatalf("resume = %+v", c.updates)
	}

	// Stop clears once.
	b.process(ctx, ui.MediaSnapshot{Status: ui.MediaStopped})
	b.process(ctx, ui.MediaSnapshot{Status: ui.MediaStopped})
	if c.clears != 2 {
		t.Fatalf("clears = %d", c.clears)
	}

	b.Close()
	if !c.closed {
		t.Fatal("client not closed")
	}
}

func TestDiscordBridgeRetriesWhenDiscordStartsLater(t *testing.T) {
	fc := clock.NewFake(time.Unix(1700000000, 0))
	c := &fakePresence{}
	opens := 0
	b := newDiscordTestBridge(t, fc, c, nil)
	b.open = func(context.Context) (presenceClient, error) {
		opens++
		if opens == 1 {
			return nil, errors.New("no socket")
		}
		return c, nil
	}
	ctx := context.Background()
	s := ui.MediaSnapshot{Status: ui.MediaPlaying, VideoID: "a", Title: "Song", Duration: time.Minute}
	b.process(ctx, s)
	if len(c.updates) != 0 || opens != 1 {
		t.Fatalf("updates=%d opens=%d", len(c.updates), opens)
	}
	// Inside the backoff window nothing is retried.
	fc.Advance(5 * time.Second)
	b.process(ctx, s)
	if opens != 1 {
		t.Fatalf("retried too early: opens=%d", opens)
	}
	fc.Advance(20 * time.Second)
	b.process(ctx, s)
	if opens != 2 || len(c.updates) != 1 {
		t.Fatalf("opens=%d updates=%d", opens, len(c.updates))
	}
}

func TestClamp(t *testing.T) {
	if got := clamp("abc", 3); got != "abc" {
		t.Errorf("clamp short = %q", got)
	}
	if got := clamp("abcdef", 3); got != "abc" {
		t.Errorf("clamp long = %q", got)
	}
	if got := clamp("héllo", 2); got != "hé" {
		t.Errorf("clamp runes = %q", got)
	}
}
