package ui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/places"
)

// menuEntry is one line of a context menu. sep rows are separators; disabled
// rows are drawn greyed and cannot be selected or activated.
type menuEntry struct {
	label    string
	hint     string
	act      string
	disabled bool
	sep      bool
}

func (ms *menuState) titleHasPrefix(prefix string) bool {
	return len(ms.title) >= len(prefix) && ms.title[:len(prefix)] == prefix
}

// menuState is the one open right-click context menu.
type menuState struct {
	title    string
	anchorX  int
	anchorY  int
	entries  []menuEntry
	selected int // index into entries; -1 when none
	scroll   int // first visible entry index
}

func newMenu(title string, ax, ay int, entries []menuEntry) *menuState {
	m := &menuState{title: title, anchorX: ax, anchorY: ay, entries: entries, selected: -1, scroll: 0}
	m.selected = m.firstEnabled()
	return m
}

func (ms *menuState) firstEnabled() int {
	for i, e := range ms.entries {
		if !e.sep && !e.disabled {
			return i
		}
	}
	return -1
}

func (ms *menuState) selectable(i int) bool {
	return i >= 0 && i < len(ms.entries) && !ms.entries[i].sep && !ms.entries[i].disabled
}

// move selects the next/previous enabled entry, skipping separators/disabled.
func (ms *menuState) move(dir int) bool {
	if len(ms.entries) == 0 {
		return false
	}
	i := ms.selected
	if i < 0 {
		i = ms.firstEnabled()
	} else {
		for step := 0; step < len(ms.entries); step++ {
			i += dir
			if i < 0 || i >= len(ms.entries) {
				return false
			}
			if ms.selectable(i) {
				break
			}
		}
	}
	if !ms.selectable(i) || i == ms.selected {
		return false
	}
	ms.selected = i
	ms.ensureVisible(menuMaxEntries(ms, 0))
	return true
}

// ensureVisible adjusts the scroll window so selected is visible.
func (ms *menuState) ensureVisible(maxEntries int) {
	if maxEntries <= 0 || len(ms.entries) <= maxEntries {
		ms.scroll = 0
		return
	}
	if ms.scroll > len(ms.entries)-maxEntries {
		ms.scroll = len(ms.entries) - maxEntries
	}
	if ms.scroll < 0 {
		ms.scroll = 0
	}
	if ms.selected >= 0 {
		if ms.selected < ms.scroll {
			ms.scroll = ms.selected
		}
		if ms.selected >= ms.scroll+maxEntries {
			ms.scroll = ms.selected - maxEntries + 1
		}
	}
}

func menuMaxEntries(ms *menuState, screenH int) int {
	if screenH > 0 {
		return maxInt(1, screenH-2)
	}
	// Called before a frame exists (menu.move): fall back to a generous cap;
	// the render pass clamps the window to the real terminal height.
	return len(ms.entries)
}

func (m *Model) selectedMenuEntry() (int, *menuEntry) {
	if m.menu == nil {
		return -1, nil
	}
	if !m.menu.selectable(m.menu.selected) {
		return -1, nil
	}
	return m.menu.selected, &m.menu.entries[m.menu.selected]
}

// handleMenuKey handles keys while a context menu is open. Printable keys are
// ignored except j/k (menu navigation); no global shortcuts fire.
func (m *Model) handleMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ms := m.menu
	if ms == nil {
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.menu = nil
		return m, nil
	case tea.KeyUp, tea.KeyCtrlP:
		ms.move(-1)
		return m, nil
	case tea.KeyDown, tea.KeyCtrlN:
		ms.move(1)
		return m, nil
	case tea.KeyPgUp:
		ms.move(-5)
		return m, nil
	case tea.KeyPgDown:
		ms.move(5)
		return m, nil
	case tea.KeyHome:
		if i := ms.firstEnabled(); i >= 0 {
			ms.selected = i
		}
		return m, nil
	case tea.KeyEnd:
		for i := len(ms.entries) - 1; i >= 0; i-- {
			if ms.selectable(i) {
				ms.selected = i
				break
			}
		}
		return m, nil
	case tea.KeyEnter:
		idx, e := m.selectedMenuEntry()
		if e == nil {
			return m, nil
		}
		_ = idx
		act := e.act
		m.menu = nil
		return m, m.runMenuAction(act)
	case tea.KeyRunes:
		if len(msg.Runes) == 1 {
			switch msg.Runes[0] {
			case 'j':
				ms.move(1)
			case 'k':
				ms.move(-1)
			}
		}
		return m, nil
	}
	return m, nil
}

