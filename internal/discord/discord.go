// Package discord is a minimal Discord Rich Presence client for the local IPC socket (a Unix socket on Linux/macOS,
// a named pipe on Windows). Frames are: uint32 opcode, uint32 length (little-endian), then JSON.
package discord

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/CptPakundo/MPRP/internal/pipe"
)

// The IPC protocol's limits: how many numbered endpoints Discord may be listening on, the size of a frame's header
// (opcode and body length), the largest body accepted, and how long Login waits when its caller names no time.
const (
	ipcSlots            = 10
	frameHeaderLen      = 8
	maxFrameBody        = 16 << 20
	defaultLoginTimeout = 6 * time.Second
)

// Opcodes of the IPC protocol.
const (
	opHandshake = 0
	opFrame     = 1
	opClose     = 2
	opPing      = 3
	opPong      = 4
)

// ErrRefused is Login's answer when Discord's connection is there but may not be opened: on Windows, Discord running as
// administrator while this program is not.
var ErrRefused = errors.New("Discord refused the connection: it is probably running as administrator. Start Discord normally, not as administrator")

// Error is an ERROR event answered by Discord.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// SocketPaths lists where Discord's IPC endpoint may be, in the order they are tried.
func SocketPaths() []string {
	return socketPaths(os.Getenv, runtime.GOOS)
}

func socketPaths(env func(string) string, goos string) []string {
	var out []string
	for i := 0; i < ipcSlots; i++ {
		if goos == "windows" {
			out = append(out, `\\?\pipe\discord-ipc-`+strconv.Itoa(i))
			continue
		}
		dir := "/tmp"
		for _, k := range []string{"XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP"} {
			if v := env(k); v != "" {
				dir = v
				break
			}
		}
		out = append(out, path.Join(dir, "discord-ipc-"+strconv.Itoa(i)))
		// Flatpak / Snap installs keep the socket in a subfolder
		if x := env("XDG_RUNTIME_DIR"); x != "" {
			out = append(out,
				path.Join(x, "app", "com.discordapp.Discord", "discord-ipc-"+strconv.Itoa(i)),
				path.Join(x, "snap.discord", "discord-ipc-"+strconv.Itoa(i)))
		}
	}
	return out
}

func encode(op uint32, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, frameHeaderLen+len(body))
	binary.LittleEndian.PutUint32(buf[0:], op)
	binary.LittleEndian.PutUint32(buf[4:], uint32(len(body)))
	copy(buf[frameHeaderLen:], body)
	return buf, nil
}

type reply struct {
	data json.RawMessage
	err  error
}

// Client is one connection to Discord.
type Client struct {
	paths []string
	// Dial, when set, replaces pipe.Dial (tests: an in-memory connection).
	Dial func(path string) (io.ReadWriteCloser, error)

	conn io.ReadWriteCloser
	wmu  sync.Mutex

	mu      sync.Mutex
	pending map[string]chan reply
	closed  bool
	gone    error // why Discord ended the connection, when it said so (an opClose frame)

	ready chan struct{}
	done  chan struct{}
	once  sync.Once
	nonce atomic.Uint64
}

// New makes a client that will look for Discord at the given paths (nil = the usual places).
func New(paths []string) *Client {
	if paths == nil {
		paths = SocketPaths()
	}
	return &Client{paths: paths, pending: map[string]chan reply{}, ready: make(chan struct{}), done: make(chan struct{})}
}

// Done is closed when the connection is gone.
func (c *Client) Done() <-chan struct{} { return c.done }

// Login connects and performs the handshake. It fails when Discord is not running or does not answer in time.
func (c *Client) Login(clientID string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = defaultLoginTimeout
	}
	var conn io.ReadWriteCloser
	refused := false
	dial := c.Dial
	if dial == nil {
		dial = pipe.Dial
	}
	for _, p := range c.paths {
		cn, err := dial(p)
		if err == nil {
			conn = cn
			break
		}
		refused = refused || errors.Is(err, os.ErrPermission)
	}
	if conn == nil && refused {
		return ErrRefused
	}
	if conn == nil {
		return errors.New("Discord is not running (no IPC socket found)")
	}
	c.conn = conn
	go c.readLoop()
	hs, _ := encode(opHandshake, map[string]any{"v": 1, "client_id": clientID})
	t := time.NewTimer(timeout)
	defer t.Stop()
	// The write is bounded like a request's: a Discord that accepted the connection but does not read would hold the
	// caller for good, and the engine would never try to connect again.
	wrote := make(chan error, 1)
	go func() { wrote <- c.write(hs) }()
	select {
	case err := <-wrote:
		if err != nil {
			c.Close()
			return err
		}
	case <-t.C:
		go c.Close()
		return errors.New("Discord did not take the handshake")
	}
	select {
	case <-c.ready:
		return nil
	case <-c.done:
		return c.goneErr("Discord closed the connection")
	case <-t.C:
		c.Close()
		return errors.New("Discord did not answer the handshake")
	}
}

func (c *Client) write(b []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.conn == nil {
		return errors.New("Not connected to Discord")
	}
	_, err := c.conn.Write(b)
	return err
}

