package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/places"
)

// mouseMsg sends one raw mouse event against the freshly built frame.
func (h *testHarness) mouseMsg(msg tea.MouseMsg) tea.Cmd {
	h.t.Helper()
	h.m.frame = BuildFrame(h.m)
	_, cmd := h.m.Update(msg)
	h.syncFrame()
	return cmd
}

// click sends a press + release (no movement) at (x, y): a left click.
func (h *testHarness) click(x, y int) tea.Cmd {
	h.t.Helper()
	c1 := h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	c2 := h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	return batchCmds(c1, c2)
}

func (h *testHarness) pressLeft(x, y int) tea.Cmd {
	return h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
}

func (h *testHarness) releaseLeft(x, y int) tea.Cmd {
	return h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
}

// moveTo sends a hover motion (no button held).
func (h *testHarness) moveTo(x, y int) tea.Cmd {
	return h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
}

// dragTo sends a motion with the left button held.
func (h *testHarness) dragTo(x, y int) tea.Cmd {
	return h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft})
}

func (h *testHarness) rightClick(x, y int) tea.Cmd {
	h.t.Helper()
	cmd := h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonRight})
	h.mouseMsg(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionRelease, Button: tea.MouseButtonRight})
	return cmd
}

func (h *testHarness) wheel(x, y int, up bool) tea.Cmd {
	h.t.Helper()
	h.m.frame = BuildFrame(h.m)
	btn := tea.MouseButtonWheelDown
	if up {
		btn = tea.MouseButtonWheelUp
	}
	_, cmd := h.m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: btn})
	h.syncFrame()
	return cmd
}

func hitsByID(f *Frame, kind HitKind) map[string]Hit {
	out := map[string]Hit{}
	for _, h := range f.HitsOfKind(kind) {
		out[h.ID] = h
	}
	return out
}

