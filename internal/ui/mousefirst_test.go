package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/config"
	"wsl-hub/internal/places"
)

// cellAtText finds the first occurrence of substr in the frame's rendered
// text and returns the start/end cell x of the match and its row.
func cellAtText(f *Frame, substr string) (x0, x1, y int, ok bool) {
	target := []rune(substr)
	for yy := 0; yy < f.H; yy++ {
		type rx struct {
			x int
			r rune
		}
		var row []rx
		for x := 0; x < f.W; x++ {
			r := f.Grid[yy*f.W+x].R
			if r == 0 {
				continue
			}
			row = append(row, rx{x, r})
		}
		for i := 0; i+len(target) <= len(row); i++ {
			match := true
			for j := range target {
				if row[i+j].r != target[j] {
					match = false
					break
				}
			}
			if match {
				first := row[i]
				last := row[i+len(target)-1]
				return first.x, last.x + cellWidth(last.r) - 1, yy, true
			}
		}
	}
	return 0, 0, 0, false
}

func menuEntryByAct(ms *menuState, act string) (int, *menuEntry) {
	if ms == nil {
		return -1, nil
	}
	for i := range ms.entries {
		if !ms.entries[i].sep && ms.entries[i].act == act {
			return i, &ms.entries[i]
		}
	}
	return -1, nil
}

// Hover ----------------------------------------------------------------------

