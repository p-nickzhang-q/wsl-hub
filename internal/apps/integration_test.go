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
	var guiLinux, cliLinux, winCount int
	for _, a := range linux {
		if a.Type == TypeCLI {
			cliLinux++
		} else {
			guiLinux++
		}
	}
	winCount = len(windows)
	t.Logf("totals: linux=%d (gui=%d cli=%d) windows=%d", len(linux), guiLinux, cliLinux, winCount)
	if len(linux) == 0 {
		t.Error("expected Linux apps on this machine")
	}
	if len(windows) > 0 {
		for i, a := range windows {
			if i >= 8 {
				break
			}
			t.Logf("win[%d] %s -> %s (%s)", i, a.Name, a.WinPath, a.Source)
		}
	}
}
