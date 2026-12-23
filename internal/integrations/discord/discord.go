// Package discord is a small Discord Rich Presence client speaking the local
// IPC protocol: framed JSON over a Unix socket or Windows named pipe.
package discord

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// DefaultClientID is the bundled "YouTube Music" Rich Presence application.
const DefaultClientID = "1517429270115258490"

// ErrUnavailable reports that no running Discord IPC socket could be dialled.
var ErrUnavailable = errors.New("discord is not running")

const (
	opHandshake = 0
	opFrame     = 1
	opClose     = 2
	opPing      = 3
	opPong      = 4

	maxFrame = 1 << 20
)

// Presence is the activity shown in Discord.
type Presence struct {
	Details    string
	State      string
	LargeImage string
	LargeText  string
	Start      int64 // unix seconds
	End        int64 // unix seconds; 0 omits the end timestamp
}

// Options configures a Client. Zero values pick the platform defaults.
type Options struct {
	ClientID string
	Log      *slog.Logger
	PID      int
	Timeout  time.Duration
	// Dial and Paths are replaced in tests.
	Dial  func(context.Context, string) (net.Conn, error)
	Paths []string
}

// Client owns one Discord IPC connection. Update and Clear reconnect once
// after a broken pipe.
type Client struct {
	clientID string
	pid      int
	timeout  time.Duration
	dial     func(context.Context, string) (net.Conn, error)
	paths    []string

	mu    sync.Mutex
	conn  net.Conn
	nonce uint64
}

// Open dials the first Discord IPC socket and performs the handshake.
func Open(ctx context.Context, o Options) (*Client, error) {
	c := &Client{
		clientID: strings.TrimSpace(o.ClientID),
		pid:      o.PID,
		timeout:  o.Timeout,
		dial:     o.Dial,
		paths:    o.Paths,
	}
	if c.clientID == "" {
		c.clientID = DefaultClientID
	}
	if c.pid == 0 {
		c.pid = os.Getpid()
	}
	if c.timeout <= 0 {
		c.timeout = 5 * time.Second
	}
	if c.dial == nil {
		c.dial = defaultDial
	}
	if len(c.paths) == 0 {
		c.paths = defaultPaths()
	}
	if err := c.connect(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) connect(ctx context.Context) error {
	var lastErr error
	for _, path := range c.paths {
		conn, err := c.dial(ctx, path)
		if err != nil {
			lastErr = err
			continue
		}
		c.conn = conn
		if err := c.handshake(ctx); err != nil {
			_ = conn.Close()
			c.conn = nil
			lastErr = err
			continue
		}
		return nil
	}
	if lastErr == nil {
		lastErr = ErrUnavailable
	}
	return fmt.Errorf("discord: %w", lastErr)
}

func (c *Client) setDeadline(ctx context.Context) {
	d := time.Now().Add(c.timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(d) {
		d = dl
	}
	_ = c.conn.SetDeadline(d)
}

func (c *Client) handshake(ctx context.Context) error {
	c.setDeadline(ctx)
	if err := c.writeJSON(opHandshake, map[string]any{"v": 1, "client_id": c.clientID}); err != nil {
		return err
	}
	for {
		op, data, err := readFrame(c.conn)
		if err != nil {
			return fmt.Errorf("discord: handshake read: %w", err)
		}
		switch op {
		case opPing:
			if err := writeFrame(c.conn, opPong, data); err != nil {
				return err
			}
			continue
		case opFrame:
			var r struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return fmt.Errorf("discord: handshake decode: %w", err)
			}
			if r.Code != 0 || r.Message != "" {
				return fmt.Errorf("discord: handshake error %d: %s", r.Code, r.Message)
			}
			return nil
		default:
			return fmt.Errorf("discord: handshake: unexpected opcode %d", op)
		}
	}
}

func (c *Client) writeJSON(op uint32, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("discord: encode: %w", err)
	}
	return writeFrame(c.conn, op, data)
}

