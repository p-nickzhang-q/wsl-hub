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
	MouseMotion string // "all" (default) or "cell"
	// Sixel enables the full-screen sixel image viewer: Enter on an image
	// in the Files view runs `wh --sixel-view <path>` instead of handing the
	// file to the Windows default program. Needs a sixel-capable terminal.
	Sixel       bool
	CwdFile     string
	InitialDir  string
	InitialView View
	Distro      string

	// StatDir and LoadFilePreview perform the only preview I/O. They are
	// invoked from tea.Cmds (never from View/Update) and can be wrapped by
	// tests to count calls or simulate slow disks.
	StatDir         func(path string, top int) files.DirStats
	LoadFilePreview func(e files.Entry) files.Preview
	// PreviewTick schedules previewDueMsg after PreviewDebounce. Tests replace
	// it with a no-op so they can drive previewDueMsg deterministically.
	PreviewTick func(gen int) tea.Cmd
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
	if o.StatDir == nil {
		o.StatDir = files.StatDir
	}
	if o.LoadFilePreview == nil {
		o.LoadFilePreview = files.PreviewEntry
	}
	if o.MouseMotion == "" {
		o.MouseMotion = "all"
	}
	if o.PreviewTick == nil {
		o.PreviewTick = func(gen int) tea.Cmd {
			return tea.Tick(PreviewDebounce, func(time.Time) tea.Msg {
				return previewDueMsg{gen: gen}
			})
		}
	}
}

// PreviewDebounce is how long the selection must stay put before the preview
// loader runs. Holding j/k therefore issues no reads until the cursor stops.
const PreviewDebounce = 80 * time.Millisecond

// previewCacheLimit bounds the number of cached previews per process.
const previewCacheLimit = 128

// previewEntry is a loaded preview cached by selection key.
type previewEntry struct {
	preview files.Preview
	winPath string
}

// View caches ----------------------------------------------------------------
// Filtering, frecency sorting and list-line building are derived purely from
// model data. Each cache records the inputs it was built from and is rebuilt
// only when one of them changes, so View/Update never re-sort or re-filter a
// large list per keystroke.

type appsViewCache struct {
	valid    bool
	nApps    int
	appsRev  uint64
	usageRev uint64
	filter   AppFilter
	query    string
	showExe  bool
	scanning bool
	bucket   int64
	list     []apps.App
	lines    []listLine
}

type placesViewCache struct {
	valid        bool
	bookmarksRev uint64
	recentRev    uint64
	drivesRev    uint64
	nBookmarks   int
	nRecent      int
	nDrives      int
	filter       PlaceFilter
	query        string
	bucket       int64
	list         []places.Place
	lines        []listLine
}

type filesViewCache struct {
	valid      bool
	entriesRev uint64
	dir        string
	nEntries   int
	query      string
	list       []files.Entry
	lines      []listLine
}

