package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Franciss-Prog/go-ytm/internal/ipc"
	"github.com/Franciss-Prog/go-ytm/internal/style"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// controlCommands are the IPC-backed playback commands (spec 06). Each one
// asks the running player to act and confirms only that it accepted the
// command (playback and account writes finish in the background).
func controlCommands(a *App) []*cobra.Command {
	return []*cobra.Command{
		controlCmd(a, "play", "Resume playback", "play", "Playing"),
		controlCmd(a, "pause", "Pause playback", "pause", "Paused"),
		controlCmd(a, "toggle", "Toggle play/pause (for window-manager bindings)", "toggle", "Toggled playback"),
		controlCmd(a, "next", "Skip to the next track", "next", "Next track"),
		controlCmd(a, "prev", "Go back to the previous track", "prev", "Previous track"),
		controlCmd(a, "like", "Like the current track", "like", "Liked"),
		controlCmd(a, "dislike", "Dislike the current track", "dislike", "Disliked"),
		controlCmd(a, "unlike", "Clear the rating of the current track", "unlike", "Unliked"),
		newSeekCmd(a),
		newPlayIndexCmd(a),
		newNowCmd(a),
		newStatusCmd(a),
		newQueueCmd(a),
	}
}

// ipcCall sends one command to the running TUI and returns its reply data.
// Exit code 4 means no player answered (spec 06).
func (a *App) ipcCall(ctx context.Context, cmd string, args any) (json.RawMessage, error) {
	c, err := ipc.Dial(ctx, a.Paths.IPCSocket(a.platformEnv()))
	if err != nil {
		if errors.Is(err, ipc.ErrNotRunning) {
			return nil, &ExitError{Code: ExitNotRunning, Err: errors.New("ytm-go is not running (start it with `ytm`)")}
		}
		return nil, &ExitError{Code: ExitFailure, Err: err}
	}
	defer func() { _ = c.Close() }()
	raw, err := c.Call(ctx, cmd, args)
	if err != nil {
		var f *ipc.Fault
		if errors.As(err, &f) {
			return nil, &ExitError{Code: ExitFailure, Err: errors.New(f.Message)}
		}
		return nil, &ExitError{Code: ExitFailure, Err: err}
	}
	return raw, nil
}

// printAck confirms an accepted command: the reply JSON with --json, a
// one-line status message otherwise.
func (a *App) printAck(raw json.RawMessage, text string, asJSON bool) error {
	if asJSON {
		if len(raw) == 0 {
			raw = json.RawMessage(`{"ok":true}`)
		}
		return a.PrintJSON(raw)
	}
	m := a.Mode(false)
	return a.Print(m, a.Renderer(m).Message(style.StatusOK, text))
}