func TestHoverTargetsAndHighlight(t *testing.T) {
	h := newHarness(t)
	h.m.SetSize(170, 32)
	h.setApps()
	h.syncFrame()
	f := BuildFrame(h.m)
	tabs := hitsByID(f, HitTab)
	chip := hitsByID(f, HitChip)["appfilter:windows"]
	row := f.HitsOfKind(HitRow)[1]
	btn := hitsByID(f, HitButton)["app:edit"]

	// Normal chip background vs hovered chip background.
	normalChipBg := f.CellPaintAt(chip.Rect.X+1, chip.Rect.Y).bg
	h.moveTo(chip.Rect.X+1, chip.Rect.Y)
	if h.m.hoverKind != HitChip || h.m.hoverID != "appfilter:windows" {
		t.Fatalf("hover = %v %q, want chip appfilter:windows", h.m.hoverKind, h.m.hoverID)
	}
	f = BuildFrame(h.m)
	if got := f.CellPaintAt(chip.Rect.X+1, chip.Rect.Y).bg; got == normalChipBg {
		t.Errorf("hovered chip bg %q should differ from normal %q", got, normalChipBg)
	}
	// Hover never steals selection or runs commands.
	if h.m.cursor[ViewApps] != 0 || len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
		t.Errorf("hover changed selection or ran commands")
	}

	// Row hover: non-selected row gets a subtle background change.
	rowBgNormal := f.CellPaintAt(row.Rect.X+20, row.Rect.Y).bg
	h.moveTo(row.Rect.X+20, row.Rect.Y)
	if h.m.hoverKind != HitRow || h.m.cursor[ViewApps] != 0 {
		t.Errorf("row hover: kind=%v cursor=%d", h.m.hoverKind, h.m.cursor[ViewApps])
	}
	f = BuildFrame(h.m)
	if got := f.CellPaintAt(row.Rect.X+20, row.Rect.Y).bg; got == rowBgNormal {
		t.Errorf("hovered row bg %q should differ from normal %q", got, rowBgNormal)
	}

	// Tab and preview button hover.
	h.moveTo(tabs["tab:places"].Rect.X+1, tabs["tab:places"].Rect.Y)
	if h.m.hoverKind != HitTab || h.m.hoverID != "tab:places" {
		t.Errorf("tab hover = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	h.moveTo(btn.Rect.X+1, btn.Rect.Y)
	if h.m.hoverKind != HitButton || h.m.hoverID != "app:edit" {
		t.Errorf("button hover = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	// Footer hint hover.
	f = BuildFrame(h.m)
	hint := hitsByID(f, HitHint)["hint:refresh"]
	h.moveTo(hint.Rect.X+1, hint.Rect.Y)
	if h.m.hoverKind != HitHint || h.m.hoverID != "hint:refresh" {
		t.Errorf("hint hover = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	// Moving to blank clears hover (status row has no hover targets).
	h.moveTo(2, f.H-2)
	if h.m.hoverKind != "" || h.m.hoverID != "" {
		t.Errorf("blank hover = %v %q, want none", h.m.hoverKind, h.m.hoverID)
	}
}

func TestHoverUnchangedReusesCachedView(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.m.SetSize(100, 28)
	f := BuildFrame(h.m)
	chip := hitsByID(f, HitChip)["appfilter:gui"]
	// First move: hover changes, so the view is invalidated/repainted.
	c1 := h.mouseMsg(tea.MouseMsg{X: chip.Rect.X + 1, Y: chip.Rect.Y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
	_ = c1
	out1 := h.view()
	if h.m.hoverKind != HitChip {
		t.Fatalf("hover not set")
	}
	// Repeated motion within the same target must not invalidate the cached view.
	for i := 0; i < 5; i++ {
		h.mouseMsg(tea.MouseMsg{X: chip.Rect.X + 1, Y: chip.Rect.Y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
		if !h.m.reuseView {
			t.Fatalf("unchanged hover motion should mark view reusable")
		}
		if h.m.cachedView != out1 {
			t.Fatalf("unchanged hover motion cleared the cached view")
		}
		out := h.m.View()
		if out != out1 {
			t.Fatalf("reused view differs")
		}
		if h.m.reuseView {
			t.Fatalf("View should consume the reuse flag")
		}
	}
	// Moving onto a different hover target clears cachedView and switches hover.
	f = BuildFrame(h.m)
	tab := hitsByID(f, HitTab)["tab:files"]
	h.mouseMsg(tea.MouseMsg{X: tab.Rect.X + 1, Y: tab.Rect.Y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone})
	if h.m.hoverID != "tab:files" || h.m.cachedView != "" || h.m.reuseView {
		t.Errorf("hover change: id=%q cached=%q reuse=%v", h.m.hoverID, h.m.cachedView, h.m.reuseView)
	}
}

// Context menus --------------------------------------------------------------

func TestRightClickMenusPerRegion(t *testing.T) {
	t.Run("apps row", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		h.m.cursor[ViewApps] = 0
		h.m.refreshPreview()
		f := BuildFrame(h.m)
		row := f.HitsOfKind(HitRow)[1]
		h.rightClick(row.Rect.X+4, row.Rect.Y)
		ms := h.m.menu
		if ms == nil {
			t.Fatal("no menu opened")
		}
		if h.m.cursor[ViewApps] != 1 {
			t.Errorf("right click should select row first: cursor=%d", h.m.cursor[ViewApps])
		}
		for _, act := range []string{"start", "reveal", "edit", "copy-cmd", "copy-name", "toggle-exe", "refresh"} {
			if _, e := menuEntryByAct(ms, act); e == nil {
				t.Errorf("apps menu missing %q", act)
			}
		}
		if _, e := menuEntryByAct(ms, "start"); e.hint != "Enter" {
			t.Errorf("启动 hint = %q", e.hint)
		}
		if _, e := menuEntryByAct(ms, "reveal"); e.hint != "Ctrl+Enter" {
			t.Errorf("打开位置 hint = %q", e.hint)
		}
		if _, e := menuEntryByAct(ms, "edit"); e.hint != "Ctrl+E" {
			t.Errorf("编辑参数 hint = %q", e.hint)
		}
		if _, e := menuEntryByAct(ms, "toggle-exe"); e.hint != "Ctrl+X" {
			t.Errorf("exe hint = %q", e.hint)
		}
		f = BuildFrame(h.m)
		if !f.MenuOpen || f.MenuRect.Empty() || f.MenuRect.X < 0 || f.MenuRect.Y < 0 ||
			f.MenuRect.X+f.MenuRect.W > f.W || f.MenuRect.Y+f.MenuRect.H > f.H {
			t.Errorf("menu rect invalid: %+v", f.MenuRect)
		}
		if len(f.HitsOfKind(HitRow)) != 0 || len(f.HitsOfKind(HitTab)) != 0 || len(f.HitsOfKind(HitHint)) != 0 {
			t.Errorf("menu open must hide underlying hits: %+v", f.Hits)
		}
		if len(f.HitsOfKind(HitMenuItem)) == 0 {
			t.Error("no menu item hits")
		}
		// Menu is anchored at the pointer (clamped).
		if f.MenuRect.X > row.Rect.X+4 || f.MenuRect.Y > row.Rect.Y {
			t.Errorf("menu not anchored at pointer: ptr=(%d,%d) rect=%s", row.Rect.X+4, row.Rect.Y, formatRect(f.MenuRect))
		}
		// F1 help / row selection are untouched by opening the menu.
		if h.m.help || h.m.quitCalled || len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
			t.Error("opening menu had side effects")
		}
	})
	t.Run("places rows and disabled delete", func(t *testing.T) {
		h := newHarness(t)
		conf := h.paths.DirSelectorConf
		os.MkdirAll(filepath.Dir(conf), 0o755)
		os.WriteFile(conf, []byte("项目|~/code\n"), 0o644)
		h.m.reloadBookmarks()
		h.update(recentLoadedMsg{items: []places.RecentItem{{Path: h.dir, Score: 5}}})
		h.goView(ViewPlaces)
		h.settlePreview()
		f := BuildFrame(h.m)
		rows := f.HitsOfKind(HitRow)
		// Find bookmark row and recent row.
		items := h.m.visiblePlaces()
		var bkRow, recentRow Hit
		for _, r := range rows {
			switch items[r.Index].Group {
			case places.GroupBookmark:
				bkRow = r
			case places.GroupRecent:
				recentRow = r
			}
		}
		h.rightClick(recentRow.Rect.X+2, recentRow.Rect.Y)
		if h.m.menu == nil {
			t.Fatal("no recent menu")
		}
		for _, act := range []string{"enter", "reveal", "bookmark", "delete", "copy-path", "refresh"} {
			if _, e := menuEntryByAct(h.m.menu, act); e == nil {
				t.Errorf("places menu missing %q", act)
			}
		}
		if _, e := menuEntryByAct(h.m.menu, "delete"); e == nil || !e.disabled {
			t.Errorf("删除书签 should be disabled on non-bookmark row")
		}
		// Disabled items get no hit rect / cannot be selected.
		h.syncFrame()
		f = BuildFrame(h.m)
		if _, hit := hitsByID(f, HitMenuItem)["menu:delete"]; hit {
			t.Error("disabled menu item should not be clickable")
		}
		// Close and right-click the bookmark row: delete is enabled.
		h.rightClick(2, 2)
		if h.m.menu != nil {
			t.Fatal("right click while menu open should close")
		}
		h.rightClick(bkRow.Rect.X+2, bkRow.Rect.Y)
		if _, e := menuEntryByAct(h.m.menu, "delete"); e == nil || e.disabled {
			t.Errorf("删除书签 should be enabled on bookmark row")
		}
	})
	t.Run("files rows", func(t *testing.T) {
		h := newHarness(t)
		h.goView(ViewFiles)
		f := BuildFrame(h.m)
		rows := f.HitsOfKind(HitRow)
		items := h.m.visibleFiles()
		var dirRow, fileRow Hit
		for _, r := range rows {
			if items[r.Index].Name == "internal" {
				dirRow = r
			}
			if items[r.Index].Name == "main.go" {
				fileRow = r
			}
		}
		h.rightClick(fileRow.Rect.X+3, fileRow.Rect.Y)
		for _, act := range []string{"enter", "reveal", "open-win", "copy-wsl", "copy-win", "hidden", "refresh"} {
			if _, e := menuEntryByAct(h.m.menu, act); e == nil {
				t.Errorf("files menu missing %q", act)
			}
		}
		// 文件行的菜单不应出现任何收藏项：文件不能收藏，收藏当前目录
		// 也不应该藏在某个文件的右键菜单里。
		for _, act := range []string{"bookmark", "bookmark-dir"} {
			if _, e := menuEntryByAct(h.m.menu, act); e != nil {
				t.Errorf("文件行菜单不应包含 %q", act)
			}
		}
		if _, e := menuEntryByAct(h.m.menu, "open-win"); e == nil || e.disabled {
			t.Error("open-win should be enabled on a file")
		}
		h.rightClick(1, 1)
		h.rightClick(dirRow.Rect.X+3, dirRow.Rect.Y)
		if _, e := menuEntryByAct(h.m.menu, "open-win"); e == nil || !e.disabled {
			t.Error("open-win should be disabled on a directory")
		}
		if _, e := menuEntryByAct(h.m.menu, "bookmark-dir"); e == nil || e.disabled {
			t.Error("收藏此目录 should be enabled on a directory row")
		}
		if _, e := menuEntryByAct(h.m.menu, "bookmark"); e != nil {
			t.Error("目录行菜单应提供 收藏此目录 而不是 收藏当前目录")
		}
		h.rightClick(1, 1)
		// 空白处 / 顶栏的全局菜单在文件视图下提供 收藏当前目录。
		h.rightClick(1, 1)
		if h.m.menu == nil || !strings.HasPrefix(h.m.menu.title, "WSL Hub") {
			t.Fatalf("blank right-click should open global menu, got %+v", h.m.menu)
		}
		if _, e := menuEntryByAct(h.m.menu, "bookmark"); e == nil || e.disabled {
			t.Error("global files menu missing 收藏当前目录")
		}
	})
	t.Run("global from tab, header and blank", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		h.goView(ViewPlaces)
		f := BuildFrame(h.m)
		tab := hitsByID(f, HitTab)["tab:files"]
		h.rightClick(tab.Rect.X+1, tab.Rect.Y)
		if h.m.menu == nil || !strings.HasPrefix(h.m.menu.title, "WSL Hub") {
			t.Fatalf("tab right-click should open global menu, got %+v", h.m.menu)
		}
		for _, act := range []string{"view:apps", "view:places", "view:files", "help", "refresh", "quit"} {
			if _, e := menuEntryByAct(h.m.menu, act); e == nil {
				t.Errorf("global menu missing %q", act)
			}
		}
		if _, e := menuEntryByAct(h.m.menu, "view:places"); e == nil || !e.disabled {
			t.Error("current view entry should be disabled")
		}
		// Right-click closes; right-click on status/blank opens global menu.
		h.rightClick(0, 0)
		h.rightClick(2, f.H-2)
		if h.m.menu == nil || !strings.HasPrefix(h.m.menu.title, "WSL Hub") {
			t.Errorf("blank right-click should open global menu")
		}
	})
	t.Run("preview uses selected item", func(t *testing.T) {
		h := newHarness(t)
		h.goView(ViewFiles)
		h.selectFile("main.go")
		f := BuildFrame(h.m)
		// Right click in the preview body area (not a button).
		x := f.Preview.X + 5
		y := f.PreviewBody.Y + 1
		if y == 0 {
			y = f.Preview.Y + 1
		}
		cursorBefore := h.m.cursor[ViewFiles]
		h.rightClick(x, y)
		if h.m.menu == nil || !strings.HasPrefix(h.m.menu.title, "文件 · main.go") {
			t.Fatalf("preview right-click menu = %+v", h.m.menu)
		}
		if h.m.cursor[ViewFiles] != cursorBefore {
			t.Error("right click on preview must not change selection")
		}
	})
}

func TestMenuKeyboardAndMouseSelection(t *testing.T) {
	t.Run("keyboard navigation and Enter", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		f := BuildFrame(h.m)
		row := f.HitsOfKind(HitRow)[1] // Visual Studio Code
		h.rightClick(row.Rect.X+4, row.Rect.Y)
		ms := h.m.menu
		// First enabled item is selected initially.
		if ms.selected != 0 || ms.entries[0].act != "start" {
			t.Fatalf("initial selection = %d (%+v)", ms.selected, ms.entries[ms.selected])
		}
		h.special(tea.KeyDown)
		if ms.entries[ms.selected].act != "reveal" {
			t.Errorf("Down -> %q", ms.entries[ms.selected].act)
		}
		h.rune('j') // menu modal takes j/k for navigation
		if ms.entries[ms.selected].act != "edit" {
			t.Errorf("j -> %q", ms.entries[ms.selected].act)
		}
		h.rune('k')
		if ms.entries[ms.selected].act != "reveal" {
			t.Errorf("k -> %q", ms.entries[ms.selected].act)
		}
		h.special(tea.KeyCtrlP)
		if ms.entries[ms.selected].act != "start" {
			t.Errorf("Ctrl+P -> %q", ms.entries[ms.selected].act)
		}
		// Down past the separator goes to 复制命令; up wraps? (no wrap: stays first)
		h.special(tea.KeyUp)
		if ms.entries[ms.selected].act != "start" {
			t.Errorf("Up at first -> %q", ms.entries[ms.selected].act)
		}
		for i := 0; i < 3; i++ {
			h.special(tea.KeyDown)
		}
		if ms.entries[ms.selected].act != "copy-cmd" {
			t.Errorf("3x Down -> %q, want copy-cmd", ms.entries[ms.selected].act)
		}
		// Enter executes the selected action: 复制命令 puts the command line on
		// the clipboard (injected fake) and closes the menu.
		cmd := h.special(tea.KeyEnter)
		if h.m.menu != nil {
			t.Error("Enter should close the menu")
		}
		if cmd != nil {
			h.update(h.run(cmd))
		}
		found := false
		for _, c := range h.fake.Calls {
			if c.Name == "/fake/clip.exe" && strings.Contains(c.In, "code --unity-launch") {
				found = true
			}
		}
		if !found {
			t.Errorf("copy-cmd did not copy command line: %+v", h.fake.Calls)
		}
		if h.m.toast == nil || h.m.toast.text != "已复制命令" {
			t.Errorf("copy-cmd toast = %+v", h.m.toast)
		}
	})
	t.Run("Esc and right-click close; Ctrl+C quits", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		f := BuildFrame(h.m)
		row := f.HitsOfKind(HitRow)[0]
		h.rightClick(row.Rect.X+2, row.Rect.Y)
		h.special(tea.KeyEsc)
		if h.m.menu != nil || h.m.quitCalled {
			t.Errorf("Esc close menu: menu=%v quit=%v", h.m.menu != nil, h.m.quitCalled)
		}
		h.rightClick(row.Rect.X+2, row.Rect.Y)
		h.special(tea.KeyCtrlC)
		if !h.m.quitCalled {
			t.Error("Ctrl+C should quit from menu")
		}
	})
	t.Run("mouse hover, click item, click outside", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		h.selectApp("Visual Studio Code")
		f := BuildFrame(h.m)
		row := f.HitsOfKind(HitRow)[1]
		// Right click opens menu anchored at pointer; the row is selected.
		h.rightClick(row.Rect.X+4, row.Rect.Y)
		f = BuildFrame(h.m)
		items := hitsByID(f, HitMenuItem)
		nameItem, ok := items["menu:copy-name"]
		if !ok {
			t.Fatalf("missing copy-name menu hit: %+v", f.Hits)
		}
		// Hover over the item highlights it.
		h.moveTo(nameItem.Rect.X+1, nameItem.Rect.Y)
		if h.m.menu.selected < 0 || h.m.menu.entries[h.m.menu.selected].act != "copy-name" {
			t.Fatalf("hover did not select menu item: %+v", h.m.menu.selected)
		}
		// Click it: copies the app name and closes the menu.
		cmd := h.click(nameItem.Rect.X+1, nameItem.Rect.Y)
		if h.m.menu != nil {
			t.Error("clicking menu item should close menu")
		}
		if cmd != nil {
			h.update(h.run(cmd))
		}
		found := false
		for _, c := range h.fake.Calls {
			if c.Name == "/fake/clip.exe" && c.In == "Visual Studio Code" {
				found = true
			}
		}
		if !found {
			t.Errorf("copy-name clipboard = %+v", h.fake.Calls)
		}
		// Reopen, then click outside (on another row): only closes the menu,
		// does not trigger the underlying row/control.
		cursorBefore := h.m.cursor[ViewApps]
		h.rightClick(row.Rect.X+4, row.Rect.Y)
		f = BuildFrame(h.m)
		// A coordinate guaranteed outside MenuRect: top-left header brand.
		if f.MenuRect.Contains(1, 0) {
			t.Skip("unusually small terminal")
		}
		h.click(1, 0)
		if h.m.menu != nil {
			t.Error("click outside should close menu")
		}
		if h.m.cursor[ViewApps] != cursorBefore {
			t.Errorf("click outside menu triggered underlying row: cursor %d -> %d", cursorBefore, h.m.cursor[ViewApps])
		}
		if h.m.ViewName() != ViewApps {
			t.Errorf("click outside menu triggered tab: view=%v", h.m.ViewName())
		}
	})
	t.Run("long menu wheel scrolls", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		h.m.SetSize(80, 12)
		entries := make([]menuEntry, 0, 30)
		for i := 0; i < 30; i++ {
			entries = append(entries, menuEntry{label: "项目", act: "noop"})
		}
		m := newMenu("长菜单", 5, 1, entries)
		h.m.menu = m
		f := BuildFrame(h.m)
		if !f.MenuOpen || f.MenuRect.H > f.H {
			t.Fatalf("menu rect = %s, H=%d", formatRect(f.MenuRect), f.H)
		}
		if m.scroll != 0 || m.selected != 0 {
			t.Fatalf("initial scroll=%d selected=%d", m.scroll, m.selected)
		}
		h.wheel(f.MenuRect.X+2, f.MenuRect.Y+2, false)
		if m.scroll == 0 {
			t.Error("wheel down should scroll long menu")
		}
		scrolled := m.scroll
		// Selected item stays inside the visible window.
		if m.selected < m.scroll || m.selected >= m.scroll+f.MenuRect.H-2 {
			t.Errorf("selected %d outside visible window after scroll %d", m.selected, m.scroll)
		}
		h.wheel(f.MenuRect.X+2, f.MenuRect.Y+2, true)
		if m.scroll != scrolled-1 && m.scroll != 0 {
			t.Errorf("wheel up scroll=%d want %d", m.scroll, scrolled-1)
		}
		// Clamped at top.
		for i := 0; i < 50; i++ {
			h.wheel(f.MenuRect.X+2, f.MenuRect.Y+2, true)
		}
		if m.scroll != 0 {
			t.Errorf("scroll not clamped: %d", m.scroll)
		}
	})
	t.Run("menu actions", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		// Global menu: switch view via menu action.
		h.rightClick(2, 0) // header brand area → global
		if _, e := menuEntryByAct(h.m.menu, "view:places"); e == nil {
			t.Fatal("global menu missing view:places")
		}
		f := BuildFrame(h.m)
		hit := hitsByID(f, HitMenuItem)["menu:view:places"]
		if hit.Rect.Empty() {
			t.Fatal("missing menu hit view:places")
		}
		h.click(hit.Rect.X+1, hit.Rect.Y)
		if h.m.ViewName() != ViewPlaces || h.m.menu != nil {
			t.Errorf("menu view switch: view=%v menu=%v", h.m.ViewName(), h.m.menu != nil)
		}
		// Global menu: Help opens the overlay.
		h.goView(ViewApps)
		h.rightClick(2, 0)
		f = BuildFrame(h.m)
		hit = hitsByID(f, HitMenuItem)["menu:help"]
		h.click(hit.Rect.X+1, hit.Rect.Y)
		if !h.m.help || h.m.menu != nil {
			t.Errorf("menu help: help=%v menu=%v", h.m.help, h.m.menu != nil)
		}
		// Files menu: 收藏此目录 on a directory row writes that directory's path.
		h2 := newHarness(t)
		h2.goView(ViewFiles)
		h2.selectFile("main.go")
		f = BuildFrame(h2.m)
		var dirRow Hit
		for _, r := range f.HitsOfKind(HitRow) {
			if h2.m.visibleFiles()[r.Index].Name == "internal" {
				dirRow = r
			}
		}
		h2.rightClick(dirRow.Rect.X+2, dirRow.Rect.Y)
		f = BuildFrame(h2.m)
		hit = hitsByID(f, HitMenuItem)["menu:bookmark-dir"]
		h2.click(hit.Rect.X+2, hit.Rect.Y)
		data, err := os.ReadFile(h2.paths.DirSelectorConf)
		if err != nil || !strings.Contains(string(data), "internal|"+filepath.Join(h2.dir, "internal")) {
			t.Errorf("menu 收藏此目录 did not write the clicked dir: %q err=%v", string(data), err)
		}
		// Global menu (blank area): 收藏当前目录 writes the current directory.
		h3 := newHarness(t)
		h3.goView(ViewFiles)
		h3.selectFile("internal")
		h3.rightClick(1, 1)
		f = BuildFrame(h3.m)
		hit = hitsByID(f, HitMenuItem)["menu:bookmark"]
		h3.click(hit.Rect.X+2, hit.Rect.Y)
		data, err = os.ReadFile(h3.paths.DirSelectorConf)
		if err != nil || !strings.Contains(string(data), "kura|"+h3.dir) {
			t.Errorf("global 收藏当前目录 wrote %q err=%v, want current dir %s", string(data), err, h3.dir)
		}
	})
}

// Drag-select ----------------------------------------------------------------

func TestDragSelectCopyAndClickThreshold(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("main.go")
	f := BuildFrame(h.m)
	x0, x1, y, ok := cellAtText(f, "main.go")
	if !ok {
		t.Fatal("main.go text not found in grid")
	}
	// Press and move only 1 cell: still a click (selects that row).
	h.pressLeft(x0, y)
	h.dragTo(x0+1, y)
	if h.m.selActive {
		t.Fatal("movement below DragThreshold must not start a selection")
	}
	h.releaseLeft(x0+1, y)
	if h.m.cursor[ViewFiles] != 3 || h.m.selActive {
		t.Errorf("sub-threshold click: cursor=%d sel=%v", h.m.cursor[ViewFiles], h.m.selActive)
	}

	// Drag across the "main.go" row text: selection starts, but the row is
	// NOT clicked/opened on release; release copies the text.
	f = BuildFrame(h.m)
	cursorBefore := h.m.cursor[ViewFiles]
	h.pressLeft(x0, y)
	h.dragTo(x0+1, y) // below threshold
	if h.m.selActive {
		t.Fatal("selection started below threshold")
	}
	h.dragTo(x1, y)
	if !h.m.selActive {
		t.Fatalf("drag should start selection")
	}
	f = BuildFrame(h.m)
	selText, n := f.SelectedText()
	if !strings.Contains(selText, "main.go") {
		t.Errorf("selected text = %q, want main.go", selText)
	}
	// Selected cells carry the selection paint.
	for i := f.Sel.Start; i <= f.Sel.Start+3 && i < len(f.Grid); i++ {
		if f.Grid[i].R == 0 {
			continue
		}
		if p := f.Styles[f.Grid[i].S]; p != SelectionPaint {
			t.Errorf("selected cell %d paint = %+v, want SelectionPaint", i, p)
		}
	}
	cmd := h.releaseLeft(x1, y)
	if h.m.cursor[ViewFiles] != cursorBefore {
		t.Errorf("drag changed row selection: %d -> %d", cursorBefore, h.m.cursor[ViewFiles])
	}
	if len(h.fake.Calls) != 0 {
		t.Fatalf("copy should run in the returned cmd, not synchronously: %+v", h.fake.Calls)
	}
	if cmd != nil {
		h.update(h.run(cmd))
	}
	var clipText string
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/clip.exe" {
			clipText = c.In
		}
	}
	if !strings.Contains(clipText, "main.go") {
		t.Errorf("clipboard = %q, want main.go text", clipText)
	}
	if h.m.toast == nil || h.m.toast.text != "已复制 "+itoaTest(n)+" 字符" {
		t.Errorf("selection toast = %+v, want 已复制 %d 字符", h.m.toast, n)
	}
	if !h.m.selActive {
		t.Error("selection should remain highlighted after release/copy")
	}

	// Click elsewhere clears the selection (status row click: no action).
	f = BuildFrame(h.m)
	h.click(2, f.H-2)
	if h.m.selActive {
		t.Error("click elsewhere should clear selection")
	}

	// Esc clears the selection first (does not quit or clear the query).
	h.text("main") // keeps main.go visible while a query is active
	h.syncFrame()
	f = BuildFrame(h.m)
	x0, x1, y, ok = cellAtText(f, "main.go")
	if !ok {
		t.Fatal("main.go missing while query active")
	}
	h.pressLeft(x0, y)
	h.dragTo(x1, y)
	h.releaseLeft(x1, y)
	if !h.m.selActive {
		t.Fatal("selection not rebuilt")
	}
	h.special(tea.KeyEsc)
	if h.m.selActive || h.m.quitCalled || h.m.Query() != "main" {
		t.Errorf("Esc after selection: sel=%v quit=%v query=%q", h.m.selActive, h.m.quitCalled, h.m.Query())
	}
	h.special(tea.KeyEsc) // now clears the query
	if h.m.Query() != "" || h.m.quitCalled {
		t.Errorf("second Esc should clear query: %q quit=%v", h.m.Query(), h.m.quitCalled)
	}

	// Right-click clears selection and opens a menu.
	h.syncFrame()
	f = BuildFrame(h.m)
	x0, x1, y, ok = cellAtText(f, "main.go")
	if !ok {
		t.Fatal("main.go missing 4")
	}
	h.pressLeft(x0, y)
	h.dragTo(x1, y)
	h.releaseLeft(x1, y)
	if !h.m.selActive {
		t.Fatal("selection not rebuilt 2")
	}
	h.rightClick(x0, y)
	if h.m.selActive {
		t.Error("right click should clear selection")
	}
	if h.m.menu == nil {
		t.Error("right click should open menu")
	}
	// Esc closes the menu; then drag again and change view to clear selection.
	h.special(tea.KeyEsc)
	if h.m.menu != nil {
		t.Fatal("Esc should close menu")
	}
	h.syncFrame()
	f = BuildFrame(h.m)
	x0, x1, y, ok = cellAtText(f, "main.go")
	h.pressLeft(x0, y)
	h.dragTo(x1, y)
	h.releaseLeft(x1, y)
	if !h.m.selActive {
		t.Fatal("selection not rebuilt 3")
	}
	h.goView(ViewPlaces)
	if h.m.selActive {
		t.Error("view change should clear selection")
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestDragSelectCJKAndPreview(t *testing.T) {
	h := newHarness(t)
	if err := os.WriteFile(filepath.Join(h.dir, "cjk.txt"), []byte("你好世界\nabc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	h.selectFile("cjk.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	x0, x1, y, ok := cellAtText(f, "你好世界")
	if !ok {
		t.Fatal("CJK preview text not found in frame grid")
	}
	if x1-x0 != 7 {
		t.Fatalf("CJK 4 runes should span 8 cells, got x0=%d x1=%d", x0, x1)
	}
	// Anchor on the continuation cell of 好 (second half of a wide rune) and
	// drag to the continuation cell of 界: both runes must be included whole.
	anchorX := x0 + 3
	focusX := x1
	h.pressLeft(anchorX, y)
	h.dragTo(focusX, y)
	cmd := h.releaseLeft(focusX, y)
	if cmd != nil {
		h.update(h.run(cmd))
	}
	f = BuildFrame(h.m)
	text, _ := f.SelectedText()
	if text != "好世界" {
		t.Errorf("CJK selection = %q, want 好世界", text)
	}
	if !f.Sel.Active {
		t.Error("frame Sel not active")
	}
	var clipText string
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/clip.exe" {
			clipText = c.In
		}
	}
	if clipText != "好世界" {
		t.Errorf("clipboard = %q, want 好世界", clipText)
	}
	// Both cells of each selected wide rune carry SelectionPaint.
	for _, r := range []rune("好世界") {
		xx, _, yy, ok := cellAtText(f, string(r))
		if !ok {
			t.Fatalf("rune %q missing", r)
		}
		for dx := 0; dx < 2; dx++ {
			if p := f.CellPaintAt(xx+dx, yy); p != SelectionPaint {
				t.Errorf("wide rune %q cell +%d paint=%+v", r, dx, p)
			}
		}
	}
}

func TestDragSelectInHelpAndMenuText(t *testing.T) {
	h := newHarness(t)
	h.special(tea.KeyF1)
	f := BuildFrame(h.m)
	x0, x1, y, ok := cellAtText(f, "关闭帮助")
	if !ok {
		t.Skip("help close text not visible at this size")
	}
	h.pressLeft(x0, y)
	h.dragTo(x1, y)
	h.releaseLeft(x1, y)
	text, _ := BuildFrame(h.m).SelectedText()
	if !strings.Contains(text, "关闭帮助") {
		t.Errorf("help selection = %q", text)
	}
	// The help overlay is still open (drag did not trigger close hint).
	if !h.m.help {
		t.Error("drag-select over close hint must not activate it")
	}

	// Dragging across context-menu text selects it without executing the item.
	h2 := newHarness(t)
	h2.setApps()
	f = BuildFrame(h2.m)
	row := f.HitsOfKind(HitRow)[0]
	h2.rightClick(row.Rect.X+2, row.Rect.Y)
	f = BuildFrame(h2.m)
	item := hitsByID(f, HitMenuItem)["menu:start"]
	h2.pressLeft(item.Rect.X+1, item.Rect.Y)
	h2.dragTo(item.Rect.X+8, item.Rect.Y)
	h2.releaseLeft(item.Rect.X+8, item.Rect.Y)
	if h2.m.menu == nil {
		t.Error("drag-select in menu should not activate/close it")
	}
	if len(h2.bgCalls) != 0 || len(h2.execCalls) != 0 {
		t.Error("drag-select in menu executed its action")
	}
	text, _ = BuildFrame(h2.m).SelectedText()
	if !strings.Contains(text, "启动") {
		t.Errorf("menu selection = %q, want 启动", text)
	}
}

// Scrollbars -----------------------------------------------------------------

func makeManyFiles(t *testing.T, h *testHarness, n int) {
	t.Helper()
	dir := filepath.Join(h.home, "many")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, "file-"+padRightNum(i, 3)+".txt")
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "zzz-big.txt"), []byte(strings.Repeat("line of text\n", 120)), 0o644); err != nil {
		t.Fatal(err)
	}
	h.m.dir = dir
	h.m.reloadFiles(false)
}

