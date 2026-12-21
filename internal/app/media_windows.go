//go:build windows

package app

import (
	"context"
	"log/slog"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/windows"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

// platformMedia returns the Windows media-key integration.
func platformMedia(log *slog.Logger) Media { return newWindowsBridge(log) }

// windowsBridge registers the system media keys. Metadata is not published
// to the Windows media flyout (SMTC not implemented).
type windowsBridge struct {
	log *slog.Logger

	svc *windows.Service
}

func newWindowsBridge(log *slog.Logger) *windowsBridge {
	return &windowsBridge{log: log}
}

// Publish is a no-op: there is no metadata channel yet.
func (b *windowsBridge) Publish(ui.MediaSnapshot) {}

// Start registers the media keys.
func (b *windowsBridge) Start(ctx context.Context, prog *tea.Program, wg *sync.WaitGroup) {
	svc, err := windows.Open(windows.Options{Handler: windowsCommands{prog: prog}, Log: b.log})
	if err != nil {
		b.log.Warn("windows media keys unavailable", "err", err)
		return
	}
	b.svc = svc
	svc.Start(ctx, wg)
}

// Close is a no-op: the keys are released when the context ends.
func (b *windowsBridge) Close() {}

// windowsCommands turns media keys into UI messages.
type windowsCommands struct{ prog *tea.Program }

func (h windowsCommands) send(m ui.MediaCommandMsg) { h.prog.Send(m) }

func (h windowsCommands) PlayPause() { h.send(ui.MediaCommandMsg{Command: "toggle"}) }
func (h windowsCommands) Stop()      { h.send(ui.MediaCommandMsg{Command: "stop"}) }
func (h windowsCommands) Next()      { h.send(ui.MediaCommandMsg{Command: "next"}) }
func (h windowsCommands) Previous()  { h.send(ui.MediaCommandMsg{Command: "previous"}) }
