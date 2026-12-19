// Package apps discovers launchable programs: Linux .desktop entries, user
// CLI bin directories, Windows Start Menu .lnk shortcuts and Windows PATH
// .exe files. It also owns the app cache, frecency usage tracking and the
// run-selector config.conf extra-argument matching.
package apps

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"wsl-hub/internal/config"
	"wsl-hub/internal/win"
)

// Kind is the platform family of an app.
type Kind int

const (
	KindLinux Kind = iota
	KindWindows
)

// Type is how an app attaches to the terminal.
type Type int

const (
	TypeGUI Type = iota
	TypeCLI
)

// Label returns the badge text for the kind.
func (k Kind) Label() string {
	if k == KindWindows {
		return "WIN"
	}
	return "LNX"
}

// Label returns the badge text for the type.
func (t Type) Label() string {
	if t == TypeCLI {
		return "CLI"
	}
	return "GUI"
}

// App is one launchable entry.
type App struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       Kind     `json:"kind"`
	Type       Type     `json:"type"`
	Command    string   `json:"command,omitempty"` // Linux executable or command name
	Args       []string `json:"args,omitempty"`    // Linux arguments from Exec=
	ExecRaw    string   `json:"exec_raw,omitempty"`
	Source     string   `json:"source"`      // short source label, e.g. "~/.local/bin"
	SourcePath string   `json:"source_path"` // source file/dir in WSL for "打开位置"
	WinPath    string   `json:"win_path,omitempty"`
	Target     string   `json:"target,omitempty"`
	WinExe     bool     `json:"win_exe,omitempty"` // discovered from Windows PATH (%PATH%)

	// Filled in from run-selector config.conf; not persisted differently.
	ExtraArgs string   `json:"extra_args,omitempty"`
	Extra     []string `json:"extra,omitempty"`
}

// IsWindows reports whether the app is a Windows .lnk or .exe.
func (a App) IsWindows() bool { return a.Kind == KindWindows }

// Badges returns badge labels in display order (type, kind).
func (a App) Badges() []string { return []string{a.Type.Label(), a.Kind.Label()} }

// CommandLine renders the effective command for the preview pane.
func (a App) CommandLine() string {
	if a.IsWindows() {
		return a.WinPath
	}
	parts := append([]string{a.Command}, a.Args...)
	parts = append(parts, a.Extra...)
	return strings.Join(parts, " ")
}

