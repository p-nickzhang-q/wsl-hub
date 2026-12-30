package ui

import (
	"image"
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
	rows := ditherRows(sampleGrid(img.Img, b, iw, ih, fw, fhHalf), fw, fhHalf)
	lh := (fhHalf + 1) / 2
	l := &imageLayout{x: x, y: y, w: fw, h: lh, rows: rows}
	if cache != nil {
		cache.put(key, l)
	}
	return l
}

// sampleGrid downsamples the image to a fw×fhHalf grid of average RGBA
// values (0–255). Each cell samples its whole source block when the total
// budget allows (a 52×19 grid fits dense sampling); the per-cell budget
// scales down for huge inputs so the whole pass costs at most ~1.5M pixel
// reads. Sparse sampling of thin high-contrast content (text on white)
// picks up random coloured pixels and turns the preview into noise, so
// density matters more than speed here.
func sampleGrid(img image.Image, b image.Rectangle, iw, ih, fw, fhHalf int) [][4]float64 {
	const totalBudget = 1_500_000
	perCell := totalBudget / (fw * fhHalf)
	if perCell < 1 {
		perCell = 1
	}
	avgs := make([][4]float64, fw*fhHalf)
	for hr := 0; hr < fhHalf; hr++ {
		y0 := b.Min.Y + hr*ih/fhHalf
		y1 := b.Min.Y + (hr+1)*ih/fhHalf
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for col := 0; col < fw; col++ {
			x0 := b.Min.X + col*iw/fw
			x1 := b.Min.X + (col+1)*iw/fw
			if x1 <= x0 {
				x1 = x0 + 1
			}
			step := stepForBudget(x1-x0, y1-y0, perCell)
			var r0, g0, b0, a0, n float64
			for y := y0; y < y1; y += step {
				for x := x0; x < x1; x += step {
					r, g, bl, a := img.At(x, y).RGBA()
					r0 += float64(r >> 8)
					g0 += float64(g >> 8)
					b0 += float64(bl >> 8)
					a0 += float64(a >> 8)
					n++
				}
			}
			if n > 0 {
				avgs[hr*fw+col] = [4]float64{r0 / n, g0 / n, b0 / n, a0 / n}
			}
		}
	}
	return avgs
}

// stepForBudget returns the smallest sampling step whose sample count per
// cell stays within budget.
func stepForBudget(spanW, spanH, budget int) int {
	step := 1
	for (spanW/step+1)*(spanH/step+1) > budget {
		step++
	}
	return step
}

// cubeLevels are the xterm 6×6×6 colour-cube channel levels. Dithering
// quantises to this cube: on 256-colour terminals the palette cube is
// close to these levels, and on truecolor terminals the 216 cube colours
// still carry the dithered structure that makes low-resolution previews
// readable instead of a mosaic of flat averages.
var cubeLevels = [6]int{0, 95, 135, 175, 215, 255}

func quantLevel(v int) int {
	switch {
	case v < 48:
		return 0
	case v < 115:
		return 95
	case v < 155:
		return 135
	case v < 195:
		return 175
	case v < 235:
		return 215
	default:
		return 255
	}
}

// ditherRows turns the average-colour grid into cell paints with
// Floyd–Steinberg error diffusion. Each cell's quantisation error is
// spread to its right / below-left / below / below-right neighbours, so
// gradients and edges survive the heavy downscale instead of collapsing
// into unrelated flat blocks.
//
// Transparent cells (alpha 0) keep the transparent marker paint and take
// part in neither diffusion; translucent cells are pre-blended over the
// preview background and then dithered like opaque ones.
func ditherRows(avgs [][4]float64, w, h int) []artRow {
	sr, sg, sb := parseRGBHex(string(Colors.Surface))
	// Error buffer: (h+1) rows × (w+1) columns covers right/below pushes.
	err := make([][3]float64, (h+1)*(w+1))
	rows := make([]artRow, 0, h)
	for y := 0; y < h; y++ {
		cells := make([]paint, w)
		for x := 0; x < w; x++ {
			a := avgs[y*w+x]
			if a[3] <= 0 {
				cells[x] = st(Colors.Text, Colors.Surface) // transparent marker
				continue
			}
			af := a[3] / 255
			r := a[0]*af + float64(sr)*(1-af)
			g := a[1]*af + float64(sg)*(1-af)
			bl := a[2]*af + float64(sb)*(1-af)
			ei := err[y*(w+1)+x]
			r += ei[0]
			g += ei[1]
			bl += ei[2]
			r, g, bl = clamp255(r), clamp255(g), clamp255(bl)
			// Near-grey cells (small channel spread) are pulled to grey
			// before quantising: ClearType/subpixel fringing and JPEG
			// tints otherwise quantise to visibly coloured cube entries
			// and turn text areas into coloured speckle. Genuinely
			// coloured content (avatars, icons) has a wider spread and
			// keeps its colour.
			mx, mn := r, r
			if g > mx {
				mx = g
			}
			if g < mn {
				mn = g
			}
			if bl > mx {
				mx = bl
			}
			if bl < mn {
				mn = bl
			}
			if mx-mn < 56 {
				grey := (r + g + bl) / 3
				r, g, bl = grey, grey, grey
			}
			qr, qg, qb := quantLevel(int(r+0.5)), quantLevel(int(g+0.5)), quantLevel(int(bl+0.5))
			cells[x] = st(lipgloss.Color(rgbHex(qr, qg, qb)), Colors.Surface)
			e := [3]float64{r - float64(qr), g - float64(qg), bl - float64(qb)}
			// Diffuse: right 7/16, below-left 3/16, below 5/16, below-right 1/16.
			diffuse(err, w, y, x+1, e, 7)
			diffuse(err, w, y+1, x-1, e, 3)
			diffuse(err, w, y+1, x, e, 5)
			diffuse(err, w, y+1, x+1, e, 1)
		}
		rows = append(rows, artRow{cells: cells})
	}
	return rows
}

func diffuse(err [][3]float64, w, y, x int, e [3]float64, num int) {
	if y >= len(err)/(w+1) || x < 0 || x > w {
		return
	}
	f := float64(num) / 16
	i := y*(w+1) + x
	err[i][0] += e[0] * f
	err[i][1] += e[1] * f
	err[i][2] += e[2] * f
}

func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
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
// (the marker paint ditherRows emits for alpha-0 cells).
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
