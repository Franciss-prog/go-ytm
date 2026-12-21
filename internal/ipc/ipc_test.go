package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// testPath returns a socket path (or pipe name on Windows) unique per test.
func testPath(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return fmt.Sprintf(`\\.\pipe\ytm-go-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	}
	return filepath.Join(t.TempDir(), "ipc.sock")
}

// startServer runs a server with h and returns it with its socket path.
func startServer(t *testing.T, h Handler) (*Server, string) {
	t.Helper()
	path := testPath(t)
	ln, err := Listen(context.Background(), path)
	if err != nil {
		t.Fatalf("Listen(%s): %v", path, err)
	}
	srv := NewServer(ln, h, nil)
	done := make(chan error, 1)
	go func() { done <- srv.Serve() }()
	t.Cleanup(func() {
		if err := srv.Close(); err != nil {
			t.Errorf("Server.Close: %v", err)
		}
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return srv, path
}

func dialTest(t *testing.T, path string) *Client {
	t.Helper()
	c, err := Dial(context.Background(), path)
	if err != nil {
		t.Fatalf("Dial(%s): %v", path, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestRoundTrip(t *testing.T) {
	var got Request
	_, path := startServer(t, func(_ context.Context, req Request) (any, error) {
		got = req
		var args struct {
			Value string `json:"value"`
		}
		if err := req.Decode(&args); err != nil {
			return nil, err
		}
		return map[string]any{"position": 12.5, "echo": args.Value}, nil
	})
	c := dialTest(t, path)

	raw, err := c.Call(context.Background(), "seek", map[string]string{"value": "+10"})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if got.Cmd != "seek" || got.Version != Version || got.ID == "" {
		t.Fatalf("handler saw %+v", got)
	}
	var out struct {
		Position float64 `json:"position"`
		Echo     string  `json:"echo"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode data %s: %v", raw, err)
	}
	if out.Position != 12.5 || out.Echo != "+10" {
		t.Fatalf("data = %+v", out)
	}
}

func TestPingWithoutArgs(t *testing.T) {
	var sawArgs int
	_, path := startServer(t, func(_ context.Context, req Request) (any, error) {
		sawArgs = len(req.Args)
		return nil, nil
	})
	c := dialTest(t, path)
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if sawArgs != 0 {
		t.Fatalf("ping carried %d argument bytes", sawArgs)
	}
}

func TestNilDataIsOmitted(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) { return nil, nil })
	c := dialTest(t, path)
	raw, err := c.Call(context.Background(), "play", nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if raw != nil {
		t.Fatalf("data = %s, want none", raw)
	}
}

func TestHandlerFaultKeepsCode(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) {
		return nil, Faultf(CodeNotPlaying, "nothing is playing")
	})
	c := dialTest(t, path)

	_, err := c.Call(context.Background(), "toggle", nil)
	var f *Fault
	if !errors.As(err, &f) {
		t.Fatalf("err = %v, want *Fault", err)
	}
	if f.Code != CodeNotPlaying || f.Message != "nothing is playing" {
		t.Fatalf("fault = %+v", f)
	}
}

func TestHandlerErrorBecomesInternal(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) {
		return nil, errors.New("boom")
	})
	c := dialTest(t, path)

	_, err := c.Call(context.Background(), "status", nil)
	var f *Fault
	if !errors.As(err, &f) || f.Code != CodeInternal {
		t.Fatalf("err = %v, want internal fault", err)
	}
	if !strings.Contains(f.Message, "boom") {
		t.Fatalf("message = %q", f.Message)
	}
}

func TestClientRejectsUnknownCommand(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) {
		t.Error("handler called for an unknown command")
		return nil, nil
	})
	c := dialTest(t, path)

	_, err := c.Call(context.Background(), "rm -rf", nil)
	var f *Fault
	if !errors.As(err, &f) || f.Code != CodeUnknownCommand {
		t.Fatalf("err = %v, want unknown_command", err)
	}
}

// rawConn opens a bare connection so tests can send bytes a Client never would.
func rawConn(t *testing.T, path string) net.Conn {
	t.Helper()
	conn, err := dial(context.Background(), path)
	if err != nil {
		t.Fatalf("dial raw: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readReply(t *testing.T, conn net.Conn) Response {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, MaxMessage+1)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read reply: %v", err)
	}
	var resp Response
	if err := json.Unmarshal(buf[:n], &resp); err != nil {
		t.Fatalf("decode reply %q: %v", buf[:n], err)
	}
	return resp
}

