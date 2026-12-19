package win

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"wsl-hub/internal/execx"
)

func TestMountToDrive(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"/mnt/c", `C:\`, true},
		{"/mnt/c/", `C:\`, true},
		{"/mnt/d/Android/Projects/app", `D:\Android\Projects\app`, true},
		{"/mnt/c/Users/nick/My Docs", `C:\Users\nick\My Docs`, true},
		{"/mnt/wsl/foo", "", false},
		{"/mnt/cc/foo", "", false},
		{"/home/nick", "", false},
		{"/mnt", "", false},
		{"/mnt/1", "", false},
	}
	for _, c := range cases {
		got, ok := MountToDrive(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("MountToDrive(%q) = %q,%v want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestWinPathToWSL(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{`C:\`, "/mnt/c", true},
		{`C:\Users\nick\file.txt`, "/mnt/c/Users/nick/file.txt", true},
		{`D:/Android/App/`, "/mnt/d/Android/App", true},
		{`\\?\C:\Windows`, "/mnt/c/Windows", true},
		{`\\server\share`, "", false},
		{`C:relative`, "/mnt/c/relative", true},
		{`1:\bad`, "", false},
		{``, "", false},
	}
	for _, c := range cases {
		got, ok := WinPathToWSL(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("WinPathToWSL(%q) = %q,%v want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestParseWinPathEnv(t *testing.T) {
	out := `C:\Windows\System32;C:\Windows;C:\Program Files\Git\cmd;;D:\tools;\\server\share;C:\Windows\System32` + "\r\n" + `C:\Users\nick\bin`
	got := ParseWinPathEnv(out)
	want := []string{
		"/mnt/c/Windows/System32",
		"/mnt/c/Windows",
		"/mnt/c/Program Files/Git/cmd",
		"/mnt/d/tools",
		"/mnt/c/Users/nick/bin",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseWinPathEnv = %#v, want %#v", got, want)
	}
}

func TestParseLnkOutput(t *testing.T) {
	out := "C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Windows Terminal.lnk\tC:\\Program Files\\Windows Terminal\\wt.exe\t-profile 0\r\n" +
		"\"C:\\Users\\nick\\AppData\\Roaming\\Microsoft\\Windows\\Start Menu\\Programs\\Tools\\Revo Uninstaller.lnk\"\tC:\\Program Files\\Revo\\uninst.exe\t\r\n" +
		"bad line without tabs\n" +
		"C:\\Users\\nick\\AppData\\Roaming\\Microsoft\\Windows\\Start Menu\\Programs\\UWP App.lnk\t\t\n" +
		"C:\\Users\\nick\\AppData\\Roaming\\Microsoft\\Windows\\Start Menu\\Programs\\计算器.lnk\tC:\\Windows\\System32\\calc.exe\t\n"
	links := ParseLnkOutput(out)
	if len(links) != 2 {
		t.Fatalf("links = %+v", links)
	}
	first := links[0]
	if first.Name != "Windows Terminal" || first.WSLPath != "/mnt/c/ProgramData/Microsoft/Windows/Start Menu/Programs/Windows Terminal.lnk" ||
		first.WinPath != `C:\ProgramData\Microsoft\Windows\Start Menu\Programs\Windows Terminal.lnk` ||
		first.Target != `C:\Program Files\Windows Terminal\wt.exe` || first.Args != "-profile 0" {
		t.Errorf("first link = %+v", first)
	}
	if links[1].Name != "计算器" || links[1].Target != `C:\Windows\System32\calc.exe` {
		t.Errorf("unicode link = %+v", links[1])
	}
}

func TestWinPathResolution(t *testing.T) {
	runner := &execx.Fake{
		Paths: map[string]string{"wslpath": "/usr/bin/wslpath"},
		Out: map[string]string{
			"wslpath -w /home/nick/develop": `\\wsl.localhost\Ubuntu\home\nick\develop`,
		},
		Errs: map[string]error{},
	}
	client := &Client{Runner: runner, Root: "/", Distro: "Ubuntu"}
	// /mnt paths are mapped without spawning wslpath.
	got, err := client.WinPath(context.Background(), "/mnt/d/Android/App")
	if err != nil || got != `D:\Android\App` {
		t.Fatalf("mnt WinPath = %q, %v", got, err)
	}
	if len(runner.Calls) != 0 {
		t.Errorf("mnt path should not call wslpath: %+v", runner.Calls)
	}
	got, err = client.WinPath(context.Background(), "/home/nick/develop")
	if err != nil || got != `\\wsl.localhost\Ubuntu\home\nick\develop` {
		t.Fatalf("wslpath WinPath = %q, %v", got, err)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "wslpath" {
		t.Errorf("calls = %+v", runner.Calls)
	}
	// wslpath unavailable -> UNC fallback when the distro is known.
	failing := &execx.Fake{Paths: map[string]string{"wslpath": ""}}
	c2 := &Client{Runner: failing, Root: "/", Distro: "Ubuntu-24.04"}
	got, err = c2.WinPath(context.Background(), "/etc/hosts")
	if err != nil || got != `\\wsl.localhost\Ubuntu-24.04\etc\hosts` {
		t.Fatalf("UNC fallback = %q, %v", got, err)
	}
	c3 := &Client{Runner: failing, Root: "/"}
	if _, err := c3.WinPath(context.Background(), "/etc/hosts"); err == nil {
		t.Fatal("expected error without wslpath and distro")
	}
	if _, err := client.WinPath(context.Background(), ""); err == nil {
		t.Fatal("empty path should error")
	}
}

func TestStartMenuAndPathExes(t *testing.T) {
	root := t.TempDir()
	croot := filepath.Join(root, "mnt", "c")
	programs := filepath.Join(croot, "ProgramData", "Microsoft", "Windows", "Start Menu", "Programs")
	userPrograms := filepath.Join(croot, "Users", "nick", "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs", "Tools")
	binDir := filepath.Join(croot, "bin")
	for _, d := range []string{programs, userPrograms, binDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(programs, "App.lnk"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(binDir, "app.exe"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(binDir, "tool.exe"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(binDir, "TOOL2.EXE"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(binDir, "readme.txt"), []byte("x"), 0o644)

	fake := &execx.Fake{
		Paths: map[string]string{
			"powershell.exe": "/fake/powershell.exe",
			"cmd.exe":        "/fake/cmd.exe",
		},
		Respond: func(name string, args []string) (string, error) {
			switch {
			case strings.Contains(name, "powershell"):
				return "C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\App.lnk\tC:\\bin\\app.exe\t\r\n" +
					"C:\\ProgramData\\Microsoft\\Windows\\Start Menu\\Programs\\Broken.lnk\tC:\\missing\\gone.exe\t\r\n", nil
			case strings.Contains(name, "cmd"):
				return `C:\bin;C:\missing`, nil
			}
			return "", errors.New("unexpected " + name)
		},
	}
	client := &Client{Runner: fake, Root: root, Distro: "Ubuntu"}
	dirs := client.StartMenuDirs()
	if len(dirs) != 2 {
		t.Fatalf("StartMenuDirs = %+v", dirs)
	}
	links, err := client.StartMenuLinks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].Name != "App" || links[0].Target != `C:\bin\app.exe` {
		t.Fatalf("links = %+v (broken target should be dropped)", links)
	}
	exes, err := client.WindowsPATHExes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(exes) != 3 {
		t.Fatalf("exes = %+v", exes)
	}
	names := map[string]bool{}
	for _, e := range exes {
		names[e.Name] = true
		if !strings.HasPrefix(e.WSLPath, "/mnt/c/bin/") {
			t.Errorf("wsl path = %q", e.WSLPath)
		}
		if e.WinPath != `C:\bin\`+filepath.Base(filepath.ToSlash(e.WSLPath)) {
			t.Errorf("win path = %q", e.WinPath)
		}
	}
	if !names["tool"] || !names["TOOL2"] || !names["app"] || names["readme"] {
		t.Errorf("exe names = %v", names)
	}

	// No /mnt/c tree -> graceful degradation.
	empty := &Client{Runner: fake, Root: t.TempDir(), Distro: "Ubuntu"}
	if dirs := empty.StartMenuDirs(); len(dirs) != 0 {
		t.Errorf("empty StartMenuDirs = %+v", dirs)
	}
	if links, err := empty.StartMenuLinks(context.Background()); err != nil || links != nil {
		t.Errorf("empty StartMenuLinks = %+v, %v", links, err)
	}
	if exes, err := empty.WindowsPATHExes(context.Background()); err != nil || len(exes) != 0 {
		t.Errorf("empty exes = %+v, %v", exes, err)
	}
}

func TestExplorerOpenArgs(t *testing.T) {
	fake := &execx.Fake{
		Paths:   map[string]string{"explorer.exe": "/fake/explorer.exe"},
		Out:     map[string]string{"/fake/explorer.exe": ""},
		Respond: func(name string, args []string) (string, error) { return "", nil },
	}
	client := &Client{Runner: fake, Root: "/", Distro: "Ubuntu"}
	if err := client.ExplorerOpen(context.Background(), "/mnt/d/Android/App", false); err != nil {
		t.Fatal(err)
	}
	if err := client.ExplorerOpen(context.Background(), "/mnt/d/Android/App/main.go", true); err != nil {
		t.Fatal(err)
	}
	if len(fake.Calls) != 2 {
		t.Fatalf("calls = %+v", fake.Calls)
	}
	if got := fake.Calls[0].Args; len(got) != 1 || got[0] != `D:\Android\App` {
		t.Errorf("open dir args = %v", got)
	}
	if got := fake.Calls[1].Args; len(got) != 1 || got[0] != `/select,D:\Android\App\main.go` {
		t.Errorf("select file args = %v", got)
	}
	noExplorer := &Client{Runner: &execx.Fake{Paths: map[string]string{}}, Root: t.TempDir()}
	if err := noExplorer.ExplorerOpen(context.Background(), "/mnt/c/x", false); err == nil {
		t.Error("missing explorer.exe should error")
	}
}

func TestCopyToClipboardFallbacks(t *testing.T) {
	// clip.exe preferred
	fake := &execx.Fake{
		Paths: map[string]string{"clip.exe": "/fake/clip.exe", "wl-copy": "/usr/bin/wl-copy"},
		Respond: func(name string, args []string) (string, error) {
			return "", nil
		},
	}
	client := &Client{Runner: fake}
	if err := client.CopyToClipboard(context.Background(), `D:\Android\App`); err != nil {
		t.Fatal(err)
	}
	if len(fake.Calls) != 1 || fake.Calls[0].Name != "/fake/clip.exe" || fake.Calls[0].In != `D:\Android\App` {
		t.Errorf("clip call = %+v", fake.Calls)
	}
	// wl-copy fallback
	fake2 := &execx.Fake{Paths: map[string]string{"wl-copy": "/usr/bin/wl-copy"}, Respond: func(string, []string) (string, error) { return "", nil }}
	client2 := &Client{Runner: fake2}
	if err := client2.CopyToClipboard(context.Background(), "/tmp/x"); err != nil {
		t.Fatal(err)
	}
	if len(fake2.Calls) != 1 || fake2.Calls[0].Name != "/usr/bin/wl-copy" {
		t.Errorf("wl-copy call = %+v", fake2.Calls)
	}
	// xclip fallback
	fake3 := &execx.Fake{Paths: map[string]string{"xclip": "/usr/bin/xclip"}, Respond: func(string, []string) (string, error) { return "", nil }}
	client3 := &Client{Runner: fake3}
	if err := client3.CopyToClipboard(context.Background(), "/tmp/x"); err != nil {
		t.Fatal(err)
	}
	if len(fake3.Calls) != 1 || !reflect.DeepEqual(fake3.Calls[0].Args, []string{"-selection", "clipboard"}) {
		t.Errorf("xclip call = %+v", fake3.Calls)
	}
	// Nothing available -> descriptive error
	client4 := &Client{Runner: &execx.Fake{Paths: map[string]string{}}}
	if err := client4.CopyToClipboard(context.Background(), "/tmp/x"); err == nil {
		t.Error("expected error without clipboard tools")
	}
}

func TestOpenDefaultAndStartArgv(t *testing.T) {
	// wslview preferred
	fake := &execx.Fake{
		Paths:   map[string]string{"wslview": "/usr/bin/wslview", "cmd.exe": "/fake/cmd.exe"},
		Respond: func(string, []string) (string, error) { return "", nil },
	}
	client := &Client{Runner: fake}
	if err := client.OpenDefault(context.Background(), "/mnt/c/Users/nick/readme.txt"); err != nil {
		t.Fatal(err)
	}
	if len(fake.Calls) != 1 || fake.Calls[0].Name != "/usr/bin/wslview" || fake.Calls[0].Args[0] != `C:\Users\nick\readme.txt` {
		t.Errorf("wslview call = %+v", fake.Calls)
	}
	// cmd start fallback
	fake2 := &execx.Fake{
		Paths:   map[string]string{"cmd.exe": "/fake/cmd.exe"},
		Respond: func(string, []string) (string, error) { return "", nil },
	}
	client2 := &Client{Runner: fake2}
	if err := client2.OpenDefault(context.Background(), "/mnt/d/a b/file.txt"); err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"/c", "start", "", `D:\a b\file.txt`}
	if len(fake2.Calls) != 1 || !reflect.DeepEqual(fake2.Calls[0].Args, wantArgs) {
		t.Errorf("cmd start args = %+v", fake2.Calls)
	}
	argv, err := client2.StartWindowsArgv(`C:\foo.lnk`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(argv, []string{"/fake/cmd.exe", "/c", "start", "", `C:\foo.lnk`}) {
		t.Errorf("StartWindowsArgv = %#v", argv)
	}
	// No cmd.exe anywhere
	noWin := &Client{Runner: &execx.Fake{Paths: map[string]string{}}, Root: t.TempDir()}
	if _, err := noWin.StartWindowsArgv(`C:\foo.lnk`); err == nil {
		t.Error("expected error without cmd.exe")
	}
}

func TestIsUninstaller(t *testing.T) {
	for _, s := range []string{"Revo Uninstaller", "卸载工具", "uninst_helper", "Remove Program"} {
		if !IsUninstaller(s) {
			t.Errorf("%q should be an uninstaller", s)
		}
	}
	for _, s := range []string{"Windows Terminal", "Visual Studio Code", "计算器"} {
		if IsUninstaller(s) {
			t.Errorf("%q should not be an uninstaller", s)
		}
	}
}

func TestLinkTargetExists(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "mnt", "c", "Windows", "System32")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "notepad.exe"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	client := &Client{Runner: &execx.Fake{Paths: map[string]string{}}, Root: root}
	cases := []struct {
		target string
		want   bool
	}{
		{`C:\Windows\System32\notepad.exe`, true},
		{`C:\Windows\System32\missing.exe`, false},
		{`%windir%\System32\notepad.exe`, true},
		{`%WINDIR%\System32\gone.exe`, false},
		{`\\server\share\app.exe`, true}, // unmappable: kept
		{`shell:AppsFolder\Microsoft.WindowsCalculator_8wekyb3d8bbwe!App`, true},
	}
	for _, c := range cases {
		if got := client.linkTargetExists(c.target); got != c.want {
			t.Errorf("linkTargetExists(%q) = %v, want %v", c.target, got, c.want)
		}
	}
}
