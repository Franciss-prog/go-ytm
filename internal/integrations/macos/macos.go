//go:build darwin

// Package macos publishes the current track to the macOS Now Playing
// information center and receives the system media keys through the
// MediaPlayer framework. It reaches the Objective-C runtime with purego
// (dlopen), so the build stays cgo-free.
package macos

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// MediaPlayer dictionary keys (the string values of the MPNowPlayingInfo
// properties; using the literals avoids symbol lookup).
const (
	keyTitle    = "title"
	keyArtist   = "artist"
	keyAlbum    = "albumTitle"
	keyDuration = "playbackDuration"
	keyElapsed  = "elapsedPlaybackTime"
	keyRate     = "playbackRate"
)

// MPNowPlayingPlaybackState values.
const (
	statePlaying = 1
	statePaused  = 2
	stateStopped = 3
)

// Status is the playback state shown by Now Playing.
type Status int

// Playback statuses.
const (
	StatusStopped Status = iota
	StatusPlaying
	StatusPaused
)

// Track is the metadata published for the current track.
type Track struct {
	VideoID  string
	Title    string
	Artists  []string
	Album    string
	Duration time.Duration
}

// Snapshot is the player state published to Now Playing.
type Snapshot struct {
	Status   Status
	Position time.Duration
	Track    *Track
}

// Handler runs media-key commands. Methods may be called from any thread;
// they must not block.
type Handler interface {
	Play()
	Pause()
	PlayPause()
	Stop()
	Next()
	Previous()
	Seek(offset time.Duration)
	SetPosition(position time.Duration)
	Quit()
}

// Options configures a Service.
type Options struct {
	// Handler receives media-key commands. Required.
	Handler Handler
	// Log receives framework errors (nil discards).
	Log *slog.Logger
}

// Service is the Now Playing / remote command integration.
type Service struct {
	handler Handler
	log     *slog.Logger
	center  objc.ID

	mu       sync.Mutex
	closed   bool
	commands []registered
}

type registered struct {
	cmd   objc.ID
	token objc.ID
	block objc.Block
}

// Open loads the frameworks, takes the shared Now Playing center and hooks
// the remote commands.
func Open(o Options) (*Service, error) {
	if o.Handler == nil {
		return nil, errors.New("macos: nil command handler")
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return nil, fmt.Errorf("macos: load Foundation: %w", err)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return nil, fmt.Errorf("macos: load MediaPlayer: %w", err)
	}
	centerClass := objc.GetClass("MPNowPlayingInfoCenter")
	commandCenterClass := objc.GetClass("MPRemoteCommandCenter")
	if centerClass == 0 || commandCenterClass == 0 {
		return nil, errors.New("macos: MediaPlayer classes unavailable")
	}
	s := &Service{
		handler: o.Handler,
		log:     o.Log,
		center:  objc.Send[objc.ID](objc.ID(centerClass), sel("defaultCenter")),
	}
	if err := s.registerCommands(objc.ID(commandCenterClass)); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Service) registerCommands(commandCenterClass objc.ID) error {
	center := objc.Send[objc.ID](commandCenterClass, sel("sharedCommandCenter"))
	if center == 0 {
		return errors.New("macos: no remote command center")
	}
	pool := newPool()
	defer pool.Send(sel("drain"))
	h := s.handler
	add := func(command string, fn func(event objc.ID)) error {
		cmd := objc.Send[objc.ID](center, sel(command))
		if cmd == 0 {
			return fmt.Errorf("macos: no %s", command)
		}
		block := objc.NewBlock(func(_ objc.Block, event objc.ID) int {
			fn(event)
			return 0 // MPRemoteCommandHandlerStatusSuccess
		})
		token := objc.Send[objc.ID](cmd, sel("addTargetWithHandler:"), objc.ID(block))
		cmd.Send(sel("setEnabled:"), true)
		s.commands = append(s.commands, registered{cmd: cmd, token: token, block: block})
		return nil
	}
	if err := add("playCommand", func(objc.ID) { h.Play() }); err != nil {
		return err
	}
	if err := add("pauseCommand", func(objc.ID) { h.Pause() }); err != nil {
		return err
	}
	if err := add("togglePlayPauseCommand", func(objc.ID) { h.PlayPause() }); err != nil {
		return err
	}
	if err := add("stopCommand", func(objc.ID) { h.Stop() }); err != nil {
		return err
	}
	if err := add("nextTrackCommand", func(objc.ID) { h.Next() }); err != nil {
		return err
	}
	if err := add("previousTrackCommand", func(objc.ID) { h.Previous() }); err != nil {
		return err
	}
	return add("changePlaybackPositionCommand", func(event objc.ID) {
		pos := objc.Send[float64](event, sel("positionTime"))
		h.SetPosition(time.Duration(pos * float64(time.Second)))
	})
}

