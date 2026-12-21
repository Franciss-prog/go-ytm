//go:build darwin

package macos

import (
	"sync"
	"testing"
	"time"
)

type fakeHandler struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeHandler) record(name string) {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
}

func (f *fakeHandler) Play()                     { f.record("Play") }
func (f *fakeHandler) Pause()                    { f.record("Pause") }
func (f *fakeHandler) PlayPause()                { f.record("PlayPause") }
func (f *fakeHandler) Stop()                     { f.record("Stop") }
func (f *fakeHandler) Next()                     { f.record("Next") }
func (f *fakeHandler) Previous()                 { f.record("Previous") }
func (f *fakeHandler) Quit()                     { f.record("Quit") }
func (f *fakeHandler) Seek(time.Duration)        { f.record("Seek") }
func (f *fakeHandler) SetPosition(time.Duration) { f.record("SetPosition") }

func TestOpenPublishClose(t *testing.T) {
	svc, err := Open(Options{Handler: &fakeHandler{}})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	svc.Publish(Snapshot{
		Status:   StatusPlaying,
		Position: 12 * time.Second,
		Track: &Track{
			VideoID: "abc", Title: "Song", Artists: []string{"A", "B"}, Album: "LP",
			Duration: 3 * time.Minute,
		},
	})
	svc.Publish(Snapshot{Status: StatusPaused, Track: &Track{VideoID: "abc", Title: "Song"}})
	svc.Publish(Snapshot{Status: StatusStopped})
	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestOpenRejectsNilHandler(t *testing.T) {
	if _, err := Open(Options{}); err == nil {
		t.Fatal("Open accepted a nil handler")
	}
}
