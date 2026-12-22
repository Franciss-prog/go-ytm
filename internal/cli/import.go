package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/spotify"
	"github.com/Franciss-Prog/go-ytm/internal/style"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// importAPI is the YouTube Music surface the import flow uses.
type importAPI interface {
	spotify.Searcher
	spotify.Creator
}

// SpotifyExtractorFactory builds the Spotify track fetcher; tests replace it.
var SpotifyExtractorFactory = func(o spotify.Options) spotify.Fetcher { return spotify.NewExtractor(o) }

// importOpts are the flags of `ytm import`.
type importOpts struct {
	name  string
	multi bool
	yes   bool
	json  bool
}

// importReport is the --json shape of `ytm import` (spec 06: "report JSON").
type importReport struct {
	URLs     []string       `json:"urls"`
	Sources  []string       `json:"sources"`
	Playlist *importCreated `json:"playlist,omitempty"`
	Tracks   []importTrack  `json:"tracks"`
	Matched  int            `json:"matched"`
	Skipped  int            `json:"skipped"`
	// NeedsInput counts ambiguous matches left unselected (skipped).
	NeedsInput int `json:"needs_input"`
}

type importCreated struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type importTrack struct {
	Title    string            `json:"title"`
	Artist   string            `json:"artist"`
	Match    spotify.MatchType `json:"match"`
	Score    int               `json:"score"`
	VideoID  string            `json:"video_id,omitempty"`
	YTTitle  string            `json:"yt_title,omitempty"`
	YTArtist string            `json:"yt_artist,omitempty"`
}

func newImportCmd(a *App) *cobra.Command {
	var o importOpts
	cmd := &cobra.Command{
		Use:   "import URL [URL...]",
		Short: "Import a Spotify playlist or album into YouTube Music",
		Long: "Fetches a public Spotify playlist or album (Web API with credentials from\n" +
			"spotify.json in the config directory, else the embed page), searches YouTube\n" +
			"Music for each track (title 60% + artist 40%; 85% auto-accepts) and creates a\n" +
			"private playlist. Interactive runs show progress and a picker for uncertain\n" +
			"matches; --yes skips the picker, --json prints a report.",
		Example: "ytm import https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M\n" +
			"ytm import --multi --name \"Combined\" URL1 URL2\n" +
			"ytm import --yes --json URL",
		Args: usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runImport(cmd.Context(), args, o)
		},
	}
	fs := cmd.Flags()
	fs.StringVar(&o.name, "name", "", "playlist name (default: the source playlist's name)")
	fs.BoolVar(&o.multi, "multi", false, "combine several Spotify URLs into one playlist")
	fs.BoolVarP(&o.yes, "yes", "y", false, "accept automatic matches, skip uncertain ones")
	addJSONFlag(fs, &o.json)
	return cmd
}

func (a *App) spotifyFetcher() spotify.Fetcher {
	return SpotifyExtractorFactory(spotify.Options{
		HTTP: a.httpClient(), ConfigDir: a.Paths.Config, Log: a.Log,
	})
}

func (a *App) runImport(ctx context.Context, urls []string, o importOpts) error {
	if !o.multi && len(urls) > 1 {
		return &ExitError{Code: ExitUsage, Err: errors.New("pass --multi to combine several Spotify URLs")}
	}
	for _, u := range urls {
		if _, _, err := spotify.ParseURL(u); err != nil {
			return &ExitError{Code: ExitUsage, Err: fmt.Errorf("invalid Spotify URL %q: expected a playlist or album link", u)}
		}
	}
	api, signedIn, err := a.signedInClient()
	if err != nil {
		return &ExitError{Code: ExitFailure, Err: err}
	}
	if !signedIn {
		return &ExitError{Code: ExitUnauth, Err: errors.New("not signed in to YouTube Music; run `ytm setup`")}
	}
	fetcher := a.spotifyFetcher()
	tty := a.IO.IsTTY != nil && a.IO.IsTTY(a.IO.Out) && a.IO.InTTY != nil && a.IO.InTTY()
	if tty && !o.json {
		return a.runImportTUI(ctx, urls, o, fetcher, api)
	}
	return a.runImportPlain(ctx, urls, o, fetcher, api)
}

