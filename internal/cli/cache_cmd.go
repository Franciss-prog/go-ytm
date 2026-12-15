package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"charm.land/huh/v2"
	"github.com/spf13/cobra"

	"github.com/Franciss-Prog/go-ytm/internal/ipc"
	"github.com/Franciss-Prog/go-ytm/internal/platform"
	"github.com/Franciss-Prog/go-ytm/internal/style"
)

// cacheInfo is the --json shape of `ytm cache status` (spec 06).
type cacheInfo struct {
	Location  string `json:"location"`
	SizeBytes int64  `json:"size_bytes"`
	MaxBytes  int64  `json:"max_bytes"`
	Entries   int    `json:"entries"`
}

func newCacheCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Inspect or clear the offline audio cache",
		Long: "Manage the audio files the player downloaded for offline play.\n" +
			"The size limit is [cache] max_size_mb; files are evicted least recently used first.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	cmd.AddCommand(newCacheStatusCmd(a), newCacheClearCmd(a))
	return cmd
}

func newCacheStatusCmd(a *App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "status",
		Short:   "Show where the cache is and how full it is",
		Example: "ytm cache status\n" + "ytm cache status --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			info, err := a.cacheStatus(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return a.PrintJSON(info)
			}
			m := a.Mode(false)
			return a.Print(m, renderCache(a.Renderer(m), info))
		},
	}
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

func newCacheClearCmd(a *App) *cobra.Command {
	var (
		yes    bool
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "clear",
		Short: "Delete every cached audio file",
		Long: "Removes the cached audio files and their index entries.\n" +
			"The player must not be running; pass --yes to skip the confirmation.",
		Example: "ytm cache clear\n" + "ytm cache clear --yes",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.clearCache(cmd.Context(), yes, asJSON)
		},
	}
	fs := cmd.Flags()
	fs.BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	addJSONFlag(cmd.Flags(), &asJSON)
	return cmd
}

// cacheSetup returns the cache directory and its size limit.
func (a *App) cacheSetup() (dir string, max int64) {
	home, _ := a.platformEnv().HomeDir()
	dir = platform.ExpandHome(a.Config.Cache.Location, home)
	if dir == "" {
		dir = filepath.Join(a.Paths.Cache, "audio")
	}
	return dir, int64(a.Config.Cache.MaxSizeMB) << 20
}

func (a *App) cacheStatus(ctx context.Context) (cacheInfo, error) {
	dir, max := a.cacheSetup()
	info := cacheInfo{Location: dir, MaxBytes: max}
	db, err := a.openStore(ctx)
	if err != nil {
		return cacheInfo{}, err
	}
	entries, err := db.CacheEntries(ctx)
	if err != nil {
		return cacheInfo{}, &ExitError{Code: ExitFailure, Err: err}
	}
	for _, e := range entries {
		info.SizeBytes += e.Size
	}
	info.Entries = len(entries)
	return info, nil
}

// clearCache deletes the indexed files. It refuses while a player answers on
// the IPC socket (spec 06: exit 1) and asks first unless --yes.
func (a *App) clearCache(ctx context.Context, yes, asJSON bool) error {
	if a.tuiRunning(ctx) {
		return &ExitError{Code: ExitFailure, Err: errors.New("ytm-go is running; quit the player before clearing the cache")}
	}
	if !yes {
		if !a.interactive() {
			return usageErr("clearing the cache needs confirmation; pass --yes to skip it")
		}
		ok := false
		confirm := huh.NewConfirm().
			Title("Delete every cached audio file?").
			Affirmative("Delete").
			Negative("Keep").
			Value(&ok)
		if err := a.runForm(ctx, a.form(huh.NewGroup(confirm))); err != nil {
			return err
		}
		if !ok {
			return &ExitError{Code: ExitInterrupted, Err: errors.New("cache left untouched")}
		}
	}
	info, err := a.cacheStatus(ctx)
	if err != nil {
		return err
	}
	db, err := a.openStore(ctx)
	if err != nil {
		return err
	}
	entries, err := db.CacheEntries(ctx)
	if err != nil {
		return &ExitError{Code: ExitFailure, Err: err}
	}
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		if rerr := os.Remove(e.Path); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return &ExitError{Code: ExitFailure, Err: fmt.Errorf("remove %s: %w", e.Path, rerr)}
		}
		ids = append(ids, e.VideoID)
	}
	if err := db.CacheDelete(ctx, ids...); err != nil {
		return &ExitError{Code: ExitFailure, Err: err}
	}
	a.Log.Info("cache cleared", "files", len(ids), "bytes", info.SizeBytes)
	if asJSON {
		return a.PrintJSON(map[string]any{"ok": true, "files": len(ids), "bytes": info.SizeBytes})
	}
	m := a.Mode(false)
	msg := fmt.Sprintf("Cleared %s, freed %s.", style.Plural(len(ids), "file"), humanBytes(info.SizeBytes))
	return a.Print(m, a.Renderer(m).Message(style.StatusOK, msg))
}

// tuiRunning reports whether a player answers on the IPC socket.
func (a *App) tuiRunning(ctx context.Context) bool {
	c, err := ipc.Dial(ctx, a.Paths.IPCSocket(a.platformEnv()))
	if err != nil {
		return false
	}
	defer func() { _ = c.Close() }()
	return c.Ping(ctx) == nil
}

func renderCache(r *style.Renderer, info cacheInfo) string {
	head := r.Heading("Audio cache", style.Plural(info.Entries, "file"))
	limit := humanBytes(info.MaxBytes)
	if info.MaxBytes == 0 {
		limit = "off ([cache] max_size_mb = 0)"
	}
	used := humanBytes(info.SizeBytes)
	if info.MaxBytes > 0 {
		used = fmt.Sprintf("%s of %s (%d %%)", used, limit, info.SizeBytes*100/info.MaxBytes)
	}
	cols := []style.Column{{Header: "Field", Muted: true}, {Header: "Value", Shrink: true, Min: 12}}
	rows := [][]string{
		{"location", info.Location},
		{"size", used},
		{"entries", strconv.Itoa(info.Entries)},
	}
	return head + r.Table(cols, rows, 0)
}

// humanBytes formats a byte count with binary units, one decimal above KiB.
func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	v := float64(n) / 1024
	for i, u := range units {
		if v < 1024 || i == len(units)-1 {
			return strconv.FormatFloat(v, 'f', 1, 64) + " " + u
		}
		v /= 1024
	}
	return strconv.FormatInt(n, 10) + " B"
}
