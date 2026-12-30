package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/files"
	"wsl-hub/internal/format"
	"wsl-hub/internal/places"
	"wsl-hub/internal/win"
)

// View implements tea.Model. It renders the current state and stores the
// frame (with hit rectangles and the plain cell grid) for the next mouse
// event. Motion events that only repeat the current hover target reuse the
// cached frame string instead of repainting.
func (m *Model) View() string {
	if m.reuseView && m.cachedView != "" {
		m.reuseView = false
		return m.cachedView
	}
	s, f := renderScreen(m, m.width, m.height, m.now())
	m.frame = f
	m.cachedView = s
	return s
}

// BuildFrame renders the current model state off-screen and returns its
// layout frame, including all hit rectangles and the cell grid. Tests use it
// together with MouseMsg to exercise hit testing, hover and drag-select.
func BuildFrame(m *Model) *Frame {
	_, f := renderScreen(m, m.width, m.height, m.now())
	return f
}

func renderScreen(m *Model, w, h int, now time.Time) (string, *Frame) {
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	g := computeGeometry(w, h, m.view, m.help)
	cv := newCanvas(w, h)
	f := &Frame{
		W:           w,
		H:           h,
		View:        m.view,
		Help:        m.help,
		Modal:       m.confirm != nil,
		Tiny:        g.Tiny,
		ShowPreview: g.ShowPreview,
	}
	if g.Tiny {
		renderTiny(cv, m, w, h)
		f.Grid, f.Styles = cv.cells, cv.styles
		return cv.render(), f
	}
	f.List = Rect{X: 0, Y: g.MainY, W: g.ListW, H: g.MainH}
	if g.ShowPreview {
		f.Preview = Rect{X: g.PreviewX, Y: g.MainY, W: g.PreviewW, H: g.MainH}
	}
	headerRow(cv, m, w, f, now)
	if m.help {
		helpRows(cv, m, g, f, now)
		footerRow(cv, m, g, f)
	} else {
		if g.PathbarY >= 0 {
			pathbarRow(cv, m, w, g, f)
		}
		filterRow(cv, m, w, g, f, now)
		mainRows(cv, m, g, f, now)
		statusRow(cv, m, w, g, f, now)
		footerRow(cv, m, g, f)
	}

	if m.confirm != nil {
		// The confirm modal owns the screen: only its own buttons stay
		// clickable; underlying tabs/hints/scrollbars are inert.
		kept := f.Hits[:0]
		for _, hit := range f.Hits {
			if hit.Kind == HitButton && strings.HasPrefix(hit.ID, "confirm:") {
				kept = append(kept, hit)
			}
		}
		f.Hits = kept
		f.ListBar = Scrollbar{}
		f.PreviewBar = Scrollbar{}
	} else if m.menu != nil && !m.help {
		renderMenuOverlay(cv, m, f)
	}

	// Drag-selection highlight is painted on the cell grid (covers list,
	// preview, header, help and menu text alike).
	if m.selActive {
		sel := makeSelRange(w, h, m.selAnchor, m.selFocus)
		cv.applySelection(sel)
		f.Sel = sel
	}
	f.Grid, f.Styles = cv.cells, cv.styles
	return cv.render(), f
}

func renderTiny(cv *canvas, m *Model, w, h int) {
	lines := []string{
		"◆ wsl-hub",
		"终端窗口太小",
		fmt.Sprintf("当前 %d×%d · 至少 60×16", w, h),
		"Ctrl+C 退出 · F1 帮助",
	}
	bg := st(Colors.Text, Colors.Bg)
	for y := 0; y < h; y++ {
		lb := newRow(cv, y, w)
		if y < len(lines) {
			lb.add(lines[y], bg)
		}
		lb.fill(bg)
	}
}

// Header ---------------------------------------------------------------------

type tabSpec struct {
	id     string
	label  string
	active bool
}

func headerRow(cv *canvas, m *Model, w int, f *Frame, now time.Time) {
	lb := newRow(cv, 0, w)
	bg := st(Colors.Text, Colors.Surface)
	lb.add(" ◆ ", st(Colors.Cyan, Colors.Surface))
	lb.add("wsl-hub", stBold(Colors.Text, Colors.Surface))
	lb.add("  ", bg)
	tabs := []tabSpec{
		{"tab:apps", "1 启动台", !m.help && m.view == ViewApps},
		{"tab:places", "2 目录", !m.help && m.view == ViewPlaces},
		{"tab:files", "3 文件", !m.help && m.view == ViewFiles},
		{"tab:help", "? 帮助", m.help},
	}
	for _, tb := range tabs {
		label := " " + tb.label + " "
		style := tabStyle(tb.active, m.hovered(HitTab, tb.id))
		x := lb.width()
		lb.add(label, style)
		used := lb.width() - x
		if used > 0 {
			f.Hits = append(f.Hits, Hit{Kind: HitTab, ID: tb.id, Rect: Rect{X: x, Y: 0, W: used, H: 1}})
		}
		lb.add(" ", bg)
	}
	right := m.opts.Distro
	rightClickable := false
	if m.help {
		right = "Esc 关闭帮助"
		rightClickable = true
	}
	rw := swidth(right)
	if rw > 0 && lb.width()+rw+2 <= w {
		lb.padTo(w-rw-1, bg)
		x := lb.width()
		style := st(Colors.Dim, Colors.Surface)
		if rightClickable {
			if m.hovered(HitHint, "hint:close-help") {
				style = stBold(Colors.Cyan, Colors.Surface)
			}
			f.Hits = append(f.Hits, Hit{Kind: HitHint, ID: "hint:close-help", Action: "close-help", Rect: Rect{X: x, Y: 0, W: rw, H: 1}})
		}
		lb.add(right, style)
	}
	lb.fill(bg)
}

// Filter row -----------------------------------------------------------------

type chipSpec struct {
	id     string
	label  string
	active bool
}

