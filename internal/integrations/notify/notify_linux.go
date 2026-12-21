//go:build linux

package notify

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	notificationsBusName = "org.freedesktop.Notifications"
	notificationsPath    = dbus.ObjectPath("/org/freedesktop/Notifications")
)

// linuxBackend calls the freedesktop notification daemon over the session bus.
type linuxBackend struct {
	conn *dbus.Conn
	log  *slog.Logger
}

func open(log *slog.Logger) (Backend, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("notify: connect to session bus: %w", err)
	}
	return &linuxBackend{conn: conn, log: log}, nil
}

// Notify calls org.freedesktop.Notifications.Notify with no actions or hints.
func (b *linuxBackend) Notify(ctx context.Context, n Notification) error {
	obj := b.conn.Object(notificationsBusName, notificationsPath)
	err := obj.CallWithContext(ctx, notificationsBusName+".Notify", 0,
		AppName, uint32(0), "", n.Summary, n.Body,
		[]string{}, map[string]dbus.Variant{}, int32(n.Timeout/time.Millisecond)).Err
	if err != nil {
		b.log.Debug("notify: Notify", "err", err)
	}
	return err
}

// Close closes the bus connection.
func (b *linuxBackend) Close() error { return b.conn.Close() }
