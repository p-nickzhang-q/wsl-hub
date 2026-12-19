// Package win wraps the Windows-side integration points: path translation
// (wslpath / /mnt mapping), Explorer, clipboard, Windows default open,
// Start Menu .lnk discovery and Windows PATH .exe discovery.
//
// Every external command goes through execx.Runner so the whole package can
// be tested without WSL or Windows.
package win

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"wsl-hub/internal/execx"
)

// DefaultTimeout is used for short Windows helper calls.
const DefaultTimeout = 6 * time.Second

// MountToDrive converts a /mnt/<drive> WSL path into a Windows path. It
// returns false for paths outside /mnt/<single letter>.
func MountToDrive(wslPath string) (string, bool) {
	p := filepath.ToSlash(wslPath)
	if !strings.HasPrefix(p, "/mnt/") {
		return "", false
	}
	rest := p[len("/mnt/"):]
	if len(rest) == 0 {
		return "", false
	}
	drive := rest[0]
	if !(drive >= 'a' && drive <= 'z' || drive >= 'A' && drive <= 'Z') {
		return "", false
	}
	if len(rest) > 1 && rest[1] != '/' {
		return "", false
	}
	rest = strings.TrimPrefix(rest[1:], "/")
	win := strings.ToUpper(string(drive)) + `:\`
	if rest != "" {
		win += strings.ReplaceAll(rest, "/", `\`)
	}
	return win, true
}

// WinPathToWSL converts a Windows drive path (C:\foo\bar or C:/foo) into a
// WSL /mnt path. UNC and device paths return false.
func WinPathToWSL(winPath string) (string, bool) {
	p := strings.TrimSpace(winPath)
	p = strings.TrimPrefix(p, `\\?\`)
	if len(p) < 2 || p[1] != ':' {
		return "", false
	}
	drive := p[0]
	if !(drive >= 'a' && drive <= 'z' || drive >= 'A' && drive <= 'Z') {
		return "", false
	}
	rest := strings.ReplaceAll(p[2:], `\`, "/")
	rest = strings.TrimSuffix(rest, "/")
	if rest != "" && !strings.HasPrefix(rest, "/") {
		rest = "/" + rest
	}
	return "/mnt/" + strings.ToLower(string(drive)) + rest, true
}

// ParseWinPathEnv splits the output of `cmd.exe /c echo %PATH%` into WSL
// directories, mapping drive letters and dropping entries that cannot be
// mapped or repeated.
func ParseWinPathEnv(out string) []string {
	out = strings.ReplaceAll(out, "\r\n", "\n")
	fields := strings.FieldsFunc(out, func(r rune) bool { return r == ';' || r == '\n' })
	seen := map[string]bool{}
	var dirs []string
	for _, f := range fields {
		f = strings.Trim(strings.TrimSpace(f), `"`)
		if f == "" {
			continue
		}
		wsl, ok := WinPathToWSL(f)
		if !ok {
			continue
		}
		if !seen[wsl] {
			seen[wsl] = true
			dirs = append(dirs, wsl)
		}
	}
	return dirs
}

// IsUninstaller reports whether a name looks like an uninstaller entry that
// should be hidden from the launcher.
func IsUninstaller(name string) bool {
	l := strings.ToLower(name)
	for _, kw := range []string{"uninstall", "uninst", "卸载", "remove program", "removeprogram"} {
		if strings.Contains(l, kw) {
			return true
		}
	}
	return false
}

// Client performs Windows integration calls. Root defaults to "/" so tests
// can point it at a temp tree; MntRoot defaults to "/mnt".
type Client struct {
	Runner execx.Runner
	Root   string // filesystem root, default "/"
	Distro string // WSL distro name for UNC fallback
}

// NewClient returns a Client with production defaults.
func NewClient(r execx.Runner) *Client {
	return &Client{
		Runner: r,
		Root:   "/",
		Distro: os.Getenv("WSL_DISTRO_NAME"),
	}
}

func (c *Client) root() string {
	if c.Root == "" {
		return "/"
	}
	return c.Root
}

// MountRoot returns the WSL mount point (/mnt).
func (c *Client) MountRoot() string {
	return filepath.Join(c.root(), "mnt")
}

