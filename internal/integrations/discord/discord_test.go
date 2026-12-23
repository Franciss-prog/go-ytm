package discord

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// fakeIPC is a minimal Discord IPC server: it answers the handshake and
// echoes each SET_ACTIVITY nonce.
type fakeIPC struct {
	path     string
	ln       net.Listener
	received chan map[string]any
}

func newFakeIPC(t *testing.T) *fakeIPC {
	t.Helper()
	path := filepath.Join(t.TempDir(), "discord-ipc-0")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	f := &fakeIPC{path: path, ln: ln, received: make(chan map[string]any, 8)}
	t.Cleanup(func() { _ = ln.Close() })
	go f.serve()
	return f
}

// opts points the client at the fake socket on every platform: the default
// transport is a Windows named pipe, which no test can create.
func (f *fakeIPC) opts() Options {
	return Options{
		Paths: []string{f.path},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", f.path)
		},
	}
}

func (f *fakeIPC) serve() {
	for {
		c, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.conn(c)
	}
}

func (f *fakeIPC) conn(c net.Conn) {
	defer c.Close()
	op, _, err := readFrame(c)
	if err != nil || op != opHandshake {
		return
	}
	reply, _ := json.Marshal(map[string]any{"cmd": "DISPATCH", "evt": "READY", "data": map[string]any{}})
	if writeFrame(c, opFrame, reply) != nil {
		return
	}
	for {
		op, data, err := readFrame(c)
		if err != nil {
			return
		}
		if op == opPing {
			_ = writeFrame(c, opPong, data)
			continue
		}
		var req map[string]any
		if json.Unmarshal(data, &req) != nil {
			return
		}
		f.received <- req
		nonce, _ := req["nonce"].(string)
		out, _ := json.Marshal(map[string]any{
			"cmd": "SET_ACTIVITY", "nonce": nonce,
			"data": map[string]any{"name": "YouTube Music"},
		})
		if writeFrame(c, opFrame, out) != nil {
			return
		}
	}
}

func TestOpenUnavailable(t *testing.T) {
	_, err := Open(context.Background(), Options{Paths: []string{filepath.Join(t.TempDir(), "missing")}})
	if err == nil {
		t.Fatal("want error when no socket exists")
	}
}

func TestUpdateAndClear(t *testing.T) {
	f := newFakeIPC(t)
	c, err := Open(context.Background(), f.opts())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Update(ctx, Presence{
		Details: "Song", State: "Artist", LargeImage: "https://art", LargeText: "Album",
		Start: 100, End: 200,
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	req := <-f.received
	if req["cmd"] != "SET_ACTIVITY" {
		t.Fatalf("cmd = %v", req["cmd"])
	}
	args, _ := req["args"].(map[string]any)
	act, _ := args["activity"].(map[string]any)
	if act["details"] != "Song" || act["state"] != "Artist" || act["type"] != float64(2) {
		t.Fatalf("activity = %v", act)
	}
	ts, _ := act["timestamps"].(map[string]any)
	if ts["start"] != float64(100) || ts["end"] != float64(200) {
		t.Fatalf("timestamps = %v", ts)
	}
	assets, _ := act["assets"].(map[string]any)
	if assets["large_image"] != "https://art" || assets["large_text"] != "Album" {
		t.Fatalf("assets = %v", assets)
	}

	if err := c.Clear(ctx); err != nil {
		t.Fatalf("clear: %v", err)
	}
	req = <-f.received
	args, _ = req["args"].(map[string]any)
	if v, ok := args["activity"]; !ok || v != nil {
		t.Fatalf("clear activity = %v (present %v)", v, ok)
	}
}

func TestDefaultClientID(t *testing.T) {
	f := newFakeIPC(t)
	c, err := Open(context.Background(), f.opts())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()
	if c.clientID != DefaultClientID {
		t.Fatalf("clientID = %q", c.clientID)
	}
}
