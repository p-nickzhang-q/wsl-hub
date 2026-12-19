package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/files"
)

func visibleAppNames(m *Model) []string {
	var out []string
	for _, a := range m.visibleApps() {
		out = append(out, a.Name)
	}
	return out
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestPreviewAsyncDebouncedAndCoalesced(t *testing.T) {
	if PreviewDebounce < 60*time.Millisecond || PreviewDebounce > 120*time.Millisecond {
		t.Errorf("PreviewDebounce = %v, want 60–120ms", PreviewDebounce)
	}
	h := newHarness(t)
	h.goView(ViewFiles)
	h.settlePreview() // initial ".." preview
	if h.m.previewKey != h.m.selectionKey() {
		t.Fatalf("initial preview not settled: key=%q want=%q", h.m.previewKey, h.m.selectionKey())
	}
	h.loadPreviewCalls, h.statDirCalls = 0, 0

	// Rapid selection changes: every key press moves the cursor immediately
	// and renders, but no preview I/O runs while the user is still moving.
	for i := 0; i < 12; i++ {
		h.special(tea.KeyDown)
		_ = h.view()
	}
	if h.loadPreviewCalls != 0 || h.statDirCalls != 0 {
		t.Fatalf("preview I/O during rapid movement: loads=%d stats=%d", h.loadPreviewCalls, h.statDirCalls)
	}
	sel, ok := h.m.selectedEntry()
	if !ok || sel.Name != "README.md" {
		t.Fatalf("cursor did not move immediately: %+v", sel)
	}
	wantKey := h.m.selectionKey()
	if h.m.previewKey == wantKey {
		t.Fatal("preview should still be pending")
	}
	if h.m.previewPendingGen != h.m.previewGen || h.m.previewGen == 0 {
		t.Fatalf("pending=%d gen=%d, want one debounce pending for latest gen", h.m.previewPendingGen, h.m.previewGen)
	}

	// A stale debounce timer (from an earlier generation) must not load.
	_, staleCmd := h.m.Update(previewDueMsg{gen: h.m.previewGen - 3})
	h.syncFrame()
	if staleCmd != nil {
		t.Errorf("stale timer returned cmd %T", staleCmd)
	}
	if h.loadPreviewCalls != 0 {
		t.Fatalf("stale timer triggered a load: %d", h.loadPreviewCalls)
	}

	// The timer for the current generation returns the load command only.
	_, loadCmd := h.m.Update(previewDueMsg{gen: h.m.previewGen})
	h.syncFrame()
	if loadCmd == nil {
		t.Fatal("current debounce timer should return the preview load cmd")
	}
	// A stale load result (old gen or old key) is discarded.
	h.update(previewLoadedMsg{gen: h.m.previewGen - 1, key: wantKey, preview: files.Preview{Kind: files.PreviewText, Lines: []string{"STALE-GEN"}}})
	h.update(previewLoadedMsg{gen: h.m.previewGen, key: "file:/stale", preview: files.Preview{Kind: files.PreviewText, Lines: []string{"STALE-KEY"}}})
	if h.m.previewKey == wantKey || h.m.previewKey == "file:/stale" {
		t.Fatalf("stale preview result applied: key=%q", h.m.previewKey)
	}
	// The real load result is applied and cached.
	h.update(loadCmd())
	if h.m.previewKey != wantKey {
		t.Fatalf("preview key = %q, want %q", h.m.previewKey, wantKey)
	}
	if h.loadPreviewCalls != 1 {
		t.Errorf("preview loads = %d, want exactly 1 for the final selection", h.loadPreviewCalls)
	}
	if !strings.Contains(h.view(), "# kura") {
		t.Errorf("loaded preview not rendered: %s", h.view())
	}

	// Revisiting a cached entry after another selection applies the cached
	// preview without touching disk again.
	h.special(tea.KeyUp) // move away (main.go)
	before := h.loadPreviewCalls
	h.settlePreview()
	if h.loadPreviewCalls != before+1 {
		t.Fatalf("moving to uncached entry should load once: %d -> %d", before, h.loadPreviewCalls)
	}
	before = h.loadPreviewCalls
	h.special(tea.KeyDown) // back to README.md (cached)
	h.settlePreview()
	if h.m.previewKey != wantKey {
		t.Errorf("cached preview not restored: %q", h.m.previewKey)
	}
	if h.loadPreviewCalls != before {
		t.Errorf("cached entry triggered I/O: %d -> %d", before, h.loadPreviewCalls)
	}
}

func TestSelectionImmediateWhilePreviewPending(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.settlePreview()
	h.loadPreviewCalls, h.statDirCalls = 0, 0
	h.selectFile("big.txt")
	// Cursor moved before the debounce fired; the view shows a loading
	// placeholder for the preview body rather than blocking or stale text.
	if h.m.previewKey == h.m.selectionKey() {
		t.Fatal("preview should not be loaded synchronously on selection")
	}
	out := h.view()
	if !strings.Contains(out, "载入预览") {
		t.Errorf("expected loading placeholder while pending, got: %s", out)
	}
	if strings.Contains(out, "40+ 行") {
		t.Error("loaded preview metadata rendered while pending")
	}
	if h.loadPreviewCalls != 0 {
		t.Errorf("LoadFilePreview called during selection: %d", h.loadPreviewCalls)
	}
	// Settling loads the preview once.
	h.settlePreview()
	out = h.view()
	if !strings.Contains(out, "40+ 行") || strings.Contains(out, "载入预览") {
		t.Errorf("preview not loaded after settle: %s", out)
	}
	if h.loadPreviewCalls != 1 {
		t.Errorf("loads after settle = %d, want 1", h.loadPreviewCalls)
	}
}

func TestViewIsPureNoDiskOrRunnerCalls(t *testing.T) {
	h := newHarness(t)
	h.goView(ViewFiles)
	h.selectFile("main.go")
	h.settlePreview()
	if h.loadPreviewCalls == 0 {
		t.Fatal("expected initial preview load")
	}

	// View itself never reads files, stats directories or runs commands.
	h.loadPreviewCalls, h.statDirCalls = 0, 0
	callsBefore := len(h.fake.Calls)
	for i := 0; i < 30; i++ {
		_ = h.view()
	}
	if h.loadPreviewCalls != 0 || h.statDirCalls != 0 {
		t.Fatalf("View did I/O: loads=%d stats=%d", h.loadPreviewCalls, h.statDirCalls)
	}
	if len(h.fake.Calls) != callsBefore {
		t.Fatalf("View invoked commands: %+v", h.fake.Calls[callsBefore:])
	}

	// Changing the file on disk is not re-read by View; cached preview stays
	// until an explicit refresh invalidates it.
	if err := os.WriteFile(filepath.Join(h.dir, "main.go"), []byte("CHANGED CONTENT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := h.view()
	if strings.Contains(out, "CHANGED CONTENT") {
		t.Error("View re-read the file from disk")
	}
	if !strings.Contains(out, "package main") {
		t.Errorf("cached preview missing from view: %s", out)
	}
	h.special(tea.KeyCtrlR)
	h.settlePreview()
	if out = h.view(); !strings.Contains(out, "CHANGED CONTENT") {
		t.Errorf("refresh did not reload preview: %s", out)
	}

	// Places preview: stats + Windows path load asynchronously; subsequent
	// frames do no I/O and no runner calls.
	os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755)
	os.WriteFile(h.paths.DirSelectorConf, []byte("kura|"+h.dir+"\n"), 0o644)
	h.m.reloadBookmarks()
	h.goView(ViewPlaces)
	h.settlePreview()
	h.loadPreviewCalls, h.statDirCalls = 0, 0
	callsBefore = len(h.fake.Calls)
	for i := 0; i < 30; i++ {
		_ = h.view()
	}
	if h.statDirCalls != 0 || h.loadPreviewCalls != 0 {
		t.Fatalf("places View did I/O: stats=%d loads=%d", h.statDirCalls, h.loadPreviewCalls)
	}
	if len(h.fake.Calls) != callsBefore {
		t.Fatalf("places View invoked runner: %+v", h.fake.Calls[callsBefore:])
	}
}

func TestAppsXToggleHidesWinExeByDefault(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.m.apps = append(h.m.apps, apps.App{
		ID: "exe:c:\\bin\\calc.exe", Name: "calc", Kind: apps.KindWindows, Type: apps.TypeGUI,
		WinPath: `C:\bin\calc.exe`, WinExe: true, Source: "Windows PATH", SourcePath: "/mnt/c/bin/calc.exe",
	})
	h.m.appsRev++
	h.m.refreshPreview()
	h.syncFrame()

	// Default 全部 excludes Windows PATH exe entries.
	names := visibleAppNames(h.m)
	if containsStr(names, "calc") {
		t.Fatalf("WinExe shown by default: %v", names)
	}
	if len(names) != 3 {
		t.Fatalf("default apps = %v, want 3", names)
	}
	// Windows filter also excludes them by default (Start Menu only).
	h.special(tea.KeyCtrlW)
	names = visibleAppNames(h.m)
	if len(names) != 1 || names[0] != "Windows Terminal" {
		t.Fatalf("Windows filter by default = %v", names)
	}
	// Searching does not reveal hidden exe entries.
	h.text("calc")
	if got := visibleAppNames(h.m); len(got) != 0 {
		t.Fatalf("search revealed hidden WinExe: %v", got)
	}
	h.special(tea.KeyEsc)
	h.special(tea.KeyCtrlW) // back to all

	// Ctrl+X shows Windows PATH exe entries; state is exposed on the chip.
	h.special(tea.KeyCtrlX)
	if !h.m.showWinExe {
		t.Fatal("Ctrl+X should enable WinExe entries")
	}
	if h.m.toast == nil || h.m.toast.kind != ToastInfo || !strings.Contains(h.m.toast.text, "显示") {
		t.Errorf("Ctrl+X toast = %+v", h.m.toast)
	}
	names = visibleAppNames(h.m)
	if !containsStr(names, "calc") || len(names) != 4 {
		t.Fatalf("apps with Ctrl+X on = %v", names)
	}
	h.text("calc")
	if got := visibleAppNames(h.m); len(got) != 1 || got[0] != "calc" {
		t.Fatalf("search with Ctrl+X on = %v", got)
	}
	h.special(tea.KeyEsc)
	h.special(tea.KeyCtrlW)
	if got := visibleAppNames(h.m); len(got) != 2 {
		t.Fatalf("Windows filter with Ctrl+X on = %v", got)
	}

	// The EXE chip toggles the same flag.
	f := BuildFrame(h.m)
	chips := hitsByID(f, HitChip)
	exeChip, ok := chips["appfilter:exe"]
	if !ok {
		t.Fatalf("missing EXE chip in %+v", chips)
	}
	h.click(exeChip.Rect.X+1, exeChip.Rect.Y)
	if h.m.showWinExe {
		t.Error("EXE chip click should disable WinExe entries")
	}
	h.syncFrame()
	f = BuildFrame(h.m)
	exeChip = hitsByID(f, HitChip)["appfilter:exe"]
	h.click(exeChip.Rect.X+1, exeChip.Rect.Y)
	if !h.m.showWinExe {
		t.Error("EXE chip click should enable WinExe entries")
	}
	// Ctrl+X toggles off again.
	h.special(tea.KeyCtrlX)
	if h.m.showWinExe {
		t.Error("Ctrl+X should toggle WinExe off")
	}
}

func TestAppsPreviewShowsSourceAndTarget(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.m.apps = append(h.m.apps, apps.App{
		ID: "exe:c:\\bin\\calc.exe", Name: "calc", Kind: apps.KindWindows, Type: apps.TypeGUI,
		WinPath: `C:\bin\calc.exe`, WinExe: true, Source: "Windows PATH", SourcePath: "/mnt/c/bin/calc.exe",
	})
	h.m.appsRev++
	h.m.showWinExe = true
	h.m.refreshPreview()
	g := computeGeometry(118, 32, ViewApps, false)

	h.selectApp("Windows Terminal")
	pane := h.m.buildPreviewPane(g, h.m.now())
	var source, target string
	for _, kv := range pane.kv {
		switch kv.key {
		case "来源":
			source = kv.value
		case "目标":
			target = kv.value
		}
	}
	if !strings.Contains(source, "Start Menu") || !strings.Contains(source, "/mnt/c/") {
		t.Errorf("lnk source = %q, want Start Menu + path", source)
	}
	if !strings.Contains(target, `C:\Windows\wt.exe`) {
		t.Errorf("lnk target = %q", target)
	}

	h.selectApp("calc")
	pane = h.m.buildPreviewPane(g, h.m.now())
	source = ""
	for _, kv := range pane.kv {
		if kv.key == "来源" {
			source = kv.value
		}
	}
	if !strings.Contains(source, "Windows PATH") || !strings.Contains(source, `/mnt/c/bin/calc.exe`) {
		t.Errorf("exe source = %q, want Windows PATH + exe path", source)
	}
	out := h.view()
	if !strings.Contains(out, "WIN") {
		t.Error("windows app row should keep WIN badge")
	}
}
