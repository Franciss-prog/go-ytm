package cli

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/Franciss-Prog/go-ytm/internal/store"
	"github.com/Franciss-Prog/go-ytm/internal/style"
)

// byDayDays is how far back `ytm stats` reports by_day.
const byDayDays = 30

// statsReport is the --json shape of `ytm stats` (spec 06).
type statsReport struct {
	TotalPlays   int          `json:"total_plays"`
	TotalSeconds int64        `json:"total_seconds"`
	TopTracks    []trackStat  `json:"top_tracks"`
	TopArtists   []artistStat `json:"top_artists"`
	ByDay        []dayStat    `json:"by_day"`
}

type trackStat struct {
	VideoID         string `json:"video_id"`
	Title           string `json:"title"`
	Artist          string `json:"artist"`
	Plays           int    `json:"plays"`
	ListenedSeconds int64  `json:"listened_seconds"`
}

type artistStat struct {
	Artist          string `json:"artist"`
	Plays           int    `json:"plays"`
	ListenedSeconds int64  `json:"listened_seconds"`
}

type dayStat struct {
	Date            string `json:"date"`
	Plays           int    `json:"plays"`
	ListenedSeconds int64  `json:"listened_seconds"`
}

func newStatsCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Summarise your listening",
		Long: "Prints totals, the most played tracks and artists and the last " + strconv.Itoa(byDayDays) + " days\n" +
			"from the local play history. `--json` also carries by_day, which the human output leaves out.",
		Example: "ytm stats\n" + "ytm stats --json | jq '.top_artists[0]'",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := a.stats(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return a.PrintJSON(newStatsReport(st))
			}
			m := a.Mode(false)
			return a.Print(m, renderStats(a.Renderer(m), st))
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func (a *App) stats(ctx context.Context) (store.Stats, error) {
	db, err := a.openStore(ctx)
	if err != nil {
		return store.Stats{}, err
	}
	st, err := db.StatsSince(ctx, byDayDays)
	if err != nil {
		return store.Stats{}, &ExitError{Code: ExitFailure, Err: err}
	}
	return st, nil
}

func newStatsReport(st store.Stats) statsReport {
	rep := statsReport{
		TotalPlays:   st.TotalPlays,
		TotalSeconds: int64(st.TotalListened / time.Second),
		TopTracks:    make([]trackStat, len(st.TopTracks)),
		TopArtists:   make([]artistStat, len(st.TopArtists)),
		ByDay:        make([]dayStat, len(st.ByDay)),
	}
	for i, t := range st.TopTracks {
		rep.TopTracks[i] = trackStat{VideoID: t.VideoID, Title: t.Name, Artist: t.Artist, Plays: t.Plays, ListenedSeconds: int64(t.Listened / time.Second)}
	}
	for i, ar := range st.TopArtists {
		rep.TopArtists[i] = artistStat{Artist: ar.Name, Plays: ar.Plays, ListenedSeconds: int64(ar.Listened / time.Second)}
	}
	for i, d := range st.ByDay {
		rep.ByDay[i] = dayStat{Date: d.Date, Plays: d.Plays, ListenedSeconds: int64(d.Listened / time.Second)}
	}
	return rep
}

func renderStats(r *style.Renderer, st store.Stats) string {
	head := r.Heading("Stats", style.Plural(st.TotalPlays, "play"))
	if st.TotalPlays == 0 {
		return head + r.Message(style.StatusInfo, "Nothing played yet.")
	}
	rows := [][]string{
		{"plays", strconv.Itoa(st.TotalPlays)},
		{"listening time", humanDuration(st.TotalListened)},
	}
	if !st.Since.IsZero() {
		rows = append(rows, []string{"since", st.Since.Local().Format(timeLayout)})
	}
	out := head + r.Table([]style.Column{{Header: "Listening", Muted: true}, {Header: "Value"}}, rows, 0)

	if len(st.TopArtists) > 0 {
		arows := make([][]string, len(st.TopArtists))
		for i, ar := range st.TopArtists {
			arows[i] = []string{strconv.Itoa(i + 1), ar.Name, strconv.Itoa(ar.Plays), humanDuration(ar.Listened)}
		}
		out += r.Table([]style.Column{
			{Header: "#", Right: true},
			{Header: "Top artists", Shrink: true, Min: 12},
			{Header: "Plays", Right: true},
			{Header: "Time", Right: true},
		}, arows, 0)
	}
	if len(st.TopTracks) > 0 {
		trows := make([][]string, len(st.TopTracks))
		for i, t := range st.TopTracks {
			trows[i] = []string{strconv.Itoa(i + 1), t.Name, t.Artist, strconv.Itoa(t.Plays), humanDuration(t.Listened)}
		}
		out += r.Table([]style.Column{
			{Header: "#", Right: true},
			{Header: "Top tracks", Shrink: true, Min: 12},
			{Header: "Artist", Shrink: true, Min: 10},
			{Header: "Plays", Right: true},
			{Header: "Time", Right: true},
		}, trows, 0)
	}
	return out
}

// humanDuration renders a listening total as "18 h 22 m" (minutes below an
// hour, seconds below a minute).
func humanDuration(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	switch {
	case s >= 3600:
		return fmt.Sprintf("%d h %02d m", s/3600, s%3600/60)
	case s >= 60:
		return fmt.Sprintf("%d m %02d s", s/60, s%60)
	default:
		return fmt.Sprintf("%d s", s)
	}
}