// runMenuAction executes a context-menu action id (menu is already closed).
func (m *Model) runMenuAction(act string) tea.Cmd {
	switch act {
	case "start":
		return m.launchSelected()
	case "reveal":
		return m.globalExplorer()
	case "edit":
		return m.editExtra()
	case "copy-cmd":
		a, ok := m.selectedApp()
		if !ok {
			return nil
		}
		return m.copyTextCmd(a.CommandLine(), "已复制命令")
	case "copy-name":
		a, ok := m.selectedApp()
		if !ok {
			return nil
		}
		return m.copyTextCmd(a.Name, "已复制名称")
	case "toggle-exe":
		return m.toggleShowWinExe()
	case "refresh":
		return m.refresh()
	case "quit":
		return m.quit()
	case "view:apps":
		return m.setView(ViewApps)
	case "view:places":
		return m.setView(ViewPlaces)
	case "view:files":
		return m.setView(ViewFiles)
	case "help":
		m.openHelp()
		return nil
	case "enter":
		return m.defaultAction()
	case "bookmark":
		return m.bookmarkCurrent()
	case "bookmark-dir":
		return m.bookmarkTarget()
	case "delete":
		return m.requestDeleteBookmark()
	case "copy-path":
		return m.copyPath(false)
	case "open-win":
		return m.openWithWindows()
	case "copy-wsl":
		return m.copyPath(false)
	case "copy-win":
		return m.copyPath(true)
	case "hidden":
		return m.toggleHidden()
	}
	return nil
}

// copyTextCmd copies arbitrary text with a custom success toast. Clipboard
// I/O runs in a tea.Cmd via the injected win client/runner.
func (m *Model) copyTextCmd(text, okToast string) tea.Cmd {
	if text == "" {
		return m.setToast("没有可复制的内容", ToastInfo)
	}
	client := m.opts.Win
	return func() tea.Msg {
		if err := client.CopyToClipboard(context.Background(), text); err != nil {
			return clipboardDoneMsg{err: err, okToast: okToast}
		}
		return clipboardDoneMsg{okToast: okToast}
	}
}

// copySelectionCmd copies the current drag selection and toasts "已复制 N 字符".
func (m *Model) copySelectionCmd(f *Frame) tea.Cmd {
	if f == nil || !f.Sel.Active {
		return nil
	}
	text, n := f.SelectedText()
	if text == "" || n == 0 {
		return nil
	}
	return m.copyTextCmd(text, fmt.Sprintf("已复制 %d 字符", n))
}

// Context-menu builders ------------------------------------------------------

func sepEntry() menuEntry { return menuEntry{sep: true} }

