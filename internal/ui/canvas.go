package ui

import (
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// runeWidthCache memoises per-rune cell widths measured with the same
// width definition as lipgloss.Width / ansi.StringWidth (ambiguous-width
// glyphs like ◆, │, █ count as one cell, CJK as two).
var runeWidthCache sync.Map

func cellWidth(r rune) int {
	if r >= 0x20 && r < 0x7f {
		return 1
	}
	if w, ok := runeWidthCache.Load(r); ok {
		return w.(int)
	}
	w := ansi.StringWidth(string(r))
	if w < 1 {
		w = 1
	}
	runeWidthCache.Store(r, w)
	return w
}

// Cell is one terminal cell of a rendered frame. R is 0 for the continuation
// cell of a double-width (CJK) rune; S indexes Frame.Styles.
type Cell struct {
	R rune
	S uint16
}

// SelRange is a normalized drag-selection range over row-major cell indices.
type SelRange struct {
	Active     bool
	Start, End int // inclusive linear indices (Start <= End)
}

// cellPos is a screen cell coordinate used by the selection anchor/focus.
type cellPos struct {
	X, Y int
}

// canvas is the plain cell grid every frame is painted into. Rendering,
// selection, scrollbars and context-menu overlays all operate on the same
// cells, so what is drawn, what drag-select copies and what hit-testing sees
// stay in sync (including CJK double-width cells).
type canvas struct {
	w, h  int
	cells []Cell
	// styles holds the interned paint table for this frame.
	styles   []paint
	styleMap map[paint]uint16
}

func newCanvas(w, h int) *canvas {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	cv := &canvas{w: w, h: h, cells: make([]Cell, w*h), styleMap: make(map[paint]uint16, 16)}
	def := cv.style(st(Colors.Text, Colors.Bg))
	for i := range cv.cells {
		cv.cells[i] = Cell{R: ' ', S: def}
	}
	return cv
}

func (c *canvas) style(p paint) uint16 {
	if id, ok := c.styleMap[p]; ok {
		return id
	}
	id := uint16(len(c.styles))
	c.styles = append(c.styles, p)
	c.styleMap[p] = id
	return id
}

func (c *canvas) idx(x, y int) int { return y*c.w + x }

// clearOrphan splits a double-width rune when one of its cells is about to
// be overwritten, turning the surviving half into a space so the grid never
// contains dangling wide runes/continuations after overlays.
func (c *canvas) clearOrphan(x, y int) {
	if x < 0 || x >= c.w || y < 0 || y >= c.h {
		return
	}
	idx := y*c.w + x
	cell := c.cells[idx]
	if cell.R == 0 {
		if x > 0 {
			prev := &c.cells[idx-1]
			if prev.R != 0 && cellWidth(prev.R) == 2 {
				prev.R = ' '
			}
		}
		c.cells[idx].R = ' '
		return
	}
	if cell.R != 0 && cellWidth(cell.R) == 2 && x+1 < c.w && c.cells[idx+1].R == 0 {
		c.cells[idx+1].R = ' '
	}
	c.cells[idx].R = ' '
}

// writeText paints text at (x, y), clipping at the right edge. Double-width
// runes occupy two cells (rune + continuation 0).
func (c *canvas) writeText(x, y int, text string, p paint) {
	if y < 0 || y >= c.h || text == "" {
		return
	}
	id := c.style(p)
	for _, r := range text {
		if x >= c.w {
			break
		}
		rw := cellWidth(r)
		if x+rw > c.w {
			break
		}
		if x >= 0 {
			c.clearOrphan(x, y)
			if rw == 2 {
				c.clearOrphan(x+1, y)
				c.cells[y*c.w+x+1] = Cell{R: 0, S: id}
			}
			c.cells[y*c.w+x] = Cell{R: r, S: id}
		}
		x += rw
	}
}

// fillSpaces paints [x0, x1) on row y with spaces using p.
func (c *canvas) fillSpaces(x0, x1, y int, p paint) {
	if y < 0 || y >= c.h {
		return
	}
	if x0 < 0 {
		x0 = 0
	}
	if x1 > c.w {
		x1 = c.w
	}
	if x1 <= x0 {
		return
	}
	id := c.style(p)
	for x := x0; x < x1; x++ {
		c.clearOrphan(x, y)
		c.cells[y*c.w+x] = Cell{R: ' ', S: id}
	}
	if x1 < c.w {
		c.clearOrphan(x1, y)
	}
}

// applySelection highlights the selected cells with SelectionPaint. Partner
// cells of wide runes are included so CJK text highlights as a whole.
func (c *canvas) applySelection(sel SelRange) {
	if !sel.Active {
		return
	}
	n := len(c.cells)
	s, e := sel.Start, sel.End
	if s < 0 {
		s = 0
	}
	if e >= n {
		e = n - 1
	}
	if s > e {
		return
	}
	sid := c.style(SelectionPaint)
	if s > 0 && c.cells[s].R == 0 {
		c.cells[s-1].S = sid
	}
	for i := s; i <= e; i++ {
		c.cells[i].S = sid
		if c.cells[i].R == 0 && i > 0 {
			c.cells[i-1].S = sid
		}
		if c.cells[i].R != 0 && i+1 < n && c.cells[i+1].R == 0 {
			c.cells[i+1].S = sid
		}
	}
}

// render turns the grid into the ANSI frame string.
func (c *canvas) render() string {
	if len(c.styles) == 0 {
		return ""
	}
	lips := make([]lipgloss.Style, len(c.styles))
	for i, p := range c.styles {
		lips[i] = p.lip()
	}
	var b strings.Builder
	b.Grow(c.w*c.h + c.h)
	for y := 0; y < c.h; y++ {
		if y > 0 {
			b.WriteByte('\n')
		}
		row := c.cells[y*c.w : (y+1)*c.w]
		for x := 0; x < c.w; {
			cell := row[x]
			if cell.R == 0 {
				x++
				continue
			}
			stID := cell.S
			var run strings.Builder
			for x < c.w {
				cc := row[x]
				if cc.R == 0 {
					x++
					continue
				}
				if cc.S != stID {
					break
				}
				wd := cellWidth(cc.R)
				run.WriteRune(cc.R)
				x += wd
			}
			b.WriteString(lips[stID].Render(run.String()))
		}
	}
	return b.String()
}

// makeSelRange normalizes anchor→focus into an ordered linear cell range.
func makeSelRange(w, h int, a, b cellPos) SelRange {
	if w < 1 || h < 1 {
		return SelRange{}
	}
	clamp := func(p cellPos) cellPos {
		if p.X < 0 {
			p.X = 0
		}
		if p.X >= w {
			p.X = w - 1
		}
		if p.Y < 0 {
			p.Y = 0
		}
		if p.Y >= h {
			p.Y = h - 1
		}
		return p
	}
	a, b = clamp(a), clamp(b)
	ai, bi := a.Y*w+a.X, b.Y*w+b.X
	if ai > bi {
		ai, bi = bi, ai
	}
	return SelRange{Active: true, Start: ai, End: bi}
}

// selectedText extracts the text covered by sel from a cell grid. Trailing
// spaces per line are trimmed, continuation cells of wide runes are skipped
// (and the whole rune included when the selection starts on its second half).
// The returned count is the number of runes excluding line breaks.
func selectedText(cells []Cell, w, h int, sel SelRange) (string, int) {
	if !sel.Active || w < 1 || h < 1 || len(cells) < w*h {
		return "", 0
	}
	s, e := sel.Start, sel.End
	if s < 0 {
		s = 0
	}
	if e >= w*h {
		e = w*h - 1
	}
	if s > e {
		return "", 0
	}
	y0, x0 := s/w, s%w
	y1, x1 := e/w, e%w
	var lines []string
	for y := y0; y <= y1; y++ {
		xs, xe := 0, w-1
		if y == y0 {
			xs = x0
		}
		if y == y1 {
			xe = x1
		}
		var b strings.Builder
		for x := xs; x <= xe; x++ {
			r := cells[y*w+x].R
			if r == 0 {
				if x == xs && x > 0 {
					r = cells[y*w+x-1].R
				} else {
					continue
				}
			}
			b.WriteRune(r)
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	text := strings.Join(lines, "\n")
	count := 0
	for _, r := range text {
		if r != '\n' && r != '\r' {
			count++
		}
	}
	return text, count
}

// Frame text helpers ---------------------------------------------------------

// CellAt returns the rune painted at (x, y), or 0 when out of bounds or on a
// wide-rune continuation cell.
func (f *Frame) CellAt(x, y int) rune {
	if f == nil || x < 0 || y < 0 || x >= f.W || y >= f.H || len(f.Grid) < f.W*f.H {
		return 0
	}
	return f.Grid[y*f.W+x].R
}

// RowText returns the plain text of screen row y without trailing spaces.
func (f *Frame) RowText(y int) string {
	if f == nil || y < 0 || y >= f.H || len(f.Grid) < f.W*f.H {
		return ""
	}
	var b strings.Builder
	for x := 0; x < f.W; x++ {
		r := f.Grid[y*f.W+x].R
		if r == 0 {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(b.String(), " ")
}

// CellPaintAt returns the paint applied to the cell at (x, y).
func (f *Frame) CellPaintAt(x, y int) paint {
	if f == nil || x < 0 || y < 0 || x >= f.W || y >= f.H || len(f.Grid) < f.W*f.H {
		return paint{}
	}
	id := int(f.Grid[y*f.W+x].S)
	if id < 0 || id >= len(f.Styles) {
		return paint{}
	}
	return f.Styles[id]
}

// SelectedText extracts the currently highlighted selection (empty when none).
func (f *Frame) SelectedText() (string, int) {
	if f == nil || !f.Sel.Active {
		return "", 0
	}
	return selectedText(f.Grid, f.W, f.H, f.Sel)
}
