package ui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"pihud/internal/sources"
)

func TestTermGuardEnterExitAndPanicRestoration(t *testing.T) {
	var out bytes.Buffer
	var rawCalls, restoreCalls atomic.Int32
	fakeState := &term.State{}

	guard := &TermGuard{
		fd:  0,
		out: &out,
		makeRaw: func(int) (*term.State, error) {
			rawCalls.Add(1)
			return fakeState, nil
		},
		restore: func(_ int, st *term.State) error {
			if st != fakeState {
				t.Fatalf("restored wrong term.State")
			}
			restoreCalls.Add(1)
			return nil
		},
		getSize: func(int) (int, int, error) { return 40, 20, nil },
	}

	if err := guard.Enter(); err != nil {
		t.Fatalf("Enter failed: %v", err)
	}
	entered := out.String()
	assertNoForbiddenEscapes(t, entered)
	for _, want := range []string{"\x1b[?1049h", "\x1b[?25l", "\x1b[?1000h", "\x1b[?1006h"} {
		if !strings.Contains(entered, want) {
			t.Fatalf("Enter missing %q in %q", want, entered)
		}
	}
	if entered != TermEnterSeq {
		t.Fatalf("Enter emitted unexpected bytes: got %q want %q", entered, TermEnterSeq)
	}
	if rawCalls.Load() != 1 {
		t.Fatalf("expected 1 makeRaw call, got %d", rawCalls.Load())
	}

	out.Reset()
	if err := guard.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	// Second Close is idempotent.
	if err := guard.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	exited := out.String()
	for _, want := range []string{"\x1b[?1006l", "\x1b[?1000l", "\x1b[?25h", "\x1b[?1049l"} {
		if !strings.Contains(exited, want) {
			t.Fatalf("Close missing %q in %q", want, exited)
		}
	}
	if exited != TermExitSeq {
		t.Fatalf("Close emitted unexpected bytes: got %q want %q", exited, TermExitSeq)
	}
	if restoreCalls.Load() != 1 {
		t.Fatalf("expected 1 restore call (idempotent), got %d", restoreCalls.Load())
	}

	// Verify panic recovery still closes guard and restores terminal.
	var panicOut bytes.Buffer
	var panicRestored atomic.Bool
	panicGuard := &TermGuard{
		fd:  0,
		out: &panicOut,
		makeRaw: func(int) (*term.State, error) {
			return fakeState, nil
		},
		restore: func(int, *term.State) error {
			panicRestored.Store(true)
			return nil
		},
		getSize: func(int) (int, int, error) { return 40, 20, nil },
	}

	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic to propagate after restoring terminal")
			}
		}()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_ = Run(ctx, RunConfig{
			PaneID:        "w1:p1",
			Out:           &panicOut,
			TermGuard:     panicGuard,
			Events:        make(chan InputEvent),
			SubagentCheck: -1,
			OnRender: func(int) {
				panic("simulated render panic")
			},
		})
	}()

	if !panicRestored.Load() {
		t.Fatal("terminal restore was not called on panic")
	}
	if !strings.HasSuffix(panicOut.String(), TermExitSeq) {
		t.Fatalf("exit sequence not written on panic: %q", panicOut.String())
	}
}

