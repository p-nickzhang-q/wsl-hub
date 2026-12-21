package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/files"
	"wsl-hub/internal/places"
)

// TestTypingIdeaFiltersToIntelliJAndNeverOpensEditor is the regression test
// for the reported bug: typing "idea" appended i/d but 'e' opened $EDITOR
// (vim) on config.conf. All four letters must now be query text, "idea" must
// filter to IntelliJ IDEA, and no editor / launch command may run.
func TestTypingIdeaFiltersToIntelliJAndNeverOpensEditor(t *testing.T) {
	h := newHarness(t)
	h.setApps()
	h.m.apps = append(h.m.apps,
		apps.App{
			ID: "lnx:/apps/idea.desktop", Name: "IntelliJ IDEA", Kind: apps.KindLinux, Type: apps.TypeGUI,
			Command: "idea", Source: "~/.local/share/applications",
			SourcePath: filepath.Join(h.home, ".local/share/applications/idea.desktop"),
		},
		apps.App{
			ID: "lnx:/apps/idea-ce.desktop", Name: "IntelliJ IDEA Community", Kind: apps.KindLinux, Type: apps.TypeGUI,
			Command: "idea", Source: "~/.local/share/applications",
			SourcePath: filepath.Join(h.home, ".local/share/applications/idea-ce.desktop"),
		},
	)
	h.m.appsRev++
	h.m.clampCursor()
	h.m.refreshPreview()
	h.syncFrame()
	conf := h.paths.RunSelectorConf

	// Type the four letters one by one, as a real terminal delivers them.
	for _, r := range "idea" {
		h.rune(r)
	}
	if h.m.Query() != "idea" {
		t.Fatalf("query = %q, want %q", h.m.Query(), "idea")
	}
	if h.m.confirm != nil || h.m.quitCalled {
		t.Fatalf("typing idea triggered a modal or quit: confirm=%v quit=%v", h.m.confirm != nil, h.m.quitCalled)
	}
	if len(h.execCalls) != 0 || len(h.bgCalls) != 0 {
		t.Fatalf("typing idea ran commands: exec=%d bg=%d", len(h.execCalls), len(h.bgCalls))
	}
	if _, err := os.Stat(conf); err == nil {
		t.Fatalf("typing idea created/touched run-selector config.conf (editor opened?)")
	}
	got := visibleAppNames(h.m)
	if len(got) != 2 {
		t.Fatalf("visible apps for 'idea' = %v, want two IntelliJ entries", got)
	}
	for _, name := range got {
		if !strings.Contains(name, "IntelliJ IDEA") {
			t.Errorf("unexpected app %q for query idea", name)
		}
	}
	sel, ok := h.m.selectedApp()
	if !ok || sel.Name != "IntelliJ IDEA" {
		t.Fatalf("selected app = %+v, want IntelliJ IDEA", sel)
	}

	// Enter launches the selected (GUI) app in the background; still no editor.
	cmd := h.special(tea.KeyEnter)
	if len(h.execCalls) != 0 {
		t.Fatalf("Enter launched through ExecProcess (editor/CLI) instead of background: %d", len(h.execCalls))
	}
	msg := h.run(cmd)
	if _, ok := msg.(launchResultMsg); !ok {
		t.Fatalf("Enter launch msg = %#v, want launchResultMsg", msg)
	}
	if len(h.bgCalls) != 1 || h.bgCalls[0].argv[0] != "idea" {
		t.Fatalf("Enter launch bgCalls = %+v, want idea", h.bgCalls)
	}
	if _, err := os.Stat(conf); err == nil {
		t.Fatalf("launching IntelliJ IDEA touched config.conf")
	}
	if h.m.Query() != "idea" || h.m.ViewName() != ViewApps {
		t.Errorf("after launch: query=%q view=%v", h.m.Query(), h.m.ViewName())
	}
}

