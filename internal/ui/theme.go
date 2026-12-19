package ui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// Palette is the fixed dark palette from docs/design.md / design-board.html.
type Palette struct {
	Bg      lipgloss.Color
	Surface lipgloss.Color
	Elev    lipgloss.Color
	Border  lipgloss.Color
	Text    lipgloss.Color
	Muted   lipgloss.Color
	Dim     lipgloss.Color
	Cyan    lipgloss.Color
	Teal    lipgloss.Color
	Blue    lipgloss.Color
	Amber   lipgloss.Color
	Red     lipgloss.Color
}

// Colors is the active terminal palette.
var Colors = Palette{
	Bg:      lipgloss.Color("#0b1016"),
	Surface: lipgloss.Color("#111a24"),
	Elev:    lipgloss.Color("#16222f"),
	Border:  lipgloss.Color("#223244"),
	Text:    lipgloss.Color("#e6edf5"),
	Muted:   lipgloss.Color("#9fb0c3"),
	Dim:     lipgloss.Color("#64768a"),
	Cyan:    lipgloss.Color("#4cc9f0"),
	Teal:    lipgloss.Color("#2dd4bf"),
	Blue:    lipgloss.Color("#5b9dff"),
	Amber:   lipgloss.Color("#f2b24c"),
	Red:     lipgloss.Color("#f07178"),
}

// st builds a plain foreground/background style.
func st(fg, bg lipgloss.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(fg).Background(bg)
}

// stBold builds a bold foreground/background style.
func stBold(fg, bg lipgloss.Color) lipgloss.Style {
	return st(fg, bg).Bold(true)
}

// swidth returns the terminal cell width of a string (ANSI aware).
func swidth(s string) int { return lipgloss.Width(s) }

// truncatePlain truncates plain text (no ANSI) to at most w cells, adding an
// ellipsis when cut.
func truncatePlain(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return runewidth.Truncate(s, w, "…")
}

// padRight pads plain text with spaces to exactly w cells (truncating if
// wider).
func padRight(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = truncatePlain(s, w)
	if diff := w - runewidth.StringWidth(s); diff > 0 {
		return s + spaces(diff)
	}
	return s
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}

// kbdStyle returns the key style used in the footer hints.
func kbdStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(Colors.Text).Background(Colors.Elev)
}

func hintLabelStyle() lipgloss.Style {
	return lipgloss.NewStyle().Foreground(Colors.Muted).Background(Colors.Surface)
}