func (c *Client) readLoop() {
	defer c.Close()
	head := make([]byte, frameHeaderLen)
	for {
		if _, err := io.ReadFull(c.conn, head); err != nil {
			return
		}
		op := binary.LittleEndian.Uint32(head[0:])
		n := binary.LittleEndian.Uint32(head[4:])
		if n > maxFrameBody {
			return
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(c.conn, body); err != nil {
			return
		}
		var data struct {
			Cmd   string          `json:"cmd"`
			Evt   string          `json:"evt"`
			Nonce string          `json:"nonce"`
			Data  json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(body, &data) // garbage is ignored
		switch op {
		case opPing:
			if pong, err := encode(opPong, json.RawMessage(orEmpty(body))); err == nil {
				_ = c.write(pong)
			}
		case opClose:
			c.setGone(body)
			return
		case opFrame:
			if data.Cmd == "DISPATCH" && data.Evt == "READY" {
				c.once.Do(func() { close(c.ready) })
				continue
			}
			if data.Nonce == "" {
				continue
			}
			c.mu.Lock()
			ch := c.pending[data.Nonce]
			delete(c.pending, data.Nonce)
			c.mu.Unlock()
			if ch == nil {
				continue
			}
			if data.Evt == "ERROR" {
				var e struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				}
				_ = json.Unmarshal(data.Data, &e)
				if e.Message == "" {
					e.Message = "Discord error"
				}
				ch <- reply{err: &Error{Code: e.Code, Message: e.Message}}
			} else {
				ch <- reply{data: data.Data}
			}
		}
	}
}

// setGone keeps what Discord said when it closed the connection (a frame with a code and a message), so the pending
// and the next calls can say why.
func (c *Client) setGone(body []byte) {
	var e struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e)
	msg := "Discord closed the connection"
	switch {
	case e.Message != "" && e.Code != 0:
		msg = fmt.Sprintf("%s: %s (%d)", msg, e.Message, e.Code)
	case e.Message != "":
		msg += ": " + e.Message
	case e.Code != 0:
		msg = fmt.Sprintf("%s (%d)", msg, e.Code)
	}
	c.mu.Lock()
	c.gone = errors.New(msg)
	c.mu.Unlock()
}

// goneErr is why the connection ended: what Discord said, or def.
func (c *Client) goneErr(def string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gone != nil {
		return c.gone
	}
	return errors.New(def)
}

func orEmpty(b []byte) []byte {
	if json.Valid(b) {
		return b
	}
	return []byte("{}")
}

// RequestTimeout is how long a request waits for Discord when its caller gives no time (shortened in tests).
var RequestTimeout = 10 * time.Second

// Request sends a command and waits for Discord's answer.
func (c *Client) Request(cmd string, args any, timeout time.Duration) (json.RawMessage, error) {
	if timeout <= 0 {
		timeout = RequestTimeout
	}
	c.mu.Lock()
	if c.closed || c.conn == nil {
		gone := c.gone
		c.mu.Unlock()
		if gone != nil {
			return nil, gone
		}
		return nil, errors.New("Not connected to Discord")
	}
	n := strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.FormatUint(c.nonce.Add(1), 36)
	ch := make(chan reply, 1)
	c.pending[n] = ch
	c.mu.Unlock()

	t := time.NewTimer(timeout)
	defer t.Stop()
	frame, err := encode(opFrame, map[string]any{"cmd": cmd, "args": args, "nonce": n})
	if err == nil {
		// The timeout covers the write too: a Discord that hangs without reading would otherwise block it for good.
		wrote := make(chan error, 1)
		go func() { wrote <- c.write(frame) }()
		select {
		case err = <-wrote:
		case <-t.C:
			go c.Close() // the connection is unusable; the next tick connects again
			err = errors.New("Discord did not take the request in time")
		}
	}
	if err != nil {
		c.mu.Lock()
		delete(c.pending, n)
		c.mu.Unlock()
		return nil, err
	}
	select {
	case r := <-ch:
		return r.data, r.err
	case <-t.C:
		c.mu.Lock()
		delete(c.pending, n)
		c.mu.Unlock()
		return nil, errors.New("Discord did not answer in time")
	case <-c.done:
		return nil, c.goneErr("Connection to Discord closed")
	}
}

// SetActivity shows an activity (any JSON-encodable value); pid is the process Discord ties it to.
func (c *Client) SetActivity(activity any) error {
	_, err := c.Request("SET_ACTIVITY", map[string]any{"pid": os.Getpid(), "activity": activity}, 0)
	return err
}

// ClearActivity removes the presence.
func (c *Client) ClearActivity() error {
	_, err := c.Request("SET_ACTIVITY", map[string]any{"pid": os.Getpid()}, 0)
	return err
}

// Close drops the connection (safe to call repeatedly, from any goroutine).
func (c *Client) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	gone := c.gone
	if gone == nil {
		gone = errors.New("Connection to Discord closed")
	}
	conn := c.conn
	pend := c.pending
	c.pending = map[string]chan reply{}
	c.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	for _, ch := range pend {
		ch <- reply{err: gone}
	}
	close(c.done)
}