func filterRow(cv *canvas, m *Model, w int, g geometry, f *Frame, now time.Time) {
	lb := newRow(cv, g.FilterY, w)
	bg := st(Colors.Text, Colors.Bg)
	lb.add(" ", bg)
	lb.add("⌕", st(Colors.Cyan, Colors.Bg))
	lb.add(" ", bg)

	var chips []chipSpec
	switch m.view {
	case ViewApps:
		chips = []chipSpec{
			{"appfilter:all", "全部", m.appFilter == AppFilterAll},
			{"appfilter:linux", "Linux", m.appFilter == AppFilterLinux},
			{"appfilter:windows", "Windows", m.appFilter == AppFilterWindows},
			{"appfilter:cli", "CLI", m.appFilter == AppFilterCLI},
			{"appfilter:gui", "GUI", m.appFilter == AppFilterGUI},
			{"appfilter:exe", "EXE", m.showWinExe},
		}
	case ViewPlaces:
		chips = []chipSpec{
			{"placefilter:all", "全部", m.placeFilter == PlaceFilterAll},
			{"placefilter:bookmarks", "书签", m.placeFilter == PlaceFilterBookmarks},
			{"placefilter:recent", "最近", m.placeFilter == PlaceFilterRecent},
			{"placefilter:drives", "盘符", m.placeFilter == PlaceFilterDrives},
		}
	}
	chipsW := 0
	for i, c := range chips {
		if i > 0 {
			chipsW += 2
		}
		chipsW += swidth(c.label)
	}
	chipsX := w - 1 - chipsW
	if chipsX < lb.width()+6 {
		chipsX = lb.width() + 6
	}
	avail := chipsX - lb.width() - 1
	if avail < 4 {
		avail = 4
	}
	query := m.Query()
	if avail > 1 {
		avail-- // leave one cell for the cyan input caret
	}
	if query == "" {
		placeholder := "输入即筛选程序…"
		if m.view == ViewPlaces {
			placeholder = "输入即跳转…"
		} else if m.view == ViewFiles {
			placeholder = "输入即筛选当前目录…"
		}
		lb.add(truncatePlain(placeholder, avail), st(Colors.Dim, Colors.Bg))
	} else {
		lb.add(truncatePlain(query, avail), st(Colors.Text, Colors.Bg))
	}
	lb.add("▏", st(Colors.Cyan, Colors.Bg))
	if m.view == ViewFiles {
		info := m.fileCountLabel()
		iw := swidth(info)
		if w-1-iw > lb.width() {
			lb.padTo(w-1-iw, bg)
			lb.add(info, st(Colors.Dim, Colors.Bg))
		}
		lb.fill(bg)
		return
	}
	if chipsX > lb.width() {
		lb.padTo(chipsX, bg)
	}
	for i, c := range chips {
		if i > 0 {
			lb.add("  ", st(Colors.Dim, Colors.Bg))
		}
		style := chipStyle(c.active, m.hovered(HitChip, c.id))
		x := lb.width()
		lb.add(c.label, style)
		used := lb.width() - x
		if used > 0 {
			f.Hits = append(f.Hits, Hit{Kind: HitChip, ID: c.id, Rect: Rect{X: x, Y: g.FilterY, W: used, H: 1}})
		}
	}
	lb.fill(bg)
}

// Path bar (Files view) ------------------------------------------------------

type crumbSpec struct {
	label string
	path  string
}

func buildCrumbs(dir, home string) []crumbSpec {
	abs := filepath.Clean(dir)
	var crumbs []crumbSpec
	start := ""
	if home != "" {
		h := filepath.Clean(home)
		if abs == h {
			return []crumbSpec{{"~", h}}
		}
		if strings.HasPrefix(abs, h+string(filepath.Separator)) {
			crumbs = append(crumbs, crumbSpec{"~", h})
			start = h
		}
	}
	if start == "" {
		crumbs = append(crumbs, crumbSpec{"/", "/"})
		start = "/"
	}
	rel := strings.TrimPrefix(abs, start)
	rel = strings.TrimPrefix(rel, string(filepath.Separator))
	if rel != "" {
		cur := start
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "" {
				continue
			}
			cur = filepath.Join(cur, part)
			crumbs = append(crumbs, crumbSpec{part, cur})
		}
	}
	return crumbs
}

func crumbsWidth(crumbs []crumbSpec) int {
	w := 0
	for i, c := range crumbs {
		if i > 0 {
			w += 3 // " / "
		}
		w += swidth(c.label)
	}
	return w
}

func pathbarRow(cv *canvas, m *Model, w int, g geometry, f *Frame) {
	lb := newRow(cv, g.PathbarY, w)
	bg := st(Colors.Text, Colors.Bg)
	lb.add(" ", bg)

	isWin := false
	if _, ok := win.MountToDrive(m.dir); ok {
		isWin = true
	}
	winHint := m.dirWin
	hintMax := w/2 - 4
	if hintMax < 0 {
		hintMax = 0
	}
	hintW := 0
	winShown := ""
	if winHint != "" && hintMax > 0 {
		if isWin {
			if hintMax > 6 {
				winShown = truncatePlain(winHint, hintMax-5)
				hintW = 5 + swidth(winShown)
			}
		} else {
			winShown = truncatePlain(winHint, hintMax)
			hintW = swidth(winShown)
		}
	}
	reserve := 0
	if hintW > 0 {
		reserve = hintW + 2
	}
	avail := w - 1 - reserve

	crumbs := buildCrumbs(m.dir, m.opts.Paths.Home)
	prefix := ""
	// Drop leading crumbs when the full breadcrumb does not fit.
	for len(crumbs) > 1 && crumbsWidth(crumbs)+swidth(prefix) > avail {
		crumbs = crumbs[1:]
		prefix = "… / "
	}
	if lb.width()+swidth(prefix) <= avail {
		lb.add(prefix, st(Colors.Dim, Colors.Bg))
	}
	for i, c := range crumbs {
		if i > 0 {
			lb.add(" / ", st(Colors.Dim, Colors.Bg))
		}
		current := i == len(crumbs)-1
		style := crumbStyle(current, m.hovered(HitCrumb, c.path))
		x := lb.width()
		lb.add(c.label, style)
		used := lb.width() - x
		if used > 0 {
			f.Hits = append(f.Hits, Hit{
				Kind:  HitCrumb,
				ID:    c.path,
				Item:  c.path,
				Index: i,
				Rect:  Rect{X: x, Y: g.PathbarY, W: used, H: 1},
			})
		}
	}
	if winShown != "" && lb.width()+1+hintW <= w {
		lb.padTo(w-hintW-1, bg)
		if isWin {
			lb.add("WIN", stBold(Colors.Amber, Colors.Bg))
			lb.add("  "+winShown, st(Colors.Amber, Colors.Bg))
		} else {
			lb.add(winShown, st(Colors.Dim, Colors.Bg))
		}
	}
	lb.fill(bg)
}

// Status row -----------------------------------------------------------------

func statusRow(cv *canvas, m *Model, w int, g geometry, f *Frame, now time.Time) {
	lb := newRow(cv, g.StatusY, w)
	bg := st(Colors.Muted, Colors.Bg)
	text := ""
	style := bg
	switch {
	case m.toast != nil && now.Before(m.toast.expires):
		icon := "✓"
		switch m.toast.kind {
		case ToastErr:
			icon = "✗"
			style = st(Colors.Red, Colors.Bg)
		case ToastInfo:
			icon = "•"
			style = st(Colors.Cyan, Colors.Bg)
		default:
			style = st(Colors.Teal, Colors.Bg)
		}
		text = icon + " " + m.toast.text
	case m.view == ViewApps:
		if m.appScanning {
			text = "◌ 正在后台扫描程序（Windows 开始菜单 / PATH）…"
			style = st(Colors.Cyan, Colors.Bg)
		} else {
			text = m.appCountLabel()
		}
	case m.view == ViewPlaces:
		text = m.placeCountLabel()
	case m.view == ViewFiles:
		if m.fileErr != nil {
			text = "错误：" + m.fileErr.Error()
			style = st(Colors.Red, Colors.Bg)
		} else {
			text = m.fileCountLabel()
		}
	}
	lb.add(" ", bg)
	lb.add(text, style)
	lb.fill(bg)
}

