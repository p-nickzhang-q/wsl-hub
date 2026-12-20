package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
)

// makeScrollTestFiles creates an overflowing list whose selected long file
// sorts first, so the list starts at the top while the preview also overflows.
func makeScrollTestFiles(t *testing.T, h *testHarness, n int) {
	t.Helper()
	dir := filepath.Join(h.home, "scrollfiles")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aaa-big.txt"), []byte(strings.Repeat("line of text\n", 160)), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i))
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.m.dir = dir
	h.m.reloadFiles(false)
}

// assertScrollbarVisuals checks that every row in a scrollbar's track renders
// the track/thumb glyph that matches its hit rectangle and id.
func assertScrollbarVisuals(t *testing.T, f *Frame, bar Scrollbar, prefix string) {
	t.Helper()
	if !bar.Visible {
		t.Fatalf("%s scrollbar should be visible", prefix)
	}
	if bar.Track.W != 1 || bar.Thumb.W != 1 {
		t.Fatalf("%s scrollbar width = %dx%d, want 1", prefix, bar.Track.W, bar.Thumb.W)
	}
	for y := bar.Track.Y; y < bar.Track.Y+bar.Track.H; y++ {
		inThumb := y >= bar.Thumb.Y && y < bar.Thumb.Y+bar.Thumb.H
		wantCh := '│'
		wantID := prefix + ":track"
		if inThumb {
			wantCh = '█'
			wantID = prefix + ":thumb"
		}
		if got := f.CellAt(bar.Track.X, y); got != wantCh {
			t.Errorf("%s row %d glyph = %q, want %q", prefix, y, got, wantCh)
		}
		hit := f.HitAt(bar.Track.X, y)
		if hit == nil || hit.Kind != HitScrollbar || hit.ID != wantID {
			t.Errorf("%s row %d hit = %+v, want %s", prefix, y, hit, wantID)
		}
	}
}

func TestScrollbarTrackPressStartsContinuousDrag(t *testing.T) {
	h := newHarness(t)
	makeScrollTestFiles(t, h, 60)
	h.goView(ViewFiles)
	h.selectFile("aaa-big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	bar := f.ListBar
	if !bar.Visible {
		t.Fatal("list scrollbar should be visible")
	}
	x := bar.Track.X
	topY := bar.Track.Y
	bottomY := bar.Track.Y + bar.Track.H - 1
	if bar.Thumb.Contains(x, bottomY) {
		t.Fatalf("test setup: bottom track row is inside thumb %s", formatRect(bar.Thumb))
	}
	// Pressing the track jumps immediately (existing behaviour) and keeps the
	// pointer captured as a scrollbar drag rather than swallowing motion.
	h.pressLeft(x, bottomY)
	if h.m.dragMode != dragListThumb || !h.m.leftDown {
		t.Fatalf("track press: leftDown=%v dragMode=%v", h.m.leftDown, h.m.dragMode)
	}
	f = BuildFrame(h.m)
	if f.ListTop != f.ListBar.MaxTop {
		t.Fatalf("track press did not jump to bottom: top=%d max=%d", f.ListTop, f.ListBar.MaxTop)
	}
	if h.m.selActive || h.m.menu != nil {
		t.Errorf("track press must not start text selection or open menu")
	}
	// Continuing the same press as a drag must keep scrolling.
	h.dragTo(x, topY)
	f = BuildFrame(h.m)
	if f.ListTop != 0 {
		t.Fatalf("dragging from track to top: top=%d, want 0", f.ListTop)
	}
	if h.m.dragMode != dragListThumb {
		t.Fatalf("drag mode after motion = %v, want dragListThumb", h.m.dragMode)
	}
	if h.m.selActive {
		t.Error("scrollbar drag must not start text selection")
	}
	if h.m.hoverKind == HitRow {
		t.Error("scrollbar drag must not hover/select rows")
	}
	if len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
		t.Errorf("scrollbar drag ran row/default actions: bg=%d exec=%d", len(h.bgCalls), len(h.execCalls))
	}
	// Drag to the middle: mapping is proportional and stays inside the track.
	midY := bar.Track.Y + bar.Track.H/2
	h.dragTo(x, midY)
	f = BuildFrame(h.m)
	if f.ListTop <= 0 || f.ListTop >= f.ListBar.MaxTop {
		t.Errorf("dragging to middle: top=%d max=%d", f.ListTop, f.ListBar.MaxTop)
	}
	// Dragging beyond the bottom clamps to the end, and release ends the drag
	// without firing a click on the row under the pointer.
	h.dragTo(x, bar.Track.Y+bar.Track.H+8)
	f = BuildFrame(h.m)
	if f.ListTop != f.ListBar.MaxTop {
		t.Errorf("drag beyond bottom: top=%d max=%d", f.ListTop, f.ListBar.MaxTop)
	}
	h.releaseLeft(x, bar.Track.Y+bar.Track.H+8)
	if h.m.leftDown || h.m.dragMode != dragNone {
		t.Errorf("release did not end scrollbar drag: leftDown=%v mode=%v", h.m.leftDown, h.m.dragMode)
	}
	if h.m.selActive || len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
		t.Error("releasing scrollbar drag triggered a click/selection action")
	}
	// A subsequent normal drag-select on list text still works (no stuck mode).
	f = BuildFrame(h.m)
	row := f.HitsOfKind(HitRow)[0]
	h.pressLeft(row.Rect.X+2, row.Rect.Y)
	h.dragTo(row.Rect.X+12, row.Rect.Y)
	if h.m.dragMode != dragSelecting || !h.m.selActive {
		t.Errorf("normal text drag after scrollbar drag: mode=%v active=%v", h.m.dragMode, h.m.selActive)
	}
	h.releaseLeft(row.Rect.X+12, row.Rect.Y)
}

