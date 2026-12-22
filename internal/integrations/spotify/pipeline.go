package spotify

import (
	"context"
	"sync"

	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// MatchWorkers is how many tracks are searched concurrently (the
// original's ThreadPoolExecutor(max_workers=5)).
const MatchWorkers = 5

// AddBatchSize is the largest video ID batch sent per playlist edit call.
const AddBatchSize = 100

// MatchAll matches every track, preserving order. progress, when non-nil,
// is called with the running count as each search completes.
func MatchAll(ctx context.Context, api Searcher, tracks []Track, progress func(done, total int)) []Result {
	results := make([]Result, len(tracks))
	if len(tracks) == 0 {
		return results
	}
	type job struct {
		i int
		t Track
	}
	jobs := make(chan job)
	done := make(chan int)
	var wg sync.WaitGroup
	workers := min(MatchWorkers, len(tracks))
	for range workers {
		wg.Go(func() {
			for j := range jobs {
				results[j.i] = Match(ctx, api, j.t)
				done <- j.i
			}
		})
	}
	go func() {
		defer close(jobs)
		for i, t := range tracks {
			select {
			case <-ctx.Done():
				return
			case jobs <- job{i, t}:
			}
		}
	}()
	go func() {
		wg.Wait()
		close(done)
	}()
	completed := 0
	for range done {
		completed++
		if progress != nil {
			progress(completed, len(tracks))
		}
	}
	return results
}

// Creator is the account write side of an import (ytmusic.Client
// satisfies it).
type Creator interface {
	CreatePlaylist(ctx context.Context, title, description, privacy string, videoIDs []string) (string, error)
	AddPlaylistItems(ctx context.Context, playlistID string, videoIDs []string, allowDuplicates bool) error
}

// CreatePlaylist creates a private playlist and adds ids in batches of
// AddBatchSize. description follows the original's
// "Imported from Spotify: <source>".
func CreatePlaylist(ctx context.Context, c Creator, name, source string, ids []string) (string, error) {
	first, rest := ids, []string(nil)
	if len(ids) > AddBatchSize {
		first, rest = ids[:AddBatchSize], ids[AddBatchSize:]
	}
	desc := "Imported from Spotify: " + source
	id, err := c.CreatePlaylist(ctx, name, desc, ytmusic.PrivacyPrivate, first)
	if err != nil {
		return "", err
	}
	for len(rest) > 0 {
		n := min(AddBatchSize, len(rest))
		if err := c.AddPlaylistItems(ctx, id, rest[:n], false); err != nil {
			return id, err
		}
		rest = rest[n:]
	}
	return id, nil
}
