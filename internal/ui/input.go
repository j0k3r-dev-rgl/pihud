package ui

import (
	"bytes"
	"strconv"
	"time"
	"unicode/utf8"
)

const (
	escDisambigTimeout = 25 * time.Millisecond
	maxSGRLen          = 32
	maxCSILen          = 64
)

// InputEventKind distinguishes mouse events handled locally by the HUD from
// raw keyboard bytes forwarded verbatim to Pi.
type InputEventKind uint8

const (
	EventKey InputEventKind = iota
	EventMouseClick
	EventMouseWheel
)

// InputEvent represents a parsed stdin event.
type InputEvent struct {
	Kind  InputEventKind
	Bytes []byte
	X, Y  int
	Delta int
}

// InputParser incrementally splits raw terminal stdin bytes into SGR mouse
// events (left click, wheel up/down, and silently consumed releases/motion)
// and verbatim non-mouse keyboard payloads.
type InputParser struct {
	pending []byte
}

// HasPending reports whether buffered incomplete bytes remain in the parser.
func (p *InputParser) HasPending() bool {
	return len(p.pending) > 0
}

// NeedsTimeout reports whether pending bytes should be flushed as verbatim key
// input if no additional bytes arrive within escDisambigTimeout. Partial SGR
// mouse prefixes (\x1b[<...) never leak as keys on timeout.
func (p *InputParser) NeedsTimeout() bool {
	if len(p.pending) == 0 {
		return false
	}
	if isIncompleteSGRPrefix(p.pending) {
		return false
	}
	return true
}

// Feed appends raw stdin bytes and returns all complete events parsed so far.
func (p *InputParser) Feed(chunk []byte) []InputEvent {
	if len(chunk) == 0 {
		return nil
	}
	p.pending = append(p.pending, chunk...)
	var out []InputEvent

	for len(p.pending) > 0 {
		if p.pending[0] == 0x1b {
			ev, consumed, wait := p.parseEscape()
			if wait {
				break
			}
			if ev != nil {
				out = append(out, *ev)
			}
			p.consume(consumed)
			continue
		}

		// Non-ESC run up to the next ESC byte or end of buffer.
		nextEsc := bytes.IndexByte(p.pending, 0x1b)
		end := len(p.pending)
		atBufferEnd := true
		if nextEsc >= 0 {
			end = nextEsc
			atBufferEnd = false
		}
		seg := p.pending[:end]
		if atBufferEnd {
			cut := trailingIncompleteUTF8Start(seg)
			if cut == 0 {
				// Entire trailing segment is an incomplete multi-byte UTF-8 rune.
				break
			}
			seg = seg[:cut]
		}
		payload := append([]byte(nil), seg...)
		out = append(out, InputEvent{Kind: EventKey, Bytes: payload})
		p.consume(len(seg))
	}

	return out
}

// FlushTimeout emits pending ambiguous escape/UTF-8 bytes verbatim as key input
// once the disambiguation timeout expires. Partial SGR mouse sequences are
// retained (bounded) and never leaked as key text.
func (p *InputParser) FlushTimeout() []InputEvent {
	if len(p.pending) == 0 || isIncompleteSGRPrefix(p.pending) {
		return nil
	}
	payload := append([]byte(nil), p.pending...)
	p.pending = p.pending[:0]
	return []InputEvent{{Kind: EventKey, Bytes: payload}}
}

func (p *InputParser) consume(n int) {
	if n >= len(p.pending) {
		p.pending = p.pending[:0]
		return
	}
	rem := copy(p.pending, p.pending[n:])
	p.pending = p.pending[:rem]
}