func TestFrameHitGeometry(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	f := BuildFrame(h.m)
	// Tabs: 4, on row 0, inside the header.
	tabs := f.HitsOfKind(HitTab)
	if len(tabs) != 4 {
		t.Fatalf("tabs = %+v", tabs)
	}
	for i, tab := range tabs {
		if tab.Rect.Y != 0 || tab.Rect.H != 1 || tab.Rect.X < 0 || tab.Rect.X+tab.Rect.W > f.W {
			t.Errorf("tab %d rect out of header: %s", i, formatRect(tab.Rect))
		}
		if i > 0 && tab.Rect.X < tabs[i-1].Rect.X+tabs[i-1].Rect.W {
			t.Errorf("tabs overlap: %s vs %s", formatRect(tabs[i-1].Rect), formatRect(tab.Rect))
		}
	}
	// Filter chips: 5 in the Apps view, on the filter row.
	chips := f.HitsOfKind(HitChip)
	if len(chips) != 6 {
		t.Fatalf("app chips = %d", len(chips))
	}
	for _, c := range chips {
		if c.Rect.Y != 1 {
			t.Errorf("chip y = %d, want 1", c.Rect.Y)
		}
	}
	// Rows cover every app, inside the list rect, non-overlapping vertically.
	rows := f.HitsOfKind(HitRow)
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	for i, r := range rows {
		if r.Rect.X != 0 || r.Rect.W != f.List.W || r.Rect.H != 1 {
			t.Errorf("row rect = %s, list=%s", formatRect(r.Rect), formatRect(f.List))
		}
		if !f.List.Contains(r.Rect.X, r.Rect.Y) {
			t.Errorf("row outside list: %s", formatRect(r.Rect))
		}
		if i > 0 && r.Rect.Y <= rows[i-1].Rect.Y {
			t.Errorf("rows not increasing: %d <= %d", r.Rect.Y, rows[i-1].Rect.Y)
		}
		if r.Index != i {
			t.Errorf("row index = %d, want %d", r.Index, i)
		}
	}
	// Preview buttons.
	btns := hitsByID(f, HitButton)
	for _, id := range []string{"app:start", "app:reveal", "app:edit"} {
		b, ok := btns[id]
		if !ok {
			t.Fatalf("missing button %q", id)
		}
		if !f.Preview.Contains(b.Rect.X, b.Rect.Y) {
			t.Errorf("button %q outside preview: %s", id, formatRect(b.Rect))
		}
		if b.Rect.Y <= rows[0].Rect.Y {
			t.Errorf("button %q overlaps list vertically", id)
		}
	}
	if !f.ShowPreview {
		t.Fatal("preview should be shown at 100 cols")
	}
	// Places view.
	h.goView(ViewPlaces)
	f = BuildFrame(h.m)
	if got := len(f.HitsOfKind(HitChip)); got != 4 {
		t.Errorf("place chips = %d", got)
	}
	// Files view: crumbs + buttons.
	h.goView(ViewFiles)
	f = BuildFrame(h.m)
	crumbs := f.HitsOfKind(HitCrumb)
	if len(crumbs) == 0 {
		t.Fatal("no breadcrumb hits")
	}
	last := crumbs[len(crumbs)-1]
	if last.Item != h.dir {
		t.Errorf("last crumb = %q, want %q", last.Item, h.dir)
	}
	for _, c := range crumbs {
		if c.Rect.Y != 1 {
			t.Errorf("crumb y = %d, want 1", c.Rect.Y)
		}
	}
	btns = hitsByID(f, HitButton)
	for _, id := range []string{"file:explorer", "file:openwin", "file:copy", "file:copywsl"} {
		if _, ok := btns[id]; !ok {
			t.Errorf("missing files button %q", id)
		}
	}
	// Narrow terminal hides the preview and gives the list full width.
	h.m.SetSize(70, 24)
	f = BuildFrame(h.m)
	if f.ShowPreview || f.List.W != 70 {
		t.Errorf("70 cols: preview=%v listW=%d", f.ShowPreview, f.List.W)
	}
	if len(f.HitsOfKind(HitButton)) != 0 {
		t.Error("no preview buttons should exist when preview is hidden")
	}
	// Tiny terminal has no hits at all.
	h.m.SetSize(40, 8)
	f = BuildFrame(h.m)
	if len(f.Hits) != 0 || !f.Tiny {
		t.Errorf("tiny frame hits = %+v tiny=%v", f.Hits, f.Tiny)
	}
	// Footer hints are clickable (HitHint), but the status row never carries hits.
	h.m.SetSize(100, 28)
	f = BuildFrame(h.m)
	for _, hit := range f.Hits {
		if hit.Rect.Y == f.H-2 {
			t.Errorf("hit on status row: %+v", hit)
		}
		if hit.Rect.Y == f.H-1 && hit.Kind != HitHint {
			t.Errorf("non-hint hit on footer row: %+v", hit)
		}
	}
	if hints := f.HitsOfKind(HitHint); len(hints) == 0 {
		t.Error("footer hints should be clickable")
	}
}

