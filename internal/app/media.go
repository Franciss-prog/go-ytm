package app

import (
	"context"
	"log/slog"
	"runtime"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/mpris"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/notify"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

// Media is the OS media integration (MPRIS on Linux): it publishes what is
// playing and forwards desktop media controls to the TUI.
type Media interface {
	ui.Media
	// Start exports the service once the program exists. Goroutines and
	// commands the service starts or runs are tracked in wg.
	Start(ctx context.Context, prog *tea.Program, wg *sync.WaitGroup)
	// Close releases the D-Bus name and connection.
	Close()
}

// noopMedia is used when MPRIS and notifications are disabled.
type noopMedia struct{}

func (noopMedia) Publish(ui.MediaSnapshot)                             {}
func (noopMedia) Start(context.Context, *tea.Program, *sync.WaitGroup) {}
func (noopMedia) Close()                                               {}

// multiMedia fans a snapshot out to every enabled integration.
type multiMedia []Media

func (m multiMedia) Publish(s ui.MediaSnapshot) {
	for _, p := range m {
		p.Publish(s)
	}
}

func (m multiMedia) Start(ctx context.Context, prog *tea.Program, wg *sync.WaitGroup) {
	for _, p := range m {
		p.Start(ctx, prog, wg)
	}
}

func (m multiMedia) Close() {
	for _, p := range m {
		p.Close()
	}
}

// newMedia builds the OS integrations the config enables. A missing D-Bus
// session bus or notification daemon only logs: playback keeps working.
func newMedia(cfg config.Config, log *slog.Logger) Media {
	var parts multiMedia
	if cfg.MPRIS.Enabled {
		parts = append(parts, newMPRISBridge(log))
	}
	if cfg.Notifications.Enabled {
		if backend, err := notify.Open(notify.Options{Log: log}); err != nil {
			log.Warn("desktop notifications unavailable", "err", err)
		} else {
			parts = append(parts, newNotifyBridge(cfg.Notifications, backend, log))
		}
	}
	if len(parts) == 0 {
		return noopMedia{}
	}
	return parts
}

// mprisBridge decouples the Update loop from D-Bus: Publish stores the
// latest snapshot and signals, a pump goroutine sends it to the service, so
// a slow bus never delays a frame (spec 01, event bus rule).
type mprisBridge struct {
	log    *slog.Logger
	notify chan struct{}

	mu     sync.Mutex
	latest ui.MediaSnapshot
	have   bool

	svc       *mpris.Service
	closeOnce sync.Once
}

func newMPRISBridge(log *slog.Logger) *mprisBridge {
	return &mprisBridge{log: log, notify: make(chan struct{}, 1)}
}

// Publish keeps the latest snapshot; never blocks.
func (b *mprisBridge) Publish(s ui.MediaSnapshot) {
	b.mu.Lock()
	b.latest, b.have = s, true
	b.mu.Unlock()
	select {
	case b.notify <- struct{}{}:
	default:
	}
}

func (b *mprisBridge) take() (ui.MediaSnapshot, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.have {
		return ui.MediaSnapshot{}, false
	}
	b.have = false
	return b.latest, true
}

// Start opens the session bus and exports org.mpris.MediaPlayer2.ytmgo. A
// missing bus or a name conflict only logs: playback keeps working.
func (b *mprisBridge) Start(ctx context.Context, prog *tea.Program, wg *sync.WaitGroup) {
	if runtime.GOOS != "linux" {
		return
	}
	svc, err := mpris.Open(mpris.Options{Handler: mprisCommands{prog: prog}, Log: b.log})
	if err != nil {
		b.log.Warn("mpris unavailable; desktop media controls are off", "err", err)
		return
	}
	b.svc = svc
	wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-b.notify:
				if s, ok := b.take(); ok {
					svc.Publish(toMPRIS(s))
				}
			}
		}
	})
}

// Close releases the bus name and connection.
func (b *mprisBridge) Close() {
	b.closeOnce.Do(func() {
		if b.svc != nil {
			if err := b.svc.Close(); err != nil {
				b.log.Debug("mpris close", "err", err)
			}
		}
	})
}

// mprisCommands turns MPRIS method calls into UI messages. Methods are
// called concurrently from D-Bus goroutines; Send blocks only that
// goroutine until the program starts.
type mprisCommands struct{ prog *tea.Program }

func (h mprisCommands) send(m ui.MediaCommandMsg) { h.prog.Send(m) }

func (h mprisCommands) Play()      { h.send(ui.MediaCommandMsg{Command: "play"}) }
func (h mprisCommands) Pause()     { h.send(ui.MediaCommandMsg{Command: "pause"}) }
func (h mprisCommands) PlayPause() { h.send(ui.MediaCommandMsg{Command: "toggle"}) }
func (h mprisCommands) Stop()      { h.send(ui.MediaCommandMsg{Command: "stop"}) }
func (h mprisCommands) Next()      { h.send(ui.MediaCommandMsg{Command: "next"}) }
func (h mprisCommands) Previous()  { h.send(ui.MediaCommandMsg{Command: "previous"}) }
func (h mprisCommands) Quit()      { h.send(ui.MediaCommandMsg{Command: "quit"}) }

func (h mprisCommands) Seek(offset time.Duration) {
	h.send(ui.MediaCommandMsg{Command: "seek", Offset: offset})
}

func (h mprisCommands) SetPosition(pos time.Duration) {
	h.send(ui.MediaCommandMsg{Command: "position", Position: pos})
}

func (h mprisCommands) SetVolume(v float64) {
	h.send(ui.MediaCommandMsg{Command: "volume", Volume: v})
}

func (h mprisCommands) SetShuffle(on bool) {
	h.send(ui.MediaCommandMsg{Command: "shuffle", Shuffle: on})
}

func (h mprisCommands) SetLoopStatus(ls mpris.LoopStatus) {
	loop := "off"
	switch ls {
	case mpris.LoopTrack:
		loop = "one"
	case mpris.LoopPlaylist:
		loop = "all"
	}
	h.send(ui.MediaCommandMsg{Command: "loop", Loop: loop})
}

// toMPRIS converts a UI snapshot to the service's MPRIS view.
func toMPRIS(s ui.MediaSnapshot) mpris.Snapshot {
	out := mpris.Snapshot{
		Status:        mpris.StatusStopped,
		LoopStatus:    mpris.LoopNone,
		Shuffle:       s.Shuffle,
		Volume:        s.Volume,
		Position:      s.Position,
		CanGoNext:     s.CanNext,
		CanGoPrevious: s.CanPrev,
	}
	switch s.Status {
	case ui.MediaPlaying:
		out.Status = mpris.StatusPlaying
	case ui.MediaPaused:
		out.Status = mpris.StatusPaused
	}
	switch s.Repeat {
	case "all":
		out.LoopStatus = mpris.LoopPlaylist
	case "one":
		out.LoopStatus = mpris.LoopTrack
	}
	out.CanPlay = s.Status == ui.MediaPlaying || s.Status == ui.MediaPaused
	out.CanPause = out.CanPlay
	out.CanSeek = s.VideoID != ""
	if s.VideoID != "" {
		out.Track = &mpris.Track{
			VideoID:  s.VideoID,
			Title:    s.Title,
			Artists:  s.Artists,
			Album:    s.Album,
			Duration: s.Duration,
			ArtURL:   s.ArtURL,
			URL:      s.URL,
		}
	}
	return out
}
