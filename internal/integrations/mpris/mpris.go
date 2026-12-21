// Package mpris exposes a running player on the D-Bus MPRIS2 interface
// (org.mpris.MediaPlayer2), so desktop panels, media keys and remote controls
// can read and drive playback.
//
// The service is passive: the app publishes Snapshot values and implements
// Handler for commands. Publish never blocks on D-Bus and a slow bus client
// cannot hold up the UI.
package mpris

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// D-Bus names used by the service.
const (
	// BusName is the well-known name ytm-go owns on the session bus.
	BusName = "org.mpris.MediaPlayer2.ytmgo"
	// MediaPlayerPath is the single MPRIS2 object path.
	MediaPlayerPath = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	// RootInterface is the org.mpris.MediaPlayer2 interface.
	RootInterface = "org.mpris.MediaPlayer2"
	// PlayerInterface is the org.mpris.MediaPlayer2.Player interface.
	PlayerInterface = "org.mpris.MediaPlayer2.Player"
	// PropertiesInterface is the standard org.freedesktop.DBus.Properties interface.
	PropertiesInterface = "org.freedesktop.DBus.Properties"
	// NoTrack is the mpris:trackid value when nothing is loaded.
	NoTrack = dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")
)

// PlaybackStatus is the MPRIS2 PlaybackStatus value.
type PlaybackStatus string

// MPRIS2 playback statuses.
const (
	StatusPlaying PlaybackStatus = "Playing"
	StatusPaused  PlaybackStatus = "Paused"
	StatusStopped PlaybackStatus = "Stopped"
)

// LoopStatus is the MPRIS2 LoopStatus value.
type LoopStatus string

// MPRIS2 loop statuses.
const (
	LoopNone     LoopStatus = "None"
	LoopTrack    LoopStatus = "Track"
	LoopPlaylist LoopStatus = "Playlist"
)

// Track is the metadata published for the current track.
type Track struct {
	VideoID  string
	Title    string
	Artists  []string
	Album    string
	Duration time.Duration
	ArtURL   string
	URL      string
}

// Snapshot is the player state published to MPRIS.
type Snapshot struct {
	Status        PlaybackStatus
	LoopStatus    LoopStatus
	Shuffle       bool
	Volume        float64 // 0..1
	Position      time.Duration
	Track         *Track
	CanPlay       bool
	CanPause      bool
	CanSeek       bool
	CanGoNext     bool
	CanGoPrevious bool
}

// Handler runs MPRIS commands against the player. Methods may be called
// concurrently from D-Bus method goroutines; they must not block.
type Handler interface {
	Play()
	Pause()
	PlayPause()
	Stop()
	Next()
	Previous()
	Seek(offset time.Duration)
	SetPosition(position time.Duration)
	SetVolume(volume float64)
	SetShuffle(shuffle bool)
	SetLoopStatus(status LoopStatus)
	Quit()
}

// Options configures a Service. Zero values use the MPRIS defaults.
type Options struct {
	// BusName overrides BusName (tests use a throwaway name).
	BusName string
	// Identity is the MPRIS Identity property (default "ytm-go").
	Identity string
	// DesktopEntry is the MPRIS DesktopEntry property (default "ytm-go").
	DesktopEntry string
	// Handler receives MPRIS commands. Required.
	Handler Handler
	// Log receives D-Bus signal errors (nil discards).
	Log *slog.Logger
}

// Service is an exported MPRIS2 object on a D-Bus connection.
type Service struct {
	conn         *dbus.Conn
	owned        bool // Close closes conn
	busName      string
	identity     string
	desktopEntry string
	handler      Handler
	log          *slog.Logger

	mu     sync.Mutex
	closed bool
	st     Snapshot
}

// Open connects to the session bus and exports the MPRIS service. The
// returned Service owns the connection; Close releases the name and closes it.
func Open(o Options) (*Service, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("mpris: connect to session bus: %w", err)
	}
	s, err := newService(conn, o, true)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

// New exports the MPRIS service on an existing connection. The connection
// stays owned by the caller; Close only releases the bus name and exports.
func New(conn *dbus.Conn, o Options) (*Service, error) {
	return newService(conn, o, false)
}

