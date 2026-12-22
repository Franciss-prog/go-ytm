package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Franciss-Prog/go-ytm/internal/art"
	"github.com/Franciss-Prog/go-ytm/internal/config"
	"github.com/Franciss-Prog/go-ytm/internal/integrations/spotify"
	"github.com/Franciss-Prog/go-ytm/internal/ipc"
	"github.com/Franciss-Prog/go-ytm/internal/keys"
	"github.com/Franciss-Prog/go-ytm/internal/player"
	"github.com/Franciss-Prog/go-ytm/internal/queue"
	"github.com/Franciss-Prog/go-ytm/internal/store"
	"github.com/Franciss-Prog/go-ytm/internal/style"
	"github.com/Franciss-Prog/go-ytm/internal/theme"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// MaxHistory bounds the back/forward stacks (as the original).
const MaxHistory = 20

// volumeStep is the volume change per volume_up/down press.
const volumeStep = 5

// Options configure the root model. Everything is a value or an interface
// the model only calls non-blocking methods on.
type Options struct {
	Config     config.Config
	Keymap     *keys.Keymap
	KeymapPath string
	Theme      theme.Theme
	NoColor    bool
	// Player may be nil (mpv missing): playback actions then toast.
	Player player.Player
	Log    *slog.Logger
	// Toasts are shown at start (config diagnostics, missing mpv, …).
	Toasts []Toast
	// Context ends timers when the program stops (default Background).
	Context context.Context

	// Themes re-resolves the theme on settings changes (nil: styles only).
	Themes ThemeService
	// ConfigPath and PatchConfig persist Settings and toggle_transparency
	// (config.Patch in production; nil = session only).
	ConfigPath  string
	PatchConfig func(path string, changes []config.Change) error
	// Profile is the color depth styles are built for.
	Profile colorprofile.Profile

	// Streams resolves stream URLs; nil disables playback from the queue.
	Streams Streams
	// Prefetch keeps the next track resolved (nil: none).
	Prefetch Prefetcher
	// Queue is the playback queue (nil: a new one).
	Queue *queue.Queue
	// API is the YouTube Music client (nil: library and search pages show
	// an error). SignedIn reports whether it carries a saved session.
	API      ytmusic.Client
	SignedIn bool
	// Art fetches cover art (nil: no art).
	Art art.Fetcher
	// Spectrum is the visualizer (nil: unavailable).
	Spectrum Spectrum
	// Local keeps play and search history on disk (nil: this session only).
	Local Local
	// Downloads saves tracks for offline play (nil: Download toasts).
	Downloads Downloads
	// Session is the last session to restore (nil: start fresh).
	Session *store.Session
	// ShuffleLocks are the per-playlist shuffle locks (nil: none).
	ShuffleLocks ShuffleLocks
	// Lyrics finds lyrics for the lyrics pane (nil: unavailable).
	Lyrics LyricsFinder
	// Media publishes playback state to the OS (nil: none).
	Media Media
	// Spotify extracts playlists for the import popup (nil: unavailable).
	Spotify spotify.Fetcher
}

// Local is the on-disk history (*store.DB). Its methods block: the model
// calls them only from commands.
type Local interface {
	LogPlay(ctx context.Context, t ytmusic.Track, listened time.Duration) error
	RecentPlays(ctx context.Context, limit int) ([]ytmusic.Track, error)
	LogSearch(ctx context.Context, query, filter string) error
	RecentSearches(ctx context.Context, limit int) ([]string, error)
}

// localPlaysMsg delivers the stored play log at start.
type localPlaysMsg struct{ tracks []ytmusic.Track }

// loadPlays reads the stored play log (nil without a store).
func (m *Model) loadPlays() tea.Cmd {
	l, ctx, log := m.o.Local, m.o.Context, m.log
	if l == nil {
		return nil
	}
	return func() tea.Msg {
		ts, err := l.RecentPlays(ctx, recentMax)
		if err != nil {
			log.Warn("ui: play history unreadable", "err", err)
			return nil
		}
		return localPlaysMsg{ts}
	}
}

// localWrite runs a store write in a command; failures only reach the log
// (history is best effort, as in ytm-player).
func localWrite(ctx context.Context, log *slog.Logger, what string, f func(context.Context) error) tea.Cmd {
	return func() tea.Msg {
		if err := f(ctx); err != nil {
			log.Warn("ui: "+what+" not saved", "err", err)
		}
		return nil
	}
}

// PlayerEventMsg carries a player event into Update (sent by the app's
// forwarder goroutine with tea.Program.Send).
type PlayerEventMsg struct{ Event player.Event }

