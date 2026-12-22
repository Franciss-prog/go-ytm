package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/clock"
	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/lastfm"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

// Last.fm scrobble threshold (ytm-player services/lastfm.py): 50% of the
// track or 4 minutes, whichever comes first; no duration means 4 minutes.
const (
	scrobblePercent    = 0.5
	scrobbleMaxSeconds = 240
)

// scrobbler is the Last.fm client the bridge drives (faked in tests).
type scrobbler interface {
	UpdateNowPlaying(context.Context, lastfm.Track) error
	Scrobble(context.Context, lastfm.Scrobble) error
}

// lastfmBridge turns playback snapshots into Last.fm now-playing updates
// and scrobbles. Publish only keeps the latest snapshot; a pump goroutine
// connects and makes the calls, so the Update loop never blocks.
type lastfmBridge struct {
	log   *slog.Logger
	clock clock.Clock
	open  func(context.Context) (scrobbler, error)

	*snapshotPump

	mu  sync.Mutex
	cur lastfmState
}

type lastfmState struct {
	videoID   string
	started   time.Time
	scrobbled bool
}

func newLastFMBridge(cfg config.LastFM, log *slog.Logger) *lastfmBridge {
	b := &lastfmBridge{log: log, clock: clock.Real{}, snapshotPump: newSnapshotPump()}
	b.open = func(ctx context.Context) (scrobbler, error) {
		c := lastfm.New(lastfm.Options{
			APIKey: cfg.APIKey, APISecret: cfg.APISecret, SessionKey: cfg.SessionKey,
			Username: cfg.Username, PasswordHash: cfg.PasswordHash,
		})
		if err := c.Connect(ctx); err != nil {
			return nil, err
		}
		return c, nil
	}
	return b
}

// Start connects and runs the snapshot pump until ctx ends. A missing
// credential or failed auth only logs: playback keeps working.
func (b *lastfmBridge) Start(ctx context.Context, _ *tea.Program, wg *sync.WaitGroup) {
	wg.Go(func() {
		c, err := b.open(ctx)
		if err != nil {
			b.log.Warn("lastfm unavailable; scrobbling is off", "err", err)
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-b.notify:
				if s, ok := b.take(); ok {
					b.process(ctx, c, s)
				}
			}
		}
	})
}

// Close has nothing to release: the pump owns the client and ends with ctx.
func (b *lastfmBridge) Close() {}

// threshold is when a track counts as played.
func scrobbleThreshold(d time.Duration) time.Duration {
	if d <= 0 {
		return scrobbleMaxSeconds * time.Second
	}
	return min(time.Duration(float64(d)*scrobblePercent), scrobbleMaxSeconds*time.Second)
}

// process handles one snapshot. Track start sends Now Playing; reaching
// the threshold scrobbles once with the track's start time.
func (b *lastfmBridge) process(ctx context.Context, c scrobbler, s ui.MediaSnapshot) {
	if s.VideoID == "" || s.Title == "" || s.Status == ui.MediaStopped {
		return
	}
	tr := lastfm.Track{Artist: firstArtist(s.Artists), Title: s.Title, Album: s.Album, Duration: s.Duration}
	b.mu.Lock()
	if s.VideoID != b.cur.videoID {
		if s.Status != ui.MediaPlaying {
			b.mu.Unlock()
			return
		}
		b.cur = lastfmState{videoID: s.VideoID, started: b.clock.Now()}
		b.mu.Unlock()
		if err := c.UpdateNowPlaying(ctx, tr); err != nil {
			b.log.Debug("lastfm now playing failed", "err", err)
		}
		return
	}
	st := b.cur
	b.mu.Unlock()
	if st.scrobbled || s.Position < scrobbleThreshold(s.Duration) {
		return
	}
	b.mu.Lock()
	b.cur.scrobbled = true
	b.mu.Unlock()
	if err := c.Scrobble(ctx, lastfm.Scrobble{Track: tr, Timestamp: st.started}); err != nil {
		b.log.Debug("lastfm scrobble failed", "err", err)
	}
}

func firstArtist(a []string) string {
	if len(a) == 0 {
		return ""
	}
	return a[0]
}
