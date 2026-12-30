// Package files implements read-only directory listing and lazy previews.
// It never walks directories recursively and never computes recursive sizes,
// so browsing /mnt/c stays fast.
package files

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// MaxPreviewBytes caps how much of a file is read for preview.
	MaxPreviewBytes = 64 * 1024
	// MaxPreviewLines caps how many lines of text are shown.
	MaxPreviewLines = 40
	// MaxEntries caps a single directory listing.
	MaxEntries = 2000
	// MaxInfoEntries caps how many entries get a stat() for size/mtime.
	// Entries beyond the cap still appear, just without size/time metadata.
	MaxInfoEntries = 800
	// MaxDirTop is how many top entries a directory preview shows.
	MaxDirTop = 8
)

// Entry is one row of a directory listing.
type Entry struct {
	Name      string
	Path      string
	IsDir     bool
	IsSymlink bool
	IsParent  bool
	Hidden    bool
	Size      int64
	ModTime   time.Time
	Mode      string
	HasInfo   bool
}

// DisplayName returns the name shown in the list (directories get a slash).
func (e Entry) DisplayName() string {
	if e.IsParent {
		return ".."
	}
	if e.IsDir {
		return e.Name + "/"
	}
	return e.Name
}

// List reads dir (non-recursively), hides dotfiles unless showHidden, and
// returns a parent row first, then directories, then files, each sorted
// case-insensitively by name.
func List(dir string, showHidden bool) ([]Entry, error) {
	dir = filepath.Clean(dir)
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(des)+1)
	for _, de := range des {
		if len(entries) >= MaxEntries {
			break
		}
		name := de.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		isDir := de.IsDir()
		isLink := de.Type()&os.ModeSymlink != 0
		full := filepath.Join(dir, name)
		if isLink {
			if st, err := os.Stat(full); err == nil && st.IsDir() {
				isDir = true
			}
		}
		entries = append(entries, Entry{
			Name:      name,
			Path:      full,
			IsDir:     isDir,
			IsSymlink: isLink,
			Hidden:    strings.HasPrefix(name, "."),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		ni, nj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if ni != nj {
			return ni < nj
		}
		return entries[i].Name < entries[j].Name
	})
	for i := range entries {
		if i >= MaxInfoEntries {
			break
		}
		info, err := desInfo(entries[i].Path)
		if err != nil {
			continue
		}
		entries[i].Size = info.Size()
		entries[i].ModTime = info.ModTime()
		entries[i].Mode = info.Mode().String()
		entries[i].HasInfo = true
	}
	if dir != string(filepath.Separator) {
		parent := Entry{
			Name:     "..",
			Path:     filepath.Dir(dir),
			IsDir:    true,
			IsParent: true,
		}
		entries = append([]Entry{parent}, entries...)
	}
	return entries, nil
}

func desInfo(path string) (os.FileInfo, error) {
	if st, err := os.Stat(path); err == nil {
		return st, nil
	}
	return os.Lstat(path)
}

// Filter applies a case-insensitive substring filter on names. The parent
// row is always kept.
func Filter(entries []Entry, query string) []Entry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return entries
	}
	out := make([]Entry, 0, len(entries))
	for _, e := range entries {
		if e.IsParent || strings.Contains(strings.ToLower(e.Name), q) {
			out = append(out, e)
		}
	}
	return out
}

// PreviewKind classifies a preview payload.
type PreviewKind int

const (
	PreviewEmpty PreviewKind = iota
	PreviewText
	PreviewBinary
	PreviewImage
	PreviewDir
	PreviewError
)

// Preview is the right-pane payload for the selected entry.
type Preview struct {
	Kind      PreviewKind
	Path      string
	Name      string
	IsDir     bool
	IsParent  bool
	Size      int64
	ModTime   time.Time
	Mode      string
	Lines     []string
	Truncated bool
	LineCount int
	Message   string
	Dir       DirStats
	// Image is set when Kind == PreviewImage; it is the decoded image
	// (bounded by MaxImageBytes / MaxImagePixels).
	Image *Image
}

// DirStats is the non-recursive summary used for directory previews.
type DirStats struct {
	DirCount  int
	FileCount int
	Top       []Entry
	Err       error
}

// StatDir summarises dir without recursing: counts entries and returns up to
// maxTop non-hidden entries (directories first) for the preview list.
func StatDir(dir string, maxTop int) DirStats {
	var st DirStats
	if maxTop <= 0 {
		maxTop = MaxDirTop
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		st.Err = err
		return st
	}
	var visible []Entry
	for _, de := range des {
		name := de.Name()
		full := filepath.Join(dir, name)
		isDir := de.IsDir()
		if de.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(full); err == nil && fi.IsDir() {
				isDir = true
			}
		}
		if isDir {
			st.DirCount++
		} else {
			st.FileCount++
		}
		if strings.HasPrefix(name, ".") {
			continue
		}
		visible = append(visible, Entry{Name: name, Path: full, IsDir: isDir, IsSymlink: de.Type()&os.ModeSymlink != 0})
	}
	sort.SliceStable(visible, func(i, j int) bool {
		if visible[i].IsDir != visible[j].IsDir {
			return visible[i].IsDir
		}
		ni, nj := strings.ToLower(visible[i].Name), strings.ToLower(visible[j].Name)
		if ni != nj {
			return ni < nj
		}
		return visible[i].Name < visible[j].Name
	})
	if len(visible) > maxTop {
		visible = visible[:maxTop]
	}
	for i := range visible {
		if visible[i].IsDir {
			continue
		}
		if info, err := desInfo(visible[i].Path); err == nil {
			visible[i].Size = info.Size()
			visible[i].ModTime = info.ModTime()
			visible[i].HasInfo = true
		}
	}
	st.Top = visible
	return st
}

