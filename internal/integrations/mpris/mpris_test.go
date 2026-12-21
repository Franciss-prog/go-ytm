//go:build linux

package mpris

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type fakeState struct {
	calls   []string
	seek    time.Duration
	pos     time.Duration
	volume  float64
	shuffle bool
	loop    LoopStatus
}

type fakeHandler struct {
	mu    sync.Mutex
	state fakeState
}

func (f *fakeHandler) record(name string) {
	f.mu.Lock()
	f.state.calls = append(f.state.calls, name)
	f.mu.Unlock()
}

func (f *fakeHandler) Play()      { f.record("Play") }
func (f *fakeHandler) Pause()     { f.record("Pause") }
func (f *fakeHandler) PlayPause() { f.record("PlayPause") }
func (f *fakeHandler) Stop()      { f.record("Stop") }
func (f *fakeHandler) Next()      { f.record("Next") }
func (f *fakeHandler) Previous()  { f.record("Previous") }
func (f *fakeHandler) Quit()      { f.record("Quit") }

func (f *fakeHandler) Seek(offset time.Duration) {
	f.mu.Lock()
	f.state.seek = offset
	f.state.calls = append(f.state.calls, "Seek")
	f.mu.Unlock()
}

func (f *fakeHandler) SetPosition(position time.Duration) {
	f.mu.Lock()
	f.state.pos = position
	f.state.calls = append(f.state.calls, "SetPosition")
	f.mu.Unlock()
}

func (f *fakeHandler) SetVolume(volume float64) {
	f.mu.Lock()
	f.state.volume = volume
	f.state.calls = append(f.state.calls, "SetVolume")
	f.mu.Unlock()
}

func (f *fakeHandler) SetShuffle(shuffle bool) {
	f.mu.Lock()
	f.state.shuffle = shuffle
	f.state.calls = append(f.state.calls, "SetShuffle")
	f.mu.Unlock()
}

func (f *fakeHandler) SetLoopStatus(status LoopStatus) {
	f.mu.Lock()
	f.state.loop = status
	f.state.calls = append(f.state.calls, "SetLoopStatus")
	f.mu.Unlock()
}

func (f *fakeHandler) hasCall(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.state.calls {
		if c == name {
			return true
		}
	}
	return false
}

func (f *fakeHandler) lastCall() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.state.calls) == 0 {
		return ""
	}
	return f.state.calls[len(f.state.calls)-1]
}

func (f *fakeHandler) snap() fakeState {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.state
	c.calls = append([]string(nil), f.state.calls...)
	return c
}

func startSessionBus(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed; skipping MPRIS D-Bus test")
	}
	dir, err := os.MkdirTemp("", "ytm-mpris-")
	if err != nil {
		t.Fatal(err)
	}
	addr := "unix:path=" + filepath.Join(dir, "bus")
	cmd := exec.Command(bin, "--session", "--nofork", "--nopidfile", "--nosyslog", "--print-address=1", "--address="+addr)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.RemoveAll(dir)
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		t.Skipf("cannot start dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		_ = os.RemoveAll(dir)
	})

	type lineResult struct {
		line string
		err  error
	}
	lines := make(chan lineResult, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		lines <- lineResult{line: line, err: err}
	}()
	select {
	case r := <-lines:
		if r.err != nil {
			t.Fatalf("dbus-daemon address: %v (stderr: %s)", r.err, stderr.String())
		}
		return strings.TrimSpace(r.line)
	case <-time.After(5 * time.Second):
		t.Fatalf("dbus-daemon did not print an address (stderr: %s)", stderr.String())
		return ""
	}
}

func connectBus(t *testing.T) *dbus.Conn {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatalf("connect session bus: %v", err)
	}
	return conn
}

func waitSignal(t *testing.T, ch <-chan *dbus.Signal, match func(*dbus.Signal) bool) *dbus.Signal {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case sig := <-ch:
			if sig != nil && match(sig) {
				return sig
			}
		case <-deadline:
			t.Fatal("timed out waiting for D-Bus signal")
		}
	}
}

func signalBodyMap(t *testing.T, sig *dbus.Signal, index int) map[string]dbus.Variant {
	t.Helper()
	m, ok := sig.Body[index].(map[string]dbus.Variant)
	if !ok {
		t.Fatalf("signal body[%d] = %T, want map[string]dbus.Variant", index, sig.Body[index])
	}
	return m
}

