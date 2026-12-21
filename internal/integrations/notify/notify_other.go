//go:build !linux && !darwin && !windows

package notify

import (
	"context"
	"log/slog"
)

// noopBackend is used on platforms without a notification backend.
type noopBackend struct{}

func open(*slog.Logger) (Backend, error) { return noopBackend{}, nil }

func (noopBackend) Notify(context.Context, Notification) error { return nil }
func (noopBackend) Close() error                               { return nil }