func TestServerRejectsUnknownCommand(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) {
		t.Error("handler called for an unknown command")
		return nil, nil
	})
	conn := rawConn(t, path)
	if _, err := conn.Write([]byte(`{"v":1,"id":"x","cmd":"shutdown"}` + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	resp := readReply(t, conn)
	if resp.OK || resp.Error == nil || resp.Error.Code != CodeUnknownCommand || resp.ID != "x" {
		t.Fatalf("reply = %+v", resp)
	}
}

func TestServerRejectsMalformedJSON(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) { return nil, nil })
	conn := rawConn(t, path)
	if _, err := conn.Write([]byte("{not json}\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	resp := readReply(t, conn)
	if resp.OK || resp.Error == nil || resp.Error.Code != CodeBadRequest {
		t.Fatalf("reply = %+v", resp)
	}
}

func TestServerRejectsWrongVersion(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) { return nil, nil })
	conn := rawConn(t, path)
	if _, err := conn.Write([]byte(`{"v":99,"id":"y","cmd":"ping"}` + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	resp := readReply(t, conn)
	if resp.OK || resp.Error == nil || resp.Error.Code != CodeBadRequest || resp.ID != "y" {
		t.Fatalf("reply = %+v", resp)
	}
}

func TestOversizeRequestIsRejected(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) {
		t.Error("handler called for an oversized request")
		return nil, nil
	})
	conn := rawConn(t, path)
	big := make([]byte, MaxMessage+16)
	for i := range big {
		big[i] = 'x'
	}
	big[len(big)-1] = '\n'
	if _, err := conn.Write(big); err != nil {
		t.Fatalf("write: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatalf("server answered an oversized request with %d bytes", n)
	}
}

func TestEmptyLineIsRejected(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) { return nil, nil })
	conn := rawConn(t, path)
	if _, err := conn.Write([]byte("\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatalf("server answered an empty request with %d bytes", n)
	}
}

func TestDialWithoutServerIsNotRunning(t *testing.T) {
	path := testPath(t)
	_, err := Dial(context.Background(), path)
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
}

func TestListenRefusesLiveSocket(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) { return nil, nil })
	ln, err := Listen(context.Background(), path)
	if err == nil {
		_ = ln.Close()
		t.Fatal("second Listen succeeded on a live socket")
	}
	if !strings.Contains(err.Error(), "in use") {
		t.Fatalf("err = %v, want an in-use message", err)
	}
}

func TestListenRemovesStaleSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("named pipes leave nothing stale")
	}
	path := testPath(t)
	if err := os.WriteFile(path, []byte("stale"), 0o600); err != nil {
		t.Fatalf("seed stale socket: %v", err)
	}
	ln, err := Listen(context.Background(), path)
	if err != nil {
		t.Fatalf("Listen over stale socket: %v", err)
	}
	defer ln.Close()
	if fi, err := os.Stat(path); err != nil {
		t.Fatalf("stat socket: %v", err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %v, want 0600", fi.Mode().Perm())
	}
}

func TestConcurrentClients(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]bool{}
	_, path := startServer(t, func(_ context.Context, req Request) (any, error) {
		mu.Lock()
		seen[req.ID] = true
		mu.Unlock()
		return map[string]bool{"ok": true}, nil
	})

	const n = 16
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := Dial(context.Background(), path)
			if err != nil {
				errs <- err
				return
			}
			defer c.Close()
			if _, err := c.Call(context.Background(), "status", nil); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent call: %v", err)
	}
	if len(seen) != n {
		t.Fatalf("server saw %d distinct ids, want %d", len(seen), n)
	}
}

func TestClientTimeout(t *testing.T) {
	_, path := startServer(t, func(context.Context, Request) (any, error) {
		time.Sleep(300 * time.Millisecond)
		return map[string]bool{"ok": true}, nil
	})
	c := dialTest(t, path)
	c.timeout = 50 * time.Millisecond

	_, err := c.Call(context.Background(), "status", nil)
	if err == nil {
		t.Fatal("Call returned no error for a silent server")
	}
	if !strings.Contains(err.Error(), "no reply") {
		t.Fatalf("err = %v, want a no-reply timeout", err)
	}
}

func TestRequestDecode(t *testing.T) {
	var args struct {
		Value string `json:"value"`
	}
	req := Request{Cmd: "seek"}
	if err := req.Decode(&args); err != nil {
		t.Fatalf("missing args: %v", err)
	}
	req.Args = json.RawMessage(`{"value":"-5"}`)
	if err := req.Decode(&args); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if args.Value != "-5" {
		t.Fatalf("value = %q", args.Value)
	}
	req.Args = json.RawMessage(`{"value":5}`)
	err := req.Decode(&args)
	var f *Fault
	if !errors.As(err, &f) || f.Code != CodeBadRequest {
		t.Fatalf("err = %v, want bad_request", err)
	}
}

func TestCommandsWhitelist(t *testing.T) {
	got := Commands()
	if len(got) != len(commands) {
		t.Fatalf("Commands() has %d entries, map has %d", len(got), len(commands))
	}
	for _, c := range []string{"ping", "play", "seek", "toggle", "theme_reload", "queue_add"} {
		if !Known(c) {
			t.Errorf("Known(%q) = false", c)
		}
	}
	if Known("exec") {
		t.Error("Known(exec) = true")
	}
}
