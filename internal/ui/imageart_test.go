package ui

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"wsl-hub/internal/files"
)

func testGradientPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 200, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func TestFitImageLayoutAspectAndFit(t *testing.T) {
	// 200x100 image into a 40x20 cell box: width-bound (each cell is 2x
	// taller than wide), so the art is 40 cells wide, 20 half-rows tall.
	img := &files.Image{Img: image.NewRGBA(image.Rect(0, 0, 200, 100)), Animated: 1}
	l := fitImageLayout(img, 40, 10, nil)
	if l == nil {
		t.Fatal("nil layout")
	}
	if l.w != 40 {
		t.Errorf("width = %d, want 40", l.w)
	}
	if len(l.rows) != 20 {
		t.Errorf("half-rows = %d, want 20", len(l.rows))
	}
	if l.x != 0 || l.y != 0 {
		t.Errorf("origin = %d,%d want centered fit", l.x, l.y)
	}
	// Wide box: height-bound instead.
	l = fitImageLayout(img, 100, 5, nil)
	if l == nil || l.h > 5 {
		t.Fatalf("height-bound layout = %+v", l)
	}
	// Tiny box returns nil.
	if fitImageLayout(img, 2, 1, nil) != nil {
		t.Error("tiny box should yield nil layout")
	}
	// Cache round-trip with the same image and box.
	cache := newImageArtCache(4)
	a := fitImageLayout(img, 30, 8, cache)
	b := fitImageLayout(img, 30, 8, cache)
	if a != b {
		t.Error("cache should return the same layout pointer")
	}
}

func TestPaintForTransparentAndOpaque(t *testing.T) {
	// Fully transparent pixel falls through to the Surface background.
	p := paintFor(color.RGBA{255, 0, 0, 0}, Colors.Surface)
	if p.bg != Colors.Surface {
		t.Errorf("transparent bg = %v", p.bg)
	}
	// Opaque pixel keeps its colour.
	p = paintFor(color.RGBA{255, 0, 0, 255}, Colors.Surface)
	if p.fg != lipgloss.Color("#ff0000") {
		t.Errorf("opaque fg = %v", p.fg)
	}
	// Translucent pixel blends toward Surface (#111a24).
	p = paintFor(color.NRGBA{255, 255, 255, 128}, Colors.Surface)
	if p.bg != Colors.Surface {
		t.Errorf("blend bg = %v", p.bg)
	}
	if p.fg == lipgloss.Color("#ffffff") {
		t.Error("translucent white should blend, not stay white")
	}
}

func TestPaintImageRowWritesBlocks(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			src.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	img := &files.Image{Img: src, Animated: 1}
	l := fitImageLayout(img, 8, 4, nil)
	if l == nil {
		t.Fatal("nil layout")
	}
	cv := newCanvas(8, 4)
	// The layout centres a 4x4 art (8 half-rows) in the 4-row box: y = 0,
	// so screen row 0 is half-row 0.
	rb := newSubRow(cv, 0, 0, 8)
	paintImageRow(cv, rb, l, 0)
	row := cv.cells[0:8]
	// Art is centred: 4 wide in an 8-wide box starts at x=2.
	if row[l.x].R != '▀' {
		t.Fatalf("first art cell rune = %q (layout x=%d y=%d w=%d rows=%d), want ▀", row[l.x].R, l.x, l.y, l.w, len(l.rows))
	}
	if row[l.x].S != cv.style(st(lipgloss.Color("#ff0000"), Colors.Surface)) {
		t.Errorf("cell paint = %+v", cv.styles[row[l.x].S])
	}
}

func TestImagePreviewEndToEnd(t *testing.T) {
	h := newHarness(t)
	imgPath := filepath.Join(h.dir, "pic.png")
	if err := os.WriteFile(imgPath, testGradientPNG(120, 60), 0o644); err != nil {
		t.Fatal(err)
	}
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	h.selectFile("pic.png")
	h.settlePreview()
	if h.m.preview.Kind != files.PreviewImage {
		t.Fatalf("preview kind = %v", h.m.preview.Kind)
	}
	out := h.view()
	if !strings.Contains(out, "图片") {
		t.Error("expected 图片 badge in preview pane")
	}
	// Gradient rows differ only slightly, so most cells render as ▀ pairs;
	// the frame must carry the block glyph either way.
	if !strings.Contains(out, "▀") {
		t.Error("expected block art glyph in frame")
	}
	// Selecting a text file again switches back to the text preview.
	h.selectFile("main.go")
	h.settlePreview()
	out = h.view()
	if strings.Contains(out, "图片") {
		t.Error("text file should not show the image badge")
	}
	if !strings.Contains(out, "package main") {
		t.Error("text preview missing")
	}
}

func TestImagePreviewNotScrollable(t *testing.T) {
	h := newHarness(t)
	imgPath := filepath.Join(h.dir, "pic.png")
	if err := os.WriteFile(imgPath, testGradientPNG(400, 300), 0o644); err != nil {
		t.Fatal(err)
	}
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	h.selectFile("pic.png")
	h.settlePreview()
	f := BuildFrame(h.m)
	if f.PreviewMax != 0 {
		t.Errorf("image preview should not scroll: PreviewMax = %d", f.PreviewMax)
	}
	if f.PreviewBar.Visible {
		t.Error("image preview should not show a scrollbar")
	}
}