func newService(conn *dbus.Conn, o Options, owned bool) (*Service, error) {
	if conn == nil {
		return nil, errors.New("mpris: nil D-Bus connection")
	}
	if o.Handler == nil {
		return nil, errors.New("mpris: nil command handler")
	}
	if o.BusName == "" {
		o.BusName = BusName
	}
	if o.Identity == "" {
		o.Identity = "ytm-go"
	}
	if o.DesktopEntry == "" {
		o.DesktopEntry = "ytm-go"
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	reply, err := conn.RequestName(o.BusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return nil, fmt.Errorf("mpris: request %s: %w", o.BusName, err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner && reply != dbus.RequestNameReplyAlreadyOwner {
		return nil, fmt.Errorf("mpris: bus name %s unavailable (%s)", o.BusName, reply)
	}

	s := &Service{
		conn:         conn,
		owned:        owned,
		busName:      o.BusName,
		identity:     o.Identity,
		desktopEntry: o.DesktopEntry,
		handler:      o.Handler,
		log:          o.Log,
		st:           normalize(Snapshot{}),
	}
	exports := []struct {
		iface   string
		obj     any
		mapping map[string]string
	}{
		{RootInterface, &root{s}, nil},
		{PlayerInterface, &player{s}, map[string]string{"SeekRelative": "Seek"}},
		{PropertiesInterface, &properties{s}, nil},
	}
	for _, e := range exports {
		if err := conn.ExportWithMap(e.obj, e.mapping, MediaPlayerPath, e.iface); err != nil {
			s.unexport()
			_, _ = conn.ReleaseName(o.BusName)
			return nil, fmt.Errorf("mpris: export %s: %w", e.iface, err)
		}
	}
	return s, nil
}

func (s *Service) unexport() {
	for _, iface := range []string{RootInterface, PlayerInterface, PropertiesInterface} {
		_ = s.conn.Export(nil, MediaPlayerPath, iface)
	}
}

// Close removes the object from the bus and releases the well-known name.
// It is safe to call more than once.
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
	s.mu.Unlock()

	var err error
	for _, iface := range []string{RootInterface, PlayerInterface, PropertiesInterface} {
		if e := s.conn.Export(nil, MediaPlayerPath, iface); e != nil {
			err = errors.Join(err, e)
		}
	}
	if _, e := s.conn.ReleaseName(s.busName); e != nil {
		err = errors.Join(err, e)
	}
	if s.owned {
		if e := s.conn.Close(); e != nil {
			err = errors.Join(err, e)
		}
	}
	return err
}

// Publish replaces the snapshot and emits PropertiesChanged for changed
// player properties. Position-only changes are stored without a signal;
// seek commands emit Seeked instead.
func (s *Service) Publish(next Snapshot) {
	next = normalize(next)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	changed := diffProps(playerProps(s.st), playerProps(next))
	s.st = next
	s.mu.Unlock()
	s.emitProperties(PlayerInterface, changed)
}

func normalize(s Snapshot) Snapshot {
	switch s.Status {
	case StatusPlaying, StatusPaused, StatusStopped:
	default:
		s.Status = StatusStopped
	}
	switch s.LoopStatus {
	case LoopNone, LoopTrack, LoopPlaylist:
	default:
		s.LoopStatus = LoopNone
	}
	if s.Volume < 0 {
		s.Volume = 0
	} else if s.Volume > 1 {
		s.Volume = 1
	}
	if s.Position < 0 {
		s.Position = 0
	}
	if s.Track != nil {
		t := *s.Track
		t.Artists = append([]string(nil), s.Track.Artists...)
		if t.Duration < 0 {
			t.Duration = 0
		}
		s.Track = &t
	}
	return s
}

// trackPath returns a stable, valid object path for a video ID. Hex keeps
// YouTube's '-' and '_' out of the path.
func trackPath(id string) dbus.ObjectPath {
	return dbus.ObjectPath("/com/ytmgo/track/" + hex.EncodeToString([]byte(id)))
}

func metadata(tr *Track) map[string]dbus.Variant {
	if tr == nil || tr.VideoID == "" {
		return map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(NoTrack)}
	}
	m := map[string]dbus.Variant{
		"mpris:trackid": dbus.MakeVariant(trackPath(tr.VideoID)),
		"xesam:title":   dbus.MakeVariant(tr.Title),
	}
	if len(tr.Artists) > 0 {
		m["xesam:artist"] = dbus.MakeVariant(append([]string(nil), tr.Artists...))
	}
	if tr.Album != "" {
		m["xesam:album"] = dbus.MakeVariant(tr.Album)
	}
	if tr.Duration > 0 {
		m["mpris:length"] = dbus.MakeVariant(tr.Duration.Microseconds())
	}
	if tr.ArtURL != "" {
		m["mpris:artUrl"] = dbus.MakeVariant(tr.ArtURL)
	}
	if tr.URL != "" {
		m["xesam:url"] = dbus.MakeVariant(tr.URL)
	}
	return m
}

func (s *Service) rootProps() map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"CanQuit":             dbus.MakeVariant(true),
		"CanRaise":            dbus.MakeVariant(false),
		"HasTrackList":        dbus.MakeVariant(false),
		"Identity":            dbus.MakeVariant(s.identity),
		"DesktopEntry":        dbus.MakeVariant(s.desktopEntry),
		"SupportedUriSchemes": dbus.MakeVariant([]string{}),
		"SupportedMimeTypes":  dbus.MakeVariant([]string{}),
	}
}

