// Package ipc carries the local control protocol between the CLI and a running
// TUI (see docs/specs/06-cli-ipc.md).
//
// Wire format: newline-delimited JSON, one request per connection and one
// reply. Requests look like {"v":1,"id":"ab12","cmd":"seek","args":{"value":"+10"}};
// replies like {"v":1,"id":"ab12","ok":true,"data":{…}} or
// {"v":1,"id":"ab12","ok":false,"error":{"code":"not_playing","message":"…"}}.
//
// Only whitelisted commands are accepted, a message may not exceed MaxMessage
// bytes and a client waits ClientTimeout for its reply. The transport is the
// runtime-dir Unix socket (0600, dir 0700) or, on Windows, a named pipe locked
// to the current user; see net_unix.go and net_windows.go.
package ipc

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sort"
	"sync"
	"time"
)

const (
	// Version is the protocol version carried in every message.
	Version = 1
	// MaxMessage is the longest line accepted in either direction. 64 KiB
	// (the original's cap) was too small for a `queue` reply carrying full
	// track fields: 200 tracks exceed it (live, 2026-12-19), so replies
	// get 1 MiB.
	MaxMessage = 1 << 20
	// ClientTimeout bounds a client's wait for its reply.
	ClientTimeout = 5 * time.Second
)

// Error codes carried in a failed reply.
const (
	CodeBadRequest     = "bad_request"
	CodeUnknownCommand = "unknown_command"
	CodeNotPlaying     = "not_playing"
	CodeNotRunning     = "not_running"
	CodeInternal       = "internal"
)

// ErrNotRunning is returned by a client when no TUI answers on the socket.
var ErrNotRunning = errors.New("ytm-go is not running")

// commands is the whitelist accepted by the server. Keep it in sync with the
// IPC table in spec 06.
var commands = map[string]bool{
	"ping":         true,
	"play":         true,
	"pause":        true,
	"toggle":       true,
	"next":         true,
	"prev":         true,
	"seek":         true,
	"play_index":   true,
	"like":         true,
	"dislike":      true,
	"unlike":       true,
	"now":          true,
	"status":       true,
	"queue":        true,
	"queue_add":    true,
	"queue_clear":  true,
	"theme_reload": true,
}

// Known reports whether cmd may be sent over IPC.
func Known(cmd string) bool { return commands[cmd] }