// controlCmd builds one of the acknowledgement-only commands.
func controlCmd(a *App, use, short, ipcCmd, confirm string) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     use,
		Short:   short,
		Long:    short + " in the player that is already running.",
		Example: "ytm " + use + "\n" + "ytm " + use + " --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := a.ipcCall(cmd.Context(), ipcCmd, nil)
			if err != nil {
				return err
			}
			return a.printAck(raw, confirm, asJSON)
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func newSeekCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "seek S",
		Short: "Seek within the current track",
		Long: "S is an absolute position (1:30, 1:02:03, plain seconds) or a relative\n" +
			"offset with a leading sign (+10, -- -5).",
		Example: "ytm seek 1:30\n" + "ytm seek +10\n" + "ytm seek -- -5",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := a.ipcCall(cmd.Context(), "seek", map[string]string{"value": args[0]})
			if err != nil {
				return err
			}
			if asJSON {
				return a.PrintJSON(raw)
			}
			var res struct {
				Position float64 `json:"position"`
			}
			if err := json.Unmarshal(raw, &res); err != nil {
				return &ExitError{Code: ExitFailure, Err: fmt.Errorf("seek reply: %w", err)}
			}
			m := a.Mode(false)
			return a.Print(m, a.Renderer(m).Message(style.StatusOK, "Seeked to "+clock(res.Position)))
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func newPlayIndexCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "play-index N",
		Short: "Play the queue's Nth track (zero-based)",
		Long: "N is the track's position in the playback order, 0 being the first.\n" +
			"Use `ytm queue` to see the positions.",
		Example: "ytm play-index 0\n" + "ytm play-index 3 --json",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 0 {
				return &ExitError{Code: ExitUsage, Err: errors.New("n must be a non-negative queue position")}
			}
			raw, err := a.ipcCall(cmd.Context(), "play_index", map[string]int{"index": n})
			if err != nil {
				return err
			}
			return a.printAck(raw, "Playing queue position "+strconv.Itoa(n), asJSON)
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func newNowCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "now",
		Short:   "Show what is playing",
		Long:    "Prints the current track, its position and the player's state.",
		Example: "ytm now\n" + "ytm now --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := a.ipcCall(cmd.Context(), "now", nil)
			if err != nil {
				return err
			}
			if asJSON {
				return a.PrintJSON(raw)
			}
			var n nowInfo
			if err := json.Unmarshal(raw, &n); err != nil {
				return &ExitError{Code: ExitFailure, Err: fmt.Errorf("now reply: %w", err)}
			}
			m := a.Mode(false)
			return a.Print(m, renderNow(a.Renderer(m), n))
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func newStatusCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "status",
		Short:   "Show a one-screen summary of the player",
		Long:    "Prints the playback state, repeat/shuffle flags, volume and queue position.",
		Example: "ytm status\n" + "ytm status --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := a.ipcCall(cmd.Context(), "status", nil)
			if err != nil {
				return err
			}
			if asJSON {
				return a.PrintJSON(raw)
			}
			var s statusInfo
			if err := json.Unmarshal(raw, &s); err != nil {
				return &ExitError{Code: ExitFailure, Err: fmt.Errorf("status reply: %w", err)}
			}
			m := a.Mode(false)
			return a.Print(m, renderStatus(a.Renderer(m), s))
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func newQueueCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "queue",
		Short:   "Show or edit the playback queue",
		Long:    "With no subcommand, lists the queue and marks the current track.",
		Example: "ytm queue\n" + "ytm queue --json\n" + "ytm queue add dQw4w9WgXcQ",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := a.ipcCall(cmd.Context(), "queue", nil)
			if err != nil {
				return err
			}
			if asJSON {
				return a.PrintJSON(raw)
			}
			var q queueInfo
			if err := json.Unmarshal(raw, &q); err != nil {
				return &ExitError{Code: ExitFailure, Err: fmt.Errorf("queue reply: %w", err)}
			}
			m := a.Mode(false)
			return a.Print(m, renderQueue(a.Renderer(m), q))
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)

	var addJSON bool
	add := &cobra.Command{
		Use:     "add ID...",
		Short:   "Append tracks to the queue",
		Long:    "Adds one or more YouTube video IDs at the end of the queue.",
		Example: "ytm queue add dQw4w9WgXcQ\n" + "ytm queue add dQw4w9WgXcQ 9bZkp7q19f0 --json",
		Args:    usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			raw, err := a.ipcCall(cmd.Context(), "queue_add", map[string][]string{"ids": args})
			if err != nil {
				return err
			}
			return a.printAck(raw, "Added "+style.Plural(len(args), "track")+" to the queue", addJSON)
		},
	}
	addJSONFlag(add.Flags(), &addJSON)

	var clearJSON bool
	clear := &cobra.Command{
		Use:     "clear",
		Short:   "Empty the queue",
		Example: "ytm queue clear\n" + "ytm queue clear --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			raw, err := a.ipcCall(cmd.Context(), "queue_clear", nil)
			if err != nil {
				return err
			}
			return a.printAck(raw, "Queue cleared", clearJSON)
		},
	}
	addJSONFlag(clear.Flags(), &clearJSON)

	cmd.AddCommand(add, clear)
	return cmd
}