// WinPath translates a WSL path into a Windows path. /mnt/<drive> paths are
// mapped directly; everything else goes through wslpath -w, falling back to
// a \\wsl.localhost UNC path when the distro name is known.
func (c *Client) WinPath(ctx context.Context, wslPath string) (string, error) {
	if wslPath == "" {
		return "", &PathError{Path: wslPath, Msg: "空路径"}
	}
	abs := wslPath
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs
	}
	if win, ok := MountToDrive(abs); ok {
		return win, nil
	}
	cctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	if out, err := c.Runner.Output(cctx, "wslpath", "-w", abs); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out), nil
	}
	if c.Distro != "" {
		rel := strings.TrimPrefix(filepath.ToSlash(abs), "/")
		unc := `\\wsl.localhost\` + c.Distro
		if rel != "" {
			unc += `\` + strings.ReplaceAll(rel, "/", `\`)
		}
		return unc, nil
	}
	return "", &PathError{Path: wslPath, Msg: "无法转换为 Windows 路径"}
}

// PathError describes a path translation failure.
type PathError struct {
	Path string
	Msg  string
}

func (e *PathError) Error() string { return e.Msg + ": " + e.Path }

// findExe resolves a Windows executable: PATH first, then the usual
// /mnt/c/Windows locations.
func (c *Client) findExe(name string, candidates ...string) (string, error) {
	if p, err := c.Runner.LookPath(name); err == nil && p != "" {
		return p, nil
	}
	for _, cand := range candidates {
		full := filepath.Join(c.root(), strings.TrimPrefix(filepath.ToSlash(cand), "/"))
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			return full, nil
		}
	}
	return "", &PathError{Path: name, Msg: "找不到命令"}
}

// CmdExe returns the path to cmd.exe.
func (c *Client) CmdExe() (string, error) {
	return c.findExe("cmd.exe", "/mnt/c/Windows/System32/cmd.exe")
}

// PowerShellExe returns the path to powershell.exe.
func (c *Client) PowerShellExe() (string, error) {
	return c.findExe("powershell.exe", "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe")
}

// ExplorerExe returns the path to explorer.exe.
func (c *Client) ExplorerExe() (string, error) {
	return c.findExe("explorer.exe", "/mnt/c/Windows/explorer.exe")
}

// ExplorerOpen opens dir (or selects a file with selectFile) in Windows
// Explorer. explorer.exe frequently exits with code 1 even on success, so
// exit status is ignored once the executable has started.
func (c *Client) ExplorerOpen(ctx context.Context, wslPath string, selectFile bool) error {
	exe, err := c.ExplorerExe()
	if err != nil {
		return err
	}
	win, err := c.WinPath(ctx, wslPath)
	if err != nil {
		return err
	}
	arg := win
	if selectFile {
		arg = `/select,` + win
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	_, _ = c.Runner.Output(cctx, exe, arg)
	return nil
}

// CopyToClipboard copies text using clip.exe, falling back to wl-copy/xclip.
func (c *Client) CopyToClipboard(ctx context.Context, text string) error {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if p, err := c.Runner.LookPath("clip.exe"); err == nil && p != "" {
		if _, err := c.Runner.Input(cctx, text, p); err == nil {
			return nil
		} else {
			return err
		}
	}
	if p, err := c.Runner.LookPath("wl-copy"); err == nil && p != "" {
		if _, err := c.Runner.Input(cctx, text, p); err == nil {
			return nil
		}
	}
	if p, err := c.Runner.LookPath("xclip"); err == nil && p != "" {
		if _, err := c.Runner.Input(cctx, text, p, "-selection", "clipboard"); err == nil {
			return nil
		}
	}
	if p, err := c.Runner.LookPath("xsel"); err == nil && p != "" {
		if _, err := c.Runner.Input(cctx, text, p, "--clipboard", "--input"); err == nil {
			return nil
		}
	}
	return &PathError{Path: "clip.exe", Msg: "找不到剪贴板工具（clip.exe / wl-copy / xclip）"}
}

// OpenDefault opens a WSL path with the Windows default program. wslview is
// preferred when installed; otherwise `cmd.exe /c start "" "<winpath>"`.
func (c *Client) OpenDefault(ctx context.Context, wslPath string) error {
	win, err := c.WinPath(ctx, wslPath)
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if p, err := c.Runner.LookPath("wslview"); err == nil && p != "" {
		if _, err := c.Runner.Output(cctx, p, win); err != nil {
			return err
		}
		return nil
	}
	cmdExe, err := c.CmdExe()
	if err != nil {
		return err
	}
	if _, err := c.Runner.Output(cctx, cmdExe, "/c", "start", "", win); err != nil {
		return err
	}
	return nil
}

// StartWindowsArgv builds the detached argv used to launch a Windows .lnk or
// .exe via `cmd.exe /c start "" "<winpath>"`.
func (c *Client) StartWindowsArgv(winPath string) ([]string, error) {
	cmdExe, err := c.CmdExe()
	if err != nil {
		return nil, err
	}
	return []string{cmdExe, "/c", "start", "", winPath}, nil
}

// StartMenuDirs lists existing Windows Start Menu Programs folders under
// /mnt/c (ProgramData and every user profile).
func (c *Client) StartMenuDirs() []string {
	cRoot := filepath.Join(c.root(), "mnt", "c")
	if st, err := os.Stat(cRoot); err != nil || !st.IsDir() {
		return nil
	}
	var dirs []string
	seen := map[string]bool{}
	add := func(p string) {
		if seen[p] {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			seen[p] = true
			dirs = append(dirs, p)
		}
	}
	common := filepath.Join(cRoot, "ProgramData", "Microsoft", "Windows", "Start Menu", "Programs")
	add(common)
	users, _ := os.ReadDir(filepath.Join(cRoot, "Users"))
	var names []string
	for _, u := range users {
		if u.IsDir() {
			names = append(names, u.Name())
		}
	}
	sort.Strings(names)
	for _, u := range names {
		add(filepath.Join(cRoot, "Users", u, "AppData", "Roaming", "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	return dirs
}

// Link is a resolved .lnk shortcut from the Start Menu.
type Link struct {
	Name    string // display name (file base without .lnk)
	WSLPath string // /mnt/c/.../Foo.lnk
	WinPath string // C:\...\Foo.lnk
	Target  string // Windows target path
	Args    string // shortcut arguments
}

// ParseLnkOutput parses the tab-separated output produced by the batched
// PowerShell scan: "<lnk windows path>\t<target>\t<args>".
func ParseLnkOutput(out string) []Link {
	var links []Link
	for _, raw := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		winLnk := strings.TrimSpace(parts[0])
		target := strings.TrimSpace(parts[1])
		args := ""
		if len(parts) > 2 {
			args = strings.TrimSpace(strings.Join(parts[2:], " "))
		}
		if winLnk == "" || target == "" {
			continue // UWP / Store shortcuts have no resolvable target
		}
		wsl, ok := WinPathToWSL(winLnk)
		if !ok {
			// A distro may mount drives elsewhere; fall back to wslpath-style
			// conversion via the target only when the shortcut is mappable.
			continue
		}
		name := strings.TrimSuffix(filepath.Base(filepath.ToSlash(wsl)), ".lnk")
		name = strings.TrimSuffix(name, ".LNK")
		links = append(links, Link{
			Name:    name,
			WSLPath: wsl,
			WinPath: winLnk,
			Target:  target,
			Args:    args,
		})
	}
	return links
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// StartMenuLinks scans every Start Menu Programs folder for .lnk files using
// one batched PowerShell call. Shortcuts whose target resolves to a missing
// /mnt path are dropped. It degrades to (nil, nil) when /mnt/c or
// powershell.exe is unavailable.
func (c *Client) StartMenuLinks(ctx context.Context) ([]Link, error) {
	dirs := c.StartMenuDirs()
	if len(dirs) == 0 {
		return nil, nil
	}
	ps, err := c.PowerShellExe()
	if err != nil {
		return nil, nil
	}
	var winDirs []string
	for _, d := range dirs {
		canonical := d
		if _, ok := MountToDrive(d); !ok && c.root() != "/" {
			if rel, err := filepath.Rel(c.root(), d); err == nil {
				canonical = "/" + filepath.ToSlash(rel)
			}
		}
		if w, ok := MountToDrive(canonical); ok {
			winDirs = append(winDirs, psQuote(w))
		}
	}
	if len(winDirs) == 0 {
		return nil, nil
	}
	fmtLine := "\"{0}`t{1}`t{2}\" -f $_.FullName,$s.TargetPath,$s.Arguments"
	script := "[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; " +
		"$sh=New-Object -ComObject WScript.Shell; " +
		"Get-ChildItem -LiteralPath " + strings.Join(winDirs, ",") +
		" -Recurse -Filter *.lnk -ErrorAction SilentlyContinue | ForEach-Object { " +
		"$s=$sh.CreateShortcut($_.FullName); " +
		"Write-Output (" + fmtLine + ") }"
	cctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	out, err := c.Runner.Output(cctx, ps, "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return nil, err
	}
	links := ParseLnkOutput(out)
	existing := make([]Link, 0, len(links))
	for _, l := range links {
		if c.linkTargetExists(l.Target) {
			existing = append(existing, l)
		}
	}
	return existing, nil
}

// winEnv expands the common %VAR% environment variables that appear in
// shortcut targets so existence checks work outside cmd.exe.
func winEnv(target string) string {
	if !strings.Contains(target, "%") {
		return target
	}
	var b strings.Builder
	for i := 0; i < len(target); {
		j := strings.IndexByte(target[i:], '%')
		if j < 0 {
			b.WriteString(target[i:])
			break
		}
		j += i
		b.WriteString(target[i:j])
		k := strings.IndexByte(target[j+1:], '%')
		if k < 0 {
			b.WriteString(target[j:])
			break
		}
		k += j + 1
		name := strings.ToUpper(target[j+1 : k])
		val := ""
		switch name {
		case "WINDIR", "SYSTEMROOT":
			val = `C:\Windows`
		case "PROGRAMFILES":
			val = `C:\Program Files`
		case "PROGRAMFILES(X86)":
			val = `C:\Program Files (x86)`
		case "PROGRAMDATA":
			val = `C:\ProgramData`
		case "SYSTEMDRIVE":
			val = `C:`
		}
		if val != "" {
			b.WriteString(val)
		} else {
			b.WriteString(target[j : k+1])
		}
		i = k + 1
	}
	return b.String()
}

// linkTargetExists checks that a shortcut target which maps to /mnt exists on
// disk. Targets that cannot be mapped (UNC paths, shell: links, AppIDs) are
// treated as existing because we cannot verify them here.
func (c *Client) linkTargetExists(target string) bool {
	wsl, ok := WinPathToWSL(winEnv(strings.TrimSpace(target)))
	if !ok || !strings.HasPrefix(wsl, "/mnt/") {
		return true
	}
	full := filepath.Join(c.root(), strings.TrimPrefix(wsl, "/"))
	_, err := os.Stat(full)
	return err == nil
}

// WinExe is one .exe discovered on the Windows PATH.
type WinExe struct {
	Name    string
	WSLPath string
	WinPath string
}

// listExes returns the .exe files directly inside dir.
func listExes(dir string, limit int) []os.DirEntry {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []os.DirEntry
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// ExesInDirs lists .exe files from a list of WSL directories (/mnt/...),
// reading them from fsRoot ("" or "/" for the real filesystem).
func ExesInDirs(dirs []string) []WinExe {
	return exesInDirs(dirs, "/")
}

func exesInDirs(dirs []string, fsRoot string) []WinExe {
	const perDirLimit = 300
	const totalLimit = 600
	if fsRoot == "" {
		fsRoot = "/"
	}
	var (
		out  []WinExe
		seen = map[string]bool{}
	)
	for _, dir := range dirs {
		if len(out) >= totalLimit {
			break
		}
		fsDir := filepath.Join(fsRoot, strings.TrimPrefix(filepath.ToSlash(dir), "/"))
		for _, e := range listExes(fsDir, perDirLimit) {
			wsl := filepath.ToSlash(filepath.Join(dir, e.Name()))
			win, ok := MountToDrive(wsl)
			if !ok {
				continue
			}
			key := strings.ToLower(win)
			if seen[key] {
				continue
			}
			seen[key] = true
			name := e.Name()
			name = name[:len(name)-len(filepath.Ext(name))]
			out = append(out, WinExe{Name: name, WSLPath: wsl, WinPath: win})
		}
	}
	return out
}

// WindowsPATHExes runs `cmd.exe /c echo %PATH%` and collects .exe files from
// every mapped directory. It degrades to (nil, nil) when cmd.exe is missing.
func (c *Client) WindowsPATHExes(ctx context.Context) ([]WinExe, error) {
	cmdExe, err := c.CmdExe()
	if err != nil {
		return nil, nil
	}
	cctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()
	out, err := c.Runner.Output(cctx, cmdExe, "/c", "echo", "%PATH%")
	if err != nil {
		return nil, err
	}
	dirs := ParseWinPathEnv(out)
	// Keep only directories that really exist under the client root.
	var existing []string
	for _, d := range dirs {
		full := filepath.Join(c.root(), strings.TrimPrefix(d, "/"))
		if st, err := os.Stat(full); err == nil && st.IsDir() {
			existing = append(existing, d)
		}
	}
	return exesInDirs(existing, c.root()), nil
}

// DistroLabel returns the "Ubuntu-24.04 · WSL2" context label for the header.
func DistroLabel() string {
	if d := os.Getenv("WSL_DISTRO_NAME"); d != "" {
		return d + " · WSL2"
	}
	if _, err := os.Stat("/proc/sys/fs/binfmt_misc/WSLInterop"); err == nil {
		return "WSL · WSL2"
	}
	return "Linux"
}
