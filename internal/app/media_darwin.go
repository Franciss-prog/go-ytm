//go:build darwin

package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/macos"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

// platformMedia returns the macOS Now Playing / media-key integration.
func platformMedia(log *slog.Logger) Media { return newMacBridge(log) }

// macBridge exports Now Playing through the MediaPlayer framework.
type macBridge struct {
	log *slog.Logger
	*snapshotPump

	svc       *macos.Service
	closeOnce sync.Once
}

func newMacBridge(log *slog.Logger) *macBridge {
	return &macBridge{log: log, snapshotPump: newSnapshotPump()}
}

// Start opens the Now Playing center and hooks the media keys.
func (b *macBridge) Start(ctx context.Context, prog *tea.Program, wg *sync.WaitGroup) {
	svc, err := macos.Open(macos.Options{Handler: macosCommands{prog: prog}, Log: b.log})
	if err != nil {
		b.log.Warn("macOS Now Playing unavailable; media keys are off", "err", err)
		return
	}
	b.svc = svc
	b.run(ctx, wg, func(s ui.MediaSnapshot) { svc.Publish(toMacOS(s)) })
}

// Close unregisters the remote commands and clears Now Playing.
func (b *macBridge) Close() {
	b.closeOnce.Do(func() {
		if b.svc != nil {
			if err := b.svc.Close(); err != nil {
				b.log.Debug("macos media close", "err", err)
			}
		}
	})
}

// macosCommands turns media-key commands into UI messages.
type macosCommands struct{ prog *tea.Program }

func (h macosCommands) send(m ui.MediaCommandMsg) { h.prog.Send(m) }

func (h macosCommands) Play()      { h.send(ui.MediaCommandMsg{Command: "play"}) }
func (h macosCommands) Pause()     { h.send(ui.MediaCommandMsg{Command: "pause"}) }
func (h macosCommands) PlayPause() { h.send(ui.MediaCommandMsg{Command: "toggle"}) }
func (h macosCommands) Stop()      { h.send(ui.MediaCommandMsg{Command: "stop"}) }
func (h macosCommands) Next()      { h.send(ui.MediaCommandMsg{Command: "next"}) }
func (h macosCommands) Previous()  { h.send(ui.MediaCommandMsg{Command: "previous"}) }
func (h macosCommands) Quit()      { h.send(ui.MediaCommandMsg{Command: "quit"}) }

func (h macosCommands) Seek(offset time.Duration) {
	h.send(ui.MediaCommandMsg{Command: "seek", Offset: offset})
}

func (h macosCommands) SetPosition(pos time.Duration) {
	h.send(ui.MediaCommandMsg{Command: "position", Position: pos})
}

// toMacOS converts a UI snapshot to the Now Playing view.
func toMacOS(s ui.MediaSnapshot) macos.Snapshot {
	out := macos.Snapshot{Status: macos.StatusStopped, Position: s.Position}
	switch s.Status {
	case ui.MediaPlaying:
		out.Status = macos.StatusPlaying
	case ui.MediaPaused:
		out.Status = macos.StatusPaused
	}
	if s.VideoID != "" {
		out.Track = &macos.Track{
			VideoID:  s.VideoID,
			Title:    s.Title,
			Artists:  s.Artists,
			Album:    s.Album,
			Duration: s.Duration,
		}
	}
	return out
}