func TestInputParserSGRMouseSplitReadsAndVerbatimKeys(t *testing.T) {
	t.Run("SGR clicks wheel releases and motion", func(t *testing.T) {
		var p InputParser
		evs := p.Feed([]byte("\x1b[<0;12;5M\x1b[<0;12;5m\x1b[<64;10;5M\x1b[<65;10;5M\x1b[<2;4;4M\x1b[<32;4;4M\x1b[<35;4;4M"))
		if len(evs) != 3 {
			t.Fatalf("expected 3 mouse events (click, wheel up, wheel down), got %+v", evs)
		}
		if evs[0].Kind != EventMouseClick || evs[0].X != 11 || evs[0].Y != 4 {
			t.Fatalf("click mismatch: %+v", evs[0])
		}
		if evs[1].Kind != EventMouseWheel || evs[1].Delta != -3 {
			t.Fatalf("wheel up mismatch: %+v", evs[1])
		}
		if evs[2].Kind != EventMouseWheel || evs[2].Delta != 3 {
			t.Fatalf("wheel down mismatch: %+v", evs[2])
		}
		if p.HasPending() {
			t.Fatal("parser should have no pending bytes")
		}
	})

	t.Run("split SGR mouse never leaks as key text", func(t *testing.T) {
		var p InputParser
		chunks := [][]byte{[]byte("\x1b"), []byte("["), []byte("<0;"), []byte("8;"), []byte("3")}
		for i, c := range chunks {
			if evs := p.Feed(c); len(evs) != 0 {
				t.Fatalf("chunk %d emitted prematurely: %+v", i, evs)
			}
			// Once we have \x1b[<..., timeout must NOT leak mouse bytes as keys.
			if i >= 2 {
				if flushed := p.FlushTimeout(); len(flushed) != 0 {
					t.Fatalf("partial SGR mouse leaked on timeout at chunk %d: %+v", i, flushed)
				}
			}
		}
		evs := p.Feed([]byte("M"))
		if len(evs) != 1 || evs[0].Kind != EventMouseClick || evs[0].X != 7 || evs[0].Y != 2 {
			t.Fatalf("reassembled SGR click mismatch: %+v", evs)
		}
	})

	t.Run("split multi-byte UTF-8 forwards intact", func(t *testing.T) {
		var p InputParser
		want := "ñ€漢字🚀"
		raw := []byte(want)
		var got bytes.Buffer
		for i := 0; i < len(raw); i++ {
			evs := p.Feed(raw[i : i+1])
			for _, ev := range evs {
				if ev.Kind != EventKey {
					t.Fatalf("unexpected non-key event: %+v", ev)
				}
				// Every emitted chunk must be valid complete UTF-8.
				if !utf8.Valid(ev.Bytes) {
					t.Fatalf("emitted incomplete UTF-8 fragment at byte %d: %x", i, ev.Bytes)
				}
				got.Write(ev.Bytes)
			}
		}
		if got.String() != want {
			t.Fatalf("UTF-8 mismatch: got %q want %q", got.String(), want)
		}
	})

	t.Run("standalone Esc vs arrows Ctrl+C q and mixed stream", func(t *testing.T) {
		var p InputParser
		// Standalone Esc waits for timeout.
		if evs := p.Feed([]byte{0x1b}); len(evs) != 0 || !p.NeedsTimeout() {
			t.Fatalf("standalone Esc should wait for disambiguation timeout: evs=%+v needs=%v", evs, p.NeedsTimeout())
		}
		evs := p.FlushTimeout()
		if len(evs) != 1 || evs[0].Kind != EventKey || string(evs[0].Bytes) != "\x1b" {
			t.Fatalf("standalone Esc flush mismatch: %+v", evs)
		}

		// Mixed keys + mouse + CSI arrows + Ctrl+C + q.
		stream := "q\x03\r\x1b[A\x1b[<65;5;5M\x1b[1;5C\x1bOPhola"
		evs = p.Feed([]byte(stream))
		var keys bytes.Buffer
		wheels := 0
		for _, ev := range evs {
			switch ev.Kind {
			case EventKey:
				keys.Write(ev.Bytes)
			case EventMouseWheel:
				wheels++
			}
		}
		if wheels != 1 {
			t.Fatalf("expected 1 wheel in mixed stream, got %d", wheels)
		}
		wantKeys := "q\x03\r\x1b[A\x1b[1;5C\x1bOPhola"
		if keys.String() != wantKeys {
			t.Fatalf("mixed stream keys mismatch: got %q want %q", keys.String(), wantKeys)
		}
	})
}

func startFakeHerdrForRuntime(t *testing.T) (string, chan struct{ Method, PaneID, Text string }) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "herdr.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan struct{ Method, PaneID, Text string }, 32)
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
				var req struct {
					Method string `json:"method"`
					Params struct {
						PaneID string `json:"pane_id"`
						Text   string `json:"text"`
					} `json:"params"`
				}
				if err := json.Unmarshal([]byte(line), &req); err == nil {
					ch <- struct{ Method, PaneID, Text string }{req.Method, req.Params.PaneID, req.Params.Text}
				}
				_, _ = c.Write([]byte("{\"ok\":true}\n"))
			}(conn)
		}
	}()
	return sock, ch
}

type syncWriteCounter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	writes int
}

func (w *syncWriteCounter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes++
	return w.buf.Write(p)
}

func (w *syncWriteCounter) Snapshot() (int, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writes, w.buf.String()
}

func (w *syncWriteCounter) Reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Reset()
	w.writes = 0
}

