package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Bookmark is one entry of dir-selector's dirs.conf (`name|path`).
type Bookmark struct {
	Name string
	Path string // expanded path
	Raw  string // path as written in the file (for round-tripping)
}

// ParseDirsConf parses dirs.conf content. `#` comments and blank lines are
// ignored; `~` and `$HOME` are expanded.
func ParseDirsConf(text, home string) []Bookmark {
	var out []Bookmark
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "|")
		if idx < 0 {
			// A bare path is treated as a bookmark named after its basename.
			raw := line
			path := ExpandPath(raw, home)
			if path == "" {
				continue
			}
			out = append(out, Bookmark{Name: filepath.Base(path), Path: path, Raw: raw})
			continue
		}
		name := strings.TrimSpace(line[:idx])
		raw := strings.TrimSpace(line[idx+1:])
		path := ExpandPath(raw, home)
		if path == "" {
			continue
		}
		if name == "" {
			name = filepath.Base(path)
		}
		out = append(out, Bookmark{Name: name, Path: path, Raw: raw})
	}
	return out
}

// ReadDirsConf reads and parses a dirs.conf file. A missing file is not an
// error: it yields an empty bookmark list.
func ReadDirsConf(path, home string) ([]Bookmark, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return ParseDirsConf(string(data), home), nil
}

// BookmarkName derives a default bookmark name from a directory path.
func BookmarkName(path string) string {
	clean := filepath.Clean(path)
	base := filepath.Base(clean)
	if base == "/" || base == "." || base == "" {
		return clean
	}
	return base
}

// AppendBookmarkFile adds `name|path` to dirs.conf, skipping the write when
// the same path is already bookmarked. It returns whether a line was added.
func AppendBookmarkFile(confPath, home, name, dir string) (bool, error) {
	dir = filepath.Clean(dir)
	if name == "" {
		name = BookmarkName(dir)
	}
	var text string
	if data, err := os.ReadFile(confPath); err == nil {
		text = string(data)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	for _, b := range ParseDirsConf(text, home) {
		if filepath.Clean(b.Path) == dir {
			return false, nil
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += name + "|" + dir + "\n"
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(confPath, []byte(text), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveBookmarkFile deletes every line matching the bookmark's path (or,
// when path is empty, its name). Comments and other lines are preserved.
func RemoveBookmarkFile(confPath, home string, target Bookmark) (bool, error) {
	data, err := os.ReadFile(confPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	lines := strings.SplitAfter(string(data), "\n")
	var (
		kept    strings.Builder
		removed bool
	)
	for _, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\n"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			kept.WriteString(line)
			continue
		}
		bs := ParseDirsConf(trimmed, home)
		if len(bs) == 1 {
			b := bs[0]
			match := false
			if target.Path != "" {
				match = filepath.Clean(b.Path) == filepath.Clean(target.Path)
			} else if target.Name != "" {
				match = b.Name == target.Name
			}
			if match {
				removed = true
				continue
			}
		}
		kept.WriteString(line)
	}
	if !removed {
		return false, nil
	}
	if err := os.WriteFile(confPath, []byte(kept.String()), 0o644); err != nil {
		return false, err
	}
	return true, nil
}