// IsBinary reports whether data looks binary (NUL byte within the first 8KB).
func IsBinary(data []byte) bool {
	if len(data) > 8192 {
		data = data[:8192]
	}
	return bytes.IndexByte(data, 0) >= 0
}

// TextPreview reads at most maxBytes and returns up to maxLines lines.
// binary is true when a NUL byte is seen; truncated is true when the reader
// had more bytes or more lines than the caps.
func TextPreview(r io.Reader, maxBytes, maxLines int) (lines []string, binary bool, truncated bool, err error) {
	if maxBytes <= 0 {
		maxBytes = MaxPreviewBytes
	}
	if maxLines <= 0 {
		maxLines = MaxPreviewLines
	}
	data, err := io.ReadAll(io.LimitReader(r, int64(maxBytes)+1))
	if err != nil {
		return nil, false, false, err
	}
	if len(data) > maxBytes {
		data = data[:maxBytes]
		truncated = true
	}
	if IsBinary(data) {
		return nil, true, truncated, nil
	}
	if len(data) == 0 {
		return nil, false, truncated, nil
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimRight(text, "\x00")
	rawLines := strings.Split(text, "\n")
	// A trailing newline should not produce an extra empty line.
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" && strings.HasSuffix(text, "\n") {
		rawLines = rawLines[:len(rawLines)-1]
	}
	if len(rawLines) > maxLines {
		rawLines = rawLines[:maxLines]
		truncated = true
	}
	for _, l := range rawLines {
		l = strings.ReplaceAll(l, "\t", "    ")
		l = strings.TrimRight(l, "\r")
		lines = append(lines, l)
	}
	return lines, false, truncated, nil
}

// PreviewPath builds the preview for a path. For directories it returns
// counted entries and top items; for supported image files it decodes the
// image (first frame only); for regular files it reads a bounded text
// preview. Symlinks are resolved for the type check only.
func PreviewPath(path string, name string) Preview {
	p := Preview{Path: path, Name: name}
	info, err := os.Stat(path)
	if err != nil {
		p.Kind = PreviewError
		p.Message = err.Error()
		return p
	}
	p.Size = info.Size()
	p.ModTime = info.ModTime()
	p.Mode = info.Mode().String()
	if info.IsDir() {
		p.Kind = PreviewDir
		p.IsDir = true
		p.Dir = StatDir(path, MaxDirTop)
		if p.Dir.Err != nil {
			p.Kind = PreviewError
			p.Message = p.Dir.Err.Error()
		}
		return p
	}
	if IsImageExt(name) {
		img, err := DecodeImage(path, MaxImageBytes)
		if err == nil {
			p.Kind = PreviewImage
			p.Image = img
			return p
		}
		// Unsupported or oversized: fall back to the text path so binary
		// detection and the size cap still produce a sane message.
	}
	f, err := os.Open(path)
	if err != nil {
		p.Kind = PreviewError
		p.Message = err.Error()
		return p
	}
	defer f.Close()
	lines, binary, truncated, err := TextPreview(f, MaxPreviewBytes, MaxPreviewLines)
	if err != nil {
		p.Kind = PreviewError
		p.Message = err.Error()
		return p
	}
	p.Truncated = truncated
	if binary {
		p.Kind = PreviewBinary
		p.Message = "二进制文件 · 无法预览"
		return p
	}
	p.Kind = PreviewText
	p.Lines = lines
	p.LineCount = len(lines)
	if len(lines) == 0 {
		p.Kind = PreviewEmpty
		p.Message = "空文件"
	}
	return p
}

// PreviewEntry builds a preview for the selected list entry.
func PreviewEntry(e Entry) Preview {
	if e.IsParent {
		p := PreviewPath(e.Path, "..")
		p.IsParent = true
		p.Name = ".."
		return p
	}
	return PreviewPath(e.Path, e.Name)
}

// CountLabel renders the "N 个目录 · M 个文件" label.
func (d DirStats) CountLabel() string {
	if d.Err != nil {
		return "无法读取"
	}
	return pluralCount(d.DirCount, "个目录") + " · " + pluralCount(d.FileCount, "个文件")
}

func pluralCount(n int, unit string) string {
	return itoa(n) + " " + unit
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
