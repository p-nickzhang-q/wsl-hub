// Package ui implements the Bubble Tea model, rendering, mouse hit testing
// and key handling for wsl-hub.
package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/config"
	"wsl-hub/internal/execx"
	"wsl-hub/internal/files"
	"wsl-hub/internal/format"
	"wsl-hub/internal/places"
	"wsl-hub/internal/proc"
	"wsl-hub/internal/win"
)

// Options wires the model's dependencies. Zero values pick production
// defaults; tests override Runner, StartBackground, ExecProcess, Now, etc.
type Options struct {
	Paths           config.Paths
	Runner          execx.Runner
	Win             *win.Client
	Scanner         *apps.Scanner
	Now             func() time.Time
	StartBackground func(argv []string, dir, logFile string) (<-chan error, error)
	ExecProcess     func(cmd *exec.Cmd, cb func(error) tea.Msg) tea.Cmd

	Editor      string
	NoMouse     bool
	CwdFile     string
	InitialDir  string
	InitialView View
	Distro      string
}

func (o *Options) normalize() {
	if o.Paths.Home == "" {
		o.Paths = config.DefaultPaths()
	}
	if o.Runner == nil {
		o.Runner = execx.Real{}
	}
	if o.Win == nil {
		o.Win = win.NewClient(o.Runner)
	}
	if o.Win.Runner == nil {
		o.Win.Runner = o.Runner
	}
	if o.Win.Root == "" {
		o.Win.Root = "/"
	}
	if o.Scanner == nil {
		o.Scanner = apps.NewScanner(o.Paths, o.Win)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.StartBackground == nil {
		o.StartBackground = proc.StartBackground
	}
	if o.ExecProcess == nil {
		o.ExecProcess = func(cmd *exec.Cmd, cb func(error) tea.Msg) tea.Cmd {
			return tea.ExecProcess(cmd, cb)
		}
	}
	if o.Editor == "" {
		o.Editor = os.Getenv("VISUAL")
		if o.Editor == "" {
			o.Editor = os.Getenv("EDITOR")
		}
		if o.Editor == "" {
			o.Editor = "vi"
		}
	}
	if o.Distro == "" {
		o.Distro = win.DistroLabel()
	}
}

// Model is the Bubble Tea model for wsl-hub.
type Model struct {
	opts         Options
	width        int
	height       int
	view         View
	help         bool
	helpPrev     View
	filterMode   bool
	queries      [3]string
	appFilter    AppFilter
	placeFilter  PlaceFilter
	showHidden   bool
	mouseEnabled bool

	apps        []apps.App
	usage       apps.UsageStore
	rules       []config.ExtraRule
	appScanning bool
	appCacheAt  time.Time

	bookmarks    []config.Bookmark
	recentZox    []places.RecentItem
	recent       []places.RecentItem
	drives       []places.Place
	visits       places.Visits
	statsCache   map[string]files.DirStats
	pathWinCache map[string]string

	dir           string
	dirWin        string
	entries       []files.Entry
	fileErr       error
	preview       files.Preview
	previewKey    string
	previewScroll int

	cursor [3]int
	scroll [3]int

	confirm *confirmState
	toast   *toastState
	toasts  int

	lastClick  clickInfo
	frame      *Frame
	finalized  bool
	quitCalled bool
}

// NewModel builds the model and performs the local (fast) initial reads:
// bookmarks, visits, usage, app cache, initial directory listing. Slow work
// (app scan, zoxide) is started from Init as tea.Cmds.
func NewModel(opts Options) *Model {
	opts.normalize()
	m := &Model{
		opts:         opts,
		width:        80,
		height:       24,
		view:         opts.InitialView,
		mouseEnabled: !opts.NoMouse,
		statsCache:   map[string]files.DirStats{},
		pathWinCache: map[string]string{},
	}
	if m.view < ViewApps || m.view > ViewFiles {
		m.view = ViewApps
	}
	m.loadRules()
	m.reloadBookmarks()
	m.visits = places.LoadVisits(m.cachePath(places.VisitsFileName))
	m.usage = apps.LoadUsage(m.cachePath(apps.UsageFileName))
	m.drives = places.Drives(m.opts.Win.MountRoot())

	dir := opts.InitialDir
	if dir == "" {
		if wd, err := os.Getwd(); err == nil {
			dir = wd
		}
	}
	if dir == "" {
		dir = m.opts.Paths.Home
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	m.dir = dir
	m.reloadFiles(false)
	m.updateDirWin()

	if c, err := apps.LoadCache(m.cachePath(apps.CacheFileName)); err == nil && c != nil {
		m.apps = apps.ApplyExtras(c.Apps, m.rules)
		m.appCacheAt = c.ScannedAt
		m.appScanning = !c.Fresh(m.now())
	} else {
		m.appScanning = true
	}
	m.rebuildRecent()
	m.clampCursor()
	m.refreshPreview()
	return m
}

// Init starts background app scanning (when cache missing/stale) and the
// zoxide recent-directory query.
func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.appScanning {
		cmds = append(cmds, m.scanAppsCmd(false))
	}
	cmds = append(cmds, m.loadRecentCmd())
	return tea.Batch(cmds...)
}

// Option accessors for tests -------------------------------------------------

func (m *Model) now() time.Time { return m.opts.Now() }

func (m *Model) cachePath(name string) string {
	return filepath.Join(m.opts.Paths.CacheDir, name)
}

// Query returns the active view's filter text.
func (m *Model) Query() string { return m.queries[m.view] }

// ViewName returns the active view.
func (m *Model) ViewName() View { return m.view }

// Dir returns the current directory shown in the Files view.
func (m *Model) Dir() string { return m.dir }

// SetSize sets the terminal size (used by WindowSizeMsg and tests).
func (m *Model) SetSize(w, h int) {
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	m.width, m.height = w, h
	m.frame = nil
}

// frameData returns the frame for the current model state, building one if
// none has been rendered yet.
func (m *Model) frameData() *Frame {
	if m.frame != nil && m.frame.W == m.width && m.frame.H == m.height {
		return m.frame
	}
	return BuildFrame(m)
}

// buildListLines and related helpers ---------------------------------------

type lineKind int

const (
	lineGroup lineKind = iota
	lineItem
	lineSkeleton
)

type listLine struct {
	kind lineKind
	text string
	item int // index into the filtered items (lineItem only)
}

// visibleApps returns the filtered, frecency-sorted app list.
func (m *Model) visibleApps() []apps.App {
	sorted := apps.SortApps(m.apps, m.usage, m.now())
	q := strings.ToLower(strings.TrimSpace(m.Query()))
	out := make([]apps.App, 0, len(sorted))
	for _, a := range sorted {
		switch m.appFilter {
		case AppFilterLinux:
			if a.Kind != apps.KindLinux {
				continue
			}
		case AppFilterWindows:
			if a.Kind != apps.KindWindows {
				continue
			}
		case AppFilterCLI:
			if a.Type != apps.TypeCLI {
				continue
			}
		case AppFilterGUI:
			if a.Type != apps.TypeGUI {
				continue
			}
		}
		if q != "" && !appMatches(a, q) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func appMatches(a apps.App, q string) bool {
	for _, s := range []string{a.Name, a.Command, a.WinPath, a.Source, a.ExecRaw, a.ExtraArgs} {
		if s != "" && strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

// visiblePlaces returns the filtered Places list.
func (m *Model) visiblePlaces() []places.Place {
	var gf *places.Group
	switch m.placeFilter {
	case PlaceFilterBookmarks:
		g := places.GroupBookmark
		gf = &g
	case PlaceFilterRecent:
		g := places.GroupRecent
		gf = &g
	case PlaceFilterDrives:
		g := places.GroupDrive
		gf = &g
	}
	return places.Build(m.bookmarks, m.recent, m.drives, gf, m.Query(), func(t time.Time) string {
		return format.Ago(t, m.now())
	})
}

// visibleFiles returns the filtered directory entries.
func (m *Model) visibleFiles() []files.Entry {
	return files.Filter(m.entries, m.Query())
}

func (m *Model) itemCount(v View) int {
	switch v {
	case ViewApps:
		return len(m.visibleApps())
	case ViewPlaces:
		return len(m.visiblePlaces())
	default:
		return len(m.visibleFiles())
	}
}

// clampCursor keeps the active view's cursor and scroll valid.
func (m *Model) clampCursor() {
	for _, v := range []View{ViewApps, ViewPlaces, ViewFiles} {
		n := m.itemCount(v)
		if n <= 0 {
			m.cursor[v] = 0
			m.scroll[v] = 0
			continue
		}
		if m.cursor[v] < 0 {
			m.cursor[v] = 0
		}
		if m.cursor[v] >= n {
			m.cursor[v] = n - 1
		}
		if m.scroll[v] < 0 {
			m.scroll[v] = 0
		}
	}
}

func (m *Model) selectedApp() (apps.App, bool) {
	list := m.visibleApps()
	if len(list) == 0 {
		return apps.App{}, false
	}
	i := clampInt(m.cursor[ViewApps], 0, len(list)-1)
	return list[i], true
}

func (m *Model) selectedPlace() (places.Place, bool) {
	list := m.visiblePlaces()
	if len(list) == 0 {
		return places.Place{}, false
	}
	i := clampInt(m.cursor[ViewPlaces], 0, len(list)-1)
	return list[i], true
}

func (m *Model) selectedEntry() (files.Entry, bool) {
	list := m.visibleFiles()
	if len(list) == 0 {
		return files.Entry{}, false
	}
	i := clampInt(m.cursor[ViewFiles], 0, len(list)-1)
	return list[i], true
}

// buildListLines converts the active view's data into display lines.
func (m *Model) buildListLines(v View) []listLine {
	switch v {
	case ViewApps:
		return m.buildAppLines()
	case ViewPlaces:
		return m.buildPlaceLines()
	default:
		return m.buildFileLines()
	}
}

func (m *Model) buildAppLines() []listLine {
	items := m.visibleApps()
	if m.appScanning && len(m.apps) == 0 {
		lines := []listLine{{kind: lineGroup, text: "正在扫描程序（Linux .desktop / bin · Windows 开始菜单 / PATH）…"}}
		for i := 0; i < 4; i++ {
			lines = append(lines, listLine{kind: lineSkeleton, text: "▓▓▓▓▓▓▓▓░░░░░░░░░░░░"})
		}
		return lines
	}
	if len(items) == 0 {
		text := "没有匹配的程序"
		if len(m.apps) == 0 {
			text = "没有发现可启动的程序"
		}
		return []listLine{{kind: lineGroup, text: text}}
	}
	now := m.now()
	var used, rest []int
	for i, a := range items {
		if e := m.usage[a.UsageKey()]; e.Count > 0 {
			_ = now
			used = append(used, i)
		} else {
			rest = append(rest, i)
		}
	}
	var lines []listLine
	if len(used) > 0 {
		lines = append(lines, listLine{kind: lineGroup, text: fmt.Sprintf("常用 · %d 项", len(used))})
		for _, i := range used {
			lines = append(lines, listLine{kind: lineItem, item: i})
		}
		if len(rest) > 0 {
			label := "全部来源"
			if m.appFilter != AppFilterAll {
				label = m.appFilter.Label()
			}
			lines = append(lines, listLine{kind: lineGroup, text: fmt.Sprintf("%s · %d 项", label, len(rest))})
			for _, i := range rest {
				lines = append(lines, listLine{kind: lineItem, item: i})
			}
		}
		return lines
	}
	label := "全部来源"
	if m.appFilter != AppFilterAll {
		label = m.appFilter.Label()
	}
	lines = append(lines, listLine{kind: lineGroup, text: fmt.Sprintf("%s · %d 项", label, len(items))})
	for i := range items {
		lines = append(lines, listLine{kind: lineItem, item: i})
	}
	return lines
}

func (m *Model) buildPlaceLines() []listLine {
	items := m.visiblePlaces()
	if len(items) == 0 {
		text := "没有匹配的目录"
		if strings.TrimSpace(m.Query()) == "" && m.placeFilter == PlaceFilterAll {
			text = "还没有书签 / 最近访问 / 盘符 · 在文件视图按 b 收藏目录"
		}
		return []listLine{{kind: lineGroup, text: text}}
	}
	headers := map[places.Group]string{
		places.GroupBookmark: "书签 · ~/.config/dir-selector/dirs.conf",
		places.GroupRecent:   "最近 · zoxide / 内置访问记录",
		places.GroupDrive:    "Windows 盘符 · 由 /mnt 自动发现",
	}
	var lines []listLine
	lastGroup := places.Group(-1)
	for i, p := range items {
		if p.Group != lastGroup {
			lines = append(lines, listLine{kind: lineGroup, text: headers[p.Group]})
			lastGroup = p.Group
		}
		lines = append(lines, listLine{kind: lineItem, item: i})
	}
	return lines
}

func (m *Model) buildFileLines() []listLine {
	items := m.visibleFiles()
	if len(items) == 0 {
		if m.fileErr != nil {
			return []listLine{{kind: lineGroup, text: "无法读取目录：" + m.fileErr.Error()}}
		}
		if m.Query() != "" {
			return []listLine{{kind: lineGroup, text: "没有匹配的条目"}}
		}
		return []listLine{{kind: lineGroup, text: "此目录为空"}}
	}
	lines := make([]listLine, 0, len(items))
	for i := range items {
		lines = append(lines, listLine{kind: lineItem, item: i})
	}
	return lines
}

// itemKey returns a stable identity string for double-click detection.
func (m *Model) itemKey(v View, index int) string {
	switch v {
	case ViewApps:
		items := m.visibleApps()
		if index >= 0 && index < len(items) {
			return "app:" + items[index].ID
		}
	case ViewPlaces:
		items := m.visiblePlaces()
		if index >= 0 && index < len(items) {
			return "place:" + items[index].Path
		}
	case ViewFiles:
		items := m.visibleFiles()
		if index >= 0 && index < len(items) {
			return "file:" + items[index].Path
		}
	}
	return ""
}

// selectionKey returns a key describing the current selection for preview
// caching.
func (m *Model) selectionKey() string {
	switch m.view {
	case ViewApps:
		if a, ok := m.selectedApp(); ok {
			return "app:" + a.ID
		}
	case ViewPlaces:
		if p, ok := m.selectedPlace(); ok {
			return "place:" + p.Path
		}
	case ViewFiles:
		if e, ok := m.selectedEntry(); ok {
			return "file:" + e.Path
		}
	}
	return "none"
}

// refreshPreview recomputes the cached preview when the selection changed.
func (m *Model) refreshPreview() {
	key := m.selectionKey()
	if key != m.previewKey {
		m.preview = m.computePreview()
		m.previewKey = key
		m.previewScroll = 0
	}
}

func (m *Model) computePreview() files.Preview {
	switch m.view {
	case ViewPlaces:
		p, ok := m.selectedPlace()
		if !ok {
			return files.Preview{Kind: files.PreviewEmpty, Message: "未选择目录"}
		}
		return m.dirPreview(p.Path, filepath.Base(p.Path), false)
	case ViewFiles:
		e, ok := m.selectedEntry()
		if !ok {
			return files.Preview{Kind: files.PreviewEmpty, Message: "未选择条目"}
		}
		if e.IsParent {
			p := m.dirPreview(e.Path, "..", true)
			return p
		}
		if e.IsDir {
			return m.dirPreview(e.Path, e.Name, false)
		}
		return files.PreviewEntry(e)
	}
	return files.Preview{}
}

func (m *Model) dirPreview(path, name string, parent bool) files.Preview {
	st, ok := m.statsCache[path]
	if !ok {
		st = files.StatDir(path, files.MaxDirTop)
		m.statsCache[path] = st
	}
	info, err := os.Stat(path)
	if err != nil {
		return files.Preview{Kind: files.PreviewError, Path: path, Name: name, Message: err.Error()}
	}
	p := files.Preview{
		Kind:     files.PreviewDir,
		Path:     path,
		Name:     name,
		IsDir:    true,
		IsParent: parent,
		Size:     info.Size(),
		ModTime:  info.ModTime(),
		Mode:     info.Mode().String(),
		Dir:      st,
	}
	if st.Err != nil {
		p.Kind = files.PreviewError
		p.Message = st.Err.Error()
	}
	return p
}

func (m *Model) rebuildRecent() {
	m.recent = places.MergeRecent(m.recentZox, m.visits, 15)
}

func (m *Model) reloadBookmarks() {
	list, err := config.ReadDirsConf(m.opts.Paths.DirSelectorConf, m.opts.Paths.Home)
	if err != nil {
		list = nil
	}
	m.bookmarks = list
}

func (m *Model) loadRules() {
	data, err := os.ReadFile(m.opts.Paths.RunSelectorConf)
	if err != nil {
		m.rules = nil
		return
	}
	m.rules = config.ParseRunConf(string(data))
}

func (m *Model) reapplyExtras() {
	m.apps = apps.ApplyExtras(m.apps, m.rules)
	m.refreshPreview()
}

func (m *Model) updateDirWin() {
	m.dirWin = m.winPathOf(m.dir)
}

// winPathOf converts a WSL path to a Windows path and caches the result for
// the lifetime of the process (render must never spawn subprocesses).
func (m *Model) winPathOf(path string) string {
	if path == "" {
		return ""
	}
	if w, ok := m.pathWinCache[path]; ok {
		return w
	}
	if w, ok := win.MountToDrive(path); ok {
		m.pathWinCache[path] = w
		return w
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	w, err := m.opts.Win.WinPath(ctx, path)
	if err != nil {
		w = ""
	}
	m.pathWinCache[path] = w
	return w
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.SetSize(msg.Width, msg.Height)
		return m, nil
	case tea.MouseMsg:
		return m.handleMouse(msg)
	case tea.KeyMsg:
		return m.handleKey(msg)
	case appsScannedMsg:
		m.appScanning = false
		if msg.err == nil {
			m.apps = apps.ApplyExtras(msg.apps, m.rules)
			m.appCacheAt = msg.at
			m.clampCursor()
			m.refreshPreview()
			if msg.manual {
				return m, m.setToast(fmt.Sprintf("已刷新：%d 个程序", len(m.apps)), ToastOK)
			}
		}
		return m, nil
	case recentLoadedMsg:
		m.recentZox = msg.items
		m.rebuildRecent()
		m.clampCursor()
		m.refreshPreview()
		return m, nil
	case toastExpireMsg:
		if m.toast != nil && m.toast.id == msg.id {
			m.toast = nil
		}
		return m, nil
	case launchResultMsg:
		if msg.err != nil {
			text := fmt.Sprintf("启动 %s 失败：%s", msg.name, firstLine(msg.err.Error()))
			if msg.logTail != "" {
				text += " · 日志：" + msg.logTail
			}
			return m, m.setToast(text, ToastErr)
		}
		return m, m.setToast("已启动 "+msg.name, ToastOK)
	case cliExitMsg:
		kind := ToastOK
		if proc.ExitCode(msg.err) != 0 {
			kind = ToastErr
		}
		return m, m.setToast(proc.DescribeExit(msg.name, msg.err), kind)
	case editorDoneMsg:
		if msg.err != nil {
			return m, m.setToast("编辑器退出异常："+firstLine(msg.err.Error()), ToastErr)
		}
		m.loadRules()
		m.reapplyExtras()
		return m, m.setToast("已重新加载启动参数", ToastOK)
	case explorerDoneMsg:
		if msg.err != nil {
			return m, m.setToast("无法打开资源管理器："+firstLine(msg.err.Error()), ToastErr)
		}
		return m, m.setToast("已在 Windows 资源管理器打开", ToastOK)
	case clipboardDoneMsg:
		if msg.err != nil {
			return m, m.setToast("复制失败："+firstLine(msg.err.Error()), ToastErr)
		}
		label := "WSL"
		if msg.winPath {
			label = "Windows"
		}
		return m, m.setToast("已复制 "+label+" 路径到剪贴板", ToastOK)
	case openDefaultMsg:
		if msg.err != nil {
			return m, m.setToast("Windows 打开失败："+firstLine(msg.err.Error()), ToastErr)
		}
		return m, m.setToast("已用 Windows 默认程序打开 "+msg.name, ToastOK)
	default:
		if ctrlEnterFromMsg(msg) {
			return m, m.globalExplorer()
		}
		return m, nil
	}
}

// ctrlEnterFromMsg recognises Ctrl+Enter. Bubble Tea v1 maps Alt+Enter to
// KeyEnter with Alt=true, and kitty/xterm modifyOtherKeys sequences arrive as
// unknown CSI messages; both are treated as Ctrl+Enter.
func ctrlEnterFromMsg(msg tea.Msg) bool {
	if k, ok := msg.(tea.KeyMsg); ok {
		return k.Type == tea.KeyEnter && k.Alt
	}
	if s, ok := msg.(fmt.Stringer); ok {
		if raw, ok := ParseUnknownCSI(s.String()); ok {
			switch raw {
			case "\x1b[13;5u", "\x1b[13;5~", "\x1b[27;5;13~", "\x1b[27;5;13u":
				return true
			}
		}
	}
	return false
}

// ParseUnknownCSI decodes Bubble Tea's unknownCSI debug string
// "?CSI[49 51 59 53 117]?" back into the raw escape sequence.
func ParseUnknownCSI(s string) (string, bool) {
	const prefix = "?CSI["
	const suffix = "]?"
	if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, suffix) {
		return "", false
	}
	body := s[len(prefix) : len(s)-len(suffix)]
	fields := strings.Fields(body)
	if len(fields) == 0 {
		return "", false
	}
	bs := make([]byte, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || n > 255 {
			return "", false
		}
		bs = append(bs, byte(n))
	}
	return "\x1b[" + string(bs), true
}

func (m *Model) setToast(text string, kind ToastKind) tea.Cmd {
	m.toasts++
	ttl := 3 * time.Second
	if kind == ToastErr {
		ttl = 6 * time.Second
	}
	id := m.toasts
	m.toast = &toastState{id: id, text: text, kind: kind, expires: m.now().Add(ttl)}
	return tea.Tick(ttl, func(time.Time) tea.Msg { return toastExpireMsg{id: id} })
}

// Key handling ---------------------------------------------------------------

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.confirm != nil {
		switch {
		case msg.Type == tea.KeyEsc:
			m.confirm = nil
			return m, nil
		case msg.Type == tea.KeyEnter:
			return m, m.confirmDelete(true)
		case msg.Type == tea.KeyRunes && len(msg.Runes) == 1:
			switch strings.ToLower(string(msg.Runes[0])) {
			case "y":
				return m, m.confirmDelete(true)
			case "n":
				m.confirm = nil
				return m, nil
			}
		}
		return m, nil
	}
	if m.help {
		return m.handleHelpKey(msg)
	}
	if msg.Type == tea.KeyEnter && msg.Alt {
		return m, m.globalExplorer()
	}
	if m.filterMode {
		return m.handleFilterKey(msg)
	}
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, m.quit()
	case tea.KeyEsc:
		return m, m.handleEsc()
	case tea.KeyEnter:
		return m, m.defaultAction()
	case tea.KeyTab:
		return m, m.switchView(1)
	case tea.KeyShiftTab:
		return m, m.switchView(-1)
	case tea.KeyBackspace:
		if m.Query() != "" {
			q := []rune(m.Query())
			m.queries[m.view] = string(q[:len(q)-1])
			m.onFilterChanged()
			return m, nil
		}
		if m.view == ViewFiles {
			return m, m.goParent()
		}
		return m, nil
	case tea.KeyUp:
		m.moveCursor(-1)
		return m, nil
	case tea.KeyDown:
		m.moveCursor(1)
		return m, nil
	case tea.KeyLeft:
		return m, m.navLeft()
	case tea.KeyRight:
		return m, m.defaultAction()
	case tea.KeyPgUp:
		m.moveCursor(-m.pageSize())
		return m, nil
	case tea.KeyPgDown:
		m.moveCursor(m.pageSize())
		return m, nil
	case tea.KeyHome:
		m.setCursor(0)
		return m, nil
	case tea.KeyEnd:
		m.setCursor(-1)
		return m, nil
	case tea.KeySpace:
		m.queries[m.view] += " "
		m.onFilterChanged()
		return m, nil
	case tea.KeyRunes:
		if len(msg.Runes) != 1 {
			m.queries[m.view] += string(msg.Runes)
			m.onFilterChanged()
			return m, nil
		}
		return m.handleRune(msg.Runes[0])
	}
	return m, nil
}

func (m *Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.closeHelp()
		return m, nil
	case tea.KeyTab:
		m.closeHelp()
		return m, m.switchView(1)
	case tea.KeyShiftTab:
		m.closeHelp()
		return m, m.switchView(-1)
	case tea.KeyCtrlC:
		return m, m.quit()
	case tea.KeyRunes:
		if len(msg.Runes) == 1 {
			switch msg.Runes[0] {
			case '?':
				m.closeHelp()
				return m, nil
			case 'q':
				return m, m.quit()
			case '1':
				return m, m.setView(ViewApps)
			case '2':
				return m, m.setView(ViewPlaces)
			case '3':
				return m, m.setView(ViewFiles)
			}
		}
	}
	return m, nil
}

func (m *Model) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, m.quit()
	case tea.KeyEsc:
		m.queries[m.view] = ""
		m.filterMode = false
		m.onFilterChanged()
		return m, nil
	case tea.KeyEnter:
		m.filterMode = false
		return m, nil
	case tea.KeyBackspace:
		q := []rune(m.queries[m.view])
		if len(q) > 0 {
			m.queries[m.view] = string(q[:len(q)-1])
			m.onFilterChanged()
		}
		return m, nil
	case tea.KeyTab:
		m.filterMode = false
		return m, m.switchView(1)
	case tea.KeyShiftTab:
		m.filterMode = false
		return m, m.switchView(-1)
	case tea.KeyUp:
		m.moveCursor(-1)
		return m, nil
	case tea.KeyDown:
		m.moveCursor(1)
		return m, nil
	case tea.KeySpace:
		m.queries[m.view] += " "
		m.onFilterChanged()
		return m, nil
	case tea.KeyRunes:
		m.queries[m.view] += string(msg.Runes)
		m.onFilterChanged()
		return m, nil
	}
	return m, nil
}

