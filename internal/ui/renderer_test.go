package ui

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"pihud/internal/sources"
)

type writeCounter struct {
	buf    bytes.Buffer
	writes int
}

func (w *writeCounter) Write(p []byte) (int, error) {
	w.writes++
	return w.buf.Write(p)
}

func (w *writeCounter) Reset() {
	w.buf.Reset()
	w.writes = 0
}

// assertNoForbiddenEscapes proves that output never contains scrolling-region,
// line-erase, synchronized-output, cell-motion, focus-reporting, DECRQM, or
// Kitty keyboard sequences.
func assertNoForbiddenEscapes(t *testing.T, data string) {
	t.Helper()
	forbidden := []struct {
		name string
		re   *regexp.Regexp
	}{
		{"DECSTBM", regexp.MustCompile(`\x1b\[[0-9;]*r`)},
		{"SU/SD/IL/DL", regexp.MustCompile(`\x1b\[[0-9;]*[STLM]`)},
		{"CSI K (EL)", regexp.MustCompile(`\x1b\[[0-9;]*K`)},
		{"SyncOutput ?2026", regexp.MustCompile(`\x1b\[\?2026[hl]`)},
		{"CellMotion ?1002", regexp.MustCompile(`\x1b\[\?1002[hl]`)},
		{"ReportFocus ?1004", regexp.MustCompile(`\x1b\[\?1004[hl]`)},
		{"DECRQM", regexp.MustCompile(`\x1b\[\?[0-9;]*\$p`)},
		{"Kitty keyboard", regexp.MustCompile(`\x1b\[(?:>[0-9;]*|\?)u`)},
	}
	for _, f := range forbidden {
		if loc := f.re.FindString(data); loc != "" {
			t.Fatalf("forbidden escape %s found (%q) in output %q", f.name, loc, data)
		}
	}
}

// virtualTerminal replays only CSI row;col H, CSI ... m, and UTF-8 graphemes
// into a cell grid so we can verify in-place diff accuracy without a real PTY.
type virtualTerminal struct {
	w, h  int
	cells [][]string
	x, y  int
}

func newVirtualTerminal(w, h int) *virtualTerminal {
	vt := &virtualTerminal{w: w, h: h, cells: make([][]string, h)}
	for r := 0; r < h; r++ {
		vt.cells[r] = make([]string, w)
		for c := 0; c < w; c++ {
			vt.cells[r][c] = " "
		}
	}
	return vt
}

func (vt *virtualTerminal) apply(t *testing.T, stream string) {
	t.Helper()
	assertNoForbiddenEscapes(t, stream)
	for len(stream) > 0 {
		if stream[0] == 0x1b {
			if len(stream) < 2 || stream[1] != '[' {
				t.Fatalf("unexpected non-CSI escape in renderer stream: %q", stream)
			}
			end := 2
			for end < len(stream) && (stream[end] < 0x40 || stream[end] > 0x7e) {
				end++
			}
			if end >= len(stream) {
				t.Fatalf("unterminated CSI sequence: %q", stream)
			}
			params := stream[2:end]
			final := stream[end]
			stream = stream[end+1:]
			switch final {
			case 'H':
				row, col := 1, 1
				if params != "" {
					_, _ = fmt.Sscanf(params, "%d;%d", &row, &col)
				}
				vt.y = row - 1
				vt.x = col - 1
			case 'm':
				// SGR attribute transition; accepted.
			default:
				t.Fatalf("unexpected CSI final %q (params=%q)", final, params)
			}
			continue
		}
		cluster, rest, width := nextGrapheme(stream)
		stream = rest
		if width <= 0 {
			continue
		}
		if vt.y < 0 || vt.y >= vt.h || vt.x < 0 || vt.x >= vt.w {
			t.Fatalf("cursor out of bounds (%d,%d) for %dx%d when writing %q", vt.x, vt.y, vt.w, vt.h, cluster)
		}
		if width == 2 {
			if vt.x+1 >= vt.w {
				t.Fatalf("wide glyph %q overflowed right margin at x=%d width=%d", cluster, vt.x, vt.w)
			}
			vt.cells[vt.y][vt.x] = cluster
			vt.cells[vt.y][vt.x+1] = ""
			vt.x += 2
		} else {
			vt.cells[vt.y][vt.x] = cluster
			vt.x++
		}
	}
}