// TestAllPrintableCharactersTypeIntoQuery verifies that no printable
// character triggers an action in any view (formerly q/j/k/g/G/h/l/e/d/w/r/
// y/Y/b/./X/L/W/C/1/2/3/?/... were shortcuts).
func TestAllPrintableCharactersTypeIntoQuery(t *testing.T) {
	chars := "qwertyuiopasdfghjklzxcvbnmQWERTYUIOPASDFGHJKLZXCVBNM0123456789?/.,-+=()[]{}<>:;'\"!@#$%^&*_|~`"
	want := chars + " 中文"
	for _, view := range []View{ViewApps, ViewPlaces, ViewFiles} {
		name := []string{"apps", "places", "files"}[view]
		t.Run(name, func(t *testing.T) {
			cwdFile := filepath.Join(t.TempDir(), "cwd.txt")
			h := newHarness(t, func(o *Options) { o.CwdFile = cwdFile })
			h.setApps()
			h.goView(view)
			callsBefore := len(h.fake.Calls)

			h.text(chars)
			h.special(tea.KeySpace)
			h.text("中文")

			if h.m.Query() != want {
				t.Errorf("query = %q, want %q", h.m.Query(), want)
			}
			if h.m.ViewName() != view {
				t.Errorf("view changed to %v, want %v", h.m.ViewName(), view)
			}
			if h.m.quitCalled || h.m.help || h.m.confirm != nil {
				t.Errorf("printable chars triggered quit/help/confirm: quit=%v help=%v confirm=%v",
					h.m.quitCalled, h.m.help, h.m.confirm != nil)
			}
			if len(h.bgCalls) != 0 || len(h.execCalls) != 0 {
				t.Errorf("printable chars ran commands: bg=%d exec=%d", len(h.bgCalls), len(h.execCalls))
			}
			if len(h.fake.Calls) != callsBefore {
				t.Errorf("printable chars invoked runner: %+v", h.fake.Calls[callsBefore:])
			}
			if h.m.showHidden {
				t.Error("typing '.' / 'X' toggled hidden files")
			}
			if _, err := os.Stat(h.paths.DirSelectorConf); err == nil {
				t.Error("typing b/d created dirs.conf")
			}
			if _, err := os.Stat(cwdFile); err == nil {
				t.Error("typing wrote --cwd-file (unexpected quit)")
			}

			// Backspace deletes the last rune only.
			h.special(tea.KeyBackspace)
			if h.m.Query() != chars+" 中" {
				t.Errorf("after Backspace query = %q", h.m.Query())
			}
			// Esc clears a non-empty query and does not quit.
			h.special(tea.KeyEsc)
			if h.m.Query() != "" || h.m.quitCalled {
				t.Errorf("Esc on query: query=%q quit=%v", h.m.Query(), h.m.quitCalled)
			}
			// Second Esc (empty query) quits and writes the cwd file.
			h.special(tea.KeyEsc)
			if !h.m.quitCalled {
				t.Fatal("Esc with empty query should quit")
			}
			data, err := os.ReadFile(cwdFile)
			if err != nil {
				t.Fatalf("cwd file not written: %v", err)
			}
			if strings.TrimSpace(string(data)) != h.m.Dir() {
				t.Errorf("cwd file = %q, want %q", strings.TrimSpace(string(data)), h.m.Dir())
			}
		})
	}
}

