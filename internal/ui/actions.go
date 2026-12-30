package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/config"
	"wsl-hub/internal/files"
	"wsl-hub/internal/places"
	"wsl-hub/internal/proc"
)

// Command builders -----------------------------------------------------------

func (m *Model) scanAppsCmd(manual bool) tea.Cmd {
	scanner := m.opts.Scanner
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		list := scanner.ScanAll(ctx)
		at := m.now()
		_ = apps.SaveCache(m.cachePath(apps.CacheFileName), apps.Cache{ScannedAt: at, Apps: list})
		return appsScannedMsg{apps: list, at: at, manual: manual}
	}
}

func (m *Model) loadRecentCmd() tea.Cmd {
	runner := m.opts.Runner
	return func() tea.Msg {
		return recentLoadedMsg{items: places.QueryZoxide(context.Background(), runner)}
	}
}

// refresh handles `r` per view.
func (m *Model) refresh() tea.Cmd {
	switch m.view {
	case ViewApps:
		m.appScanning = true
		return tea.Batch(m.setToast("正在刷新程序列表…", ToastInfo), m.scanAppsCmd(true))
	case ViewPlaces:
		m.reloadBookmarks()
		m.drives = places.Drives(m.opts.Win.MountRoot())
		m.drivesRev++
		m.rebuildRecent()
		m.clampCursor()
		m.invalidatePreview()
		return batchCmds(m.setToast("已刷新目录列表", ToastOK), m.loadRecentCmd())
	case ViewFiles:
		_ = m.reloadFiles(true)
		return m.setToast("已刷新目录", ToastOK)
	}
	return nil
}

// Files navigation -----------------------------------------------------------

func (m *Model) reloadFiles(keepCursor bool) error {
	list, err := files.List(m.dir, m.showHidden)
	m.entriesRev++
	if err != nil {
		m.fileErr = err
		m.entries = nil
		m.cursor[ViewFiles] = 0
		m.scroll[ViewFiles] = 0
		m.clampCursor()
		m.invalidatePreview()
		return err
	}
	m.fileErr = nil
	m.entries = list
	if !keepCursor {
		m.cursor[ViewFiles] = 0
		m.scroll[ViewFiles] = 0
	}
	m.clampCursor()
	m.invalidatePreview()
	return nil
}

// changeDir switches the Files view to dir. selectAfter optionally selects an
// entry by absolute path (used when going up to highlight the child we left).
func (m *Model) changeDir(dir, selectAfter string) (tea.Cmd, bool) {
	abs := dir
	if a, err := filepath.Abs(dir); err == nil {
		abs = a
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return m.setToast("目录不可用："+abs, ToastErr), false
	}
	prev := m.dir
	m.dir = abs
	m.queries[ViewFiles] = ""
	m.cursor[ViewFiles] = 0
	m.scroll[ViewFiles] = 0
	if err := m.reloadFiles(false); err != nil {
		m.dir = prev
		_ = m.reloadFiles(false)
		return m.setToast("无法打开目录："+firstLine(err.Error()), ToastErr), false
	}
	if selectAfter != "" {
		for i, e := range m.visibleFiles() {
			if e.Path == selectAfter {
				m.cursor[ViewFiles] = i
				m.refreshPreview()
				break
			}
		}
	}
	m.recordVisit(abs)
	winCmd := m.afterDirChanged(abs)
	m.refreshPreview()
	return winCmd, true
}

func (m *Model) recordVisit(dir string) {
	m.visits.Record(dir, m.now())
	m.rebuildRecent()
	_ = places.SaveVisits(m.cachePath(places.VisitsFileName), m.visits)
}

func (m *Model) goParent() tea.Cmd {
	if m.dir == string(filepath.Separator) {
		return nil
	}
	old := m.dir
	parent := filepath.Dir(old)
	cmd, _ := m.changeDir(parent, old)
	return cmd
}

