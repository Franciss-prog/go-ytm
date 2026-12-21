//go:build darwin

package notify

import (
	"context"
	"log/slog"
	"os/exec"
	"strings"
)

// osascriptBackend shows notifications through osascript.
type osascriptBackend struct{ log *slog.Logger }

func open(log *slog.Logger) (Backend, error) { return &osascriptBackend{log: log}, nil }

// Notify runs `osascript -e 'display notification …'`.
func (b *osascriptBackend) Notify(ctx context.Context, n Notification) error {
	script := `display notification "` + appleEscape(n.Body) + `" with title "` + appleEscape(n.Summary) + `"`
	if err := exec.CommandContext(ctx, "osascript", "-e", script).Run(); err != nil {
		b.log.Debug("notify: osascript", "err", err)
		return err
	}
	return nil
}

// Close is a no-op.
func (b *osascriptBackend) Close() error { return nil }

// appleEscape keeps a string inside an AppleScript string literal.
func appleEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}