// NowPlayingMsg sets display metadata for the current track.
type NowPlayingMsg NowPlaying

// IPCRequestMsg carries a CLI control command into Update (sent by the app's
// IPC server); the answer goes back on Reply (spec 06).
type IPCRequestMsg struct {
	Cmd   string
	Args  json.RawMessage
	Reply chan<- IPCReply
}

// IPCReply is the model's answer to an IPCRequestMsg. A non-nil Err is a
// *ipc.Fault when the failure has a wire code.
type IPCReply struct {
	Data any
	Err  error
}

type chordTimeoutMsg struct{ seq uint64 }

// Model is the root Bubble Tea model.
type Model struct {
	o    Options
	log  *slog.Logger
	st   *style.UI
	disp *keys.Dispatcher

	width, height int

	pages   map[PageID]Page
	current PageID
	tab     PageID // highlighted tab (spec 09)
	back    []navEntry
	forward []navEntry

	sidebar, lyrics bool
	side            *playlistSidebar
	focus           pane

	settings *settings // open Settings popup, or nil
	popup    popup     // open popup (actions, picker, confirm, …), or nil
	themeErr string    // last theme problem toasted (toast once)

	bar     barState
	geom    frameGeom // interactive frame parts of the last View
	toasts  toasts
	quiting bool

	pb    playback
	plays localPlays // in-app play log (Recently Played → Local)
	art   artState
	spec  specState
	lyr   lyricsState

	scrubSeq uint64 // bumps per wheel tick on the progress bar

	mediaLast MediaSnapshot // last state published to Media
}

// New builds the root model.
func New(o Options) *Model {
	if o.Keymap == nil {
		o.Keymap = keys.Default()
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Context == nil {
		o.Context = context.Background()
	}
	if o.Queue == nil {
		o.Queue = queue.New(nil)
	}
	m := &Model{
		o: o, log: o.Log,
		disp:    keys.NewDispatcher(o.Keymap),
		pages:   newPages(),
		current: PageID(o.Config.General.StartupPage),
		sidebar: o.Config.UI.ShowSidebar,
		side:    newPlaylistSidebar(o.Config.UI.SidebarOverflow == "wrap"),
		bar:     barState{style: o.Config.UI.ProgressStyle, repeat: "off"},
		toasts:  toasts{ctx: o.Context},
		pb:      playback{q: o.Queue},
		art:     newArtState(o.Art, o.Config.UI.AlbumArtMode),
		lyr:     lyricsState{find: o.Lyrics, translit: o.Config.Lyrics.Transliteration},
	}
	m.pages[PageHelp] = &help{keymap: o.Keymap, path: o.KeymapPath}
	m.pages[PageQueue] = newQueuePage(columns(o.Config), o.Queue)
	m.pages[PageLibrary] = newLibraryPage()
	m.pages[PageSearch] = newSearchPage(columns(o.Config))
	m.pages[PageTrack] = newTrackPage(&m.bar, &m.art, &m.spec, o.Queue)
	m.pages[PageLiked] = newLikedPage(columns(o.Config))
	m.pages[PageBrowse] = newBrowsePage(o.Config.UI.Region, o.Config.UI.HomeShelves)
	m.pages[PageRecent] = newRecentPage(columns(o.Config), &m.plays)
	if _, ok := m.pages[m.current]; !ok {
		m.current = PageLibrary
	}
	m.tab = tabOf(m.current)
	if m.tab == "" {
		m.tab = PageLibrary
	}
	if o.Player != nil {
		m.bar.st = o.Player.State()
	}
	m.syncQueueFlags()
	m.restoreSession(o.Session)
	m.restyle()
	for _, t := range o.Toasts {
		m.toasts.push(t)
	}
	return m
}

func (m *Model) restyle() {
	var v uint64 = 1
	if m.st != nil {
		v = m.st.Version + 1
	}
	m.st = style.NewUI(m.o.Theme, style.UIOptions{
		Transparent: m.o.Config.Theme.Transparent,
		Selection:   style.Selection(m.o.Config.Theme.TransparentSelection),
		PopupFill:   m.o.Config.Theme.PopupFill,
		NoColor:     m.o.NoColor,
		Icons:       style.ResolveIcons(m.o.Config.UI.Icons, true, true),
		Profile:     m.o.Profile,
	}, v)
}

// Styles exposes the current styles (tests).
func (m *Model) Styles() *style.UI { return m.st }

// Current returns the active page.
func (m *Model) Current() PageID { return m.current }

// Init implements tea.Model.
//
// In transparent mode it asks the terminal for its background (OSC 11):
// contrast is then checked against what is really behind the text. Only
// at start, while no root background has been set by us.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.toasts.armAll(), m.activate(), m.queryKitty(), m.loadPlays()}
	if m.sidebar {
		cmds = append(cmds, m.side.ensure(m.ctx()))
	}
	if m.o.Config.Theme.Transparent && m.o.Themes != nil && !m.o.NoColor {
		cmds = append(cmds, tea.RequestBackgroundColor)
	}
	return tea.Batch(cmds...)
}