func TestRuntimeMouseNoFocusKeyForwardFIFOZeroIdleWritesAndNoLeak(t *testing.T) {
	sock, rpcs := startFakeHerdrForRuntime(t)
	t.Setenv("HERDR_SOCKET_PATH", sock)

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()

	liveCh := make(chan sources.LiveEvent, 4)
	resizeCh := make(chan Size, 4)
	out := &syncWriteCounter{}
	rendered := make(chan int, 16)

	beforeGoroutines := runtime.NumGoroutine()

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- Run(ctx, RunConfig{
			PaneID:        "w1:p1",
			Cwd:           t.TempDir(),
			In:            pr,
			Out:           out,
			LiveUpdates:   liveCh,
			ResizeCh:      resizeCh,
			SubagentCheck: 25 * time.Millisecond,
			NoRawTerm:     true,
			InitialSize:   Size{Width: 40, Height: 16},
			OnRender: func(n int) {
				if n > 0 {
					rendered <- n
				}
			},
		})
	}()

	// Wait for initial frame render.
	select {
	case n := <-rendered:
		if n <= 0 {
			t.Fatalf("expected non-empty initial render, got %d", n)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial render")
	}
	_, initialStream := out.Snapshot()
	assertNoForbiddenEscapes(t, initialStream)
	out.Reset()

	// (a) Clamped wheel up at offset 0 AND clamped wheel down when body fits viewport
	// must produce 0 writes and 0 Herdr RPCs.
	if _, err := pw.Write([]byte("\x1b[<64;10;5M\x1b[<65;10;5M")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	writes, _ := out.Snapshot()
	if writes != 0 {
		t.Fatalf("clamped wheel and idle ticks must produce 0 writes, got %d", writes)
	}
	select {
	case rpc := <-rpcs:
		t.Fatalf("mouse wheel must never emit Herdr RPC: %+v", rpc)
	default:
	}

	// Mouse click on tab 2 ("mem" = index 2) switches tab, flushes in-place, and emits 0 Herdr RPCs.
	// At width 40, tabCellWidth = 8, tabRow = 2 (0-based) => 1-based x = 2*8 + 2 = 18, y = 3.
	if _, err := pw.Write([]byte("\x1b[<0;18;3M\x1b[<0;18;3m")); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-rendered:
		if n <= 0 {
			t.Fatal("tab click should flush changed cells")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tab click render")
	}
	_, clickStream := out.Snapshot()
	assertNoForbiddenEscapes(t, clickStream)
	select {
	case rpc := <-rpcs:
		t.Fatalf("mouse click must never emit Herdr RPC: %+v", rpc)
	case <-time.After(40 * time.Millisecond):
	}
	out.Reset()

	// (b) Typing q, Ctrl+C, UTF-8, and arrow forwards pane.send_text then pane.focus in FIFO order
	// and NEVER quits the HUD or writes to stdout.
	if _, err := pw.Write([]byte("q\x03ñ\x1b[A")); err != nil {
		t.Fatal(err)
	}
	var gotText strings.Builder
	var methods []string
	deadline := time.After(2 * time.Second)
	for {
		select {
		case rpc := <-rpcs:
			if rpc.PaneID != "w1:p1" {
				t.Fatalf("wrong pane: %+v", rpc)
			}
			methods = append(methods, rpc.Method)
			if rpc.Method == "pane.send_text" {
				gotText.WriteString(rpc.Text)
			}
			if gotText.String() == "q\x03ñ\x1b[A" && methods[len(methods)-1] == "pane.focus" {
				goto verifyKeys
			}
		case <-deadline:
			t.Fatalf("timed out waiting for forwarded keys: text=%q methods=%v", gotText.String(), methods)
		}
	}

verifyKeys:
	for i := 0; i < len(methods); i += 2 {
		if i+1 >= len(methods) || methods[i] != "pane.send_text" || methods[i+1] != "pane.focus" {
			t.Fatalf("strict send_text->focus pairing violated: %v", methods)
		}
	}
	// HUD must still be alive after q and Ctrl+C!
	select {
	case err := <-errCh:
		t.Fatalf("HUD quit from keyboard input! err=%v", err)
	default:
	}
	writes, _ = out.Snapshot()
	if writes != 0 {
		t.Fatalf("key forwarding must not rewrite HUD screen, got %d writes", writes)
	}

	// Standalone Esc over real pipe disambiguates after ~25ms and forwards verbatim.
	if _, err := pw.Write([]byte{0x1b}); err != nil {
		t.Fatal(err)
	}
	var escMethods []string
	for i := 0; i < 2; i++ {
		select {
		case rpc := <-rpcs:
			escMethods = append(escMethods, rpc.Method)
			if i == 0 && (rpc.Method != "pane.send_text" || rpc.Text != "\x1b") {
				t.Fatalf("expected standalone Esc send_text, got %+v", rpc)
			}
			if i == 1 && rpc.Method != "pane.focus" {
				t.Fatalf("expected pane.focus after Esc, got %+v", rpc)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for standalone Esc forwarding, got %v", escMethods)
		}
	}

	// (d) WatchLive event and Resize update and flush immediately without FPS ticker.
	path := "/tmp/live-session.jsonl"
	liveCh <- sources.LiveEvent{
		Seq:         1,
		At:          "2026-11-25T12:00:00Z",
		SessionPath: &path,
		Model:       "live-model",
		State:       "working",
		Panels: &sources.Panels{
			Mem: sources.Panel{
				Lines: []string{"#1 · Live memory entry"},
			},
		},
	}
	select {
	case n := <-rendered:
		if n <= 0 {
			t.Fatal("WatchLive update should flush changed cells")
		}
	case <-time.After(time.Second):
		t.Fatal("WatchLive update did not flush promptly")
	}

	resizeCh <- Size{Width: 50, Height: 20}
	select {
	case n := <-rendered:
		if n <= 0 {
			t.Fatal("resize should flush repainted frame")
		}
	case <-time.After(time.Second):
		t.Fatal("resize did not flush promptly")
	}
	_, resizeStream := out.Snapshot()
	assertNoForbiddenEscapes(t, resizeStream)

	// (e) Clean shutdown on ctx cancel leaves zero goroutine leaks.
	cancel()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected Run error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit cleanly on context cancel")
	}

	// Allow scheduled goroutines to settle and verify no goroutine leak.
	settleDeadline := time.Now().Add(time.Second)
	for time.Now().Before(settleDeadline) {
		if runtime.NumGoroutine() <= beforeGoroutines+1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > beforeGoroutines+1 {
		t.Fatalf("goroutine leak detected: before=%d after=%d", beforeGoroutines, after)
	}
}