// Footer ---------------------------------------------------------------------

type hintPair struct {
	key   string
	label string
	act   string // action id for runHint; empty = informational only
}

func footerHints(m *Model) []hintPair {
	if m.help {
		return []hintPair{
			{"Esc/F1", "关闭帮助", "close-help"},
			{"Tab", "切换视图", "tab"},
			{"Ctrl+C", "退出", "quit"},
		}
	}
	switch m.view {
	case ViewApps:
		return []hintPair{
			{"输入", "筛选", ""},
			{"Enter", "启动", "default"},
			{"Ctrl+Enter", "资源管理器", "explorer"},
			{"Ctrl+E", "参数", "edit"},
			{"F1", "帮助", "help"},
			{"Ctrl+X", "exe", "exe"},
			{"Ctrl+R", "刷新", "refresh"},
			{"Esc", "清空/退出", "esc"},
		}
	case ViewPlaces:
		return []hintPair{
			{"输入", "筛选", ""},
			{"Enter", "进入", "default"},
			{"Ctrl+Enter", "资源管理器", "explorer"},
			{"Ctrl+B", "收藏", "bookmark"},
			{"Ctrl+D", "删除", "delete"},
			{"F1", "帮助", "help"},
			{"Ctrl+R", "刷新", "refresh"},
			{"Esc", "清空/退出", "esc"},
		}
	default:
		return []hintPair{
			{"输入", "筛选", ""},
			{"Enter", "进入/打开", "default"},
			{"Ctrl+W", "Win 打开", "openwin"},
			{"Ctrl+Y", "复制 Win", "copywin"},
			{"F1", "帮助", "help"},
			{"Ctrl+Shift+Y", "复制 WSL", "copywsl"},
			{"Backspace", "上级", "back"},
			{"Ctrl+B", "收藏", "bookmark"},
			{"F2", "隐藏", "hidden"},
			{"Esc", "清空/退出", "esc"},
		}
	}
}

func footerPush(m *Model) string {
	if m.help {
		return "输入即筛选；Esc 清空/退出；拖选复制 · 右键菜单"
	}
	switch m.view {
	case ViewApps:
		return "来源：Linux .desktop · 用户 bin · Windows 开始菜单 / exe"
	case ViewPlaces:
		return "退出后 shell 自动 cd 到当前目录"
	default:
		return "只读浏览 · 文件修改操作将在 v0.2 提供"
	}
}

func footerRow(cv *canvas, m *Model, g geometry, f *Frame) {
	lb := newRow(cv, g.FooterY, g.W)
	bg := st(Colors.Muted, Colors.Surface)
	lb.add(" ", bg)
	for _, hp := range footerHints(m) {
		key := " " + hp.key + " "
		need := swidth(key) + 1 + swidth(hp.label) + 2
		if lb.width()+need > g.W-1 {
			break
		}
		id := "hint:" + hp.act
		clickable := hp.act != "" && m.confirm == nil
		hov := clickable && m.hovered(HitHint, id)
		x := lb.width()
		if hov {
			lb.add(key, kbdHoverStyle())
		} else {
			lb.add(key, kbdStyle())
		}
		lb.add(" ", bg)
		if hov {
			lb.add(hp.label, hintLabelHoverStyle())
		} else {
			lb.add(hp.label, hintLabelStyle())
		}
		endX := lb.width()
		lb.add("  ", bg)
		if clickable && endX > x {
			f.Hits = append(f.Hits, Hit{
				Kind:   HitHint,
				ID:     id,
				Action: hp.act,
				Rect:   Rect{X: x, Y: g.FooterY, W: endX - x, H: 1},
			})
		}
	}
	push := footerPush(m)
	pw := swidth(push)
	if pw > 0 && lb.width()+pw+2 <= g.W-1 {
		lb.padTo(g.W-pw-1, bg)
		lb.add(push, st(Colors.Dim, Colors.Surface))
	}
	lb.fill(bg)
}

// Main area ------------------------------------------------------------------

func (m *Model) cursorLine(lines []listLine) int {
	cursor := m.cursor[m.view]
	first := -1
	for i, ln := range lines {
		if ln.kind != lineItem {
			continue
		}
		if first < 0 {
			first = i
		}
		if ln.item == cursor {
			return i
		}
	}
	if first >= 0 {
		return first
	}
	return 0
}

