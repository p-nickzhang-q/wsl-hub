package ui

import (
	"image"
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"wsl-hub/internal/files"
)

// Terminal image preview: an image is fitted into the preview body area and
// painted with TrueColor background fills (▀/█ half-block rows or full
// blocks), never via emoji glyphs, so every cell stays selectable text and
// the frame stays a plain ANSI string.

// artRow is one rendered line of block art: each cell covers half a terminal
// row (upper or lower half-block), so fh counts half-rows.
type artRow struct {
	cells []paint
}

// imageLayout is the fitted geometry of an image inside the preview body.
type imageLayout struct {
	x, y int // top-left cell (relative to the body origin)
	w    int // width in cells
	h    int // height in cells (fh half-rows / 2, rounded up)
	rows []artRow
}

// fitImageLayout computes the fitted art for img inside a (w, h) cell box,
// honouring the terminal's ~1:2 cell aspect ratio. It returns nil when the
// box is too small. The result is cached by (image pointer, box) so redraws
// while the selection stays put do not re-sample the image.
func fitImageLayout(img *files.Image, w, h int, cache *imageArtCache) *imageLayout {
	if img == nil || w < 4 || h < 2 {
		return nil
	}
	key := artCacheKey{img: img, w: w, h: h}
	if cache != nil {
		if l, ok := cache.get(key); ok {
			return l
		}
	}
	b := img.Img.Bounds()
	iw, ih := b.Dx(), b.Dy()
	if iw <= 0 || ih <= 0 {
		return nil
	}
	// One cell is ImageCharRatio (2) times taller than wide: fitting into
	// h screen rows means up to 2h half-row samples vertically.
	scaleW := float64(w) / float64(iw)
	scaleH := float64(float64(h)*files.ImageCharRatio) / float64(ih)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	if scale > 1 {
		scale = 1 // never upscale a tiny icon to full-bleed blocks
	}
	fw := int(float64(iw) * scale)
	// A cell covers ImageCharRatio times more vertical than horizontal
	// source pixels, so the image needs ih*scale half-rows (not ×ratio).
	fhHalf := int(float64(ih) * scale)
	if fw < 1 {
		fw = 1
	}
	if fhHalf < 1 {
		fhHalf = 1
	}
	if fw > w {
		fw = w
	}
	if fhHalf > h*2 {
		fhHalf = h * 2
	}
	x := (w - fw) / 2
	y := (h*2 - fhHalf) / 2
	if y < 0 {
		y = 0
	}
	rows := make([]artRow, 0, fhHalf)
	for hr := 0; hr < fhHalf; hr++ {
		cells := make([]paint, fw)
		for col := 0; col < fw; col++ {
			cells[col] = paintFor(sampleImage(img.Img, b, iw, ih, col, fw, hr, fhHalf), Colors.Surface)
		}
		rows = append(rows, artRow{cells: cells})
	}
	lh := (fhHalf + 1) / 2
	l := &imageLayout{x: x, y: y, w: fw, h: lh, rows: rows}
	if cache != nil {
		cache.put(key, l)
	}
	return l
}

// sampleImage maps one half-block cell to the average colour of its source
// pixel block. Output half-row hr covers source pixel rows
// [hr*ih/fhHalf, (hr+1)*ih/fhHalf); sampling steps are bounded so huge
// downscale ratios stay cheap.
func sampleImage(img image.Image, b image.Rectangle, iw, ih, col, fw, hr, fhHalf int) color.Color {
	x0 := b.Min.X + col*iw/fw
	x1 := b.Min.X + (col+1)*iw/fw
	y0 := b.Min.Y + hr*ih/fhHalf
	y1 := b.Min.Y + (hr+1)*ih/fhHalf
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	step := sampleStep(x1-x0, y1-y0)
	r0, g0, b0, a0, n := 0, 0, 0, 0, 0
	for y := y0; y < y1; y += step {
		for x := x0; x < x1; x += step {
			r, g, bl, a := img.At(x, y).RGBA()
			r0 += int(r >> 8)
			g0 += int(g >> 8)
			b0 += int(bl >> 8)
			a0 += int(a >> 8)
			n++
		}
	}
	if n == 0 {
		return color.Black
	}
	return color.RGBA{uint8(r0 / n), uint8(g0 / n), uint8(b0 / n), uint8(a0 / n)}
}

// sampleStep bounds the number of samples per output cell to ~20.
func sampleStep(spanW, spanH int) int {
	step := 1
	for (spanW/step+1)*(spanH/step+1) > 20 {
		step++
	}
	return step
}

// paintFor resolves the cell paint of a sampled pixel: fully transparent
// pixels fall through to the preview background (the transparent look is the
// theme background, never a checkerboard), translucent pixels are blended
// over it. The returned paint carries the pixel colour in fg and the
// preview background in bg so paintImageRow can pair adjacent half-rows.
func paintFor(c color.Color, bg lipgloss.Color) paint {
	if c == nil {
		return st(Colors.Text, bg)
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return st(Colors.Text, bg)
	}
	if a < 65535 {
		sr, sg, sb := parseRGBHex(string(bg))
		af := float64(a) / 65535
		blend := func(v, s int) int { return int(float64(v)*af + float64(s)*(1-af)) }
		return st(lipgloss.Color(rgbHex(blend(int(r>>8), sr), blend(int(g>>8), sg), blend(int(b>>8), sb))), bg)
	}
	return st(lipgloss.Color(rgbHex(int(r>>8), int(g>>8), int(b>>8))), bg)
}