// Model is the Bubble Tea model for wsl-hub.
type Model struct {
	opts         Options
	width        int
	height       int
	view         View
	help         bool
	helpPrev     View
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
	showWinExe  bool

	bookmarks    []config.Bookmark
	recentZox    []places.RecentItem
	recent       []places.RecentItem
	drives       []places.Place
	visits       places.Visits
	pathWinCache map[string]string

	// revisions invalidate the derived view caches
	appsRev      uint64
	usageRev     uint64
	bookmarksRev uint64
	recentRev    uint64
	drivesRev    uint64
	entriesRev   uint64
	appsC        appsViewCache
	placesC      placesViewCache
	filesC       filesViewCache

	dir     string
	dirWin  string
	entries []files.Entry
	fileErr error

	// Preview state: loaded preview for previewKey; previewGen increments on
	// every selection/data change; previewPendingGen marks the generation
	// with a debounce timer or load in flight.
	preview           files.Preview
	previewKey        string
	previewWin        string
	previewScroll     int
	previewGen        int
	previewPendingGen int
	previewCache      map[string]previewEntry
	// imageArt memoises fitted image-preview layouts (image, box).
	imageArt *imageArtCache

	cursor [3]int
	scroll [3]int

	confirm *confirmState
	toast   *toastState
	toasts  int

	lastClick  clickInfo
	frame      *Frame
	finalized  bool
	quitCalled bool

	// Mouse / hover / selection / context-menu state.
	hoverKind HitKind
	hoverID   string
	mouseX    int
	mouseY    int
	mouseIn   bool
	selActive bool
	selAnchor cellPos
	selFocus  cellPos
	leftDown  bool
	dragMode  dragMode
	pressX    int
	pressY    int
	pressHit  Hit
	pressHitV bool
	dragBar   scrollbarDrag
	menu      *menuState

	// Motion with an unchanged hover target can reuse the previous View
	// string instead of repainting the whole frame.
	reuseView  bool
	cachedView string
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
		pathWinCache: map[string]string{},
		previewCache: map[string]previewEntry{},
		imageArt:     newImageArtCache(8),
	}
	if m.view < ViewApps || m.view > ViewFiles {
		m.view = ViewApps
	}
	m.loadRules()
	m.reloadBookmarks()
	m.visits = places.LoadVisits(m.cachePath(places.VisitsFileName))
	m.usage = apps.LoadUsage(m.cachePath(apps.UsageFileName))
	m.drives = places.Drives(m.opts.Win.MountRoot())
	m.drivesRev++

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
	m.initDirWin()

	if c, err := apps.LoadCache(m.cachePath(apps.CacheFileName)); err == nil && c != nil {
		m.apps = apps.ApplyExtras(apps.NormalizeCachedApps(c.Apps), m.rules)
		m.appCacheAt = c.ScannedAt
		m.appScanning = !c.Fresh(m.now())
	} else {
		m.appScanning = true
	}
	m.appsRev++
	m.rebuildRecent()
	m.clampCursor()
	m.refreshPreview()
	return m
}

// Init starts background app scanning (when cache missing/stale), the
// zoxide recent-directory query, the initial Windows path lookup and the
// debounced preview load.
func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.appScanning {
		cmds = append(cmds, m.scanAppsCmd(false))
	}
	cmds = append(cmds, m.loadRecentCmd())
	if m.dirWin == "" {
		if _, cached := m.pathWinCache[m.dir]; !cached {
			cmds = append(cmds, m.winPathCmd(m.dir))
		}
	}
	cmds = append(cmds, m.ensurePreviewScheduled())
	return batchCmds(cmds...)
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
	m.cancelPointerDrag()
	m.clearHover()
	m.lastClick = clickInfo{}
}

// frameData returns the frame for the current model state, building one if
// none has been rendered yet.
func (m *Model) frameData() *Frame {
	if m.frame != nil && m.frame.W == m.width && m.frame.H == m.height {
		return m.frame
	}
	return BuildFrame(m)
}

// buildListLines and derived view caches ------------------------------------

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

func (m *Model) visibleApps() []apps.App       { return m.ensureAppsView().list }
func (m *Model) visiblePlaces() []places.Place { return m.ensurePlacesView().list }
func (m *Model) visibleFiles() []files.Entry   { return m.ensureFilesView().list }

// ensureAppsView rebuilds the filtered, frecency-sorted app list and its
// display lines only when one of the inputs changed.
func (m *Model) ensureAppsView() *appsViewCache {
	c := &m.appsC
	bucket := m.now().Unix() / 60
	q := m.queries[ViewApps]
	if c.valid && c.nApps == len(m.apps) && c.appsRev == m.appsRev && c.usageRev == m.usageRev &&
		c.filter == m.appFilter && c.query == q && c.showExe == m.showWinExe &&
		c.scanning == m.appScanning && c.bucket == bucket {
		return c
	}
	c.valid = true
	c.nApps = len(m.apps)
	c.appsRev = m.appsRev
	c.usageRev = m.usageRev
	c.filter = m.appFilter
	c.query = q
	c.showExe = m.showWinExe
	c.scanning = m.appScanning
	c.bucket = bucket

	sorted := apps.SortApps(m.apps, m.usage, m.now())
	lowerQ := strings.ToLower(strings.TrimSpace(q))
	out := make([]apps.App, 0, len(sorted))
	for _, a := range sorted {
		if a.WinExe && !m.showWinExe {
			continue
		}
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
		if lowerQ != "" && !appMatches(a, lowerQ) {
			continue
		}
		out = append(out, a)
	}
	c.list = out
	c.lines = m.appLinesFor(out)
	return c
}