func TestFrameWheelTarget(t *testing.T) {
	f := &Frame{
		W:           100,
		H:           28,
		ShowPreview: true,
		List:        Rect{X: 0, Y: 2, W: 57, H: 20},
		Preview:     Rect{X: 58, Y: 2, W: 42, H: 20},
	}
	cases := []struct {
		x, y int
		want WheelTarget
	}{
		{60, 5, WheelPreview},
		{58, 2, WheelPreview},
		{99, 21, WheelPreview},
		{10, 5, WheelList},
		{57, 5, WheelList},  // separator column belongs to the list
		{10, 0, WheelList},  // header
		{60, 0, WheelList},  // header above preview
		{60, 27, WheelList}, // footer below preview
	}
	for _, c := range cases {
		if got := f.WheelTarget(c.x, c.y); got != c.want {
			t.Errorf("WheelTarget(%d,%d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
	f.ShowPreview = false
	if got := f.WheelTarget(60, 5); got != WheelList {
		t.Errorf("hidden preview should target the list, got %v", got)
	}
	var nilFrame *Frame
	if nilFrame.WheelTarget(0, 0) != WheelList {
		t.Error("nil frame should default to list")
	}
}

func TestIsDoubleClickBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	prev := clickInfo{valid: true, view: ViewPlaces, item: "place:/tmp", y: 5, at: now}
	if !isDoubleClick(prev, ViewPlaces, "place:/tmp", now.Add(399*time.Millisecond)) {
		t.Error("399ms should be a double click")
	}
	if !isDoubleClick(prev, ViewPlaces, "place:/tmp", now.Add(DoubleClickWindow)) {
		t.Error("exactly 400ms should be a double click")
	}
	if isDoubleClick(prev, ViewPlaces, "place:/tmp", now.Add(401*time.Millisecond)) {
		t.Error("401ms should not be a double click")
	}
	if isDoubleClick(prev, ViewPlaces, "place:/other", now.Add(100*time.Millisecond)) {
		t.Error("different row must not double-click")
	}
	if isDoubleClick(prev, ViewApps, "place:/tmp", now.Add(100*time.Millisecond)) {
		t.Error("different view must not double-click")
	}
	if isDoubleClick(clickInfo{}, ViewPlaces, "place:/tmp", now) {
		t.Error("zero click must not be a double click")
	}
	if isDoubleClick(prev, ViewPlaces, "place:/tmp", now.Add(-time.Millisecond)) {
		t.Error("clock going backwards must not double-click")
	}
}

func TestClickTabsSwitchViews(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	f := BuildFrame(h.m)
	tabs := hitsByID(f, HitTab)
	for _, tc := range []struct {
		id   string
		want View
	}{
		{"tab:places", ViewPlaces},
		{"tab:files", ViewFiles},
		{"tab:apps", ViewApps},
	} {
		h.syncFrame()
		f = BuildFrame(h.m)
		tab := hitsByID(f, HitTab)[tc.id]
		h.click(tab.Rect.X+tab.Rect.W/2, tab.Rect.Y)
		if h.m.ViewName() != tc.want {
			t.Errorf("click %s -> view %v, want %v", tc.id, h.m.ViewName(), tc.want)
		}
	}
	// Help tab opens and closes the help overlay.
	tabs = hitsByID(BuildFrame(h.m), HitTab)
	help := tabs["tab:help"]
	h.click(help.Rect.X+1, help.Rect.Y)
	if !h.m.help {
		t.Fatal("clicking the help tab should open help")
	}
	h.syncFrame()
	help = hitsByID(BuildFrame(h.m), HitTab)["tab:help"]
	h.click(help.Rect.X+1, help.Rect.Y)
	if h.m.help {
		t.Error("clicking the help tab again should close help")
	}
}

func TestClickRowSelectsAndDoubleClickEnters(t *testing.T) {
	h := newHarness(t)
	target := filepath.Join(h.home, "develop")
	os.MkdirAll(target, 0o755)
	os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755)
	os.WriteFile(h.paths.DirSelectorConf, []byte("kura|"+h.dir+"\n开发|"+target+"\n"), 0o644)
	h.m.reloadBookmarks()
	h.goView(ViewPlaces)
	h.m.cursor[ViewPlaces] = 0
	h.m.refreshPreview()
	h.syncFrame()

	rows := BuildFrame(h.m).HitsOfKind(HitRow)
	if len(rows) != 2 {
		t.Fatalf("place rows = %+v", rows)
	}
	// Single click on the second row selects it and updates the preview
	// (selection is immediate; the preview body loads via the debounced cmd).
	h.click(rows[1].Rect.X+4, rows[1].Rect.Y)
	if h.m.cursor[ViewPlaces] != 1 {
		t.Fatalf("cursor after click = %d", h.m.cursor[ViewPlaces])
	}
	h.settlePreview()
	if h.m.previewKey != "place:"+target {
		t.Errorf("preview key = %q, want %q", h.m.previewKey, "place:"+target)
	}
	if h.m.ViewName() != ViewPlaces {
		t.Fatal("single click must not run the default action")
	}

	// Clicking a different row resets the double-click candidate.
	h.now = h.now.Add(100 * time.Millisecond)
	rows = BuildFrame(h.m).HitsOfKind(HitRow)
	h.click(rows[0].Rect.X+4, rows[0].Rect.Y)
	if h.m.cursor[ViewPlaces] != 0 || h.m.ViewName() != ViewPlaces {
		t.Fatalf("different-row click: cursor=%d view=%v", h.m.cursor[ViewPlaces], h.m.ViewName())
	}

	// Second click on the same row within 400ms = Enter (enter the place).
	h.now = h.now.Add(200 * time.Millisecond)
	h.click(rows[0].Rect.X+4, rows[0].Rect.Y)
	if h.m.ViewName() != ViewFiles {
		t.Fatalf("double click should enter Files, got view %v", h.m.ViewName())
	}
	if h.m.Dir() != h.dir {
		t.Errorf("double click entered %q, want %q", h.m.Dir(), h.dir)
	}

	// Clicking the same row twice with >400ms between is not a double click.
	h2 := newHarness(t)
	os.MkdirAll(filepath.Dir(h2.paths.DirSelectorConf), 0o755)
	os.WriteFile(h2.paths.DirSelectorConf, []byte("kura|"+h2.dir+"\n"), 0o644)
	h2.m.reloadBookmarks()
	h2.goView(ViewPlaces)
	rows2 := BuildFrame(h2.m).HitsOfKind(HitRow)
	h2.click(rows2[0].Rect.X+2, rows2[0].Rect.Y)
	h2.now = h2.now.Add(500 * time.Millisecond)
	h2.click(rows2[0].Rect.X+2, rows2[0].Rect.Y)
	if h2.m.ViewName() != ViewPlaces {
		t.Errorf("slow second click triggered action: view=%v", h2.m.ViewName())
	}
	// Three rapid clicks: the third starts a new click pair (no repeated action).
	h3 := newHarness(t)
	os.MkdirAll(filepath.Dir(h3.paths.DirSelectorConf), 0o755)
	os.WriteFile(h3.paths.DirSelectorConf, []byte("kura|"+h3.dir+"\n"), 0o644)
	h3.m.reloadBookmarks()
	h3.goView(ViewPlaces)
	rows3 := BuildFrame(h3.m).HitsOfKind(HitRow)
	h3.click(rows3[0].Rect.X+2, rows3[0].Rect.Y)
	h3.now = h3.now.Add(100 * time.Millisecond)
	h3.click(rows3[0].Rect.X+2, rows3[0].Rect.Y) // triggers enter -> Files view
	if h3.m.ViewName() != ViewFiles {
		t.Fatalf("double click failed")
	}
	h3.now = h3.now.Add(100 * time.Millisecond)
	h3.click(rows3[0].Rect.X+2, rows3[0].Rect.Y) // now in Files view: different view, no double click
	if h3.m.ViewName() != ViewFiles {
		t.Errorf("third click unexpectedly changed view to %v", h3.m.ViewName())
	}
}

func TestClickAppRowDoubleClickLaunches(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.selectApp("docker")
	h.m.cursor[ViewApps] = 0
	h.m.refreshPreview()
	h.syncFrame()
	row := BuildFrame(h.m).HitsOfKind(HitRow)[0]
	h.click(row.Rect.X+6, row.Rect.Y)
	if h.m.cursor[ViewApps] != 0 || len(h.execCalls) != 0 {
		t.Fatalf("single click should only select: cursor=%d exec=%d", h.m.cursor[ViewApps], len(h.execCalls))
	}
	h.now = h.now.Add(150 * time.Millisecond)
	h.click(row.Rect.X+6, row.Rect.Y)
	if len(h.execCalls) != 1 {
		t.Fatalf("double click should launch the CLI app: exec=%d", len(h.execCalls))
	}
	if h.m.quitCalled {
		t.Error("double-click launch must not quit the TUI")
	}
}

func TestClickBreadcrumbs(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	uiDir := filepath.Join(h.dir, "internal", "ui")
	h.m.dir = uiDir
	h.m.reloadFiles(false)
	h.syncFrame()
	f := BuildFrame(h.m)
	crumbs := f.HitsOfKind(HitCrumb)
	if len(crumbs) < 3 {
		t.Fatalf("crumbs = %+v", crumbs)
	}
	var workCrumb, homeCrumb *Hit
	for _, c := range crumbs {
		cp := c
		if c.Item == h.dir {
			workCrumb = &cp
		}
		if c.Item == h.home {
			homeCrumb = &cp
		}
	}
	if workCrumb == nil || homeCrumb == nil {
		t.Fatalf("missing crumbs: %+v", crumbs)
	}
	// Clicking the work directory crumb jumps there.
	h.click(workCrumb.Rect.X+workCrumb.Rect.W/2, workCrumb.Rect.Y)
	if h.m.Dir() != h.dir {
		t.Fatalf("dir after crumb click = %q, want %q", h.m.Dir(), h.dir)
	}
	if h.m.ViewName() != ViewFiles {
		t.Errorf("crumb click changed view to %v", h.m.ViewName())
	}
	if h.m.cursor[ViewFiles] != 0 {
		t.Errorf("cursor after crumb jump = %d", h.m.cursor[ViewFiles])
	}
	// Clicking the last crumb (current dir) is a no-op.
	h.m.dir = uiDir
	h.m.reloadFiles(false)
	h.syncFrame()
	crumbs = BuildFrame(h.m).HitsOfKind(HitCrumb)
	last := crumbs[len(crumbs)-1]
	h.click(last.Rect.X+last.Rect.W/2, last.Rect.Y)
	if h.m.Dir() != uiDir {
		t.Errorf("clicking current crumb changed dir: %q", h.m.Dir())
	}
	// Clicking the home crumb.
	h.syncFrame()
	crumbs = BuildFrame(h.m).HitsOfKind(HitCrumb)
	h.click(crumbs[0].Rect.X+crumbs[0].Rect.W/2, crumbs[0].Rect.Y)
	if h.m.Dir() != h.home {
		t.Errorf("home crumb click -> %q, want %q", h.m.Dir(), h.home)
	}
}

func TestWheelScrolling(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	if !f.ShowPreview || f.PreviewMax <= 0 {
		t.Fatalf("expected scrollable preview: show=%v max=%d body=%s", f.ShowPreview, f.PreviewMax, formatRect(f.PreviewBody))
	}
	px := f.Preview.X + f.Preview.W/2
	py := f.Preview.Y + f.Preview.H/2
	// Wheel down over the preview scrolls the preview, not the list.
	before := h.m.cursor[ViewFiles]
	h.wheel(px, py, false)
	if h.m.previewScroll != 3 || h.m.cursor[ViewFiles] != before {
		t.Fatalf("wheel preview down: scroll=%d cursor=%d", h.m.previewScroll, h.m.cursor[ViewFiles])
	}
	h.syncFrame()
	f = BuildFrame(h.m)
	if f.PreviewAt != 3 {
		t.Errorf("PreviewAt = %d, want 3", f.PreviewAt)
	}
	h.wheel(px, py, false)
	if h.m.previewScroll != 6 {
		t.Errorf("second wheel down: %d", h.m.previewScroll)
	}
	h.wheel(px, py, true)
	if h.m.previewScroll != 3 {
		t.Errorf("wheel up: %d", h.m.previewScroll)
	}
	// Scrolling far down clamps at PreviewMax.
	for i := 0; i < 50; i++ {
		h.wheel(px, py, false)
	}
	if h.m.previewScroll != f.PreviewMax {
		t.Errorf("preview scroll = %d, max = %d", h.m.previewScroll, f.PreviewMax)
	}
	// Wheel up from max walks back.
	h.wheel(px, py, true)
	if h.m.previewScroll != f.PreviewMax-3 {
		t.Errorf("preview scroll after up = %d", h.m.previewScroll)
	}

	// Wheel over the list moves the selection by 3 rows and leaves the
	// preview scroll untouched.
	h.m.dir = h.dir
	h.m.reloadFiles(false)
	h.selectFile("..")
	h.m.previewScroll = 0
	h.syncFrame()
	f = BuildFrame(h.m)
	lx := 5
	ly := f.List.Y + 3
	total := len(h.m.visibleFiles())
	h.wheel(lx, ly, false)
	if h.m.cursor[ViewFiles] != 3 {
		t.Fatalf("wheel list down: cursor=%d (total %d)", h.m.cursor[ViewFiles], total)
	}
	if h.m.previewScroll != 0 {
		t.Errorf("list wheel changed preview scroll: %d", h.m.previewScroll)
	}
	h.wheel(lx, ly, true)
	if h.m.cursor[ViewFiles] != 0 {
		t.Errorf("wheel list up: cursor=%d", h.m.cursor[ViewFiles])
	}
	// Clamped at the bottom.
	for i := 0; i < 100; i++ {
		h.wheel(lx, ly, false)
	}
	if h.m.cursor[ViewFiles] != total-1 {
		t.Errorf("cursor = %d, want %d", h.m.cursor[ViewFiles], total-1)
	}
}

func TestRightClickOpensMenuAndSelectsRow(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.m.cursor[ViewApps] = 1
	h.m.refreshPreview()
	h.syncFrame()
	rows := BuildFrame(h.m).HitsOfKind(HitRow)
	// Right-click on row 0 selects it first and opens its context menu.
	h.rightClick(rows[0].Rect.X+4, rows[0].Rect.Y)
	if h.m.cursor[ViewApps] != 0 {
		t.Errorf("right click cursor = %d, want 0", h.m.cursor[ViewApps])
	}
	if h.m.menu == nil || !h.m.menu.titleHasPrefix("启动台") {
		t.Fatalf("right click on row should open app menu, got %+v", h.m.menu)
	}
	if len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
		t.Error("right click must not execute a menu action by itself")
	}
	if h.m.lastClick.valid {
		t.Error("right click should not arm double-click detection")
	}
	// Right-click again closes the menu without opening another.
	h.rightClick(rows[2].Rect.X+4, rows[2].Rect.Y)
	if h.m.menu != nil {
		t.Error("right click while menu open should close it")
	}
	// Left click still selects rows afterwards.
	h.click(rows[0].Rect.X+4, rows[0].Rect.Y)
	if h.m.cursor[ViewApps] != 0 || h.m.menu != nil {
		t.Errorf("left click after right click: cursor=%d menu=%v", h.m.cursor[ViewApps], h.m.menu != nil)
	}
	// A release without a preceding press is ignored.
	h.syncFrame()
	rows = BuildFrame(h.m).HitsOfKind(HitRow)
	_, cmd := h.m.Update(tea.MouseMsg{X: rows[2].Rect.X + 4, Y: rows[2].Rect.Y, Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft})
	if cmd != nil || h.m.cursor[ViewApps] != 0 {
		t.Error("stray mouse release should be ignored")
	}
}