// parseRGBHex reads a "#rrggbb" colour into 0-255 channels; unparseable
// colours fall back to black.
func parseRGBHex(s string) (int, int, int) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return 0, 0, 0
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0
	}
	return int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)
}

const hexDigits = "0123456789abcdef"

func rgbHex(r, g, b int) string {
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return v
	}
	r, g, b = clamp(r), clamp(g), clamp(b)
	var buf [7]byte
	buf[0] = '#'
	buf[1] = hexDigits[r>>4]
	buf[2] = hexDigits[r&15]
	buf[3] = hexDigits[g>>4]
	buf[4] = hexDigits[g&15]
	buf[5] = hexDigits[b>>4]
	buf[6] = hexDigits[b&15]
	return string(buf[:])
}

// transparentPaint reports whether a sampled cell is fully transparent
// (pixel colour equals the preview background, as paintFor emits for
// a==0).
func transparentPaint(p paint) bool {
	return p.bg == Colors.Surface && p.fg == Colors.Text
}

// paintImageRow paints one screen row of the fitted image art. Each screen
// row carries one half-row of art: ▀ paints the pixel colour as foreground
// on the next half-row's colour as background, so adjacent half-rows stack
// into a continuous picture. Rows outside the fitted art keep the Surface
// background.
func paintImageRow(cv *canvas, rb *lineBuilder, l *imageLayout, row int) {
	surface := Colors.Surface
	blank := st(Colors.Text, surface)
	if l == nil {
		rb.fill(blank)
		return
	}
	// Screen row `row` covers body half-rows 2*row and 2*row+1; the art
	// starts at half-row offset l.y, so index its rows from there.
	hr := row*2 - l.y
	ar, ok := l.rowsAt(hr)
	br, okNext := l.rowsAt(hr + 1)
	for col := 0; col < rb.w; col++ {
		rel := col - l.x
		if rel < 0 || rel >= l.w || !ok || rel >= len(ar.cells) {
			cv.writeText(rb.baseX+col, rb.y, " ", blank)
			continue
		}
		p := ar.cells[rel]
		upOK := !transparentPaint(p)
		downOK := false
		var down paint
		if okNext && rel < len(br.cells) {
			down = br.cells[rel]
			downOK = !transparentPaint(down)
		}
		switch {
		case upOK && downOK:
			// Both half-rows coloured: ▀ foreground = upper colour,
			// background = lower colour, so rows blend into a
			// continuous picture.
			cv.writeText(rb.baseX+col, rb.y, "▀", st(p.fg, down.fg))
		case upOK:
			cv.writeText(rb.baseX+col, rb.y, "▀", st(p.fg, p.bg))
		case downOK:
			// Upper half transparent: paint it with the row background
			// colour so only the lower half shows.
			cv.writeText(rb.baseX+col, rb.y, "▀", st(surface, down.fg))
		default:
			cv.writeText(rb.baseX+col, rb.y, " ", blank)
		}
	}
}

// rowsAt returns the art row at half-row index hr, if any.
func (l *imageLayout) rowsAt(hr int) (artRow, bool) {
	if l == nil || hr < 0 || hr >= len(l.rows) {
		return artRow{}, false
	}
	return l.rows[hr], true
}

// imageArtCache memoises fitted layouts keyed by (image, box). Fitting a
// large image costs one pass over sampled pixels; redraws with the same
// selection and size reuse it.
type imageArtCache struct {
	entries map[artCacheKey]*imageLayout
	keys    []artCacheKey
	limit   int
}

type artCacheKey struct {
	img *files.Image
	w   int
	h   int
}

func newImageArtCache(limit int) *imageArtCache {
	if limit <= 0 {
		limit = 8
	}
	return &imageArtCache{entries: map[artCacheKey]*imageLayout{}, limit: limit}
}

func (c *imageArtCache) get(k artCacheKey) (*imageLayout, bool) {
	if c == nil || c.entries == nil {
		return nil, false
	}
	l, ok := c.entries[k]
	return l, ok
}

func (c *imageArtCache) put(k artCacheKey, l *imageLayout) {
	if c == nil {
		return
	}
	if _, ok := c.entries[k]; !ok {
		if len(c.keys) >= c.limit {
			old := c.keys[0]
			c.keys = c.keys[1:]
			delete(c.entries, old)
		}
		c.keys = append(c.keys, k)
	}
	c.entries[k] = l
}

// drop removes every cached layout referencing img, so decoded images are
// released when their preview is evicted.
func (c *imageArtCache) drop(img *files.Image) {
	if c == nil || img == nil {
		return
	}
	keys := c.keys[:0]
	for _, k := range c.keys {
		if k.img == img {
			delete(c.entries, k)
			continue
		}
		keys = append(keys, k)
	}
	c.keys = keys
}
