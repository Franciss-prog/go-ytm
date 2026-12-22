package spotify

import (
	"context"
	"math"
	"strings"

	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// Matching weights and auto-accept threshold (ytm-player
// services/spotify_import.py).
const (
	TitleWeight        = 0.6
	ArtistWeight       = 0.4
	AutoMatchThreshold = 85
	// CandidatesLimit is how many YouTube Music results are scored.
	CandidatesLimit = 5
)

// MatchType classifies a Spotify track's match.
type MatchType string

// Match types.
const (
	MatchExact    MatchType = "exact"
	MatchMultiple MatchType = "multiple"
	MatchNone     MatchType = "none"
)

// Result is the matching outcome for one Spotify track.
type Result struct {
	Track      Track           `json:"track"`
	Type       MatchType       `json:"match"`
	Score      int             `json:"score"`
	Candidates []ytmusic.Track `json:"candidates,omitempty"`
	Selected   *ytmusic.Track  `json:"selected,omitempty"`
}

// Searcher is the YouTube Music search the matcher needs (ytmusic.Client
// satisfies it).
type Searcher interface {
	Search(ctx context.Context, q string, f ytmusic.SearchFilter, limit int) (ytmusic.SearchResults, error)
}

// Score is the weighted fuzzy score: title 60% + artist 40%, 0..100.
func Score(sp Track, yt ytmusic.Track) int {
	title := ratio(strings.ToLower(sp.Title), strings.ToLower(yt.Title))
	artist := ratio(strings.ToLower(sp.Artist), strings.ToLower(ytArtist(yt)))
	return int(float64(title)*TitleWeight + float64(artist)*ArtistWeight)
}

func ytArtist(t ytmusic.Track) string {
	names := make([]string, 0, len(t.Artists))
	for _, a := range t.Artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	if len(names) == 0 {
		return "Unknown"
	}
	return strings.Join(names, ", ")
}

// Match searches YouTube Music for one Spotify track and classifies the
// result: exact when the best score reaches AutoMatchThreshold, multiple
// when there are lower-scoring candidates, none when search found nothing.
func Match(ctx context.Context, api Searcher, sp Track) Result {
	res := Result{Track: sp, Type: MatchNone}
	if api == nil {
		return res
	}
	query := strings.TrimSpace(sp.Title + " " + sp.Artist)
	found, err := api.Search(ctx, query, ytmusic.FilterSongs, CandidatesLimit)
	if err != nil {
		return res
	}
	type scored struct {
		t     ytmusic.Track
		score int
	}
	var all []scored
	for _, it := range found.Items {
		if it.Track == nil {
			continue
		}
		all = append(all, scored{*it.Track, Score(sp, *it.Track)})
	}
	if len(all) == 0 {
		return res
	}
	// Stable insertion sort by score descending (at most 5 items).
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].score > all[j-1].score; j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	res.Score = all[0].score
	for _, c := range all {
		res.Candidates = append(res.Candidates, c.t)
	}
	if res.Score >= AutoMatchThreshold {
		res.Type = MatchExact
		sel := all[0].t
		res.Selected = &sel
		return res
	}
	res.Type = MatchMultiple
	return res
}

// VideoIDs returns the selected tracks' video IDs in result order.
func VideoIDs(results []Result) []string {
	out := make([]string, 0, len(results))
	for _, r := range results {
		if r.Selected != nil && r.Selected.VideoID != "" {
			out = append(out, r.Selected.VideoID)
		}
	}
	return out
}

// ratio ports difflib.SequenceMatcher.ratio as thefuzz.fuzz.ratio uses it:
// 2*M/T where M is the total length of matching blocks. Inputs are
// expected to be already lowercased, as in the original.
func ratio(a, b string) int {
	ar, br := []rune(a), []rune(b)
	total := len(ar) + len(br)
	if total == 0 {
		return 100
	}
	m := matchingChars(ar, br)
	return int(math.Round(200 * float64(m) / float64(total)))
}

func matchingChars(a, b []rune) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	ai, bi, size := longestMatch(a, b)
	if size == 0 {
		return 0
	}
	return size + matchingChars(a[:ai], b[:bi]) + matchingChars(a[ai+size:], b[bi+size:])
}

// longestMatch finds the longest common run, preferring the earliest start
// in a and then the earliest in b (difflib's find_longest_match).
func longestMatch(a, b []rune) (bestA, bestB, best int) {
	for i := 0; i < len(a); i++ {
		for j := 0; j < len(b); j++ {
			k := 0
			for i+k < len(a) && j+k < len(b) && a[i+k] == b[j+k] {
				k++
			}
			if k > best {
				bestA, bestB, best = i, j, k
			}
		}
	}
	return bestA, bestB, best
}
