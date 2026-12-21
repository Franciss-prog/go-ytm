package app

import (
	"context"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/notify"
	"github.com/Franciss-Prog/go-ytm/internal/ui"
)

type fakeNotifier struct {
	mu     sync.Mutex
	sent   []notify.Notification
	closes int
	ch     chan notify.Notification
}

func (f *fakeNotifier) Notify(_ context.Context, n notify.Notification) error {
	f.mu.Lock()
	f.sent = append(f.sent, n)
	f.mu.Unlock()
	if f.ch != nil {
		f.ch <- n
	}
	return nil
}

func (f *fakeNotifier) Close() error {
	f.mu.Lock()
	f.closes++
	f.mu.Unlock()
	return nil
}

func (f *fakeNotifier) snapshot() []notify.Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]notify.Notification(nil), f.sent...)
}

func TestNotifyBridgeTrackChange(t *testing.T) {
	cfg := config.Notifications{Enabled: true, TimeoutSeconds: 5, Format: "{title} — {artist}"}
	fb := &fakeNotifier{ch: make(chan notify.Notification, 4)}
	b := newNotifyBridge(cfg, fb, discard())
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	b.Start(ctx, (*tea.Program)(nil), &wg)

	first := ui.MediaSnapshot{Status: ui.MediaPlaying, VideoID: "a", Title: "Song", Artists: []string{"Band"}, Album: "LP"}
	b.Publish(first)
	b.Publish(first) // same track: no second notification
	second := ui.MediaSnapshot{Status: ui.MediaPlaying, VideoID: "b", Title: "Other", Artists: []string{"X", "Y"}}
	b.Publish(second)
	b.Publish(ui.MediaSnapshot{Status: ui.MediaStopped, VideoID: "c", Title: "Stopped"})
	b.Publish(ui.MediaSnapshot{Status: ui.MediaPlaying, Title: "No ID"})

	want := []notify.Notification{
		{Summary: "Now Playing", Body: "Song — Band", Timeout: 5 * time.Second},
		{Summary: "Now Playing", Body: "Other — X, Y", Timeout: 5 * time.Second},
	}
	for i, w := range want {
		select {
		case got := <-fb.ch:
			if got != w {
				t.Errorf("notification %d = %+v, want %+v", i, got, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("notification %d not sent", i)
		}
	}
	cancel()
	wg.Wait()
	b.Close()
	if got := fb.snapshot(); len(got) != 2 {
		t.Errorf("sent %d notifications, want 2: %+v", len(got), got)
	}
	fb.mu.Lock()
	closes := fb.closes
	fb.mu.Unlock()
	if closes != 1 {
		t.Errorf("backend closed %d times, want 1", closes)
	}
}

func TestNotifyBridgeEmptyFormatFallsBackToTitle(t *testing.T) {
	fb := &fakeNotifier{ch: make(chan notify.Notification, 1)}
	b := newNotifyBridge(config.Notifications{Enabled: true, TimeoutSeconds: 5}, fb, discard())
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	b.Start(ctx, (*tea.Program)(nil), &wg)
	b.Publish(ui.MediaSnapshot{Status: ui.MediaPaused, VideoID: "a", Title: "Song"})
	select {
	case got := <-fb.ch:
		if got.Body != "Song" {
			t.Errorf("body = %q, want Song", got.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("notification not sent")
	}
	cancel()
	wg.Wait()
	b.Close()
}

func TestNotifyBridgeCloseWithoutStart(t *testing.T) {
	fb := &fakeNotifier{}
	b := newNotifyBridge(config.Notifications{Enabled: true, TimeoutSeconds: 5}, fb, discard())
	b.Close()
	b.Close()
	if fb.closes != 1 {
		t.Errorf("backend closed %d times, want 1", fb.closes)
	}
}