func (m *Model) itemContextMenu(ax, ay int) *menuState {
	switch m.view {
	case ViewApps:
		if a, ok := m.selectedApp(); ok {
			toggle := "显示 Windows PATH exe"
			if m.showWinExe {
				toggle = "隐藏 Windows PATH exe"
			}
			return newMenu("启动台 · "+a.Name, ax, ay, []menuEntry{
				{label: "启动", hint: "Enter", act: "start"},
				{label: "打开位置", hint: "Ctrl+Enter", act: "reveal"},
				{label: "编辑额外参数", hint: "Ctrl+E", act: "edit"},
				sepEntry(),
				{label: "复制命令", act: "copy-cmd"},
				{label: "复制名称", act: "copy-name"},
				sepEntry(),
				{label: toggle, hint: "Ctrl+X", act: "toggle-exe"},
				{label: "刷新", hint: "Ctrl+R", act: "refresh"},
			})
		}
	case ViewPlaces:
		if p, ok := m.selectedPlace(); ok {
			return newMenu("目录 · "+p.Name, ax, ay, []menuEntry{
				{label: "进入", hint: "Enter", act: "enter"},
				{label: "资源管理器打开", hint: "Ctrl+Enter", act: "reveal"},
				{label: "收藏", hint: "Ctrl+B", act: "bookmark"},
				{label: "删除书签", hint: "Ctrl+D", act: "delete", disabled: p.Group != places.GroupBookmark},
				sepEntry(),
				{label: "复制路径", hint: "Ctrl+Shift+Y", act: "copy-path"},
				sepEntry(),
				{label: "刷新", hint: "Ctrl+R", act: "refresh"},
			})
		}
	case ViewFiles:
		if e, ok := m.selectedEntry(); ok {
			hiddenLabel := "显示隐藏文件"
			if m.showHidden {
				hiddenLabel = "隐藏隐藏文件"
			}
			entries := []menuEntry{
				{label: "打开/进入", hint: "Enter", act: "enter"},
				{label: "资源管理器打开", hint: "Ctrl+Enter", act: "reveal"},
				{label: "Windows 默认程序打开", hint: "Ctrl+W", act: "open-win", disabled: e.IsDir || e.IsParent},
				sepEntry(),
				{label: "复制 WSL 路径", hint: "Ctrl+Shift+Y", act: "copy-wsl"},
				{label: "复制 Windows 路径", hint: "Ctrl+Y", act: "copy-win"},
			}
			// 收藏只对目录行有意义：收藏的就是右击的那个目录，而不是
			// 当前目录。当前目录的收藏在空白处 / 页签 / 顶栏的全局菜单里。
			if e.IsDir && !e.IsParent {
				entries = append(entries, menuEntry{label: "收藏此目录", hint: "Ctrl+B", act: "bookmark-dir"})
			}
			entries = append(entries,
				menuEntry{label: hiddenLabel, hint: "F2", act: "hidden"},
				sepEntry(),
				menuEntry{label: "刷新", hint: "Ctrl+R", act: "refresh"},
			)
			return newMenu("文件 · "+e.DisplayName(), ax, ay, entries)
		}
	}
	return m.globalContextMenu(ax, ay)
}

func (m *Model) globalContextMenu(ax, ay int) *menuState {
	entries := []menuEntry{
		{label: "启动台", act: "view:apps", disabled: m.view == ViewApps},
		{label: "目录", act: "view:places", disabled: m.view == ViewPlaces},
		{label: "文件", act: "view:files", disabled: m.view == ViewFiles},
		sepEntry(),
	}
	if m.view == ViewFiles {
		entries = append(entries,
			menuEntry{label: "收藏当前目录", hint: "Ctrl+B", act: "bookmark"},
			sepEntry(),
		)
	}
	entries = append(entries,
		menuEntry{label: "帮助", hint: "F1", act: "help"},
		menuEntry{label: "刷新", hint: "Ctrl+R", act: "refresh"},
		menuEntry{label: "退出", hint: "Ctrl+C", act: "quit"},
	)
	return newMenu("WSL Hub", ax, ay, entries)
}