func TestPreviewButtonClicksAppsView(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.selectApp("Visual Studio Code")
	f := BuildFrame(h.m)
	btns := hitsByID(f, HitButton)
	// 启动
	start := btns["app:start"]
	cmd := h.click(start.Rect.X+1, start.Rect.Y)
	msg := h.run(cmd)
	if len(h.bgCalls) != 1 || strings.Join(h.bgCalls[0].argv, " ") != "code --unity-launch" {
		t.Fatalf("start button bg calls = %+v", h.bgCalls)
	}
	h.update(msg)
	// 打开位置
	h.fake.Calls = nil
	h.syncFrame()
	reveal := hitsByID(BuildFrame(h.m), HitButton)["app:reveal"]
	cmd = h.click(reveal.Rect.X+1, reveal.Rect.Y)
	h.update(h.run(cmd))
	foundExplorer := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" {
			foundExplorer = true
		}
	}
	if !foundExplorer {
		t.Errorf("reveal button calls = %+v", h.fake.Calls)
	}
	// 编辑参数 -> opens $EDITOR via ExecProcess.
	h.syncFrame()
	edit := hitsByID(BuildFrame(h.m), HitButton)["app:edit"]
	h.click(edit.Rect.X+1, edit.Rect.Y)
	if len(h.execCalls) != 1 {
		t.Fatalf("edit button exec calls = %d", len(h.execCalls))
	}
}