// extractAll fetches every URL in order.
func extractAll(ctx context.Context, f spotify.Fetcher, urls []string) ([]spotify.Playlist, error) {
	out := make([]spotify.Playlist, 0, len(urls))
	for _, u := range urls {
		pl, err := f.Extract(ctx, u)
		if err != nil {
			return nil, err
		}
		out = append(out, pl)
	}
	return out, nil
}

func flattenTracks(pls []spotify.Playlist) []spotify.Track {
	var out []spotify.Track
	for _, pl := range pls {
		out = append(out, pl.Tracks...)
	}
	return out
}

func defaultName(pls []spotify.Playlist, multi bool) string {
	if multi || len(pls) == 0 || pls[0].Name == "" {
		if len(pls) == 1 && !multi && pls[0].Name != "" {
			return pls[0].Name
		}
		return "Imported Playlist"
	}
	return pls[0].Name
}

func importSourceLabel(pls []spotify.Playlist) string {
	if len(pls) == 0 {
		return "Unknown"
	}
	if len(pls) == 1 {
		return pls[0].Name
	}
	names := make([]string, len(pls))
	for i, pl := range pls {
		names[i] = pl.Name
	}
	return strings.Join(names, ", ")
}

func buildReport(urls []string, pls []spotify.Playlist, results []spotify.Result, created *importCreated) importReport {
	rep := importReport{URLs: urls, Playlist: created}
	for _, pl := range pls {
		rep.Sources = append(rep.Sources, pl.Name)
	}
	matched, needs := 0, 0
	for _, r := range results {
		t := importTrack{Title: r.Track.Title, Artist: r.Track.Artist, Match: r.Type, Score: r.Score}
		switch {
		case r.Selected != nil:
			matched++
			t.VideoID = r.Selected.VideoID
			t.YTTitle = r.Selected.Title
			if len(r.Selected.Artists) > 0 {
				names := make([]string, 0, len(r.Selected.Artists))
				for _, ar := range r.Selected.Artists {
					names = append(names, ar.Name)
				}
				t.YTArtist = strings.Join(names, ", ")
			}
		case r.Type == spotify.MatchMultiple:
			needs++
		}
		rep.Tracks = append(rep.Tracks, t)
	}
	rep.Matched = matched
	rep.NeedsInput = needs
	rep.Skipped = len(results) - matched
	return rep
}

// runImportPlain is the non-interactive flow (pipes and --json): uncertain
// and missing tracks are skipped.
func (a *App) runImportPlain(ctx context.Context, urls []string, o importOpts, fetcher spotify.Fetcher, api importAPI) error {
	pls, err := extractAll(ctx, fetcher, urls)
	if err != nil {
		return importExtractError(ctx, err)
	}
	if len(flattenTracks(pls)) == 0 {
		return &ExitError{Code: ExitFailure, Err: errors.New("no tracks found in the Spotify playlist")}
	}
	results := spotify.MatchAll(ctx, api, flattenTracks(pls), nil)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	name := o.name
	if name == "" {
		name = defaultName(pls, o.multi)
	}
	ids := spotify.VideoIDs(results)
	var created *importCreated
	if len(ids) > 0 {
		id, err := spotify.CreatePlaylist(ctx, api, name, importSourceLabel(pls), ids)
		if err != nil {
			return a.apiError(ctx, "create playlist", err)
		}
		created = &importCreated{ID: id, Name: name}
	}
	rep := buildReport(urls, pls, results, created)
	if o.json {
		return a.PrintJSON(rep)
	}
	m := a.Mode(false)
	return a.Print(m, renderImportReport(a.Renderer(m), rep))
}

func importExtractError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, spotify.ErrInvalidURL) {
		return &ExitError{Code: ExitUsage, Err: errors.New("invalid Spotify URL: expected a playlist or album link")}
	}
	return &ExitError{Code: ExitFailure, Err: fmt.Errorf("could not fetch the Spotify playlist: %w", err)}
}