func appMatches(a apps.App, q string) bool {
	for _, s := range []string{a.Name, a.Command, a.WinPath, a.Source, a.ExecRaw, a.ExtraArgs} {
		if s != "" && strings.Contains(strings.ToLower(s), q) {
			return true
		}
	}
	return false
}

func (m *Model) appLinesFor(items []apps.App) []listLine {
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
	used := make([]int, 0, len(items))
	rest := make([]int, 0, len(items))
	for i, a := range items {
		if e := m.usage[a.UsageKey()]; e.Count > 0 {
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

// ensurePlacesView rebuilds the Places list when bookmarks, recent dirs,
// drives, filter or query change.
func (m *Model) ensurePlacesView() *placesViewCache {
	c := &m.placesC
	bucket := m.now().Unix() / 60
	q := m.queries[ViewPlaces]
	if c.valid && c.bookmarksRev == m.bookmarksRev && c.recentRev == m.recentRev && c.drivesRev == m.drivesRev &&
		c.nBookmarks == len(m.bookmarks) && c.nRecent == len(m.recent) && c.nDrives == len(m.drives) &&
		c.filter == m.placeFilter && c.query == q && c.bucket == bucket {
		return c
	}
	c.valid = true
	c.bookmarksRev = m.bookmarksRev
	c.recentRev = m.recentRev
	c.drivesRev = m.drivesRev
	c.nBookmarks = len(m.bookmarks)
	c.nRecent = len(m.recent)
	c.nDrives = len(m.drives)
	c.filter = m.placeFilter
	c.query = q
	c.bucket = bucket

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
	now := m.now()
	list := places.Build(m.bookmarks, m.recent, m.drives, gf, q, func(t time.Time) string {
		return format.Ago(t, now)
	})
	c.list = list
	c.lines = placeLinesFor(list, q, m.placeFilter)
	return c
}

func placeLinesFor(items []places.Place, query string, filter PlaceFilter) []listLine {
	if len(items) == 0 {
		text := "没有匹配的目录"
		if strings.TrimSpace(query) == "" && filter == PlaceFilterAll {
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

// ensureFilesView rebuilds the filtered file list when the directory
// listing or query changes.
func (m *Model) ensureFilesView() *filesViewCache {
	c := &m.filesC
	q := m.queries[ViewFiles]
	if c.valid && c.entriesRev == m.entriesRev && c.dir == m.dir && c.nEntries == len(m.entries) && c.query == q {
		return c
	}
	c.valid = true
	c.entriesRev = m.entriesRev
	c.dir = m.dir
	c.nEntries = len(m.entries)
	c.query = q
	list := files.Filter(m.entries, q)
	c.list = list
	c.lines = fileLinesFor(list, q, m.fileErr)
	return c
}

func fileLinesFor(items []files.Entry, query string, fileErr error) []listLine {
	if len(items) == 0 {
		if fileErr != nil {
			return []listLine{{kind: lineGroup, text: "无法读取目录：" + fileErr.Error()}}
		}
		if query != "" {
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

// buildListLines returns the cached display lines for the active view.
func (m *Model) buildListLines(v View) []listLine {
	switch v {
	case ViewApps:
		return m.ensureAppsView().lines
	case ViewPlaces:
		return m.ensurePlacesView().lines
	default:
		return m.ensureFilesView().lines
	}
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

// refreshPreview records that the selection or data changed. It performs no
// I/O: Update schedules a debounced load (ensurePreviewScheduled) and the
// returned tea.Cmd does the reading off the UI goroutine.
func (m *Model) refreshPreview() {
	m.previewGen++
	if m.selectionKey() != m.previewKey {
		m.previewScroll = 0
	}
}

// invalidatePreview drops the cached previews and marks the current
// selection as unloaded (used by refresh / directory navigation).
func (m *Model) invalidatePreview() {
	if len(m.previewCache) > 0 {
		m.imageArt.drop(m.preview.Image)
		m.previewCache = map[string]previewEntry{}
	}
	m.preview = files.Preview{}
	m.previewKey = ""
	m.previewWin = ""
	m.previewScroll = 0
	m.previewPendingGen = 0
	m.refreshPreview()
}

// ensurePreviewScheduled returns a debounce tick when the current selection
// needs a preview and no timer/load is already pending for it. Apps previews
// are pure (no I/O), so they are rendered synchronously and need no timer.
func (m *Model) ensurePreviewScheduled() tea.Cmd {
	if m.view == ViewApps {
		return nil
	}
	if m.selectionKey() == m.previewKey {
		return nil
	}
	if m.previewPendingGen == m.previewGen {
		return nil
	}
	gen := m.previewGen
	m.previewPendingGen = gen
	return m.opts.PreviewTick(gen)
}

// loadedPreview returns the preview only when it belongs to key; it never
// touches the filesystem.
func (m *Model) loadedPreview(key string) (files.Preview, bool) {
	if m.previewKey == key {
		return m.preview, true
	}
	return files.Preview{}, false
}

func (m *Model) applyPreview(key string, e previewEntry) {
	m.preview = e.preview
	m.previewKey = key
	m.previewWin = e.winPath
	m.previewScroll = 0
}

// buildDirPreview constructs a directory preview from an injected stat
// function. Called only from previewLoadCmd.
func buildDirPreview(statDir func(string, int) files.DirStats, path, name string, parent bool) files.Preview {
	st := statDir(path, files.MaxDirTop)
	p := files.Preview{
		Kind:     files.PreviewDir,
		Path:     path,
		Name:     name,
		IsDir:    true,
		IsParent: parent,
		Dir:      st,
	}
	if parent {
		p.Name = ".."
	}
	if st.Err != nil {
		p.Kind = files.PreviewError
		p.Message = st.Err.Error()
		return p
	}
	if info, err := os.Stat(path); err == nil {
		p.Size = info.Size()
		p.ModTime = info.ModTime()
		p.Mode = info.Mode().String()
	}
	return p
}

// previewLoadCmd returns a tea.Cmd that loads the preview for the current
// selection off the UI goroutine. The selection is snapshotted at call time
// and the result is tagged with gen so stale results are discarded.
func (m *Model) previewLoadCmd(gen int, key string) tea.Cmd {
	statDir := m.opts.StatDir
	loadFile := m.opts.LoadFilePreview
	switch m.view {
	case ViewFiles:
		e, ok := m.selectedEntry()
		if !ok || "file:"+e.Path != key {
			return nil
		}
		return func() tea.Msg {
			var p files.Preview
			if e.IsDir || e.IsParent {
				p = buildDirPreview(statDir, e.Path, e.Name, e.IsParent)
			} else {
				p = loadFile(e)
			}
			return previewLoadedMsg{gen: gen, key: key, preview: p}
		}
	case ViewPlaces:
		p, ok := m.selectedPlace()
		if !ok || "place:"+p.Path != key {
			return nil
		}
		client := m.opts.Win
		return func() tea.Msg {
			pv := buildDirPreview(statDir, p.Path, filepath.Base(p.Path), false)
			winPath := ""
			if w, ok := win.MountToDrive(p.Path); ok {
				winPath = w
			} else if client != nil {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				if w, err := client.WinPath(ctx, p.Path); err == nil {
					winPath = w
				}
				cancel()
			}
			return previewLoadedMsg{gen: gen, key: key, path: p.Path, preview: pv, winPath: winPath}
		}
	}
	return nil
}

func (m *Model) rebuildRecent() {
	m.recent = places.MergeRecent(m.recentZox, m.visits, 15)
	m.recentRev++
}

func (m *Model) reloadBookmarks() {
	list, err := config.ReadDirsConf(m.opts.Paths.DirSelectorConf, m.opts.Paths.Home)
	if err != nil {
		list = nil
	}
	m.bookmarks = list
	m.bookmarksRev++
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
	m.appsRev++
	m.refreshPreview()
}

// initDirWin seeds the breadcrumb Windows-path hint from the pure /mnt
// mapping cache; other paths are filled in by winPathCmd from Init.
func (m *Model) initDirWin() {
	m.dirWin = ""
	if w, ok := win.MountToDrive(m.dir); ok {
		m.dirWin = w
		m.pathWinCache[m.dir] = w
		return
	}
	if w, ok := m.pathWinCache[m.dir]; ok {
		m.dirWin = w
	}
}

// afterDirChanged updates the breadcrumb hint after navigation: /mnt paths
// are mapped without I/O, cached paths are reused, and anything else is
// resolved by an async winPathCmd.
func (m *Model) afterDirChanged(abs string) tea.Cmd {
	m.dirWin = ""
	if w, ok := win.MountToDrive(abs); ok {
		m.dirWin = w
		m.pathWinCache[abs] = w
		return nil
	}
	if w, ok := m.pathWinCache[abs]; ok {
		m.dirWin = w
		return nil
	}
	return m.winPathCmd(abs)
}

// winPathCmd resolves a WSL path to its Windows form off the UI goroutine.
func (m *Model) winPathCmd(path string) tea.Cmd {
	if path == "" {
		return nil
	}
	if w, ok := win.MountToDrive(path); ok {
		return func() tea.Msg { return winPathMsg{path: path, win: w} }
	}
	client := m.opts.Win
	return func() tea.Msg {
		if client == nil {
			return winPathMsg{path: path}
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		w, err := client.WinPath(ctx, path)
		if err != nil {
			w = ""
		}
		return winPathMsg{path: path, win: w}
	}
}

// batchCmds combines commands, dropping nils, and avoids tea.Batch overhead
// for the common zero/one command cases.
func batchCmds(cmds ...tea.Cmd) tea.Cmd {
	var out []tea.Cmd
	for _, c := range cmds {
		if c != nil {
			out = append(out, c)
		}
	}
	switch len(out) {
	case 0:
		return nil
	case 1:
		return out[0]
	default:
		return tea.Batch(out...)
	}
}

// Update implements tea.Model. It runs the message handler and then, when
// the active selection has no loaded preview yet, arms a single debounce
// timer. The timer only does bookkeeping; the actual preview read happens in
// a tea.Cmd returned from previewDueMsg.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.reuseView = false
	model, cmd := m.update(msg)
	if !m.reuseView {
		m.cachedView = ""
	}
	if !m.quitCalled {
		if tick := m.ensurePreviewScheduled(); tick != nil {
			cmd = batchCmds(cmd, tick)
		}
	}
	return model, cmd
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
			m.appsRev++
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
	case previewDueMsg:
		// Stale debounce timers are dropped; the Update wrapper schedules a
		// fresh tick for the latest generation.
		if msg.gen != m.previewGen {
			if m.previewPendingGen == msg.gen {
				m.previewPendingGen = 0
			}
			return m, nil
		}
		key := m.selectionKey()
		if m.view == ViewApps || key == m.previewKey {
			m.previewPendingGen = 0
			return m, nil
		}
		if cached, ok := m.previewCache[key]; ok {
			m.applyPreview(key, cached)
			m.previewPendingGen = 0
			return m, nil
		}
		m.previewPendingGen = msg.gen
		return m, m.previewLoadCmd(msg.gen, key)
	case previewLoadedMsg:
		if msg.gen == m.previewGen && msg.key == m.selectionKey() && m.view != ViewApps {
			e := previewEntry{preview: msg.preview, winPath: msg.winPath}
			if len(m.previewCache) >= previewCacheLimit {
				m.imageArt.drop(m.preview.Image)
				m.previewCache = map[string]previewEntry{}
			}
			m.previewCache[msg.key] = e
			if msg.path != "" && msg.winPath != "" {
				m.pathWinCache[msg.path] = msg.winPath
			}
			m.applyPreview(msg.key, e)
			m.previewPendingGen = 0
			return m, nil
		}
		if m.previewPendingGen == msg.gen {
			m.previewPendingGen = 0
		}
		return m, nil
	case winPathMsg:
		if msg.win != "" {
			m.pathWinCache[msg.path] = msg.win
		}
		if msg.path == m.dir {
			m.dirWin = msg.win
		}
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
		if msg.okToast != "" {
			return m, m.setToast(msg.okToast, ToastOK)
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
		if ctrlShiftYFromMsg(msg) {
			return m, m.copyPath(false)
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
//
// Input is fzf-style: in normal mode every printable character (including
// q/j/k/g/l/e/d/w/r/y/b/h, digits, '/', '?', '.', space) is appended to the
// current view's query. There are no printable single-key shortcuts; actions
// live on Enter/Tab/Esc/F-keys and Ctrl+<key> combinations.

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Ctrl+C quits immediately from every mode (normal, help, confirm).
	if msg.Type == tea.KeyCtrlC {
		return m, m.quit()
	}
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
	if m.menu != nil {
		return m.handleMenuKey(msg)
	}
	if m.help {
		return m.handleHelpKey(msg)
	}
	// Alt+Enter is the reliable terminal alias for Ctrl+Enter.
	if msg.Type == tea.KeyEnter && msg.Alt {
		return m, m.globalExplorer()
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
		return m, m.backspaceAction()
	case tea.KeyUp, tea.KeyCtrlP:
		m.moveCursor(-1)
		return m, nil
	case tea.KeyDown, tea.KeyCtrlN:
		m.moveCursor(1)
		return m, nil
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
	case tea.KeyCtrlE:
		if m.view == ViewApps {
			return m, m.editExtra()
		}
		return m, nil
	case tea.KeyCtrlR:
		return m, m.refresh()
	case tea.KeyCtrlX:
		if m.view == ViewApps {
			return m, m.toggleShowWinExe()
		}
		return m, nil
	case tea.KeyCtrlL:
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterLinux)
		}
		return m, nil
	case tea.KeyCtrlW:
		switch m.view {
		case ViewApps:
			return m, m.toggleAppFilter(AppFilterWindows)
		case ViewFiles:
			return m, m.openWithWindows()
		}
		return m, nil
	case tea.KeyCtrlG:
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterGUI)
		}
		return m, nil
	case tea.KeyCtrlU:
		if m.view == ViewApps {
			return m, m.toggleAppFilter(AppFilterCLI)
		}
		return m, nil
	case tea.KeyCtrlB:
		if m.view == ViewPlaces || m.view == ViewFiles {
			return m, m.bookmarkTarget()
		}
		return m, nil
	case tea.KeyCtrlD:
		if m.view == ViewPlaces {
			return m, m.requestDeleteBookmark()
		}
		return m, nil
	case tea.KeyCtrlY:
		// Copy the Windows path. Most terminals collapse Ctrl+Shift+Y into
		// Ctrl+Y; terminals supporting CSI-u/modifyOtherKeys send a distinct
		// sequence handled in Update (ctrlShiftYFromMsg) and the Files preview
		// buttons expose both copy actions too.
		return m, m.copyPath(true)
	case tea.KeyF1:
		m.openHelp()
		return m, nil
	case tea.KeyF2:
		if m.view == ViewFiles {
			return m, m.toggleHidden()
		}
		return m, nil
	case tea.KeySpace:
		m.queries[m.view] += " "
		m.onFilterChanged()
		return m, nil
	case tea.KeyRunes:
		for _, r := range msg.Runes {
			if unicode.IsPrint(r) {
				m.queries[m.view] += string(r)
			}
		}
		m.onFilterChanged()
		return m, nil
	}
	return m, nil
}

func (m *Model) handleHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyF1:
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
	}
	return m, nil
}

// handleEsc clears a non-empty query; with an empty query it quits (writing
// --cwd-file and saving state). Help and confirm modals intercept Esc first.
func (m *Model) handleEsc() tea.Cmd {
	if m.leftDown {
		// Cancel an in-progress drag/press without acting or copying.
		m.leftDown = false
		m.dragMode = dragNone
		m.pressHitV = false
		m.clearSelection()
		return nil
	}
	if m.selActive {
		m.clearSelection()
		return nil
	}
	if m.Query() != "" {
		m.queries[m.view] = ""
		m.onFilterChanged()
		return nil
	}
	return m.quit()
}

// backspaceAction implements the Backspace key / footer hint: delete one
// query rune, or go to the parent directory in Files when the query is empty.
func (m *Model) backspaceAction() tea.Cmd {
	if m.Query() != "" {
		q := []rune(m.Query())
		m.queries[m.view] = string(q[:len(q)-1])
		m.onFilterChanged()
		return nil
	}
	if m.view == ViewFiles {
		return m.goParent()
	}
	return nil
}

// Selection helpers ----------------------------------------------------------

func (m *Model) clearSelection() {
	m.selActive = false
}

func (m *Model) hovered(kind HitKind, id string) bool {
	return m.hoverKind == kind && m.hoverID == id && id != ""
}

// clearHover resets hover state (used on view changes / overlays opening).
func (m *Model) clearHover() {
	m.hoverKind = HitKind("")
	m.hoverID = ""
}

// toggleHidden toggles dotfiles in the Files view (F2).
func (m *Model) toggleHidden() tea.Cmd {
	if m.view != ViewFiles {
		return nil
	}
	m.showHidden = !m.showHidden
	_ = m.reloadFiles(true)
	state := "关"
	if m.showHidden {
		state = "开"
	}
	return m.setToast("隐藏文件："+state, ToastInfo)
}

// ctrlShiftYFromMsg recognises Ctrl+Shift+Y from terminals that support
// CSI-u / xterm modifyOtherKeys. Terminals without enhanced keyboard
// reporting send plain Ctrl+Y (or nothing) for this chord, so the WSL-path
// copy is also available as a clickable preview button.
func ctrlShiftYFromMsg(msg tea.Msg) bool {
	s, ok := msg.(fmt.Stringer)
	if !ok {
		return false
	}
	raw, ok := ParseUnknownCSI(s.String())
	if !ok {
		return false
	}
	switch raw {
	case "\x1b[121;6u", "\x1b[89;6u", "\x1b[27;6;121~", "\x1b[27;6;89~":
		return true
	}
	return false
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
	m.cancelPointerDrag()
	m.cursor[m.view] = 0
	// In the Files view the parent row always survives filtering; when a
	// query is active, select the first real match so Enter opens it
	// (fzf-style) instead of navigating to the parent directory.
	if m.view == ViewFiles && strings.TrimSpace(m.Query()) != "" {
		if list := m.visibleFiles(); len(list) > 1 && list[0].IsParent {
			m.cursor[ViewFiles] = 1
		}
	}
	m.scroll[m.view] = 0
	m.clampCursor()
	m.refreshPreview()
}

func (m *Model) onViewChanged() {
	m.clampCursor()
	m.refreshPreview()
}

func (m *Model) setView(v View) tea.Cmd {
	m.help = false
	m.view = v
	m.cancelPointerDrag()
	m.clearSelection()
	m.clearHover()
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
	m.cancelPointerDrag()
	m.clearSelection()
	m.clearHover()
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

// toggleShowWinExe toggles Windows PATH .exe entries in the Apps view. They
// are hidden by default because the list is dominated by system/helper tools;
// discovery and caching stay intact so the toggle is instant.
func (m *Model) toggleShowWinExe() tea.Cmd {
	m.showWinExe = !m.showWinExe
	m.cursor[ViewApps] = 0
	m.scroll[ViewApps] = 0
	m.clampCursor()
	m.refreshPreview()
	state := "隐藏"
	if m.showWinExe {
		state = "显示"
	}
	return m.setToast("Windows PATH exe："+state, ToastInfo)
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
