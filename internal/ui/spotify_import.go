package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Franciss-Prog/go-ytm/internal/integrations/spotify"
	"github.com/Franciss-Prog/go-ytm/internal/style"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// Spotify import popup (spec 05; M11). Single mode imports one URL; Multi
// mode combines several playlists into one. Matches below the auto-accept
// threshold are resolved with a candidate picker; then a private playlist
// is created. Flows follow ytm-player's popups/spotify_import.py.

type siPhase int

const (
	siInput siPhase = iota
	siMultiURLs
	siFetch
	siMatch
	siDisambig
	siSummary
	siCreate
	siDone
)

type siMode int

const (
	siSingle siMode = iota
	siMulti
)

type siFetchedMsg struct {
	index int
	pl    spotify.Playlist
	err   error
}

type siMatchedMsg struct{ result spotify.Result }

type siCreatedMsg struct {
	id  string
	err error
}

type spotifyImport struct {
	phase siPhase
	mode  siMode
	input []rune
	err   string

	urls    []string
	fetchAt int
	pls     []spotify.Playlist
	tracks  []spotify.Track
	results []spotify.Result

	// Disambiguation: ambiguous result indexes still to resolve.
	queue []int
	cand  int

	name      []rune
	createdID string
}

func newSpotifyImport() *spotifyImport { return &spotifyImport{} }

func (p *spotifyImport) Key(msg tea.KeyPressMsg, ctx *Context) (popup, tea.Cmd) {
	k := msg.Key()
	if k.Code == tea.KeyEscape {
		return nil, nil
	}
	switch p.phase {
	case siInput:
		return p.inputKey(msg, ctx)
	case siMultiURLs:
		return p.multiURLKey(msg, ctx)
	case siDisambig:
		return p.pickKey(msg)
	case siSummary:
		return p.summaryKey(msg, ctx)
	case siDone:
		if k.Code == tea.KeyEnter || msg.String() == "q" {
			return nil, msgCmd(Toast{Severity: SevSuccess, Text: "Spotify import complete"})
		}
	case siFetch, siMatch, siCreate:
		// Requests run in commands; esc cancels the popup.
	}
	return p, nil
}

func (p *spotifyImport) inputKey(msg tea.KeyPressMsg, ctx *Context) (popup, tea.Cmd) {
	k := msg.Key()
	switch k.Code {
	case tea.KeyTab:
		if p.mode == siSingle {
			p.mode = siMulti
		} else {
			p.mode = siSingle
		}
		p.input, p.err = nil, ""
		return p, nil
	case tea.KeyEnter:
		text := strings.TrimSpace(string(p.input))
		if p.mode == siMulti {
			if text == "" {
				p.err = "Enter a combined playlist name."
				return p, nil
			}
			p.name = []rune(text)
			p.input, p.err = nil, ""
			p.phase = siMultiURLs
			return p, nil
		}
		if _, _, err := spotify.ParseURL(text); err != nil {
			p.err = "Invalid Spotify URL: expected a playlist or album link."
			return p, nil
		}
		p.urls = []string{text}
		return p.startFetch(ctx)
	}
	p.typeRune(k)
	return p, nil
}

func (p *spotifyImport) multiURLKey(msg tea.KeyPressMsg, ctx *Context) (popup, tea.Cmd) {
	k := msg.Key()
	if k.Code == tea.KeyEnter {
		urls := strings.Fields(string(p.input))
		if len(urls) < 2 {
			p.err = "Enter at least 2 Spotify URLs separated by spaces."
			return p, nil
		}
		for _, u := range urls {
			if _, _, err := spotify.ParseURL(u); err != nil {
				p.err = "Invalid Spotify URL: " + u
				return p, nil
			}
		}
		p.urls, p.err = urls, ""
		return p.startFetch(ctx)
	}
	p.typeRune(k)
	return p, nil
}

func (p *spotifyImport) typeRune(k tea.Key) {
	switch {
	case k.Code == tea.KeyBackspace:
		if len(p.input) > 0 {
			p.input = p.input[:len(p.input)-1]
		}
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'u':
		p.input = nil
	case k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0:
		p.input = append(p.input, []rune(k.Text)...)
	}
	p.err = ""
}

func (p *spotifyImport) startFetch(ctx *Context) (popup, tea.Cmd) {
	if ctx.Spotify == nil {
		p.err = "Spotify import is unavailable."
		return p, nil
	}
	if !ctx.SignedIn {
		p.err = "Sign in to YouTube Music first (run `ytm setup`)."
		return p, nil
	}
	p.phase = siFetch
	p.pls, p.tracks, p.results = nil, nil, nil
	p.fetchAt, p.err = 0, ""
	cmd := p.fetchNext(ctx)
	return p, cmd
}

func (p *spotifyImport) fetchNext(ctx *Context) tea.Cmd {
	f, root := ctx.Spotify, ctx.Root
	i, u := p.fetchAt, p.urls[p.fetchAt]
	return func() tea.Msg {
		pl, err := f.Extract(root, u)
		return popupMsg{to: p, msg: siFetchedMsg{index: i, pl: pl, err: err}}
	}
}