func (vt *virtualTerminal) rowText(y int) string {
	return strings.Join(vt.cells[y], "")
}

func TestRendererUnchangedFrameWritesZeroBytes(t *testing.T) {
	r := NewRenderer(20, 4)
	lines := []string{
		"header",
		"line one",
		"line two",
		"footer",
	}
	r.SetLines(lines)
	var out writeCounter
	n, err := r.Flush(&out)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 || out.writes != 1 {
		t.Fatalf("expected 1 write on initial frame, got n=%d writes=%d", n, out.writes)
	}
	assertNoForbiddenEscapes(t, out.buf.String())

	// Identical second frame must write 0 bytes and perform 0 Write calls.
	out.Reset()
	r.SetLines(lines)
	n, err = r.Flush(&out)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || out.writes != 0 || out.buf.Len() != 0 {
		t.Fatalf("unchanged frame must write 0 bytes, got n=%d writes=%d data=%q", n, out.writes, out.buf.String())
	}
}

func TestRendererSingleCellAndScrollInPlaceDiff(t *testing.T) {
	r := NewRenderer(20, 4)
	vt := newVirtualTerminal(20, 4)
	var out writeCounter

	theme := DefaultTheme()
	frame1 := []string{
		theme.Cyan.Render("header"),
		"row 001",
		"row 002",
		theme.Dim.Render("footer"),
	}
	r.SetLines(frame1)
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if got := strings.TrimRight(vt.rowText(1), " "); got != "row 001" {
		t.Fatalf("row 1 mismatch: %q", got)
	}

	// Single-cell change on row 1 col 6 ('1' -> '9'): must emit only minimal CUP + glyph.
	out.Reset()
	frame2 := []string{
		theme.Cyan.Render("header"),
		"row 009",
		"row 002",
		theme.Dim.Render("footer"),
	}
	r.SetLines(frame2)
	n, err := r.Flush(&out)
	if err != nil {
		t.Fatal(err)
	}
	if out.writes != 1 {
		t.Fatalf("expected single atomic write, got %d", out.writes)
	}
	diff := out.buf.String()
	assertNoForbiddenEscapes(t, diff)
	if !strings.Contains(diff, "\x1b[2;7H") || strings.Contains(diff, "header") || strings.Contains(diff, "footer") {
		t.Fatalf("single-cell diff rewrote unchanged rows: n=%d diff=%q", n, diff)
	}
	vt.apply(t, diff)
	if got := strings.TrimRight(vt.rowText(1), " "); got != "row 009" {
		t.Fatalf("row 1 after single-cell diff: %q", got)
	}

	// Scroll middle rows while keeping fixed header and footer untouched.
	out.Reset()
	frame3 := []string{
		theme.Cyan.Render("header"),
		"row 002",
		"row 003",
		theme.Dim.Render("footer"),
	}
	r.SetLines(frame3)
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	scrollDiff := out.buf.String()
	assertNoForbiddenEscapes(t, scrollDiff)
	if strings.Contains(scrollDiff, "header") || strings.Contains(scrollDiff, "footer") {
		t.Fatalf("scroll diff should not rewrite unchanged header/footer: %q", scrollDiff)
	}
	vt.apply(t, scrollDiff)
	if strings.TrimRight(vt.rowText(1), " ") != "row 002" || strings.TrimRight(vt.rowText(2), " ") != "row 003" {
		t.Fatalf("scroll mismatch: row1=%q row2=%q", vt.rowText(1), vt.rowText(2))
	}
}

