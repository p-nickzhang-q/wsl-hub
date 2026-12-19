package apps

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"wsl-hub/internal/config"
	"wsl-hub/internal/execx"
	"wsl-hub/internal/win"
)

func TestParseDesktop(t *testing.T) {
	content := `[Desktop Entry]
Type=Application
Name=Code
Name[zh_CN]=Visual Studio Code
Exec=code --unity-launch --new-window %F
Terminal=false
NoDisplay=false
Comment=Editor
`
	e, ok := ParseDesktop(content)
	if !ok {
		t.Fatal("expected valid entry")
	}
	if e.Name != "Visual Studio Code" || e.Exec != "code --unity-launch --new-window %F" || e.Terminal || e.NoDisplay || e.Type != "Application" {
		t.Errorf("entry = %+v", e)
	}
	// Terminal=true, English name fallback.
	e, ok = ParseDesktop("[Desktop Entry]\nName=htop\nExec=htop\nTerminal=true\n")
	if !ok || e.Name != "htop" || !e.Terminal {
		t.Errorf("terminal entry = %+v ok=%v", e, ok)
	}
	// Missing / wrong fields.
	for _, bad := range []string{
		"Name=NoExec\nType=Application\n",
		"Exec=foo\nType=Application\n",
		"[Desktop Entry]\nName=Link\nType=Link\nExec=foo\n",
		"",
	} {
		if _, ok := ParseDesktop(bad); ok {
			t.Errorf("expected invalid entry for %q", bad)
		}
	}
	// Other groups are ignored.
	other := "[Desktop Action new]\nName=New\nExec=code --new\n[Desktop Entry]\nName=Code\nExec=code\nType=Application\n"
	e, ok = ParseDesktop(other)
	if !ok || e.Name != "Code" || e.Exec != "code" {
		t.Errorf("group isolation = %+v ok=%v", e, ok)
	}
}

