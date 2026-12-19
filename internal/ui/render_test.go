package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func assertFrameShape(t *testing.T, out string, w, h int) {
	t.Helper()
	lines := strings.Split(out, "\n")
	if len(lines) != h {
		t.Errorf("rendered %d lines, want %d", len(lines), h)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != w {
			t.Errorf("line %d width = %d, want %d: %q", i, got, w, line)
		}
	}
}

func TestRenderFrameShapeAcrossViewsAndSizes(t *testing.T) {
	sizes := [][2]int{{80, 24}, {100, 28}, {120, 32}, {76, 20}, {75, 20}, {60, 16}}
	for _, sz := range sizes {
		for _, view := range []View{ViewApps, ViewPlaces, ViewFiles} {
			h := newHarness(t)
			h.setApps()
			h.m.SetSize(sz[0], sz[1])
			h.goView(view)
			out := h.view()
			assertFrameShape(t, out, sz[0], sz[1])
			mustContain(t, out, "wsl-hub")
			mustContain(t, out, "启动台")
			mustContain(t, out, "目录")
			mustContain(t, out, "文件")
			switch view {
			case ViewApps:
				mustContain(t, out, "全部")
				mustContain(t, out, "GUI")
			case ViewPlaces:
				if sz[0] >= 80 {
					mustContain(t, out, "书签")
				}
			case ViewFiles:
				mustContain(t, out, "kura")
			}
		}
	}
}

func TestRenderHelpAtSizes(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 36}, {60, 20}} {
		h := newHarness(t)
		h.m.SetSize(sz[0], sz[1])
		h.special(tea.KeyF1)
		out := h.view()
		assertFrameShape(t, out, sz[0], sz[1])
		mustContain(t, out, "全局")
		mustContain(t, out, "文件")
		mustContain(t, out, "鼠标")
		mustContain(t, out, "关闭帮助")
		if sz[0] >= 80 {
			mustContain(t, out, "Esc 关闭帮助")
		}
	}
	// One-column fallback for very narrow terminals.
	h := newHarness(t)
	h.m.SetSize(50, 24)
	h.special(tea.KeyF1)
	out := h.view()
	assertFrameShape(t, out, 50, 24)
	mustContain(t, out, "全局")
}

func TestRenderAppsSkeletonWhileScanning(t *testing.T) {
	h := newHarness(t)
	h.m.apps = nil
	h.m.appsRev++
	h.m.appScanning = true
	out := h.view()
	mustContain(t, out, "正在扫描程序")
	mustContain(t, out, "正在后台扫描程序")
	// Skeleton lines must not be clickable rows.
	f := BuildFrame(h.m)
	if len(f.HitsOfKind(HitRow)) != 0 {
		t.Errorf("skeleton rows exposed as clickable: %+v", f.HitsOfKind(HitRow))
	}
	assertFrameShape(t, out, 100, 28)
}

func TestRenderFilesPreviewScrolling(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("big.txt")
	h.settlePreview()
	out := h.view()
	mustContain(t, out, "line")
	mustContain(t, out, "big.txt")
	f := BuildFrame(h.m)
	if f.PreviewMax <= 0 {
		t.Fatalf("expected scrollable preview, max=%d", f.PreviewMax)
	}
	h.m.previewScroll = 5
	h.view()
	f = BuildFrame(h.m)
	if f.PreviewAt != 5 {
		t.Errorf("PreviewAt = %d, want 5", f.PreviewAt)
	}
	// Scroll position is clamped when switching to an unscrollable file.
	h.selectFile("main.go")
	if h.m.previewScroll != 0 {
		t.Errorf("preview scroll should reset on selection change: %d", h.m.previewScroll)
	}
}

func TestRenderHeaderTabsShowActiveView(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewPlaces)
	f := BuildFrame(h.m)
	active := ""
	for _, tab := range f.HitsOfKind(HitTab) {
		if tab.ID == "tab:places" {
			active = tab.ID
		}
	}
	if active != "tab:places" {
		t.Fatal("places tab missing")
	}
	out := h.view()
	// The tabs are present with numeric prefixes.
	mustContain(t, out, "1 启动台")
	mustContain(t, out, "2 目录")
	mustContain(t, out, "3 文件")
	mustContain(t, out, "? 帮助")
}

func TestRenderToastAndStatus(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.update(h.run(h.ctrlShiftY()))
	out := h.view()
	mustContain(t, out, "已复制")
	if h.m.toast == nil {
		t.Fatal("toast missing")
	}
	// Expired toast is not rendered.
	h.now = h.m.toast.expires.Add(time.Second)
	out = h.view()
	if strings.Contains(out, "已复制") {
		t.Error("expired toast should not be rendered")
	}
	// Expiry message clears it.
	h.update(toastExpireMsg{id: h.m.toast.id})
	if h.m.toast != nil {
		t.Error("toastExpireMsg should clear the toast")
	}
}