// SettingsOpen reports whether the Settings popup is open (tests).
func (m *Model) SettingsOpen() bool { return m.settings != nil }

func (m *Model) ctx() *Context {
	return &Context{
		Keymap: m.o.Keymap, KeymapPath: m.o.KeymapPath, Height: m.layout().mainH,
		API: m.o.API, SignedIn: m.o.SignedIn, Root: m.o.Context, Columns: columns(m.o.Config), Styles: m.st, Log: m.log,
		Local: m.o.Local, ShuffleLocks: m.o.ShuffleLocks, Spotify: m.o.Spotify,
	}
}

// Update implements tea.Model. After every message the visualizer and
// the cover art follow the page and the current track.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.update(msg)
	m.syncSpectrum()
	if a := m.syncArt(); a != nil {
		cmd = tea.Batch(cmd, a)
	}
	if l := m.syncLyrics(); l != nil {
		cmd = tea.Batch(cmd, l)
	}
	if h := m.syncHover(); h != nil {
		cmd = tea.Batch(cmd, h)
	}
	m.syncMedia()
	return m, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case artLoadedMsg:
		m.artLoaded(msg)
		return m, nil
	case lyricsLoadedMsg:
		m.lyricsLoaded(msg)
		return m, nil
	case lyricsResumeMsg:
		if msg.seq == m.lyr.seq {
			m.lyr.manual = false
		}
		return m, nil
	case SpectrumMsg:
		if m.spec.active {
			m.spec.levels = msg.Levels
		}
		return m, nil
	case uv.KittyGraphicsEvent:
		m.kittyReply(msg)
		return m, nil
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyPressMsg:
		cmd := m.key(msg)
		return m, cmd
	case tea.MouseClickMsg:
		cmd := m.click(msg.Mouse())
		return m, cmd
	case hoverMsg:
		cmd := m.hovered(msg)
		return m, cmd
	case scrubCommitMsg:
		m.commitScrub(msg.seq)
		return m, nil
	case tea.MouseWheelMsg:
		cmd := m.wheel(msg.Mouse())
		return m, cmd
	case chordTimeoutMsg:
		m.disp.Timeout(msg.seq)
		return m, nil
	case toastExpiredMsg:
		m.toasts.expire(msg.id)
		return m, nil
	case Toast:
		return m, m.toasts.push(msg)
	case PlayerEventMsg:
		cmd := m.playerEvent(msg.Event)
		return m, cmd
	case MediaCommandMsg:
		cmd := m.mediaCommand(msg)
		return m, cmd
	case IPCRequestMsg:
		data, err, cmd := m.ipcCommand(msg.Cmd, msg.Args)
		if msg.Reply != nil {
			select {
			case msg.Reply <- IPCReply{Data: data, Err: err}:
			default:
			}
		}
		return m, cmd
	case NowPlayingMsg:
		m.bar.now = NowPlaying(msg)
		return m, nil
	case ThemeChangedMsg:
		cmd := m.themeChanged(msg.Result)
		return m, cmd
	case tea.BackgroundColorMsg:
		if m.o.Themes != nil && msg.Color != nil {
			m.o.Themes.SetTerminalBg(msg.Color)
		}
		return m, nil
	case PlayMsg:
		cmd := m.play(msg)
		return m, cmd
	case RadioMsg:
		cmd := m.startRadio(msg)
		return m, cmd
	case radioLoadedMsg:
		cmd := m.radioLoaded(msg)
		return m, cmd
	case discoveryMsg:
		cmd := m.discovered(msg)
		return m, cmd
	case shuffleLockMsg:
		cmd := m.toggleShuffleLock(msg.id)
		return m, cmd
	case DownloadMsg:
		cmd := m.download(msg)
		return m, cmd
	case downloadedMsg:
		cmd := m.downloaded(msg)
		return m, cmd
	case localPlaysMsg:
		m.plays.seed(msg.tracks)
		return m, nil
	case historyReportedMsg:
		m.historyReported(msg)
		return m, nil
	case regionPickedMsg:
		cmd := m.regionPicked(msg.code)
		return m, cmd
	case EnqueueMsg:
		cmd := m.enqueue(msg)
		return m, cmd
	case PrefetchedMsg:
		cmd := m.prefetched(msg.Result)
		return m, cmd
	case resolvedMsg:
		cmd := m.resolved(msg)
		return m, cmd
	case appendReadyMsg:
		cmd := m.appendReady(msg)
		return m, cmd
	case sidebarLoadedMsg:
		m.side.receive(msg)
		return m, nil
	case pageMsg:
		cmd := m.deliver(msg)
		return m, cmd
	case popupMsg:
		cmd := m.deliverPopup(msg)
		return m, cmd
	case openPopupMsg:
		m.popup = msg.p
		return m, nil
	case openPickerMsg:
		cmd := m.openPicker(msg)
		return m, cmd
	case actionMsg:
		cmd := m.action(msg.a)
		return m, cmd
	case editDoneMsg:
		cmd := m.editDone(msg)
		return m, cmd
	case openMsg:
		cmd := m.open(msg.page)
		return m, cmd
	case jumpMsg:
		if _, ok := m.pb.q.JumpTo(msg.pos); !ok {
			return m, nil
		}
		cmd := m.startCurrent(0)
		return m, cmd
	case queueEditedMsg:
		cmd := m.queueEdited()
		return m, cmd
	case settingsSavedMsg:
		if msg.err != nil {
			m.log.Error("ui: saving settings failed", "err", msg.err)
			return m, m.toasts.push(Toast{Severity: SevError, Text: "Couldn't save settings; see the log"})
		}
		return m, m.toasts.push(Toast{Severity: SevSuccess, Text: "Settings saved"})
	}
	return m, nil
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	if m.settings != nil {
		return m.settingsKey(msg)
	}
	if m.popup != nil {
		return m.popupKey(msg)
	}
	if m.sideFocused() && m.side.list.Filtering() {
		m.side.list.Key(msg)
		return nil
	}
	page := m.pages[m.current]
	if page.Capturing() {
		p, cmd := page.Key(msg, m.ctx())
		m.pages[m.current] = p
		return cmd
	}
	r := m.disp.Feed(keys.FromTea(msg.Key()))
	switch {
	case r.Pending:
		seq := m.disp.Seq()
		d := time.Duration(m.o.Config.Keys.ChordTimeoutMS) * time.Millisecond
		if d <= 0 {
			d = time.Second
		}
		return after(m.o.Context, d, chordTimeoutMsg{seq})
	case r.Action != nil:
		return m.action(*r.Action)
	}
	return nil
}

