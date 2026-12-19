package apps

import (
	"reflect"
	"testing"
	"time"
)

func TestIsNoiseShortcut(t *testing.T) {
	noise := []struct{ name, target string }{
		{"Uninstall Foo", `C:\Program Files\Foo\unins000.exe`},
		{"卸载 Foo", `C:\Program Files\Foo\uninst.exe`},
		{"7-Zip Help", `C:\Program Files\7-Zip\7-zip.chm`},
		{"README", `C:\Program Files\Foo\README.txt`},
		{"Product Documentation", `C:\Program Files\Foo\docs.html`},
		{"Visit Website", `https://example.com`},
		{"Foo URL", `C:\Program Files\Foo\foo.url`},
		{"Check for Updates", `C:\Program Files\Foo\updater.exe`},
		{"Windows Update", `C:\Windows\System32\wuapp.exe`},
		{"Foo Setup", `C:\Program Files\Foo\setup.exe`},
		{"Visual Studio Installer", `C:\Program Files\Microsoft Visual Studio\Installer\setup.exe`},
		{"Repair Foo", `C:\Program Files\Foo\repair.exe`},
		{"License Agreement", `C:\Program Files\Foo\license.rtf`},
		{"Release Notes", `C:\Program Files\Foo\releasenotes.txt`},
		{"产品反馈", `C:\Program Files\Foo\feedback.exe`},
		{"Feedback Tool", `C:\Program Files\Foo\feedback.exe`},
		{"Foo", `C:\Program Files\Foo\uninstall.exe`},
	}
	for _, c := range noise {
		if !IsNoiseShortcut(c.name, c.target) {
			t.Errorf("IsNoiseShortcut(%q, %q) = false, want noise", c.name, c.target)
		}
	}
	real := []struct{ name, target string }{
		{"Windows Terminal", `C:\Program Files\Windows Terminal\wt.exe`},
		{"Visual Studio Code", `C:\Users\nick\AppData\Local\Programs\Microsoft VS Code\Code.exe`},
		{"文件资源管理器", `C:\Windows\explorer.exe`},
		{"记事本", `C:\Windows\System32\notepad.exe`},
		{"计算器", `C:\Windows\System32\calc.exe`},
		{"Microsoft Edge", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`},
		{"7-Zip File Manager", `C:\Program Files\7-Zip\7zFM.exe`},
		{"VLC media player", `C:\Program Files\VideoLAN\VLC\vlc.exe`},
		{"Curl", `C:\Windows\System32\curl.exe`}, // "url" inside "curl" must not match
		{"GitHub Desktop", `C:\Users\nick\AppData\Local\GitHubDesktop\GitHubDesktop.exe`},
		{"Excel", `C:\Program Files\Microsoft Office\root\Office16\EXCEL.EXE`},
		{"Adobe Acrobat Reader", `C:\Program Files\Adobe\Acrobat DC\Acrobat\Acrobat.exe`},
	}
	for _, c := range real {
		if IsNoiseShortcut(c.name, c.target) {
			t.Errorf("IsNoiseShortcut(%q, %q) = true, want real app", c.name, c.target)
		}
	}
}

func TestIsNonExecutableTarget(t *testing.T) {
	docs := []string{
		`C:\Foo\readme.txt`, `C:\Foo\README.MD`, `C:\Foo\manual.pdf`, `C:\Foo\help.chm`,
		`C:\Foo\index.html`, `C:\Foo\page.htm`, `C:\Foo\site.url`, `C:\Foo\doc.rtf`,
		`C:\Foo\report.docx`, `C:\Foo\data.xlsx`, `C:\Foo\slides.pptx`, `C:\Foo\feed.xml`,
		`C:\Foo\config.json`, `C:\Foo\app.log`,
	}
	for _, p := range docs {
		if !IsNonExecutableTarget(p) {
			t.Errorf("IsNonExecutableTarget(%q) = false, want doc", p)
		}
	}
	execs := []string{
		`C:\Windows\notepad.exe`, `C:\Foo\run.bat`, `C:\Foo\run.cmd`, `C:\Foo\tool.com`,
		`C:\Windows\System32\dsa.msc`, `C:\Foo\app.appref-ms`, `C:\Foo\script.ps1`,
		`C:\Foo\folder`, `C:\Program Files\App`,
	}
	for _, p := range execs {
		if IsNonExecutableTarget(p) {
			t.Errorf("IsNonExecutableTarget(%q) = true, want executable/folder", p)
		}
	}
}

func TestCurateWindowsApps(t *testing.T) {
	lnk := func(name, target, winPath string) App {
		return App{
			ID: "win:" + winPath, Name: name, Kind: KindWindows, Type: TypeGUI,
			WinPath: winPath, Target: target, Source: "Start Menu", SourcePath: "/mnt/c" + winPath,
		}
	}
	list := []App{
		lnk("Windows Terminal (Admin)", `C:\Windows\wt.exe`, `C:\Start Menu\Windows Terminal (Admin).lnk`),
		lnk("Windows Terminal", `C:\Windows\wt.exe`, `C:\Start Menu\Windows Terminal.lnk`),
		lnk("Windows Terminal Long Name", `c:\windows\WT.EXE`, `C:\Start Menu\Windows Terminal Long Name.lnk`), // case-insensitive dup
		lnk("7-Zip Help", `C:\Program Files\7-Zip\7z.chm`, `C:\Start Menu\7-Zip Help.lnk`),
		lnk("Uninstall Foo", `C:\Foo\uninst.exe`, `C:\Start Menu\Uninstall Foo.lnk`),
		lnk("Release Notes", `C:\Foo\notes.txt`, `C:\Start Menu\Release Notes.lnk`),
		lnk("Notepad", `C:\Windows\notepad.exe`, `C:\Start Menu\Notepad.lnk`),
		lnk("Folder Shortcut", `C:\Users\nick\Documents`, `C:\Start Menu\Documents.lnk`),
		{ID: "exe:c:\\bin\\uninstall-helper.exe", Name: "uninstall-helper", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\bin\uninstall-helper.exe`, Source: "Windows PATH", SourcePath: "/mnt/c/bin/uninstall-helper.exe"},
		{ID: "exe:c:\\bin\\tool.exe", Name: "tool", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\bin\tool.exe`, Source: "Windows PATH", SourcePath: "/mnt/c/bin/tool.exe"},
		{ID: "lnx:/apps/code.desktop", Name: "Visual Studio Code", Kind: KindLinux, Type: TypeGUI, Command: "code"},
		{ID: "bin:/usr/bin/docker", Name: "docker", Kind: KindLinux, Type: TypeCLI, Command: "/usr/bin/docker"},
	}
	got := CurateWindowsApps(list)
	var names []string
	for _, a := range got {
		names = append(names, a.Name)
	}
	want := []string{"Windows Terminal", "Notepad", "Folder Shortcut", "tool", "Visual Studio Code", "docker"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("curated names = %v, want %v", names, want)
	}
	for _, a := range got {
		switch a.Name {
		case "tool":
			if !a.WinExe {
				t.Error("Windows PATH exe must be marked WinExe")
			}
		case "Windows Terminal":
			if a.WinExe {
				t.Error("Start Menu shortcut must not be marked WinExe")
			}
			if a.WinPath != `C:\Start Menu\Windows Terminal.lnk` || a.Target != `C:\Windows\wt.exe` {
				t.Errorf("dedupe kept wrong entry: %+v", a)
			}
		}
	}
	// Empty input stays empty, non-nil is not required.
	if out := CurateWindowsApps(nil); len(out) != 0 {
		t.Errorf("nil input = %+v", out)
	}
}

func TestNormalizeCachedApps(t *testing.T) {
	// Simulate an old (v1) cache: Windows PATH exes have WinExe=false and the
	// Start Menu still contains noise + duplicates.
	old := []App{
		{ID: "exe:c:\\bin\\calc.exe", Name: "calc", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\bin\calc.exe`, Source: "Windows PATH", SourcePath: "/mnt/c/bin/calc.exe"},
		{ID: "win:a", Name: "Windows Terminal (Preview)", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\SM\WT Preview.lnk`, Target: `C:\Windows\wt.exe`, Source: "Start Menu"},
		{ID: "win:b", Name: "Windows Terminal", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\SM\WT.lnk`, Target: `C:\Windows\wt.exe`, Source: "Start Menu"},
		{ID: "win:c", Name: "ReadMe", Kind: KindWindows, Type: TypeGUI, WinPath: `C:\SM\ReadMe.lnk`, Target: `C:\Program Files\App\README.txt`, Source: "Start Menu"},
		{ID: "lnx:/x.desktop", Name: "X", Kind: KindLinux, Type: TypeGUI, Command: "x"},
	}
	got := NormalizeCachedApps(old)
	var names []string
	for _, a := range got {
		names = append(names, a.Name)
	}
	if !reflect.DeepEqual(names, []string{"calc", "Windows Terminal", "X"}) {
		t.Fatalf("normalized = %v", names)
	}
	if !got[0].WinExe {
		t.Error("legacy Windows PATH exe not marked WinExe")
	}
	if got[1].WinExe {
		t.Error("Start Menu shortcut marked WinExe")
	}
}

func TestCacheVersionAndFreshness(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	// A cache without the current schema version is never fresh, so NewModel
	// triggers a background rescan while still showing normalized cached apps.
	old := &Cache{ScannedAt: now}
	if old.Fresh(now) {
		t.Error("cache with version 0 must not be fresh")
	}
	cur := &Cache{Version: CacheVersion, ScannedAt: now}
	if !cur.Fresh(now.Add(23 * time.Hour)) {
		t.Error("current-version cache should be fresh for 24h")
	}
	if cur.Fresh(now.Add(25 * time.Hour)) {
		t.Error("current-version cache should expire after 24h")
	}
	if cur.Fresh(now.Add(-2 * time.Hour)) {
		t.Error("future timestamp should not be fresh")
	}
}