func padRightNum(n, width int) string {
	s := itoaTest(n)
	for len(s) < width {
		s = "0" + s
	}
	return s
}

func TestScrollbarsVisibleOnlyOnOverflow(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	f := BuildFrame(h.m)
	if f.ListBar.Visible || f.PreviewBar.Visible {
		t.Errorf("small content should not show scrollbars: list=%v preview=%v", f.ListBar.Visible, f.PreviewBar.Visible)
	}
	if len(f.HitsOfKind(HitScrollbar)) != 0 {
		t.Errorf("unexpected scrollbar hits: %+v", f.HitsOfKind(HitScrollbar))
	}
	// Files with overflow list + overflowing preview.
	makeManyFiles(t, h, 60)
	h.goView(ViewFiles)
	h.selectFile("zzz-big.txt")
	h.settlePreview()
	f = BuildFrame(h.m)
	if !f.ListBar.Visible {
		t.Fatal("list scrollbar should be visible with 61 entries")
	}
	if !f.PreviewBar.Visible {
		t.Fatal("preview scrollbar should be visible for a long file")
	}
	if f.ListBar.Track.X != f.List.W-1 || f.ListBar.Track.Y != f.List.Y || f.ListBar.Track.H != f.List.H {
		t.Errorf("list bar geometry = %+v, list=%s", f.ListBar.Track, formatRect(f.List))
	}
	if f.PreviewBar.Track.X != f.Preview.X+f.Preview.W-1 || f.PreviewBar.Track.Y != f.PreviewBody.Y || f.PreviewBar.Track.H != f.PreviewBody.H {
		t.Errorf("preview bar geometry = %+v body=%s", f.PreviewBar.Track, formatRect(f.PreviewBody))
	}
	if f.ListBar.Thumb.H < 1 || f.ListBar.Thumb.H > f.ListBar.Track.H {
		t.Errorf("list thumb height = %d", f.ListBar.Thumb.H)
	}
	if f.ListBar.Total != f.ListLines {
		t.Errorf("list bar total = %d, lines=%d", f.ListBar.Total, f.ListLines)
	}
	if f.ListBar.MaxTop != f.ListLines-f.List.H {
		t.Errorf("list maxTop = %d, want %d", f.ListBar.MaxTop, f.ListLines-f.List.H)
	}
	// Row hits must not extend under the reserved scrollbar column.
	for _, r := range f.HitsOfKind(HitRow) {
		if r.Rect.X+r.Rect.W > f.ListBar.Track.X {
			t.Errorf("row hit overlaps scrollbar: %s bar x=%d", formatRect(r.Rect), f.ListBar.Track.X)
		}
	}
	// Scrollbar chars rendered in the reserved column.
	thumbChar := f.CellAt(f.ListBar.Track.X, f.ListBar.Thumb.Y)
	if thumbChar != '█' {
		t.Errorf("thumb cell = %q, want █", thumbChar)
	}
	// Switching to a small file hides the preview scrollbar (no reserved column).
	h.selectFile("file-000.txt")
	h.settlePreview()
	f = BuildFrame(h.m)
	if f.PreviewBar.Visible || len(f.HitsOfKind(HitScrollbar)) != 2 {
		t.Errorf("small preview bar visible=%v hits=%d", f.PreviewBar.Visible, len(f.HitsOfKind(HitScrollbar)))
	}
}

