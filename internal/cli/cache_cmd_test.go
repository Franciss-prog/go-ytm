package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Franciss-Prog/go-ytm/internal/ipc"
	"github.com/Franciss-Prog/go-ytm/internal/platform"
	"github.com/Franciss-Prog/go-ytm/internal/store"
)

// seedCache writes n indexed files into the cache dir of a fresh HOME.
func seedCache(t *testing.T, sizes ...int64) func(string) {
	t.Helper()
	return func(cfgDir string) {
		home := filepath.Dir(filepath.Dir(cfgDir))
		dir := filepath.Join(home, ".cache", "ytm-go", "audio")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		db, err := store.Open(context.Background(), filepath.Join(home, ".local", "share", "ytm-go"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		for i, size := range sizes {
			id := []string{"aaa", "bbb", "ccc"}[i]
			path := filepath.Join(dir, id+".webm")
			if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := db.CachePut(context.Background(), store.CacheEntry{VideoID: id, Path: path, Size: size}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCacheStatusJSON(t *testing.T) {
	r := run(t, runOpts{prep: seedCache(t, 2048, 1024)}, "cache", "status", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	var got cacheInfo
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("decode %q: %v", r.stdout, err)
	}
	if got.SizeBytes != 3072 || got.Entries != 2 {
		t.Errorf("info = %+v", got)
	}
	if got.MaxBytes != 1<<30 {
		t.Errorf("max_bytes = %d, want the 1024 MiB default", got.MaxBytes)
	}
	if !strings.HasSuffix(got.Location, filepath.Join("ytm-go", "audio")) {
		t.Errorf("location = %q", got.Location)
	}
}

func TestCacheStatusPipedIsPlain(t *testing.T) {
	r := run(t, runOpts{prep: seedCache(t, 4096)}, "cache", "status")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if strings.Contains(r.stdout, "\x1b[") {
		t.Errorf("piped output carries ANSI: %q", r.stdout)
	}
	for _, want := range []string{"location", "4.0 KiB", "1.0 GiB"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output missing %q:\n%s", want, r.stdout)
		}
	}
}

// deadRuntime points XDG_RUNTIME_DIR at an empty directory so a test does
// not dial a real player's control socket (a running ytm would answer).
func deadRuntime(t *testing.T) []string {
	t.Helper()
	return []string{"XDG_RUNTIME_DIR=" + shortRuntimeDir(t)}
}

func TestCacheClearNeedsConfirmationWithoutTTY(t *testing.T) {
	r := run(t, runOpts{prep: seedCache(t, 16), env: deadRuntime(t)}, "cache", "clear")
	if r.code != ExitUsage {
		t.Fatalf("exit %d, want %d (stderr: %s)", r.code, ExitUsage, r.stderr)
	}
	if !strings.Contains(r.stderr, "--yes") {
		t.Errorf("stderr does not name --yes: %s", r.stderr)
	}
}

func TestCacheClearYes(t *testing.T) {
	opts := runOpts{prep: seedCache(t, 2048, 1024), env: deadRuntime(t)}
	r := run(t, opts, "cache", "clear", "--yes")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "Cleared 2 files") || !strings.Contains(r.stdout, "3.0 KiB") {
		t.Errorf("output = %q", r.stdout)
	}
	audio := filepath.Join(r.home, ".cache", "ytm-go", "audio")
	if left, err := os.ReadDir(audio); err != nil {
		t.Fatal(err)
	} else if len(left) != 0 {
		t.Errorf("%d files left in %s", len(left), audio)
	}
	after := run(t, runOpts{}, "cache", "status", "--json")
	loc := strings.ReplaceAll(filepath.Join("$HOME", ".cache", "ytm-go", "audio"), `\`, `\\`)
	want := `{"location":"` + loc + `","size_bytes":0,"max_bytes":1073741824,"entries":0}`
	if strings.TrimSpace(after.stdout) != want {
		t.Errorf("status after clear = %s", after.stdout)
	}
}

func TestCacheClearJSON(t *testing.T) {
	r := run(t, runOpts{prep: seedCache(t, 1024), env: deadRuntime(t)}, "cache", "clear", "--yes", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	var got struct {
		OK    bool  `json:"ok"`
		Files int   `json:"files"`
		Bytes int64 `json:"bytes"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("decode %q: %v", r.stdout, err)
	}
	if !got.OK || got.Files != 1 || got.Bytes != 1024 {
		t.Errorf("report = %+v", got)
	}
}

func TestCacheClearRefusesWhilePlayerRuns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("control tests simulate GOOS=linux; IPC transport is a Windows named pipe")
	}
	run_ := shortRuntimeDir(t)
	path := platform.Paths{Runtime: filepath.Join(run_, platform.AppName)}.IPCSocket(platform.Env{GOOS: runtime.GOOS})
	ln, err := ipc.Listen(context.Background(), path)
	if err != nil {
		t.Fatalf("Listen(%s): %v", path, err)
	}
	srv := ipc.NewServer(ln, func(context.Context, ipc.Request) (any, error) { return nil, nil }, nil)
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() { _ = srv.Close() })

	r := run(t, runOpts{prep: seedCache(t, 16), env: []string{"XDG_RUNTIME_DIR=" + run_}}, "cache", "clear", "--yes")
	if r.code != ExitFailure {
		t.Fatalf("exit %d, want %d (stderr: %s)", r.code, ExitFailure, r.stderr)
	}
	if !strings.Contains(r.stderr, "running") {
		t.Errorf("stderr = %q", r.stderr)
	}
	if _, err := os.Stat(filepath.Join(r.home, ".cache", "ytm-go", "audio", "aaa.webm")); err != nil {
		t.Errorf("file removed while the player was running: %v", err)
	}
}
