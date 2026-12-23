package app

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/clock"
	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/discord"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

// presenceClient is the Discord IPC client the bridge drives (faked in
// tests).
type presenceClient interface {
	Update(context.Context, discord.Presence) error
	Clear(context.Context) error
	Close() error
}

// discordBridge turns playback snapshots into Discord Rich Presence. Publish
// only keeps the latest snapshot; a pump goroutine owns the IPC connection,
// so the Update loop never blocks. Discord usually is not running: the bridge
// retries lazily instead of giving up.
type discordBridge struct {
	log   *slog.Logger
	clock clock.Clock
	open  func(context.Context) (presenceClient, error)

	*snapshotPump

	mu      sync.Mutex
	client  presenceClient
	nextTry time.Time
	cur     discordState
	shown   bool
}

type discordState struct {
	videoID string
	status  string
	start   int64
	p       discord.Presence
}

func newDiscordBridge(cfg config.Discord, log *slog.Logger) *discordBridge {
	b := &discordBridge{log: log, clock: clock.Real{}, snapshotPump: newSnapshotPump()}
	b.open = func(ctx context.Context) (presenceClient, error) {
		return discord.Open(ctx, discord.Options{ClientID: cfg.ClientID, Log: log})
	}
	return b
}

// Start runs the snapshot pump until ctx ends. Discord not running only
// logs: playback keeps working.
func (b *discordBridge) Start(ctx context.Context, _ *tea.Program, wg *sync.WaitGroup) {
	b.run(ctx, wg, func(s ui.MediaSnapshot) { b.process(ctx, s) })
}

// Close releases the IPC connection.
func (b *discordBridge) Close() {
	b.mu.Lock()
	c := b.client
	b.client = nil
	b.mu.Unlock()
	if c != nil {
		if err := c.Close(); err != nil {
			b.log.Debug("discord close", "err", err)
		}
	}
}

// process updates or clears the presence for one snapshot. Only a change of
// track, status or metadata touches Discord, so position ticks cost nothing.
func (b *discordBridge) process(ctx context.Context, s ui.MediaSnapshot) {
	b.mu.Lock()
	want, ok := b.desiredLocked(s)
	same := ok && b.shown && b.cur == want
	b.mu.Unlock()
	if !ok {
		b.clear(ctx)
		return
	}
	if same {
		return
	}
	c, err := b.clientFor(ctx)
	if err != nil {
		b.log.Debug("discord unavailable", "err", err)
		return
	}
	if err := c.Update(ctx, want.p); err != nil {
		b.log.Debug("discord update failed", "err", err)
		return
	}
	b.mu.Lock()
	b.cur, b.shown = want, true
	b.mu.Unlock()
}

// desiredLocked is the presence for a snapshot; ok is false while stopped,
// paused or without a track. The playback start is pinned on the first
// snapshot of a track so position jitter does not resend the activity.
func (b *discordBridge) desiredLocked(s ui.MediaSnapshot) (discordState, bool) {
	if s.Status != ui.MediaPlaying || s.VideoID == "" || s.Title == "" {
		return discordState{}, false
	}
	start := b.cur.start
	if start == 0 || b.cur.videoID != s.VideoID {
		start = b.clock.Now().Add(-s.Position).Unix()
	}
	p := discord.Presence{
		Details:    clamp(s.Title, 128),
		State:      clamp(strings.Join(s.Artists, ", "), 128),
		LargeText:  clamp(s.Album, 128),
		Start:      start,
		LargeImage: s.ArtURL,
	}
	if s.Duration > 0 {
		p.End = start + int64(s.Duration/time.Second)
	}
	if p.LargeText == "" {
		p.LargeText = clamp(s.Title, 128)
	}
	return discordState{videoID: s.VideoID, status: s.Status, start: start, p: p}, true
}

// clear removes the presence if one was shown.
func (b *discordBridge) clear(ctx context.Context) {
	b.mu.Lock()
	had, c := b.shown, b.client
	b.shown = false
	b.cur = discordState{}
	b.mu.Unlock()
	if !had || c == nil {
		return
	}
	if err := c.Clear(ctx); err != nil {
		b.log.Debug("discord clear failed", "err", err)
	}
}

// clientFor returns the IPC client, opening it lazily and retrying at most
// every discordRetry after a failure (Discord may start after ytm).
func (b *discordBridge) clientFor(ctx context.Context) (presenceClient, error) {
	const discordRetry = 15 * time.Second
	b.mu.Lock()
	if c := b.client; c != nil {
		b.mu.Unlock()
		return c, nil
	}
	if b.clock.Now().Before(b.nextTry) {
		b.mu.Unlock()
		return nil, errDiscordDown
	}
	b.mu.Unlock()
	c, err := b.open(ctx)
	b.mu.Lock()
	defer b.mu.Unlock()
	if err != nil {
		b.nextTry = b.clock.Now().Add(discordRetry)
		return nil, err
	}
	b.client = c
	return c, nil
}

// errDiscordDown reports the retry backoff, not a new failure.
var errDiscordDown = discord.ErrUnavailable

// clamp shortens s to at most n runes, as Discord rejects longer strings.
func clamp(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
