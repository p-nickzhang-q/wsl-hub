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

func TestQuantizeRowsTransparentAndOpaque(t *testing.T) {
	// Fully transparent cell keeps the transparent marker paint.
	avgs := [][4]float64{
		{255, 0, 0, 0},       // transparent
		{255, 0, 0, 255},     // opaque red
		{255, 255, 255, 255}, // opaque white
		{255, 255, 255, 128}, // translucent white
	}
	rows := quantizeRows(avgs, 4, 1)
	if len(rows) != 1 || len(rows[0].cells) != 4 {
		t.Fatalf("rows = %+v", rows)
	}
	if !transparentPaint(rows[0].cells[0]) {
		t.Errorf("transparent cell = %+v", rows[0].cells[0])
	}
	// Opaque red keeps its colour (wide spread, not desaturated).
	if got := string(rows[0].cells[1].fg); got != "#ff0000" {
		t.Errorf("opaque red fg = %s", got)
	}
	// Opaque white quantises to pure white.
	if got := string(rows[0].cells[2].fg); got != "#ffffff" {
		t.Errorf("opaque white fg = %s", got)
	}
	// Translucent white blends toward Surface and quantises lower than
	// pure white (it must not stay #ffffff).
	if got := string(rows[0].cells[3].fg); got == "#ffffff" {
		t.Errorf("translucent white should blend down, got %s", got)
	}
}

func TestQuantizeRowsDesaturatesClearTypeFringe(t *testing.T) {
	// ClearType/subpixel fringing tints text-block averages slightly
	// (e.g. (250,232,228)); quantising that tint directly produces
	// visibly coloured speckle. Near-grey cells must desaturate to grey
	// while genuinely coloured cells (wide channel spread) keep colour.
	avgs := [][4]float64{
		{250, 232, 228, 255}, // fringe-tinted near-white → grey
		{180, 60, 40, 255},   // strongly coloured (avatar-ish) → keeps colour
	}
	rows := quantizeRows(avgs, 2, 1)
	fg0 := string(rows[0].cells[0].fg)
	fg1 := string(rows[0].cells[1].fg)
	// grey cell: all cube channels equal
	if fg0[1] != fg0[2] || fg0[3] != fg0[4] || fg0[5] != fg0[6] {
		t.Errorf("fringe cell not desaturated: %s", fg0)
	}
	// coloured cell: channels must differ (not snapped to grey)
	if fg1[1] == fg1[2] && fg1[3] == fg1[4] && fg1[5] == fg1[6] {
		t.Errorf("coloured cell lost its colour: %s", fg1)
	}
}