func mainRows(cv *canvas, m *Model, g geometry, f *Frame, now time.Time) {
	if m.confirm != nil {
		renderModal(cv, m, g, f)
		return
	}
	mainH := g.MainH
	lines := m.buildListLines(m.view)
	f.ListLines = len(lines)
	cursorLine := m.cursorLine(lines)
	top := ensureVisible(m.scroll[m.view], cursorLine, mainH)
	maxTop := len(lines) - mainH
	if maxTop < 0 {
		maxTop = 0
	}
	if top > maxTop {
		top = maxTop
	}
	f.ListTop = top
	m.scroll[m.view] = top

	listOverflow := len(lines) > mainH
	listContentW := g.ListW
	if listOverflow && listContentW > 1 {
		listContentW = g.ListW - 1
	}

	var pane previewPane
	var bodyStart, bodyH, hintRow, buttonStart int
	var btnRows [][]btnLayout
	showHint := false
	previewOverflow := false
	if g.ShowPreview {
		pane = m.buildPreviewPane(g, now)
		bodyStart = 1 + len(pane.kv)
		if bodyStart > mainH-1 {
			bodyStart = maxInt(0, mainH-1)
		}
		btnRows = packButtons(pane.buttons, g.PreviewW-2)
		maxBtnRows := mainH - bodyStart
		if maxBtnRows < 0 {
			maxBtnRows = 0
		}
		if len(btnRows) > maxBtnRows {
			btnRows = btnRows[:maxBtnRows]
		}
		buttonStart = mainH - len(btnRows)
		avail := buttonStart - bodyStart
		if avail >= 2 && pane.hint != "" {
			showHint = true
			avail--
		}
		bodyH = avail
		if bodyH < 0 {
			bodyH = 0
		}
		hintRow = buttonStart - 1
		if !showHint {
			hintRow = -1
		}
		f.PreviewMax = 0
		if pane.image != nil {
			// Block art fits the body box exactly; it never scrolls.
			f.PreviewMax = 0
		} else {
			f.PreviewMax = len(pane.body) - bodyH
			if f.PreviewMax < 0 {
				f.PreviewMax = 0
			}
		}
		f.PreviewAt = clampInt(m.previewScroll, 0, f.PreviewMax)
		m.previewScroll = f.PreviewAt
		f.PreviewBody = Rect{X: g.PreviewX, Y: g.MainY + bodyStart, W: g.PreviewW, H: bodyH}
		previewOverflow = f.PreviewMax > 0 && bodyH > 0
	}

	bgStyle := st(Colors.Text, Colors.Bg)
	surfaceStyle := st(Colors.Text, Colors.Surface)
	// imageLayout caches the fitted block art of the current image so
	// redraws with the same selection and size skip resampling.
	var imageLayout *imageLayout
	if pane.image != nil && bodyH > 0 {
		imageLayout = fitImageLayout(pane.image, g.PreviewW, bodyH, m.imageArt)
	}

	lg := g
	lg.ListW = listContentW
	for i := 0; i < mainH; i++ {
		lb := newRow(cv, g.MainY+i, listContentW)
		li := top + i
		if li >= 0 && li < len(lines) {
			m.renderListLine(lb, lines[li], i, lg, f, mainH, now)
		} else {
			lb.fill(bgStyle)
		}
		if !g.ShowPreview {
			continue
		}
		rb := newSubRow(cv, g.MainY+i, g.PreviewX, g.PreviewW)
		rb.add(" ", surfaceStyle)
		switch {
		case i == 0:
			rb.add("◆ ", st(Colors.Cyan, Colors.Surface))
			rb.add(pane.title, stBold(Colors.Text, Colors.Surface))
			for _, b := range pane.badges {
				rb.add(" ", surfaceStyle)
				rb.add(b, badgeStyle(b, Colors.Surface))
			}
		case i >= 1 && i <= len(pane.kv):
			kv := pane.kv[i-1]
			label := padRight(kv.key, 13)
			rb.add(label, st(Colors.Dim, Colors.Surface))
			rb.add(" ", surfaceStyle)
			rb.add(kv.value, st(Colors.Muted, Colors.Surface))
		case bodyH > 0 && i >= bodyStart && i < bodyStart+bodyH:
			if previewOverflow {
				rb.limit = g.PreviewX + g.PreviewW - 1
			}
			if pane.image != nil && imageLayout != nil {
				paintImageRow(cv, rb, imageLayout, i-bodyStart)
				// The art was painted straight onto the canvas; move the row
				// cursor to the end so the trailing fill cannot erase it.
				rb.x = rb.baseX + rb.w
				break
			}
			idx := f.PreviewAt + (i - bodyStart)
			if idx >= 0 && idx < len(pane.body) {
				pl := pane.body[idx]
				rb.add(pl.text, pLineStyle(pl.style, Colors.Surface))
			}
			rb.limit = g.PreviewX + g.PreviewW
		case showHint && i == hintRow:
			rb.add(pane.hint, st(Colors.Dim, Colors.Surface))
		case len(btnRows) > 0 && i >= buttonStart && i < buttonStart+len(btnRows):
			row := btnRows[i-buttonStart]
			for _, bl := range row {
				target := 1 + bl.x
				if rb.width() < target {
					rb.padTo(target, surfaceStyle)
				}
				style := buttonStyle(bl.b, m.hovered(HitButton, bl.b.id))
				x := rb.width()
				rb.add(buttonText(bl.b), style)
				if rb.width() > x {
					f.Hits = append(f.Hits, Hit{
						Kind: HitButton,
						ID:   bl.b.id,
						Rect: Rect{X: g.PreviewX + x, Y: g.MainY + i, W: rb.width() - x, H: 1},
					})
				}
			}
		}
		rb.fill(surfaceStyle)
		if g.ShowPreview && g.SepX >= 0 {
			cv.writeText(g.SepX, g.MainY+i, "│", st(Colors.Border, Colors.Surface))
		}
	}

	// Interactive scrollbars -------------------------------------------------
	if listOverflow && mainH > 0 {
		barX := g.ListW - 1
		if barX < 0 {
			barX = 0
		}
		thumbH := mainH * mainH / len(lines)
		if thumbH < 1 {
			thumbH = 1
		}
		if thumbH > mainH {
			thumbH = mainH
		}
		thumbOff := 0
		if maxTop > 0 {
			thumbOff = top * (mainH - thumbH) / maxTop
		}
		thumbY := g.MainY + thumbOff
		dragging := m.dragMode == dragListThumb
		hoverThumb := m.hovered(HitScrollbar, "scroll:list:thumb") || dragging
		hoverTrack := m.hovered(HitScrollbar, "scroll:list:track") || dragging
		trackP := st(Colors.Border, Colors.Bg)
		thumbP := st(Colors.Dim, Colors.Bg)
		if hoverTrack {
			trackP = st(Colors.Muted, Colors.Bg)
		}
		if hoverThumb {
			thumbP = st(Colors.Cyan, Colors.Bg)
		}
		for y := g.MainY; y < g.MainY+mainH; y++ {
			ch, p := "│", trackP
			if y >= thumbY && y < thumbY+thumbH {
				ch, p = "█", thumbP
			}
			cv.writeText(barX, y, ch, p)
		}
		trackRect := Rect{X: barX, Y: g.MainY, W: 1, H: mainH}
		thumbRect := Rect{X: barX, Y: thumbY, W: 1, H: thumbH}
		f.ListBar = Scrollbar{
			Visible: true, Target: ScrollList, Track: trackRect, Thumb: thumbRect,
			Top: top, MaxTop: maxTop, Total: len(lines), ViewH: mainH,
		}
		f.Hits = append(f.Hits,
			Hit{Kind: HitScrollbar, ID: "scroll:list:track", Rect: trackRect},
			Hit{Kind: HitScrollbar, ID: "scroll:list:thumb", Rect: thumbRect},
		)
	}
	if previewOverflow && g.ShowPreview && bodyH > 0 {
		barX := g.PreviewX + g.PreviewW - 1
		total := len(pane.body)
		thumbH := bodyH * bodyH / total
		if thumbH < 1 {
			thumbH = 1
		}
		if thumbH > bodyH {
			thumbH = bodyH
		}
		thumbOff := 0
		if f.PreviewMax > 0 {
			thumbOff = f.PreviewAt * (bodyH - thumbH) / f.PreviewMax
		}
		bodyTop := g.MainY + bodyStart
		thumbY := bodyTop + thumbOff
		dragging := m.dragMode == dragPreviewThumb
		hoverThumb := m.hovered(HitScrollbar, "scroll:preview:thumb") || dragging
		hoverTrack := m.hovered(HitScrollbar, "scroll:preview:track") || dragging
		trackP := st(Colors.Border, Colors.Surface)
		thumbP := st(Colors.Dim, Colors.Surface)
		if hoverTrack {
			trackP = st(Colors.Muted, Colors.Surface)
		}
		if hoverThumb {
			thumbP = st(Colors.Cyan, Colors.Surface)
		}
		for y := bodyTop; y < bodyTop+bodyH; y++ {
			ch, p := "│", trackP
			if y >= thumbY && y < thumbY+thumbH {
				ch, p = "█", thumbP
			}
			cv.writeText(barX, y, ch, p)
		}
		trackRect := Rect{X: barX, Y: bodyTop, W: 1, H: bodyH}
		thumbRect := Rect{X: barX, Y: thumbY, W: 1, H: thumbH}
		f.PreviewBar = Scrollbar{
			Visible: true, Target: ScrollPreview, Track: trackRect, Thumb: thumbRect,
			Top: f.PreviewAt, MaxTop: f.PreviewMax, Total: total, ViewH: bodyH,
		}
		f.Hits = append(f.Hits,
			Hit{Kind: HitScrollbar, ID: "scroll:preview:track", Rect: trackRect},
			Hit{Kind: HitScrollbar, ID: "scroll:preview:thumb", Rect: thumbRect},
		)
	}
}

