package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Franciss-Prog/go-ytm/internal/ipc"
	"github.com/Franciss-Prog/go-ytm/internal/platform"
	"github.com/Franciss-Prog/go-ytm/internal/ytmusic"
)

// shortRuntimeDir returns a temporary runtime directory whose IPC socket path
// stays under platform.MaxSocketPath (macOS t.TempDir paths are too long).
func shortRuntimeDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ytm")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// fakeTUI serves IPC commands with handler and returns an XDG_RUNTIME_DIR to
// hand to run() (the CLI dials the platform's IPC socket path).
func fakeTUI(t *testing.T, handler ipc.Handler) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("control tests simulate GOOS=linux; IPC transport is a Windows named pipe")
	}
	rt := shortRuntimeDir(t)
	path := platform.Paths{Runtime: filepath.Join(rt, platform.AppName)}.IPCSocket(platform.Env{GOOS: runtime.GOOS})
	ln, err := ipc.Listen(context.Background(), path)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := ipc.NewServer(ln, handler, nil)
	done := make(chan struct{})
	go func() { _ = srv.Serve(); close(done) }()
	t.Cleanup(func() { _ = srv.Close(); <-done })
	return rt
}

type ipcSeen struct {
	cmd  string
	args json.RawMessage
}

// recorder captures the commands the CLI sends.
type recorder struct {
	mu   sync.Mutex
	seen []ipcSeen
	// reply is returned for every command; nil means {"ok":true}.
	reply any
	fault error
}

func (r *recorder) handle(_ context.Context, req ipc.Request) (any, error) {
	r.mu.Lock()
	r.seen = append(r.seen, ipcSeen{req.Cmd, req.Args})
	reply, fault := r.reply, r.fault
	r.mu.Unlock()
	if fault != nil {
		return nil, fault
	}
	if reply != nil {
		return reply, nil
	}
	return map[string]bool{"ok": true}, nil
}

func (r *recorder) calls() []ipcSeen {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]ipcSeen(nil), r.seen...)
}