func TestEscPrecedenceAndCtrlC(t *testing.T) {
	t.Run("confirm", func(t *testing.T) {
		h := newHarness(t)
		os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755)
		os.WriteFile(h.paths.DirSelectorConf, []byte("kura|"+h.dir+"\n"), 0o644)
		h.m.reloadBookmarks()
		h.goView(ViewPlaces)
		h.special(tea.KeyCtrlD)
		if h.m.confirm == nil {
			t.Fatal("Ctrl+D should open confirm")
		}
		// Esc cancels the confirm modal without quitting or clearing the query.
		h.special(tea.KeyEsc)
		if h.m.confirm != nil || h.m.quitCalled {
			t.Errorf("Esc in confirm: confirm=%v quit=%v", h.m.confirm != nil, h.m.quitCalled)
		}
		// Ctrl+C quits even while the confirm modal is open.
		h.special(tea.KeyCtrlD)
		h.special(tea.KeyCtrlC)
		if !h.m.quitCalled {
			t.Error("Ctrl+C should quit from confirm modal")
		}
	})
	t.Run("help", func(t *testing.T) {
		h := newHarness(t)
		h.text("abc")
		h.special(tea.KeyF1)
		if !h.m.help {
			t.Fatal("F1 should open help")
		}
		h.special(tea.KeyEsc)
		if h.m.help || h.m.quitCalled {
			t.Errorf("Esc in help: help=%v quit=%v", h.m.help, h.m.quitCalled)
		}
		if h.m.Query() != "abc" {
			t.Errorf("closing help must keep the query, got %q", h.m.Query())
		}
		h.special(tea.KeyF1)
		h.special(tea.KeyCtrlC)
		if !h.m.quitCalled {
			t.Error("Ctrl+C in help should quit")
		}
	})
	t.Run("query-then-quit", func(t *testing.T) {
		cwdFile := filepath.Join(t.TempDir(), "cwd.txt")
		h := newHarness(t, func(o *Options) { o.CwdFile = cwdFile })
		h.text("keep")
		// Ctrl+C quits immediately even with a non-empty query.
		h.special(tea.KeyCtrlC)
		if !h.m.quitCalled {
			t.Fatal("Ctrl+C should quit with non-empty query")
		}
		if data, err := os.ReadFile(cwdFile); err != nil || strings.TrimSpace(string(data)) != h.dir {
			t.Errorf("cwd file = %q err=%v", string(data), err)
		}
	})
}