func (p *spotifyImport) startMatch(ctx *Context) (popup, tea.Cmd) {
	for _, pl := range p.pls {
		p.tracks = append(p.tracks, pl.Tracks...)
	}
	if len(p.tracks) == 0 {
		p.phase, p.err = siInput, "No tracks found in the playlist."
		return p, nil
	}
	p.phase, p.results = siMatch, nil
	cmd := p.matchNext(ctx)
	return p, cmd
}

func (p *spotifyImport) matchNext(ctx *Context) tea.Cmd {
	i := len(p.results)
	if i >= len(p.tracks) {
		return nil
	}
	api, root, tr := ctx.API, ctx.Root, p.tracks[i]
	return func() tea.Msg {
		return popupMsg{to: p, msg: siMatchedMsg{result: spotify.Match(root, api, tr)}}
	}
}

func (p *spotifyImport) pickKey(msg tea.KeyPressMsg) (popup, tea.Cmd) {
	if len(p.queue) == 0 {
		return p, nil
	}
	r := &p.results[p.queue[0]]
	choices := len(r.Candidates) + 1
	switch msg.String() {
	case "up", "k":
		p.cand = (p.cand + choices - 1) % choices
	case "down", "j", "tab":
		p.cand = (p.cand + 1) % choices
	case "s", "S":
		p.queue = p.queue[1:]
		p.nextAmbiguous()
	case "enter":
		if p.cand < len(r.Candidates) {
			sel := r.Candidates[p.cand]
			r.Selected = &sel
			r.Type = spotify.MatchExact
		}
		p.queue = p.queue[1:]
		p.nextAmbiguous()
	}
	return p, nil
}

func (p *spotifyImport) nextAmbiguous() {
	p.cand = 0
	if len(p.queue) > 0 {
		return
	}
	p.phase = siSummary
	p.name = []rune(p.defaultName())
}

func (p *spotifyImport) defaultName() string {
	if p.mode == siMulti || len(p.pls) == 0 || p.pls[0].Name == "" {
		if len(p.pls) == 1 && p.mode == siSingle && p.pls[0].Name != "" {
			return p.pls[0].Name
		}
		return "Imported Playlist"
	}
	return p.pls[0].Name
}

func (p *spotifyImport) sourceLabel() string {
	if len(p.pls) == 0 {
		return "Unknown"
	}
	if len(p.pls) == 1 {
		return p.pls[0].Name
	}
	names := make([]string, len(p.pls))
	for i, pl := range p.pls {
		names[i] = pl.Name
	}
	return strings.Join(names, ", ")
}

func (p *spotifyImport) summaryKey(msg tea.KeyPressMsg, ctx *Context) (popup, tea.Cmd) {
	k := msg.Key()
	switch {
	case k.Code == tea.KeyEnter:
		name := strings.TrimSpace(string(p.name))
		if name == "" || strings.ContainsAny(name, "<>") {
			p.err = "Enter a playlist name without < or >."
			return p, nil
		}
		return p.startCreate(ctx, name)
	case k.Code == tea.KeyBackspace:
		if len(p.name) > 0 {
			p.name = p.name[:len(p.name)-1]
		}
	case k.Mod&tea.ModCtrl != 0 && k.Code == 'u':
		p.name = nil
	case k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0:
		p.name = append(p.name, []rune(k.Text)...)
	}
	p.err = ""
	return p, nil
}

func (p *spotifyImport) startCreate(ctx *Context, name string) (popup, tea.Cmd) {
	ids := spotify.VideoIDs(p.results)
	if len(ids) == 0 {
		p.err = "No tracks to add."
		return p, nil
	}
	p.phase = siCreate
	p.input = []rune(name)
	p.err = ""
	api, root, src := ctx.API, ctx.Root, p.sourceLabel()
	return p, func() tea.Msg {
		id, err := spotify.CreatePlaylist(root, api, name, src, ids)
		return popupMsg{to: p, msg: siCreatedMsg{id: id, err: err}}
	}
}

// Receive implements popupReceiver.
func (p *spotifyImport) Receive(msg tea.Msg, ctx *Context) (popup, tea.Cmd) {
	switch msg := msg.(type) {
	case siFetchedMsg:
		if msg.err != nil {
			p.phase, p.err = siInput, "Couldn't fetch the playlist: "+msg.err.Error()
			return p, nil
		}
		p.pls = append(p.pls, msg.pl)
		p.fetchAt++
		if p.fetchAt < len(p.urls) {
			cmd := p.fetchNext(ctx)
			return p, cmd
		}
		return p.startMatch(ctx)
	case siMatchedMsg:
		p.results = append(p.results, msg.result)
		if len(p.results) < len(p.tracks) {
			cmd := p.matchNext(ctx)
			return p, cmd
		}
		for i, r := range p.results {
			if r.Type == spotify.MatchMultiple {
				p.queue = append(p.queue, i)
			}
		}
		if len(p.queue) > 0 {
			p.phase, p.cand = siDisambig, 0
			return p, nil
		}
		p.phase = siSummary
		p.name = []rune(p.defaultName())
		return p, nil
	case siCreatedMsg:
		if msg.err != nil {
			p.phase = siSummary
			p.err = "Couldn't create the playlist: " + editErrorText(msg.err)
			return p, nil
		}
		p.createdID = msg.id
		p.phase = siDone
		return p, nil
	}
	return p, nil
}

