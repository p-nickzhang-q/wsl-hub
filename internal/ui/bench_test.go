package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"wsl-hub/internal/apps"
	"wsl-hub/internal/config"
	"wsl-hub/internal/files"
	"wsl-hub/internal/places"
)

// benchAppsModel builds a 118x32 model with n apps (half Linux, half Windows,
// a mix of GUI/CLI) plus frecency history for some of them.
func benchAppsModel(b *testing.B, n int) *Model {
	b.Helper()
	h := newHarness(b)
	list := make([]apps.App, 0, n)
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("Application %04d", i)
		if i%2 == 0 {
			list = append(list, apps.App{
				ID: fmt.Sprintf("lnx:/apps/%d.desktop", i), Name: name, Kind: apps.KindLinux, Type: apps.TypeGUI,
				Command: fmt.Sprintf("app%d", i), Args: []string{"--flag", "value"},
				Source: "~/.local/share/applications", SourcePath: fmt.Sprintf("%s/.local/share/applications/%d.desktop", h.home, i),
			})
		} else {
			list = append(list, apps.App{
				ID: fmt.Sprintf("win:%d.lnk", i), Name: name, Kind: apps.KindWindows, Type: apps.TypeGUI,
				WinPath: fmt.Sprintf(`C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Application %04d.lnk`, i),
				Source:  "Start Menu", SourcePath: fmt.Sprintf("/mnt/c/ProgramData/Microsoft/Windows/Start Menu/Programs/Application %04d.lnk", i),
			})
		}
	}
	h.m.apps = list
	h.m.appsRev++
	h.m.appScanning = false
	h.m.SetSize(118, 32)
	for i := 0; i < n/10; i++ {
		h.m.usage[list[i*3].UsageKey()] = apps.UsageEntry{Count: i%7 + 1, Last: h.now.Add(-time.Duration(i) * time.Minute)}
	}
	h.m.usageRev++
	h.m.clampCursor()
	h.m.refreshPreview()
	return h.m
}

func benchFilesModel(b *testing.B, n int) *Model {
	b.Helper()
	h := newHarness(b)
	dir := filepath.Join(h.home, "manyfiles")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("file-%04d.txt", i))
		if err := os.WriteFile(p, []byte("line one\nline two\nline three\n"), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	big := filepath.Join(dir, "zzz-big.txt")
	if err := os.WriteFile(big, []byte(strings.Repeat("some preview line of text\n", 200)), 0o644); err != nil {
		b.Fatal(err)
	}
	h.m.dir = dir
	h.m.reloadFiles(false)
	h.m.SetSize(118, 32)
	// Start on the big text file so every cursor move triggers a file preview.
	for i, e := range h.m.visibleFiles() {
		if e.Name == "zzz-big.txt" {
			h.m.cursor[ViewFiles] = i
		}
	}
	h.m.refreshPreview()
	return h.m
}