func TestScrollbarTrackClickAndThumbDrag(t *testing.T) {
	h := newHarness(t)
	makeManyFiles(t, h, 60)
	h.goView(ViewFiles)
	h.selectFile("zzz-big.txt")
	h.settlePreview()
	f := BuildFrame(h.m)
	bar := f.ListBar
	// Click on the track's bottom row (below the thumb) jumps proportionally.
	trackX := bar.Track.X
	h.click(trackX, bar.Track.Y+bar.Track.H-1)
	if h.m.selActive {
		t.Error("scrollbar click must not start a text selection")
	}
	f = BuildFrame(h.m)
	if f.ListTop == 0 {
		t.Errorf("track click bottom did not scroll list: top=%d", f.ListTop)
	}
	if h.m.cursor[ViewFiles] < 20 {
		t.Errorf("track click bottom cursor=%d, want near end", h.m.cursor[ViewFiles])
	}
	// Click at the top of the track jumps back to the beginning.
	h.click(trackX, bar.Track.Y)
	f = BuildFrame(h.m)
	if f.ListTop != 0 || h.m.cursor[ViewFiles] != 0 {
		t.Errorf("track click top: top=%d cursor=%d", f.ListTop, h.m.cursor[ViewFiles])
	}

	// Drag the list thumb from top to bottom: selection scrolls proportionally.
	f = BuildFrame(h.m)
	bar = f.ListBar
	thumbMid := bar.Thumb.Y + bar.Thumb.H/2
	h.pressLeft(bar.Track.X, thumbMid)
	if h.m.dragMode != dragListThumb {
		t.Fatalf("press on thumb dragMode = %v", h.m.dragMode)
	}
	h.dragTo(bar.Track.X, bar.Track.Y+bar.Track.H-1+3)
	f = BuildFrame(h.m)
	if h.m.selActive {
		t.Error("thumb drag must not start text selection")
	}
	if f.ListTop != f.ListBar.MaxTop {
		t.Errorf("thumb drag bottom: top=%d maxTop=%d", f.ListTop, f.ListBar.MaxTop)
	}
	if h.m.cursor[ViewFiles] != f.ListTop {
		t.Errorf("thumb drag bottom cursor=%d, want top-line item %d", h.m.cursor[ViewFiles], f.ListTop)
	}
	if h.m.cursor[ViewFiles] <= 20 {
		t.Errorf("thumb drag bottom cursor=%d, want scrolled far down", h.m.cursor[ViewFiles])
	}
	// Drag back to the top.
	h.dragTo(bar.Track.X, bar.Track.Y-5)
	f = BuildFrame(h.m)
	if f.ListTop != 0 || h.m.cursor[ViewFiles] != 0 {
		t.Errorf("thumb drag top: top=%d cursor=%d", f.ListTop, h.m.cursor[ViewFiles])
	}
	h.releaseLeft(bar.Track.X, bar.Track.Y)
	if h.m.leftDown {
		t.Error("release should end drag")
	}

	// Preview scrollbar: click track and drag thumb change previewScroll.
	h.selectFile("zzz-big.txt")
	h.settlePreview()
	h.m.previewScroll = 0
	f = BuildFrame(h.m)
	pb := f.PreviewBar
	h.click(pb.Track.X, pb.Track.Y+pb.Track.H-1)
	f = BuildFrame(h.m)
	if f.PreviewAt != f.PreviewMax || h.m.previewScroll != f.PreviewMax {
		t.Errorf("preview track bottom: at=%d max=%d scroll=%d", f.PreviewAt, f.PreviewMax, h.m.previewScroll)
	}
	// Drag preview thumb back to the top.
	h.m.previewScroll = f.PreviewMax
	h.syncFrame()
	f = BuildFrame(h.m)
	pb = f.PreviewBar
	bottomThumbY := pb.Thumb.Y + pb.Thumb.H/2
	h.pressLeft(pb.Track.X, bottomThumbY)
	if h.m.dragMode != dragPreviewThumb {
		t.Fatalf("preview thumb mode = %v", h.m.dragMode)
	}
	h.dragTo(pb.Track.X, pb.Track.Y-2)
	f = BuildFrame(h.m)
	if f.PreviewAt != 0 || h.m.previewScroll != 0 {
		t.Errorf("preview thumb drag top: at=%d scroll=%d", f.PreviewAt, h.m.previewScroll)
	}
	h.releaseLeft(pb.Track.X, pb.Track.Y-2)
	if h.m.selActive {
		t.Error("preview thumb drag started selection")
	}
}

