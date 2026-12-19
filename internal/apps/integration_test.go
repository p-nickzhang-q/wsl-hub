package apps

import (
	"context"
	"os"
	"testing"
	"time"

	"wsl-hub/internal/config"
	"wsl-hub/internal/execx"
	"wsl-hub/internal/win"
)

// TestIntegrationRealScan exercises the real filesystem and the real Windows
// integration commands. It only runs under WSL when WH_INTEGRATION=1.
func TestIntegrationRealScan(t *testing.T) {
	if os.Getenv("WH_INTEGRATION") == "" {
		t.Skip("set WH_INTEGRATION=1 to run against the real WSL environment")
	}
	paths := config.DefaultPaths()
	client := win.NewClient(execx.Real{})
	scanner := NewScanner(paths, client)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	start := time.Now()
	linux := scanner.ScanLinux()
	t.Logf("linux apps: %d (%s)", len(linux), time.Since(start))
	start = time.Now()
	links, err := client.StartMenuLinks(ctx)
	t.Logf("start menu links: %d err=%v (%s)", len(links), err, time.Since(start))
	start = time.Now()
	exes, err := client.WindowsPATHExes(ctx)
	t.Logf("windows PATH exes: %d err=%v (%s)", len(exes), err, time.Since(start))
	windows := scanner.ScanWindows(ctx)
	var guiLinux, cliLinux, winStart, winExe int
	for _, a := range linux {
		if a.Type == TypeCLI {
			cliLinux++
		} else {
			guiLinux++
		}
	}
	for _, a := range windows {
		if a.WinExe {
			winExe++
		} else {
			winStart++
		}
	}
	t.Logf("linux apps: %d (gui=%d cli=%d)", len(linux), guiLinux, cliLinux)
	t.Logf("raw Start Menu links (existing targets): %d", len(links))
	t.Logf("curated Windows: start menu=%d, PATH exe=%d (hidden by default); noise/dupes filtered from links=%d",
		winStart, winExe, len(links)-winStart)
	defaultVisible := len(linux) + winStart
	t.Logf("default Apps list (全部, X off): %d entries (linux=%d + Start Menu=%d); X on adds %d exe entries => %d",
		defaultVisible, len(linux), winStart, winExe, defaultVisible+winExe)
	if len(linux) == 0 {
		t.Error("expected Linux apps on this machine")
	}
	if len(windows) > 0 {
		shown := 0
		for _, a := range windows {
			if a.WinExe {
				continue
			}
			t.Logf("default win%02d %s -> %s (%s)", shown, a.Name, a.Target, a.Source)
			shown++
			if shown >= 12 {
				break
			}
		}
	}
}
