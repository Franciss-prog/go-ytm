package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Franciss-Prog/go-ytm/internal/store"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// seedHistory writes plays and searches into the data dir of a fresh HOME.
func seedHistory(t *testing.T) func(string) {
	t.Helper()
	return func(cfgDir string) {
		home := filepath.Dir(filepath.Dir(cfgDir))
		db, err := store.Open(context.Background(), filepath.Join(home, ".local", "share", "ytm-go"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Close() }()
		ctx := context.Background()
		for _, tr := range []ytmusic.Track{
			{VideoID: "aaa", Title: "Instant Crush", Artists: []ytmusic.Artist{{Name: "Daft Punk"}}},
			{VideoID: "bbb", Title: "Genesis", Artists: []ytmusic.Artist{{Name: "Justice"}}},
		} {
			if err := db.LogPlay(ctx, tr, 90*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		if err := db.LogSearch(ctx, "daft punk", "songs"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHistoryJSON(t *testing.T) {
	r := run(t, runOpts{prep: seedHistory(t)}, "history", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	var got []historyEntry
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("decode %q: %v", r.stdout, err)
	}
	if len(got) != 2 {
		t.Fatalf("entries = %d, want 2", len(got))
	}
	if got[0].VideoID != "bbb" || got[0].Title != "Genesis" || got[0].Artist != "Justice" {
		t.Errorf("newest = %+v", got[0])
	}
	if got[0].ListenedSeconds != 90 {
		t.Errorf("listened_seconds = %d", got[0].ListenedSeconds)
	}
	if _, err := time.Parse(time.RFC3339, got[0].PlayedAt); err != nil {
		t.Errorf("played_at %q: %v", got[0].PlayedAt, err)
	}
	if r := run(t, runOpts{prep: seedHistory(t)}, "history", "-l", "1", "--json"); !strings.Contains(r.stdout, `"bbb"`) || strings.Contains(r.stdout, `"aaa"`) {
		t.Errorf("limit ignored: %s", r.stdout)
	}
}

func TestHistoryPipedIsPlain(t *testing.T) {
	r := run(t, runOpts{prep: seedHistory(t)}, "history")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if strings.Contains(r.stdout, "\x1b[") {
		t.Errorf("piped output carries ANSI: %q", r.stdout)
	}
	for _, want := range []string{"Genesis", "Justice", "Instant Crush", "1:30"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("output missing %q:\n%s", want, r.stdout)
		}
	}
}

func TestHistoryEmpty(t *testing.T) {
	r := run(t, runOpts{tty: true}, "history")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "Nothing played yet") {
		t.Errorf("output = %q", r.stdout)
	}
	r = run(t, runOpts{}, "history", "--json")
	if strings.TrimSpace(r.stdout) != "[]" {
		t.Errorf("json = %q, want []", r.stdout)
	}
}

func TestHistorySearchJSON(t *testing.T) {
	r := run(t, runOpts{prep: seedHistory(t)}, "history", "search", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	var got []searchEntry
	if err := json.Unmarshal([]byte(r.stdout), &got); err != nil {
		t.Fatalf("decode %q: %v", r.stdout, err)
	}
	if len(got) != 1 || got[0].Query != "daft punk" {
		t.Fatalf("entries = %+v", got)
	}
	if _, err := time.Parse(time.RFC3339, got[0].SearchedAt); err != nil {
		t.Errorf("searched_at %q: %v", got[0].SearchedAt, err)
	}
	r = run(t, runOpts{prep: seedHistory(t)}, "history", "search")
	if !strings.Contains(r.stdout, "daft punk") || strings.Contains(r.stdout, "\x1b[") {
		t.Errorf("output = %q", r.stdout)
	}
}

func TestHistoryLimitsMustBePositive(t *testing.T) {
	if r := run(t, runOpts{}, "history", "-l", "0"); r.code != ExitUsage {
		t.Errorf("history -l 0: exit %d, want %d", r.code, ExitUsage)
	}
	if r := run(t, runOpts{}, "history", "search", "-l", "-3"); r.code != ExitUsage {
		t.Errorf("history search -l -3: exit %d, want %d", r.code, ExitUsage)
	}
}