func TestModalConfirmButtons(t *testing.T) {
	h := newHarness(t)
	conf := h.paths.DirSelectorConf
	os.MkdirAll(filepath.Dir(conf), 0o755)
	os.WriteFile(conf, []byte("kura|"+h.dir+"\n"), 0o644)
	h.m.reloadBookmarks()
	h.goView(ViewPlaces)
	h.special(tea.KeyCtrlD)
	if h.m.confirm == nil {
		t.Fatal("Ctrl+D should open the confirm modal")
	}
	f := BuildFrame(h.m)
	if len(f.HitsOfKind(HitRow)) != 0 {
		t.Error("modal frame must not expose list rows")
	}
	btns := hitsByID(f, HitButton)
	no, ok := btns["confirm:no"]
	if !ok {
		t.Fatalf("missing cancel button: %+v", f.Hits)
	}
	h.click(no.Rect.X+1, no.Rect.Y)
	if h.m.confirm != nil {
		t.Error("clicking cancel should close the modal")
	}
	if len(h.m.bookmarks) != 1 {
		t.Error("cancel must not delete the bookmark")
	}
	// Confirm via button.
	h.special(tea.KeyCtrlD)
	h.syncFrame()
	yes := hitsByID(BuildFrame(h.m), HitButton)["confirm:yes"]
	h.click(yes.Rect.X+1, yes.Rect.Y)
	if h.m.confirm != nil {
		t.Error("confirm button should close the modal")
	}
	if len(h.m.bookmarks) != 0 {
		t.Errorf("bookmark not deleted: %+v", h.m.bookmarks)
	}
	// Wheel and row clicks do nothing while the modal is open.
	h.m.confirm = &confirmState{bookmark: bookmarkRef{Name: "x", Path: "/x"}}
	before := h.m.cursor[ViewPlaces]
	h.wheel(10, 10, false)
	h.click(10, 10)
	if h.m.cursor[ViewPlaces] != before {
		t.Error("wheel/click moved cursor under modal")
	}
}