func TestScrollbarThumbDragIsSmoothInBothDirections(t *testing.T) {
	h := newHarness(t)
	makeScrollTestFiles(t, h, 60)
	h.goView(ViewFiles)
	h.selectFile("aaa-big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	bar := f.ListBar
	x := bar.Track.X
	startY := bar.Thumb.Y + bar.Thumb.H/2
	h.pressLeft(x, startY)
	if h.m.dragMode != dragListThumb {
		t.Fatalf("press on thumb: mode=%v", h.m.dragMode)
	}
	prev := f.ListTop
	// Walk the pointer down one row at a time; scroll offset must never move
	// backwards and must eventually hit the maximum.
	for y := startY + 1; y <= bar.Track.Y+bar.Track.H+2; y++ {
		h.dragTo(x, y)
		f = BuildFrame(h.m)
		if f.ListTop < prev {
			t.Fatalf("drag down to y=%d moved top backwards: %d -> %d", y, prev, f.ListTop)
		}
		if f.ListTop > f.ListBar.MaxTop {
			t.Fatalf("top %d exceeds max %d", f.ListTop, f.ListBar.MaxTop)
		}
		prev = f.ListTop
	}
	if prev != f.ListBar.MaxTop {
		t.Fatalf("drag to bottom ended at top=%d, max=%d", prev, f.ListBar.MaxTop)
	}
	// Walk back up one row at a time; offset must never increase.
	for y := bar.Track.Y + bar.Track.H + 2; y >= bar.Track.Y-2; y-- {
		h.dragTo(x, y)
		f = BuildFrame(h.m)
		if f.ListTop > prev {
			t.Fatalf("drag up to y=%d moved top forwards: %d -> %d", y, prev, f.ListTop)
		}
		if f.ListTop < 0 {
			t.Fatalf("negative top %d", f.ListTop)
		}
		prev = f.ListTop
	}
	if f.ListTop != 0 {
		t.Fatalf("drag to top ended at top=%d, want 0", f.ListTop)
	}
	h.releaseLeft(x, bar.Track.Y-2)
	if h.m.selActive || h.m.leftDown {
		t.Errorf("preview/list drag did not clean up: sel=%v left=%v", h.m.selActive, h.m.leftDown)
	}
}

func TestScrollbarDragInAppsAndPlacesViews(t *testing.T) {
	t.Run("apps", func(t *testing.T) {
		h := newHarness(t)
		list := make([]apps.App, 0, 50)
		for i := 0; i < 50; i++ {
			list = append(list, apps.App{
				ID:      fmt.Sprintf("app:%02d", i),
				Name:    fmt.Sprintf("Test App %02d", i),
				Kind:    apps.KindLinux,
				Type:    apps.TypeCLI,
				Command: "/bin/true",
				Source:  "test",
			})
		}
		h.m.apps = list
		h.m.appScanning = false
		h.m.appFilter = AppFilterAll
		h.m.appsRev++
		h.m.clampCursor()
		h.m.refreshPreview()
		h.m.view = ViewApps
		h.syncFrame()
		f := BuildFrame(h.m)
		bar := f.ListBar
		if !bar.Visible {
			t.Fatal("apps list scrollbar should be visible")
		}
		x := bar.Track.X
		// Press track near the bottom: jumps and captures drag.
		h.pressLeft(x, bar.Track.Y+bar.Track.H-1)
		if h.m.dragMode != dragListThumb {
			t.Fatalf("apps track press mode=%v", h.m.dragMode)
		}
		f = BuildFrame(h.m)
		if f.ListTop != f.ListBar.MaxTop {
			t.Fatalf("apps track press top=%d max=%d", f.ListTop, f.ListBar.MaxTop)
		}
		if h.m.cursor[ViewApps] < 20 {
			t.Errorf("apps track press cursor=%d, want near end", h.m.cursor[ViewApps])
		}
		if len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
			t.Error("apps scrollbar press launched an app")
		}
		// Drag to top in steps.
		for y := bar.Track.Y + bar.Track.H - 2; y >= bar.Track.Y; y-- {
			h.dragTo(x, y)
		}
		f = BuildFrame(h.m)
		if f.ListTop != 0 || h.m.cursor[ViewApps] != 0 {
			t.Errorf("apps drag to top: top=%d cursor=%d", f.ListTop, h.m.cursor[ViewApps])
		}
		h.releaseLeft(x, bar.Track.Y)
		if len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
			t.Error("apps scrollbar drag launched an app")
		}
	})

	t.Run("places", func(t *testing.T) {
		h := newHarness(t)
		var conf strings.Builder
		for i := 0; i < 50; i++ {
			fmt.Fprintf(&conf, "dir-%02d|%s\n", i, filepath.Join(h.home, "dirs", fmt.Sprintf("%02d", i)))
		}
		if err := os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.paths.DirSelectorConf, []byte(conf.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		h.m.reloadBookmarks()
		h.goView(ViewPlaces)
		f := BuildFrame(h.m)
		bar := f.ListBar
		if !bar.Visible {
			t.Fatal("places list scrollbar should be visible")
		}
		x := bar.Track.X
		h.click(x, bar.Track.Y+bar.Track.H-1)
		f = BuildFrame(h.m)
		if f.ListTop != f.ListBar.MaxTop {
			t.Fatalf("places track click top=%d max=%d", f.ListTop, f.ListBar.MaxTop)
		}
		// Now drag an actual thumb from bottom back toward the top.
		h.pressLeft(x, f.ListBar.Thumb.Y+f.ListBar.Thumb.H/2)
		if h.m.dragMode != dragListThumb {
			t.Fatalf("places thumb press mode=%v", h.m.dragMode)
		}
		h.dragTo(x, 0)
		f = BuildFrame(h.m)
		if f.ListTop != 0 {
			t.Errorf("places thumb drag to top: top=%d, want 0", f.ListTop)
		}
		h.releaseLeft(x, 0)
		if h.m.selActive {
			t.Error("places scrollbar drag started selection")
		}
	})
}