func TestCtrlShortcutsByView(t *testing.T) {
	t.Run("apps", func(t *testing.T) {
		h := newHarness(t)
		h.setApps()
		// Ctrl+N / Ctrl+P move like Down / Up.
		h.special(tea.KeyCtrlN)
		if h.m.cursor[ViewApps] != 1 {
			t.Errorf("Ctrl+N cursor = %d", h.m.cursor[ViewApps])
		}
		h.special(tea.KeyCtrlP)
		if h.m.cursor[ViewApps] != 0 {
			t.Errorf("Ctrl+P cursor = %d", h.m.cursor[ViewApps])
		}
		// Ctrl+E opens $EDITOR on config.conf (only in Apps).
		conf := h.paths.RunSelectorConf
		os.MkdirAll(filepath.Dir(conf), 0o755)
		os.WriteFile(conf, []byte(""), 0o644)
		h.m.loadRules()
		h.selectApp("Visual Studio Code")
		h.special(tea.KeyCtrlE)
		if len(h.execCalls) != 1 {
			t.Fatalf("Ctrl+E exec calls = %d, want editor", len(h.execCalls))
		}
		// Ctrl+E in other views does nothing.
		h.goView(ViewPlaces)
		h.special(tea.KeyCtrlE)
		h.goView(ViewFiles)
		h.special(tea.KeyCtrlE)
		if len(h.execCalls) != 1 {
			t.Errorf("Ctrl+E outside Apps invoked editor: exec=%d", len(h.execCalls))
		}
		h.goView(ViewApps)
		// Ctrl+R starts a background rescan and reports a toast.
		h.special(tea.KeyCtrlR)
		if !h.m.appScanning {
			t.Error("Ctrl+R should mark appScanning")
		}
		h.m.appScanning = false
		// Ctrl+X toggles WinExe entries.
		h.special(tea.KeyCtrlX)
		if !h.m.showWinExe {
			t.Error("Ctrl+X should show WinExe entries")
		}
		h.special(tea.KeyCtrlX)
		if h.m.showWinExe {
			t.Error("Ctrl+X should hide WinExe entries again")
		}
		// Ctrl+L / Ctrl+W / Ctrl+G / Ctrl+U filter chips.
		for _, tc := range []struct {
			key  tea.KeyType
			want AppFilter
		}{
			{tea.KeyCtrlL, AppFilterLinux},
			{tea.KeyCtrlW, AppFilterWindows},
			{tea.KeyCtrlG, AppFilterGUI},
			{tea.KeyCtrlU, AppFilterCLI},
		} {
			h.special(tc.key)
			if h.m.appFilter != tc.want {
				t.Errorf("key %v => filter %v, want %v", tc.key, h.m.appFilter, tc.want)
			}
			h.special(tc.key) // toggle back to all
			if h.m.appFilter != AppFilterAll {
				t.Errorf("key %v toggle => filter %v, want all", tc.key, h.m.appFilter)
			}
		}
		// Ctrl+B / Ctrl+D are not defined in Apps (no bookmark file, no modal).
		h.special(tea.KeyCtrlB)
		h.special(tea.KeyCtrlD)
		if h.m.confirm != nil {
			t.Error("Ctrl+D in Apps opened confirm")
		}
		if _, err := os.Stat(h.paths.DirSelectorConf); err == nil {
			t.Error("Ctrl+B in Apps wrote dirs.conf")
		}
	})

	t.Run("places", func(t *testing.T) {
		h := newHarness(t)
		conf := h.paths.DirSelectorConf
		os.MkdirAll(filepath.Dir(conf), 0o755)
		os.WriteFile(conf, []byte("# dirs\n项目|~/code\n"), 0o644)
		h.m.reloadBookmarks()
		h.update(recentLoadedMsg{items: []places.RecentItem{{Path: h.dir, Score: 5}}})
		h.goView(ViewPlaces)
		// Ctrl+D opens the delete confirmation; Esc cancels.
		h.special(tea.KeyCtrlD)
		if h.m.confirm == nil {
			t.Fatal("Ctrl+D should open delete confirm")
		}
		h.special(tea.KeyEsc)
		if h.m.confirm != nil || h.m.quitCalled {
			t.Errorf("Esc cancel: confirm=%v quit=%v", h.m.confirm != nil, h.m.quitCalled)
		}
		// Ctrl+B bookmarks the selected recent place.
		idx := -1
		for i, p := range h.m.visiblePlaces() {
			if p.Group == places.GroupRecent {
				idx = i
			}
		}
		if idx < 0 {
			t.Fatal("recent place missing")
		}
		h.m.cursor[ViewPlaces] = idx
		h.m.refreshPreview()
		h.special(tea.KeyCtrlB)
		data, _ := os.ReadFile(conf)
		mustContain(t, string(data), "kura|"+h.dir)
		// Ctrl+R reloads bookmarks from disk.
		os.WriteFile(conf, []byte("# dirs\n项目|~/code\n新增|"+h.dir+"\n"), 0o644)
		h.special(tea.KeyCtrlR)
		if len(h.m.bookmarks) != 2 {
			t.Errorf("Ctrl+R bookmarks = %+v", h.m.bookmarks)
		}
		// Ctrl+N / Ctrl+P navigation in Places.
		h.m.cursor[ViewPlaces] = 0
		h.special(tea.KeyCtrlN)
		if h.m.cursor[ViewPlaces] != 1 {
			t.Errorf("Ctrl+N places cursor = %d", h.m.cursor[ViewPlaces])
		}
		h.special(tea.KeyCtrlP)
		if h.m.cursor[ViewPlaces] != 0 {
			t.Errorf("Ctrl+P places cursor = %d", h.m.cursor[ViewPlaces])
		}
		// Ctrl+E / Ctrl+X / Ctrl+W are no-ops here.
		h.special(tea.KeyCtrlE)
		h.special(tea.KeyCtrlX)
		h.special(tea.KeyCtrlW)
		if len(h.execCalls) != 0 || h.m.showWinExe || h.m.appFilter != AppFilterAll {
			t.Error("Apps-only ctrl shortcuts had effect in Places")
		}
	})

	t.Run("files", func(t *testing.T) {
		h := newHarness(t)
		h.goView(ViewFiles)
		h.selectFile("main.go")
		// Ctrl+D is not a delete in Files (read-only): no modal.
		h.special(tea.KeyCtrlD)
		if h.m.confirm != nil {
			t.Error("Ctrl+D in Files opened a confirm modal")
		}
		// Ctrl+B bookmarks the current directory.
		h.special(tea.KeyCtrlB)
		data, err := os.ReadFile(h.paths.DirSelectorConf)
		if err != nil {
			t.Fatalf("Ctrl+B did not write dirs.conf: %v", err)
		}
		mustContain(t, string(data), "kura|"+h.dir)
		// Ctrl+B on a directory row bookmarks that directory.
		h.selectFile("internal")
		h.special(tea.KeyCtrlB)
		data, err = os.ReadFile(h.paths.DirSelectorConf)
		if err != nil {
			t.Fatalf("Ctrl+B on a dir row did not write dirs.conf: %v", err)
		}
		mustContain(t, string(data), "internal|"+filepath.Join(h.dir, "internal"))
		// F2 toggles hidden files; Ctrl+R reloads the directory.
		if h.m.showHidden {
			t.Fatal("hidden files should start off")
		}
		h.special(tea.KeyF2)
		if !h.m.showHidden {
			t.Error("F2 should show hidden files")
		}
		seen := false
		for _, e := range h.m.visibleFiles() {
			if e.Name == ".env" {
				seen = true
			}
		}
		if !seen {
			t.Error(".env not visible after F2")
		}
		h.special(tea.KeyF2)
		if h.m.showHidden {
			t.Error("F2 should hide hidden files again")
		}
		os.WriteFile(filepath.Join(h.dir, "fresh.txt"), []byte("x"), 0o644)
		h.special(tea.KeyCtrlR)
		found := false
		for _, e := range h.m.visibleFiles() {
			if e.Name == "fresh.txt" {
				found = true
			}
		}
		if !found {
			t.Error("Ctrl+R did not refresh the directory")
		}
		// Ctrl+Y copies the Windows path; Ctrl+Shift+Y copies the WSL path.
		h.selectFile("main.go")
		clips := 0
		h.update(h.run(h.special(tea.KeyCtrlY)))
		for _, c := range h.fake.Calls {
			if c.Name == "/fake/clip.exe" && strings.HasSuffix(strings.ReplaceAll(c.In, `\`, "/"), "/main.go") {
				clips++
			}
		}
		if clips != 1 {
			t.Errorf("Ctrl+Y clip calls = %d (%+v)", clips, h.fake.Calls)
		}
		h.update(h.run(h.ctrlShiftY()))
		foundWSL := false
		for _, c := range h.fake.Calls {
			if c.Name == "/fake/clip.exe" && c.In == filepath.Join(h.dir, "main.go") {
				foundWSL = true
			}
		}
		if !foundWSL {
			t.Errorf("Ctrl+Shift+Y did not copy WSL path: %+v", h.fake.Calls)
		}
		// Backspace with a query deletes a character; with an empty query it
		// navigates to the parent directory.
		h.text("ab")
		h.special(tea.KeyBackspace)
		if h.m.Query() != "a" {
			t.Errorf("Backspace on query = %q", h.m.Query())
		}
		h.special(tea.KeyEsc) // clears query
		h.selectFile("internal")
		h.special(tea.KeyEnter)
		if h.m.Dir() != filepath.Join(h.dir, "internal") {
			t.Fatalf("Enter dir = %q", h.m.Dir())
		}
		h.special(tea.KeyBackspace)
		if h.m.Dir() != h.dir {
			t.Errorf("Backspace parent = %q, want %q", h.m.Dir(), h.dir)
		}
		_ = files.MaxDirTop
	})
}

// TestHelpListsNewKeymap guards the help overlay against regressing to
// printable single-key shortcuts.
func TestHelpListsNewKeymap(t *testing.T) {
	h := newHarness(t)
	h.special(tea.KeyF1)
	out := h.view()
	if strings.Contains(out, "任意字符") == false {
		t.Error("help should mention typing any character to filter")
	}
	for _, want := range []string{"输入任意字符", "Esc", "Ctrl+P/N", "Ctrl+E", "Ctrl+R", "Ctrl+X", "Ctrl+B", "Ctrl+D", "Ctrl+W", "Ctrl+Y", "Ctrl+Shift+Y", "F1", "F2", "Esc 关闭帮助"} {
		mustContain(t, out, want)
	}
	if strings.Contains(out, "G=GUI") || strings.Contains(out, "j k · ↑ ↓") {
		t.Errorf("help still shows removed single-letter shortcuts")
	}
}
