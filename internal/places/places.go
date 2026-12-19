// Package places builds the directory-jump view: dirs.conf bookmarks, recent
// directories (zoxide + built-in visit history) and Windows drives found
// under /mnt.
package places

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"wsl-hub/internal/cache"
	"wsl-hub/internal/config"
	"wsl-hub/internal/execx"
)

// Group is the section a place belongs to.
type Group int

const (
	GroupBookmark Group = iota
	GroupRecent
	GroupDrive
)

// Label returns the short badge label for the group.
func (g Group) Label() string {
	switch g {
	case GroupRecent:
		return "最近"
	case GroupDrive:
		return "盘符"
	default:
		return "书签"
	}
}

// Place is one row in the Places view.
type Place struct {
	Name  string
	Path  string
	Group Group
	Note  string // short trailing note, e.g. "2 小时前" or "WIN"
	Last  time.Time
}

// VisitsFileName is the built-in visit history file under ~/.cache/wsl-hub.
const VisitsFileName = "visits.json"

// Visit records the last and total visits to a directory.
type Visit struct {
	Count int       `json:"count"`
	Last  time.Time `json:"last"`
}

// Visits maps absolute paths to visit records.
type Visits map[string]Visit

// LoadVisits reads visits.json; missing or malformed files yield an empty map.
func LoadVisits(path string) Visits {
	var v Visits
	if err := cache.ReadJSON(path, &v); err != nil || v == nil {
		return Visits{}
	}
	return v
}

// SaveVisits writes visits.json atomically.
func SaveVisits(path string, v Visits) error {
	if v == nil {
		v = Visits{}
	}
	return cache.WriteJSON(path, v)
}

// Record notes a visit to dir at time now.
func (v Visits) Record(dir string, now time.Time) {
	if dir == "" {
		return
	}
	cur := v[dir]
	cur.Count++
	cur.Last = now
	v[dir] = cur
}

// ZoxideTimeout bounds the zoxide query.
const ZoxideTimeout = time.Second

// RecentItem is one recent directory, from zoxide or built-in visits.
type RecentItem struct {
	Path  string
	Last  time.Time
	Score float64
}

// QueryZoxide asks zoxide for its full directory list sorted by score
// (`zoxide query -l -s`). It returns nil when zoxide is unavailable or slow.
func QueryZoxide(ctx context.Context, r execx.Runner) []RecentItem {
	if r == nil {
		return nil
	}
	p, err := r.LookPath("zoxide")
	if err != nil || p == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, ZoxideTimeout)
	defer cancel()
	out, err := r.Output(cctx, p, "query", "-l", "-s")
	if err != nil {
		return nil
	}
	return ParseZoxideOut(out)
}

// ParseZoxideOut parses lines of "score path" or plain paths.
func ParseZoxideOut(out string) []RecentItem {
	var items []RecentItem
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var score float64
		path := line
		if idx := strings.IndexAny(line, " \t"); idx > 0 {
			if f, err := strconv.ParseFloat(line[:idx], 64); err == nil {
				score = f
				path = strings.TrimSpace(line[idx+1:])
			}
		}
		if path == "" {
			continue
		}
		items = append(items, RecentItem{Path: path, Score: score})
	}
	return items
}

// MergeRecent combines zoxide history with built-in visits, dropping
// duplicates and non-existent directories, newest/highest score first.
func MergeRecent(zox []RecentItem, visits Visits, limit int) []RecentItem {
	merged := map[string]RecentItem{}
	for _, z := range zox {
		z.Path = filepath.Clean(z.Path)
		merged[z.Path] = z
	}
	for path, v := range visits {
		path = filepath.Clean(path)
		item, ok := merged[path]
		if !ok {
			item = RecentItem{Path: path}
		}
		item.Last = v.Last
		if item.Score == 0 {
			item.Score = float64(v.Count)
		}
		merged[path] = item
	}
	var out []RecentItem
	for _, it := range merged {
		if it.Path == "" || it.Path == "." {
			continue
		}
		if st, err := os.Stat(it.Path); err != nil || !st.IsDir() {
			continue
		}
		out = append(out, it)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Last.Equal(out[j].Last) {
			return out[i].Last.After(out[j].Last)
		}
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Path < out[j].Path
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Drives discovers Windows drive mounts (/mnt/c, /mnt/d, ...). mntRoot is
// normally "/mnt"; tests can point it at a temp directory.
func Drives(mntRoot string) []Place {
	entries, err := os.ReadDir(mntRoot)
	if err != nil {
		return nil
	}
	var out []Place
	for _, e := range entries {
		name := e.Name()
		if len(name) != 1 {
			continue
		}
		c := name[0]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			continue
		}
		if !e.IsDir() {
			// Symlinked mounts may report as symlink; stat to confirm.
			st, err := os.Stat(filepath.Join(mntRoot, name))
			if err != nil || !st.IsDir() {
				continue
			}
		}
		letter := strings.ToUpper(name)
		out = append(out, Place{
			Name:  letter + ":",
			Path:  filepath.Join(mntRoot, name),
			Group: GroupDrive,
			Note:  "WIN",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Build assembles the Places list for the given group filter and query.
// bookmarks are dirs.conf entries; recent comes from MergeRecent; drives
// from Drives. Empty groups are omitted.
func Build(bookmarks []config.Bookmark, recent []RecentItem, drives []Place, groupFilter *Group, query string, formatAgo func(time.Time) string) []Place {
	q := strings.ToLower(strings.TrimSpace(query))
	keep := func(p Place) bool {
		if groupFilter != nil && p.Group != *groupFilter {
			return false
		}
		if q == "" {
			return true
		}
		return strings.Contains(strings.ToLower(p.Name), q) || strings.Contains(strings.ToLower(p.Path), q)
	}
	var out []Place
	for _, b := range bookmarks {
		p := Place{Name: b.Name, Path: b.Path, Group: GroupBookmark}
		if keep(p) {
			out = append(out, p)
		}
	}
	for _, r := range recent {
		p := Place{Name: filepath.Base(r.Path), Path: r.Path, Group: GroupRecent, Last: r.Last}
		if !r.Last.IsZero() && formatAgo != nil {
			p.Note = formatAgo(r.Last)
		}
		if keep(p) {
			out = append(out, p)
		}
	}
	for _, d := range drives {
		if keep(d) {
			out = append(out, d)
		}
	}
	return out
}