// renderMenuOverlay draws the open context menu over the already-painted
// frame, clamps it to the terminal bounds and records menu-item hit regions.
// While a menu is open it owns all hits (underlying controls are inert).
func renderMenuOverlay(cv *canvas, m *Model, f *Frame) {
	ms := m.menu
	if ms == nil || len(ms.entries) == 0 {
		return
	}
	W, H := f.W, f.H
	maxEntries := maxInt(1, H-2)
	total := len(ms.entries)
	if maxEntries > total {
		maxEntries = total
	}
	ms.ensureVisible(maxEntries)

	labelCap := maxInt(4, W-8)
	maxLabelW, maxHintW := 0, 0
	for _, e := range ms.entries {
		if e.sep {
			continue
		}
		if w := swidth(truncatePlain(e.label, labelCap)); w > maxLabelW {
			maxLabelW = w
		}
		if w := swidth(truncatePlain(e.hint, maxInt(0, W/3))); w > maxHintW {
			maxHintW = w
		}
	}
	contentW := 1 + maxLabelW + 1
	if maxHintW > 0 {
		contentW = 1 + maxLabelW + 2 + maxHintW + 1
	}
	boxW := contentW + 2
	title := truncatePlain(ms.title, maxInt(1, W-6))
	tw := swidth(title)
	if minW := tw + 5; boxW < minW {
		boxW = minW
	}
	if boxW > W {
		boxW = W
	}
	if boxW < 6 {
		boxW = 6
	}
	boxH := maxEntries + 2
	if boxH > H {
		boxH = H
	}
	x := clampInt(ms.anchorX, 0, maxInt(0, W-boxW))
	y := clampInt(ms.anchorY, 0, maxInt(0, H-boxH))
	f.MenuOpen = true
	f.MenuRect = Rect{X: x, Y: y, W: boxW, H: boxH}
	// The menu modal owns the pointer: no underlying hits/scrollbars.
	f.Hits = nil
	f.ListBar = Scrollbar{}
	f.PreviewBar = Scrollbar{}

	boxBg := st(Colors.Text, Colors.Elev)
	border := st(Colors.Cyan, Colors.Elev)
	titleP := stBold(Colors.Cyan, Colors.Elev)
	labelP := st(Colors.Text, Colors.Elev)
	hintP := st(Colors.Dim, Colors.Elev)
	disP := st(Colors.Dim, Colors.Elev)
	selP := stBold(Colors.Bg, Colors.Cyan)

	for yy := y; yy < y+boxH; yy++ {
		cv.fillSpaces(x, x+boxW, yy, boxBg)
	}
	// Top border with title.
	cv.writeText(x, y, "╭", border)
	cv.writeText(x+1, y, "─", border)
	cv.writeText(x+2, y, " ", border)
	cv.writeText(x+3, y, title, titleP)
	tx := x + 3 + tw
	if tx < x+boxW-1 {
		cv.writeText(tx, y, " ", border)
		tx++
	}
	for ; tx < x+boxW-1; tx++ {
		cv.writeText(tx, y, "─", border)
	}
	cv.writeText(x+boxW-1, y, "╮", border)
	// Bottom border.
	cv.writeText(x, y+boxH-1, "╰", border)
	for xx := x + 1; xx < x+boxW-1; xx++ {
		cv.writeText(xx, y+boxH-1, "─", border)
	}
	cv.writeText(x+boxW-1, y+boxH-1, "╯", border)

	visStart := ms.scroll
	visEnd := ms.scroll + maxEntries
	if visEnd > total {
		visEnd = total
	}
	row := 1
	for ei := visStart; ei < visEnd && row < boxH-1; ei++ {
		e := ms.entries[ei]
		yy := y + row
		cv.writeText(x, yy, "│", border)
		cv.writeText(x+boxW-1, yy, "│", border)
		if e.sep {
			for xx := x + 1; xx < x+boxW-1; xx++ {
				ch := "─"
				if xx == x+1 {
					ch = "├"
				} else if xx == x+boxW-2 {
					ch = "┤"
				}
				cv.writeText(xx, yy, ch, border)
			}
			row++
			continue
		}
		selected := ei == ms.selected && !e.disabled
		if selected {
			cv.fillSpaces(x+1, x+boxW-1, yy, selP)
		}
		lp, hp := labelP, hintP
		if e.disabled {
			lp, hp = disP, disP
		}
		if selected {
			lp, hp = selP, selP
		}
		label := truncatePlain(e.label, maxLabelW)
		cv.writeText(x+1, yy, " ", lp)
		cv.writeText(x+2, yy, padRight(label, maxLabelW), lp)
		if maxHintW > 0 {
			hint := truncatePlain(e.hint, maxHintW)
			hx := x + 4 + maxLabelW
			if hx < x+boxW-1 {
				cv.writeText(hx, yy, padRight(hint, maxHintW), hp)
			}
		}
		cv.writeText(x+boxW-2, yy, " ", lp)
		if !e.disabled {
			f.Hits = append(f.Hits, Hit{
				Kind:   HitMenuItem,
				ID:     "menu:" + e.act,
				Item:   e.act,
				Action: e.act,
				Index:  ei,
				Rect:   Rect{X: x + 1, Y: yy, W: boxW - 2, H: 1},
			})
		}
		row++
	}
}