// Commands returns the whitelisted command names, sorted.
func Commands() []string {
	out := make([]string, 0, len(commands))
	for c := range commands {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// Fault is a structured failure returned to the client.
type Fault struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f *Fault) Error() string { return f.Code + ": " + f.Message }

// Faultf builds a Fault with a formatted message.
func Faultf(code, format string, args ...any) *Fault {
	return &Fault{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Request is one CLI command for the TUI.
type Request struct {
	Version int             `json:"v"`
	ID      string          `json:"id"`
	Cmd     string          `json:"cmd"`
	Args    json.RawMessage `json:"args,omitempty"`
}

// Decode unmarshals the request arguments into v. Missing arguments are not an
// error; the handler decides whether they are required.
func (r Request) Decode(v any) error {
	if len(r.Args) == 0 || string(r.Args) == "null" {
		return nil
	}
	if err := json.Unmarshal(r.Args, v); err != nil {
		return Faultf(CodeBadRequest, "args for %s: %v", r.Cmd, err)
	}
	return nil
}

// Response is the TUI's answer to one Request.
type Response struct {
	Version int             `json:"v"`
	ID      string          `json:"id"`
	OK      bool            `json:"ok"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *Fault          `json:"error,omitempty"`
}

// Handler executes one whitelisted command. It must not block the UI: post the
// action to the event loop and return an acknowledgement. A *Fault is sent back
// as its code; any other error becomes CodeInternal.
type Handler func(ctx context.Context, req Request) (any, error)

// Server answers IPC requests from one listener. Create with NewServer and run
// Serve; always Close.
type Server struct {
	ln      net.Listener
	handler Handler
	log     *slog.Logger
	timeout time.Duration

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
	wg     sync.WaitGroup
}

// NewServer wraps ln. handler may be nil (every command then fails with
// CodeInternal); a nil logger is discarded.
func NewServer(ln net.Listener, handler Handler, log *slog.Logger) *Server {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Server{
		ln:      ln,
		handler: handler,
		log:     log,
		timeout: ClientTimeout,
		conns:   map[net.Conn]struct{}{},
	}
}

// Addr is the listener address, useful in tests and diagnostics.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// Serve accepts connections until Close. It returns nil after a Close.
func (s *Server) Serve() error {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if s.isClosed() || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("ipc accept: %w", err)
		}
		if !s.track(conn) {
			_ = conn.Close()
			return nil
		}
		s.wg.Add(1)
		go s.serveConn(conn)
	}
}

func (s *Server) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// track registers a connection, reporting false once the server is closed.
func (s *Server) track(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conns[conn] = struct{}{}
	return true
}

func (s *Server) untrack(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

// serveConn reads one request, answers it and closes the connection.
func (s *Server) serveConn(conn net.Conn) {
	defer s.wg.Done()
	defer s.untrack(conn)
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(s.timeout))
	br := bufio.NewReaderSize(conn, MaxMessage+1)
	line, err := readMessage(br)
	if err == nil {
		// Re-arm: the handler may take a while and the reply should still land.
		_ = conn.SetWriteDeadline(time.Now().Add(s.timeout))
		err = s.writeResponse(conn, line)
	}
	if err != nil {
		s.log.Debug("ipc connection closed", "err", err)
	}
}

// writeResponse decodes one request line, runs the handler and writes the reply.
func (s *Server) writeResponse(conn net.Conn, line []byte) error {
	resp := s.handle(line)
	out, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("encode ipc response: %w", err)
	}
	_, err = conn.Write(append(out, '\n'))
	return err
}

// handle turns one request line into a reply. It never returns a nil Response.
func (s *Server) handle(line []byte) Response {
	var req Request
	if err := json.Unmarshal(line, &req); err != nil {
		return failed("", Faultf(CodeBadRequest, "malformed JSON: %v", err))
	}
	if req.Version != Version {
		return failed(req.ID, Faultf(CodeBadRequest, "unsupported protocol version %d", req.Version))
	}
	if !Known(req.Cmd) {
		return failed(req.ID, Faultf(CodeUnknownCommand, "unknown command %q", req.Cmd))
	}
	if s.handler == nil {
		return failed(req.ID, Faultf(CodeInternal, "no handler"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	data, err := s.handler(ctx, req)
	if err != nil {
		return failed(req.ID, faultOf(req.Cmd, err))
	}
	resp := Response{Version: Version, ID: req.ID, OK: true}
	if data != nil {
		raw, merr := json.Marshal(data)
		if merr != nil {
			return failed(req.ID, Faultf(CodeInternal, "encode %s data: %v", req.Cmd, merr))
		}
		resp.Data = raw
	}
	return resp
}

// faultOf maps a handler error to the wire representation.
func faultOf(cmd string, err error) *Fault {
	var f *Fault
	if errors.As(err, &f) {
		return f
	}
	return Faultf(CodeInternal, "%s: %v", cmd, err)
}

func failed(id string, f *Fault) Response {
	return Response{Version: Version, ID: id, Error: f}
}

// readMessage reads one newline-terminated request, rejecting empty and
// oversized lines.
func readMessage(br *bufio.Reader) ([]byte, error) {
	line, err := br.ReadSlice('\n')
	switch {
	case errors.Is(err, bufio.ErrBufferFull):
		return nil, fmt.Errorf("ipc message exceeds %d bytes", MaxMessage)
	case errors.Is(err, io.EOF):
		return nil, fmt.Errorf("ipc client closed before sending a request: %w", err)
	case err != nil:
		return nil, fmt.Errorf("ipc read: %w", err)
	}
	line = line[:len(line)-1] // drop '\n'
	if len(line) == 0 {
		return nil, errors.New("ipc empty request")
	}
	return line, nil
}

// Close stops accepting, closes live connections and waits for them.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()

	err := s.ln.Close()
	for _, c := range conns {
		_ = c.Close()
	}
	s.wg.Wait()
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

// Client is a CLI-side connection. Create with Dial and call Close.
type Client struct {
	conn    net.Conn
	timeout time.Duration
}

// Dial connects to the TUI socket at path. The error wraps ErrNotRunning when
// nothing answers.
func Dial(ctx context.Context, path string) (*Client, error) {
	conn, err := dial(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotRunning, err)
	}
	return &Client{conn: conn, timeout: ClientTimeout}, nil
}

// Call sends cmd with args (marshalled as JSON; nil means no arguments) and
// returns the reply data. A failed reply is returned as *Fault.
func (c *Client) Call(ctx context.Context, cmd string, args any) (json.RawMessage, error) {
	if !Known(cmd) {
		return nil, Faultf(CodeUnknownCommand, "unknown command %q", cmd)
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	req := Request{Version: Version, ID: id, Cmd: cmd}
	if args != nil {
		raw, merr := json.Marshal(args)
		if merr != nil {
			return nil, fmt.Errorf("encode %s args: %w", cmd, merr)
		}
		req.Args = raw
	}
	line, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("encode %s request: %w", cmd, err)
	}
	if len(line)+1 > MaxMessage {
		return nil, Faultf(CodeBadRequest, "%s request exceeds %d bytes", cmd, MaxMessage)
	}

	deadline := time.Now().Add(c.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.conn.SetDeadline(deadline)
	if _, err := c.conn.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("ipc write %s: %w", cmd, err)
	}

	br := bufio.NewReaderSize(c.conn, MaxMessage+1)
	reply, err := readMessage(br)
	if err != nil {
		if isTimeout(err) {
			return nil, fmt.Errorf("ipc %s: no reply within %s", cmd, c.timeout)
		}
		return nil, fmt.Errorf("ipc read %s: %w", cmd, err)
	}
	var resp Response
	if err := json.Unmarshal(reply, &resp); err != nil {
		return nil, fmt.Errorf("ipc decode %s reply: %w", cmd, err)
	}
	if resp.ID != id {
		return nil, fmt.Errorf("ipc %s: reply id %q does not match request %q", cmd, resp.ID, id)
	}
	if !resp.OK {
		if resp.Error == nil {
			return nil, Faultf(CodeInternal, "%s failed without an error", cmd)
		}
		return nil, resp.Error
	}
	return resp.Data, nil
}

// Ping checks that the peer is the ytm-go TUI.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.Call(ctx, "ping", nil)
	return err
}

// Close closes the connection.
func (c *Client) Close() error { return c.conn.Close() }

// newID returns a short random request id.
func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("ipc request id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// isTimeout reports whether err is a deadline expiry from the net package.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
