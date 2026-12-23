//go:build !windows

package discord

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

// defaultPaths lists Discord IPC sockets in the runtime dir, flatpak/snap
// sandboxes and the temp dir.
func defaultPaths() []string {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = fmt.Sprintf("/run/user/%d", os.Getuid())
		if _, err := os.Stat(base); err != nil {
			base = os.TempDir()
		}
	}
	dirs := []string{
		base,
		filepath.Join(base, "snap.discord"),
		filepath.Join(base, "app", "com.discordapp.Discord"),
		filepath.Join(base, "app", "com.discordapp.DiscordCanary"),
	}
	var out []string
	for _, dir := range dirs {
		matches, _ := filepath.Glob(filepath.Join(dir, "discord-ipc-*"))
		out = append(out, matches...)
	}
	return out
}

func defaultDial(ctx context.Context, path string) (net.Conn, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	return d.DialContext(ctx, "unix", path)
}
