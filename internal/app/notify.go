package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/notify"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

// notifyTimeout bounds one platform notification call.
const notifyTimeout = 3 * time.Second

// notifyBridge turns track changes into desktop notifications. Publish only
// records the change and queues a message; a pump goroutine does the call,
// so a slow or missing notification daemon never delays a frame.
type notifyBridge struct {
	log     *slog.Logger
	cfg     config.Notifications
	backend notify.Backend

	ch chan notify.Notification

	mu      sync.Mutex
	lastID  string
	started bool
	closed  bool
}

func newNotifyBridge(cfg config.Notifications, backend notify.Backend, log *slog.Logger) *notifyBridge {
	return &notifyBridge{log: log, cfg: cfg, backend: backend, ch: make(chan notify.Notification, 4)}
}

// Publish queues a notification when the track changed. Never blocks: a full
// queue drops the notification (the desktop would be spamming anyway).
func (b *notifyBridge) Publish(s ui.MediaSnapshot) {
	if s.VideoID == "" || s.Status == ui.MediaStopped {
		return
	}
	b.mu.Lock()
	changed := s.VideoID != b.lastID
	if changed {
		b.lastID = s.VideoID
	}
	b.mu.Unlock()
	if !changed {
		return
	}
	body := notify.Format(b.cfg.Format, s.Title, s.Artists, s.Album)
	if body == "" {
		body = s.Title
	}
	select {
	case b.ch <- notify.Notification{
		Summary: "Now Playing",
		Body:    body,
		Timeout: time.Duration(b.cfg.TimeoutSeconds) * time.Second,
	}:
	default:
	}
}

// Start runs the notification pump; it closes the backend when the context
// is cancelled.
func (b *notifyBridge) Start(ctx context.Context, _ *tea.Program, wg *sync.WaitGroup) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.started = true
	b.mu.Unlock()
	wg.Go(func() {
		defer func() { _ = b.backend.Close() }()
		for {
			select {
			case <-ctx.Done():
				return
			case n := <-b.ch:
				nctx, cancel := context.WithTimeout(ctx, notifyTimeout)
				if err := b.backend.Notify(nctx, n); err != nil {
					b.log.Debug("notification failed", "err", err)
				}
				cancel()
			}
		}
	})
}

// Close closes the backend when Start was never called (the pump owns it
// otherwise). It is safe to call more than once.
func (b *notifyBridge) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	started := b.started
	b.mu.Unlock()
	if !started {
		_ = b.backend.Close()
	}
}
