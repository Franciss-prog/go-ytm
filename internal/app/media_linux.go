package app

import "log/slog"

// platformMedia returns the OS media integration for this platform.
func platformMedia(log *slog.Logger) Media { return newMPRISBridge(log) }
