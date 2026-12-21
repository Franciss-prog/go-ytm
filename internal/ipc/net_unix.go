//go:build !windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/platform"
)

// Listen binds the TUI's control socket at path: the runtime dir is created
// with 0700, the socket is chmodded to 0600 and a stale socket left by a
// crashed run is removed. A socket that still answers a dial is refused.
func Listen(ctx context.Context, path string) (net.Listener, error) {
	if err := platform.CheckSocketPath(path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create runtime dir: %w", err)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "unix", path)
	if err != nil && errors.Is(err, syscall.EADDRINUSE) {
		d := net.Dialer{Timeout: 100 * time.Millisecond}
		if c, derr := d.DialContext(ctx, "unix", path); derr == nil {
			_ = c.Close()
			return nil, fmt.Errorf("ipc socket %s is in use by a running instance", path)
		}
		if rerr := os.Remove(path); rerr != nil {
			return nil, fmt.Errorf("remove stale ipc socket: %w", rerr)
		}
		ln, err = lc.Listen(ctx, "unix", path)
	}
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("chmod ipc socket: %w", err)
	}
	return ln, nil
}

func dial(ctx context.Context, path string) (net.Conn, error) {
	d := net.Dialer{Timeout: ClientTimeout}
	return d.DialContext(ctx, "unix", path)
}
