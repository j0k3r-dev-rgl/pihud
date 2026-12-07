package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// RGB represents an optional 24-bit color.
type RGB struct {
	R, G, B uint8
	Set     bool
}

func rgbHex(hex string) RGB {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		return RGB{}
	}
	r, err1 := strconv.ParseUint(hex[0:2], 16, 8)
	g, err2 := strconv.ParseUint(hex[2:4], 16, 8)
	b, err3 := strconv.ParseUint(hex[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return RGB{}
	}
	return RGB{R: uint8(r), G: uint8(g), B: uint8(b), Set: true}
}

// Style is a lightweight pure-Go RGB and text-attribute style.
// The zero value renders plain unstyled text.
type Style struct {
	FG       RGB
	BG       RGB
	Bold     bool
	Border   bool
	BorderFG RGB
	Width    int
}

// WithWidth returns a copy of Style that right-pads rendered lines to w cells.
func (s Style) WithWidth(w int) Style {
	s.Width = w
	return s
}

func (s Style) hasSGR() bool {
	return s.Bold || s.FG.Set || s.BG.Set
}

func (s Style) sgrPrefix() string {
	var b strings.Builder
	b.WriteString("\x1b[")
	first := true
	addSep := func() {
		if !first {
			b.WriteByte(';')
		}
		first = false
	}
	if s.Bold {
		addSep()
		b.WriteByte('1')
	}
	if s.FG.Set {
		addSep()
		b.WriteString("38;2;")
		b.WriteString(strconv.Itoa(int(s.FG.R)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(s.FG.G)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(s.FG.B)))
	}
	if s.BG.Set {
		addSep()
		b.WriteString("48;2;")
		b.WriteString(strconv.Itoa(int(s.BG.R)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(s.BG.G)))
		b.WriteByte(';')
		b.WriteString(strconv.Itoa(int(s.BG.B)))
	}
	b.WriteByte('m')
	return b.String()
}

// Render applies width padding (if set) and SGR attributes (if any) to text.
func (s Style) Render(text string) string {
	if s.Width > 0 {
		if d := s.Width - ansi.StringWidth(text); d > 0 {
			text += strings.Repeat(" ", d)
		}
	}
	if !s.hasSGR() || text == "" {
		return text
	}
	return s.sgrPrefix() + text + "\x1b[0m"
}

// Theme holds every style used by the HUD. The zero value renders plain text,
// which is what --once uses when stdout is not a TTY.
type Theme struct {
	Title     Style
	Dim       Style
	Accent    Style
	OK        Style
	Warn      Style
	Err       Style
	Cyan      Style
	Blue      Style
	Pink      Style
	Purple    Style
	Model     Style
	Effort    Style
	Card      Style
	CardTitle Style
	Selected  Style
	TabOn     Style
	TabOff    Style
	Pill      Style

	CardModel     Style
	CardGit       Style
	CardActivity  Style
	TitleModel    Style
	TitleGit      Style
	TitleActivity Style

	Styled bool
}

// DefaultTheme returns the SilkCircuit Neon color theme.
func DefaultTheme() Theme {
	return Theme{
		Title:     Style{Bold: true, FG: rgbHex("#7ee0a0")},
		Dim:       Style{FG: rgbHex("#a5abc1")},
		Accent:    Style{FG: rgbHex("#c77dff")},
		OK:        Style{FG: rgbHex("#7ee0a0")},
		Warn:      Style{FG: rgbHex("#ffd166")},
		Err:       Style{FG: rgbHex("#ff6b81")},
		Cyan:      Style{FG: rgbHex("#5ee7ff")},
		Blue:      Style{FG: rgbHex("#7aa2ff")},
		Pink:      Style{FG: rgbHex("#ff8fc3")},
		Purple:    Style{FG: rgbHex("#c77dff")},
		Model:     Style{Bold: true, FG: rgbHex("#5ee7ff")},
		Effort:    Style{Bold: true, FG: rgbHex("#ffd166")},
		Card:      Style{Border: true, BorderFG: rgbHex("#4a3b5e")},
		CardTitle: Style{Bold: true, FG: rgbHex("#c77dff")},
		Selected:  Style{BG: rgbHex("#4b2a6b"), FG: rgbHex("#ffffff")},
		TabOn:     Style{Bold: true, BG: rgbHex("#5ee7ff"), FG: rgbHex("#14202b")},
		TabOff:    Style{BG: rgbHex("#222438"), FG: rgbHex("#b9bed2")},
		Pill:      Style{Bold: true, BG: rgbHex("#7ee0a0"), FG: rgbHex("#10201a")},

		CardModel:     Style{Border: true, BorderFG: rgbHex("#2d6b7a")},
		CardGit:       Style{Border: true, BorderFG: rgbHex("#7a6b2d")},
		CardActivity:  Style{Border: true, BorderFG: rgbHex("#7a2d5a")},
		TitleModel:    Style{Bold: true, FG: rgbHex("#5ee7ff")},
		TitleGit:      Style{Bold: true, FG: rgbHex("#ffd166")},
		TitleActivity: Style{Bold: true, FG: rgbHex("#ff8fc3")},
		Styled:        true,
	}
}
