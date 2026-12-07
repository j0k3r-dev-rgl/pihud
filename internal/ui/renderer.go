package ui

import (
	"bytes"
	"io"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// CellAttr holds SGR visual attributes for a single screen cell.
type CellAttr struct {
	FG   RGB
	BG   RGB
	Bold bool
}

// Cell represents one terminal column in the cell grid.
// Width == 1 for normal cells, 2 for the leading cell of a wide grapheme,
// and 0 for the trailing continuation cell of a wide grapheme.
type Cell struct {
	Text  string
	Width int
	Attr  CellAttr
}

var blankCell = Cell{Text: " ", Width: 1}

// Buffer is a 2D grid of terminal cells.
type Buffer struct {
	width  int
	height int
	cells  []Cell
}

// NewBuffer creates a width x height cell grid filled with blank cells.
func NewBuffer(width, height int) *Buffer {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	b := &Buffer{
		width:  width,
		height: height,
		cells:  make([]Cell, width*height),
	}
	b.Clear()
	return b
}

// Clear resets every cell in the buffer to a plain blank space.
func (b *Buffer) Clear() {
	for i := range b.cells {
		b.cells[i] = blankCell
	}
}

// SetLine parses an SGR-styled line into row y of the buffer, clearing any
// remaining columns in the row to plain spaces.
func (b *Buffer) SetLine(y int, line string) {
	if y < 0 || y >= b.height || b.width <= 0 {
		return
	}
	rowStart := y * b.width
	for x := 0; x < b.width; x++ {
		b.cells[rowStart+x] = blankCell
	}

	col := 0
	var attr CellAttr
	for len(line) > 0 && col < b.width {
		if line[0] == 0x1b {
			consumed, nextAttr, ok := parseEscape(line, attr)
			if ok {
				attr = nextAttr
				line = line[consumed:]
				continue
			}
			line = line[1:]
			continue
		}
		// Find next escape byte to scan plain text efficiently.
		nextEsc := strings.IndexByte(line, 0x1b)
		seg := line
		if nextEsc >= 0 {
			seg = line[:nextEsc]
			line = line[nextEsc:]
		} else {
			line = ""
		}
		for len(seg) > 0 && col < b.width {
			cluster, rest, w := nextGrapheme(seg)
			seg = rest
			if w <= 0 {
				continue
			}
			if w >= 2 {
				if col+1 >= b.width {
					// Wide glyph does not fit in the last column; leave blank.
					b.cells[rowStart+col] = Cell{Text: " ", Width: 1, Attr: attr}
					col = b.width
					break
				}
				b.cells[rowStart+col] = Cell{Text: cluster, Width: 2, Attr: attr}
				b.cells[rowStart+col+1] = Cell{Text: "", Width: 0, Attr: attr}
				col += 2
				continue
			}
			b.cells[rowStart+col] = Cell{Text: cluster, Width: 1, Attr: attr}
			col++
		}
	}
}

// nextGrapheme returns the first grapheme cluster, the remaining string, and
// its terminal cell display width.
func nextGrapheme(s string) (cluster, rest string, width int) {
	cluster, width = ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
	if cluster == "" && len(s) > 0 {
		return s[:1], s[1:], 0
	}
	return cluster, s[len(cluster):], width
}

// parseEscape skips a CSI or OSC sequence at the start of s and updates attr
// for SGR (CSI ... m) sequences.
func parseEscape(s string, attr CellAttr) (int, CellAttr, bool) {
	if len(s) < 2 || s[0] != 0x1b {
		return 0, attr, false
	}
	switch s[1] {
	case '[':
		end := 2
		for end < len(s) && (s[end] < 0x40 || s[end] > 0x7e) {
			end++
		}
		if end >= len(s) {
			return len(s), attr, true
		}
		if s[end] == 'm' {
			attr = applySGR(attr, s[2:end])
		}
		return end + 1, attr, true
	case ']':
		// OSC terminated by BEL or ST (\x1b\\).
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1, attr, true
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2, attr, true
			}
		}
		return len(s), attr, true
	default:
		return 2, attr, true
	}
}

func applySGR(attr CellAttr, params string) CellAttr {
	if params == "" {
		return CellAttr{}
	}
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		code, err := strconv.Atoi(parts[i])
		if err != nil {
			continue
		}
		switch code {
		case 0:
			attr = CellAttr{}
		case 1:
			attr.Bold = true
		case 22:
			attr.Bold = false
		case 39:
			attr.FG = RGB{}
		case 49:
			attr.BG = RGB{}
		case 38:
			if i+4 < len(parts) && parts[i+1] == "2" {
				r, err1 := strconv.Atoi(parts[i+2])
				g, err2 := strconv.Atoi(parts[i+3])
				b, err3 := strconv.Atoi(parts[i+4])
				if err1 == nil && err2 == nil && err3 == nil {
					attr.FG = RGB{R: uint8(r), G: uint8(g), B: uint8(b), Set: true}
				}
				i += 4
			}
		case 48:
			if i+4 < len(parts) && parts[i+1] == "2" {
				r, err1 := strconv.Atoi(parts[i+2])
				g, err2 := strconv.Atoi(parts[i+3])
				b, err3 := strconv.Atoi(parts[i+4])
				if err1 == nil && err2 == nil && err3 == nil {
					attr.BG = RGB{R: uint8(r), G: uint8(g), B: uint8(b), Set: true}
				}
				i += 4
			}
		}
	}
	return attr
}