func (m *Model) action(a keys.Action) tea.Cmd {
	if m.sideFocused() {
		if cmd, ok := m.sidebarAction(a); ok {
			return cmd
		}
	}
	if m.lyricsFocused() {
		if cmd, ok := m.lyricsAction(a); ok {
			return cmd
		}
	}
	p, cmd, handled := m.pages[m.current].Action(a, m.ctx())
	m.pages[m.current] = p
	if handled {
		return cmd
	}
	return tea.Batch(cmd, m.global(a))
}

// notYet lists actions whose features arrive in later milestones.
var notYet = map[string]string{
	"like_toggle":     "likes",
	"current_context": "pages", "jump_to_current": "the queue",
	"command_palette": "the command palette", "theme_picker": "the theme picker",
}

func (m *Model) global(a keys.Action) tea.Cmd {
	if id, ok := pageActions[a.Name]; ok {
		return m.navigate(id)
	}
	switch a.Name {
	case "quit":
		m.quiting = true
		if rel := m.releaseArt(); rel != nil {
			return tea.Sequence(rel, tea.Quit)
		}
		return tea.Quit
	case "toggle_album_art":
		m.art.on = !m.art.on
	case "go_back":
		m.goBack()
	case "go_forward":
		m.goForward()
	case "toggle_sidebar", "focus_pane_left", "focus_pane_right", "focus_pane_cycle":
		return m.focusAction(a.Name)
	case "lyrics":
		m.lyrics = !m.lyrics
		if !m.lyrics && m.focus == paneLyrics {
			m.focus = paneMain
		}
	case "toggle_transliteration":
		return m.toggleTransliteration()
	case "toggle_transparency":
		return m.toggleTransparency()
	case "settings":
		m.openSettings()
	case "spotify_import":
		return m.openSpotifyImport()
	case "discovery_mix":
		return m.startDiscovery()
	case "next_track", "previous_track", "play_random", "cycle_repeat", "toggle_shuffle":
		return m.queueAction(a.Name)
	case "play_pause", "volume_up", "volume_down", "mute", "seek_forward", "seek_backward", "seek_start":
		return m.playback(a)
	default:
		if what, ok := notYet[a.Name]; ok {
			return m.toasts.push(Toast{Severity: SevInfo, Text: "Not available yet: " + what + " arrives in a later version"})
		}
	}
	return nil
}