func (m *Model) enterSelectedPlace() tea.Cmd {
	p, ok := m.selectedPlace()
	if !ok {
		return nil
	}
	cmd, changed := m.changeDir(p.Path, "")
	if changed {
		m.view = ViewFiles
		m.onViewChanged()
	}
	return cmd
}

func (m *Model) defaultAction() tea.Cmd {
	switch m.view {
	case ViewApps:
		return m.launchSelected()
	case ViewPlaces:
		return m.enterSelectedPlace()
	case ViewFiles:
		e, ok := m.selectedEntry()
		if !ok {
			return nil
		}
		if e.IsParent {
			return m.goParent()
		}
		if e.IsDir {
			cmd, _ := m.changeDir(e.Path, "")
			return cmd
		}
		if m.opts.Sixel && files.IsImageExt(e.Name) {
			return m.sixelView(e.Path)
		}
		return m.openWithWindows()
	}
	return nil
}

// sixelView hands an image to the standalone full-screen sixel viewer (a
// re-invocation of this binary with --sixel-view). tea.ExecProcess suspends
// the TUI for the duration and resumes it afterwards.
func (m *Model) sixelView(path string) tea.Cmd {
	exe, err := os.Executable()
	if err != nil {
		return m.setToast("无法定位 wh 可执行文件："+firstLine(err.Error()), ToastErr)
	}
	return m.opts.ExecProcess(exec.Command(exe, "--sixel-view", path), nil)
}

// Launching apps -------------------------------------------------------------

func (m *Model) launchLogPath() string {
	return m.cachePath("launch.log")
}

func (m *Model) launchSelected() tea.Cmd {
	app, ok := m.selectedApp()
	if !ok {
		return nil
	}
	// Record usage immediately, then keep the same app selected even though
	// frecency sorting may move it.
	m.usage.Record(app.UsageKey(), m.now())
	m.usageRev++
	_ = apps.SaveUsage(m.cachePath(apps.UsageFileName), m.usage)
	m.reselectApp(app.ID)
	m.refreshPreview()

	if app.IsWindows() {
		argv, err := m.opts.Win.StartWindowsArgv(app.WinPath)
		if err != nil {
			return m.setToast("无法启动 "+app.Name+"："+firstLine(err.Error()), ToastErr)
		}
		return m.startBackgroundCmd(argv, m.dir, app.Name)
	}
	argv := append([]string{app.Command}, app.Args...)
	argv = append(argv, app.Extra...)
	if app.Type == apps.TypeCLI {
		cmd := proc.Command(m.dir, argv...)
		name := app.Name
		return m.opts.ExecProcess(cmd, func(err error) tea.Msg {
			return cliExitMsg{name: name, err: err}
		})
	}
	return m.startBackgroundCmd(argv, m.dir, app.Name)
}

func (m *Model) reselectApp(id string) {
	for i, a := range m.visibleApps() {
		if a.ID == id {
			m.cursor[ViewApps] = i
			return
		}
	}
}

// startBackgroundCmd launches argv detached and reports immediate failures
// (process exits non-zero within ~1.5s) along with the launch log tail.
func (m *Model) startBackgroundCmd(argv []string, dir, name string) tea.Cmd {
	start := m.opts.StartBackground
	logPath := m.launchLogPath()
	return func() tea.Msg {
		ch, err := start(argv, dir, logPath)
		if err != nil {
			return launchResultMsg{name: name, err: err, logTail: proc.Tail(logPath, proc.LogTailLines)}
		}
		timer := time.NewTimer(1500 * time.Millisecond)
		defer timer.Stop()
		select {
		case perr, ok := <-ch:
			if !ok || perr == nil {
				return launchResultMsg{name: name, ok: true}
			}
			return launchResultMsg{name: name, err: perr, logTail: proc.Tail(logPath, proc.LogTailLines)}
		case <-timer.C:
			return launchResultMsg{name: name, ok: true}
		}
	}
}

// Windows / Explorer / clipboard actions ------------------------------------