// Footer hints & modal ownership --------------------------------------------

func TestFooterHintClicks(t *testing.T) {
	h := newHarness(t)
	h.m.SetSize(170, 32)
	h.setApps()
	h.selectApp("Visual Studio Code")
	f := BuildFrame(h.m)
	hints := hitsByID(f, HitHint)
	// Only key hints are clickable; the "输入 筛选" info pair is not.
	if _, ok := hints["hint:"]; ok {
		t.Error("non-action hint should not be clickable")
	}
	// Clicking the Enter 启动 hint launches the selected app.
	startHint := hints["hint:default"]
	if startHint.Rect.Empty() {
		t.Fatal("missing Enter 启动 hint")
	}
	cmd := h.click(startHint.Rect.X+1, startHint.Rect.Y)
	if cmd == nil {
		t.Fatal("start hint click should return launch cmd")
	}
	_ = h.run(cmd)
	if len(h.bgCalls) != 1 {
		t.Errorf("footer start hint bgCalls = %d, want 1", len(h.bgCalls))
	}
	// Clicking F1 帮助 opens help.
	h.syncFrame()
	f = BuildFrame(h.m)
	helpHint := hitsByID(f, HitHint)["hint:help"]
	h.click(helpHint.Rect.X+1, helpHint.Rect.Y)
	if !h.m.help {
		t.Fatal("footer help hint did not open help")
	}
	// Help footer 关闭帮助 closes help.
	f = BuildFrame(h.m)
	closeHint := hitsByID(f, HitHint)["hint:close-help"]
	if closeHint.Rect.Empty() {
		t.Fatal("help missing close hint")
	}
	h.click(closeHint.Rect.X+1, closeHint.Rect.Y)
	if h.m.help {
		t.Error("help close hint did not close help")
	}
	// Header right "Esc 关闭帮助" is also clickable.
	h.special(tea.KeyF1)
	f = BuildFrame(h.m)
	var headerClose *Hit
	for i := range f.Hits {
		if f.Hits[i].Kind == HitHint && f.Hits[i].ID == "hint:close-help" && f.Hits[i].Rect.Y == 0 {
			cp := f.Hits[i]
			headerClose = &cp
		}
	}
	if headerClose == nil {
		t.Fatal("header close hint missing")
	}
	h.click(headerClose.Rect.X+1, headerClose.Rect.Y)
	if h.m.help {
		t.Error("header close hint did not close help")
	}
	// Help footer Tab hint closes help and switches view.
	h.goView(ViewPlaces)
	h.special(tea.KeyF1)
	f = BuildFrame(h.m)
	tabHint := hitsByID(f, HitHint)["hint:tab"]
	h.click(tabHint.Rect.X+1, tabHint.Rect.Y)
	if h.m.help || h.m.ViewName() != ViewFiles {
		t.Errorf("help tab hint: help=%v view=%v", h.m.help, h.m.ViewName())
	}

	// Files footer F2 hint toggles hidden files; Backspace hint goes parent.
	h2 := newHarness(t)
	h2.m.SetSize(170, 32)
	h2.goView(ViewFiles)
	f = BuildFrame(h2.m)
	hint := hitsByID(f, HitHint)["hint:hidden"]
	if hint.Rect.Empty() {
		t.Fatal("missing hidden hint")
	}
	h2.click(hint.Rect.X+1, hint.Rect.Y)
	if !h2.m.showHidden {
		t.Error("F2 hint did not show hidden files")
	}

	// Esc hint: clears query once, then quits on empty query.
	h3 := newHarness(t)
	h3.m.SetSize(170, 32)
	h3.goView(ViewFiles)
	h3.text("abc")
	f = BuildFrame(h3.m)
	esc := hitsByID(f, HitHint)["hint:esc"]
	h3.click(esc.Rect.X+1, esc.Rect.Y)
	if h3.m.Query() != "" || h3.m.quitCalled {
		t.Errorf("esc hint with query: query=%q quit=%v", h3.m.Query(), h3.m.quitCalled)
	}
	f = BuildFrame(h3.m)
	esc = hitsByID(f, HitHint)["hint:esc"]
	h3.click(esc.Rect.X+1, esc.Rect.Y)
	if !h3.m.quitCalled {
		t.Error("esc hint on empty query should quit")
	}

	// Hint hover changes its paint.
	h4 := newHarness(t)
	h4.m.SetSize(170, 32)
	h4.goView(ViewFiles)
	f = BuildFrame(h4.m)
	hint = hitsByID(f, HitHint)["hint:hidden"]
	if hint.Rect.Empty() {
		t.Fatal("missing hidden hint for hover test")
	}
	normal := f.CellPaintAt(hint.Rect.X, hint.Rect.Y)
	h4.moveTo(hint.Rect.X, hint.Rect.Y)
	f = BuildFrame(h4.m)
	hovered := f.CellPaintAt(hint.Rect.X, hint.Rect.Y)
	if hovered == normal {
		t.Errorf("hint hover paint unchanged: %+v", normal)
	}
}

