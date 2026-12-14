package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Opcodes of the frames on Discord's IPC socket. Each frame is the opcode and
// the payload's length (two little-endian uint32), then the JSON payload.
const (
	opHandshake = 0
	opFrame     = 1
	opClose     = 2
	opPing      = 3
	opPong      = 4
)

const maxFrame = 1 << 20

type request struct {
	Cmd   string `json:"cmd"`
	Args  any    `json:"args"`
	Evt   string `json:"evt,omitempty"`
	Nonce string `json:"nonce"`
}

type response struct {
	Cmd   string          `json:"cmd"`
	Evt   string          `json:"evt"`
	Nonce string          `json:"nonce"`
	Data  json.RawMessage `json:"data"`
}

// rpcError is Discord's ERROR answer to a command: the connection stays up.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%d %s", e.Code, e.Message) }

// conn is one connection to Discord's RPC, after the handshake.
type conn struct {
	nc      net.Conn
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[string]chan response
	nonce   uint64

	done      chan struct{} // closed when the connection ends; err says why
	err       error
	closeOnce sync.Once
}

// findSocket connects to the first discord-ipc-N socket that answers, where
// Discord's IPC transport puts it.
func findSocket() (net.Conn, error) {
	var dirs []string
	for _, k := range []string{"XDG_RUNTIME_DIR", "TMPDIR", "TMP", "TEMP"} {
		if v := os.Getenv(k); v != "" {
			dirs = append(dirs, v)
		}
	}
	dirs = append(dirs, "/tmp")
	for _, dir := range dirs {
		for i := range 10 {
			nc, err := net.DialTimeout("unix", filepath.Join(dir, "discord-ipc-"+strconv.Itoa(i)), time.Second)
			if err == nil {
				return nc, nil
			}
		}
	}
	return nil, errors.New("no discord-ipc socket: Discord isn't running")
}

// handshake introduces us as the app clientID and waits for Discord's READY.
func handshake(nc net.Conn, clientID string) (*conn, error) {
	c := &conn{nc: nc, pending: map[string]chan response{}, done: make(chan struct{})}
	nc.SetDeadline(time.Now().Add(10 * time.Second))
	if err := c.send(opHandshake, map[string]any{"v": 1, "client_id": clientID}); err != nil {
		nc.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}
	op, p, err := readFrame(nc)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}
	nc.SetDeadline(time.Time{})
	var r response
	switch {
	case op == opClose:
		nc.Close()
		return nil, closeError(p)
	case op != opFrame || json.Unmarshal(p, &r) != nil || r.Evt != "READY":
		nc.Close()
		return nil, fmt.Errorf("handshake: unexpected answer (opcode %d) %.200s", op, p)
	}
	go c.read()
	return c, nil
}

func readFrame(r io.Reader) (uint32, []byte, error) {
	var h [8]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	op, n := binary.LittleEndian.Uint32(h[:4]), binary.LittleEndian.Uint32(h[4:])
	if n > maxFrame {
		return 0, nil, fmt.Errorf("frame of %d bytes", n)
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return 0, nil, err
	}
	return op, p, nil
}

func (c *conn) writeFrame(op uint32, p []byte) error {
	buf := make([]byte, 8+len(p))
	binary.LittleEndian.PutUint32(buf, op)
	binary.LittleEndian.PutUint32(buf[4:], uint32(len(p)))
	copy(buf[8:], p)
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.nc.Write(buf)
	return err
}

func (c *conn) send(op uint32, v any) error {
	p, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeFrame(op, p)
}

func closeError(p []byte) error {
	var e rpcError
	json.Unmarshal(p, &e)
	return fmt.Errorf("Discord closed the connection: %d %s", e.Code, e.Message)
}

// read hands each answer to the call waiting for its nonce and answers
// Discord's pings, until the connection ends.
func (c *conn) read() {
	for {
		op, p, err := readFrame(c.nc)
		if err != nil {
			c.fail(err)
			return
		}
		switch op {
		case opFrame:
			var r response
			if json.Unmarshal(p, &r) != nil || r.Nonce == "" {
				continue // an event: we subscribe to none
			}
			c.mu.Lock()
			ch := c.pending[r.Nonce]
			delete(c.pending, r.Nonce)
			c.mu.Unlock()
			if ch != nil {
				ch <- r
			}
		case opPing:
			if err := c.writeFrame(opPong, p); err != nil {
				c.fail(err)
				return
			}
		case opClose:
			c.fail(closeError(p))
			return
		}
	}
}

func (c *conn) fail(err error) {
	c.closeOnce.Do(func() {
		c.err = err
		close(c.done)
		c.nc.Close()
	})
}

func (c *conn) Close() {
	select {
	case <-c.done:
	default:
		c.send(opClose, map[string]any{})
		c.fail(errors.New("closed"))
	}
}

// call sends a command and waits for its answer. An ERROR answer is an
// *rpcError; any other error means the connection is gone or stuck.
func (c *conn) call(cmd string, args any, timeout time.Duration) (json.RawMessage, error) {
	ch := make(chan response, 1)
	c.mu.Lock()
	c.nonce++
	nonce := strconv.FormatUint(c.nonce, 10)
	c.pending[nonce] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, nonce)
		c.mu.Unlock()
	}()

	if args == nil {
		args = struct{}{}
	}
	if err := c.send(opFrame, request{Cmd: cmd, Args: args, Nonce: nonce}); err != nil {
		c.fail(err)
		return nil, err
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case r := <-ch:
		if r.Evt == "ERROR" {
			e := &rpcError{}
			json.Unmarshal(r.Data, e)
			return nil, e
		}
		return r.Data, nil
	case <-c.done:
		return nil, c.err
	case <-t.C:
		return nil, fmt.Errorf("no answer after %s", timeout)
	}
}