func playerProps(st Snapshot) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"PlaybackStatus": dbus.MakeVariant(string(st.Status)),
		"LoopStatus":     dbus.MakeVariant(string(st.LoopStatus)),
		"Rate":           dbus.MakeVariant(1.0),
		"Shuffle":        dbus.MakeVariant(st.Shuffle),
		"Metadata":       dbus.MakeVariant(metadata(st.Track)),
		"Volume":         dbus.MakeVariant(st.Volume),
		"MinimumRate":    dbus.MakeVariant(1.0),
		"MaximumRate":    dbus.MakeVariant(1.0),
		"CanGoNext":      dbus.MakeVariant(st.CanGoNext),
		"CanGoPrevious":  dbus.MakeVariant(st.CanGoPrevious),
		"CanPlay":        dbus.MakeVariant(st.CanPlay),
		"CanPause":       dbus.MakeVariant(st.CanPause),
		"CanSeek":        dbus.MakeVariant(st.CanSeek),
		"CanControl":     dbus.MakeVariant(true),
	}
}

func diffProps(old, next map[string]dbus.Variant) map[string]dbus.Variant {
	var changed map[string]dbus.Variant
	for k, v := range next {
		if ov, ok := old[k]; !ok || !reflect.DeepEqual(ov, v) {
			if changed == nil {
				changed = make(map[string]dbus.Variant)
			}
			changed[k] = v
		}
	}
	return changed
}

func (s *Service) emitProperties(iface string, changed map[string]dbus.Variant) {
	if len(changed) == 0 || s.conn == nil {
		return
	}
	err := s.conn.Emit(MediaPlayerPath, PropertiesInterface+".PropertiesChanged", iface, changed, []string{})
	if err != nil {
		s.log.Debug("mpris: emit PropertiesChanged", "err", err)
	}
}

func (s *Service) emitSeeked(pos time.Duration) {
	if pos < 0 {
		pos = 0
	}
	if err := s.conn.Emit(MediaPlayerPath, PlayerInterface+".Seeked", pos.Microseconds()); err != nil {
		s.log.Debug("mpris: emit Seeked", "err", err)
	}
}

func (s *Service) snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func notSupported(method string) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.NotSupported", []any{"ytm-go: " + method + " is not supported"})
}

func invalidArgs(msg string) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{msg})
}

func propertyReadOnly(name string) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{"property " + name + " is read-only"})
}

func unknownInterface(name string) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", []any{"no interface " + name})
}

// root implements org.mpris.MediaPlayer2.
type root struct{ s *Service }

// Quit asks the app to quit.
func (r *root) Quit() *dbus.Error {
	r.s.handler.Quit()
	return nil
}

// Raise is not supported (CanRaise is false).
func (r *root) Raise() *dbus.Error {
	return notSupported("Raise")
}

// player implements org.mpris.MediaPlayer2.Player.
type player struct{ s *Service }

// Play resumes playback.
func (p *player) Play() *dbus.Error {
	if !p.s.snapshot().CanPlay {
		return notSupported("Play")
	}
	p.s.handler.Play()
	return nil
}

// Pause pauses playback.
func (p *player) Pause() *dbus.Error {
	if !p.s.snapshot().CanPause {
		return notSupported("Pause")
	}
	p.s.handler.Pause()
	return nil
}

// PlayPause toggles play/pause.
func (p *player) PlayPause() *dbus.Error {
	st := p.s.snapshot()
	if !st.CanPlay && !st.CanPause {
		return notSupported("PlayPause")
	}
	p.s.handler.PlayPause()
	return nil
}

// Stop stops playback.
func (p *player) Stop() *dbus.Error {
	p.s.handler.Stop()
	return nil
}

// Next skips to the next track.
func (p *player) Next() *dbus.Error {
	if !p.s.snapshot().CanGoNext {
		return notSupported("Next")
	}
	p.s.handler.Next()
	return nil
}

// Previous skips to the previous track.
func (p *player) Previous() *dbus.Error {
	if !p.s.snapshot().CanGoPrevious {
		return notSupported("Previous")
	}
	p.s.handler.Previous()
	return nil
}

// SeekRelative moves the playback position by offset microseconds. It is
// exported as the MPRIS Seek method (the Go name avoids io.Seeker's shape).
func (p *player) SeekRelative(offset int64) *dbus.Error {
	s := p.s
	s.mu.Lock()
	if s.closed || !s.st.CanSeek {
		s.mu.Unlock()
		return notSupported("Seek")
	}
	d := time.Duration(offset) * time.Microsecond
	target := max(s.st.Position+d, 0)
	if s.st.Track != nil && s.st.Track.Duration > 0 && target > s.st.Track.Duration {
		target = s.st.Track.Duration
	}
	s.st.Position = target
	s.mu.Unlock()

	s.handler.Seek(d)
	s.emitSeeked(target)
	return nil
}

