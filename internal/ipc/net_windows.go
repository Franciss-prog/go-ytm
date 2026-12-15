//go:build windows

package ipc

import (
	"context"
	"net"

	"github.com/Microsoft/go-winio"
)

// Listen creates the control named pipe, restricted to the current user, Local
// System and Administrators. Pipes vanish with their owner, so nothing stale is
// left to clean up.
func Listen(path string) (net.Listener, error) {
	return winio.ListenPipe(path, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;OW)(A;;GA;;;SY)(A;;GA;;;BA)",
		InputBufferSize:    MaxMessage,
		OutputBufferSize:   MaxMessage,
	})
}

func dial(ctx context.Context, path string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, path)
}