// slashPath normalises Windows backslashes so path functions work on Linux.
func slashPath(p string) string {
	return strings.ReplaceAll(filepath.ToSlash(p), `\`, "/")
}

// Basename returns the command basename used for config.conf matching.
func (a App) Basename() string {
	src := a.Command
	if a.IsWindows() {
		src = a.WinPath
	}
	base := filepath.Base(slashPath(src))
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// MatchNames lists the names config.conf may use to match this app: display
// name and command basename (plus Windows exe basename).
func (a App) MatchNames() []string {
	names := []string{a.Name, a.Basename()}
	if a.IsWindows() {
		base := filepath.Base(slashPath(a.WinPath))
		names = append(names, strings.TrimSuffix(base, filepath.Ext(base)))
	}
	return names
}

// UsageKey is the stable key under which launches are recorded.
func (a App) UsageKey() string {
	if a.IsWindows() {
		return "win:" + strings.ToLower(a.WinPath)
	}
	return "lnx:" + strings.ToLower(a.Command)
}

// TargetDir returns the directory that "open location" should show (the
// folder containing the .desktop file or user executable).
func (a App) TargetDir() string {
	p := a.SourcePath
	if p == "" {
		p = a.Command
	}
	if p == "" {
		return ""
	}
	if st, err := os.Stat(p); err == nil && st.IsDir() {
		return p
	}
	return filepath.Dir(p)
}

// DesktopEntry is the subset of a .desktop [Desktop Entry] we care about.
type DesktopEntry struct {
	Name      string
	NameZh    string
	Exec      string
	Terminal  bool
	NoDisplay bool
	Hidden    bool
	Type      string
	Path      string
}

// ParseDesktop parses the [Desktop Entry] group of a .desktop file.
func ParseDesktop(content string) (DesktopEntry, bool) {
	var e DesktopEntry
	section := ""
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		if section != "Desktop Entry" {
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		switch key {
		case "Name":
			e.Name = val
		case "Name[zh_CN]":
			e.NameZh = val
		case "Exec":
			e.Exec = val
		case "Terminal":
			e.Terminal = strings.EqualFold(val, "true")
		case "NoDisplay":
			e.NoDisplay = strings.EqualFold(val, "true")
		case "Hidden":
			e.Hidden = strings.EqualFold(val, "true")
		case "Type":
			e.Type = val
		case "Path":
			e.Path = val
		}
	}
	if e.Name == "" && e.NameZh == "" {
		return e, false
	}
	if e.NameZh != "" {
		e.Name = e.NameZh
	}
	if e.Exec == "" {
		return e, false
	}
	if e.Type != "" && !strings.EqualFold(e.Type, "Application") {
		return e, false
	}
	return e, true
}

var fieldCodeRe = regexp.MustCompile(`%[fFuUdDnNickvm]`)

// ExpandExec strips freedesktop field codes from an Exec= value and splits
// it into argv using shell-like quoting rules.
func ExpandExec(execLine string) []string {
	tokens := config.SplitArgs(execLine)
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		t = strings.ReplaceAll(t, "%%", "\x00")
		t = fieldCodeRe.ReplaceAllString(t, "")
		t = strings.ReplaceAll(t, "\x00", "%")
		if t == "" {
			continue
		}
		out = append(out, t)
	}
	return out
}

// Scanner discovers apps from the local filesystem and Windows.
type Scanner struct {
	Paths config.Paths
	Win   *win.Client
	Home  string

	// Overrides for tests. Nil means use the production defaults.
	DesktopDirs []string
	BinDirs     []string
}

// NewScanner builds a Scanner with production defaults.
func NewScanner(paths config.Paths, w *win.Client) *Scanner {
	return &Scanner{Paths: paths, Win: w, Home: paths.Home}
}

func (s *Scanner) home() string {
	if s.Home != "" {
		return s.Home
	}
	return s.Paths.Home
}

// DesktopDirs returns the .desktop directories, user overrides first.
func (s *Scanner) desktopDirs() []string {
	if s.DesktopDirs != nil {
		return s.DesktopDirs
	}
	home := s.home()
	return []string{
		filepath.Join(home, ".local/share/applications"),
		filepath.Join(home, ".local/share/flatpak/exports/share/applications"),
		"/usr/local/share/applications",
		"/usr/share/applications",
		"/var/lib/flatpak/exports/share/applications",
	}
}

// BinDirs returns the user CLI bin directories.
func (s *Scanner) binDirs() []string {
	if s.BinDirs != nil {
		return s.BinDirs
	}
	home := s.home()
	return []string{
		filepath.Join(home, ".local/bin"),
		filepath.Join(home, "bin"),
		filepath.Join(home, "go/bin"),
		filepath.Join(home, ".cargo/bin"),
		filepath.Join(home, ".npm-global/bin"),
		filepath.Join(home, ".opencode/bin"),
	}
}

// ScanLinux scans .desktop files and user bin directories.
func (s *Scanner) ScanLinux() []App {
	home := s.home()
	var out []App
	seenApp := map[string]bool{}
	add := func(a App) {
		key := strings.ToLower(a.Name) + "|" + strings.ToLower(a.Command) + "|" + strings.ToLower(a.Kind.Label())
		if seenApp[key] {
			return
		}
		seenApp[key] = true
		out = append(out, a)
	}
	for _, dir := range s.desktopDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".desktop") {
				continue
			}
			full := filepath.Join(dir, de.Name())
			data, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			entry, ok := ParseDesktop(string(data))
			if !ok || entry.NoDisplay || entry.Hidden {
				continue
			}
			argv := ExpandExec(entry.Exec)
			if len(argv) == 0 || argv[0] == "" {
				continue
			}
			typ := TypeGUI
			if entry.Terminal {
				typ = TypeCLI
			}
			add(App{
				ID:         "lnx:" + full,
				Name:       entry.Name,
				Kind:       KindLinux,
				Type:       typ,
				Command:    argv[0],
				Args:       argv[1:],
				ExecRaw:    entry.Exec,
				Source:     config.ShortenHome(dir, home),
				SourcePath: full,
			})
		}
	}
	for _, dir := range s.binDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if de.IsDir() || strings.HasPrefix(de.Name(), ".") {
				continue
			}
			info, err := de.Info()
			if err != nil || info.Mode()&0o111 == 0 {
				continue
			}
			full := filepath.Join(dir, de.Name())
			add(App{
				ID:         "bin:" + full,
				Name:       de.Name(),
				Kind:       KindLinux,
				Type:       TypeCLI,
				Command:    full,
				Source:     config.ShortenHome(dir, home),
				SourcePath: full,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// ScanWindows discovers Start Menu .lnk shortcuts and Windows PATH .exe
// files. Missing Windows integration (non-WSL) simply yields no apps.
func (s *Scanner) ScanWindows(ctx context.Context) []App {
	if s.Win == nil {
		return nil
	}
	var out []App
	seen := map[string]bool{}

	links, _ := s.Win.StartMenuLinks(ctx)
	for _, l := range links {
		if win.IsUninstaller(l.Name) || win.IsUninstaller(filepath.Base(filepath.ToSlash(l.Target))) {
			continue
		}
		key := "win:" + strings.ToLower(l.WinPath)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, App{
			ID:         key,
			Name:       l.Name,
			Kind:       KindWindows,
			Type:       TypeGUI,
			WinPath:    l.WinPath,
			Target:     l.Target,
			Source:     "Start Menu",
			SourcePath: l.WSLPath,
		})
	}
	exes, _ := s.Win.WindowsPATHExes(ctx)
	for _, e := range exes {
		if win.IsUninstaller(e.Name) {
			continue
		}
		key := "exe:" + strings.ToLower(e.WinPath)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, App{
			ID:         key,
			Name:       e.Name,
			Kind:       KindWindows,
			Type:       TypeGUI,
			WinPath:    e.WinPath,
			WinExe:     true,
			Source:     "Windows PATH",
			SourcePath: e.WSLPath,
		})
	}
	out = CurateWindowsApps(out)
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// ScanAll returns Linux apps followed by Windows apps.
func (s *Scanner) ScanAll(ctx context.Context) []App {
	out := s.ScanLinux()
	out = append(out, s.ScanWindows(ctx)...)
	return out
}

// CacheTTL is how long the app cache is considered fresh.
const CacheTTL = 24 * time.Hour

// Cache is the on-disk ~/.cache/wsl-hub/apps.json payload.
type Cache struct {
	Version   int       `json:"version,omitempty"`
	ScannedAt time.Time `json:"scanned_at"`
	Apps      []App     `json:"apps"`
}

// Fresh reports whether the cache can be used without rescanning.
func (c *Cache) Fresh(now time.Time) bool {
	if c == nil || c.ScannedAt.IsZero() || c.Version != CacheVersion {
		return false
	}
	age := now.Sub(c.ScannedAt)
	return age >= -time.Hour && age < CacheTTL
}

// ApplyExtras returns a copy of list with run-selector extra args attached.
func ApplyExtras(list []App, rules []config.ExtraRule) []App {
	out := make([]App, len(list))
	for i, a := range list {
		args, raw, ok := config.MatchExtra(rules, a.MatchNames()...)
		if ok {
			a.Extra = args
			a.ExtraArgs = raw
		} else {
			a.Extra = nil
			a.ExtraArgs = ""
		}
		out[i] = a
	}
	return out
}
