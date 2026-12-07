package sources

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type rpcRecord struct {
	Method string
	PaneID string
	Text   string
}

func decodeRPC(t *testing.T, line string) rpcRecord {
	t.Helper()
	var req struct {
		ID     string `json:"id"`
		Method string `json:"method"`
		Params struct {
			PaneID string `json:"pane_id"`
			Text   string `json:"text"`
		} `json:"params"`
	}
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		t.Fatalf("invalid JSON-RPC %q: %v", line, err)
	}
	if req.ID == "" {
		t.Fatalf("missing request id in %q", line)
	}
	return rpcRecord{
		Method: req.Method,
		PaneID: req.Params.PaneID,
		Text:   req.Params.Text,
	}
}

func startFakeHerdr(t *testing.T, handler func(conn net.Conn, reqLine string)) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "h.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func(c net.Conn) {
				defer wg.Done()
				defer c.Close()
				line, err := bufio.NewReader(c).ReadString('\n')
				if err != nil && line == "" {
					return
				}
				handler(c, line)
			}(conn)
		}
	}()
	return sock
}

type stubConn struct {
	net.Conn
	writeErr error
	readErr  error
	written  []byte
	closed   atomic.Bool
}

func (c *stubConn) Write(p []byte) (int, error) {
	if c.writeErr != nil {
		return 0, c.writeErr
	}
	c.written = append(c.written, p...)
	return len(p), nil
}

func (c *stubConn) Read(p []byte) (int, error) {
	if c.readErr != nil {
		return 0, c.readErr
	}
	return copy(p, "{\"ok\":true}\n"), nil
}

func (c *stubConn) Close() error {
	c.closed.Store(true)
	return nil
}

func (c *stubConn) SetDeadline(time.Time) error { return nil }

func TestKeyForwardPayloadsTargetPiPaneVerbatim(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	raw := "hola ñ 漢字\r\x03\x1b[A"
	sendRaw := sendTextPayload("w1:p1", raw, now, 1)
	if !strings.HasSuffix(string(sendRaw), "\n") {
		t.Fatal("send_text payload must be newline terminated")
	}
	gotSend := decodeRPC(t, string(sendRaw))
	if gotSend.Method != "pane.send_text" || gotSend.PaneID != "w1:p1" || gotSend.Text != raw {
		t.Fatalf("unexpected send_text payload: %+v", gotSend)
	}

	focusRaw := focusPayload("w1:p1", now, 2)
	if !strings.HasSuffix(string(focusRaw), "\n") {
		t.Fatal("focus payload must be newline terminated")
	}
	gotFocus := decodeRPC(t, string(focusRaw))
	if gotFocus.Method != "pane.focus" || gotFocus.PaneID != "w1:p1" {
		t.Fatalf("unexpected focus payload: %+v", gotFocus)
	}
}

func TestKeyForwarderNoOpCasesDoNotDial(t *testing.T) {
	var dials atomic.Int32
	dialFn := func(string, time.Duration) (net.Conn, error) {
		dials.Add(1)
		return nil, errors.New("unexpected dial")
	}

	cases := []struct {
		name   string
		pane   string
		socket string
		goos   string
		text   string
	}{
		{name: "empty pane", pane: "", socket: "/tmp/herdr.sock", goos: "linux", text: "a"},
		{name: "empty socket", pane: "w1:p1", socket: "", goos: "linux", text: "a"},
		{name: "empty text", pane: "w1:p1", socket: "/tmp/herdr.sock", goos: "linux", text: ""},
		{name: "windows", pane: "w1:p1", socket: "/tmp/herdr.sock", goos: "windows", text: "a"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HERDR_SOCKET_PATH", tc.socket)
			f := NewKeyForwarder(tc.pane)
			f.goos = tc.goos
			f.dial = dialFn
			f.Send(tc.text)
			f.Close()
		})
	}
	if dials.Load() != 0 {
		t.Fatalf("expected 0 dials for no-op cases, got %d", dials.Load())
	}
}