func (m *Model) explorerCmd(path string, selectFile bool) tea.Cmd {
	client := m.opts.Win
	return func() tea.Msg {
		if path == "" {
			return explorerDoneMsg{err: errors.New("没有可打开的位置")}
		}
		return explorerDoneMsg{err: client.ExplorerOpen(context.Background(), path, selectFile)}
	}
}

// globalExplorer implements Ctrl+Enter for the active view.
func (m *Model) globalExplorer() tea.Cmd {
	switch m.view {
	case ViewApps:
		a, ok := m.selectedApp()
		if !ok {
			return nil
		}
		if a.IsWindows() {
			return m.explorerCmd(a.SourcePath, true)
		}
		dir := a.TargetDir()
		if dir == "" {
			dir = m.dir
		}
		return m.explorerCmd(dir, false)
	case ViewPlaces:
		p, ok := m.selectedPlace()
		if !ok {
			return nil
		}
		return m.explorerCmd(p.Path, false)
	case ViewFiles:
		e, ok := m.selectedEntry()
		if !ok {
			return m.explorerCmd(m.dir, false)
		}
		if e.IsDir || e.IsParent {
			return m.explorerCmd(e.Path, false)
		}
		return m.explorerCmd(e.Path, true)
	}
	return nil
}

func (m *Model) openWithWindows() tea.Cmd {
	e, ok := m.selectedEntry()
	if !ok {
		return nil
	}
	if e.IsDir || e.IsParent {
		return m.setToast("请选择一个文件（w 用 Windows 默认程序打开）", ToastInfo)
	}
	client := m.opts.Win
	path, name := e.Path, e.Name
	return func() tea.Msg {
		return openDefaultMsg{name: name, err: client.OpenDefault(context.Background(), path)}
	}
}

// copyPath implements y (WSL path) and Y (Windows path).
func (m *Model) copyPath(asWin bool) tea.Cmd {
	var path string
	switch m.view {
	case ViewApps:
		a, ok := m.selectedApp()
		if !ok {
			return nil
		}
		if asWin && a.IsWindows() {
			p := a.WinPath
			return m.clipboardCmd(p, true, true)
		}
		path = a.SourcePath
		if path == "" {
			path = a.Command
		}
		if path == "" {
			path = a.WinPath
		}
	case ViewPlaces:
		p, ok := m.selectedPlace()
		if !ok {
			return nil
		}
		path = p.Path
	case ViewFiles:
		e, ok := m.selectedEntry()
		if !ok {
			path = m.dir
		} else {
			path = e.Path
		}
	}
	if path == "" {
		return m.setToast("没有可复制的路径", ToastErr)
	}
	if !asWin {
		return m.clipboardCmd(path, false, false)
	}
	client := m.opts.Win
	return func() tea.Msg {
		winPath, err := client.WinPath(context.Background(), path)
		if err != nil {
			return clipboardDoneMsg{err: err, winPath: true}
		}
		if err := client.CopyToClipboard(context.Background(), winPath); err != nil {
			return clipboardDoneMsg{err: err, winPath: true}
		}
		return clipboardDoneMsg{winPath: true}
	}
}

func (m *Model) clipboardCmd(text string, winPath, raw bool) tea.Cmd {
	client := m.opts.Win
	return func() tea.Msg {
		if err := client.CopyToClipboard(context.Background(), text); err != nil {
			return clipboardDoneMsg{err: err, winPath: winPath}
		}
		return clipboardDoneMsg{winPath: winPath}
	}
}

// Editing run-selector config.conf ------------------------------------------

