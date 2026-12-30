// Package sixel encodes images as DEC sixel graphics (a DCS … ST escape
// stream) for terminals with sixel support — Windows Terminal 1.22+,
// xterm --enable-sixel, foot, wezterm, mlterm, contour, iTerm2, tmux with
// sixel. Used by wh's full-screen image viewer for pixel-level previews.
//
// Encoding notes (verified against the Windows Terminal SixelParser and
// the VT340 chapter-14 spec):
//
//   - framing: ESC P 0;1;0 q … ESC \ — P1=0 selects the default 2:1 pixel
//     aspect (a pixel is twice as tall as wide), P2=1 keeps uncovered
//     cells transparent.
//   - a sixel character is one column of six vertical pixels; its value is
//     char-0x3F with bit 0 = top pixel, bit 5 = bottom.
//   - one sixel is a single colour, so each band (six rows) is painted in
//     up to maxPasses colour passes: pass 1 lays the most-covered colour,
//     then `$` rewinds the band and later passes overdraw their own
//     pixels. Screenshots and pixel art have few colours per band and come
//     out near-lossless; photographs approximate.
//   - `!n<c>` repeats c horizontally n times; `-` advances one band.
//
// Geometry: a terminal cell is modelled as 10×20 virtual pixels and one
// sixel column as 1 virtual pixel wide, one data row 2 (aspect 2:1). An
// emitted W-column × H-row image therefore covers W/10 × H/10 cells and is
// undistorted for square source pixels when W/H = 2·(imgW/imgH); Fit
// computes the largest such W×H inside a cols×rows cell box.
package sixel

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strings"
)

// DefaultMaxColors is the number of sixel colour registers to define.
// Windows Terminal allows 256; register numbers start at 1.
const DefaultMaxColors = 255

// maxPasses caps the colour overdraw passes per band. Fewer passes keep
// the stream small; screenshots and pixel art stay lossless well below it.
const maxPasses = 24

// Fit returns the sixel grid size (columns × data rows) that shows an
// imgW×imgH image undistorted inside a cols×rows terminal cell box, using
// the default 2:1 pixel aspect. Either dimension is rounded to fit; a
// degenerate box yields 0,0.
func Fit(imgW, imgH, cols, rows int) (int, int) {
	if imgW <= 0 || imgH <= 0 || cols <= 0 || rows <= 0 {
		return 0, 0
	}
	a := float64(imgW) / float64(imgH)
	// Undistorted: W/H = 2a. Fit: W ≤ 10·cols, H ≤ 10·rows.
	if 2*a >= float64(cols)/float64(rows) {
		w := 10 * cols
		h := int(float64(w)/(2*a) + 0.5)
		if h > 10*rows {
			h = 10 * rows
		}
		if h < 1 {
			h = 1
		}
		return w, h
	}
	h := 10 * rows
	w := int(2*a*float64(h) + 0.5)
	if w > 10*cols {
		w = 10 * cols
	}
	if w < 1 {
		w = 1
	}
	return w, h
}

// Encode resizes img to the w×h sixel grid and returns a DCS sixel stream
// (ESC P … ESC \) ready to write at the top-left of the terminal.
func Encode(img image.Image, w, h, maxColors int) []byte {
	if w <= 0 || h <= 0 || img == nil {
		return nil
	}
	if maxColors <= 0 {
		maxColors = DefaultMaxColors
	}
	if maxColors > DefaultMaxColors {
		maxColors = DefaultMaxColors
	}
	rs := resizeArea(img, w, h)
	pal, idxOf := quantize(rs, maxColors)
	if len(pal) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("\x1bP0;1;0q")
	for i, c := range pal {
		fmt.Fprintf(&b, "#%d;2;%d;%d;%d", i+1, pct(c.R), pct(c.G), pct(c.B))
	}
	bounds := rs.Bounds()
	for band := 0; band*6 < h; band++ {
		y0 := band * 6
		y1 := y0 + 6
		if y1 > h {
			y1 = h
		}
		// Map each column's ≤6 pixels to palette indices (-1 unused).
		colIdx := make([][6]int, w)
		counts := make(map[int]int, len(pal))
		for x := 0; x < w; x++ {
			for r := 0; r < y1-y0; r++ {
				id := idxOf(rs.At(bounds.Min.X+x, bounds.Min.Y+y0+r))
				colIdx[x][r] = id
				counts[id]++
			}
		}
		// Rank the band's colours by coverage; top maxPasses are painted.
		type entry struct{ id, n int }
		entries := make([]entry, 0, len(counts))
		for id, n := range counts {
			entries = append(entries, entry{id, n})
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].n != entries[j].n {
				return entries[i].n > entries[j].n
			}
			return entries[i].id < entries[j].id
		})
		if len(entries) > maxPasses {
			entries = entries[:maxPasses]
		}
		if band > 0 {
			b.WriteByte('-')
		}
		for pass, e := range entries {
			if pass > 0 {
				b.WriteByte('$') // rewind the band to overdraw
			}
			fmt.Fprintf(&b, "#%d", e.id+1)
			x := 0
			for x < w {
				v := 0
				for r := 0; r < y1-y0; r++ {
					if colIdx[x][r] == e.id {
						v |= 1 << r
					}
				}
				run := 1
				for x+run < w {
					v2 := 0
					for r := 0; r < y1-y0; r++ {
						if colIdx[x+run][r] == e.id {
							v2 |= 1 << r
						}
					}
					if v2 != v {
						break
					}
					run++
				}
				if run > 1 {
					fmt.Fprintf(&b, "!%d%c", run, rune(0x3F+v))
				} else {
					b.WriteRune(rune(0x3F + v))
				}
				x += run
			}
		}
	}
	b.WriteString("\x1b\\")
	return []byte(b.String())
}