func TestKeyForwarderStrictFIFOSendTextBeforeFocus(t *testing.T) {
	got := make(chan rpcRecord, 16)
	releaseFirstAck := make(chan struct{})
	var firstHeld atomic.Bool

	sock := startFakeHerdr(t, func(conn net.Conn, line string) {
		rec := decodeRPC(t, line)
		got <- rec
		if rec.Method == "pane.send_text" && firstHeld.CompareAndSwap(false, true) {
			<-releaseFirstAck
		}
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})
	t.Setenv("HERDR_SOCKET_PATH", sock)

	f := NewKeyForwarder("w1:p1")
	defer f.Close()

	// Send first payload; hold its send_text ack and verify pane.focus does NOT arrive yet.
	f.Send("a")
	select {
	case rec := <-got:
		if rec.Method != "pane.send_text" || rec.PaneID != "w1:p1" || rec.Text != "a" {
			t.Fatalf("expected first pane.send_text(\"a\"), got %+v", rec)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first pane.send_text")
	}

	// Queue a burst with ASCII, multi-byte UTF-8, CR, Ctrl+C, and CSI arrow while first ack is blocked.
	burst := []string{"b", "ñ", "漢字", "\r", "\x03", "\x1b[A"}
	for _, chunk := range burst {
		f.Send(chunk)
	}

	select {
	case early := <-got:
		t.Fatalf("received RPC before first send_text was acknowledged: %+v", early)
	case <-time.After(30 * time.Millisecond):
	}

	// Release first send_text ack; pane.focus for first batch must follow before subsequent send_text.
	close(releaseFirstAck)

	var records []rpcRecord
	var combined strings.Builder
	combined.WriteString("a")
	wantAll := "abñ漢字\r\x03\x1b[A"

	deadline := time.After(2 * time.Second)
	for {
		select {
		case rec := <-got:
			records = append(records, rec)
			if rec.Method == "pane.send_text" {
				combined.WriteString(rec.Text)
			}
			// Done once all bytes were sent and the trailing pane.focus arrived.
			if combined.String() == wantAll && len(records) > 0 && records[len(records)-1].Method == "pane.focus" {
				goto verify
			}
		case <-deadline:
			t.Fatalf("timed out waiting for FIFO records; got combined=%q records=%+v", combined.String(), records)
		}
	}

verify:
	if len(records) < 2 || records[0].Method != "pane.focus" {
		t.Fatalf("expected pane.focus immediately after first send_text ack, got %+v", records)
	}
	// Every send_text must be immediately followed by pane.focus in strict pairs.
	expectMethod := "pane.focus" // records[0] closes the initial "a" send_text
	for i, rec := range records {
		if rec.PaneID != "w1:p1" {
			t.Fatalf("record %d wrong pane: %+v", i, rec)
		}
		if rec.Method != expectMethod {
			t.Fatalf("record %d violated strict send_text->focus order: got %s want %s (all=%+v)", i, rec.Method, expectMethod, records)
		}
		if expectMethod == "pane.focus" {
			expectMethod = "pane.send_text"
		} else {
			expectMethod = "pane.focus"
		}
	}
	if combined.String() != wantAll {
		t.Fatalf("FIFO payload mismatch: got %q want %q", combined.String(), wantAll)
	}
}

func TestKeyForwarderRecoversFromErrorsAndTimeouts(t *testing.T) {
	cases := []struct {
		name string
		fail func() (net.Conn, error)
	}{
		{
			name: "dial failure",
			fail: func() (net.Conn, error) { return nil, errors.New("dial refused") },
		},
		{
			name: "write failure",
			fail: func() (net.Conn, error) { return &stubConn{writeErr: errors.New("broken pipe")}, nil },
		},
		{
			name: "read failure",
			fail: func() (net.Conn, error) { return &stubConn{readErr: errors.New("eof")}, nil },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			var mu sync.Mutex
			var seen []rpcRecord
			done := make(chan struct{}, 4)

			f := NewKeyForwarder("w1:p1")
			f.socket = "/tmp/herdr.sock"
			f.goos = "linux"
			f.onDone = func() { done <- struct{}{} }
			f.dial = func(string, time.Duration) (net.Conn, error) {
				if attempts.Add(1) == 1 {
					return tc.fail()
				}
				return &recordingConn{
					onWrite: func(p []byte) {
						mu.Lock()
						seen = append(seen, decodeRPC(t, string(p)))
						mu.Unlock()
					},
				}, nil
			}
			defer f.Close()

			f.Send("first")
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("first failing batch did not finish")
			}

			// After failure, pane.focus must NOT have been sent for the failed send_text.
			mu.Lock()
			if len(seen) != 0 {
				mu.Unlock()
				t.Fatalf("failed send_text must not trigger pane.focus, saw %+v", seen)
			}
			mu.Unlock()

			// Subsequent key must recover cleanly and send send_text then pane.focus.
			f.Send("second")
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("second batch did not finish after recovery")
			}

			mu.Lock()
			defer mu.Unlock()
			if len(seen) != 2 || seen[0].Method != "pane.send_text" || seen[0].Text != "second" || seen[1].Method != "pane.focus" {
				t.Fatalf("expected clean recovery send_text->focus, got %+v", seen)
			}
		})
	}
}

func TestKeyForwarderTimeoutRecoveryAndCleanClose(t *testing.T) {
	var dials atomic.Int32
	got := make(chan rpcRecord, 4)
	blockFirst := make(chan struct{})
	defer close(blockFirst)

	sock := startFakeHerdr(t, func(conn net.Conn, line string) {
		rec := decodeRPC(t, line)
		got <- rec
		if dials.Load() == 1 {
			<-blockFirst
			return
		}
		_, _ = conn.Write([]byte("{\"ok\":true}\n"))
	})

	done := make(chan struct{}, 4)
	f := NewKeyForwarder("w1:p1")
	f.socket = sock
	f.goos = "linux"
	f.dialTimeout = 50 * time.Millisecond
	f.ioTimeout = 40 * time.Millisecond
	f.dial = func(addr string, timeout time.Duration) (net.Conn, error) {
		dials.Add(1)
		return net.DialTimeout("unix", addr, timeout)
	}
	f.onDone = func() { done <- struct{}{} }

	f.Send("slow")
	select {
	case rec := <-got:
		if rec.Method != "pane.send_text" || rec.Text != "slow" {
			t.Fatalf("unexpected first rpc: %+v", rec)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first rpc")
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed-out batch did not release within bounded timeout")
	}

	// Next key must succeed after timeout recovery.
	f.Send("ok")
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("subsequent batch after timeout did not finish")
	}

	var next []rpcRecord
	for i := 0; i < 2; i++ {
		select {
		case rec := <-got:
			next = append(next, rec)
		case <-time.After(time.Second):
			t.Fatalf("missing rpc %d after recovery", i)
		}
	}
	if next[0].Method != "pane.send_text" || next[0].Text != "ok" || next[1].Method != "pane.focus" {
		t.Fatalf("unexpected recovery rpcs: %+v", next)
	}

	// Idempotent Close with no goroutine leaks.
	f.Close()
	f.Close()
	f.Send("after-close")
}

type recordingConn struct {
	stubConn
	onWrite func([]byte)
}

func (c *recordingConn) Write(p []byte) (int, error) {
	if c.onWrite != nil {
		c.onWrite(append([]byte(nil), p...))
	}
	return c.stubConn.Write(p)
}