func (m *Model) handleRune(r rune) (tea.Model, tea.Cmd) {
	switch r {
	case 'q':
		return m, m.quit()
	case '?':
		m.openHelp()
		return m, nil
	case '/':
		m.filterMode = true
		return m, nil
	case '1':
		return m, m.setView(ViewApps)
	case '2':
		return m, m.setView(ViewPlaces)
	case '3':
		return m, m.setView(ViewFiles)
	case 'j':
		m.moveCursor(1)
		return m, nil
	case 'k':
		m.moveCursor(-1)
		return m, nil
	case 'g':
		m.setCursor(0)
		return m, nil
	case 'G':
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterGUI)
		}
		m.setCursor(-1)
		return m, nil
	case 'h':
		return m, m.navLeft()
	case 'l':
		return m, m.defaultAction()
	case 'r':
		return m, m.refresh()
	case 'y':
		return m, m.copyPath(false)
	case 'Y':
		return m, m.copyPath(true)
	case 'e':
		if m.view == ViewApps {
			return m, m.editExtra()
		}
		return m, nil
	case 'b':
		return m, m.bookmarkCurrent()
	case 'd':
		if m.view == ViewPlaces {
			return m, m.requestDeleteBookmark()
		}
		return m, nil
	case 'w':
		if m.view == ViewFiles {
			return m, m.openWithWindows()
		}
		return m, nil
	case '.':
		if m.view == ViewFiles {
			m.showHidden = !m.showHidden
			_ = m.reloadFiles(true)
			state := "关"
			if m.showHidden {
				state = "开"
			}
			return m, m.setToast("隐藏文件："+state, ToastInfo)
		}
		return m, nil
	case 'L':
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterLinux)
		}
	case 'W':
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterWindows)
		}
	case 'C':
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterCLI)
		}
	}
	if unicode.IsPrint(r) && !unicode.IsSpace(r) {
		m.queries[m.view] += string(r)
		m.onFilterChanged()
	}
	return m, nil
}