// Renderer maintains front and back cell grids and emits minimal in-place
// diffs (CUP + SGR + cell glyphs only) in a single Write per changed frame.
type Renderer struct {
	width  int
	height int
	front  *Buffer
	back   *Buffer
	buf    bytes.Buffer
	valid  bool
}

// NewRenderer allocates a double-buffered cell renderer for width x height.
func NewRenderer(width, height int) *Renderer {
	return &Renderer{
		width:  width,
		height: height,
		front:  NewBuffer(width, height),
		back:   NewBuffer(width, height),
	}
}

// Resize reallocates the cell grids and forces a full in-place repaint on the
// next Flush.
func (r *Renderer) Resize(width, height int) {
	if width == r.width && height == r.height && r.front != nil && r.back != nil {
		return
	}
	r.width = width
	r.height = height
	r.front = NewBuffer(width, height)
	r.back = NewBuffer(width, height)
	r.valid = false
}

// SetLines populates the back buffer from styled lines (truncated/padded to
// width, remaining rows cleared to blanks).
func (r *Renderer) SetLines(lines []string) {
	if r.back == nil {
		return
	}
	for y := 0; y < r.height; y++ {
		if y < len(lines) {
			r.back.SetLine(y, lines[y])
		} else {
			r.back.SetLine(y, "")
		}
	}
}

// Flush diffs back against front into a single buffer and writes it in one
// io.Writer.Write call. When no cells changed, it writes 0 bytes without
// calling w.Write.
func (r *Renderer) Flush(w io.Writer) (int, error) {
	if r.width <= 0 || r.height <= 0 || r.back == nil || r.front == nil {
		return 0, nil
	}
	r.buf.Reset()
	curX, curY := -1, -1
	var curAttr CellAttr
	attrKnown := false

	emitCell := func(x, y int, cell Cell) {
		if cell.Width <= 0 {
			return
		}
		if curY != y || curX != x {
			r.buf.WriteString("\x1b[")
			r.buf.WriteString(strconv.Itoa(y + 1))
			r.buf.WriteByte(';')
			r.buf.WriteString(strconv.Itoa(x + 1))
			r.buf.WriteByte('H')
			curY = y
			curX = x
		}
		if !attrKnown || cell.Attr != curAttr {
			writeSGRDiff(&r.buf, curAttr, cell.Attr, attrKnown)
			curAttr = cell.Attr
			attrKnown = true
		}
		r.buf.WriteString(cell.Text)
		curX += cell.Width
		if curX >= r.width {
			// Avoid relying on terminal pending-wrap behavior at the right margin.
			curX = -1
		}
	}

	for y := 0; y < r.height; y++ {
		rowStart := y * r.width
		for x := 0; x < r.width; x++ {
			idx := rowStart + x
			bCell := r.back.cells[idx]
			if r.valid && bCell == r.front.cells[idx] {
				continue
			}
			if bCell.Width == 0 {
				// Continuation cell of a wide glyph: if its leading cell was not
				// emitted earlier in this frame, re-emit the leading cell so both
				// columns stay aligned.
				if x > 0 {
					lead := r.back.cells[idx-1]
					if lead.Width == 2 && (!r.valid || lead == r.front.cells[idx-1]) {
						emitCell(x-1, y, lead)
					}
				}
				continue
			}
			emitCell(x, y, bCell)
		}
	}

	if r.buf.Len() == 0 {
		r.valid = true
		return 0, nil
	}
	if attrKnown && curAttr != (CellAttr{}) {
		r.buf.WriteString("\x1b[0m")
	}

	n, err := w.Write(r.buf.Bytes())
	if err != nil {
		return n, err
	}
	copy(r.front.cells, r.back.cells)
	r.valid = true
	return n, nil
}

func writeSGRDiff(buf *bytes.Buffer, from, to CellAttr, known bool) {
	if to == (CellAttr{}) {
		buf.WriteString("\x1b[0m")
		return
	}
	buf.WriteString("\x1b[")
	first := true
	sep := func() {
		if !first {
			buf.WriteByte(';')
		}
		first = false
	}
	if !known {
		sep()
		buf.WriteByte('0')
		from = CellAttr{}
	}
	if to.Bold != from.Bold {
		sep()
		if to.Bold {
			buf.WriteByte('1')
		} else {
			buf.WriteString("22")
		}
	}
	if to.FG != from.FG {
		sep()
		if to.FG.Set {
			buf.WriteString("38;2;")
			buf.WriteString(strconv.Itoa(int(to.FG.R)))
			buf.WriteByte(';')
			buf.WriteString(strconv.Itoa(int(to.FG.G)))
			buf.WriteByte(';')
			buf.WriteString(strconv.Itoa(int(to.FG.B)))
		} else {
			buf.WriteString("39")
		}
	}
	if to.BG != from.BG {
		sep()
		if to.BG.Set {
			buf.WriteString("48;2;")
			buf.WriteString(strconv.Itoa(int(to.BG.R)))
			buf.WriteByte(';')
			buf.WriteString(strconv.Itoa(int(to.BG.G)))
			buf.WriteByte(';')
			buf.WriteString(strconv.Itoa(int(to.BG.B)))
		} else {
			buf.WriteString("49")
		}
	}
	buf.WriteByte('m')
}
