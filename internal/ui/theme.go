package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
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

// paint is a cheap, comparable style descriptor. Cells store an interned
// paint id in the per-frame canvas, so selection/menu/scrollbar overlays can
// restyle cells without re-rendering ANSI strings.
type paint struct {
	fg   lipgloss.Color
	bg   lipgloss.Color
	bold bool
}

func (p paint) lip() lipgloss.Style {
	s := lipgloss.NewStyle().Foreground(p.fg).Background(p.bg)
	if p.bold {
		s = s.Bold(true)
	}
	return s
}

// SelectionPaint is the highlight style used for drag-selected cells.
var SelectionPaint = paint{fg: Colors.Bg, bg: Colors.Cyan, bold: true}

// st builds a plain foreground/background paint.
func st(fg, bg lipgloss.Color) paint { return paint{fg: fg, bg: bg} }

// stBold builds a bold foreground/background paint.
func stBold(fg, bg lipgloss.Color) paint { return paint{fg: fg, bg: bg, bold: true} }

// swidth returns the terminal cell width of a string (ANSI aware).
func swidth(s string) int { return lipgloss.Width(s) }

// truncatePlain truncates plain text (no ANSI) to at most w cells, adding an
// ellipsis when cut. Widths use cellWidth so they match the canvas grid
// (ambiguous-width glyphs count as one cell, CJK as two).
func truncatePlain(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if swidth(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	var b strings.Builder
	used := 0
	limit := w - 1 // reserve the ellipsis cell
	for _, r := range s {
		rw := cellWidth(r)
		if used+rw > limit {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	b.WriteString("…")
	return b.String()
}

// padRight pads plain text with spaces to exactly w cells (truncating if
// wider).
func padRight(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = truncatePlain(s, w)
	if diff := w - swidth(s); diff > 0 {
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

// kbdStyle returns the key capsule style used in the footer hints.
func kbdStyle() paint { return st(Colors.Text, Colors.Elev) }

// kbdHoverStyle returns the hovered key capsule style.
func kbdHoverStyle() paint { return st(Colors.Text, Colors.Border) }

// hintLabelStyle returns the label style in the footer hints.
func hintLabelStyle() paint { return st(Colors.Muted, Colors.Surface) }

// hintLabelHoverStyle returns the hovered label style.
func hintLabelHoverStyle() paint { return st(Colors.Text, Colors.Surface) }

// Hover helpers shared by clickable regions.

func tabStyle(active, hovered bool) paint {
	switch {
	case active:
		return stBold(Colors.Cyan, Colors.Elev)
	case hovered:
		return stBold(Colors.Text, Colors.Elev)
	default:
		return st(Colors.Dim, Colors.Surface)
	}
}

func chipStyle(active, hovered bool) paint {
	switch {
	case active && hovered:
		return stBold(Colors.Cyan, Colors.Elev)
	case active:
		return stBold(Colors.Cyan, Colors.Bg)
	case hovered:
		return stBold(Colors.Text, Colors.Elev)
	default:
		return st(Colors.Dim, Colors.Bg)
	}
}

func crumbStyle(current, hovered bool) paint {
	switch {
	case current:
		return stBold(Colors.Text, Colors.Bg)
	case hovered:
		return stBold(Colors.Cyan, Colors.Bg)
	default:
		return st(Colors.Muted, Colors.Bg)
	}
}

func buttonStyle(b buttonSpec, hovered bool) paint {
	primary := b.primary
	switch {
	case primary && hovered:
		return stBold(Colors.Bg, Colors.Amber)
	case primary:
		return stBold(Colors.Amber, Colors.Elev)
	case hovered:
		return stBold(Colors.Text, Colors.Border)
	default:
		return st(Colors.Text, Colors.Elev)
	}
}
