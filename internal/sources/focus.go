package sources

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	herdrDialTimeout = 250 * time.Millisecond
	herdrIOTimeout   = 500 * time.Millisecond
)

type sendTextParams struct {
	PaneID string `json:"pane_id"`
	Text   string `json:"text"`
}

type focusParams struct {
	PaneID string `json:"pane_id"`
}

type rpcRequest struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params"`
}

type queuedKey struct {
	socket string
	text   string
}

// KeyForwarder serializes non-mouse keyboard payloads in strict FIFO order over
// HERDR_SOCKET_PATH: each batch writes pane.send_text, waits for its ack, and
// only then writes pane.focus and waits for its ack. Send never blocks the UI.
type KeyForwarder struct {
	pane        string
	socket      string
	goos        string
	dial        func(socket string, timeout time.Duration) (net.Conn, error)
	dialTimeout time.Duration
	ioTimeout   time.Duration
	now         func() time.Time
	onDone      func()

	mu         sync.Mutex
	cond       *sync.Cond
	queue      []queuedKey
	seq        uint64
	started    bool
	closed     bool
	done       chan struct{}
	activeConn net.Conn
}

// NewKeyForwarder creates a FIFO key forwarder targeting pane.
func NewKeyForwarder(pane string) *KeyForwarder {
	f := &KeyForwarder{pane: pane}
	f.cond = sync.NewCond(&f.mu)
	return f
}

func sendTextPayload(pane, text string, now time.Time, seq uint64) []byte {
	req := rpcRequest{
		ID:     fmt.Sprintf("pihud:send:%s:%d", now.UTC().Format("20060102T150405.000000000"), seq),
		Method: "pane.send_text",
		Params: sendTextParams{PaneID: pane, Text: text},
	}
	payload, _ := json.Marshal(req)
	return append(payload, '\n')
}

func focusPayload(pane string, now time.Time, seq uint64) []byte {
	req := rpcRequest{
		ID:     fmt.Sprintf("pihud:focus:%s:%d", now.UTC().Format("20060102T150405.000000000"), seq),
		Method: "pane.focus",
		Params: focusParams{PaneID: pane},
	}
	payload, _ := json.Marshal(req)
	return append(payload, '\n')
}

// Send enqueues verbatim keyboard bytes to be forwarded to the watched Pi pane.
// No-op when pane, socket, or text is empty, on Windows, or after Close.
func (f *KeyForwarder) Send(text string) {
	if f == nil || text == "" || f.pane == "" {
		return
	}
	goos := f.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos == "windows" {
		return
	}
	socket := f.socket
	if socket == "" {
		socket = os.Getenv("HERDR_SOCKET_PATH")
	}
	if socket == "" {
		return
	}

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	if f.cond == nil {
		f.cond = sync.NewCond(&f.mu)
	}
	f.queue = append(f.queue, queuedKey{socket: socket, text: text})
	if !f.started {
		f.started = true
		f.done = make(chan struct{})
		go f.worker()
	}
	f.cond.Signal()
	f.mu.Unlock()
}

// Close stops the worker goroutine, cancels any active RPC connection, and
// waits for the worker to exit. Safe to call multiple times.
func (f *KeyForwarder) Close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	if !f.closed {
		f.closed = true
		f.queue = nil
		if f.activeConn != nil {
			_ = f.activeConn.Close()
		}
		if f.cond != nil {
			f.cond.Broadcast()
		}
	}
	started := f.started
	done := f.done
	f.mu.Unlock()

	if started && done != nil {
		<-done
	}
}

func (f *KeyForwarder) worker() {
	defer close(f.done)
	for {
		f.mu.Lock()
		for len(f.queue) == 0 && !f.closed {
			f.cond.Wait()
		}
		if f.closed {
			f.mu.Unlock()
			return
		}
		// Coalesce contiguous queued chunks targeting the same socket in exact FIFO order.
		socket := f.queue[0].socket
		end := 1
		for end < len(f.queue) && f.queue[end].socket == socket {
			end++
		}
		var text string
		if end == 1 {
			text = f.queue[0].text
		} else {
			var b strings.Builder
			for i := 0; i < end; i++ {
				b.WriteString(f.queue[i].text)
			}
			text = b.String()
		}
		remaining := copy(f.queue, f.queue[end:])
		for i := remaining; i < len(f.queue); i++ {
			f.queue[i] = queuedKey{}
		}
		f.queue = f.queue[:remaining]
		f.seq++
		seqSend := f.seq
		f.seq++
		seqFocus := f.seq
		f.mu.Unlock()

		f.deliver(socket, text, seqSend, seqFocus)
		if f.onDone != nil {
			f.onDone()
		}
	}
}

func (f *KeyForwarder) deliver(socket, text string, seqSend, seqFocus uint64) {
	nowFn := f.now
	if nowFn == nil {
		nowFn = time.Now
	}
	if !f.sendRPC(socket, sendTextPayload(f.pane, text, nowFn(), seqSend)) {
		return
	}
	_ = f.sendRPC(socket, focusPayload(f.pane, nowFn(), seqFocus))
}

func (f *KeyForwarder) sendRPC(socket string, payload []byte) bool {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return false
	}
	f.mu.Unlock()

	dialTimeout := f.dialTimeout
	if dialTimeout <= 0 {
		dialTimeout = herdrDialTimeout
	}
	ioTimeout := f.ioTimeout
	if ioTimeout <= 0 {
		ioTimeout = herdrIOTimeout
	}
	dial := f.dial
	if dial == nil {
		dial = func(addr string, timeout time.Duration) (net.Conn, error) {
			return net.DialTimeout("unix", addr, timeout)
		}
	}

	conn, err := dial(socket, dialTimeout)
	if err != nil {
		return false
	}

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		_ = conn.Close()
		return false
	}
	f.activeConn = conn
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		if f.activeConn == conn {
			f.activeConn = nil
		}
		f.mu.Unlock()
		_ = conn.Close()
	}()

	_ = conn.SetDeadline(time.Now().Add(ioTimeout))
	if _, err := conn.Write(payload); err != nil {
		return false
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return false
	}
	return true
}
