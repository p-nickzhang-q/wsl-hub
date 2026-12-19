package places

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"wsl-hub/internal/config"
	"wsl-hub/internal/execx"
)

func TestParseZoxideOut(t *testing.T) {
	out := "120.5 /home/nick/develop/kura\n" +
		"42 /mnt/d/Android/App\n" +
		"/home/nick/plain\n" +
		"\n" +
		"not-a-number something\n"
	items := ParseZoxideOut(out)
	if len(items) != 4 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Score != 120.5 || items[0].Path != "/home/nick/develop/kura" {
		t.Errorf("item0 = %+v", items[0])
	}
	if items[1].Score != 42 || items[1].Path != "/mnt/d/Android/App" {
		t.Errorf("item1 = %+v", items[1])
	}
	if items[2].Score != 0 || items[2].Path != "/home/nick/plain" {
		t.Errorf("item2 = %+v", items[2])
	}
	if items[3].Path != "not-a-number something" {
		t.Errorf("item3 = %+v", items[3])
	}
}

func TestQueryZoxide(t *testing.T) {
	fake := &execx.Fake{
		Paths: map[string]string{"zoxide": "/usr/bin/zoxide"},
		Out:   map[string]string{"/usr/bin/zoxide query -l -s": "10 /tmp/a\n5 /tmp/b\n"},
	}
	items := QueryZoxide(context.Background(), fake)
	if len(items) != 2 || items[0].Path != "/tmp/a" {
		t.Fatalf("items = %+v", items)
	}
	if len(fake.Calls) != 1 || !reflect.DeepEqual(fake.Calls[0].Args, []string{"query", "-l", "-s"}) {
		t.Errorf("calls = %+v", fake.Calls)
	}
	if got := QueryZoxide(context.Background(), &execx.Fake{Paths: map[string]string{"zoxide": ""}}); got != nil {
		t.Errorf("missing zoxide should return nil, got %+v", got)
	}
	// Failing zoxide degrades to nil.
	failing := &execx.Fake{Paths: map[string]string{"zoxide": "/usr/bin/zoxide"}, Errs: map[string]error{"/usr/bin/zoxide query -l -s": os.ErrPermission}}
	if got := QueryZoxide(context.Background(), failing); got != nil {
		t.Errorf("failing zoxide should return nil, got %+v", got)
	}
}

func TestMergeRecent(t *testing.T) {
	base := t.TempDir()
	a := filepath.Join(base, "a")
	b := filepath.Join(base, "b")
	c := filepath.Join(base, "c")
	for _, d := range []string{a, b, c} {
		os.MkdirAll(d, 0o755)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	zox := []RecentItem{
		{Path: a, Score: 100},
		{Path: b, Score: 10},
		{Path: filepath.Join(base, "gone"), Score: 50},
	}
	visits := Visits{
		a: {Count: 3, Last: now.Add(-time.Hour)},
		c: {Count: 1, Last: now.Add(-time.Minute)},
		b: {Count: 2, Last: now.Add(-24 * time.Hour)},
	}
	got := MergeRecent(zox, visits, 10)
	if len(got) != 3 {
		t.Fatalf("merged = %+v", got)
	}
	// c is newest by visit time, then a, then b.
	if got[0].Path != c || got[1].Path != a || got[2].Path != b {
		t.Errorf("order = %+v", got)
	}
	if got[1].Score != 100 || !got[1].Last.Equal(now.Add(-time.Hour)) {
		t.Errorf("merged a = %+v", got[1])
	}
	// Limit is applied after sorting.
	if limited := MergeRecent(zox, visits, 1); len(limited) != 1 || limited[0].Path != c {
		t.Errorf("limited = %+v", limited)
	}
}

func TestDrives(t *testing.T) {
	mnt := t.TempDir()
	for _, d := range []string{"c", "d", "wsl"} {
		os.MkdirAll(filepath.Join(mnt, d), 0o755)
	}
	os.WriteFile(filepath.Join(mnt, "e"), []byte("not a dir"), 0o644)
	os.MkdirAll(filepath.Join(mnt, "1"), 0o755)
	got := Drives(mnt)
	if len(got) != 2 {
		t.Fatalf("drives = %+v", got)
	}
	if got[0].Name != "C:" || got[0].Path != filepath.Join(mnt, "c") || got[0].Group != GroupDrive || got[0].Note != "WIN" {
		t.Errorf("drive0 = %+v", got[0])
	}
	if got[1].Name != "D:" {
		t.Errorf("drive1 = %+v", got[1])
	}
	if Drives(filepath.Join(mnt, "does-not-exist")) != nil {
		t.Error("missing /mnt should return nil")
	}
}

func TestBuildFiltersAndQuery(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	ago := func(tm time.Time) string {
		if tm.IsZero() {
			return ""
		}
		return "2 小时前"
	}
	bookmarks := []config.Bookmark{
		{Name: "项目", Path: "/home/nick/projects"},
		{Name: "电摩App", Path: "/mnt/d/Android/App"},
	}
	recent := []RecentItem{{Path: "/home/nick/develop/kura", Last: now.Add(-2 * time.Hour), Score: 5}}
	drives := []Place{{Name: "C:", Path: "/mnt/c", Group: GroupDrive, Note: "WIN"}}

	all := Build(bookmarks, recent, drives, nil, "", ago)
	if len(all) != 4 {
		t.Fatalf("all = %+v", all)
	}
	if all[0].Group != GroupBookmark || all[2].Group != GroupRecent || all[3].Group != GroupDrive {
		t.Errorf("group order = %+v", all)
	}
	if all[2].Note != "2 小时前" || all[2].Name != "kura" {
		t.Errorf("recent row = %+v", all[2])
	}
	g := GroupBookmark
	only := Build(bookmarks, recent, drives, &g, "", ago)
	if len(only) != 2 || only[0].Group != GroupBookmark {
		t.Errorf("bookmark filter = %+v", only)
	}
	// Query matches name and path, case-insensitively.
	q := Build(bookmarks, recent, drives, nil, "android", ago)
	if len(q) != 1 || q[0].Name != "电摩App" {
		t.Errorf("query by path = %+v", q)
	}
	q = Build(bookmarks, recent, drives, nil, "KURA", ago)
	if len(q) != 1 || q[0].Path != "/home/nick/develop/kura" {
		t.Errorf("query by name = %+v", q)
	}
	if out := Build(bookmarks, recent, drives, nil, "zzz", ago); len(out) != 0 {
		t.Errorf("no match should be empty: %+v", out)
	}
}

func TestVisitsPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "visits.json")
	v := LoadVisits(path)
	if len(v) != 0 {
		t.Fatalf("empty load = %+v", v)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	v.Record("/tmp/a", now)
	v.Record("/tmp/a", now.Add(time.Minute))
	v.Record("", now)
	if err := SaveVisits(path, v); err != nil {
		t.Fatal(err)
	}
	got := LoadVisits(path)
	if got["/tmp/a"].Count != 2 || !got["/tmp/a"].Last.Equal(now.Add(time.Minute)) {
		t.Errorf("persisted visits = %+v", got)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := LoadVisits(path); len(got) != 0 {
		t.Errorf("malformed visits should load empty: %+v", got)
	}
}

func TestGroupLabel(t *testing.T) {
	if GroupBookmark.Label() != "书签" || GroupRecent.Label() != "最近" || GroupDrive.Label() != "盘符" {
		t.Error("unexpected group labels")
	}
}