func (m *Model) editExtra() tea.Cmd {
	app, ok := m.selectedApp()
	if !ok {
		return nil
	}
	key := app.Basename()
	if key == "" {
		key = app.Name
	}
	confPath := m.opts.Paths.RunSelectorConf
	text, err := os.ReadFile(confPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return m.setToast("无法读取 config.conf："+firstLine(err.Error()), ToastErr)
	}
	if !config.HasRule(m.rules, key) {
		newText := config.UpsertRunConf(string(text), key, "")
		if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
			return m.setToast("无法写入 config.conf："+firstLine(err.Error()), ToastErr)
		}
		if err := os.WriteFile(confPath, []byte(newText), 0o644); err != nil {
			return m.setToast("无法写入 config.conf："+firstLine(err.Error()), ToastErr)
		}
		m.rules = config.ParseRunConf(newText)
		m.reapplyExtras()
	}
	cmd := proc.Command("", m.opts.Editor, confPath)
	return m.opts.ExecProcess(cmd, func(err error) tea.Msg {
		return editorDoneMsg{err: err, key: key}
	})
}

// Bookmarks ------------------------------------------------------------------

// bookmarkPath appends path to dirs.conf and reports the result.
func (m *Model) bookmarkPath(path string) tea.Cmd {
	path = filepath.Clean(path)
	added, err := config.AppendBookmarkFile(m.opts.Paths.DirSelectorConf, m.opts.Paths.Home, "", path)
	if err != nil {
		return m.setToast("收藏失败："+firstLine(err.Error()), ToastErr)
	}
	m.reloadBookmarks()
	m.clampCursor()
	m.refreshPreview()
	name := config.BookmarkName(path)
	if added {
		return m.setToast("已收藏 "+name, ToastOK)
	}
	return m.setToast("已在书签中："+name, ToastInfo)
}

// bookmarkCurrent bookmarks the current directory. In Places it bookmarks the
// selected place instead.
func (m *Model) bookmarkCurrent() tea.Cmd {
	if m.view == ViewApps {
		return m.setToast("启动台不支持收藏目录", ToastInfo)
	}
	path := m.dir
	if m.view == ViewPlaces {
		if p, ok := m.selectedPlace(); ok {
			path = p.Path
		}
	}
	return m.bookmarkPath(path)
}

// bookmarkTarget bookmarks what the user is pointing at: the selected directory
// row in Files view, the selected place in Places view, and otherwise the
// current directory. Ctrl+B, the footer hint and the context menu all share it
// so "收藏" never silently targets a different directory than the one clicked.
func (m *Model) bookmarkTarget() tea.Cmd {
	if m.view == ViewFiles {
		if e, ok := m.selectedEntry(); ok && e.IsDir && !e.IsParent {
			return m.bookmarkPath(e.Path)
		}
	}
	return m.bookmarkCurrent()
}

func (m *Model) requestDeleteBookmark() tea.Cmd {
	p, ok := m.selectedPlace()
	if !ok {
		return nil
	}
	if p.Group != places.GroupBookmark {
		return m.setToast("只有书签可以删除（d）", ToastInfo)
	}
	m.cancelPointerDrag()
	m.confirm = &confirmState{bookmark: bookmarkRef{Name: p.Name, Path: p.Path}}
	return nil
}

func (m *Model) confirmDelete(yes bool) tea.Cmd {
	cs := m.confirm
	m.confirm = nil
	if !yes || cs == nil {
		return nil
	}
	removed, err := config.RemoveBookmarkFile(m.opts.Paths.DirSelectorConf, m.opts.Paths.Home, config.Bookmark{
		Name: cs.bookmark.Name,
		Path: cs.bookmark.Path,
	})
	if err != nil {
		return m.setToast("删除失败："+firstLine(err.Error()), ToastErr)
	}
	m.reloadBookmarks()
	m.clampCursor()
	m.refreshPreview()
	if removed {
		return m.setToast("已删除书签 "+cs.bookmark.Name, ToastOK)
	}
	return m.setToast("书签不存在", ToastInfo)
}

// Preview button actions -----------------------------------------------------