func (m *Model) renderListLine(lb *lineBuilder, ln listLine, screenRow int, g geometry, f *Frame, mainH int, now time.Time) {
	bg := st(Colors.Text, Colors.Bg)
	switch ln.kind {
	case lineGroup:
		lb.add("  ", bg)
		lb.add(ln.text, st(Colors.Dim, Colors.Bg))
		lb.fill(bg)
		return
	case lineSkeleton:
		lb.add("  ", bg)
		lb.add(ln.text, st(Colors.Border, Colors.Bg))
		lb.fill(bg)
		return
	}
	key := ""
	if ln.item >= 0 && ln.item < m.itemCount(m.view) {
		key = m.itemKey(m.view, ln.item)
	}
	selected := ln.item == m.cursor[m.view]
	hovered := !selected && key != "" && m.hovered(HitRow, key)
	rowBg := Colors.Bg
	switch {
	case selected:
		rowBg = Colors.Elev
	case hovered:
		rowBg = Colors.Surface
	}
	style := st(Colors.Text, rowBg)
	if selected {
		style = stBold(Colors.Text, rowBg)
	}
	dim := st(Colors.Dim, rowBg)
	muted := st(Colors.Muted, rowBg)
	if selected {
		lb.add("▌", st(Colors.Cyan, rowBg))
	} else if hovered {
		lb.add("▏", st(Colors.Dim, rowBg))
	} else {
		lb.add(" ", st(Colors.Text, rowBg))
	}
	switch m.view {
	case ViewApps:
		items := m.visibleApps()
		if ln.item < 0 || ln.item >= len(items) {
			lb.fill(style)
			return
		}
		a := items[ln.item]
		arrow := st(Colors.Dim, rowBg)
		if selected {
			arrow = st(Colors.Cyan, rowBg)
		} else if hovered {
			arrow = st(Colors.Cyan, rowBg)
		}
		lb.add("▸ ", arrow)
		badgeW := 0
		for _, b := range a.Badges() {
			badgeW += swidth(b) + 1
		}
		srcBudget := (g.ListW - lb.width() - badgeW - 4) / 3
		if srcBudget > 28 {
			srcBudget = 28
		}
		if srcBudget < 0 {
			srcBudget = 0
		}
		nameBudget := g.ListW - lb.width() - badgeW - srcBudget - 3
		if nameBudget < 4 {
			nameBudget = 4
		}
		lb.add(truncatePlain(a.Name, nameBudget), style)
		for _, b := range a.Badges() {
			lb.add(" ", st(Colors.Text, rowBg))
			lb.add(b, badgeStyle(b, rowBg))
		}
		if srcBudget > 0 {
			src := a.Source
			if len(src) > srcBudget {
				src = truncatePlain(src, srcBudget)
			}
			lb.add(" ", st(Colors.Text, rowBg))
			pad := g.ListW - 1 - srcBudget - lb.width()
			if pad > 0 {
				lb.add(spaces(pad), style)
			}
			lb.add(truncatePlain(src, srcBudget), dim)
		}
	case ViewPlaces:
		items := m.visiblePlaces()
		if ln.item < 0 || ln.item >= len(items) {
			lb.fill(style)
			return
		}
		p := items[ln.item]
		arrow := st(Colors.Dim, rowBg)
		if selected || hovered {
			arrow = st(Colors.Cyan, rowBg)
		}
		lb.add("▸ ", arrow)
		noteW := 0
		if p.Note != "" {
			noteW = swidth(p.Note) + 1
		}
		pathBudget := (g.ListW - lb.width() - noteW) / 2
		if pathBudget > 40 {
			pathBudget = 40
		}
		if pathBudget < 6 {
			pathBudget = 6
		}
		nameBudget := g.ListW - lb.width() - noteW - pathBudget - 2
		if nameBudget < 4 {
			nameBudget = 4
		}
		lb.add(truncatePlain(p.Name, nameBudget), style)
		if p.Note != "" {
			lb.add(" ", style)
			lb.add(p.Note, muted)
		}
		src := formatPathShort(p.Path, m.opts.Paths.Home)
		pad := g.ListW - 1 - pathBudget - lb.width()
		if pad > 0 {
			lb.add(spaces(pad), style)
		}
		if lb.width() < g.ListW-1 {
			lb.add(truncatePlain(src, pathBudget), dim)
		}
	case ViewFiles:
		items := m.visibleFiles()
		if ln.item < 0 || ln.item >= len(items) {
			lb.fill(style)
			return
		}
		e := items[ln.item]
		prefixStyle := st(Colors.Blue, rowBg)
		nameStyle := style
		switch {
		case e.IsDir || e.IsParent:
			lb.add("▸ ", prefixStyle)
		default:
			lb.add("  ", style)
		}
		if e.Hidden {
			nameStyle = st(Colors.Dim, rowBg)
			if selected {
				nameStyle = stBold(Colors.Text, rowBg)
			}
		}
		meta := ""
		if e.IsParent {
			meta = "上级目录"
		} else if e.HasInfo {
			var parts []string
			if !e.IsDir {
				parts = append(parts, format.Size(e.Size))
			}
			parts = append(parts, format.Ago(e.ModTime, now))
			meta = strings.Join(parts, " · ")
		}
		metaW := swidth(meta)
		nameBudget := g.ListW - lb.width() - 2
		if metaW > 0 {
			nameBudget -= metaW + 1
		}
		if nameBudget < 4 {
			nameBudget = 4
		}
		display := e.DisplayName()
		if e.IsSymlink && !e.IsDir {
			display += "@"
		}
		lb.add(truncatePlain(display, nameBudget), nameStyle)
		if metaW > 0 {
			metaX := g.ListW - 1 - metaW
			if metaX > lb.width() {
				lb.padTo(metaX, st(Colors.Text, rowBg))
			} else {
				lb.add(" ", st(Colors.Text, rowBg))
			}
			if lb.width() < g.ListW-1 {
				lb.add(meta, dim)
			}
		}
	}
	lb.fill(st(Colors.Text, rowBg))
	if key != "" {
		f.Hits = append(f.Hits, Hit{
			Kind:  HitRow,
			ID:    key,
			Item:  key,
			Index: ln.item,
			Rect:  Rect{X: 0, Y: g.MainY + screenRow, W: g.ListW, H: 1},
		})
	}
}