func callGet(t *testing.T, obj dbus.BusObject, iface, prop string) dbus.Variant {
	t.Helper()
	var v dbus.Variant
	if err := obj.Call(PropertiesInterface+".Get", 0, iface, prop).Store(&v); err != nil {
		t.Fatalf("Get(%s, %s): %v", iface, prop, err)
	}
	return v
}

func TestServicePropertiesAndCommands(t *testing.T) {
	const busName = "org.mpris.MediaPlayer2.ytmtest"
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", startSessionBus(t))

	fake := &fakeHandler{}
	serverConn := connectBus(t)
	t.Cleanup(func() { _ = serverConn.Close() })
	svc, err := New(serverConn, Options{BusName: busName, Handler: fake})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	clientConn := connectBus(t)
	t.Cleanup(func() { _ = clientConn.Close() })
	signals := make(chan *dbus.Signal, 32)
	clientConn.Signal(signals)
	t.Cleanup(func() { clientConn.RemoveSignal(signals) })
	if err := clientConn.AddMatchSignal(
		dbus.WithMatchInterface(PropertiesInterface),
		dbus.WithMatchMember("PropertiesChanged"),
		dbus.WithMatchObjectPath(MediaPlayerPath),
	); err != nil {
		t.Fatalf("match PropertiesChanged: %v", err)
	}
	if err := clientConn.AddMatchSignal(
		dbus.WithMatchInterface(PlayerInterface),
		dbus.WithMatchMember("Seeked"),
		dbus.WithMatchObjectPath(MediaPlayerPath),
	); err != nil {
		t.Fatalf("match Seeked: %v", err)
	}

	obj := clientConn.Object(busName, MediaPlayerPath)

	// Root interface properties.
	var rootProps map[string]dbus.Variant
	if err := obj.Call(PropertiesInterface+".GetAll", 0, RootInterface).Store(&rootProps); err != nil {
		t.Fatalf("GetAll(root): %v", err)
	}
	if got := rootProps["Identity"].Value(); got != "ytm-go" {
		t.Fatalf("Identity = %v", got)
	}
	if got := rootProps["DesktopEntry"].Value(); got != "ytm-go" {
		t.Fatalf("DesktopEntry = %v", got)
	}
	if got := rootProps["CanQuit"].Value(); got != true {
		t.Fatalf("CanQuit = %v", got)
	}
	if got := rootProps["CanRaise"].Value(); got != false {
		t.Fatalf("CanRaise = %v", got)
	}

	track := &Track{
		VideoID:  "dQw4w9WgXcQ",
		Title:    "Instant Crush",
		Artists:  []string{"Daft Punk", "Julian Casablancas"},
		Album:    "Random Access Memories",
		Duration: 5*time.Minute + 37*time.Second,
		ArtURL:   "https://example.test/art.jpg",
	}
	svc.Publish(Snapshot{
		Status:        StatusPlaying,
		LoopStatus:    LoopPlaylist,
		Shuffle:       true,
		Volume:        0.4,
		Position:      10 * time.Second,
		Track:         track,
		CanPlay:       true,
		CanPause:      true,
		CanSeek:       true,
		CanGoNext:     true,
		CanGoPrevious: true,
	})

	sig := waitSignal(t, signals, func(s *dbus.Signal) bool {
		return s.Name == PropertiesInterface+".PropertiesChanged" && s.Body[0] == PlayerInterface
	})
	changed := signalBodyMap(t, sig, 1)
	for _, key := range []string{"PlaybackStatus", "LoopStatus", "Shuffle", "Metadata", "Volume", "CanGoNext", "CanGoPrevious", "CanSeek"} {
		if _, ok := changed[key]; !ok {
			t.Fatalf("PropertiesChanged misses %s: %v", key, changed)
		}
	}

	if got := callGet(t, obj, PlayerInterface, "PlaybackStatus").Value(); got != "Playing" {
		t.Fatalf("PlaybackStatus = %v", got)
	}
	if got := callGet(t, obj, PlayerInterface, "LoopStatus").Value(); got != "Playlist" {
		t.Fatalf("LoopStatus = %v", got)
	}
	if got := callGet(t, obj, PlayerInterface, "Shuffle").Value(); got != true {
		t.Fatalf("Shuffle = %v", got)
	}
	if got := callGet(t, obj, PlayerInterface, "Volume").Value(); got != 0.4 {
		t.Fatalf("Volume = %v", got)
	}
	if got := callGet(t, obj, PlayerInterface, "Position").Value(); got != int64((10 * time.Second).Microseconds()) {
		t.Fatalf("Position = %v", got)
	}

	var meta map[string]dbus.Variant
	if err := obj.Call(PropertiesInterface+".Get", 0, PlayerInterface, "Metadata").Store(&meta); err != nil {
		t.Fatalf("Get(Metadata): %v", err)
	}
	if got := meta["mpris:trackid"].Value(); got != trackPath(track.VideoID) {
		t.Fatalf("mpris:trackid = %v", got)
	}
	if got := meta["xesam:title"].Value(); got != track.Title {
		t.Fatalf("xesam:title = %v", got)
	}
	if got := meta["xesam:album"].Value(); got != track.Album {
		t.Fatalf("xesam:album = %v", got)
	}
	if got := meta["mpris:length"].Value(); got != track.Duration.Microseconds() {
		t.Fatalf("mpris:length = %v", got)
	}
	if got := meta["mpris:artUrl"].Value(); got != track.ArtURL {
		t.Fatalf("mpris:artUrl = %v", got)
	}
	artists, ok := meta["xesam:artist"].Value().([]string)
	if !ok || len(artists) != 2 || artists[0] != "Daft Punk" || artists[1] != "Julian Casablancas" {
		t.Fatalf("xesam:artist = %#v", meta["xesam:artist"].Value())
	}

	// Writable properties go through the handler and emit PropertiesChanged.
	if err := obj.Call(PropertiesInterface+".Set", 0, PlayerInterface, "Volume", dbus.MakeVariant(0.75)).Err; err != nil {
		t.Fatalf("Set Volume: %v", err)
	}
	if got := fake.snap().volume; got != 0.75 {
		t.Fatalf("SetVolume handler = %v", got)
	}
	if got := callGet(t, obj, PlayerInterface, "Volume").Value(); got != 0.75 {
		t.Fatalf("Volume after Set = %v", got)
	}
	sig = waitSignal(t, signals, func(s *dbus.Signal) bool {
		return s.Name == PropertiesInterface+".PropertiesChanged" && s.Body[0] == PlayerInterface
	})
	if _, ok := signalBodyMap(t, sig, 1)["Volume"]; !ok {
		t.Fatalf("Volume change signal missing Volume: %v", sig.Body)
	}

	if err := obj.Call(PropertiesInterface+".Set", 0, PlayerInterface, "Shuffle", dbus.MakeVariant(false)).Err; err != nil {
		t.Fatalf("Set Shuffle: %v", err)
	}
	if fake.snap().shuffle || !fake.hasCall("SetShuffle") {
		t.Fatalf("SetShuffle handler = %+v", fake.snap())
	}
	waitSignal(t, signals, func(s *dbus.Signal) bool {
		return s.Name == PropertiesInterface+".PropertiesChanged" && s.Body[0] == PlayerInterface
	})

	if err := obj.Call(PropertiesInterface+".Set", 0, PlayerInterface, "LoopStatus", dbus.MakeVariant("Track")).Err; err != nil {
		t.Fatalf("Set LoopStatus: %v", err)
	}
	if got := fake.snap().loop; got != LoopTrack {
		t.Fatalf("SetLoopStatus handler = %v", got)
	}
	waitSignal(t, signals, func(s *dbus.Signal) bool {
		return s.Name == PropertiesInterface+".PropertiesChanged" && s.Body[0] == PlayerInterface
	})

	// Invalid and read-only property writes.
	invalid := obj.Call(PropertiesInterface+".Set", 0, PlayerInterface, "Volume", dbus.MakeVariant(1.5)).Err
	assertDBusError(t, invalid, "org.freedesktop.DBus.Error.InvalidArgs")
	readonly := obj.Call(PropertiesInterface+".Set", 0, PlayerInterface, "PlaybackStatus", dbus.MakeVariant("Paused")).Err
	assertDBusError(t, readonly, "org.freedesktop.DBus.Error.PropertyReadOnly")
	badLoop := obj.Call(PropertiesInterface+".Set", 0, PlayerInterface, "LoopStatus", dbus.MakeVariant("Bogus")).Err
	assertDBusError(t, badLoop, "org.freedesktop.DBus.Error.InvalidArgs")

	// Player commands.
	for _, step := range []struct {
		method string
		want   string
	}{
		{PlayerInterface + ".Play", "Play"},
		{PlayerInterface + ".Pause", "Pause"},
		{PlayerInterface + ".PlayPause", "PlayPause"},
		{PlayerInterface + ".Stop", "Stop"},
		{PlayerInterface + ".Next", "Next"},
		{PlayerInterface + ".Previous", "Previous"},
		{RootInterface + ".Quit", "Quit"},
	} {
		if err := obj.Call(step.method, 0).Err; err != nil {
			t.Fatalf("%s: %v", step.method, err)
		}
		if got := fake.lastCall(); got != step.want {
			t.Fatalf("%s called %q, want %q", step.method, got, step.want)
		}
	}

	// Relative seek emits Seeked with the resulting absolute position.
	const seekUs = int64(5_000_000)
	if err := obj.Call(PlayerInterface+".Seek", 0, seekUs).Err; err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if got := fake.snap().seek; got != 5*time.Second {
		t.Fatalf("Seek handler = %v", got)
	}
	sig = waitSignal(t, signals, func(s *dbus.Signal) bool {
		return s.Name == PlayerInterface+".Seeked"
	})
	if got, ok := sig.Body[0].(int64); !ok || got != int64((15*time.Second).Microseconds()) {
		t.Fatalf("Seeked body = %#v", sig.Body)
	}

	// SetPosition ignores a track id that is not current.
	wrongTrack := dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/Other")
	if err := obj.Call(PlayerInterface+".SetPosition", 0, wrongTrack, int64(1_000_000)).Err; err != nil {
		t.Fatalf("SetPosition(wrong track): %v", err)
	}
	if fake.hasCall("SetPosition") {
		t.Fatal("SetPosition called handler for a different track")
	}
	if err := obj.Call(PlayerInterface+".SetPosition", 0, trackPath(track.VideoID), int64(1_000_000)).Err; err != nil {
		t.Fatalf("SetPosition: %v", err)
	}
	if got := fake.snap().pos; got != time.Second {
		t.Fatalf("SetPosition handler = %v", got)
	}
	sig = waitSignal(t, signals, func(s *dbus.Signal) bool {
		return s.Name == PlayerInterface+".Seeked"
	})
	if got, ok := sig.Body[0].(int64); !ok || got != int64(time.Second.Microseconds()) {
		t.Fatalf("Seeked body = %#v", sig.Body)
	}
	negativePos := obj.Call(PlayerInterface+".SetPosition", 0, trackPath(track.VideoID), int64(-1)).Err
	assertDBusError(t, negativePos, "org.freedesktop.DBus.Error.InvalidArgs")

	// Unsupported methods report NotSupported.
	assertDBusError(t, obj.Call(PlayerInterface+".OpenUri", 0, "https://example.test").Err, "org.freedesktop.DBus.Error.NotSupported")
	assertDBusError(t, obj.Call(RootInterface+".Raise", 0).Err, "org.freedesktop.DBus.Error.NotSupported")

	// Close is idempotent and releases the name.
	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func assertDBusError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got nil error, want %s", want)
	}
	var derr dbus.Error
	if !errors.As(err, &derr) {
		t.Fatalf("error = %T %v, want dbus.Error %s", err, err, want)
	}
	if derr.Name != want {
		t.Fatalf("error name = %q, want %q", derr.Name, want)
	}
}

func TestNoTrackMetadata(t *testing.T) {
	meta := metadata(nil)
	if got := meta["mpris:trackid"].Value(); got != NoTrack {
		t.Fatalf("mpris:trackid = %v, want %v", got, NoTrack)
	}
	if len(meta) != 1 {
		t.Fatalf("metadata = %v, want only mpris:trackid", meta)
	}
}

func TestOpenWithoutSessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "missing-bus"))
	if svc, err := Open(Options{Handler: &fakeHandler{}}); err == nil {
		_ = svc.Close()
		t.Fatal("Open succeeded without a session bus")
	}
}

func TestNewRejectsNilHandler(t *testing.T) {
	if _, err := New(nil, Options{Handler: &fakeHandler{}}); err == nil {
		t.Fatal("New accepted a nil connection")
	}
}