// runHint executes a clickable footer hint by its action id (same action as
// the corresponding key).
func (m *Model) runHint(act string) tea.Cmd {
	switch act {
	case "default":
		return m.defaultAction()
	case "explorer":
		return m.globalExplorer()
	case "edit":
		return m.editExtra()
	case "help":
		m.openHelp()
		return nil
	case "exe":
		return m.toggleShowWinExe()
	case "refresh":
		return m.refresh()
	case "esc":
		return m.handleEsc()
	case "bookmark":
		return m.bookmarkTarget()
	case "bookmark-dir":
		return m.bookmarkTarget()
	case "delete":
		return m.requestDeleteBookmark()
	case "openwin":
		return m.openWithWindows()
	case "copywin":
		return m.copyPath(true)
	case "copywsl":
		return m.copyPath(false)
	case "back":
		return m.backspaceAction()
	case "hidden":
		return m.toggleHidden()
	case "close-help":
		m.closeHelp()
		return nil
	case "tab":
		m.closeHelp()
		return m.switchView(1)
	case "quit":
		return m.quit()
	}
	return nil
}

func (m *Model) runButton(id string) tea.Cmd {
	switch id {
	case "app:start":
		return m.launchSelected()
	case "app:reveal":
		return m.globalExplorer()
	case "app:edit":
		return m.editExtra()
	case "place:enter":
		return m.enterSelectedPlace()
	case "place:explorer":
		return m.globalExplorer()
	case "place:bookmark":
		return m.bookmarkCurrent()
	case "file:explorer":
		return m.globalExplorer()
	case "file:openwin":
		return m.openWithWindows()
	case "file:copy":
		return m.copyPath(true)
	case "file:copywsl":
		return m.copyPath(false)
	case "confirm:yes":
		return m.confirmDelete(true)
	case "confirm:no":
		m.confirm = nil
		return nil
	}
	return nil
}

func (m *Model) toggleAppFilterID(kind string) tea.Cmd {
	switch kind {
	case "appfilter:linux":
		return m.toggleAppFilter(AppFilterLinux)
	case "appfilter:windows":
		return m.toggleAppFilter(AppFilterWindows)
	case "appfilter:cli":
		return m.toggleAppFilter(AppFilterCLI)
	case "appfilter:gui":
		return m.toggleAppFilter(AppFilterGUI)
	case "appfilter:exe":
		return m.toggleShowWinExe()
	default:
		return m.toggleAppFilter(AppFilterAll)
	}
}

func (m *Model) togglePlaceFilterID(kind string) tea.Cmd {
	switch kind {
	case "placefilter:bookmarks":
		return m.togglePlaceFilter(PlaceFilterBookmarks)
	case "placefilter:recent":
		return m.togglePlaceFilter(PlaceFilterRecent)
	case "placefilter:drives":
		return m.togglePlaceFilter(PlaceFilterDrives)
	default:
		return m.togglePlaceFilter(PlaceFilterAll)
	}
}

// countLabel helpers ---------------------------------------------------------

func (m *Model) appCountLabel() string {
	exe := 0
	for _, a := range m.apps {
		if a.WinExe {
			exe++
		}
	}
	visible := len(m.apps)
	label := fmt.Sprintf("%d 个程序", visible)
	if exe > 0 {
		if m.showWinExe {
			label = fmt.Sprintf("%d 个程序（含 %d 个 exe）", visible, exe)
		} else {
			label = fmt.Sprintf("%d 个程序（%d 个 exe 已隐藏，按 X 显示）", visible-exe, exe)
		}
	}
	if m.appCacheAt.IsZero() {
		return label + " · 无缓存"
	}
	return label + " · 缓存 " + formatAgoShort(m.appCacheAt, m.now())
}

func (m *Model) placeCountLabel() string {
	return fmt.Sprintf("%d 个书签 · %d 个最近 · %d 个盘符", len(m.bookmarks), len(m.recent), len(m.drives))
}

func (m *Model) fileCountLabel() string {
	items := m.visibleFiles()
	n := len(items)
	if len(items) > 0 && items[0].IsParent {
		n--
	}
	hidden := "关"
	if m.showHidden {
		hidden = "开"
	}
	return fmt.Sprintf("%d 项 · 隐藏文件：%s", n, hidden)
}