func renderImportReport(r *style.Renderer, rep importReport) string {
	var b strings.Builder
	b.WriteString(r.Heading("Spotify import", style.Plural(len(rep.Tracks), "track")))
	for _, t := range rep.Tracks {
		status := style.StatusInfo
		mark := "·"
		switch {
		case t.VideoID != "":
			status, mark = style.StatusOK, "✓"
		case t.Match == spotify.MatchMultiple:
			status, mark = style.StatusWarn, "?"
		case t.Match == spotify.MatchNone:
			status, mark = style.StatusWarn, "✗"
		}
		b.WriteString(r.Message(status, fmt.Sprintf("%s %s — %s", mark, t.Title, t.Artist)))
	}
	if rep.Playlist != nil {
		b.WriteString(r.Message(style.StatusOK, fmt.Sprintf("Created “%s” with %d tracks (%d skipped)",
			rep.Playlist.Name, rep.Matched, rep.Skipped)))
	} else {
		b.WriteString(r.Message(style.StatusWarn, "No tracks to add. Import cancelled."))
	}
	return b.String()
}

// --- interactive Bubble Tea flow -------------------------------------

type importPhase int

const (
	phaseExtract importPhase = iota
	phaseMatch
	phasePick
	phaseName
	phaseCreate
	phaseDone
	phaseError
)

type (
	importFetchedMsg  struct{ playlists []spotify.Playlist }
	importProgressMsg struct {
		done, total int
	}
	importMatchedMsg struct{ results []spotify.Result }
	importEventErr   struct{ err error }
	importCreatedMsg struct {
		id  string
		err error
	}
)

// importModel is the CLI progress + disambiguation picker.
type importModel struct {
	ctx      context.Context
	urls     []string
	multi    bool
	yes      bool
	name     string
	fetcher  spotify.Fetcher
	api      importAPI
	renderer *style.Renderer
	events   chan tea.Msg

	phase   importPhase
	done    int
	total   int
	pls     []spotify.Playlist
	results []spotify.Result

	queue      []int // ambiguous result indexes left to resolve
	candCursor int
	nameInput  []rune

	created   *importCreated
	err       error
	createErr bool
}

func newImportModel(ctx context.Context, urls []string, o importOpts, fetcher spotify.Fetcher, api importAPI, r *style.Renderer) *importModel {
	m := &importModel{
		ctx: ctx, urls: urls, multi: o.multi, yes: o.yes, name: o.name,
		fetcher: fetcher, api: api, renderer: r, events: make(chan tea.Msg, 1),
		phase: phaseExtract,
	}
	return m
}

func (m *importModel) Init() tea.Cmd {
	go m.run()
	return m.wait()
}

func (m *importModel) send(msg tea.Msg) bool {
	select {
	case m.events <- msg:
		return true
	case <-m.ctx.Done():
		return false
	}
}

func (m *importModel) wait() tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-m.events
		if !ok {
			return nil
		}
		return msg
	}
}

// run fetches and matches off the Update loop. It sends one result per
// stage; the model owns all state.
func (m *importModel) run() {
	defer close(m.events)
	pls := make([]spotify.Playlist, 0, len(m.urls))
	for _, u := range m.urls {
		pl, err := m.fetcher.Extract(m.ctx, u)
		if err != nil {
			m.send(importEventErr{err: err})
			return
		}
		pls = append(pls, pl)
	}
	if !m.send(importFetchedMsg{playlists: pls}) {
		return
	}
	tracks := flattenTracks(pls)
	if len(tracks) == 0 {
		m.send(importEventErr{err: errors.New("no tracks found in the Spotify playlist")})
		return
	}
	results := spotify.MatchAll(m.ctx, m.api, tracks, func(done, total int) {
		m.send(importProgressMsg{done: done, total: total})
	})
	if m.ctx.Err() != nil {
		return
	}
	m.send(importMatchedMsg{results: results})
}

