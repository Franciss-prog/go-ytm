// Package notify sends desktop notifications for track changes: the
// org.freedesktop.Notifications D-Bus service on Linux, osascript on macOS
// and a PowerShell toast on Windows.
package notify

import (
	"context"
	"log/slog"
	"strings"
	"time"
)

// AppName is the sender name desktop notification daemons show.
const AppName = "ytm-go"

// Notification is one desktop notification.
type Notification struct {
	Summary string
	Body    string
	Timeout time.Duration
}

// Backend sends notifications on one platform. Notify is called from a
// worker goroutine; Close releases platform resources.
type Backend interface {
	Notify(ctx context.Context, n Notification) error
	Close() error
}

// Options configures Open.
type Options struct {
	// Log receives backend errors (nil discards).
	Log *slog.Logger
}

// Open returns the platform backend. Unsupported platforms return a no-op
// backend and a nil error.
func Open(o Options) (Backend, error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return open(o.Log)
}

// Format renders the [notifications] format with the track fields.
// Placeholders are {title}, {artist} (artists joined by ", ") and {album};
// anything else stays as written.
func Format(format, title string, artists []string, album string) string {
	return strings.NewReplacer(
		"{title}", title,
		"{artist}", strings.Join(artists, ", "),
		"{album}", album,
	).Replace(format)
}
