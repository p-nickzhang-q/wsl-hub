package apps

import (
	"path/filepath"
	"strings"

	"wsl-hub/internal/win"
)

// noiseKeywords are words in a Start Menu shortcut's display name (or target
// basename) that mark it as maintenance/documentation noise rather than a
// launchable app: uninstallers, readmes/help, websites, updaters, installers,
// repair tools, licenses, release notes and feedback shortcuts.
var noiseKeywords = []string{
	"uninstall", "uninst",
	"readme", "help", "documentation",
	"website", "url",
	"update", "updater",
	"setup", "install", "installer",
	"repair", "license",
	"release notes", "release note", "feedback",
	"卸载", "帮助", "文档", "链接", "升级", "安装", "修复", "许可", "产品反馈",
}

// IsNoiseShortcut reports whether a Start Menu shortcut looks like an
// installer/uninstaller, help file, website link, updater, license or
// feedback entry. ASCII keywords are matched on word boundaries so real apps
// like "Curl" are not caught by "url".
func IsNoiseShortcut(name, target string) bool {
	if win.IsUninstaller(name) || win.IsUninstaller(target) {
		return true
	}
	lowerName := strings.ToLower(name)
	lowerTarget := strings.ToLower(target)
	for _, kw := range noiseKeywords {
		if hasWord(lowerName, kw) || hasWord(lowerTarget, kw) {
			return true
		}
	}
	return false
}

func hasWord(s, word string) bool {
	if word == "" || s == "" {
		return false
	}
	if !isASCII(word) {
		return strings.Contains(s, word)
	}
	for from := 0; from < len(s); {
		idx := strings.Index(s[from:], word)
		if idx < 0 {
			return false
		}
		i := from + idx
		end := i + len(word)
		beforeOK := i == 0 || !isAlnum(s[i-1])
		afterOK := end == len(s) || !isAlnum(s[end])
		if beforeOK && afterOK {
			return true
		}
		from = i + 1
	}
	return false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isAlnum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// IsNonExecutableTarget reports whether a shortcut target is a document or
// link file rather than an app/script/command.
func IsNonExecutableTarget(target string) bool {
	p := strings.ReplaceAll(strings.TrimSpace(target), `\`, "/")
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".txt", ".md", ".pdf", ".chm", ".htm", ".html", ".url", ".rtf",
		".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".xml", ".json", ".log":
		return true
	}
	return false
}

// betterShortcutName reports whether candidate is a friendlier name than
// current: fewer parenthesised suffixes first, then shorter, then
// lexicographic.
func betterShortcutName(candidate, current string) bool {
	ac, cc := strings.Count(candidate, "("), strings.Count(current, "(")
	if ac != cc {
		return ac < cc
	}
	la, lc := len([]rune(candidate)), len([]rune(current))
	if la != lc {
		return la < lc
	}
	return strings.ToLower(candidate) < strings.ToLower(current)
}

// CurateWindowsApps removes Start Menu noise, marks Windows PATH .exe entries
// with WinExe, and dedupes Start Menu shortcuts by target (case-insensitive)
// keeping the friendliest/shortest name. Non-Windows apps pass through.
func CurateWindowsApps(list []App) []App {
	out := make([]App, 0, len(list))
	byTarget := map[string]int{}
	for _, a := range list {
		if a.Kind != KindWindows {
			out = append(out, a)
			continue
		}
		if !a.WinExe && (a.Source == "Windows PATH" || strings.HasPrefix(a.ID, "exe:")) {
			a.WinExe = true
		}
		if a.WinExe {
			if win.IsUninstaller(a.Name) {
				continue
			}
			out = append(out, a)
			continue
		}
		if IsNoiseShortcut(a.Name, a.Target) || IsNonExecutableTarget(a.Target) {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(a.Target))
		if key == "" {
			key = "lnk:" + strings.ToLower(a.WinPath)
		}
		if idx, ok := byTarget[key]; ok {
			if betterShortcutName(a.Name, out[idx].Name) {
				out[idx] = a
			}
			continue
		}
		byTarget[key] = len(out)
		out = append(out, a)
	}
	return out
}

// NormalizeCachedApps prepares apps loaded from an older cache version:
// marks Windows PATH exe entries as WinExe so they are hidden by default and
// applies the current curation rules to Start Menu shortcuts.
func NormalizeCachedApps(list []App) []App {
	return CurateWindowsApps(list)
}