func (m *importModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case importEventErr:
		m.phase, m.err = phaseError, msg.err
		return m, nil
	case importFetchedMsg:
		m.pls = msg.playlists
		m.phase = phaseMatch
		cmd := m.wait()
		return m, cmd
	case importProgressMsg:
		m.done, m.total = msg.done, msg.total
		cmd := m.wait()
		return m, cmd
	case importMatchedMsg:
		m.results = msg.results
		cmd := m.afterMatch()
		return m, cmd
	case importCreatedMsg:
		if msg.err != nil {
			m.phase, m.err, m.createErr = phaseError, msg.err, true
			return m, nil
		}
		m.created = &importCreated{ID: msg.id, Name: m.name}
		m.phase = phaseDone
		return m, nil
	case tea.KeyPressMsg:
		cmd := m.key(msg)
		return m, cmd
	}
	return m, nil
}

// afterMatch moves on to the picker, name input or creation.
func (m *importModel) afterMatch() tea.Cmd {
	if m.yes {
		return m.startCreate()
	}
	m.queue = m.queue[:0]
	for i, r := range m.results {
		if r.Type == spotify.MatchMultiple {
			m.queue = append(m.queue, i)
		}
	}
	if len(m.queue) > 0 {
		m.phase = phasePick
		m.candCursor = 0
		return nil
	}
	if m.name != "" {
		return m.startCreate()
	}
	m.startName()
	return nil
}

func (m *importModel) startName() {
	m.phase = phaseName
	m.nameInput = []rune(defaultName(m.pls, m.multi))
}

func (m *importModel) startCreate() tea.Cmd {
	if m.name == "" {
		m.name = defaultName(m.pls, m.multi)
	}
	m.phase = phaseCreate
	ids := spotify.VideoIDs(m.results)
	if len(ids) == 0 {
		m.phase = phaseError
		m.err = errors.New("no tracks to add")
		return nil
	}
	name, source := m.name, importSourceLabel(m.pls)
	api := m.api
	ctx := m.ctx
	return func() tea.Msg {
		id, err := spotify.CreatePlaylist(ctx, api, name, source, ids)
		return importCreatedMsg{id: id, err: err}
	}
}

func (m *importModel) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.Key()
	switch m.phase {
	case phasePick:
		return m.pickKey(msg)
	case phaseName:
		return m.nameKey(msg)
	case phaseDone, phaseError:
		if k.Code == tea.KeyEscape || k.Code == tea.KeyEnter || msg.String() == "q" {
			return tea.Quit
		}
	case phaseExtract, phaseMatch, phaseCreate:
		if k.Code == tea.KeyEscape || k.Mod&tea.ModCtrl != 0 && k.Code == 'c' {
			m.err = context.Canceled
			return tea.Quit
		}
	}
	return nil
}

func (m *importModel) pickKey(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.Key()
	idx := m.queue[0]
	r := &m.results[idx]
	choices := len(r.Candidates) + 1 // + skip
	switch msg.String() {
	case "up", "k":
		m.candCursor = (m.candCursor + choices - 1) % choices
	case "down", "j", "tab":
		m.candCursor = (m.candCursor + 1) % choices
	case "s", "S":
		m.queue = m.queue[1:]
		return m.advancePicker()
	case "enter":
		if m.candCursor < len(r.Candidates) {
			sel := r.Candidates[m.candCursor]
			r.Selected = &sel
			r.Type = spotify.MatchExact
		}
		m.queue = m.queue[1:]
		return m.advancePicker()
	}
	if k.Code == tea.KeyEscape {
		return tea.Quit
	}
	return nil
}

func (m *importModel) advancePicker() tea.Cmd {
	m.candCursor = 0
	if len(m.queue) > 0 {
		return nil
	}
	if m.name != "" {
		return m.startCreate()
	}
	m.startName()
	return nil
}

func (m *importModel) nameKey(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.Key()
	switch {
	case k.Code == tea.KeyEscape:
		return tea.Quit
	case k.Code == tea.KeyEnter:
		name := strings.TrimSpace(string(m.nameInput))
		if name == "" || strings.ContainsAny(name, "<>") {
			return nil
		}
		m.name = name
		return m.startCreate()
	case k.Code == tea.KeyBackspace:
		if len(m.nameInput) > 0 {
			m.nameInput = m.nameInput[:len(m.nameInput)-1]
		}
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'u':
		m.nameInput = nil
	case k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0:
		m.nameInput = append(m.nameInput, []rune(k.Text)...)
	}
	return nil
}

