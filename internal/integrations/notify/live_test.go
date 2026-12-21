//go:build live && linux

package notify

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveNotify sends a real notification on the session bus:
//
//	YTM_LIVE=1 go test -tags live -run Live ./internal/integrations/notify
func TestLiveNotify(t *testing.T) {
	if os.Getenv("YTM_LIVE") != "1" {
		t.Skip("set YTM_LIVE=1")
	}
	b, err := Open(Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = b.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := b.Notify(ctx, Notification{Summary: "ytm-go", Body: "Test notification", Timeout: 3 * time.Second}); err != nil {
		t.Fatalf("Notify: %v", err)
	}
}