func TestPreviewScrollbarTrackDragAndResizeClamp(t *testing.T) {
	h := newHarness(t)
	dir := filepath.Join(h.home, "previewonly")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(strings.Repeat("line of text\n", 160)), 0o644); err != nil {
		t.Fatal(err)
	}
	h.m.dir = dir
	h.m.reloadFiles(false)
	h.goView(ViewFiles)
	h.selectFile("big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	if f.ListBar.Visible {
		t.Fatal("short list should not show a list scrollbar")
	}
	pb := f.PreviewBar
	if !pb.Visible {
		t.Fatal("long preview should show a preview scrollbar")
	}
	x := pb.Track.X
	// Pressing the track jumps, then dragging further up/down scrolls preview.
	h.pressLeft(x, pb.Track.Y+pb.Track.H-1)
	if h.m.dragMode != dragPreviewThumb {
		t.Fatalf("preview track press mode=%v", h.m.dragMode)
	}
	f = BuildFrame(h.m)
	if f.PreviewAt != f.PreviewMax || h.m.previewScroll != f.PreviewMax {
		t.Fatalf("preview track press: at=%d max=%d scroll=%d", f.PreviewAt, f.PreviewMax, h.m.previewScroll)
	}
	h.dragTo(x, pb.Track.Y)
	f = BuildFrame(h.m)
	if f.PreviewAt != 0 || h.m.previewScroll != 0 {
		t.Fatalf("preview drag to top: at=%d scroll=%d", f.PreviewAt, h.m.previewScroll)
	}
	// Midpoint is proportional.
	h.dragTo(x, pb.Track.Y+pb.Track.H/2)
	f = BuildFrame(h.m)
	if f.PreviewAt <= 0 || f.PreviewAt >= f.PreviewMax {
		t.Errorf("preview drag to middle: at=%d max=%d", f.PreviewAt, f.PreviewMax)
	}
	h.dragTo(x, pb.Track.Y+pb.Track.H+5)
	f = BuildFrame(h.m)
	if f.PreviewAt != f.PreviewMax {
		t.Errorf("preview drag past bottom: at=%d max=%d", f.PreviewAt, f.PreviewMax)
	}
	h.releaseLeft(x, pb.Track.Y+pb.Track.H+5)
	if h.m.selActive || len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
		t.Error("preview scrollbar drag triggered selection/action")
	}
	// Resize taller: preview body grows, PreviewMax shrinks, and model state
	// must clamp immediately (not just the rendered value) so wheel works.
	oldMax := f.PreviewMax
	h.msg(tea.WindowSizeMsg{Width: 100, Height: 40})
	f = BuildFrame(h.m)
	if f.PreviewMax >= oldMax {
		t.Fatalf("resize did not shrink preview max: old=%d new=%d", oldMax, f.PreviewMax)
	}
	if h.m.previewScroll != f.PreviewMax {
		t.Fatalf("previewScroll not clamped after resize: model=%d frameMax=%d", h.m.previewScroll, f.PreviewMax)
	}
	body := f.PreviewBody
	h.wheel(body.X+1, body.Y+1, true)
	f = BuildFrame(h.m)
	want := f.PreviewMax - 3
	if want < 0 {
		want = 0
	}
	if f.PreviewAt != want {
		t.Errorf("wheel up after resize: at=%d, want %d", f.PreviewAt, want)
	}
}