func TestControlAcks(t *testing.T) {
	rec := &recorder{}
	rt := fakeTUI(t, rec.handle)
	rtEnv := []string{"XDG_RUNTIME_DIR=" + rt}
	cmds := []struct{ arg, cmd string }{
		{"play", "play"},
		{"pause", "pause"},
		{"toggle", "toggle"},
		{"next", "next"},
		{"prev", "prev"},
		{"like", "like"},
		{"dislike", "dislike"},
		{"unlike", "unlike"},
	}
	for _, c := range cmds {
		r := run(t, runOpts{env: rtEnv}, c.arg, "--json")
		if r.code != ExitOK {
			t.Fatalf("%s exit %d: %s", c.arg, r.code, r.stderr)
		}
		var got map[string]bool
		if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || !got["ok"] {
			t.Errorf("%s --json = %q (%v)", c.arg, r.stdout, err)
		}
	}
	calls := rec.calls()
	if len(calls) != len(cmds) {
		t.Fatalf("calls = %+v", calls)
	}
	for i, c := range cmds {
		if calls[i].cmd != c.cmd {
			t.Errorf("call %d = %q, want %q", i, calls[i].cmd, c.cmd)
		}
	}
	r := run(t, runOpts{env: rtEnv}, "pause")
	if r.code != ExitOK || !strings.Contains(r.stdout, "Paused") {
		t.Errorf("plain pause: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
}

func TestControlNotRunning(t *testing.T) {
	rt := shortRuntimeDir(t)
	r := run(t, runOpts{env: []string{"XDG_RUNTIME_DIR=" + rt}}, "status")
	if r.code != ExitNotRunning {
		t.Fatalf("exit %d, want %d; stderr %q", r.code, ExitNotRunning, r.stderr)
	}
	if !strings.Contains(r.stderr, "not running") {
		t.Errorf("stderr = %q, want a not-running message", r.stderr)
	}
}

func TestControlFault(t *testing.T) {
	rec := &recorder{fault: ipc.Faultf(ipc.CodeNotPlaying, "nothing is playing")}
	rt := fakeTUI(t, rec.handle)
	r := run(t, runOpts{env: []string{"XDG_RUNTIME_DIR=" + rt}}, "play")
	if r.code != ExitFailure {
		t.Fatalf("exit %d, want %d; stderr %q", r.code, ExitFailure, r.stderr)
	}
	if !strings.Contains(r.stderr, "Nothing is playing") {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestSeekArgs(t *testing.T) {
	rec := &recorder{reply: map[string]any{"ok": true, "position": 90}}
	rt := fakeTUI(t, rec.handle)
	rtEnv := []string{"XDG_RUNTIME_DIR=" + rt}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"1:30"}, "1:30"},
		{[]string{"+10"}, "+10"},
		{[]string{"--", "-5"}, "-5"},
	}
	for _, c := range cases {
		r := run(t, runOpts{env: rtEnv}, append([]string{"seek"}, c.args...)...)
		if r.code != ExitOK {
			t.Fatalf("seek %v exit %d: %s", c.args, r.code, r.stderr)
		}
		if !strings.Contains(r.stdout, "Seeked to 1:30") {
			t.Errorf("seek %v out = %q", c.args, r.stdout)
		}
	}
	calls := rec.calls()
	if len(calls) != len(cases) {
		t.Fatalf("calls = %+v", calls)
	}
	for i, c := range cases {
		var a struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(calls[i].args, &a); err != nil {
			t.Fatalf("call %d args %s: %v", i, calls[i].args, err)
		}
		if calls[i].cmd != "seek" || a.Value != c.want {
			t.Errorf("call %d = %q value %q, want seek %q", i, calls[i].cmd, a.Value, c.want)
		}
	}
}

func TestPlayIndex(t *testing.T) {
	rec := &recorder{}
	rt := fakeTUI(t, rec.handle)
	rtEnv := []string{"XDG_RUNTIME_DIR=" + rt}
	r := run(t, runOpts{env: rtEnv}, "play-index", "3", "--json")
	if r.code != ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	calls := rec.calls()
	if len(calls) != 1 || calls[0].cmd != "play_index" {
		t.Fatalf("calls = %+v", calls)
	}
	var a struct {
		Index int `json:"index"`
	}
	if err := json.Unmarshal(calls[0].args, &a); err != nil || a.Index != 3 {
		t.Errorf("args %s = %+v (%v)", calls[0].args, a, err)
	}
	if r := run(t, runOpts{env: rtEnv}, "play-index", "x"); r.code != ExitUsage {
		t.Errorf("play-index x exit %d, want %d", r.code, ExitUsage)
	}
	if r := run(t, runOpts{env: rtEnv}, "play-index"); r.code != ExitUsage {
		t.Errorf("play-index (no arg) exit %d, want %d", r.code, ExitUsage)
	}
}

func TestNowStatusQueue(t *testing.T) {
	rt := fakeTUI(t, func(_ context.Context, req ipc.Request) (any, error) {
		switch req.Cmd {
		case "now":
			return map[string]any{
				"video_id": "abc123", "title": "Instant Crush",
				"artists": []string{"Daft Punk", "Julian Casablancas"}, "album": "Random Access Memories",
				"duration": 337.0, "position": 133.0, "paused": false, "volume": 80, "like": "like",
			}, nil
		case "status":
			return map[string]any{
				"state": "playing", "repeat": "off", "shuffle": true, "volume": 80, "muted": false,
				"queue_length": 3, "position_in_queue": 1,
			}, nil
		case "queue":
			return map[string]any{"current": 1, "items": []ytmusic.Track{
				{VideoID: "aaa", Title: "One", Artists: []ytmusic.Artist{{Name: "A"}}},
				{VideoID: "bbb", Title: "Two", Artists: []ytmusic.Artist{{Name: "B"}}},
			}}, nil
		}
		return nil, ipc.Faultf(ipc.CodeUnknownCommand, "unexpected %s", req.Cmd)
	})
	rtEnv := []string{"XDG_RUNTIME_DIR=" + rt}

	r := run(t, runOpts{env: rtEnv}, "now")
	if r.code != ExitOK {
		t.Fatalf("now exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"Instant Crush", "Daft Punk, Julian Casablancas", "Random Access Memories", "2:13 / 5:37", "like"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("now output missing %q:\n%s", want, r.stdout)
		}
	}
	r = run(t, runOpts{env: rtEnv}, "now", "--json")
	if r.code != ExitOK || !strings.Contains(r.stdout, `"video_id":"abc123"`) || !strings.Contains(r.stdout, `"position":133`) {
		t.Errorf("now --json = %d %q %q", r.code, r.stdout, r.stderr)
	}

	r = run(t, runOpts{env: rtEnv}, "status")
	if r.code != ExitOK {
		t.Fatalf("status exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"playing", "off", "on", "80", "2 / 3 tracks"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("status output missing %q:\n%s", want, r.stdout)
		}
	}
	r = run(t, runOpts{env: rtEnv}, "status", "--json")
	if r.code != ExitOK || !strings.Contains(r.stdout, `"queue_length":3`) {
		t.Errorf("status --json = %d %q %q", r.code, r.stdout, r.stderr)
	}

	r = run(t, runOpts{env: rtEnv}, "queue")
	if r.code != ExitOK {
		t.Fatalf("queue exit %d: %s", r.code, r.stderr)
	}
	for _, want := range []string{"One", "Two", "bbb"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("queue output missing %q:\n%s", want, r.stdout)
		}
	}
	r = run(t, runOpts{env: rtEnv}, "queue", "--json")
	if r.code != ExitOK || !strings.Contains(r.stdout, `"current":1`) || !strings.Contains(r.stdout, `"video_id":"bbb"`) {
		t.Errorf("queue --json = %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestQueueEditAndThemeReload(t *testing.T) {
	rec := &recorder{}
	rt := fakeTUI(t, rec.handle)
	rtEnv := []string{"XDG_RUNTIME_DIR=" + rt}
	r := run(t, runOpts{env: rtEnv}, "queue", "add", "aaa", "bbb")
	if r.code != ExitOK || !strings.Contains(r.stdout, "Added 2 tracks") {
		t.Errorf("queue add: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	if r := run(t, runOpts{env: rtEnv}, "queue", "clear"); r.code != ExitOK || !strings.Contains(r.stdout, "Queue cleared") {
		t.Errorf("queue clear: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	if r := run(t, runOpts{env: rtEnv}, "theme", "reload", "--json"); r.code != ExitOK || strings.TrimSpace(r.stdout) != `{"ok":true}` {
		t.Errorf("theme reload: exit %d out %q err %q", r.code, r.stdout, r.stderr)
	}
	calls := rec.calls()
	if len(calls) != 3 || calls[0].cmd != "queue_add" || calls[1].cmd != "queue_clear" || calls[2].cmd != "theme_reload" {
		t.Fatalf("calls = %+v", calls)
	}
	var a struct {
		IDs []string `json:"ids"`
	}
	if err := json.Unmarshal(calls[0].args, &a); err != nil || len(a.IDs) != 2 || a.IDs[0] != "aaa" || a.IDs[1] != "bbb" {
		t.Errorf("queue_add args %s = %+v (%v)", calls[0].args, a, err)
	}
}
