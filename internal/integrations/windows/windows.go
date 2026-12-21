//go:build windows

// Package windows forwards the system media keys (RegisterHotKey) to a
// Handler. The System Media Transport Controls (metadata in the Windows
// media flyout) are not implemented yet.
package windows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmHotkey     = 0x0312
	wmQuit       = 0x0012
	modNoRepeat  = 0x4000
	vkMediaNext  = 0xB0
	vkMediaPrev  = 0xB1
	vkMediaStop  = 0xB2
	vkMediaPause = 0xB3
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procGetMessage         = user32.NewProc("GetMessageW")
	procPostThreadMessage  = user32.NewProc("PostThreadMessageW")
	procGetCurrentThreadID = kernel32.NewProc("GetCurrentThreadId")
)

// msg matches the Win32 MSG structure.
type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

// Handler receives the media keys. Methods may be called from the message
// thread; they must not block.
type Handler interface {
	PlayPause()
	Stop()
	Next()
	Previous()
}

// Options configures a Service.
type Options struct {
	// Handler receives the media keys. Required.
	Handler Handler
	// Log receives registration errors (nil discards).
	Log *slog.Logger
}

// Service registers the media keys and pumps their messages.
type Service struct {
	handler Handler
	log     *slog.Logger

	mu      sync.Mutex
	started bool
}

// Open validates the options; the keys are registered in Start.
func Open(o Options) (*Service, error) {
	if o.Handler == nil {
		return nil, errors.New("windows: nil command handler")
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{handler: o.Handler, log: o.Log}, nil
}

// Start registers the media keys on a dedicated OS thread and runs the
// message loop until ctx ends. Failures only log: playback keeps working.
func (s *Service) Start(ctx context.Context, wg *sync.WaitGroup) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()

	ready := make(chan error, 1)
	wg.Go(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		keys := []struct {
			id   uintptr
			vk   uintptr
			name string
			fn   func()
		}{
			{1, vkMediaPause, "play/pause", s.handler.PlayPause},
			{2, vkMediaStop, "stop", s.handler.Stop},
			{3, vkMediaNext, "next", s.handler.Next},
			{4, vkMediaPrev, "previous", s.handler.Previous},
		}
		var ids []uintptr
		var regErr error
		for _, k := range keys {
			r, _, err := procRegisterHotKey.Call(0, k.id, modNoRepeat, k.vk)
			if r == 0 {
				regErr = fmt.Errorf("windows: RegisterHotKey %s: %w", k.name, err)
				break
			}
			ids = append(ids, k.id)
		}
		if regErr != nil {
			for _, id := range ids {
				procUnregisterHotKey.Call(0, id)
			}
			ready <- regErr
			return
		}
		ready <- nil
		defer func() {
			for _, id := range ids {
				procUnregisterHotKey.Call(0, id)
			}
		}()

		tid, _, _ := procGetCurrentThreadID.Call()
		stop := context.AfterFunc(ctx, func() {
			procPostThreadMessage.Call(tid, wmQuit, 0, 0)
		})
		defer stop()

		var m msg
		for {
			r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 { // 0 = WM_QUIT, -1 = error
				return
			}
			if m.message != wmHotkey {
				continue
			}
			for _, k := range keys {
				if m.wParam == k.id {
					k.fn()
					break
				}
			}
		}
	})
	if err := <-ready; err != nil {
		s.log.Warn("windows media keys unavailable", "err", err)
	}
}

// Close is a no-op: the keys are released when ctx ends.
func (s *Service) Close() error { return nil }