func (m *Model) playback(a keys.Action) tea.Cmd {
	p := m.o.Player
	if p == nil {
		return m.toasts.push(Toast{Severity: SevError, Text: "Playback unavailable: mpv not found. Run `ytm doctor`."})
	}
	var err error
	switch a.Name {
	case "play_pause":
		if m.bar.st.Item.IsZero() {
			if cmd, ok := m.startRestored(); ok {
				return cmd
			}
			return m.toasts.push(Toast{Severity: SevInfo, Text: "Nothing to play yet"})
		}
		err = p.TogglePause()
	case "volume_up":
		err = p.SetVolume(min(m.bar.st.Volume+volumeStep*a.N(), 100))
		m.bar.st.Volume = min(m.bar.st.Volume+volumeStep*a.N(), 100)
	case "volume_down":
		err = p.SetVolume(max(m.bar.st.Volume-volumeStep*a.N(), 0))
		m.bar.st.Volume = max(m.bar.st.Volume-volumeStep*a.N(), 0)
	case "mute":
		err = p.ToggleMute()
	case "seek_forward", "seek_backward":
		d := time.Duration(m.o.Config.Playback.SeekStep*a.N()) * time.Second
		if a.Name == "seek_backward" {
			d = -d
		}
		err = p.Seek(d, player.SeekRelative)
	case "seek_start":
		err = p.Seek(0, player.SeekAbsolute)
	}
	if err != nil {
		m.log.Warn("ui: player command failed", "action", a.Name, "err", err)
		return m.toasts.push(Toast{Severity: SevError, Text: "Playback command failed; see the log"})
	}
	return nil
}

// ipcOK is the acknowledgement reply of the control commands.
var ipcOK = map[string]bool{"ok": true}