func TestClickedPlaceRowPreviewButton(t *testing.T) {
	h := newHarness(t)
	os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755)
	os.WriteFile(h.paths.DirSelectorConf, []byte("kura|"+h.dir+"\n"), 0o644)
	h.m.reloadBookmarks()
	h.goView(ViewPlaces)
	f := BuildFrame(h.m)
	btns := hitsByID(f, HitButton)
	enter, ok := btns["place:enter"]
	if !ok {
		t.Fatalf("missing place enter button: %+v", f.Hits)
	}
	h.click(enter.Rect.X+1, enter.Rect.Y)
	if h.m.ViewName() != ViewFiles || h.m.Dir() != h.dir {
		t.Errorf("enter button: view=%v dir=%q", h.m.ViewName(), h.m.Dir())
	}
	// Explorer and bookmark buttons.
	h.goView(ViewPlaces)
	h.syncFrame()
	f = BuildFrame(h.m)
	h.fake.Calls = nil
	expl := hitsByID(f, HitButton)["place:explorer"]
	h.update(h.run(h.click(expl.Rect.X+1, expl.Rect.Y)))
	found := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" {
			found = true
		}
	}
	if !found {
		t.Errorf("place explorer button calls = %+v", h.fake.Calls)
	}
	h.syncFrame()
	f = BuildFrame(h.m)
	bm := hitsByID(f, HitButton)["place:bookmark"]
	h.click(bm.Rect.X+1, bm.Rect.Y)
	if h.m.toast == nil || h.m.toast.kind != ToastInfo { // already bookmarked
		t.Errorf("place bookmark button toast = %+v", h.m.toast)
	}
}