// parseEscape handles p.pending when p.pending[0] == 0x1b.
// Returns (eventOrNil, bytesConsumed, needMoreBytes).
func (p *InputParser) parseEscape() (*InputEvent, int, bool) {
	b := p.pending
	if len(b) == 1 {
		return nil, 0, true
	}

	switch b[1] {
	case '[':
		if len(b) == 2 {
			return nil, 0, true
		}
		if b[2] == '<' {
			// SGR mouse sequence: \x1b[<btn;x;yM or m
			for i := 3; i < len(b); i++ {
				ch := b[i]
				if ch == 'M' || ch == 'm' {
					ev := decodeSGRMouse(b[3:i], ch)
					return ev, i + 1, false
				}
				if (ch >= '0' && ch <= '9') || ch == ';' {
					if i >= maxSGRLen {
						// Exceeded bounded SGR length: discard malformed prefix silently.
						return nil, i + 1, false
					}
					continue
				}
				// Malformed non-SGR byte inside \x1b[<...: drop the broken SGR prefix up to i.
				return nil, i, false
			}
			// Valid incomplete SGR mouse prefix; keep buffering.
			return nil, 0, true
		}

		// Non-mouse CSI keyboard sequence: \x1b[ <params> <interm> <final 0x40..0x7e>
		for i := 2; i < len(b); i++ {
			ch := b[i]
			if ch >= 0x40 && ch <= 0x7e {
				payload := append([]byte(nil), b[:i+1]...)
				return &InputEvent{Kind: EventKey, Bytes: payload}, i + 1, false
			}
			if i >= maxCSILen {
				payload := append([]byte(nil), b[:i+1]...)
				return &InputEvent{Kind: EventKey, Bytes: payload}, i + 1, false
			}
		}
		return nil, 0, true

	case 'O':
		// SS3 sequence (e.g., \x1bOP, \x1bOH, \x1bOF).
		if len(b) < 3 {
			return nil, 0, true
		}
		payload := append([]byte(nil), b[:3]...)
		return &InputEvent{Kind: EventKey, Bytes: payload}, 3, false

	case 0x1b:
		// Two consecutive ESC bytes: emit the first standalone ESC and re-evaluate the second.
		return &InputEvent{Kind: EventKey, Bytes: []byte{0x1b}}, 1, false

	default:
		// Alt+key sequence: ensure a multi-byte UTF-8 second rune is complete.
		rest := b[1:]
		if !utf8.FullRune(rest) {
			return nil, 0, true
		}
		_, size := utf8.DecodeRune(rest)
		if size <= 0 {
			size = 1
		}
		n := 1 + size
		payload := append([]byte(nil), b[:n]...)
		return &InputEvent{Kind: EventKey, Bytes: payload}, n, false
	}
}

func isIncompleteSGRPrefix(b []byte) bool {
	if len(b) < 3 || b[0] != 0x1b || b[1] != '[' || b[2] != '<' || len(b) > maxSGRLen {
		return false
	}
	for i := 3; i < len(b); i++ {
		if (b[i] < '0' || b[i] > '9') && b[i] != ';' {
			return false
		}
	}
	return true
}

func decodeSGRMouse(params []byte, final byte) *InputEvent {
	// Expect exactly 3 non-negative decimal fields: btn;x;y.
	p1 := bytes.IndexByte(params, ';')
	if p1 <= 0 {
		return nil
	}
	rest := params[p1+1:]
	p2 := bytes.IndexByte(rest, ';')
	if p2 <= 0 || p2+1 >= len(rest) {
		return nil
	}
	if bytes.IndexByte(rest[p2+1:], ';') >= 0 {
		return nil
	}
	btn, err1 := strconv.Atoi(string(params[:p1]))
	px, err2 := strconv.Atoi(string(rest[:p2]))
	py, err3 := strconv.Atoi(string(rest[p2+1:]))
	if err1 != nil || err2 != nil || err3 != nil {
		return nil
	}
	if final != 'M' {
		// Mouse releases ('m') are consumed silently.
		return nil
	}
	switch btn {
	case 0:
		return &InputEvent{
			Kind: EventMouseClick,
			X:    max(0, px-1),
			Y:    max(0, py-1),
		}
	case 64:
		return &InputEvent{Kind: EventMouseWheel, Delta: -3}
	case 65:
		return &InputEvent{Kind: EventMouseWheel, Delta: 3}
	default:
		// Other mouse buttons, modifiers, and drag/motion codes are consumed silently.
		return nil
	}
}

// trailingIncompleteUTF8Start returns the index in seg before any incomplete
// trailing multi-byte UTF-8 rune, or len(seg) if seg ends cleanly.
func trailingIncompleteUTF8Start(seg []byte) int {
	n := len(seg)
	if n == 0 {
		return 0
	}
	// Check up to the last 3 bytes for a multi-byte UTF-8 lead byte whose rune
	// is not yet complete.
	start := n - 3
	if start < 0 {
		start = 0
	}
	for i := n - 1; i >= start; i-- {
		if (seg[i] & 0xC0) != 0x80 {
			if !utf8.FullRune(seg[i:]) {
				return i
			}
			return n
		}
	}
	return n
}