func (c *Client) request(ctx context.Context, nonce string, payload map[string]any) error {
	c.setDeadline(ctx)
	if err := c.writeJSON(opFrame, payload); err != nil {
		return fmt.Errorf("discord: write: %w", err)
	}
	for {
		op, data, err := readFrame(c.conn)
		if err != nil {
			return fmt.Errorf("discord: read: %w", err)
		}
		switch op {
		case opPing:
			if err := writeFrame(c.conn, opPong, data); err != nil {
				return fmt.Errorf("discord: pong: %w", err)
			}
		case opPong:
			continue
		case opClose:
			return errors.New("discord: connection closed")
		case opFrame:
			var r struct {
				Cmd     string `json:"cmd"`
				Evt     string `json:"evt"`
				Nonce   string `json:"nonce"`
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(data, &r); err != nil {
				return fmt.Errorf("discord: decode reply: %w", err)
			}
			if r.Code != 0 || r.Message != "" {
				return fmt.Errorf("discord: error %d: %s", r.Code, r.Message)
			}
			if r.Nonce != "" && r.Nonce != nonce {
				continue // event for another activity
			}
			if r.Cmd == "SET_ACTIVITY" || r.Evt == "" {
				return nil
			}
		default:
			return fmt.Errorf("discord: unexpected opcode %d", op)
		}
	}
}

func (c *Client) withRetry(ctx context.Context, nonce string, payload map[string]any) error {
	if c.conn == nil {
		if err := c.connect(ctx); err != nil {
			return err
		}
	}
	err := c.request(ctx, nonce, payload)
	if err == nil {
		return nil
	}
	c.closeConn()
	if cerr := c.connect(ctx); cerr != nil {
		return fmt.Errorf("discord: %w (reconnect: %w)", err, cerr)
	}
	if err := c.request(ctx, nonce, payload); err != nil {
		c.closeConn()
		return err
	}
	return nil
}

// Update publishes the current track.
func (c *Client) Update(ctx context.Context, p Presence) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nonce++
	nonce := fmt.Sprintf("%d", c.nonce)
	act := map[string]any{
		"type":     2, // Listening
		"details":  p.Details,
		"state":    p.State,
		"instance": true,
	}
	if p.Start != 0 || p.End != 0 {
		ts := map[string]any{}
		if p.Start != 0 {
			ts["start"] = p.Start
		}
		if p.End != 0 {
			ts["end"] = p.End
		}
		act["timestamps"] = ts
	}
	assets := map[string]any{}
	if p.LargeImage != "" {
		assets["large_image"] = p.LargeImage
	}
	if p.LargeText != "" {
		assets["large_text"] = p.LargeText
	}
	if len(assets) > 0 {
		act["assets"] = assets
	}
	payload := map[string]any{
		"cmd":   "SET_ACTIVITY",
		"args":  map[string]any{"pid": c.pid, "activity": act},
		"nonce": nonce,
	}
	return c.withRetry(ctx, nonce, payload)
}

// Clear removes the presence.
func (c *Client) Clear(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nonce++
	nonce := fmt.Sprintf("%d", c.nonce)
	payload := map[string]any{
		"cmd":   "SET_ACTIVITY",
		"args":  map[string]any{"pid": c.pid, "activity": nil},
		"nonce": nonce,
	}
	return c.withRetry(ctx, nonce, payload)
}

// Close closes the IPC connection.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	conn := c.conn
	c.conn = nil
	if conn == nil {
		return nil
	}
	return conn.Close()
}

func (c *Client) closeConn() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func writeFrame(w io.Writer, op uint32, payload []byte) error {
	if len(payload) > maxFrame {
		return fmt.Errorf("discord: frame too large (%d bytes)", len(payload))
	}
	buf := make([]byte, 8+len(payload))
	binary.LittleEndian.PutUint32(buf[0:4], op)
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(payload)))
	copy(buf[8:], payload)
	for len(buf) > 0 {
		n, err := w.Write(buf)
		if err != nil {
			return err
		}
		buf = buf[n:]
	}
	return nil
}

func readFrame(r io.Reader) (uint32, []byte, error) {
	var hdr [8]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := binary.LittleEndian.Uint32(hdr[0:4])
	length := binary.LittleEndian.Uint32(hdr[4:8])
	if length > maxFrame {
		return 0, nil, fmt.Errorf("discord: frame too large (%d bytes)", length)
	}
	data := make([]byte, length)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, err
	}
	return op, data, nil
}