func TestScrollbarResizeCancelDragAndShorterListState(t *testing.T) {
	h := newHarness(t)
	makeScrollTestFiles(t, h, 60)
	h.goView(ViewFiles)
	h.selectFile("aaa-big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	origBar := f.ListBar
	if !origBar.Visible {
		t.Fatal("list scrollbar should be visible")
	}
	// Start dragging the list thumb, then resize while the button is held.
	h.pressLeft(origBar.Track.X, origBar.Thumb.Y+origBar.Thumb.H/2)
	if h.m.dragMode != dragListThumb {
		t.Fatalf("drag not started: %v", h.m.dragMode)
	}
	h.msg(tea.WindowSizeMsg{Width: 100, Height: 34})
	if h.m.leftDown || h.m.dragMode != dragNone {
		t.Errorf("resize should cancel active drag: left=%v mode=%v", h.m.leftDown, h.m.dragMode)
	}
	f = BuildFrame(h.m)
	if !f.ListBar.Visible {
		t.Fatal("list should still overflow at height 34")
	}
	if f.ListBar.Track != (Rect{X: f.List.W - 1, Y: f.List.Y, W: 1, H: f.List.H}) {
		t.Errorf("list bar geometry after resize = %s, list=%s", formatRect(f.ListBar.Track), formatRect(f.List))
	}
	if f.ListTop > f.ListBar.MaxTop {
		t.Errorf("top %d exceeds max %d after resize", f.ListTop, f.ListBar.MaxTop)
	}
	// A motion using the old captured geometry must not scroll via stale drag.
	h.dragTo(origBar.Track.X, origBar.Track.Y+origBar.Track.H)
	f2 := BuildFrame(h.m)
	if f2.ListTop != f.ListTop {
		t.Errorf("motion after cancelled drag changed top: %d -> %d", f.ListTop, f2.ListTop)
	}

	// Grow the window until the list no longer overflows: scrollbar disappears,
	// scroll clamps to 0, rows get the full width, and no stale hits remain.
	h.click(f.ListBar.Track.X, f.ListBar.Track.Y+f.ListBar.Track.H-1)
	h.msg(tea.WindowSizeMsg{Width: 100, Height: 70})
	f = BuildFrame(h.m)
	if f.ListBar.Visible {
		t.Fatalf("list should not overflow at height 70: lines=%d h=%d", f.ListLines, f.List.H)
	}
	for _, hit := range f.HitsOfKind(HitScrollbar) {
		if strings.HasPrefix(hit.ID, "scroll:list") {
			t.Errorf("stale list scrollbar hit after resize: %+v", hit)
		}
	}
	if h.m.scroll[ViewFiles] != 0 {
		t.Errorf("scroll after overflow disappeared = %d, want 0", h.m.scroll[ViewFiles])
	}
	for _, row := range f.HitsOfKind(HitRow) {
		if row.Rect.X != 0 || row.Rect.W != f.List.W {
			t.Errorf("row width after scrollbar hidden = %s, want width %d", formatRect(row.Rect), f.List.W)
		}
	}
	// Shrink back: scrollbar returns with geometry matching the new list rect.
	h.msg(tea.WindowSizeMsg{Width: 100, Height: 28})
	f = BuildFrame(h.m)
	if !f.ListBar.Visible {
		t.Fatal("list scrollbar should return after shrinking")
	}
	if f.ListBar.Track != (Rect{X: f.List.W - 1, Y: f.List.Y, W: 1, H: f.List.H}) {
		t.Errorf("restored bar geometry = %s, list=%s", formatRect(f.ListBar.Track), formatRect(f.List))
	}
	assertScrollbarVisuals(t, f, f.ListBar, "scroll:list")
	// Re-select the long file so the preview scrollbar is visible again after
	// the list scrolling above changed the selected row.
	h.selectFile("aaa-big.txt")
	h.settlePreview()
	f = BuildFrame(h.m)
	if !f.PreviewBar.Visible {
		t.Fatal("preview scrollbar should be visible for aaa-big.txt")
	}
	assertScrollbarVisuals(t, f, f.PreviewBar, "scroll:preview")

	// List shrinks (entries reload with fewer items) while overflowing before:
	// scroll clamps and a live drag is cancelled rather than using stale maxTop.
	h.click(f.ListBar.Track.X, f.ListBar.Track.Y+f.ListBar.Track.H-1)
	f = BuildFrame(h.m)
	if f.ListTop == 0 {
		t.Fatal("expected list scrolled down before shrink")
	}
	h.pressLeft(f.ListBar.Track.X, f.ListBar.Thumb.Y+f.ListBar.Thumb.H/2)
	if h.m.dragMode != dragListThumb {
		t.Fatal("drag not started before shrink")
	}
	h.m.entries = h.m.entries[:2]
	h.m.entriesRev++
	h.m.clampCursor()
	f = BuildFrame(h.m)
	if f.ListBar.Visible {
		t.Fatal("list scrollbar should hide after entries shrink below viewport")
	}
	h.dragTo(f.List.W-1, f.List.Y+f.List.H-1)
	if h.m.leftDown || h.m.dragMode != dragNone {
		t.Errorf("drag not cancelled after list shrank: left=%v mode=%v", h.m.leftDown, h.m.dragMode)
	}
	f = BuildFrame(h.m)
	if h.m.scroll[ViewFiles] != 0 {
		t.Errorf("scroll after shrink = %d, want 0", h.m.scroll[ViewFiles])
	}
}

func TestScrollbarHoverAndGeometryMatch(t *testing.T) {
	h := newHarness(t)
	makeScrollTestFiles(t, h, 60)
	h.goView(ViewFiles)
	h.selectFile("aaa-big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	listBar := f.ListBar
	previewBar := f.PreviewBar
	if !listBar.Visible || !previewBar.Visible {
		t.Fatalf("expected both scrollbars: list=%v preview=%v", listBar.Visible, previewBar.Visible)
	}
	assertScrollbarVisuals(t, f, listBar, "scroll:list")
	assertScrollbarVisuals(t, f, previewBar, "scroll:preview")

	// Row hits never overlap the reserved scrollbar columns.
	for _, row := range f.HitsOfKind(HitRow) {
		if row.Rect.X+row.Rect.W > listBar.Track.X {
			t.Errorf("row hit overlaps list bar: %s barX=%d", formatRect(row.Rect), listBar.Track.X)
		}
	}
	if got := f.HitAt(previewBar.Track.X, previewBar.Track.Y); got == nil || got.ID != "scroll:preview:track" && got.ID != "scroll:preview:thumb" {
		t.Errorf("preview bar hit = %+v", got)
	}

	// Hovering the thumb or track sets stable ids and changes the paint.
	x := listBar.Track.X
	thumbY := listBar.Thumb.Y + listBar.Thumb.H/2
	normalThumb := f.CellPaintAt(x, thumbY)
	normalTrack := f.CellPaintAt(x, listBar.Track.Y+listBar.Track.H-1)
	h.moveTo(x, thumbY)
	if h.m.hoverKind != HitScrollbar || h.m.hoverID != "scroll:list:thumb" {
		t.Errorf("thumb hover = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	f = BuildFrame(h.m)
	if f.CellPaintAt(x, thumbY) == normalThumb {
		t.Error("hovered thumb paint did not change")
	}
	trackY := listBar.Track.Y + listBar.Track.H - 1
	if trackY >= listBar.Thumb.Y && trackY < listBar.Thumb.Y+listBar.Thumb.H {
		t.Skip("thumb fills track")
	}
	h.moveTo(x, trackY)
	if h.m.hoverKind != HitScrollbar || h.m.hoverID != "scroll:list:track" {
		t.Errorf("track hover = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	f = BuildFrame(h.m)
	if f.CellPaintAt(x, trackY) == normalTrack {
		t.Error("hovered track paint did not change")
	}
	// Moving back to the row area clears scrollbar hover and hovers the row.
	row := f.HitsOfKind(HitRow)[0]
	h.moveTo(row.Rect.X+2, row.Rect.Y)
	if h.m.hoverKind != HitRow {
		t.Errorf("hover after leaving scrollbar = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	// Pressing the track must not leave a text selection behind.
	f = BuildFrame(h.m)
	h.click(f.ListBar.Track.X, f.ListBar.Track.Y+f.ListBar.Track.H-1)
	if h.m.selActive {
		t.Error("track click left text selection active")
	}
}