func TestRendererWideCJKAndEmojiOverwriteWithoutDrift(t *testing.T) {
	r := NewRenderer(12, 3)
	vt := newVirtualTerminal(12, 3)
	var out writeCounter

	// Write wide CJK + emoji + ASCII.
	r.SetLines([]string{
		"漢字ab🚀cd",
		"abcdef123456",
		"12345678901漢", // wide char at last column must not overflow!
	})
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if got := strings.TrimRight(vt.rowText(0), " "); got != "漢字ab🚀cd" {
		t.Fatalf("initial wide row mismatch: %q", got)
	}

	// Overwrite wide CJK with narrow ASCII and narrow ASCII with wide CJK.
	out.Reset()
	r.SetLines([]string{
		"XYZWab!!cd",
		"ab漢字ef1234",
		"123456789012",
	})
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if got := strings.TrimRight(vt.rowText(0), " "); got != "XYZWab!!cd" {
		t.Fatalf("narrow-over-wide row mismatch: %q", got)
	}
	if got := strings.TrimRight(vt.rowText(1), " "); got != "ab漢字ef1234" {
		t.Fatalf("wide-over-narrow row mismatch: %q", got)
	}
	if got := strings.TrimRight(vt.rowText(2), " "); got != "123456789012" {
		t.Fatalf("right-edge overwrite mismatch: %q", got)
	}

	// Overwrite wide glyph with another wide glyph at same columns.
	out.Reset()
	r.SetLines([]string{
		"XYZWab!!cd",
		"ab語文ef1234",
		"123456789012",
	})
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if got := strings.TrimRight(vt.rowText(1), " "); got != "ab語文ef1234" {
		t.Fatalf("wide-over-wide row mismatch: %q", got)
	}

	// Shift wide glyphs by 1 column (overlapping half of previous wide cells).
	out.Reset()
	r.SetLines([]string{
		" 漢字ab🚀c",
		"a語文ef12345",
		"漢字12345678",
	})
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if got := strings.TrimRight(vt.rowText(0), " "); got != " 漢字ab🚀c" {
		t.Fatalf("shifted wide row 0 mismatch: %q", got)
	}
	if got := strings.TrimRight(vt.rowText(1), " "); got != "a語文ef12345" {
		t.Fatalf("shifted wide row 1 mismatch: %q", got)
	}
	if got := strings.TrimRight(vt.rowText(2), " "); got != "漢字12345678" {
		t.Fatalf("shifted wide row 2 mismatch: %q", got)
	}
}

func TestRendererResizeAndFullModelParity(t *testing.T) {
	st := sources.State{
		SessionPath: "/session",
		SessionID:   "s1",
		Cwd:         "/repo",
		Session:     sources.Session{Model: "provider/model", Thinking: "high", Context: 12000, Limit: 200000, Input: 100, Output: 50, TPS: 42},
		SessionTasks: []sources.Task{
			{ID: "t1", Name: "worker", Status: "running", Model: "provider/m", Activity: "running tests"},
		},
	}
	m := Model{Width: 38, Height: 20, T: DefaultTheme(), State: st}
	r := NewRenderer(m.Width, m.Height)
	vt := newVirtualTerminal(m.Width, m.Height)
	var out writeCounter

	r.SetLines(m.ViewLines())
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if !strings.Contains(vt.rowText(0), "j0k3r-hub") {
		t.Fatalf("header missing after model render: %q", vt.rowText(0))
	}

	// Resize to wider viewport and re-render cleanly in-place.
	m.Width, m.Height = 60, 24
	r.Resize(m.Width, m.Height)
	vt = newVirtualTerminal(m.Width, m.Height)
	out.Reset()
	r.SetLines(m.ViewLines())
	if _, err := r.Flush(&out); err != nil {
		t.Fatal(err)
	}
	vt.apply(t, out.buf.String())
	if !strings.Contains(vt.rowText(0), "j0k3r-hub") {
		t.Fatalf("header missing after resize: %q", vt.rowText(0))
	}
	if !strings.Contains(ansi.Strip(vt.rowText(m.Height-1)), "auto") {
		t.Fatalf("footer missing after resize: %q", vt.rowText(m.Height-1))
	}

	// Every tab across narrow/medium/wide widths flushes cleanly with zero forbidden escapes.
	for _, w := range []int{20, 38, 80} {
		r.Resize(w, 20)
		vt = newVirtualTerminal(w, 20)
		for tab := 0; tab < 5; tab++ {
			m.Width, m.Height, m.Tab = w, 20, tab
			out.Reset()
			r.SetLines(m.ViewLines())
			if _, err := r.Flush(&out); err != nil {
				t.Fatal(err)
			}
			vt.apply(t, out.buf.String())
			if !strings.Contains(vt.rowText(0), "j0k3r-hub") {
				t.Fatalf("width %d tab %d missing header: %q", w, tab, vt.rowText(0))
			}
		}
	}
}