// nowInfo is the reply of `now` (spec 06); durations and positions are in
// seconds.
type nowInfo struct {
	VideoID  string   `json:"video_id"`
	Title    string   `json:"title"`
	Artists  []string `json:"artists"`
	Album    string   `json:"album"`
	Duration float64  `json:"duration"`
	Position float64  `json:"position"`
	Paused   bool     `json:"paused"`
	Volume   int      `json:"volume"`
	Like     string   `json:"like"`
}

// statusInfo is the reply of `status` (spec 06).
type statusInfo struct {
	State           string `json:"state"`
	Repeat          string `json:"repeat"`
	Shuffle         bool   `json:"shuffle"`
	Volume          int    `json:"volume"`
	Muted           bool   `json:"muted"`
	QueueLength     int    `json:"queue_length"`
	PositionInQueue int    `json:"position_in_queue"`
}

// queueInfo is the reply of `queue` (spec 06).
type queueInfo struct {
	Current int             `json:"current"`
	Items   []ytmusic.Track `json:"items"`
}

// clock renders seconds as m:ss / h:mm:ss; zero is "0:00".
func clock(seconds float64) string {
	if seconds <= 0 {
		return "0:00"
	}
	return formatDuration(time.Duration(seconds * float64(time.Second)))
}

func renderNow(r *style.Renderer, n nowInfo) string {
	where := "playing"
	if n.Paused {
		where = "paused"
	}
	head := r.Heading("Now playing", where)
	if n.Title == "" && n.VideoID == "" {
		return head + r.Message(style.StatusInfo, "Nothing is playing.")
	}
	var rows [][]string
	add := func(k, v string) {
		if v != "" {
			rows = append(rows, []string{k, v})
		}
	}
	add("title", n.Title)
	add("artists", strings.Join(n.Artists, ", "))
	add("album", n.Album)
	if n.Position > 0 || n.Duration > 0 {
		pos := clock(n.Position)
		if n.Duration > 0 {
			pos += " / " + clock(n.Duration)
		}
		add("position", pos)
	}
	volume := strconv.Itoa(n.Volume)
	add("volume", volume)
	add("like", n.Like)
	cols := []style.Column{{Header: "Field", Muted: true}, {Header: "Value", Shrink: true, Min: 12}}
	return head + r.Table(cols, rows, 0)
}

func renderStatus(r *style.Renderer, s statusInfo) string {
	head := r.Heading("Player", s.State)
	onOff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	volume := strconv.Itoa(s.Volume)
	if s.Muted {
		volume += " (muted)"
	}
	queue := strconv.Itoa(s.QueueLength) + " tracks"
	if s.PositionInQueue >= 0 {
		queue = strconv.Itoa(s.PositionInQueue+1) + " / " + queue
	}
	rows := [][]string{
		{"state", s.State},
		{"repeat", s.Repeat},
		{"shuffle", onOff(s.Shuffle)},
		{"volume", volume},
		{"queue", queue},
	}
	cols := []style.Column{{Header: "Field", Muted: true}, {Header: "Value", Shrink: true, Min: 12}}
	return head + r.Table(cols, rows, 0)
}

func renderQueue(r *style.Renderer, q queueInfo) string {
	head := r.Heading("Queue", style.Plural(len(q.Items), "track"))
	if len(q.Items) == 0 {
		return head + r.Message(style.StatusInfo, "The queue is empty.")
	}
	cols := []style.Column{
		{Header: "#", Right: true},
		{Header: ""},
		{Header: "Title", Shrink: true, Min: 12},
		{Header: "Artist", Shrink: true, Min: 10},
		{Header: "Album", Shrink: true, Min: 8},
		{Header: "Time", Right: true},
		{Header: "ID", Muted: true},
	}
	rows := make([][]string, len(q.Items))
	for i, t := range q.Items {
		mark := ""
		if i == q.Current {
			mark = r.Icon(style.StatusOK)
		}
		album := ""
		if t.Album != nil {
			album = t.Album.Name
		}
		rows[i] = []string{
			strconv.Itoa(i + 1), mark, t.Title, artistNames(t.Artists), album,
			formatDuration(t.Duration), t.VideoID,
		}
	}
	cols, rows = dropEmptyColumns(cols, rows)
	return head + r.Table(cols, rows, 0)
}