func (m *importModel) View() tea.View {
	var lines []string
	r := m.renderer
	bar := progressBar(m.done, m.total)
	switch m.phase {
	case phaseExtract:
		lines = append(lines, r.Message(style.StatusInfo, "Fetching Spotify playlist…"))
	case phaseMatch:
		lines = append(lines, r.Message(style.StatusInfo, fmt.Sprintf("Matching on YouTube Music… (%d/%d)", m.done, m.total)))
		lines = append(lines, " "+bar)
	case phasePick:
		idx := m.queue[0]
		tr := m.results[idx].Track
		lines = append(lines, r.Heading("Choose a match", fmt.Sprintf("%d left", len(m.queue))))
		lines = append(lines, r.Message(style.StatusInfo, fmt.Sprintf("“%s” by %s", tr.Title, tr.Artist)))
		for i, c := range m.results[idx].Candidates {
			label := fmt.Sprintf("%d. %s — %s", i+1, c.Title, ytArtists(c))
			if i == m.candCursor {
				label = "› " + label
			} else {
				label = "  " + label
			}
			lines = append(lines, label)
		}
		skip := fmt.Sprintf("%d. Skip this track", len(m.results[idx].Candidates)+1)
		if m.candCursor == len(m.results[idx].Candidates) {
			skip = "› " + skip
		} else {
			skip = "  " + skip
		}
		lines = append(lines, skip)
		lines = append(lines, r.Hint("j/k move · enter select · s skip · esc cancel", ""))
	case phaseName:
		lines = append(lines, r.Heading("Playlist name", ""))
		lines = append(lines, " "+string(m.nameInput)+"█")
		lines = append(lines, r.Hint("enter create · esc cancel", ""))
	case phaseCreate:
		lines = append(lines, r.Message(style.StatusInfo, fmt.Sprintf("Creating playlist “%s”…", m.name)))
	case phaseDone:
		lines = append(lines, r.Message(style.StatusOK, fmt.Sprintf("Created “%s” with %d tracks (%d skipped)",
			m.created.Name, len(spotify.VideoIDs(m.results)), len(m.results)-len(spotify.VideoIDs(m.results)))))
		lines = append(lines, r.Hint("enter close", ""))
	case phaseError:
		lines = append(lines, r.Message(style.StatusWarn, "Import failed: "+m.err.Error()))
		lines = append(lines, r.Hint("enter close", ""))
	}
	return tea.NewView(strings.Join(lines, "\n"))
}

func ytArtists(t ytmusic.Track) string {
	names := make([]string, 0, len(t.Artists))
	for _, a := range t.Artists {
		names = append(names, a.Name)
	}
	return strings.Join(names, ", ")
}

func progressBar(done, total int) string {
	const width = 24
	if total <= 0 {
		return "[" + strings.Repeat(" ", width) + "]"
	}
	fill := done * width / total
	if fill > width {
		fill = width
	}
	return "[" + strings.Repeat("#", fill) + strings.Repeat("-", width-fill) + "]"
}

func (a *App) runImportTUI(ctx context.Context, urls []string, o importOpts, fetcher spotify.Fetcher, api importAPI) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := a.Renderer(a.Mode(false))
	m := newImportModel(ctx, urls, o, fetcher, api, r)
	opts := []tea.ProgramOption{tea.WithContext(ctx)}
	if a.IO.In != nil {
		opts = append(opts, tea.WithInput(a.IO.In))
	}
	if a.IO.Out != nil {
		opts = append(opts, tea.WithOutput(a.IO.Out))
	}
	_, err := tea.NewProgram(m, opts...).Run()
	if m.err != nil {
		if errors.Is(m.err, context.Canceled) {
			return m.err
		}
		if m.createErr {
			return a.apiError(ctx, "create playlist", m.err)
		}
		return importExtractError(ctx, m.err)
	}
	if err != nil {
		if errors.Is(err, tea.ErrProgramKilled) {
			return ctx.Err()
		}
		return &ExitError{Code: ExitFailure, Err: err}
	}
	if m.phase == phaseDone {
		_, _ = io.WriteString(a.IO.Out, "\n")
	}
	return nil
}
