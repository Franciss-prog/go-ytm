package cli

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/Franciss-Prog/go-ytm/internal/store"
	"github.com/Franciss-Prog/go-ytm/internal/style"
)

// timeLayout is how CLI tables render local timestamps.
const timeLayout = "2006-01-02 15:04"

// historyEntry is the --json shape of one play (spec 06).
type historyEntry struct {
	VideoID         string `json:"video_id"`
	Title           string `json:"title"`
	Artist          string `json:"artist"`
	PlayedAt        string `json:"played_at"`
	ListenedSeconds int64  `json:"listened_seconds"`
}

// searchEntry is the --json shape of one search.
type searchEntry struct {
	Query      string `json:"query"`
	SearchedAt string `json:"searched_at"`
}

func newHistoryCmd(a *App) *cobra.Command {
	var (
		asJSON bool
		limit  int
	)
	cmd := &cobra.Command{
		Use:   "history",
		Short: "Show what you have played",
		Long: "Prints the local play history (the player's own log, not your YouTube account).\n" +
			"Nothing is sent anywhere; the database lives in the data dir (see `ytm config path`).",
		Example: "ytm history\n" +
			"ytm history -l 200 --json\n" +
			"ytm history search",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 {
				return &ExitError{Code: ExitUsage, Err: errors.New("--limit must be at least 1")}
			}
			plays, err := a.playHistory(cmd.Context(), limit)
			if err != nil {
				return err
			}
			if asJSON {
				out := make([]historyEntry, len(plays))
				for i, p := range plays {
					out[i] = historyEntry{
						VideoID:         p.VideoID,
						Title:           p.Title,
						Artist:          p.Artist,
						PlayedAt:        p.PlayedAt.UTC().Format(time.RFC3339),
						ListenedSeconds: int64(p.Listened / time.Second),
					}
				}
				return a.PrintJSON(out)
			}
			m := a.Mode(false)
			return a.Print(m, renderHistory(a.Renderer(m), plays))
		},
	}
	fs := cmd.Flags()
	fs.IntVarP(&limit, "limit", "l", 50, "maximum number of plays")
	addJSONFlag(fs, &asJSON)

	var searchJSON bool
	var searchLimit int
	search := &cobra.Command{
		Use:     "search",
		Short:   "Show your recent searches",
		Long:    "Prints the searches you have run in the player, newest first.",
		Example: "ytm history search\n" + "ytm history search -l 100 --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if searchLimit < 1 {
				return &ExitError{Code: ExitUsage, Err: errors.New("--limit must be at least 1")}
			}
			searches, err := a.searchHistory(cmd.Context(), searchLimit)
			if err != nil {
				return err
			}
			if searchJSON {
				out := make([]searchEntry, len(searches))
				for i, s := range searches {
					out[i] = searchEntry{Query: s.Query, SearchedAt: s.SearchedAt.UTC().Format(time.RFC3339)}
				}
				return a.PrintJSON(out)
			}
			m := a.Mode(false)
			return a.Print(m, renderSearches(a.Renderer(m), searches))
		},
	}
	sfs := search.Flags()
	sfs.IntVarP(&searchLimit, "limit", "l", 50, "maximum number of searches")
	addJSONFlag(sfs, &searchJSON)
	cmd.AddCommand(search)
	return cmd
}

// openStore opens the history/cache database for a CLI command.
func (a *App) openStore(ctx context.Context) (*store.DB, error) {
	db, err := store.Open(ctx, a.Paths.Data)
	if err != nil {
		return nil, &ExitError{Code: ExitFailure, Err: err}
	}
	a.addCloser(db.Close)
	return db, nil
}

// playHistory reads the newest plays from the store.
func (a *App) playHistory(ctx context.Context, limit int) ([]store.Play, error) {
	db, err := a.openStore(ctx)
	if err != nil {
		return nil, err
	}
	plays, err := db.Plays(ctx, limit)
	if err != nil {
		return nil, &ExitError{Code: ExitFailure, Err: err}
	}
	return plays, nil
}

// searchHistory reads the newest searches from the store.
func (a *App) searchHistory(ctx context.Context, limit int) ([]store.Search, error) {
	db, err := a.openStore(ctx)
	if err != nil {
		return nil, err
	}
	searches, err := db.SearchHistory(ctx, limit)
	if err != nil {
		return nil, &ExitError{Code: ExitFailure, Err: err}
	}
	return searches, nil
}

func renderHistory(r *style.Renderer, plays []store.Play) string {
	head := r.Heading("History", style.Plural(len(plays), "play"))
	if len(plays) == 0 {
		return head + r.Message(style.StatusInfo, "Nothing played yet.")
	}
	cols := []style.Column{
		{Header: "#", Right: true},
		{Header: "Title", Shrink: true, Min: 12},
		{Header: "Artist", Shrink: true, Min: 10},
		{Header: "Played"},
		{Header: "Listened", Right: true},
		{Header: "ID", Muted: true},
	}
	rows := make([][]string, len(plays))
	for i, p := range plays {
		rows[i] = []string{
			strconv.Itoa(i + 1),
			p.Title,
			p.Artist,
			p.PlayedAt.Local().Format(timeLayout),
			formatDuration(p.Listened),
			p.VideoID,
		}
	}
	cols, rows = dropEmptyColumns(cols, rows)
	return head + r.Table(cols, rows, 0)
}

func renderSearches(r *style.Renderer, searches []store.Search) string {
	head := r.Heading("Search history", style.Plural(len(searches), "query"))
	if len(searches) == 0 {
		return head + r.Message(style.StatusInfo, "No searches yet.")
	}
	cols := []style.Column{
		{Header: "#", Right: true},
		{Header: "Query", Shrink: true, Min: 12},
		{Header: "Last searched"},
	}
	rows := make([][]string, len(searches))
	for i, s := range searches {
		rows[i] = []string{strconv.Itoa(i + 1), s.Query, s.SearchedAt.Local().Format(timeLayout)}
	}
	return head + r.Table(cols, rows, 0)
}