func (m *Model) handleEsc() tea.Cmd {
	if m.Query() != "" {
		m.queries[m.view] = ""
		m.onFilterChanged()
	}
	return nil
}

// State transitions ----------------------------------------------------------

func (m *Model) pageSize() int {
	g := computeGeometry(m.width, m.height, m.view, m.help)
	if g.MainH > 2 {
		return g.MainH - 2
	}
	return 1
}

func (m *Model) moveCursor(delta int) {
	n := m.itemCount(m.view)
	if n <= 0 {
		return
	}
	m.cursor[m.view] = clampInt(m.cursor[m.view]+delta, 0, n-1)
	m.refreshPreview()
}

func (m *Model) setCursor(idx int) {
	n := m.itemCount(m.view)
	if n <= 0 {
		return
	}
	if idx < 0 {
		idx = n - 1
	}
	m.cursor[m.view] = clampInt(idx, 0, n-1)
	m.refreshPreview()
}

func (m *Model) onFilterChanged() {
	m.cursor[m.view] = 0
	m.scroll[m.view] = 0
	m.clampCursor()
	m.refreshPreview()
}

func (m *Model) onViewChanged() {
	m.filterMode = false
	m.clampCursor()
	m.refreshPreview()
}

func (m *Model) setView(v View) tea.Cmd {
	m.help = false
	m.filterMode = false
	m.view = v
	m.clampCursor()
	m.refreshPreview()
	return nil
}