func TestExpandExec(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"code --unity-launch --new-window %F", []string{"code", "--unity-launch", "--new-window"}},
		{"sh -c \"echo %U hi\"", []string{"sh", "-c", "echo  hi"}},
		{"app %i %c %k --file=%f", []string{"app", "--file="}},
		{"app 100%%", []string{"app", "100%"}},
		{"\"/opt/My App/bin\" %u", []string{"/opt/My App/bin"}},
	}
	for _, c := range cases {
		if got := ExpandExec(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("ExpandExec(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestScanLinux(t *testing.T) {
	home := t.TempDir()
	paths := config.PathsForHome(home)
	desktopDir := filepath.Join(home, ".local/share/applications")
	binDir := filepath.Join(home, ".local/bin")
	os.MkdirAll(desktopDir, 0o755)
	os.MkdirAll(binDir, 0o755)
	os.WriteFile(filepath.Join(desktopDir, "code.desktop"), []byte("[Desktop Entry]\nType=Application\nName=Visual Studio Code\nExec=code --unity-launch %F\n"), 0o644)
	os.WriteFile(filepath.Join(desktopDir, "hidden.desktop"), []byte("[Desktop Entry]\nType=Application\nName=Hidden\nExec=hidden\nNoDisplay=true\n"), 0o644)
	os.WriteFile(filepath.Join(desktopDir, "htop.desktop"), []byte("[Desktop Entry]\nType=Application\nName=htop\nExec=htop\nTerminal=true\n"), 0o644)
	os.WriteFile(filepath.Join(desktopDir, "readme.txt"), []byte("ignore"), 0o644)
	os.WriteFile(filepath.Join(binDir, "mytool"), []byte("#!/bin/sh\necho hi\n"), 0o755)
	os.WriteFile(filepath.Join(binDir, "not-exec"), []byte("plain"), 0o644)
	os.WriteFile(filepath.Join(binDir, ".hidden-bin"), []byte("x"), 0o755)
	os.MkdirAll(filepath.Join(binDir, "subdir"), 0o755)

	scanner := &Scanner{
		Paths:       paths,
		Home:        home,
		DesktopDirs: []string{desktopDir},
		BinDirs:     []string{binDir},
	}
	list := scanner.ScanLinux()
	byName := map[string]App{}
	for _, a := range list {
		byName[a.Name] = a
	}
	if len(list) != 3 {
		t.Fatalf("apps = %d: %+v", len(list), list)
	}
	code := byName["Visual Studio Code"]
	if code.Kind != KindLinux || code.Type != TypeGUI || code.Command != "code" ||
		!reflect.DeepEqual(code.Args, []string{"--unity-launch"}) || code.SourcePath != filepath.Join(desktopDir, "code.desktop") {
		t.Errorf("code app = %+v", code)
	}
	htop := byName["htop"]
	if htop.Type != TypeCLI || htop.Command != "htop" {
		t.Errorf("htop app = %+v", htop)
	}
	tool := byName["mytool"]
	if tool.Type != TypeCLI || tool.Command != filepath.Join(binDir, "mytool") || tool.Kind != KindLinux {
		t.Errorf("mytool app = %+v", tool)
	}
	if strings.Contains(strings.Join(badgesOf(list), ","), "Hidden") {
		t.Error("NoDisplay entry should be skipped")
	}
	// CommandLine includes extra args once applied.
	rules := config.ParseRunConf("code=--wait\nmytool=--verbose\n")
	withExtras := ApplyExtras(list, rules)
	for _, a := range withExtras {
		switch a.Name {
		case "Visual Studio Code":
			if a.CommandLine() != "code --unity-launch --wait" || a.ExtraArgs != "--wait" {
				t.Errorf("code extras = %q / %q", a.CommandLine(), a.ExtraArgs)
			}
		case "mytool":
			if a.CommandLine() != filepath.Join(binDir, "mytool")+" --verbose" {
				t.Errorf("mytool extras = %q", a.CommandLine())
			}
		case "htop":
			if a.ExtraArgs != "" {
				t.Errorf("unexpected extras for htop: %+v", a)
			}
		}
	}
}

func badgesOf(list []App) []string {
	var out []string
	for _, a := range list {
		out = append(out, a.Name)
	}
	return out
}

func TestScanWindowsWithFakeClient(t *testing.T) {
	root := t.TempDir()
	programs := filepath.Join(root, "mnt", "c", "ProgramData", "Microsoft", "Windows", "Start Menu", "Programs")
	binDir := filepath.Join(root, "mnt", "c", "bin")
	os.MkdirAll(programs, 0o755)
	os.MkdirAll(binDir, 0o755)
	os.WriteFile(filepath.Join(binDir, "calc.exe"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(binDir, "uninstall-tool.exe"), []byte("x"), 0o644)
	for _, f := range []string{"mnt/c/Windows/wt.exe", "mnt/c/Windows/readme.pdf", "mnt/c/Foo/uninst.exe"} {
		full := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte("x"), 0o644)
	}

	fake := &execx.Fake{
		Paths: map[string]string{
			"powershell.exe": "/fake/powershell.exe",
			"cmd.exe":        "/fake/cmd.exe",
		},
		Respond: func(name string, args []string) (string, error) {
			switch {
			case strings.Contains(name, "powershell"):
				// Normal shortcut + duplicate target with a longer name, a help
				// entry, an uninstaller, a documentation link and a broken
				// target (file is missing under the fake root).
				return "C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Windows Terminal.lnk\tC:\\Windows\\wt.exe\t\r\n" +
					"C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Windows Terminal (Admin).lnk\tC:\\Windows\\wt.exe\t\r\n" +
					"C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\7-Zip Help.lnk\tC:\\Windows\\wt.exe\t\r\n" +
					"C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\卸载 Foo.lnk\tC:\\Foo\\uninst.exe\t\r\n" +
					"C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Release Notes.lnk\tC:\\Windows\\readme.pdf\t\r\n" +
					"C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Broken.lnk\tC:\\Missing\\gone.exe\t\r\n", nil
			case strings.Contains(name, "cmd"):
				return `C:\bin`, nil
			}
			return "", nil
		},
	}
	client := &win.Client{Runner: fake, Root: root, Distro: "Ubuntu"}
	scanner := &Scanner{Paths: config.PathsForHome(t.TempDir()), Win: client, DesktopDirs: []string{}, BinDirs: []string{}}
	got := scanner.ScanWindows(context.Background())
	names := map[string]App{}
	for _, a := range got {
		names[a.Name] = a
	}
	if len(got) != 2 {
		t.Fatalf("windows apps = %+v", got)
	}
	wt, ok := names["Windows Terminal"]
	if !ok || wt.Kind != KindWindows || wt.Type != TypeGUI || wt.WinExe || wt.WinPath != `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Windows Terminal.lnk` ||
		wt.SourcePath != "/mnt/c/ProgramData/Microsoft/Windows/Start Menu/Programs/Windows Terminal.lnk" || wt.Target != `C:\Windows\wt.exe` || wt.Source != "Start Menu" {
		t.Errorf("terminal app = %+v", wt)
	}
	calc, ok := names["calc"]
	if !ok || !calc.WinExe || calc.WinPath != `C:\bin\calc.exe` || calc.Source != "Windows PATH" || calc.SourcePath != "/mnt/c/bin/calc.exe" {
		t.Errorf("calc app = %+v", calc)
	}
	for _, noisy := range []string{"Windows Terminal (Admin)", "7-Zip Help", "卸载 Foo", "Release Notes", "Broken"} {
		if _, ok := names[noisy]; ok {
			t.Errorf("noisy/broken/duplicate shortcut %q should be filtered", noisy)
		}
	}
	if _, ok := names["卸载 Foo"]; ok {
		t.Error("uninstaller shortcut should be skipped")
	}
	if _, ok := names["uninstall-tool"]; ok {
		t.Error("uninstaller exe should be skipped")
	}
	if b := wt.Badges(); !reflect.DeepEqual(b, []string{"GUI", "WIN"}) {
		t.Errorf("badges = %v", b)
	}
	// Non-WSL: no client / no /mnt/c -> no apps, no panic.
	empty := &win.Client{Runner: &execx.Fake{Paths: map[string]string{}}, Root: t.TempDir()}
	scanner2 := &Scanner{Paths: config.PathsForHome(t.TempDir()), Win: empty, DesktopDirs: []string{}, BinDirs: []string{}}
	if apps := scanner2.ScanWindows(context.Background()); len(apps) != 0 {
		t.Errorf("non-WSL apps = %+v", apps)
	}
	scanner3 := &Scanner{Paths: config.PathsForHome(t.TempDir()), Win: nil, DesktopDirs: []string{}, BinDirs: []string{}}
	if apps := scanner3.ScanWindows(context.Background()); len(apps) != 0 {
		t.Errorf("nil client apps = %+v", apps)
	}
}

func TestFrecencyAndSort(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	apps := []App{
		{ID: "a", Name: "zeta", Kind: KindLinux, Type: TypeCLI, Command: "zeta"},
		{ID: "b", Name: "alpha", Kind: KindLinux, Type: TypeCLI, Command: "alpha"},
		{ID: "c", Name: "mid", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\mid.exe`, Command: ""},
		{ID: "d", Name: "Beta", Kind: KindLinux, Type: TypeGUI, Command: "beta"},
	}
	usage := UsageStore{
		"lnx:zeta":       {Count: 1, Last: now.Add(-40 * 24 * time.Hour)}, // old: 0.25
		"lnx:alpha":      {Count: 3, Last: now.Add(-10 * time.Minute)},    // 3*4 = 12
		`win:c:\mid.exe`: {Count: 2, Last: now.Add(-3 * time.Hour)},       // 2*4 = 8
	}
	sorted := SortApps(apps, usage, now)
	var names []string
	for _, a := range sorted {
		names = append(names, a.Name)
	}
	want := []string{"alpha", "mid", "zeta", "Beta"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("sorted = %v, want %v", names, want)
	}
	if got := FrecencyScore(UsageEntry{Count: 10, Last: now.Add(-2 * 24 * time.Hour)}, now); got != 10 {
		t.Errorf("FrecencyScore 2d = %v, want 10", got)
	}
	if got := FrecencyScore(UsageEntry{Count: 10, Last: now.Add(-60 * 24 * time.Hour)}, now); got != 2.5 {
		t.Errorf("FrecencyScore 60d = %v, want 2.5", got)
	}
	if got := FrecencyScore(UsageEntry{}, now); got != 0 {
		t.Errorf("zero entry score = %v", got)
	}
	// SortApps must not mutate the input slice.
	if apps[0].Name != "zeta" {
		t.Error("SortApps mutated its input")
	}
}

func TestUsageStorePersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "usage.json")
	u := LoadUsage(path)
	if len(u) != 0 {
		t.Fatalf("empty usage = %+v", u)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	u.Record("lnx:code", now)
	u.Record("lnx:code", now.Add(time.Minute))
	u.Record("", now)
	if err := SaveUsage(path, u); err != nil {
		t.Fatal(err)
	}
	got := LoadUsage(path)
	if got["lnx:code"].Count != 2 || !got["lnx:code"].Last.Equal(now.Add(time.Minute)) {
		t.Errorf("persisted usage = %+v", got)
	}
	os.WriteFile(path, []byte("{bad"), 0o644)
	if got := LoadUsage(path); len(got) != 0 {
		t.Errorf("malformed usage should be empty: %+v", got)
	}
}

func TestCacheRoundTripAndTTL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "apps.json")
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if _, err := LoadCache(path); err == nil {
		t.Error("missing cache should error")
	}
	in := Cache{ScannedAt: now, Apps: []App{{ID: "x", Name: "X", Kind: KindLinux, Type: TypeCLI, Command: "x"}}}
	if err := SaveCache(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadCache(path)
	if err != nil || out == nil {
		t.Fatalf("load: %v", err)
	}
	if len(out.Apps) != 1 || out.Apps[0].Name != "X" || !out.ScannedAt.Equal(now) {
		t.Errorf("cache = %+v", out)
	}
	if out.Version != CacheVersion {
		t.Errorf("cache version = %d, want %d", out.Version, CacheVersion)
	}
	if !out.Fresh(now.Add(23 * time.Hour)) {
		t.Error("23h old cache should be fresh")
	}
	if out.Fresh(now.Add(25 * time.Hour)) {
		t.Error("25h old cache should be stale")
	}
	if (&Cache{ScannedAt: now.Add(2 * time.Hour)}).Fresh(now) {
		t.Error("future cache timestamp should be stale")
	}
	if (*Cache)(nil).Fresh(now) {
		t.Error("nil cache cannot be fresh")
	}
}

func TestUsageKeysAndNames(t *testing.T) {
	lnx := App{Name: "Code", Kind: KindLinux, Type: TypeGUI, Command: "/usr/bin/code", Args: []string{"--wait"}}
	if lnx.UsageKey() != "lnx:/usr/bin/code" {
		t.Errorf("usage key = %q", lnx.UsageKey())
	}
	if lnx.Basename() != "code" {
		t.Errorf("basename = %q", lnx.Basename())
	}
	if !reflect.DeepEqual(lnx.MatchNames(), []string{"Code", "code"}) {
		t.Errorf("match names = %v", lnx.MatchNames())
	}
	winApp := App{Name: "Windows Terminal", Kind: KindWindows, WinPath: `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Windows Terminal.lnk`}
	if winApp.UsageKey() != `win:c:\programdata\microsoft\windows\start menu\programs\windows terminal.lnk` {
		t.Errorf("win usage key = %q", winApp.UsageKey())
	}
	if winApp.Basename() != "Windows Terminal" {
		t.Errorf("win basename = %q", winApp.Basename())
	}
	if !winApp.IsWindows() {
		t.Error("IsWindows false for windows app")
	}
}