func TestQuantizeRowsGradientProgresses(t *testing.T) {
	// A horizontal white→black gradient: flat cube quantisation maps the
	// progressing input to progressing levels, so the first/last cells
	// reach near the extremes and the middle differs from both.
	const w = 24
	avgs := make([][4]float64, w)
	for x := 0; x < w; x++ {
		v := 255 - x*(255/(w-1))
		avgs[x] = [4]float64{float64(v), float64(v), float64(v), 255}
	}
	rows := quantizeRows(avgs, w, 1)
	first := string(rows[0].cells[0].fg)
	last := string(rows[0].cells[w-1].fg)
	if first != "#ffffff" {
		t.Errorf("gradient start = %s, want #ffffff", first)
	}
	if last != "#000000" {
		t.Errorf("gradient end = %s, want #000000", last)
	}
	// Mid-row must differ from both ends (levels actually progress).
	mid := string(rows[0].cells[w/2].fg)
	if mid == first || mid == last {
		t.Errorf("gradient mid = %s (first=%s last=%s)", mid, first, last)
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
	l := fitImageLayout(img, 8, 2, nil)
	if l == nil {
		t.Fatal("nil layout")
	}
	cv := newCanvas(8, 2)
	// 4x4 art in an 8x2 box: centred at x=2, l.y=0 so screen row 0 is
	// half-row 0.
	rb := newSubRow(cv, 0, 0, 8)
	paintImageRow(cv, rb, l, 0)
	row := cv.cells[0:8]
	if row[l.x].R != '▀' {
		t.Fatalf("first art cell rune = %q (layout x=%d y=%d w=%d rows=%d), want ▀", row[l.x].R, l.x, l.y, l.w, len(l.rows))
	}
	// Solid red image: upper half red, lower half (next row) also red.
	if row[l.x].S != cv.style(st(lipgloss.Color("#ff0000"), lipgloss.Color("#ff0000"))) {
		t.Errorf("cell paint = %+v", cv.styles[row[l.x].S])
	}
}

func TestSixelViewerWiring(t *testing.T) {
	h := newHarness(t)
	imgPath := filepath.Join(h.dir, "pic.png")
	if err := os.WriteFile(imgPath, testGradientPNG(40, 30), 0o644); err != nil {
		t.Fatal(err)
	}
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	h.selectFile("pic.png")
	h.settlePreview()
	// Default: the hint points at the Windows default program and Enter
	// hands the file to Windows (no viewer exec).
	if out := h.view(); !strings.Contains(out, "Enter 用 Windows 默认程序打开") {
		t.Errorf("default image hint missing:\n%s", out)
	}
	h.special(tea.KeyEnter)
	if len(h.execCalls) != 0 {
		t.Errorf("default Enter on an image must not exec the viewer: %+v", h.execCalls)
	}
	// With Sixel on: the hint offers the viewer and Enter runs it.
	h.m.opts.Sixel = true
	if out := h.view(); !strings.Contains(out, "全屏 sixel") {
		t.Errorf("sixel image hint missing:\n%s", out)
	}
	h.special(tea.KeyEnter)
	if len(h.execCalls) != 1 {
		t.Fatalf("exec calls = %+v", h.execCalls)
	}
	exe, _ := os.Executable()
	want := []string{exe, "--sixel-view", imgPath}
	if strings.Join(h.execCalls[0].Args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("viewer argv = %v, want %v", h.execCalls[0].Args, want)
	}
	// A directory must not trigger the viewer.
	h.execCalls = nil
	h.selectFile("internal")
	h.special(tea.KeyEnter)
	if len(h.execCalls) != 0 {
		t.Errorf("directory Enter must not exec the viewer: %+v", h.execCalls)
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
	// Regression: the trailing row fill used to erase every art cell but
	// the first, leaving a one-column strip. At least one body row must
	// carry art across (nearly) the whole preview width.
	f := BuildFrame(h.m)
	if f.PreviewBody.W < 20 {
		t.Fatalf("test terminal too small: %+v", f.PreviewBody)
	}
	blocks, maxRow := 0, 0
	for y := f.PreviewBody.Y; y < f.PreviewBody.Y+f.PreviewBody.H; y++ {
		rowBlocks := 0
		for x := f.PreviewBody.X; x < f.PreviewBody.X+f.PreviewBody.W; x++ {
			if r := f.CellAt(x, y); r == '▀' || r == '█' {
				rowBlocks++
			}
		}
		if rowBlocks > maxRow {
			maxRow = rowBlocks
		}
		blocks += rowBlocks
	}
	if maxRow < f.PreviewBody.W-4 {
		t.Errorf("widest art row has only %d cells, want ~%d (fill erasure regression?)", maxRow, f.PreviewBody.W)
	}
	if blocks < f.PreviewBody.W*4 {
		t.Errorf("too few art cells overall: %d", blocks)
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

// TestImagePreviewVeryWideImage: a very wide (short) image fits to fewer
// half-rows than the body has screen rows; the missing rows must render as
// blank without panicking (rowsAt returns an empty art row there).
func TestImagePreviewVeryWideImage(t *testing.T) {
	h := newHarness(t)
	imgPath := filepath.Join(h.dir, "wide.png")
	wide := image.NewRGBA(image.Rect(0, 0, 4000, 60))
	for x := 0; x < 4000; x++ {
		wide.Set(x, 0, color.RGBA{200, 50, 50, 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, wide); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	h.selectFile("wide.png")
	h.settlePreview()
	if h.m.preview.Kind != files.PreviewImage {
		t.Fatalf("preview kind = %v", h.m.preview.Kind)
	}
	out := h.view() // must not panic
	if !strings.Contains(out, "图片") {
		t.Error("expected 图片 badge")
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