func (m *Model) switchView(delta int) tea.Cmd {
	next := (int(m.view) + delta + 3) % 3
	return m.setView(View(next))
}

func (m *Model) openHelp() {
	m.helpPrev = m.view
	m.help = true
	m.filterMode = false
}

func (m *Model) closeHelp() {
	m.help = false
	m.view = m.helpPrev
	m.clampCursor()
	m.refreshPreview()
}

func (m *Model) toggleAppFilter(f AppFilter) tea.Cmd {
	if m.appFilter == f {
		m.appFilter = AppFilterAll
	} else {
		m.appFilter = f
	}
	m.cursor[ViewApps] = 0
	m.scroll[ViewApps] = 0
	m.clampCursor()
	m.refreshPreview()
	return nil
}

func (m *Model) togglePlaceFilter(f PlaceFilter) tea.Cmd {
	if m.placeFilter == f {
		m.placeFilter = PlaceFilterAll
	} else {
		m.placeFilter = f
	}
	m.cursor[ViewPlaces] = 0
	m.scroll[ViewPlaces] = 0
	m.clampCursor()
	m.refreshPreview()
	return nil
}

func (m *Model) navLeft() tea.Cmd {
	if m.view == ViewFiles {
		return m.goParent()
	}
	return nil
}

// quit exits the TUI after persisting the cwd file, usage and visits.
func (m *Model) quit() tea.Cmd {
	m.quitCalled = true
	m.Finalize()
	return tea.Quit
}

// Finalize writes --cwd-file, usage and visits. It is idempotent and is also
// called from main after the program exits.
func (m *Model) Finalize() {
	if m.finalized {
		return
	}
	m.finalized = true
	if m.opts.CwdFile != "" {
		dir := m.dir
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		_ = os.MkdirAll(filepath.Dir(m.opts.CwdFile), 0o755)
		_ = os.WriteFile(m.opts.CwdFile, []byte(dir+"\n"), 0o644)
	}
	_ = apps.SaveUsage(m.cachePath(apps.UsageFileName), m.usage)
	_ = places.SaveVisits(m.cachePath(places.VisitsFileName), m.visits)
}

// FirstLine trims an error message to its first line for toasts.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
