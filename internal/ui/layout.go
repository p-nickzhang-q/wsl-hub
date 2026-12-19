package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// Rect is a half-open screen rectangle in terminal cells (0-based).
type Rect struct {
	X, Y, W, H int
}

// Contains reports whether (x, y) lies inside the rectangle.
func (r Rect) Contains(x, y int) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Empty reports whether the rectangle has no area.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// HitKind identifies the class of clickable region.
type HitKind string

const (
	HitTab    HitKind = "tab"
	HitChip   HitKind = "chip"
	HitCrumb  HitKind = "crumb"
	HitRow    HitKind = "row"
	HitButton HitKind = "button"
)

// Hit is one clickable region recorded by the shared layout.
type Hit struct {
	Kind  HitKind
	ID    string // tab/chip/button id, crumb path, row item key
	Item  string // stable identity for double-click detection (rows) or path (crumbs)
	Index int    // row: index into the filtered item list; crumb: segment index
	Rect  Rect
}

// WheelTarget selects what a mouse wheel event scrolls.
type WheelTarget int

const (
	WheelList WheelTarget = iota
	WheelPreview
)

// Frame is the layout description shared by View (rendering) and mouse
// handling (hit testing). Both are produced by renderScreen.
type Frame struct {
	W, H        int
	View        View
	Help        bool
	Modal       bool
	Tiny        bool
	ShowPreview bool
	List        Rect
	Preview     Rect
	PreviewBody Rect
	PreviewMax  int // max preview scroll offset
	PreviewAt   int // preview scroll used for this frame
	ListTop     int // first list line shown
	ListLines   int // total list lines
	ButtonsY    int
	Hits        []Hit
}

// HitAt returns the last (topmost) hit containing (x, y), or nil.
func (f *Frame) HitAt(x, y int) *Hit {
	if f == nil {
		return nil
	}
	for i := len(f.Hits) - 1; i >= 0; i-- {
		h := &f.Hits[i]
		if h.Rect.Contains(x, y) {
			return h
		}
	}
	return nil
}

// WheelTarget decides whether the pointer is over the preview pane or the
// list. Anything outside the preview (including header/footer) scrolls the
// list.
func (f *Frame) WheelTarget(x, y int) WheelTarget {
	if f == nil {
		return WheelList
	}
	if f.ShowPreview && !f.Preview.Empty() && f.Preview.Contains(x, y) {
		return WheelPreview
	}
	return WheelList
}

// HitsOfKind returns all recorded hits of a kind, in layout order.
func (f *Frame) HitsOfKind(kind HitKind) []Hit {
	if f == nil {
		return nil
	}
	var out []Hit
	for _, h := range f.Hits {
		if h.Kind == kind {
			out = append(out, h)
		}
	}
	return out
}

// geometry holds the screen split for one frame.
type geometry struct {
	W, H        int
	Tiny        bool
	ShowPreview bool
	HeaderY     int
	PathbarY    int // -1 when absent
	FilterY     int // -1 when absent
	MainY       int
	MainH       int
	StatusY     int // -1 when absent
	FooterY     int
	ListW       int
	SepX        int // -1 when no preview
	PreviewX    int
	PreviewW    int
}

// computeGeometry splits w×h into header, optional pathbar, filter, main
// area, status and footer. It is used by both Update (page sizes) and render.
func computeGeometry(w, h int, view View, help bool) geometry {
	g := geometry{W: w, H: h, HeaderY: 0, PathbarY: -1, FilterY: -1, StatusY: -1, SepX: -1}
	if w < 50 || h < 12 {
		g.Tiny = true
		return g
	}
	g.FooterY = h - 1
	if help {
		g.MainY = 1
		g.MainH = g.FooterY - g.MainY
	} else {
		g.PathbarY = -1
		if view == ViewFiles {
			g.PathbarY = 1
		}
		g.FilterY = 1
		if g.PathbarY >= 0 {
			g.FilterY = 2
		}
		g.MainY = g.FilterY + 1
		g.StatusY = h - 2
		g.MainH = g.StatusY - g.MainY
	}
	if g.MainH < 1 {
		g.MainH = 1
	}
	if w >= 76 {
		g.ShowPreview = true
		pw := w * 42 / 100
		if pw < 28 {
			pw = 28
		}
		if pw > 52 {
			pw = 52
		}
		if maxPW := w - 37; pw > maxPW {
			pw = maxPW
		}
		g.PreviewW = pw
		g.ListW = w - pw - 1
		g.SepX = g.ListW
		g.PreviewX = g.ListW + 1
	} else {
		g.ListW = w
	}
	return g
}

// lineBuilder composes one screen row out of styled segments while tracking
// the exact cell cursor, so clickable rectangles line up with rendering.
type lineBuilder struct {
	w     int
	b     strings.Builder
	x     int
	limit int // soft cursor cap; defaults to w
}

func newLine(w int) *lineBuilder { return &lineBuilder{w: w, limit: w} }

func (l *lineBuilder) width() int { return l.x }

// add writes text (truncated to the remaining width) with the given style
// and returns the x position where the text was placed.
func (l *lineBuilder) add(text string, style lipgloss.Style) int {
	start := l.x
	if l.x >= l.limit {
		return start
	}
	rem := l.limit - l.x
	text = truncatePlain(text, rem)
	if text == "" {
		return start
	}
	l.b.WriteString(style.Render(text))
	l.x += swidth(text)
	return start
}

// padTo fills with styled spaces up to absolute x.
func (l *lineBuilder) padTo(x int, style lipgloss.Style) {
	if x > l.limit {
		x = l.limit
	}
	if x <= l.x {
		return
	}
	l.b.WriteString(style.Render(spaces(x - l.x)))
	l.x = x
}

// fill pads the row to its full width.
func (l *lineBuilder) fill(style lipgloss.Style) { l.padTo(l.w, style) }

func (l *lineBuilder) String() string { return l.b.String() }

// clickInfo stores the previous row click for double-click detection.
type clickInfo struct {
	valid bool
	view  View
	item  string
	y     int
	at    time.Time
}

// DoubleClickWindow is the maximum gap between two clicks on the same row
// that counts as a double click.
const DoubleClickWindow = 400 * time.Millisecond

// isDoubleClick reports whether the current click completes a double click.
func isDoubleClick(prev clickInfo, view View, item string, now time.Time) bool {
	if !prev.valid || prev.view != view || prev.item != item {
		return false
	}
	d := now.Sub(prev.at)
	return d >= 0 && d <= DoubleClickWindow
}

// ensureVisible adjusts a scroll offset so cursorLine stays visible.
func ensureVisible(top, cursorLine, height int) int {
	if top < 0 {
		top = 0
	}
	if height < 1 {
		height = 1
	}
	if cursorLine < 0 {
		return 0
	}
	if cursorLine < top {
		top = cursorLine
	}
	if cursorLine >= top+height {
		top = cursorLine - height + 1
	}
	return top
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// formatRect is a tiny debug helper used in tests and error messages.
func formatRect(r Rect) string { return fmt.Sprintf("%d,%d %dx%d", r.X, r.Y, r.W, r.H) }