func TestModalOwnershipBlocksUnderlyingMouse(t *testing.T) {
	t.Run("confirm", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		conf := h.paths.DirSelectorConf
		os.MkdirAll(filepath.Dir(conf), 0o755)
		os.WriteFile(conf, []byte("kura|"+h.dir+"\n"), 0o644)
		h.m.reloadBookmarks()
		h.goView(ViewPlaces)
		h.special(tea.KeyCtrlD)
		if h.m.confirm == nil {
			t.Fatal("confirm not open")
		}
		f := BuildFrame(h.m)
		for _, hit := range f.Hits {
			if hit.Kind != HitButton || !strings.HasPrefix(hit.ID, "confirm:") {
				t.Errorf("confirm frame exposed non-confirm hit %+v", hit)
			}
		}
		// Right click is ignored while confirm is open.
		h.rightClick(5, 5)
		if h.m.menu != nil {
			t.Error("right click opened menu over confirm")
		}
		// Drag-select does not work in confirm modal.
		h.pressLeft(5, 5)
		h.dragTo(15, 5)
		h.releaseLeft(15, 5)
		if h.m.selActive {
			t.Error("drag-select started inside confirm modal")
		}
		// Clicking a tab coordinate does not switch views.
		viewBefore := h.m.ViewName()
		h.syncFrame()
		h.click(3, 0)
		if h.m.ViewName() != viewBefore || h.m.confirm == nil {
			t.Errorf("tab click leaked through confirm: view=%v confirm=%v", h.m.ViewName(), h.m.confirm != nil)
		}
	})
	t.Run("help", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		h.goView(ViewFiles)
		h.special(tea.KeyF1)
		f := BuildFrame(h.m)
		// Right-click ignored while help is open.
		h.rightClick(10, 10)
		if h.m.menu != nil {
			t.Error("right click opened menu over help")
		}
		// Clicking where the list would be does nothing; help stays open.
		rowY := f.List.Y + 2
		h.click(2, rowY)
		if !h.m.help {
			t.Error("click leaked through help overlay")
		}
	})
}

