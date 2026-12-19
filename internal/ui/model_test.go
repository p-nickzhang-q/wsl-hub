package ui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/config"
	"wsl-hub/internal/execx"
	"wsl-hub/internal/files"
	"wsl-hub/internal/places"
	"wsl-hub/internal/win"
)

type bgCall struct {
	argv []string
	dir  string
	log  string
}

type testHarness struct {
	t     testing.TB
	m     *Model
	fake  *execx.Fake
	now   time.Time
	home  string
	dir   string
	paths config.Paths

	bgCalls          []bgCall
	bgErr            error
	bgStartErr       error
	bgWriteLog       string
	execCalls        []*exec.Cmd
	execCb           func(error) tea.Msg
	scannerDirs      [2][]string
	statDirCalls     int
	loadPreviewCalls int
}

func newHarness(t testing.TB, mutate ...func(*Options)) *testHarness {
	t.Helper()
	home := t.TempDir()
	work := filepath.Join(home, "develop", "kura")
	for _, d := range []string{
		filepath.Join(work, "internal", "ui"),
		filepath.Join(work, ".git"),
		filepath.Join(home, ".local", "share", "applications"),
		filepath.Join(home, ".local", "bin"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(work, "main.go"), "package main\n\nfunc main() {}\n", 0o644)
	write(filepath.Join(work, "README.md"), "# kura\n", 0o644)
	write(filepath.Join(work, ".env"), "SECRET=1\n", 0o644)
	write(filepath.Join(work, "big.txt"), strings.Repeat("line\n", 100), 0o644)
	write(filepath.Join(work, "internal", "ui", "view.go"), "package ui\n", 0o644)
	write(filepath.Join(home, ".local", "share", "applications", "code.desktop"),
		"[Desktop Entry]\nType=Application\nName=Visual Studio Code\nExec=code --unity-launch %F\n", 0o644)

	paths := config.PathsForHome(home)
	h := &testHarness{
		t:     t,
		home:  home,
		dir:   work,
		paths: paths,
		now:   time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC),
	}
	fake := &execx.Fake{
		Paths: map[string]string{
			"cmd.exe":        "/fake/cmd.exe",
			"powershell.exe": "/fake/powershell.exe",
			"explorer.exe":   "/fake/explorer.exe",
			"clip.exe":       "/fake/clip.exe",
			"wslpath":        "/usr/bin/wslpath",
			"zoxide":         "",
			"wslview":        "",
		},
	}
	fake.Respond = func(name string, args []string) (string, error) {
		switch name {
		case "/usr/bin/wslpath":
			if len(args) >= 2 {
				return `\\wsl.localhost\Ubuntu-24.04` + strings.ReplaceAll(args[len(args)-1], "/", `\`), nil
			}
			return "", nil
		case "/fake/cmd.exe", "/fake/powershell.exe", "/fake/explorer.exe", "/fake/clip.exe":
			return "", nil
		}
		return "", nil
	}
	h.fake = fake

	opts := Options{
		Paths:  paths,
		Runner: fake,
		Win:    &win.Client{Runner: fake, Root: home, Distro: "Ubuntu-24.04"},
		Now:    func() time.Time { return h.now },
		StartBackground: func(argv []string, dir, logFile string) (<-chan error, error) {
			h.bgCalls = append(h.bgCalls, bgCall{argv: append([]string(nil), argv...), dir: dir, log: logFile})
			if h.bgStartErr != nil {
				return nil, h.bgStartErr
			}
			if h.bgWriteLog != "" && logFile != "" {
				_ = os.WriteFile(logFile, []byte(h.bgWriteLog), 0o644)
			}
			ch := make(chan error, 1)
			ch <- h.bgErr
			close(ch)
			return ch, nil
		},
		ExecProcess: func(cmd *exec.Cmd, cb func(error) tea.Msg) tea.Cmd {
			h.execCalls = append(h.execCalls, cmd)
			h.execCb = cb
			return nil
		},
		Editor:      "vi",
		InitialDir:  work,
		Distro:      "Ubuntu-24.04 · WSL2",
		PreviewTick: func(int) tea.Cmd { return nil }, // tests drive previewDueMsg via settlePreview
		StatDir: func(path string, top int) files.DirStats {
			h.statDirCalls++
			return files.StatDir(path, top)
		},
		LoadFilePreview: func(e files.Entry) files.Preview {
			h.loadPreviewCalls++
			return files.PreviewEntry(e)
		},
	}
	for _, fn := range mutate {
		fn(&opts)
	}
	h.m = NewModel(opts)
	h.m.SetSize(100, 28)
	return h
}

// helpers

func (h *testHarness) key(msg tea.KeyMsg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	h.syncFrame()
	return cmd
}

func (h *testHarness) rune(r rune) tea.Cmd {
	return h.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
}

func (h *testHarness) text(s string) tea.Cmd {
	return h.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func (h *testHarness) special(t tea.KeyType) tea.Cmd {
	return h.key(tea.KeyMsg{Type: t})
}

func (h *testHarness) msg(m tea.Msg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.m.Update(m)
	h.syncFrame()
	return cmd
}

// ctrl sends a control key / function key.
func (h *testHarness) ctrl(t tea.KeyType) tea.Cmd { return h.special(t) }

// ctrlShiftY sends a kitty CSI-u Ctrl+Shift+Y sequence; terminals without
// enhanced keyboard reporting collapse the chord into Ctrl+Y.
func (h *testHarness) ctrlShiftY() tea.Cmd {
	return h.msg(csiString("?CSI[49 50 49 59 54 117]?"))
}

// goView switches views with Tab until v is active.
func (h *testHarness) goView(v View) {
	h.t.Helper()
	for i := 0; i < 3 && h.m.view != v; i++ {
		h.special(tea.KeyTab)
	}
	if h.m.view != v {
		h.t.Fatalf("could not switch to view %v (at %v)", v, h.m.view)
	}
}

// escQuitAndClear clears any query in the active view with Esc.
func (h *testHarness) clearQuery() {
	h.t.Helper()
	if h.m.Query() != "" {
		h.special(tea.KeyEsc)
	}
}

func (h *testHarness) syncFrame() {
	h.m.frame = BuildFrame(h.m)
}

func (h *testHarness) view() string {
	h.m.frame = nil
	return h.m.View()
}

func (h *testHarness) update(msg tea.Msg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	h.syncFrame()
	return cmd
}

func (h *testHarness) run(cmd tea.Cmd) tea.Msg {
	h.t.Helper()
	if cmd == nil {
		return nil
	}
	return cmd()
}

// settlePreview drives the debounced async preview loading to completion
// without waiting for real timers: it fires the pending previewDueMsg and
// runs the previewLoadCmd it returns (feeding the result back into Update).
func (h *testHarness) settlePreview() {
	h.t.Helper()
	if h.m.view == ViewApps {
		return
	}
	for i := 0; i < 8; i++ {
		if h.m.selectionKey() == h.m.previewKey {
			return
		}
		if h.m.previewPendingGen != h.m.previewGen {
			_ = h.m.ensurePreviewScheduled()
		}
		if h.m.previewPendingGen == 0 {
			return
		}
		gen := h.m.previewPendingGen
		stale := gen != h.m.previewGen
		_, cmd := h.m.Update(previewDueMsg{gen: gen})
		h.syncFrame()
		if stale {
			continue
		}
		if h.m.selectionKey() == h.m.previewKey || cmd == nil {
			return
		}
		msg := cmd()
		if msg == nil {
			continue
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				if c == nil {
					continue
				}
				if out := c(); out != nil {
					h.m.Update(out)
				}
			}
		} else {
			h.m.Update(msg)
		}
		h.syncFrame()
	}
}

func (h *testHarness) setApps() {
	h.t.Helper()
	h.m.apps = []apps.App{
		{
			ID: "lnx:/apps/code.desktop", Name: "Visual Studio Code", Kind: apps.KindLinux, Type: apps.TypeGUI,
			Command: "code", Args: []string{"--unity-launch"}, Source: "~/.local/share/applications",
			SourcePath: filepath.Join(h.home, ".local/share/applications/code.desktop"),
		},
		{
			ID: "win:wt.lnk", Name: "Windows Terminal", Kind: apps.KindWindows, Type: apps.TypeGUI,
			WinPath: `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Windows Terminal.lnk`,
			Target:  `C:\Windows\wt.exe`,
			Source:  "Start Menu", SourcePath: "/mnt/c/ProgramData/Microsoft/Windows/Start Menu/Programs/Windows Terminal.lnk",
		},
		{
			ID: "bin:/usr/bin/docker", Name: "docker", Kind: apps.KindLinux, Type: apps.TypeCLI,
			Command: "/usr/bin/docker", Args: []string{"ps"}, Source: "~/.local/bin", SourcePath: "/usr/bin/docker",
		},
	}
	h.m.appScanning = false
	h.m.appFilter = AppFilterAll
	h.m.appsRev++
	h.m.clampCursor()
	h.m.refreshPreview()
	h.syncFrame()
}

func (h *testHarness) selectApp(name string) {
	h.t.Helper()
	for i, a := range h.m.visibleApps() {
		if a.Name == name {
			h.m.cursor[ViewApps] = i
			h.m.refreshPreview()
			h.syncFrame()
			return
		}
	}
	h.t.Fatalf("app %q not found", name)
}

func (h *testHarness) selectFile(name string) {
	h.t.Helper()
	for i, e := range h.m.visibleFiles() {
		if e.Name == name || e.DisplayName() == name {
			h.m.cursor[ViewFiles] = i
			h.m.refreshPreview()
			h.syncFrame()
			return
		}
	}
	h.t.Fatalf("file %q not found in %s", name, h.m.dir)
}

func (h *testHarness) toastText() string {
	if h.m.toast == nil {
		return ""
	}
	return h.m.toast.text
}

func mustContain(t *testing.T, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Errorf("expected %q to contain %q", s, sub)
	}
}

// tests ---------------------------------------------------------------------

func TestQuitWritesCwdFileAndFinalize(t *testing.T) {
	cwdFile := filepath.Join(t.TempDir(), "nested", "cwd.txt")
	h := newHarness(t, func(o *Options) { o.CwdFile = cwdFile })
	h.goView(ViewFiles)
	h.m.dir = filepath.Join(h.dir, "internal")
	h.m.reloadFiles(false)
	// Esc with an empty query quits and writes --cwd-file.
	cmd := h.special(tea.KeyEsc)
	if cmd == nil {
		t.Fatal("Esc with empty query should quit")
	}
	if !h.m.quitCalled {
		t.Error("quitCalled not set")
	}
	data, err := os.ReadFile(cwdFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != filepath.Join(h.dir, "internal") {
		t.Errorf("cwd file = %q", string(data))
	}
	if !filepath.IsAbs(strings.TrimSpace(string(data))) {
		t.Error("cwd file must contain an absolute path")
	}
	// Finalize is idempotent.
	if err := os.WriteFile(cwdFile, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.m.Finalize()
	data, _ = os.ReadFile(cwdFile)
	if string(data) != "changed" {
		t.Error("Finalize should only run once")
	}
	// Ctrl+C quits immediately even with a non-empty query; q is typed.
	h2 := newHarness(t, func(o *Options) { o.CwdFile = cwdFile })
	h2.goView(ViewFiles)
	h2.text("q")
	if h2.m.Query() != "q" || h2.m.quitCalled {
		t.Fatalf("typing q must only filter: query=%q quit=%v", h2.m.Query(), h2.m.quitCalled)
	}
	if err := os.Remove(cwdFile); err != nil {
		t.Fatal(err)
	}
	h2.special(tea.KeyCtrlC)
	if !h2.m.quitCalled {
		t.Error("ctrl+c should quit")
	}
	if _, err := os.Stat(cwdFile); err != nil {
		t.Errorf("ctrl+c did not write cwd file: %v", err)
	}
}

func TestTabsAndViewSwitching(t *testing.T) {
	h := newHarness(t)
	if h.m.ViewName() != ViewApps {
		t.Fatalf("initial view = %v", h.m.ViewName())
	}
	h.special(tea.KeyTab)
	if h.m.ViewName() != ViewPlaces {
		t.Errorf("after Tab: %v", h.m.ViewName())
	}
	h.special(tea.KeyTab)
	if h.m.ViewName() != ViewFiles {
		t.Errorf("after Tab: %v", h.m.ViewName())
	}
	h.special(tea.KeyTab) // wraps
	if h.m.ViewName() != ViewApps {
		t.Errorf("after Tab wrap: %v", h.m.ViewName())
	}
	h.special(tea.KeyShiftTab) // wraps backwards
	if h.m.ViewName() != ViewFiles {
		t.Errorf("after Shift+Tab wrap: %v", h.m.ViewName())
	}
	h.special(tea.KeyShiftTab)
	if h.m.ViewName() != ViewPlaces {
		t.Errorf("after Shift+Tab: %v", h.m.ViewName())
	}
	h.special(tea.KeyShiftTab)
	if h.m.ViewName() != ViewApps {
		t.Errorf("after Shift+Tab: %v", h.m.ViewName())
	}
	// Digits no longer switch views; they are query text.
	h.text("2")
	if h.m.ViewName() != ViewApps || h.m.Query() != "2" {
		t.Fatalf("typing 2: view=%v query=%q", h.m.ViewName(), h.m.Query())
	}
	h.clearQuery()
	// Queries are per-view: typing in Apps must not leak into Places.
	h.text("docker")
	if h.m.Query() != "docker" {
		t.Fatalf("apps query = %q", h.m.Query())
	}
	h.special(tea.KeyTab)
	if h.m.ViewName() != ViewPlaces || h.m.Query() != "" {
		t.Errorf("places: view=%v query=%q", h.m.ViewName(), h.m.Query())
	}
	h.special(tea.KeyTab) // files
	h.special(tea.KeyTab) // back to apps
	if h.m.Query() != "docker" {
		t.Errorf("apps query lost: %q", h.m.Query())
	}
}

func TestCursorMovementAndAppFilters(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	// Alphabetical when unused: docker(0), Visual Studio Code(1), Windows Terminal(2).
	if got := h.m.visibleApps(); len(got) != 3 || got[0].Name != "docker" {
		t.Fatalf("visible apps = %+v", got)
	}
	h.special(tea.KeyDown)
	if h.m.cursor[ViewApps] != 1 {
		t.Errorf("Down cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyCtrlN)
	if h.m.cursor[ViewApps] != 2 {
		t.Errorf("Ctrl+N cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyUp)
	if h.m.cursor[ViewApps] != 1 {
		t.Errorf("Up cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyCtrlP)
	if h.m.cursor[ViewApps] != 0 {
		t.Errorf("Ctrl+P cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyEnd)
	if h.m.cursor[ViewApps] != 2 {
		t.Errorf("End cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyHome)
	if h.m.cursor[ViewApps] != 0 {
		t.Errorf("Home cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyPgDown)
	if h.m.cursor[ViewApps] != 2 {
		t.Errorf("PgDown cursor = %d", h.m.cursor[ViewApps])
	}
	h.special(tea.KeyPgUp)
	if h.m.cursor[ViewApps] != 0 {
		t.Errorf("PgUp cursor = %d", h.m.cursor[ViewApps])
	}
	// Ctrl+G / Ctrl+L / Ctrl+W / Ctrl+U are the app filters (toggle).
	h.special(tea.KeyCtrlG)
	if h.m.appFilter != AppFilterGUI {
		t.Fatalf("Ctrl+G filter = %v", h.m.appFilter)
	}
	if got := h.m.visibleApps(); len(got) != 2 {
		t.Errorf("GUI apps = %+v", got)
	}
	h.special(tea.KeyCtrlG) // toggle back to all
	if h.m.appFilter != AppFilterAll {
		t.Errorf("Ctrl+G toggle off = %v", h.m.appFilter)
	}
	h.special(tea.KeyCtrlL)
	if h.m.appFilter != AppFilterLinux || len(h.m.visibleApps()) != 2 {
		t.Errorf("Ctrl+L filter = %v (%d apps)", h.m.appFilter, len(h.m.visibleApps()))
	}
	h.special(tea.KeyCtrlL) // toggle off
	h.special(tea.KeyCtrlW)
	if h.m.appFilter != AppFilterWindows || len(h.m.visibleApps()) != 1 {
		t.Errorf("Ctrl+W filter = %+v", h.m.visibleApps())
	}
	h.special(tea.KeyCtrlW)
	h.special(tea.KeyCtrlU)
	if got := h.m.visibleApps(); h.m.appFilter != AppFilterCLI || len(got) != 1 || got[0].Name != "docker" {
		t.Errorf("Ctrl+U filter = %v %+v", h.m.appFilter, got)
	}
	h.special(tea.KeyCtrlU) // off
	// j/k/g/G are plain query characters now: the cursor must not move.
	before := h.m.cursor[ViewApps]
	h.text("jk")
	if h.m.Query() != "jk" || h.m.cursor[ViewApps] != before {
		t.Errorf("typing jk: query=%q cursor=%d", h.m.Query(), h.m.cursor[ViewApps])
	}
	h.clearQuery()
}

func TestQueryTypingBackspaceAndEsc(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	// Letters that used to be shortcuts are now query text (d, q, e, w, ...).
	h.text("dq")
	if h.m.Query() != "dq" {
		t.Fatalf("query = %q", h.m.Query())
	}
	if h.m.confirm != nil || len(h.execCalls) != 0 || h.m.quitCalled {
		t.Fatal("typing d/q must not trigger delete, edit or quit")
	}
	h.special(tea.KeyBackspace)
	if h.m.Query() != "d" {
		t.Errorf("backspace query = %q", h.m.Query())
	}
	h.special(tea.KeyBackspace)
	h.special(tea.KeyBackspace) // no-op on empty
	if h.m.Query() != "" {
		t.Errorf("query should be empty, got %q", h.m.Query())
	}
	// Typing filters immediately; Enter acts on the selection without
	// leaving any special filter mode.
	h.text("dock")
	if got := h.m.visibleApps(); len(got) != 1 || got[0].Name != "docker" {
		t.Fatalf("filtered apps = %+v", got)
	}
	h.special(tea.KeyEnter)
	if h.m.Query() != "dock" {
		t.Errorf("query should persist after Enter: %q", h.m.Query())
	}
	if len(h.execCalls) != 1 {
		t.Errorf("Enter on dock should launch the CLI app once: exec=%d", len(h.execCalls))
	}
	// Esc clears a non-empty query and does not quit.
	h.special(tea.KeyEsc)
	if h.m.Query() != "" {
		t.Errorf("Esc should clear query: %q", h.m.Query())
	}
	if h.m.quitCalled {
		t.Error("Esc with a query must not quit")
	}
	// Plain "q" types into the query; "j" does not move.
	h.text("j")
	h.special(tea.KeySpace)
	h.text("q")
	if h.m.Query() != "j q" || h.m.quitCalled {
		t.Errorf("typed query = %q quit=%v", h.m.Query(), h.m.quitCalled)
	}
	h.special(tea.KeyEsc)
	// Apps matching includes source/command; spaces work.
	h.text("start menu")
	if got := h.m.visibleApps(); len(got) != 1 || got[0].Name != "Windows Terminal" {
		t.Errorf("source match = %+v", got)
	}
	h.special(tea.KeyEsc)
	if h.m.Query() != "" {
		t.Errorf("query after Esc = %q", h.m.Query())
	}
}

func TestAppsScannedMessageAppliesExtras(t *testing.T) {
	h := newHarness(t)
	// Write config.conf before applying the scan message.
	if err := os.MkdirAll(filepath.Dir(h.paths.RunSelectorConf), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(h.paths.RunSelectorConf, []byte("code=--wait\n"), 0o644)
	h.m.loadRules()
	scanned := []apps.App{{
		ID: "lnx:/x/code.desktop", Name: "Visual Studio Code", Kind: apps.KindLinux, Type: apps.TypeGUI,
		Command: "code", Source: "~/.local/share/applications", SourcePath: "/x/code.desktop",
	}}
	h.m.appScanning = true
	cmd := h.update(appsScannedMsg{apps: scanned, at: h.now, manual: true})
	if h.m.appScanning {
		t.Error("scanning should stop after msg")
	}
	if len(h.m.apps) != 1 || !strings.Contains(h.m.apps[0].CommandLine(), "--wait") {
		t.Errorf("apps after scan = %+v", h.m.apps)
	}
	if !strings.Contains(h.toastText(), "已刷新") {
		t.Errorf("manual scan toast = %q", h.toastText())
	}
	if cmd == nil {
		t.Error("manual scan should schedule a toast tick")
	}
}

func TestAppsCacheLoadedAndBackgroundScan(t *testing.T) {
	// Build a cache file and a fake scanner, then create the model via Init.
	home := t.TempDir()
	paths := config.PathsForHome(home)
	desktop := filepath.Join(home, "apps")
	os.MkdirAll(desktop, 0o755)
	os.WriteFile(filepath.Join(desktop, "htop.desktop"), []byte("[Desktop Entry]\nType=Application\nName=htop\nExec=htop\nTerminal=true\n"), 0o644)
	os.MkdirAll(filepath.Dir(paths.RunSelectorConf), 0o755)
	os.WriteFile(paths.RunSelectorConf, []byte("code=--from-config\n"), 0o644)
	// Stale cache with one app.
	stale := apps.Cache{
		ScannedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Apps: []apps.App{{
			ID: "lnx:/cached/code.desktop", Name: "Visual Studio Code", Kind: apps.KindLinux, Type: apps.TypeGUI,
			Command: "code", Source: "cached", SourcePath: "/cached/code.desktop",
		}},
	}
	if err := apps.SaveCache(filepath.Join(paths.CacheDir, apps.CacheFileName), stale); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	fake := &execx.Fake{Paths: map[string]string{}}
	scanner := &apps.Scanner{
		Paths: paths, Home: home, Win: &win.Client{Runner: fake, Root: home},
		DesktopDirs: []string{desktop}, BinDirs: []string{},
	}
	m := NewModel(Options{
		Paths: paths, Runner: fake, Win: &win.Client{Runner: fake, Root: home},
		Scanner: scanner, Now: func() time.Time { return now }, Distro: "test",
		InitialDir: home,
	})
	// Cached list is shown instantly, extras applied, scan marked pending.
	if len(m.apps) != 1 || m.apps[0].Name != "Visual Studio Code" {
		t.Fatalf("cached apps = %+v", m.apps)
	}
	if m.apps[0].ExtraArgs != "--from-config" {
		t.Errorf("cached extras = %+v", m.apps[0])
	}
	if !m.appScanning {
		t.Fatal("stale cache should trigger background scan")
	}
	h := &testHarness{t: t, m: m, fake: fake, now: now, home: home, paths: paths, dir: home}
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init should return commands")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("Init msg = %T, want tea.BatchMsg", msg)
	}
	for _, c := range batch {
		if c == nil {
			continue
		}
		if out := c(); out != nil {
			m.Update(out)
		}
	}
	if m.appScanning {
		t.Error("scan should have completed")
	}
	if len(m.apps) != 1 || m.apps[0].Name != "htop" || m.apps[0].Type != apps.TypeCLI {
		t.Errorf("scanned apps = %+v", m.apps)
	}
	cache, err := apps.LoadCache(filepath.Join(paths.CacheDir, apps.CacheFileName))
	if err != nil {
		t.Fatal(err)
	}
	if len(cache.Apps) != 1 || cache.Apps[0].Name != "htop" || !cache.ScannedAt.Equal(now) {
		t.Errorf("written cache = %+v", cache)
	}
	_ = h
}

func TestHelpOverlayKeys(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewPlaces)
	h.special(tea.KeyF1)
	if !h.m.help {
		t.Fatal("F1 should open help")
	}
	f := BuildFrame(h.m)
	for _, hit := range f.Hits {
		// Help overlay owns the screen: only header tabs, its close hint and
		// the help footer hints (Hint) are clickable.
		if hit.Kind != HitTab && hit.Kind != HitHint {
			t.Errorf("help frame exposed unexpected hit %+v", hit)
		}
	}
	out := h.view()
	mustContain(t, out, "全局")
	mustContain(t, out, "鼠标")
	mustContain(t, out, "双击列表行")
	mustContain(t, out, "Ctrl+P/N")
	// Typing printable characters inside help does nothing (no query, no view switch).
	h.text("2q?")
	if h.m.help && h.m.ViewName() == ViewPlaces && h.m.Query() == "" {
		// still in help, view untouched, query untouched
	} else {
		t.Errorf("printable keys in help: help=%v view=%v query=%q", h.m.help, h.m.ViewName(), h.m.Query())
	}
	// Esc closes help and returns to the previous view.
	h.special(tea.KeyEsc)
	if h.m.help || h.m.ViewName() != ViewPlaces {
		t.Errorf("after Esc: help=%v view=%v", h.m.help, h.m.ViewName())
	}
	if h.m.quitCalled {
		t.Error("Esc closing help must not quit")
	}
	// Tab while help is open closes help and switches view.
	h.special(tea.KeyF1)
	h.special(tea.KeyTab)
	if h.m.help || h.m.ViewName() != ViewFiles {
		t.Errorf("Tab from help: help=%v view=%v", h.m.help, h.m.ViewName())
	}
	// F1 toggles help closed too.
	h.special(tea.KeyF1)
	h.special(tea.KeyF1)
	if h.m.help {
		t.Error("F1 should close help")
	}
	// Ctrl+C quits even from help.
	h.special(tea.KeyF1)
	h.special(tea.KeyCtrlC)
	if !h.m.quitCalled {
		t.Error("Ctrl+C in help should quit")
	}
}

func TestAppsLaunchGUIAndFailureToast(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.selectApp("Visual Studio Code")
	cmd := h.special(tea.KeyEnter)
	msg := h.run(cmd)
	if len(h.bgCalls) != 1 {
		t.Fatalf("bg calls = %+v", h.bgCalls)
	}
	call := h.bgCalls[0]
	if strings.Join(call.argv, " ") != "code --unity-launch" || call.dir != h.dir {
		t.Errorf("bg call = %+v", call)
	}
	if call.log != filepath.Join(h.paths.CacheDir, "launch.log") {
		t.Errorf("log path = %q", call.log)
	}
	lr, ok := msg.(launchResultMsg)
	if !ok || lr.err != nil || !lr.ok {
		t.Fatalf("launch msg = %#v", msg)
	}
	h.update(lr)
	if h.m.toast == nil || !strings.Contains(h.m.toast.text, "已启动 Visual Studio Code") || h.m.toast.kind != ToastOK {
		t.Errorf("success toast = %+v", h.m.toast)
	}
	if got := h.m.usage["lnx:code"].Count; got != 1 {
		t.Errorf("usage count = %d", got)
	}
	// Preview now reports the launch count.
	pane := h.m.buildPreviewPane(computeGeometry(100, 28, ViewApps, false), h.now)
	found := false
	for _, kv := range pane.kv {
		if kv.key == "启动" && strings.Contains(kv.value, "1 次") {
			found = true
		}
	}
	if !found {
		t.Errorf("preview kv = %+v", pane.kv)
	}

	// Immediate failure with launch.log tail.
	h.bgErr = errors.New("exit status 1")
	h.bgWriteLog = "Gtk-WARNING: cannot open display: :0\nfatal: boom\n"
	h.bgCalls = nil
	cmd = h.special(tea.KeyEnter)
	msg = h.run(cmd)
	if len(h.bgCalls) != 1 {
		t.Fatalf("failure launch bg calls = %+v", h.bgCalls)
	}
	lr, ok = msg.(launchResultMsg)
	if !ok || lr.err == nil || !strings.Contains(lr.logTail, "fatal: boom") {
		t.Fatalf("failure msg = %#v", msg)
	}
	h.update(lr)
	if h.m.toast == nil || h.m.toast.kind != ToastErr {
		t.Fatalf("failure toast = %+v", h.m.toast)
	}
	mustContain(t, h.m.toast.text, "启动 Visual Studio Code 失败")
	mustContain(t, h.m.toast.text, "fatal: boom")
	if got := h.m.usage["lnx:code"].Count; got != 2 {
		t.Errorf("usage count after failure = %d", got)
	}
	// Start error (missing binary).
	h.bgErr = nil
	h.bgStartErr = errors.New("exec: not found")
	cmd = h.special(tea.KeyEnter)
	h.update(h.run(cmd))
	if len(h.bgCalls) != 2 {
		t.Fatalf("start error bg call not recorded")
	}
	if h.m.toast == nil || h.m.toast.kind != ToastErr {
		t.Errorf("start error toast = %+v", h.m.toast)
	}
}

func TestAppsLaunchWindowsAndCLI(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	// Windows .lnk launches through cmd.exe /c start "" "<winpath>".
	h.selectApp("Windows Terminal")
	cmd := h.special(tea.KeyEnter)
	msg := h.run(cmd)
	if len(h.bgCalls) != 1 {
		t.Fatalf("bg calls = %+v", h.bgCalls)
	}
	wantArgv := []string{"/fake/cmd.exe", "/c", "start", "", `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Windows Terminal.lnk`}
	if strings.Join(h.bgCalls[0].argv, "\x00") != strings.Join(wantArgv, "\x00") {
		t.Errorf("windows argv = %#v", h.bgCalls[0].argv)
	}
	h.update(msg)

	// CLI app: tea.ExecProcess instead of a detached start, TUI stays alive.
	h.bgCalls = nil
	h.selectApp("docker")
	cmd = h.special(tea.KeyEnter)
	if len(h.bgCalls) != 0 {
		t.Errorf("CLI launch must not use StartBackground: %+v", h.bgCalls)
	}
	if len(h.execCalls) != 1 {
		t.Fatalf("exec calls = %+v", h.execCalls)
	}
	ec := h.execCalls[0]
	if ec.Dir != h.dir {
		t.Errorf("CLI dir = %q, want %q", ec.Dir, h.dir)
	}
	if strings.Join(ec.Args, " ") != "/usr/bin/docker ps" {
		t.Errorf("CLI args = %v", ec.Args)
	}
	if h.execCb == nil {
		t.Fatal("ExecProcess callback missing")
	}
	if h.m.quitCalled {
		t.Error("launching a CLI app must not quit wsl-hub")
	}
	// Simulate CLI exit code 2.
	exitErr := exec.Command("sh", "-c", "exit 2").Run()
	exitMsg := h.execCb(exitErr)
	h.update(exitMsg)
	if h.m.toast == nil || h.m.toast.text != "docker 已退出（code 2）" || h.m.toast.kind != ToastErr {
		t.Errorf("CLI exit toast = %+v", h.m.toast)
	}
	// Exit code 0 is a success toast.
	h.update(h.execCb(nil))
	if h.m.toast == nil || h.m.toast.text != "docker 已退出（code 0）" || h.m.toast.kind != ToastOK {
		t.Errorf("CLI zero exit toast = %+v", h.m.toast)
	}
	if h.m.quitCalled {
		t.Error("TUI must keep running after CLI exits")
	}

	// Extra args from config.conf are appended to CLI launches.
	h.m.rules = config.ParseRunConf("docker=--format json\n")
	h.m.reapplyExtras()
	h.selectApp("docker")
	h.special(tea.KeyEnter)
	if len(h.execCalls) != 2 {
		t.Fatalf("exec calls = %d", len(h.execCalls))
	}
	if got := strings.Join(h.execCalls[1].Args, " "); got != "/usr/bin/docker ps --format json" {
		t.Errorf("CLI args with extras = %q", got)
	}
}

func TestEditExtraFlow(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	conf := h.paths.RunSelectorConf
	os.MkdirAll(filepath.Dir(conf), 0o755)
	os.WriteFile(conf, []byte("# run selector\ngodot=--editor\n"), 0o644)
	h.m.loadRules()
	h.selectApp("Visual Studio Code")
	h.special(tea.KeyCtrlE)
	if len(h.execCalls) != 1 {
		t.Fatalf("editor exec calls = %d", len(h.execCalls))
	}
	ec := h.execCalls[0]
	if !strings.Contains(strings.Join(ec.Args, " "), "vi") || ec.Args[len(ec.Args)-1] != conf {
		t.Errorf("editor args = %v", ec.Args)
	}
	data, _ := os.ReadFile(conf)
	mustContain(t, string(data), "# run selector")
	mustContain(t, string(data), "godot=--editor")
	if strings.Count(string(data), "code=") != 1 {
		t.Errorf("expected code= template once: %q", string(data))
	}
	// User fills in the args and exits the editor.
	os.WriteFile(conf, []byte("# run selector\ngodot=--editor\ncode=--new-window\n"), 0o644)
	h.update(editorDoneMsg{key: "code"})
	app, _ := h.m.selectedApp()
	if app.ExtraArgs != "--new-window" || app.CommandLine() != "code --unity-launch --new-window" {
		t.Errorf("app extras after edit = %+v", app)
	}
	if h.m.toast == nil || h.m.toast.kind != ToastOK {
		t.Errorf("edit toast = %+v", h.m.toast)
	}
	// Editing again does not append a duplicate line.
	h.special(tea.KeyCtrlE)
	data, _ = os.ReadFile(conf)
	if strings.Count(string(data), "code=") != 1 {
		t.Errorf("duplicate code= line: %q", string(data))
	}
}

func TestBookmarkAddAndDeleteWithConfirm(t *testing.T) {
	h := newHarness(t)
	conf := h.paths.DirSelectorConf
	os.MkdirAll(filepath.Dir(conf), 0o755)
	os.WriteFile(conf, []byte("# my dirs\n项目|~/code\n"), 0o644)
	h.m.reloadBookmarks()

	// Files view: Ctrl+B bookmarks the current directory.
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlB)
	data, _ := os.ReadFile(conf)
	mustContain(t, string(data), "# my dirs")
	mustContain(t, string(data), "kura|"+h.dir)
	if len(h.m.bookmarks) != 2 {
		t.Fatalf("bookmarks = %+v", h.m.bookmarks)
	}
	if h.m.toast == nil || h.m.toast.kind != ToastOK {
		t.Errorf("bookmark toast = %+v", h.m.toast)
	}
	// Pressing Ctrl+B again skips duplicates.
	h.special(tea.KeyCtrlB)
	data, _ = os.ReadFile(conf)
	if strings.Count(string(data), "kura|"+h.dir) != 1 {
		t.Errorf("duplicate bookmark written: %q", string(data))
	}
	if h.m.toast == nil || h.m.toast.kind != ToastInfo {
		t.Errorf("duplicate bookmark toast = %+v", h.m.toast)
	}

	// Places view: select the kura bookmark and delete with confirmation.
	h.goView(ViewPlaces)
	idx := -1
	for i, p := range h.m.visiblePlaces() {
		if p.Path == h.dir {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("kura bookmark missing: %+v", h.m.visiblePlaces())
	}
	h.m.cursor[ViewPlaces] = idx
	h.m.refreshPreview()
	h.special(tea.KeyCtrlD)
	if h.m.confirm == nil {
		t.Fatal("Ctrl+D should open the confirm modal")
	}
	// n cancels.
	h.rune('n')
	if h.m.confirm != nil {
		t.Error("n should cancel the modal")
	}
	data, _ = os.ReadFile(conf)
	mustContain(t, string(data), "kura|"+h.dir)

	// y confirms the deletion (modal keys stay y/n).
	h.special(tea.KeyCtrlD)
	h.rune('y')
	if h.m.confirm != nil {
		t.Error("confirm should be cleared")
	}
	data, _ = os.ReadFile(conf)
	if strings.Contains(string(data), "kura|") {
		t.Errorf("bookmark not removed: %q", string(data))
	}
	mustContain(t, string(data), "# my dirs")
	mustContain(t, string(data), "项目|~/code")
	if len(h.m.bookmarks) != 1 {
		t.Errorf("bookmarks after delete = %+v", h.m.bookmarks)
	}
	// Esc also cancels the confirmation.
	h.m.cursor[ViewPlaces] = 0
	h.m.refreshPreview()
	h.special(tea.KeyCtrlD)
	h.special(tea.KeyEsc)
	if h.m.confirm != nil {
		t.Error("Esc should cancel the modal")
	}
	// Bookmarking a place whose path is already covered is reported as a
	// duplicate and does not rewrite the file.
	h.m.cursor[ViewPlaces] = 0
	h.m.refreshPreview()
	h.special(tea.KeyCtrlB)
	if h.m.toast == nil || h.m.toast.kind != ToastInfo {
		t.Errorf("duplicate place bookmark toast = %+v", h.m.toast)
	}
	data, _ = os.ReadFile(conf)
	if strings.Count(string(data), "code|") != 0 {
		t.Errorf("duplicate path written: %q", string(data))
	}
	// A recent place that is not bookmarked yet is added by Ctrl+B.
	h.update(recentLoadedMsg{items: []places.RecentItem{{Path: h.dir, Score: 5}}})
	all := h.m.visiblePlaces()
	recentIdx := -1
	for i, p := range all {
		if p.Group == places.GroupRecent {
			recentIdx = i
		}
	}
	if recentIdx < 0 {
		t.Fatalf("recent place missing: %+v", all)
	}
	h.m.cursor[ViewPlaces] = recentIdx
	h.m.refreshPreview()
	h.special(tea.KeyCtrlB)
	data, _ = os.ReadFile(conf)
	mustContain(t, string(data), "kura|"+h.dir)
	if h.m.toast == nil || h.m.toast.kind != ToastOK {
		t.Errorf("place bookmark toast = %+v", h.m.toast)
	}
	// Deleting a non-bookmark row is refused with an info toast.
	all = h.m.visiblePlaces()
	for i, p := range all {
		if p.Group != places.GroupBookmark {
			h.m.cursor[ViewPlaces] = i
			h.m.refreshPreview()
			h.special(tea.KeyCtrlD)
			if h.m.confirm != nil {
				t.Error("non-bookmark must not open confirm")
			}
			if h.m.toast == nil || h.m.toast.kind != ToastInfo {
				t.Errorf("non-bookmark toast = %+v", h.m.toast)
			}
			break
		}
	}
}

func TestPlacesEnterRecentAndZoxide(t *testing.T) {
	h := newHarness(t)
	conf := h.paths.DirSelectorConf
	os.MkdirAll(filepath.Dir(conf), 0o755)
	os.WriteFile(conf, []byte("项目|"+h.home+"\n"), 0o644)
	h.m.reloadBookmarks()
	h.update(recentLoadedMsg{items: []places.RecentItem{{Path: h.dir, Score: 12}}})
	h.goView(ViewPlaces)
	items := h.m.visiblePlaces()
	if len(items) != 2 || items[0].Path != h.home || items[1].Path != h.dir || items[1].Group != places.GroupRecent {
		t.Fatalf("places = %+v", items)
	}
	// Enter on the bookmark switches to Files and changes directory.
	h.m.cursor[ViewPlaces] = 0
	h.m.refreshPreview()
	h.special(tea.KeyEnter)
	if h.m.ViewName() != ViewFiles {
		t.Fatalf("view after places Enter = %v", h.m.ViewName())
	}
	if h.m.Dir() != h.home {
		t.Errorf("dir = %q, want %q", h.m.Dir(), h.home)
	}
	if v := h.m.visits[h.home]; v.Count != 1 || !v.Last.Equal(h.now) {
		t.Errorf("visit = %+v", v)
	}
	// The preview for the selected entry is loaded asynchronously.
	h.settlePreview()
	if h.m.previewKey != "file:"+h.m.entries[0].Path {
		t.Errorf("preview key = %q", h.m.previewKey)
	}
	// Place filter state.
	h.goView(ViewPlaces)
	h.clickChipID(t, "placefilter:bookmarks")
	if h.m.placeFilter != PlaceFilterBookmarks {
		t.Errorf("place filter = %v", h.m.placeFilter)
	}
	if got := h.m.visiblePlaces(); len(got) != 1 || got[0].Name != "项目" {
		t.Errorf("filtered places = %+v", got)
	}
	h.clickChipID(t, "placefilter:bookmarks") // toggle back to all
	if h.m.placeFilter != PlaceFilterAll {
		t.Errorf("place filter toggle = %v", h.m.placeFilter)
	}
}

// clickChipID clicks a filter chip in the current frame by its hit ID.
func (h *testHarness) clickChipID(t *testing.T, id string) {
	t.Helper()
	h.syncFrame()
	f := BuildFrame(h.m)
	for _, hit := range f.HitsOfKind(HitChip) {
		if hit.ID == id {
			h.click(hit.Rect.X+hit.Rect.W/2, hit.Rect.Y)
			return
		}
	}
	t.Fatalf("chip %q not found in frame", id)
}

func TestFilesNavigationHiddenParentAndRefresh(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	names := func() []string {
		var out []string
		for _, e := range h.m.visibleFiles() {
			out = append(out, e.Name)
		}
		return out
	}
	got := names()
	want := []string{"..", "internal", "big.txt", "main.go", "README.md"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("entries = %v, want %v", got, want)
	}
	// Enter on a directory navigates into it.
	h.selectFile("internal")
	h.special(tea.KeyEnter)
	if h.m.Dir() != filepath.Join(h.dir, "internal") {
		t.Fatalf("dir after Enter = %q", h.m.Dir())
	}
	if v := h.m.visits[h.m.Dir()]; v.Count != 1 {
		t.Errorf("visit not recorded: %+v", v)
	}
	// Backspace goes to the parent and selects the directory we came from.
	h.special(tea.KeyBackspace)
	if h.m.Dir() != h.dir {
		t.Fatalf("dir after Backspace = %q", h.m.Dir())
	}
	sel, ok := h.m.selectedEntry()
	if !ok || sel.Name != "internal" {
		t.Errorf("parent selection = %+v ok=%v", sel, ok)
	}
	// h is plain query text now; it must not navigate.
	h.selectFile("internal")
	h.special(tea.KeyEnter)
	h.text("h")
	if h.m.Dir() != filepath.Join(h.dir, "internal") || h.m.Query() != "h" {
		t.Errorf("typing h navigated or failed to filter: dir=%q query=%q", h.m.Dir(), h.m.Query())
	}
	h.special(tea.KeyEsc)
	h.special(tea.KeyBackspace)
	if h.m.Dir() != h.dir {
		t.Errorf("Backspace did not go to parent: %q", h.m.Dir())
	}
	// Parent row via Enter.
	h.selectFile("..")
	h.special(tea.KeyEnter)
	if h.m.Dir() != filepath.Dir(h.dir) {
		t.Errorf(".. row Enter: %q", h.m.Dir())
	}
	// Back to work.
	h.m.dir = h.dir
	h.m.reloadFiles(false)
	// F2 toggles hidden files; '.' is query text.
	h.special(tea.KeyF2)
	found := false
	for _, n := range names() {
		if n == ".env" || n == ".git" {
			found = true
		}
	}
	if !found {
		t.Errorf("hidden files not shown: %v", names())
	}
	h.special(tea.KeyF2)
	for _, n := range names() {
		if n == ".env" || n == ".git" {
			t.Errorf("hidden files still shown: %v", names())
		}
	}
	// Ctrl+R refresh picks up new files.
	os.WriteFile(filepath.Join(h.dir, "new.txt"), []byte("x"), 0o644)
	h.special(tea.KeyCtrlR)
	seen := false
	for _, n := range names() {
		if n == "new.txt" {
			seen = true
		}
	}
	if !seen {
		t.Errorf("refresh did not pick up new.txt: %v", names())
	}
	// The filter applies to file names and keeps the parent row; a non-empty
	// query selects the first real match (not the parent row) so Enter opens it.
	h.text("main")
	if got := names(); strings.Join(got, ",") != "..,main.go" {
		t.Errorf("filtered files = %v", got)
	}
	if sel, ok := h.m.selectedEntry(); !ok || sel.Name != "main.go" {
		t.Errorf("filter should select first match, got %+v ok=%v", sel, ok)
	}
	// Esc clears.
	h.special(tea.KeyEsc)
	if h.m.Query() != "" {
		t.Errorf("query after Esc = %q", h.m.Query())
	}
	// Typing a directory name and pressing Enter enters it and clears the query.
	h.text("int")
	if sel, ok := h.m.selectedEntry(); !ok || sel.Name != "internal" {
		t.Errorf("filter int selection = %+v ok=%v", sel, ok)
	}
	h.special(tea.KeyEnter)
	if h.m.Dir() != filepath.Join(h.dir, "internal") {
		t.Errorf("dir after filter+Enter = %q", h.m.Dir())
	}
	if h.m.Query() != "" {
		t.Errorf("file query should reset on navigation: %q", h.m.Query())
	}
}

func TestFilesOpenCopyAndPreviewButtons(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("main.go")
	wslPath := filepath.Join(h.dir, "main.go")
	wantWin := `\\wsl.localhost\Ubuntu-24.04` + strings.ReplaceAll(wslPath, "/", `\`)

	// Ctrl+Shift+Y copies the WSL path via clip.exe (CSI-u sequence; most
	// terminals collapse this chord to Ctrl+Y, see README).
	cmd := h.ctrlShiftY()
	h.update(h.run(cmd))
	clips := 0
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/clip.exe" && c.In == wslPath {
			clips++
		}
	}
	if clips != 1 {
		t.Fatalf("clip calls = %+v", h.fake.Calls)
	}
	if h.m.toast == nil || h.m.toast.text != "已复制 WSL 路径到剪贴板" {
		t.Errorf("WSL copy toast = %+v", h.m.toast)
	}

	// Ctrl+Y copies the Windows path (converted via fake wslpath).
	h.fake.Calls = nil
	cmd = h.special(tea.KeyCtrlY)
	h.update(h.run(cmd))
	foundWin := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/clip.exe" && c.In == wantWin {
			foundWin = true
		}
	}
	if !foundWin {
		t.Errorf("windows clip not found in %+v (want %q)", h.fake.Calls, wantWin)
	}
	if h.m.toast == nil || h.m.toast.text != "已复制 Windows 路径到剪贴板" {
		t.Errorf("Windows copy toast = %+v", h.m.toast)
	}

	// Typing y / Y / w / . must only edit the query (no clipboard/open).
	h.fake.Calls = nil
	h.text("yYw.")
	if h.m.Query() != "yYw." || len(h.fake.Calls) != 0 || h.m.showHidden {
		t.Fatalf("printable keys triggered actions: query=%q calls=%+v hidden=%v", h.m.Query(), h.fake.Calls, h.m.showHidden)
	}
	h.special(tea.KeyEsc)
	if h.m.Query() != "" {
		t.Fatalf("Esc did not clear query: %q", h.m.Query())
	}
	h.selectFile("main.go")

	// Ctrl+W opens the file with the Windows default program.
	h.fake.Calls = nil
	cmd = h.special(tea.KeyCtrlW)
	h.update(h.run(cmd))
	foundOpen := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/cmd.exe" && len(c.Args) >= 4 && c.Args[1] == "start" && c.Args[3] == wantWin {
			foundOpen = true
		}
	}
	if !foundOpen {
		t.Errorf("cmd start not called: %+v", h.fake.Calls)
	}
	if h.m.toast == nil || h.m.toast.kind != ToastOK {
		t.Errorf("open toast = %+v", h.m.toast)
	}
	// Ctrl+W on a directory is refused with an info toast.
	h.fake.Calls = nil
	h.selectFile("internal")
	h.special(tea.KeyCtrlW)
	if len(h.fake.Calls) != 0 {
		t.Errorf("Ctrl+W on directory should not open anything: %+v", h.fake.Calls)
	}
	if h.m.toast == nil || h.m.toast.kind != ToastInfo {
		t.Errorf("dir open toast = %+v", h.m.toast)
	}

	// Preview action buttons trigger the same actions as their shortcuts.
	h.fake.Calls = nil
	h.selectFile("main.go")
	h.syncFrame()
	f := BuildFrame(h.m)
	buttons := map[string]Hit{}
	for _, hit := range f.HitsOfKind(HitButton) {
		buttons[hit.ID] = hit
	}
	for _, id := range []string{"file:explorer", "file:openwin", "file:copy", "file:copywsl"} {
		if _, ok := buttons[id]; !ok {
			t.Fatalf("missing preview button %q in %+v", id, f.HitsOfKind(HitButton))
		}
	}
	// Click 资源管理器 -> explorer.exe /select,"<win path>".
	hit := buttons["file:explorer"]
	cmd = h.click(hit.Rect.X+1, hit.Rect.Y)
	h.update(h.run(cmd))
	explorerSelect := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" && len(c.Args) == 1 && c.Args[0] == "/select,"+wantWin {
			explorerSelect = true
		}
	}
	if !explorerSelect {
		t.Errorf("explorer select not called: %+v", h.fake.Calls)
	}
	// Click Windows 打开.
	h.fake.Calls = nil
	hit = buttons["file:openwin"]
	cmd = h.click(hit.Rect.X+1, hit.Rect.Y)
	h.update(h.run(cmd))
	startCalled := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/cmd.exe" && len(c.Args) >= 4 && c.Args[1] == "start" {
			startCalled = true
		}
	}
	if !startCalled {
		t.Errorf("Windows open button calls = %+v", h.fake.Calls)
	}
	// Click 复制 Win 路径 (copies Windows path).
	h.fake.Calls = nil
	hit = buttons["file:copy"]
	cmd = h.click(hit.Rect.X+1, hit.Rect.Y)
	h.update(h.run(cmd))
	foundClip := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/clip.exe" && c.In == wantWin {
			foundClip = true
		}
	}
	if !foundClip {
		t.Errorf("copy button clip calls = %+v", h.fake.Calls)
	}
	// Click 复制 WSL 路径 (copies WSL path; works in every terminal).
	h.fake.Calls = nil
	hit = buttons["file:copywsl"]
	cmd = h.click(hit.Rect.X+1, hit.Rect.Y)
	h.update(h.run(cmd))
	foundClip = false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/clip.exe" && c.In == wslPath {
			foundClip = true
		}
	}
	if !foundClip {
		t.Errorf("copy WSL button clip calls = %+v", h.fake.Calls)
	}
}

func TestExplorerAliasesAndArgs(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("main.go")
	// Alt+Enter is the reliable Ctrl+Enter alias.
	cmd := h.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if cmd == nil {
		t.Fatal("Alt+Enter should trigger explorer")
	}
	h.update(h.run(cmd))
	wantWin := `\\wsl.localhost\Ubuntu-24.04` + strings.ReplaceAll(filepath.Join(h.dir, "main.go"), "/", `\`)
	selectArg := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" && len(c.Args) == 1 && c.Args[0] == "/select,"+wantWin {
			selectArg = true
		}
	}
	if !selectArg {
		t.Errorf("Alt+Enter explorer calls = %+v", h.fake.Calls)
	}
	if h.m.toast == nil || h.m.toast.text != "已在 Windows 资源管理器打开" {
		t.Errorf("explorer toast = %+v", h.m.toast)
	}
	// Ctrl+Enter on a directory opens the directory itself.
	h.fake.Calls = nil
	h.selectFile("internal")
	cmd = h.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	h.update(h.run(cmd))
	dirWin := `\\wsl.localhost\Ubuntu-24.04` + strings.ReplaceAll(filepath.Join(h.dir, "internal"), "/", `\`)
	found := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" && len(c.Args) == 1 && c.Args[0] == dirWin {
			found = true
		}
	}
	if !found {
		t.Errorf("dir explorer calls = %+v", h.fake.Calls)
	}
	// CSI-u Ctrl+Enter arrives as an unknown CSI message (Stringer).
	h.fake.Calls = nil
	csi := csiString("?CSI[49 51 59 53 117]?")
	_, cmd = h.m.Update(csi)
	if cmd == nil {
		t.Fatal("CSI Ctrl+Enter should trigger explorer")
	}
	_ = cmd()
	explorerCalled := false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" {
			explorerCalled = true
		}
	}
	if !explorerCalled {
		t.Errorf("CSI explorer calls = %+v", h.fake.Calls)
	}
	// ParseUnknownCSI directly.
	raw, ok := ParseUnknownCSI("?CSI[49 51 59 53 117]?")
	if !ok || raw != "\x1b[13;5u" {
		t.Errorf("ParseUnknownCSI = %q %v", raw, ok)
	}
	if _, ok := ParseUnknownCSI("not-csi"); ok {
		t.Error("invalid CSI should not parse")
	}
	// App view: Linux app opens its source directory; Windows app selects the lnk.
	h.setApps()
	h.goView(ViewApps)
	h.selectApp("Visual Studio Code")
	h.fake.Calls = nil
	cmd = h.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	h.update(h.run(cmd))
	wantDir := `\\wsl.localhost\Ubuntu-24.04` + strings.ReplaceAll(filepath.Join(h.home, ".local/share/applications"), "/", `\`)
	found = false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" && len(c.Args) == 1 && c.Args[0] == wantDir {
			found = true
		}
	}
	if !found {
		t.Errorf("app reveal calls = %+v (want %q)", h.fake.Calls, wantDir)
	}
	h.fake.Calls = nil
	h.selectApp("Windows Terminal")
	cmd = h.key(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	h.update(h.run(cmd))
	found = false
	for _, c := range h.fake.Calls {
		if c.Name == "/fake/explorer.exe" && len(c.Args) == 1 &&
			c.Args[0] == `/select,C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Windows Terminal.lnk` {
			found = true
		}
	}
	if !found {
		t.Errorf("windows app reveal calls = %+v", h.fake.Calls)
	}
}

type csiString string

func (c csiString) String() string { return string(c) }

func TestZoxideRecentAndPlaceFiltersKeys(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewPlaces)
	h.update(recentLoadedMsg{items: []places.RecentItem{
		{Path: h.dir, Score: 9},
		{Path: h.home, Score: 3},
	}})
	got := h.m.visiblePlaces()
	if len(got) != 2 || got[0].Group != places.GroupRecent {
		t.Fatalf("places after zoxide = %+v", got)
	}
	// Cursor clamping when items disappear.
	h.m.cursor[ViewPlaces] = 1
	h.m.refreshPreview()
	h.update(recentLoadedMsg{items: []places.RecentItem{{Path: h.dir, Score: 1}}})
	if h.m.cursor[ViewPlaces] != 0 {
		t.Errorf("cursor not clamped: %d", h.m.cursor[ViewPlaces])
	}
	// Filter chips can be clicked.
	h.clickChipID(t, "placefilter:recent")
	if h.m.placeFilter != PlaceFilterRecent {
		t.Errorf("filter = %v", h.m.placeFilter)
	}
	if got := h.m.visiblePlaces(); len(got) != 1 || got[0].Group != places.GroupRecent {
		t.Errorf("recent places = %+v", got)
	}
	h.clickChipID(t, "placefilter:all")
	if h.m.placeFilter != PlaceFilterAll {
		t.Errorf("filter all = %v", h.m.placeFilter)
	}
	// Refreshing Places reloads dirs.conf.
	os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755)
	os.WriteFile(h.paths.DirSelectorConf, []byte("项目|"+h.home+"\n"), 0o644)
	h.special(tea.KeyCtrlR)
	if len(h.m.bookmarks) != 1 {
		t.Errorf("bookmarks after refresh = %+v", h.m.bookmarks)
	}
}

func TestWindowResizeAndSmallTerminal(t *testing.T) {
	h := newHarness(t)
	h.update(tea.WindowSizeMsg{Width: 120, Height: 32})
	if h.m.width != 120 || h.m.height != 32 {
		t.Errorf("size = %dx%d", h.m.width, h.m.height)
	}
	out := h.view()
	lines := strings.Split(out, "\n")
	if len(lines) != 32 {
		t.Errorf("rendered %d lines, want 32", len(lines))
	}
	// 80x24 is the minimum fully supported layout.
	h.update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := strings.Count(h.view(), "\n") + 1; got != 24 {
		t.Errorf("80x24 rendered %d lines", got)
	}
	// Tiny terminals degrade to a warning without panicking.
	h.update(tea.WindowSizeMsg{Width: 40, Height: 8})
	out = h.view()
	mustContain(t, out, "终端窗口太小")
	if got := strings.Count(out, "\n") + 1; got != 8 {
		t.Errorf("tiny rendered %d lines", got)
	}
	// Filter helpers handle degenerate input safely.
	f := &Frame{}
	if f.HitAt(1, 1) != nil || f.WheelTarget(1, 1) != WheelList {
		t.Error("nil-safe frame helpers misbehaved")
	}
}

func TestNoMouseOptionIgnoresClicks(t *testing.T) {
	h := newHarness(t, func(o *Options) { o.NoMouse = true })
	h.setApps()
	h.syncFrame()
	f := BuildFrame(h.m)
	var row *Hit
	for _, hit := range f.HitsOfKind(HitRow) {
		if hit.Index == 2 {
			cp := hit
			row = &cp
		}
	}
	if row == nil {
		t.Fatal("no row hit found")
	}
	h.click(row.Rect.X+2, row.Rect.Y)
	if h.m.cursor[ViewApps] != 0 {
		t.Errorf("mouse disabled but cursor moved to %d", h.m.cursor[ViewApps])
	}
}

func TestAppFilterChipClicks(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.clickChipID(t, "appfilter:windows")
	if h.m.appFilter != AppFilterWindows {
		t.Fatalf("filter = %v", h.m.appFilter)
	}
	if got := h.m.visibleApps(); len(got) != 1 || got[0].Name != "Windows Terminal" {
		t.Errorf("filtered = %+v", got)
	}
	h.clickChipID(t, "appfilter:gui")
	if h.m.appFilter != AppFilterGUI {
		t.Errorf("filter after gui chip = %v", h.m.appFilter)
	}
	h.clickChipID(t, "appfilter:gui") // clicking the active chip returns to all
	if h.m.appFilter != AppFilterAll {
		t.Errorf("filter toggle = %v", h.m.appFilter)
	}
	// Refresh key on Files view reports a toast.
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	if h.m.toast == nil || h.m.toast.kind != ToastOK {
		t.Errorf("files refresh toast = %+v", h.m.toast)
	}
}

func TestPreviewBodyRenderingTextAndBinary(t *testing.T) {
	h := newHarness(t)
	os.WriteFile(filepath.Join(h.dir, "blob.bin"), []byte{0, 1, 2, 3}, 0o644)
	h.goView(ViewFiles)
	h.special(tea.KeyCtrlR)
	h.selectFile("main.go")
	h.settlePreview()
	out := h.view()
	mustContain(t, out, "package main")
	mustContain(t, out, "-rw-r--r--")
	mustContain(t, out, "GO")
	h.selectFile("blob.bin")
	h.settlePreview()
	out = h.view()
	mustContain(t, out, "二进制")
	mustContain(t, out, "无法预览")
	// Dir preview lists top entries.
	h.selectFile("internal")
	h.settlePreview()
	out = h.view()
	mustContain(t, out, "ui/")
	mustContain(t, out, "目录预览")
	mustContain(t, out, "1 个目录 · 0 个文件")
	_ = files.MaxDirTop
}