// ipcCommand runs one whitelisted control command (spec 06). It does no
// network I/O: account writes and playback run in the returned command, and
// the reply is only an acknowledgement.
func (m *Model) ipcCommand(cmd string, args json.RawMessage) (any, error, tea.Cmd) { //nolint:staticcheck // ST1008: the reply carries the error before the command
	switch cmd {
	case "ping":
		return ipcOK, nil, nil
	case "toggle":
		return ipcOK, nil, m.playback(keys.Action{Name: "play_pause"})
	case "play", "pause":
		if m.bar.st.Item.IsZero() || m.o.Player == nil {
			return nil, ipc.Faultf(ipc.CodeNotPlaying, "nothing is playing"), nil
		}
		err := m.o.Player.Pause()
		if cmd == "play" {
			err = m.o.Player.Play()
		}
		if err != nil {
			m.log.Warn("ui: player command failed", "cmd", cmd, "err", err)
			return nil, ipc.Faultf(ipc.CodeInternal, "%s failed: %v", cmd, err), nil
		}
		return ipcOK, nil, nil
	case "next":
		return ipcOK, nil, m.queueAction("next_track")
	case "prev":
		return ipcOK, nil, m.queueAction("previous_track")
	case "seek":
		var a struct {
			Value string `json:"value"`
		}
		if err := decodeIPCArgs(args, &a); err != nil {
			return nil, err, nil
		}
		d, rel, err := parseSeek(a.Value)
		if err != nil {
			return nil, ipc.Faultf(ipc.CodeBadRequest, "seek: %v", err), nil
		}
		if m.bar.st.Item.IsZero() || m.o.Player == nil {
			return nil, ipc.Faultf(ipc.CodeNotPlaying, "nothing is playing"), nil
		}
		mode, pos := player.SeekAbsolute, d
		if rel {
			mode, pos = player.SeekRelative, max(m.bar.st.Position+d, 0)
		}
		if err := m.o.Player.Seek(d, mode); err != nil {
			m.log.Warn("ui: seek failed", "err", err)
			return nil, ipc.Faultf(ipc.CodeInternal, "seek failed: %v", err), nil
		}
		return map[string]any{"ok": true, "position": secs(pos)}, nil, nil
	case "play_index":
		var a struct {
			Index int `json:"index"`
		}
		if err := decodeIPCArgs(args, &a); err != nil {
			return nil, err, nil
		}
		if _, ok := m.pb.q.JumpTo(a.Index); !ok {
			return nil, ipc.Faultf(ipc.CodeBadRequest, "play_index %d: no such queue position", a.Index), nil
		}
		return ipcOK, nil, m.startCurrent(0)
	case "like", "dislike", "unlike":
		return m.ipcRate(cmd)
	case "now":
		t, ok := m.pb.q.Current()
		if !ok {
			return nil, ipc.Faultf(ipc.CodeNotPlaying, "nothing is playing"), nil
		}
		names := make([]string, 0, len(t.Artists))
		for _, ar := range t.Artists {
			names = append(names, ar.Name)
		}
		album := ""
		if t.Album != nil {
			album = t.Album.Name
		}
		dur := t.Duration
		if m.bar.st.Duration > 0 {
			dur = m.bar.st.Duration
		}
		return map[string]any{
			"video_id": t.VideoID, "title": t.Title, "artists": names, "album": album,
			"duration": secs(dur), "position": secs(m.bar.st.Position),
			"paused": m.bar.st.Paused, "volume": m.bar.st.Volume, "like": t.LikeStatus.String(),
		}, nil, nil
	case "status":
		q := m.pb.q
		return map[string]any{
			"state": m.bar.st.Status.String(), "repeat": q.Repeat().String(),
			"shuffle": q.Shuffle(), "volume": m.bar.st.Volume, "muted": m.bar.st.Muted,
			"queue_length": q.Len(), "position_in_queue": q.CurrentIndex(),
		}, nil, nil
	case "queue":
		return map[string]any{"current": m.pb.q.CurrentIndex(), "items": m.pb.q.Tracks()}, nil, nil
	case "queue_add":
		var a struct {
			IDs []string `json:"ids"`
		}
		if err := decodeIPCArgs(args, &a); err != nil {
			return nil, err, nil
		}
		if len(a.IDs) == 0 {
			return nil, ipc.Faultf(ipc.CodeBadRequest, "queue_add: no video ids"), nil
		}
		ts := make([]ytmusic.Track, 0, len(a.IDs))
		for _, id := range a.IDs {
			ts = append(ts, ytmusic.Track{VideoID: id, Title: id})
		}
		return ipcOK, nil, m.enqueue(EnqueueMsg{Tracks: ts})
	case "queue_clear":
		m.pb.q.Clear()
		return ipcOK, nil, m.queueEdited()
	case "theme_reload":
		if m.o.Themes == nil {
			return nil, ipc.Faultf(ipc.CodeInternal, "theme service unavailable"), nil
		}
		m.o.Themes.Reload()
		return ipcOK, nil, nil
	}
	return nil, ipc.Faultf(ipc.CodeUnknownCommand, "unknown command %q", cmd), nil
}

// ipcRate likes, dislikes or unlikes the current track in a command.
func (m *Model) ipcRate(cmd string) (any, error, tea.Cmd) { //nolint:staticcheck // ST1008: the reply carries the error before the command
	t, ok := m.pb.q.Current()
	if !ok {
		return nil, ipc.Faultf(ipc.CodeNotPlaying, "nothing is playing"), nil
	}
	status, what, done := ytmusic.Like, "like", "Added “"+t.Title+"” to your likes"
	switch cmd {
	case "dislike":
		status, what, done = ytmusic.Dislike, "dislike", "Disliked “"+t.Title+"”"
	case "unlike":
		status, what, done = ytmusic.LikeIndifferent, "unlike", "Removed “"+t.Title+"” from your likes"
	}
	write := edit(m.ctx(), what+" “"+t.Title+"”",
		func(c context.Context, api ytmusic.Client) error { return api.Rate(c, t.VideoID, status) },
		func(m *Model) tea.Cmd { return m.toasts.push(Toast{Severity: SevSuccess, Text: done}) }, nil)
	return ipcOK, nil, write
}

// decodeIPCArgs unmarshals IPC arguments; empty and null mean none.
func decodeIPCArgs(args json.RawMessage, v any) error {
	if len(args) == 0 || string(args) == "null" {
		return nil
	}
	if err := json.Unmarshal(args, v); err != nil {
		return ipc.Faultf(ipc.CodeBadRequest, "args: %v", err)
	}
	return nil
}

// secs is a duration in seconds for JSON replies, never negative.
func secs(d time.Duration) float64 {
	if d < 0 {
		d = 0
	}
	return d.Seconds()
}

