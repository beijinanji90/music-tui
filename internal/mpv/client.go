// Package mpv drives a mpv subprocess over its JSON IPC (Unix socket).
//
// mpv is started with --input-ipc-server and left idle; every command is a
// single JSON line with a request_id, and every response/event comes back as
// one JSON line on the same connection.
package mpv

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultVolume is the volume mpv starts with; the UI mirrors this value.
const DefaultVolume = 80

const (
	requestTimeout = 3 * time.Second
	startupTimeout = 5 * time.Second
)

var (
	ErrClosed  = errors.New("mpv: client closed")
	ErrTimeout = errors.New("mpv: command timed out")
)

// Event is an asynchronous message pushed by mpv (property-change, end-file…).
type Event struct {
	Kind   string          // "property-change" | "end-file" | "file-loaded" | ...
	ObsID  int64           // observation id, for property-change
	Name   string          // property name, for property-change
	Reason string          // end-file reason: "eof", "error", "stop", "quit", "redirect"
	Data   json.RawMessage // raw payload
}

type wire struct {
	Event     string          `json:"event"`
	RequestID *int64          `json:"request_id"`
	Error     string          `json:"error"`
	Data      json.RawMessage `json:"data"`
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	Reason    string          `json:"reason"`
}

// Client is a running mpv subprocess plus its IPC connection.
type Client struct {
	cmd  *exec.Cmd
	conn net.Conn
	sock string
	errb *safeBuf

	mu      sync.Mutex // guards pending and closed state checks
	wmu     sync.Mutex // serialises writes to conn
	nextID  atomic.Int64
	pending map[int64]chan wire
	Events  chan Event
	done    chan struct{}
	once    sync.Once
}

type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Start launches mpv with the IPC socket enabled and connects to it.
// extra arguments are appended to the mpv command line (useful for tests,
// e.g. "--ao=null").
func Start(bin string, extra ...string) (*Client, error) {
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("music-tui-%d.sock", os.Getpid()))
	_ = os.Remove(sock)

	args := []string{
		"--idle=yes",
		"--no-video",
		"--no-terminal",
		"--no-config",
		"--input-default-bindings=no",
		"--input-ipc-server=" + sock,
		fmt.Sprintf("--volume=%d", DefaultVolume),
	}
	args = append(args, extra...)

	cmd := exec.Command(bin, args...)
	errb := &safeBuf{}
	cmd.Stderr = errb
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 mpv: %w", err)
	}

	c := &Client{
		cmd:     cmd,
		sock:    sock,
		errb:    errb,
		pending: make(map[int64]chan wire),
		Events:  make(chan Event, 256),
		done:    make(chan struct{}),
	}

	// Wait until mpv has created the socket.
	deadline := time.Now().Add(startupTimeout)
	var conn net.Conn
	for {
		var err error
		conn, err = net.Dial("unix", sock)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
			msg := strings.TrimSpace(errb.String())
			if msg != "" {
				return nil, fmt.Errorf("mpv 未就绪: %s", msg)
			}
			return nil, errors.New("mpv 未就绪: 连接 IPC socket 超时")
		}
		time.Sleep(30 * time.Millisecond)
	}

	c.conn = conn
	go c.readLoop()
	return c, nil
}

// Close asks mpv to quit, waits for it to exit, then removes the socket.
func (c *Client) Close() {
	_, _ = c.Request("quit")
	c.shutdown()
	_ = c.conn.Close()

	exited := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(exited)
	}()
	select {
	case <-exited:
	case <-time.After(time.Second):
		_ = c.cmd.Process.Kill()
		<-exited
	}
	_ = os.Remove(c.sock)
}

func (c *Client) shutdown() {
	c.once.Do(func() { close(c.done) })
}

func (c *Client) readLoop() {
	defer c.shutdown()

	sc := bufio.NewScanner(c.conn)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var w wire
		if err := json.Unmarshal(sc.Bytes(), &w); err != nil {
			continue
		}
		if w.Event != "" {
			ev := Event{Kind: w.Event, ObsID: w.ID, Name: w.Name, Reason: w.Reason, Data: w.Data}
			select {
			case c.Events <- ev:
			case <-c.done:
				return
			}
			continue
		}
		if w.RequestID != nil {
			c.mu.Lock()
			ch := c.pending[*w.RequestID]
			delete(c.pending, *w.RequestID)
			c.mu.Unlock()
			if ch != nil {
				ch <- w
			}
		}
	}
}

// Request sends one command and waits for the matching response.
// args are the elements of the JSON "command" array, e.g. "loadfile", path, "replace".
func (c *Client) Request(args ...any) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	ch := make(chan wire, 1)

	c.mu.Lock()
	select {
	case <-c.done:
		c.mu.Unlock()
		return nil, ErrClosed
	default:
	}
	c.pending[id] = ch
	c.mu.Unlock()

	b, err := json.Marshal(map[string]any{"command": args, "request_id": id})
	if err != nil {
		c.dropPending(id)
		return nil, err
	}
	b = append(b, '\n')

	c.wmu.Lock()
	_, werr := c.conn.Write(b)
	c.wmu.Unlock()
	if werr != nil {
		c.dropPending(id)
		return nil, werr
	}

	select {
	case w := <-ch:
		if w.Error != "" && w.Error != "success" {
			return w.Data, fmt.Errorf("mpv: %s", w.Error)
		}
		return w.Data, nil
	case <-c.done:
		return nil, ErrClosed
	case <-time.After(requestTimeout):
		c.dropPending(id)
		return nil, ErrTimeout
	}
}

func (c *Client) dropPending(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// LoadFile replaces the current playlist entry and starts playing path.
func (c *Client) LoadFile(path string) error {
	_, err := c.Request("loadfile", path, "replace")
	return err
}

// SetPause sets mpv's pause property.
func (c *Client) SetPause(pause bool) error {
	_, err := c.Request("set_property", "pause", pause)
	return err
}

// SetVolume sets the volume (0–100).
func (c *Client) SetVolume(vol int) error {
	_, err := c.Request("set_property", "volume", vol)
	return err
}

// SeekRelative seeks by delta seconds (negative = backwards).
func (c *Client) SeekRelative(delta float64) error {
	_, err := c.Request("seek", delta, "relative")
	return err
}

// SeekAbsolute seeks to an absolute position in seconds.
func (c *Client) SeekAbsolute(sec float64) error {
	_, err := c.Request("seek", sec, "absolute")
	return err
}

// GetFloat reads a numeric property. ok is false when the property is not
// available right now (idle: mpv answers "property unavailable" or null).
func (c *Client) GetFloat(prop string) (val float64, ok bool, err error) {
	raw, err := c.Request("get_property", prop)
	if err != nil {
		if strings.Contains(err.Error(), "property unavailable") {
			return 0, false, nil
		}
		return 0, false, err
	}
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return 0, false, nil
	}
	if err := json.Unmarshal(raw, &val); err != nil {
		return 0, false, err
	}
	return val, true, nil
}