func formatPathShort(p, home string) string {
	if home == "" {
		return p
	}
	h := filepath.Clean(home)
	if p == h {
		return "~"
	}
	if strings.HasPrefix(p, h+string(filepath.Separator)) {
		return "~" + p[len(h):]
	}
	return p
}

func badgeStyleOn(label string, bg lipgloss.Color) paint {
	switch label {
	case "GUI":
		return stBold(Colors.Teal, bg)
	case "CLI":
		return st(Colors.Muted, bg)
	case "LNX", "书签", "目录":
		return st(Colors.Blue, bg)
	case "WIN", "盘符":
		return stBold(Colors.Amber, bg)
	case "二进制":
		return st(Colors.Red, bg)
	case "图片":
		return stBold(Colors.Teal, bg)
	case "隐藏":
		return st(Colors.Dim, bg)
	case "链接":
		return st(Colors.Cyan, bg)
	}
	return st(Colors.Muted, bg)
}

// badgeStyle is badgeStyleOn plus the dynamic 动图 N 帧 badge.
func badgeStyle(label string, bg lipgloss.Color) paint {
	if strings.HasPrefix(label, "动图") {
		return stBold(Colors.Amber, bg)
	}
	return badgeStyleOn(label, bg)
}

// Button packing -------------------------------------------------------------

type btnLayout struct {
	b buttonSpec
	x int // x offset inside the preview pane content (after the leading pad)
	w int
}

func shortKey(key string) string {
	switch key {
	case "Enter":
		return "⏎"
	case "Ctrl+Enter":
		return "⌃⏎"
	case "Ctrl+E":
		return "⌃E"
	case "Ctrl+B":
		return "⌃B"
	case "Ctrl+W":
		return "⌃W"
	case "Ctrl+Y":
		return "⌃Y"
	case "Ctrl+Shift+Y":
		return "⌃⇧Y"
	}
	return key
}

func buttonText(b buttonSpec) string {
	return " " + b.label + " " + shortKey(b.key) + " "
}