// parseSeek reads a seek value: "+10"/"-5" (relative seconds) or an absolute
// "1:30", "1:02:03" or plain seconds (spec 06, `ytm seek`).
func parseSeek(v string) (d time.Duration, relative bool, err error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false, fmt.Errorf("empty seek value")
	}
	if v[0] == '+' || v[0] == '-' {
		n, perr := strconv.ParseFloat(v[1:], 64)
		if perr != nil {
			return 0, false, fmt.Errorf("%q is not a relative offset", v)
		}
		d = time.Duration(n * float64(time.Second))
		if v[0] == '-' {
			d = -d
		}
		return d, true, nil
	}
	if !strings.Contains(v, ":") {
		n, perr := strconv.ParseFloat(v, 64)
		if perr != nil || n < 0 {
			return 0, false, fmt.Errorf("%q is not a position", v)
		}
		return time.Duration(n * float64(time.Second)), false, nil
	}
	parts := strings.Split(v, ":")
	if len(parts) > 3 {
		return 0, false, fmt.Errorf("%q is not a position", v)
	}
	var total float64
	for _, p := range parts {
		n, perr := strconv.ParseFloat(p, 64)
		if perr != nil || n < 0 {
			return 0, false, fmt.Errorf("%q is not a position", v)
		}
		total = total*60 + n
	}
	return time.Duration(total * float64(time.Second)), false, nil
}

func (m *Model) playerEvent(ev player.Event) tea.Cmd {
	switch e := ev.(type) {
	case player.StateChanged:
		m.bar.st = e.State
		return m.maybeReport()
	case player.TrackStarted:
		m.bar.scrubbing = false
		return m.trackStarted(e.Item)
	case player.TrackEnded:
		return m.trackEnded(e)
	case player.EngineCrashed:
		if e.GaveUp {
			return m.toasts.push(Toast{Severity: SevError, Text: "Playback engine keeps crashing. Run `ytm doctor`."})
		}
	case player.Restarted:
		return m.toasts.push(Toast{Severity: SevWarn, Text: "Playback engine restarted"})
	case player.EngineError:
		m.log.Error("ui: mpv failed to start", "err", e.Err)
		return m.toasts.push(Toast{Severity: SevError, Text: "Couldn't start mpv. Run `ytm doctor`."})
	}
	return nil
}

// navEntry is one history step: the page id and the page instance shown
// (Context pages differ per album/playlist/artist; restoring the instance
// restores cursor, scroll, filter and sort).
type navEntry struct {
	id   PageID
	page Page
	tab  PageID
}

// activator is a page that loads data when it is shown.
type activator interface {
	Activate(ctx *Context) tea.Cmd
}

// navigate opens id, recording history.
func (m *Model) navigate(id PageID) tea.Cmd {
	if id == m.current {
		return nil
	}
	m.pushHistory()
	m.current = id
	m.setTab(id)
	return m.activate()
}

// open shows a new page instance (a Context page), recording history.
func (m *Model) open(p Page) tea.Cmd {
	m.pushHistory()
	m.current = p.ID()
	m.pages[p.ID()] = p
	m.setTab(p.ID())
	return m.activate()
}

func (m *Model) pushHistory() {
	m.back = pushBounded(m.back, navEntry{m.current, m.pages[m.current], m.tab})
	m.forward = nil
}

// setTab highlights id's tab; pages without one keep the current tab.
func (m *Model) setTab(id PageID) {
	if t := tabOf(id); t != "" {
		m.tab = t
	}
}

func (m *Model) activate() tea.Cmd {
	if a, ok := m.pages[m.current].(activator); ok {
		return a.Activate(m.ctx())
	}
	return nil
}

func (m *Model) goBack() {
	if len(m.back) == 0 {
		return
	}
	m.forward = pushBounded(m.forward, navEntry{m.current, m.pages[m.current], m.tab})
	e := m.back[len(m.back)-1]
	m.back = m.back[:len(m.back)-1]
	m.current, m.pages[e.id], m.tab = e.id, e.page, e.tab
}

func (m *Model) goForward() {
	if len(m.forward) == 0 {
		return
	}
	m.back = pushBounded(m.back, navEntry{m.current, m.pages[m.current], m.tab})
	e := m.forward[len(m.forward)-1]
	m.forward = m.forward[:len(m.forward)-1]
	m.current, m.pages[e.id], m.tab = e.id, e.page, e.tab
}

func pushBounded(s []navEntry, e navEntry) []navEntry {
	s = append(s, e)
	if len(s) > MaxHistory {
		s = s[len(s)-MaxHistory:]
	}
	return s
}

// titler is a page whose header title depends on its content.
type titler interface{ Title() string }