// SetPosition moves playback to position microseconds when trackID is the
// current track; other track IDs are ignored (MPRIS2).
func (p *player) SetPosition(trackID dbus.ObjectPath, position int64) *dbus.Error {
	if position < 0 {
		return invalidArgs("position must be >= 0")
	}
	s := p.s
	s.mu.Lock()
	if s.closed || !s.st.CanSeek {
		s.mu.Unlock()
		return notSupported("SetPosition")
	}
	if s.st.Track == nil || trackPath(s.st.Track.VideoID) != trackID {
		s.mu.Unlock()
		return nil
	}
	pos := time.Duration(position) * time.Microsecond
	if s.st.Track.Duration > 0 && pos > s.st.Track.Duration {
		pos = s.st.Track.Duration
	}
	s.st.Position = pos
	s.mu.Unlock()

	s.handler.SetPosition(pos)
	s.emitSeeked(pos)
	return nil
}

// OpenUri is not supported.
func (p *player) OpenUri(uri string) *dbus.Error {
	return notSupported("OpenUri")
}

// properties implements org.freedesktop.DBus.Properties.
type properties struct{ s *Service }

// Get returns one property.
func (p *properties) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	s := p.s
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	switch iface {
	case RootInterface:
		if v, ok := s.rootProps()[name]; ok {
			return v, nil
		}
		return dbus.Variant{}, invalidArgs("no property " + name)
	case PlayerInterface:
		if name == "Position" {
			return dbus.MakeVariant(st.Position.Microseconds()), nil
		}
		if v, ok := playerProps(st)[name]; ok {
			return v, nil
		}
		return dbus.Variant{}, invalidArgs("no property " + name)
	default:
		return dbus.Variant{}, unknownInterface(iface)
	}
}

// GetAll returns every property of an interface.
func (p *properties) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	s := p.s
	s.mu.Lock()
	st := s.st
	s.mu.Unlock()
	switch iface {
	case RootInterface:
		return s.rootProps(), nil
	case PlayerInterface:
		props := playerProps(st)
		props["Position"] = dbus.MakeVariant(st.Position.Microseconds())
		return props, nil
	default:
		return nil, unknownInterface(iface)
	}
}

// Set updates a writable player property and forwards it to the handler.
func (p *properties) Set(iface, name string, value dbus.Variant) *dbus.Error {
	s := p.s
	if iface != PlayerInterface {
		if iface != RootInterface {
			return unknownInterface(iface)
		}
		if _, ok := s.rootProps()[name]; ok {
			return propertyReadOnly(name)
		}
		return invalidArgs("no property " + name)
	}
	switch name {
	case "Volume":
		var v float64
		if err := value.Store(&v); err != nil {
			return invalidArgs("Volume: " + err.Error())
		}
		if v < 0 || v > 1 {
			return invalidArgs("Volume must be between 0 and 1")
		}
		s.mu.Lock()
		s.st.Volume = v
		s.mu.Unlock()
		s.emitProperties(PlayerInterface, map[string]dbus.Variant{"Volume": dbus.MakeVariant(v)})
		s.handler.SetVolume(v)
		return nil
	case "Shuffle":
		var v bool
		if err := value.Store(&v); err != nil {
			return invalidArgs("Shuffle: " + err.Error())
		}
		s.mu.Lock()
		s.st.Shuffle = v
		s.mu.Unlock()
		s.emitProperties(PlayerInterface, map[string]dbus.Variant{"Shuffle": dbus.MakeVariant(v)})
		s.handler.SetShuffle(v)
		return nil
	case "LoopStatus":
		var v string
		if err := value.Store(&v); err != nil {
			return invalidArgs("LoopStatus: " + err.Error())
		}
		ls := LoopStatus(v)
		switch ls {
		case LoopNone, LoopTrack, LoopPlaylist:
		default:
			return invalidArgs("LoopStatus must be None, Track or Playlist")
		}
		s.mu.Lock()
		s.st.LoopStatus = ls
		s.mu.Unlock()
		s.emitProperties(PlayerInterface, map[string]dbus.Variant{"LoopStatus": dbus.MakeVariant(v)})
		s.handler.SetLoopStatus(ls)
		return nil
	default:
		st := s.snapshot()
		if _, ok := playerProps(st)[name]; ok {
			return propertyReadOnly(name)
		}
		return invalidArgs("no property " + name)
	}
}