func TestClickGroupHeaderDoesNothing(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	f := BuildFrame(h.m)
	rows := f.HitsOfKind(HitRow)
	if len(rows) == 0 {
		t.Fatal("no rows")
	}
	// The group header is the row directly above the first selectable row.
	headerY := rows[0].Rect.Y - 1
	if f.List.Contains(0, headerY) {
		if hit := f.HitAt(2, headerY); hit != nil {
			t.Errorf("group header should not be clickable, got %+v", hit)
		}
	}
	h.click(2, headerY)
	if h.m.cursor[ViewApps] != 0 {
		t.Errorf("header click moved cursor: %d", h.m.cursor[ViewApps])
	}
	// Clicking outside every hit clears double-click state without side effects.
	h.m.lastClick = clickInfo{valid: true, view: ViewApps, item: "x", at: h.now}
	h.click(0, 0)
	if h.m.lastClick.valid {
		t.Error("blank click should clear lastClick")
	}
}

func TestPlaceGroupHitRowsMatchFilteredItems(t *testing.T) {
	h := newHarness(t)
	os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755)
	os.WriteFile(h.paths.DirSelectorConf, []byte("a|"+h.home+"\nb|"+h.dir+"\n"), 0o644)
	h.m.reloadBookmarks()
	h.update(recentLoadedMsg{items: []places.RecentItem{{Path: h.home, Score: 3}}})
	h.goView(ViewPlaces)
	f := BuildFrame(h.m)
	rows := f.HitsOfKind(HitRow)
	placesList := h.m.visiblePlaces()
	if len(rows) != len(placesList) {
		t.Fatalf("rows=%d items=%d", len(rows), len(placesList))
	}
	for _, r := range rows {
		wantKey := "place:" + placesList[r.Index].Path
		if r.Item != wantKey {
			t.Errorf("row item = %q, want %q", r.Item, wantKey)
		}
	}
}
