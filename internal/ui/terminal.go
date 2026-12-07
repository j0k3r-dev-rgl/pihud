package ui

import (
	"io"
	"sync"

	"golang.org/x/term"
)

const (
	// TermEnterSeq enters AltScreen, hides the cursor, and enables SGR mouse
	// button/wheel capture (?1000h + ?1006h) ONLY. Never enables ?1002h,
	// ?1004h, ?2026h, or Kitty keyboard mode.
	TermEnterSeq = "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h"

	// TermExitSeq disables SGR mouse capture, restores the cursor, and leaves
	// AltScreen.
	TermExitSeq = "\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l"
)

// TermGuard owns raw terminal mode and terminal mode escape sequences for the
// lifetime of a HUD session. Close is idempotent and safe to defer for normal
// exit, signal cancellation, and panic recovery.
type TermGuard struct {
	fd      int
	out     io.Writer
	makeRaw func(fd int) (*term.State, error)
	restore func(fd int, state *term.State) error
	getSize func(fd int) (int, int, error)

	mu     sync.Mutex
	active bool
	state  *term.State
}

// NewTermGuard constructs a TermGuard bound to stdin fd and stdout writer.
func NewTermGuard(fd int, out io.Writer) *TermGuard {
	return &TermGuard{
		fd:      fd,
		out:     out,
		makeRaw: term.MakeRaw,
		restore: term.Restore,
		getSize: term.GetSize,
	}
}

// Enter puts the terminal into raw mode and writes TermEnterSeq. If writing
// fails, raw mode is restored before returning the error.
func (g *TermGuard) Enter() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active {
		return nil
	}
	makeRaw := g.makeRaw
	if makeRaw == nil {
		makeRaw = term.MakeRaw
	}
	restore := g.restore
	if restore == nil {
		restore = term.Restore
	}
	st, err := makeRaw(g.fd)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(g.out, TermEnterSeq); err != nil {
		_ = restore(g.fd, st)
		return err
	}
	g.state = st
	g.active = true
	return nil
}

// Close writes TermExitSeq and restores the saved terminal state. Idempotent.
func (g *TermGuard) Close() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	if !g.active {
		g.mu.Unlock()
		return nil
	}
	st := g.state
	g.state = nil
	g.active = false
	restore := g.restore
	if restore == nil {
		restore = term.Restore
	}
	out := g.out
	fd := g.fd
	g.mu.Unlock()

	var writeErr error
	if out != nil {
		_, writeErr = io.WriteString(out, TermExitSeq)
	}
	restoreErr := restore(fd, st)
	if restoreErr != nil {
		return restoreErr
	}
	return writeErr
}

// Size returns the current terminal width and height.
func (g *TermGuard) Size() (int, int, error) {
	getSize := g.getSize
	if getSize == nil {
		getSize = term.GetSize
	}
	return getSize(g.fd)
}