func benchPlacesModel(b *testing.B, n int) *Model {
	b.Helper()
	h := newHarness(b)
	bookmarks := make([]config.Bookmark, 0, n)
	for i := 0; i < n; i++ {
		dir := filepath.Join(h.home, "places", fmt.Sprintf("project-%04d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
			b.Fatal(err)
		}
		bookmarks = append(bookmarks, config.Bookmark{Name: fmt.Sprintf("project-%04d", i), Path: dir})
	}
	if err := os.MkdirAll(filepath.Dir(h.paths.DirSelectorConf), 0o755); err != nil {
		b.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("# bench\n")
	for _, bm := range bookmarks {
		sb.WriteString(bm.Name + "|" + bm.Path + "\n")
	}
	if err := os.WriteFile(h.paths.DirSelectorConf, []byte(sb.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	h.m.reloadBookmarks()
	h.m.Update(recentLoadedMsg{items: []places.RecentItem{{Path: h.dir, Score: 3}}})
	h.m.SetSize(118, 32)
	h.goView(ViewPlaces)
	return h.m
}

// BenchmarkViewApps1000 measures one full frame render with a 1000-item app
// list at 118x32.
func BenchmarkViewApps1000(b *testing.B) {
	m := benchAppsModel(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

// BenchmarkCursorMoveApps1000 measures one key press (j) plus the resulting
// frame render on a 1000-item app list.
func BenchmarkCursorMoveApps1000(b *testing.B) {
	m := benchAppsModel(b, 1000)
	j := tea.KeyMsg{Type: tea.KeyDown}
	g := tea.KeyMsg{Type: tea.KeyHome}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(j)
		_ = m.View()
		if i%200 == 199 {
			m.Update(g)
		}
	}
}

// BenchmarkCursorMoveFiles1000 measures j + View in a 1000-file directory
// where every move changes the selected file preview.
func BenchmarkCursorMoveFiles1000(b *testing.B) {
	m := benchFilesModel(b, 1000)
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	j := tea.KeyMsg{Type: tea.KeyDown}
	k := tea.KeyMsg{Type: tea.KeyUp}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(j)
		_ = m.View()
		if i%200 == 199 {
			m.Update(k)
		}
	}
}

// BenchmarkCursorMovePlaces200 measures j + View in a 200-bookmark Places
// list where each move triggers a directory preview.
func BenchmarkCursorMovePlaces200(b *testing.B) {
	m := benchPlacesModel(b, 200)
	j := tea.KeyMsg{Type: tea.KeyDown}
	k := tea.KeyMsg{Type: tea.KeyUp}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(j)
		_ = m.View()
		if i%200 == 199 {
			m.Update(k)
		}
	}
}

// BenchmarkViewFiles1000 measures a single frame render for a directory with
// 1000 entries.
func BenchmarkViewFiles1000(b *testing.B) {
	m := benchFilesModel(b, 1000)
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.View()
	}
}

// BenchmarkCursorMoveFilesSlowPreview injects a 3ms preview loader. Cursor
// moves still only pay for Update+View (~0.6ms) because preview I/O is
// debounced and runs in a tea.Cmd; a synchronous loader would add 3ms+.
func BenchmarkCursorMoveFilesSlowPreview(b *testing.B) {
	m := benchFilesModel(b, 1000)
	m.opts.LoadFilePreview = func(e files.Entry) files.Preview {
		time.Sleep(3 * time.Millisecond)
		return files.PreviewEntry(e)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	j := tea.KeyMsg{Type: tea.KeyDown}
	k := tea.KeyMsg{Type: tea.KeyUp}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(j)
		_ = m.View()
		if i%200 == 199 {
			m.Update(k)
		}
	}
}

// BenchmarkCursorMoveFilesSlowFS measures cursor moves over a directory on a
// slow filesystem such as WSL's /mnt/c. Set WH_BENCH_DIR to a writable
// directory on that filesystem to enable it (skipped otherwise).
func BenchmarkCursorMoveFilesSlowFS(b *testing.B) {
	root := os.Getenv("WH_BENCH_DIR")
	if root == "" {
		b.Skip("set WH_BENCH_DIR to a writable directory on a slow filesystem")
	}
	dir := filepath.Join(root, "wh-bench-many")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = os.RemoveAll(dir) })
	payload := []byte(strings.Repeat("some preview line of text from /mnt/c\n", 1200)) // ~45KB
	for i := 0; i < 120; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("file-%03d.txt", i)), []byte("small\n"), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	big := filepath.Join(dir, "zzz-big.txt")
	if err := os.WriteFile(big, payload, 0o644); err != nil {
		b.Fatal(err)
	}
	h := newHarness(b)
	h.m.dir = dir
	h.m.reloadFiles(false)
	h.m.SetSize(118, 32)
	h.goView(ViewFiles)
	h.selectFile("zzz-big.txt")
	j := tea.KeyMsg{Type: tea.KeyDown}
	k := tea.KeyMsg{Type: tea.KeyUp}
	// Warm up caches and collect setup garbage so the measurement reflects
	// steady-state cursor moves only.
	for i := 0; i < 10; i++ {
		h.m.Update(j)
		_ = h.m.View()
	}
	runtime.GC()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.m.Update(j)
		_ = h.m.View()
		if i%20 == 19 {
			h.m.Update(k)
		}
	}
}

var _ = files.MaxDirTop

// BenchmarkHoverMotionNoChange measures a flood of motion events over the
// same hover target: Update only compares the hover target and View reuses
// the cached frame string, so no repaint or allocation is needed.
func BenchmarkHoverMotionNoChange(b *testing.B) {
	m := benchAppsModel(b, 1000)
	_ = m.View()
	f := m.frame
	if f == nil || len(f.HitsOfKind(HitRow)) == 0 {
		b.Fatal("no frame/row")
	}
	row := f.HitsOfKind(HitRow)[0]
	x, y := row.Rect.X+5, row.Rect.Y
	msg := tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion, Button: tea.MouseButtonNone}
	m.Update(msg)
	_ = m.View()
	msg2 := msg
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(msg2)
		_ = m.View()
	}
}