func (p *spotifyImport) View(w, h int, st *style.UI) (string, []string) {
	var body []string
	clip := func(s string) string { return ansi.Truncate(s, w, "…") }
	switch p.phase {
	case siInput:
		tabs := []string{"Single", "Multi"}
		line := ""
		for i, t := range tabs {
			if siMode(i) == p.mode {
				line += st.Section.Render(t)
			} else {
				line += st.Muted.Render(t)
			}
			if i == 0 {
				line += st.Muted.Render("  |  ")
			}
		}
		body = append(body, line, "")
		if p.mode == siSingle {
			body = append(body, st.Text.Render("Paste a Spotify playlist or album URL"))
		} else {
			body = append(body, st.Text.Render("Combined playlist name"))
		}
		body = append(body, st.Accent.Render("> ")+st.Text.Render(clip(string(p.input)+"█")))
		body = append(body, "", st.Muted.Render("tab switch mode · enter continue · esc close"))
	case siMultiURLs:
		body = append(body, st.Text.Render("Paste 2+ Spotify URLs separated by spaces"))
		body = append(body, st.Accent.Render("> ")+st.Text.Render(clip(string(p.input)+"█")))
		body = append(body, "", st.Muted.Render("enter fetch · esc close"))
	case siFetch:
		body = append(body, st.Text.Render("Fetching Spotify playlist…"))
		body = append(body, st.Muted.Render(clip(p.urls[p.fetchAt])))
	case siMatch:
		body = append(body, st.Text.Render(clip("Matching on YouTube Music…")))
		body = append(body, siProgress(len(p.results), len(p.tracks), w, st))
		body = append(body, "", st.Muted.Render("esc cancel"))
	case siDisambig:
		if len(p.queue) == 0 {
			break
		}
		tr := p.results[p.queue[0]].Track
		body = append(body, st.Section.Render(clip("“"+tr.Title+"” by "+tr.Artist)))
		for i, c := range p.results[p.queue[0]].Candidates {
			line := " " + strconv.Itoa(i+1) + ". " + c.Title + " — " + ytArtistsText(c)
			if i == p.cand {
				body = append(body, st.SelectedGutter+st.Selected.Render(clip(line)))
			} else {
				body = append(body, st.Text.Render(clip(line)))
			}
		}
		skip := " " + strconv.Itoa(len(p.results[p.queue[0]].Candidates)+1) + ". Skip this track"
		if p.cand == len(p.results[p.queue[0]].Candidates) {
			body = append(body, st.SelectedGutter+st.Selected.Render(clip(skip)))
		} else {
			body = append(body, st.Muted.Render(clip(skip)))
		}
		body = append(body, "", st.Muted.Render("j/k move · enter select · s skip · esc close"))
	case siSummary:
		matched, needs, missing := 0, 0, 0
		for _, r := range p.results {
			switch {
			case r.Selected != nil:
				matched++
			case r.Type == spotify.MatchMultiple:
				needs++
			default:
				missing++
			}
		}
		body = append(body, st.Text.Render(clip(strconv.Itoa(matched)+" matched · "+strconv.Itoa(needs)+" skipped · "+strconv.Itoa(missing)+" not found")))
		body = append(body, "", st.Text.Render("Playlist name"))
		body = append(body, st.Accent.Render("> ")+st.Text.Render(clip(string(p.name)+"█")))
		body = append(body, "", st.Muted.Render("enter create · esc close"))
	case siCreate:
		body = append(body, st.Text.Render(clip("Creating playlist “"+string(p.input)+"”…")))
	case siDone:
		body = append(body, st.SuccessText.Render(clip("Created playlist with "+strconv.Itoa(len(spotify.VideoIDs(p.results)))+" tracks")))
		body = append(body, "", st.Muted.Render("enter close"))
	}
	if p.err != "" {
		body = append(body, "", st.ErrorText.Render(clip(p.err)))
	}
	if len(body) > h {
		body = body[:h]
	}
	return "Spotify import", body
}

func siProgress(done, total, w int, st *style.UI) string {
	const barW = 24
	if total <= 0 {
		return ""
	}
	fill := done * barW / total
	if fill > barW {
		fill = barW
	}
	bar := "[" + strings.Repeat("█", fill) + strings.Repeat("·", barW-fill) + "]"
	return st.Accent.Render(bar) + st.Muted.Render(" "+strconv.Itoa(done)+"/"+strconv.Itoa(total))
}

func ytArtistsText(t ytmusic.Track) string {
	names := make([]string, 0, len(t.Artists))
	for _, a := range t.Artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	return strings.Join(names, ", ")
}

// openSpotifyImport opens the popup (action spotify_import).
func (m *Model) openSpotifyImport() tea.Cmd {
	return msgCmd(openPopupMsg{newSpotifyImport()})
}