// Publish replaces the Now Playing info and playback state.
func (s *Service) Publish(st Snapshot) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	pool := newPool()
	defer pool.Send(sel("drain"))
	var info objc.ID
	if st.Track != nil && st.Track.Title != "" {
		info = newDictionary()
		setString(info, keyTitle, st.Track.Title)
		setString(info, keyArtist, strings.Join(st.Track.Artists, ", "))
		setString(info, keyAlbum, st.Track.Album)
		if st.Track.Duration > 0 {
			setNumber(info, keyDuration, st.Track.Duration.Seconds())
		}
		setNumber(info, keyElapsed, max(st.Position.Seconds(), 0))
		rate := 0.0
		if st.Status == StatusPlaying {
			rate = 1
		}
		setNumber(info, keyRate, rate)
	}
	s.center.Send(sel("setNowPlayingInfo:"), info)
	if info != 0 {
		info.Send(sel("release"))
	}
	state := uintptr(stateStopped)
	switch st.Status {
	case StatusPlaying:
		state = statePlaying
	case StatusPaused:
		state = statePaused
	}
	s.center.Send(sel("setPlaybackState:"), state)
}

// Close unregisters the remote commands and clears Now Playing. It is safe
// to call more than once.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	commands := s.commands
	s.commands = nil
	s.mu.Unlock()

	for _, c := range commands {
		c.cmd.Send(sel("removeTarget:"), c.token)
		c.cmd.Send(sel("setEnabled:"), false)
		c.block.Release()
	}
	if s.center != 0 {
		s.center.Send(sel("setNowPlayingInfo:"), objc.ID(0))
	}
	return nil
}

var selectors sync.Map

func sel(name string) objc.SEL {
	if v, ok := selectors.Load(name); ok {
		return v.(objc.SEL)
	}
	v, _ := selectors.LoadOrStore(name, objc.RegisterName(name))
	return v.(objc.SEL)
}

func nsString(s string) objc.ID {
	return objc.Send[objc.ID](objc.ID(objc.GetClass("NSString")), sel("alloc")).Send(sel("initWithUTF8String:"), s)
}

func newDictionary() objc.ID {
	return objc.Send[objc.ID](objc.ID(objc.GetClass("NSMutableDictionary")), sel("alloc")).Send(sel("init"))
}

func newPool() objc.ID {
	return objc.Send[objc.ID](objc.ID(objc.GetClass("NSAutoreleasePool")), sel("alloc")).Send(sel("init"))
}

func setObject(dict, value objc.ID, key string) {
	k := nsString(key)
	dict.Send(sel("setObject:forKey:"), value, k)
	k.Send(sel("release"))
}

func setString(dict objc.ID, key, value string) {
	if value == "" {
		return
	}
	v := nsString(value)
	setObject(dict, v, key)
	v.Send(sel("release"))
}

func setNumber(dict objc.ID, key string, value float64) {
	n := objc.Send[objc.ID](objc.ID(objc.GetClass("NSNumber")), sel("alloc"))
	n = n.Send(sel("initWithDouble:"), value)
	setObject(dict, n, key)
	n.Send(sel("release"))
}