// packButtons lays buttons out left to right, wrapping onto a new row when
// the next button would exceed maxW.
func packButtons(buttons []buttonSpec, maxW int) [][]btnLayout {
	var rows [][]btnLayout
	var cur []btnLayout
	x := 0
	for _, b := range buttons {
		w := swidth(buttonText(b))
		if len(cur) > 0 && x+w > maxW {
			rows = append(rows, cur)
			cur = nil
			x = 0
		}
		if len(cur) > 0 {
			x++ // one space gap
		}
		cur = append(cur, btnLayout{b: b, x: x, w: w})
		x += w
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	return rows
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Preview pane builders ------------------------------------------------------

type kvPair struct{ key, value string }

type pStyle int

const (
	pNormal pStyle = iota
	pMuted
	pDim
	pDir
	pWarn
)

type pLine struct {
	text  string
	style pStyle
}

type buttonSpec struct {
	id      string
	label   string
	key     string
	primary bool
}

type previewPane struct {
	title  string
	badges []string
	kv     []kvPair
	body   []pLine
	// image is set when the body is block art instead of text lines; body
	// is then empty and the canvas paints the layout directly.
	image   *files.Image
	hint    string
	buttons []buttonSpec
}

func pLineStyle(ps pStyle, bg lipgloss.Color) paint {
	switch ps {
	case pDir:
		return st(Colors.Blue, bg)
	case pDim:
		return st(Colors.Dim, bg)
	case pMuted:
		return st(Colors.Muted, bg)
	case pWarn:
		return st(Colors.Amber, bg)
	default:
		return st(Colors.Text, bg)
	}
}

func (m *Model) buildPreviewPane(g geometry, now time.Time) previewPane {
	switch m.view {
	case ViewApps:
		if a, ok := m.selectedApp(); ok {
			return m.appPreview(a, now)
		}
		return previewPane{title: "启动台", hint: "没有可预览的程序"}
	case ViewPlaces:
		if p, ok := m.selectedPlace(); ok {
			return m.placePreview(p, now)
		}
		return previewPane{title: "目录", hint: "没有可预览的目录"}
	default:
		return m.filesPreview(g, now)
	}
}

func (m *Model) appPreview(a apps.App, now time.Time) previewPane {
	p := previewPane{title: a.Name, badges: a.Badges()}
	kind := "GUI · Linux 应用"
	if a.IsWindows() {
		kind = "GUI · Windows 程序"
	} else if a.Type == apps.TypeCLI {
		kind = "CLI · Linux 命令"
	}
	p.kv = append(p.kv, kvPair{"类型", kind})
	p.kv = append(p.kv, kvPair{"命令", a.CommandLine()})
	if a.IsWindows() {
		label := "Start Menu"
		if a.WinExe {
			label = "Windows PATH"
		}
		src := label
		if a.SourcePath != "" {
			src = label + " · " + a.SourcePath
		}
		p.kv = append(p.kv, kvPair{"来源", src})
		if a.Target != "" {
			p.kv = append(p.kv, kvPair{"目标", a.Target})
		}
	} else {
		src := a.SourcePath
		if src == "" {
			src = a.Source
		}
		p.kv = append(p.kv, kvPair{"来源", src})
	}
	extra := a.ExtraArgs
	if extra == "" {
		extra = "—（~/.config/run-selector/config.conf）"
	}
	p.kv = append(p.kv, kvPair{"额外参数", extra})
	e := m.usage[a.UsageKey()]
	usage := "尚未启动"
	if e.Count > 0 {
		usage = fmt.Sprintf("%d 次 · 上次 %s", e.Count, format.Ago(e.Last, now))
	}
	p.kv = append(p.kv, kvPair{"启动", usage})
	p.kv = append(p.kv, kvPair{"缓存", m.appCountLabel()})
	if a.ExecRaw != "" && a.ExecRaw != a.CommandLine() {
		p.body = append(p.body, pLine{"Exec: " + a.ExecRaw, pDim})
	}
	p.hint = "Enter 启动 · Ctrl+Enter 打开位置 · Ctrl+E 编辑参数"
	p.buttons = []buttonSpec{
		{"app:start", "启动", "Enter", true},
		{"app:reveal", "打开位置", "Ctrl+Enter", false},
		{"app:edit", "编辑参数", "Ctrl+E", false},
	}
	return p
}

func (m *Model) placePreview(pl places.Place, now time.Time) previewPane {
	p := previewPane{title: pl.Name}
	p.badges = []string{pl.Group.Label()}
	if _, ok := win.MountToDrive(pl.Path); ok {
		p.badges = append([]string{"WIN"}, p.badges...)
	}
	key := "place:" + pl.Path
	pv, loaded := m.loadedPreview(key)
	winPath := ""
	if loaded {
		winPath = m.previewWin
	} else if w, ok := m.pathWinCache[pl.Path]; ok {
		winPath = w
	}
	p.kv = append(p.kv, kvPair{"WSL 路径", pl.Path})
	if winPath != "" {
		p.kv = append(p.kv, kvPair{"Windows 路径", winPath})
	}
	if loaded {
		if pv.Kind == files.PreviewError {
			p.kv = append(p.kv, kvPair{"内容", "无法读取：" + pv.Message})
		} else {
			p.kv = append(p.kv, kvPair{"内容", pv.Dir.CountLabel()})
		}
	} else {
		p.kv = append(p.kv, kvPair{"内容", "载入中…"})
	}
	last := "—"
	if v, ok := m.visits[pl.Path]; ok && !v.Last.IsZero() {
		last = format.Ago(v.Last, now)
	} else if !pl.Last.IsZero() {
		last = format.Ago(pl.Last, now)
	}
	p.kv = append(p.kv, kvPair{"最近访问", last})
	switch {
	case !loaded:
		p.body = append(p.body, pLine{"载入目录预览…", pDim})
	case pv.Kind == files.PreviewDir:
		p.body = append(p.body, pLine{"目录预览", pDim})
		p.body = append(p.body, dirTopLines(pv)...)
	}
	hint := "Ctrl+Enter → 在 Windows 资源管理器打开"
	if winPath != "" {
		hint += " " + winPath
	}
	p.hint = hint
	p.buttons = []buttonSpec{
		{"place:enter", "进入", "Enter", true},
		{"place:explorer", "资源管理器", "Ctrl+Enter", false},
		{"place:bookmark", "收藏", "Ctrl+B", false},
	}
	return p
}

func dirTopLines(pv files.Preview) []pLine {
	var out []pLine
	for _, e := range pv.Dir.Top {
		if e.IsDir {
			out = append(out, pLine{"▸ " + e.Name + "/", pDir})
			continue
		}
		line := "  " + e.Name
		if e.HasInfo {
			line += "  " + format.Size(e.Size)
		}
		out = append(out, pLine{line, pNormal})
	}
	if len(pv.Dir.Top) == 0 {
		out = append(out, pLine{"  （空目录）", pDim})
	}
	return out
}

func extBadge(name string) string {
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" || len(ext) > 5 {
		return ""
	}
	return strings.ToUpper(ext)
}

func (m *Model) filesPreview(g geometry, now time.Time) previewPane {
	e, ok := m.selectedEntry()
	if !ok {
		p := previewPane{title: "文件"}
		if m.fileErr != nil {
			p.kv = append(p.kv, kvPair{"错误", m.fileErr.Error()})
		} else {
			p.kv = append(p.kv, kvPair{"目录", "（空）"})
		}
		p.hint = "Ctrl+C 退出 · Ctrl+B 收藏当前目录"
		p.buttons = []buttonSpec{{"file:explorer", "资源管理器", "Ctrl+Enter", true}}
		return p
	}
	key := "file:" + e.Path
	pv, loaded := m.loadedPreview(key)
	p := previewPane{title: e.DisplayName()}
	switch {
	case e.IsParent:
		p.badges = []string{"目录", "上级"}
	case e.IsDir:
		p.badges = []string{"目录"}
	default:
		if e.IsSymlink {
			p.badges = append(p.badges, "链接")
		}
		if e.Hidden {
			p.badges = append(p.badges, "隐藏")
		}
		if loaded && pv.Kind == files.PreviewImage {
			p.badges = append(p.badges, "图片")
		} else if loaded && pv.Kind == files.PreviewBinary {
			p.badges = append(p.badges, "二进制")
		} else if b := extBadge(e.Name); b != "" {
			p.badges = append(p.badges, b)
		}
	}
	if !loaded {
		// Preview I/O is still pending: show the metadata we already have
		// from the directory listing and a loading placeholder. No disk read
		// happens here.
		if e.IsParent || e.IsDir {
			p.kv = append(p.kv, kvPair{"内容", "载入中…"})
		} else if e.HasInfo {
			p.kv = append(p.kv, kvPair{"大小", format.Size(e.Size)})
			p.kv = append(p.kv, kvPair{"修改", format.Stamp(e.ModTime) + " · " + format.Ago(e.ModTime, now)})
			p.kv = append(p.kv, kvPair{"权限", e.Mode})
		} else {
			p.kv = append(p.kv, kvPair{"预览", "载入中…"})
		}
		p.body = append(p.body, pLine{"载入预览…", pDim})
	} else {
		switch pv.Kind {
		case files.PreviewError:
			if e.IsParent || e.IsDir {
				p.kv = append(p.kv, kvPair{"内容", "无法读取"})
			} else {
				p.kv = append(p.kv, kvPair{"大小", format.Size(pv.Size)})
			}
			p.kv = append(p.kv, kvPair{"错误", pv.Message})
		case files.PreviewDir:
			p.kv = append(p.kv, kvPair{"内容", pv.Dir.CountLabel()})
			p.kv = append(p.kv, kvPair{"修改", format.Stamp(pv.ModTime) + " · " + format.Ago(pv.ModTime, now)})
			p.kv = append(p.kv, kvPair{"权限", pv.Mode})
			p.body = append(p.body, pLine{"目录预览", pDim})
			p.body = append(p.body, dirTopLines(pv)...)
		default:
			size := format.Size(pv.Size)
			if pv.Kind == files.PreviewText {
				lines := pv.LineCount
				suffix := ""
				if pv.Truncated {
					suffix = "+"
				}
				size = fmt.Sprintf("%s · %d%s 行", size, lines, suffix)
			}
			p.kv = append(p.kv, kvPair{"大小", size})
			if pv.Kind == files.PreviewImage && pv.Image.Animated > 1 {
				p.badges = append(p.badges, fmt.Sprintf("动图 %d 帧", pv.Image.Animated))
			}
			p.kv = append(p.kv, kvPair{"修改", format.Stamp(pv.ModTime) + " · " + format.Ago(pv.ModTime, now)})
			p.kv = append(p.kv, kvPair{"权限", pv.Mode})
			switch pv.Kind {
			case files.PreviewImage:
				p.image = pv.Image
				if pv.Image.Animated > 1 {
					p.hint = fmt.Sprintf("GIF 动画（%d 帧）· 仅显示第一帧", pv.Image.Animated)
				} else if m.opts.Sixel {
					p.hint = "Enter 全屏 sixel 查看 · Ctrl+W Windows 打开"
				} else {
					p.hint = "图片预览 · Enter 用 Windows 默认程序打开"
				}
			case files.PreviewText:
				for _, l := range pv.Lines {
					p.body = append(p.body, pLine{l, pNormal})
				}
				if pv.Truncated {
					p.body = append(p.body, pLine{"… 已截断（仅预览前 40 行 / 64KB）", pDim})
				}
			case files.PreviewBinary:
				p.body = append(p.body, pLine{pv.Message, pWarn})
				p.body = append(p.body, pLine{"Enter 用 Windows 默认程序打开", pDim})
			case files.PreviewEmpty:
				p.body = append(p.body, pLine{"（空文件）", pDim})
			}
		}
	}
	if e.IsParent || e.IsDir {
		p.hint = "Ctrl+Enter 在 Windows 资源管理器打开"
	} else if p.image == nil {
		p.hint = "Ctrl+W Windows 打开 · Ctrl+Y 复制 Win · Ctrl+Shift+Y 复制 WSL"
	}
	p.buttons = []buttonSpec{
		{"file:explorer", "资源管理器", "Ctrl+Enter", true},
		{"file:openwin", "Windows 打开", "Ctrl+W", false},
		{"file:copy", "复制 Win 路径", "Ctrl+Y", false},
		{"file:copywsl", "复制 WSL 路径", "Ctrl+Shift+Y", false},
	}
	return p
}

// Modal (delete bookmark confirmation) --------------------------------------

func renderModal(cv *canvas, m *Model, g geometry, f *Frame) {
	bg := st(Colors.Text, Colors.Bg)
	for i := 0; i < g.MainH; i++ {
		lb := newRow(cv, g.MainY+i, g.W)
		lb.fill(bg)
	}
	cs := m.confirm
	if cs == nil {
		return
	}
	title := " 删除书签"
	line1 := " 确认删除书签「" + cs.bookmark.Name + "」？"
	line2 := " " + cs.bookmark.Path
	yesText := " 删除 y / Enter "
	noText := " 取消 n / Esc "
	contentW := swidth(line1)
	for _, s := range []string{line2, title, yesText + " " + noText} {
		if w := swidth(s); w > contentW {
			contentW = w
		}
	}
	if contentW > g.W-4 {
		contentW = g.W - 4
	}
	if contentW < 10 {
		contentW = 10
	}
	x := (g.W - contentW) / 2
	if x < 0 {
		x = 0
	}
	start := (g.MainH - 5) / 2
	if start < 0 {
		start = 0
	}
	paintRow := func(row int, text string, style paint) {
		y := g.MainY + row
		if row < 0 || row >= g.MainH {
			return
		}
		cv.fillSpaces(x, x+contentW, y, st(Colors.Text, Colors.Elev))
		cv.writeText(x, y, truncatePlain(text, contentW), style)
	}
	paintRow(start, " "+padRight("删除书签", contentW-1), stBold(Colors.Amber, Colors.Elev))
	paintRow(start+1, line1, st(Colors.Text, Colors.Elev))
	paintRow(start+2, line2, st(Colors.Dim, Colors.Elev))

	row := start + 3
	if row < g.MainH {
		y := g.MainY + row
		cv.fillSpaces(x, x+contentW, y, st(Colors.Text, Colors.Elev))
		bx := x
		remain := contentW
		writeBtn := func(id, text string, normal, hover paint) {
			if remain <= 0 {
				return
			}
			t := truncatePlain(text, remain)
			w := swidth(t)
			style := normal
			if m.hovered(HitButton, id) {
				style = hover
			}
			cv.writeText(bx, y, t, style)
			if id != "" && w > 0 {
				f.Hits = append(f.Hits, Hit{Kind: HitButton, ID: id, Rect: Rect{X: bx, Y: y, W: w, H: 1}})
			}
			bx += w
			remain -= w
		}
		writeBtn("confirm:yes", yesText, stBold(Colors.Red, Colors.Elev), stBold(Colors.Bg, Colors.Red))
		writeBtn("", " ", st(Colors.Text, Colors.Elev), st(Colors.Text, Colors.Elev))
		writeBtn("confirm:no", noText, st(Colors.Text, Colors.Elev), stBold(Colors.Bg, Colors.Text))
	}
}

// Help overlay ---------------------------------------------------------------

type helpSeg struct {
	text  string
	style paint
}

func helpColumnLines(sections []helpSection, colW int, compact bool) [][]helpSeg {
	var lines [][]helpSeg
	bg := Colors.Bg
	keyW := colW * 52 / 100
	if keyW < 10 {
		keyW = 10
	}
	if keyW > 22 {
		keyW = 22
	}
	for si, sec := range sections {
		if si > 0 && !compact {
			lines = append(lines, nil)
		}
		lines = append(lines, []helpSeg{{sec.title, stBold(Colors.Cyan, bg)}})
		for _, row := range sec.rows {
			line := []helpSeg{
				{padRight(row.keys, keyW) + " ", st(Colors.Cyan, bg)},
				{row.desc, st(Colors.Muted, bg)},
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func helpRows(cv *canvas, m *Model, g geometry, f *Frame, now time.Time) {
	inner := g.W - 2
	ncols := 1
	switch {
	case g.W >= 100:
		ncols = 3
	case g.W >= 60:
		ncols = 2
	}
	colW := inner/ncols - 2
	if colW < 16 {
		colW = 16
	}
	var groups [][]helpSection
	switch ncols {
	case 3:
		groups = [][]helpSection{
			{helpSections[0]},
			{helpSections[1], helpSections[4]},
			{helpSections[2], helpSections[3]},
		}
	case 2:
		groups = [][]helpSection{
			{helpSections[0], helpSections[4]},
			{helpSections[1], helpSections[2], helpSections[3]},
		}
	default:
		groups = [][]helpSection{helpSections}
	}
	colLines := make([][][]helpSeg, len(groups))
	maxRows := 0
	for i, gs := range groups {
		colLines[i] = helpColumnLines(gs, colW, ncols > 1)
		if len(colLines[i]) > maxRows {
			maxRows = len(colLines[i])
		}
	}
	bg := st(Colors.Text, Colors.Bg)
	for r := 0; r < g.MainH; r++ {
		lb := newRow(cv, g.MainY+r, g.W)
		if r >= maxRows && ncols > 1 {
			lb.fill(bg)
			continue
		}
		for ci := 0; ci < ncols; ci++ {
			colX := 1 + ci*(colW+2)
			limit := colX + colW
			if limit > g.W-1 {
				limit = g.W - 1
			}
			lb.limit = limit
			if lb.width() < colX {
				lb.padTo(colX, bg)
			}
			if r < len(colLines[ci]) {
				for _, seg := range colLines[ci][r] {
					lb.add(seg.text, seg.style)
				}
			}
		}
		lb.limit = g.W
		lb.fill(bg)
	}
}

// formatAgoShort is a tiny indirection so actions.go doesn't need format.
func formatAgoShort(t, now time.Time) string { return format.Ago(t, now) }