func (m *Model) pageTitle() string {
	if t, ok := m.pages[m.current].(titler); ok {
		return t.Title()
	}
	return m.current.Title()
}

// pageMsg carries an async result back to the page instance that asked
// for it. Results for pages no longer in the history are dropped.
type pageMsg struct {
	to  Page
	msg tea.Msg
}

// receiver is a page that takes async results.
type receiver interface {
	Receive(msg tea.Msg, ctx *Context) tea.Cmd
}

func (m *Model) deliver(pm pageMsg) tea.Cmd {
	if !m.hasPage(pm.to) {
		return nil
	}
	if r, ok := pm.to.(receiver); ok {
		return r.Receive(pm.msg, m.ctx())
	}
	return nil
}

func (m *Model) hasPage(p Page) bool {
	for _, q := range m.pages {
		if q == p {
			return true
		}
	}
	for _, s := range [][]navEntry{m.back, m.forward} {
		for _, e := range s {
			if e.page == p {
				return true
			}
		}
	}
	return false
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	if m.o.Config.UI.Mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	v.BackgroundColor = m.st.RootBg()
	v.ForegroundColor = m.st.RootFg()
	v.WindowTitle = "ytm-go"
	if t, _ := m.bar.title(); t != "" && !m.bar.st.Item.IsZero() {
		v.WindowTitle = t + " — ytm-go"
	}
	return v
}

func (m *Model) render() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	l := m.layout()
	st := m.st
	m.geom.buttons = m.geom.buttons[:0]
	m.geom.progressW = 0
	var out []string
	if l.tabs {
		out = append(out, m.tabBar())
	}
	if l.rule {
		out = append(out, m.tabRule())
	}

	page := m.pages[m.current]
	info := ""
	if m.o.Config.UI.ShowSelectionInfo {
		info = page.Info()
	}
	var main []string
	if sp, ok := page.(splitter); ok && l.border {
		main = splitPanels(st, sp, l.panelW, l.panelH)
	} else {
		main = panel(st, panelSpec{
			title: m.panelTitle(), counter: countText(page), info: info, focused: !m.sideFocused() && !m.lyricsFocused(),
		}, page.View(l.mainW, l.mainH, st), l.panelW, l.panelH, l.border)
	}
	if pr, ok := page.(progressor); ok {
		if x, y, w := pr.Progress(); w > 0 {
			m.geom.progressX, m.geom.progressY, m.geom.progressW = l.mainX0+x, l.mainY0+y, w
		}
	}
	var side, lyr []string
	in := l.inset()
	if l.sideW > 0 {
		sideInfo := ""
		if m.o.Config.UI.ShowSelectionInfo && m.sideFocused() {
			sideInfo = m.side.info()
		}
		side = panel(st, panelSpec{title: sideTitle, info: sideInfo, focused: m.sideFocused()},
			m.sidebarView(l.sideW-2*in, l.panelH-2*in), l.sideW, l.panelH, l.border)
	}
	if l.lyricsW > 0 {
		lyr = panel(st, panelSpec{title: "lyrics", info: m.lyricsInfo(), focused: m.lyricsFocused()},
			m.lyricsView(l.lyricsW-2*in, l.panelH-2*in), l.lyricsW, l.panelH, l.border)
	}
	rows := make([]string, l.panelH)
	for i := range l.panelH {
		var b strings.Builder
		if side != nil {
			b.WriteString(side[i])
		}
		line := main[i]
		if lyr != nil && l.lyricsOverlay {
			line = overlayRight(line, lyr[i], l.panelW, l.lyricsW)
		}
		b.WriteString(line)
		if lyr != nil && !l.lyricsOverlay {
			b.WriteString(lyr[i])
		}
		rows[i] = b.String()
	}
	if m.settings != nil {
		m.overlaySettings(rows, m.width, st)
	} else if m.popup != nil {
		m.overlayPopup(rows, m.width, st)
	}
	m.toasts.overlay(rows, m.width, st)
	out = append(out, rows...)

	if l.mini {
		out = append(out, m.miniPlayer(len(out)))
	}
	if l.hints {
		out = append(out, m.hintLine())
	}
	return strings.Join(out, "\n")
}

func (m *Model) sidebarView(w, h int) string {
	return m.side.view(w, h, m.st, m.sideFocused(), m.current)
}

// modal reports that a popup (or Settings) owns input.
func (m *Model) modal() bool { return m.settings != nil || m.popup != nil }

// String describes the model for debugging.
func (m *Model) String() string {
	return fmt.Sprintf("ui.Model{page=%s size=%dx%d}", m.current, m.width, m.height)
}