// pct converts an 8-bit channel to a sixel RGB percentage (0-100).
func pct(v uint8) int {
	return (int(v)*100 + 127) / 255
}

// resizeArea box-filters img into a w×h *image.RGBA: source blocks larger
// than one pixel are averaged (clean downscales), smaller blocks degrade to
// nearest-pixel (crisp pixel-art upscales).
func resizeArea(img image.Image, w, h int) *image.RGBA {
	b := img.Bounds()
	iw, ih := b.Dx(), b.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if iw <= 0 || ih <= 0 {
		return out
	}
	for ty := 0; ty < h; ty++ {
		y0 := b.Min.Y + ty*ih/h
		y1 := b.Min.Y + (ty+1)*ih/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		for tx := 0; tx < w; tx++ {
			x0 := b.Min.X + tx*iw/w
			x1 := b.Min.X + (tx+1)*iw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > b.Max.X {
				x1 = b.Max.X
			}
			var r0, g0, bl0, a0, n uint64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, bl, a := img.At(x, y).RGBA()
					r0 += uint64(r >> 8)
					g0 += uint64(g >> 8)
					bl0 += uint64(bl >> 8)
					a0 += uint64(a >> 8)
					n++
				}
			}
			if n == 0 {
				continue
			}
			out.Set(tx, ty, color.RGBA{uint8(r0 / n), uint8(g0 / n), uint8(bl0 / n), uint8(a0 / n)})
		}
	}
	return out
}

// quantize builds a palette of the most frequent colours in img (at most
// maxColors) and returns it with a lookup mapping each source colour to
// its nearest palette index.
func quantize(img *image.RGBA, maxColors int) ([]color.RGBA, func(color.Color) int) {
	b := img.Bounds()
	counts := map[uint32]int{}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			counts[key(c.R, c.G, c.B)]++
		}
	}
	type entry struct {
		c color.RGBA
		n int
	}
	entries := make([]entry, 0, len(counts))
	for k, n := range counts {
		entries = append(entries, entry{color.RGBA{uint8(k >> 16), uint8(k >> 8), uint8(k), 255}, n})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].n != entries[j].n {
			return entries[i].n > entries[j].n
		}
		return key(entries[i].c.R, entries[i].c.G, entries[i].c.B) < key(entries[j].c.R, entries[j].c.G, entries[j].c.B)
	})
	if len(entries) > maxColors {
		entries = entries[:maxColors]
	}
	pal := make([]color.RGBA, len(entries))
	for i, e := range entries {
		pal[i] = e.c
	}
	cache := make(map[uint32]int, len(counts))
	lookup := func(c color.Color) int {
		r, g, b, _ := c.RGBA()
		k := key(uint8(r>>8), uint8(g>>8), uint8(b>>8))
		if id, ok := cache[k]; ok {
			return id
		}
		id := 0
		best := -1
		for i, p := range pal {
			dr := int(p.R) - int(uint8(r>>8))
			dg := int(p.G) - int(uint8(g>>8))
			db := int(p.B) - int(uint8(b>>8))
			d := dr*dr + dg*dg + db*db
			if best < 0 || d < best {
				best, id = d, i
			}
		}
		cache[k] = id
		return id
	}
	return pal, lookup
}

func key(r, g, b uint8) uint32 {
	return uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}