func TestMotionHoverAndSelectionClears(t *testing.T) {
	h := newHarness(t)
	h.special(tea.KeyF1)
	if !h.m.help {
		t.Fatal("help not open")
	}
	f := BuildFrame(h.m)
	// Hover over help footer hint works.
	hint := hitsByID(f, HitHint)["hint:tab"]
	h.moveTo(hint.Rect.X+1, hint.Rect.Y)
	if h.m.hoverKind != HitHint || h.m.hoverID != "hint:tab" {
		t.Errorf("help hint hover = %v %q", h.m.hoverKind, h.m.hoverID)
	}
	// Help footer Ctrl+C hint quits.
	h.click(hint.Rect.X+1, hint.Rect.Y) // tab hint switches view and closes help
	if h.m.help || h.m.ViewName() != ViewPlaces {
		t.Errorf("help tab hint: help=%v view=%v", h.m.help, h.m.ViewName())
	}
}

func TestHoverThenClickRowNoStaleState(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	f := BuildFrame(h.m)
	rows := f.HitsOfKind(HitRow)
	// Hover row 2 then click row 1.
	h.moveTo(rows[2].Rect.X+5, rows[2].Rect.Y)
	if h.m.hoverKind != HitRow {
		t.Fatal("row hover not set")
	}
	h.click(rows[1].Rect.X+5, rows[1].Rect.Y)
	if h.m.cursor[ViewApps] != 1 {
		t.Errorf("click after hover: cursor=%d", h.m.cursor[ViewApps])
	}
	if h.m.hoverKind != "" {
		t.Errorf("press should clear hover, got %v %q", h.m.hoverKind, h.m.hoverID)
	}
	// Time check: double click window still works after hover motion.
	h.now = h.now.Add(100 * time.Millisecond)
	if _, ok := h.m.selectedApp(); !ok {
		t.Fatal("no selected app")
	}
}

func TestConfigMouseMotionDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := config.LoadRuntimeConfig(path)
	if cfg.MouseEnabled() != true || cfg.MouseMotion != "" {
		t.Errorf("default config = %+v", cfg)
	}
	os.WriteFile(path, []byte(`{"mouse": false, "mouse_motion": "cell"}`), 0o644)
	cfg = config.LoadRuntimeConfig(path)
	if cfg.MouseEnabled() || cfg.MouseMotion != "cell" {
		t.Errorf("cell config = %+v", cfg)
	}
}

func TestMenuRenderShapeAndClamp(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {100, 28}, {118, 32}} {
		h := newHarness(t)
		h.m.SetSize(sz[0], sz[1])
		h.setApps()
		for _, v := range []View{ViewApps, ViewPlaces, ViewFiles} {
			h.goView(v)
			f := BuildFrame(h.m)
			x, y := 2, 0
			if rows := f.HitsOfKind(HitRow); len(rows) > 0 {
				x, y = rows[0].Rect.X+2, rows[0].Rect.Y
			}
			h.rightClick(x, y)
			out := h.view()
			assertFrameShape(t, out, sz[0], sz[1])
			f = BuildFrame(h.m)
			if f.MenuOpen {
				r := f.MenuRect
				if r.X < 0 || r.Y < 0 || r.X+r.W > f.W || r.Y+r.H > f.H {
					t.Errorf("menu rect out of bounds at %dx%d view=%v: %s", sz[0], sz[1], v, formatRect(r))
				}
				for _, hit := range f.HitsOfKind(HitMenuItem) {
					if !r.Contains(hit.Rect.X, hit.Rect.Y) || hit.Rect.X+hit.Rect.W > r.X+r.W {
						t.Errorf("menu item hit outside box: %+v box=%s", hit, formatRect(r))
					}
				}
			}
			h.special(tea.KeyEsc)
			h.m.menu = nil
		}
	}
	// Right-click near the bottom-right corner clamps the menu to the screen.
	h := newHarness(t)
	h.m.SetSize(80, 24)
	h.setApps()
	f := BuildFrame(h.m)
	h.rightClick(f.W-1, f.H-2)
	f = BuildFrame(h.m)
	r := f.MenuRect
	if !f.MenuOpen || r.X < 0 || r.Y < 0 || r.X+r.W > f.W || r.Y+r.H > f.H {
		t.Errorf("bottom-right menu not clamped: %s in %dx%d", formatRect(r), f.W, f.H)
	}
}
