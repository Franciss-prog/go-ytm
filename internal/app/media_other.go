//go:build !linux && !darwin && !windows

package app

import "log/slog"

// platformMedia returns nil on platforms without a media integration.
func platformMedia(*slog.Logger) Media { return nil }