func TestRenderTinyAndMinimum(t *testing.T) {
	h := newHarness(t)
	for _, sz := range [][2]int{{20, 5}, {40, 8}, {49, 24}, {80, 11}} {
		h.m.SetSize(sz[0], sz[1])
		out := h.view()
		assertFrameShape(t, out, sz[0], sz[1])
		mustContain(t, out, "终端窗口太小")
	}
}

func TestRenderPreviewButtonWrapping(t *testing.T) {
	// At 100 cols the four Files preview buttons wrap onto multiple rows; all
	// rows are still hit-testable and stay inside the preview pane.
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("main.go")
	f := BuildFrame(h.m)
	btns := f.HitsOfKind(HitButton)
	ys := map[int]bool{}
	for _, b := range btns {
		ys[b.Rect.Y] = true
		if b.Rect.X+b.Rect.W > f.Preview.X+f.Preview.W {
			t.Errorf("button %q overflows preview: %s vs %s", b.ID, formatRect(b.Rect), formatRect(f.Preview))
		}
	}
	if len(btns) != 4 {
		t.Fatalf("buttons = %+v", btns)
	}
	if len(ys) > 4 {
		t.Errorf("buttons used %d rows: %v", len(ys), ys)
	}
	// packButtons handles an over-wide single button without panicking.
	rows := packButtons([]buttonSpec{{"x", "非常长的按钮名称", "Ctrl+Enter", false}}, 5)
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Errorf("packButtons = %+v", rows)
	}
	if shortKey("Enter") != "⏎" || shortKey("Ctrl+Enter") != "⌃⏎" || shortKey("e") != "e" {
		t.Error("shortKey mapping changed")
	}
}

func TestRenderCrumbsCollapseOnLongPaths(t *testing.T) {
	h := newHarness(t)
	deep := h.home
	for i := 0; i < 6; i++ {
		deep = filepath.Join(deep, fmt.Sprintf("directory-number-%d", i))
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	h.goView(ViewFiles)
	h.m.dir = deep
	h.m.reloadFiles(false)
	h.m.SetSize(80, 24)
	out := h.view()
	assertFrameShape(t, out, 80, 24)
	f := BuildFrame(h.m)
	crumbs := f.HitsOfKind(HitCrumb)
	if len(crumbs) == 0 {
		t.Fatal("expected collapsed crumbs to remain clickable")
	}
	if last := crumbs[len(crumbs)-1]; last.Item != deep {
		t.Errorf("last crumb = %q, want current dir %q", last.Item, deep)
	}
	_ = out
}

func TestRenderPutsWINTagOnMntPaths(t *testing.T) {
	// The path bar maps /mnt/<drive> to a Windows path with an amber WIN tag
	// without touching the filesystem or spawning wslpath.
	h := newHarness(t)
	h.goView(ViewFiles)
	renderBar := func(w int) (*Frame, string) {
		g := computeGeometry(w, 28, ViewFiles, false)
		cv := newCanvas(w, 28)
		f := &Frame{W: w, H: 28, View: ViewFiles}
		pathbarRow(cv, h.m, w, g, f)
		f.Grid, f.Styles = cv.cells, cv.styles
		return f, f.RowText(g.PathbarY)
	}
	h.m.dir = "/mnt/c/Users/nick"
	h.m.dirWin = `C:\Users\nick`
	f, row := renderBar(100)
	mustContain(t, row, "WIN")
	mustContain(t, row, `C:\Users\nick`)
	if w := lipgloss.Width(row); w > 100 {
		t.Errorf("pathbar width = %d", w)
	}
	// Non-/mnt paths show the UNC path without the WIN tag.
	h.m.dir = h.home
	h.m.dirWin = `\\wsl.localhost\Ubuntu-24.04` + strings.ReplaceAll(h.home, "/", `\`)
	_, row = renderBar(100)
	mustContain(t, row, "wsl.localhost")
	if strings.Contains(row, "WIN") {
		t.Errorf("non-/mnt path should not show WIN tag: %q", row)
	}
	// The pathbar records one clickable hit per visible crumb.
	h.m.dir = "/mnt/c/Users/nick"
	h.m.dirWin = `C:\Users\nick`
	f, _ = renderBar(100)
	crumbs := f.HitsOfKind(HitCrumb)
	if len(crumbs) == 0 || crumbs[len(crumbs)-1].Item != "/mnt/c/Users/nick" {
		t.Errorf("crumbs = %+v", crumbs)
	}
}
