package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestExpandAndShortenHome(t *testing.T) {
	home := "/home/nick"
	cases := map[string]string{
		"~":                  "/home/nick",
		"~/projects":         "/home/nick/projects",
		"$HOME/Downloads":    "/home/nick/Downloads",
		"${HOME}/Documents":  "/home/nick/Documents",
		"/mnt/d/Android/App": "/mnt/d/Android/App",
		"/mnt/d/Android/../": "/mnt/d",
	}
	for in, want := range cases {
		if got := ExpandPath(in, home); got != want {
			t.Errorf("ExpandPath(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ShortenHome("/home/nick/develop/x", home); got != "~/develop/x" {
		t.Errorf("ShortenHome = %q", got)
	}
	if got := ShortenHome("/home/nick", home); got != "~" {
		t.Errorf("ShortenHome home = %q", got)
	}
	if got := ShortenHome("/mnt/c/foo", home); got != "/mnt/c/foo" {
		t.Errorf("ShortenHome other = %q", got)
	}
}

func TestRuntimeConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if cfg := LoadRuntimeConfig(path); !cfg.MouseEnabled() {
		t.Fatal("missing config should default to mouse enabled")
	}
	if err := os.WriteFile(path, []byte(`{"mouse":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := LoadRuntimeConfig(path); cfg.MouseEnabled() {
		t.Fatal("mouse:false should disable mouse")
	}
	if err := os.WriteFile(path, []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg := LoadRuntimeConfig(path); !cfg.MouseEnabled() {
		t.Fatal("malformed config should fall back to defaults")
	}
}

func TestParseRunConfAndMatch(t *testing.T) {
	text := `# Run-Selector 程序参数配置
# 格式: 程序名=额外参数

godot=--editor --display-driver wayland
Visual Studio Code=--new-window
code=--wait
broken line
=missing-key
`
	rules := ParseRunConf(text)
	if len(rules) != 3 {
		t.Fatalf("rules = %d, want 3: %+v", len(rules), rules)
	}
	args, raw, ok := MatchExtra(rules, "Code", "code")
	if !ok || raw != "--wait" || !reflect.DeepEqual(args, []string{"--wait"}) {
		t.Errorf("MatchExtra code = %v %q %v", args, raw, ok)
	}
	args, raw, ok = MatchExtra(rules, "Visual Studio Code")
	if !ok || raw != "--new-window" || !reflect.DeepEqual(args, []string{"--new-window"}) {
		t.Errorf("MatchExtra display name = %v %q %v", args, raw, ok)
	}
	if _, _, ok := MatchExtra(rules, "firefox"); ok {
		t.Error("unexpected match for firefox")
	}
	if _, _, ok := MatchExtra(rules, ""); ok {
		t.Error("empty name must not match")
	}
	if !HasRule(rules, "GODOT") || HasRule(rules, "firefox") {
		t.Error("HasRule mismatch")
	}
}

func TestUpsertRunConf(t *testing.T) {
	text := "# header\ngodot=--editor\nfirefox=--private\n"
	got := UpsertRunConf(text, "Godot", "--editor --verbose")
	want := "# header\ngodot=--editor --verbose\nfirefox=--private\n"
	if got != want {
		t.Errorf("replace:\n%q\nwant\n%q", got, want)
	}
	got = UpsertRunConf(text, "code", "")
	want = "# header\ngodot=--editor\nfirefox=--private\ncode=\n"
	if got != want {
		t.Errorf("append:\n%q\nwant\n%q", got, want)
	}
	// Appending to a file without a trailing newline still yields a new line.
	got = UpsertRunConf("godot=--editor", "code", "--wait")
	want = "godot=--editor\ncode=--wait\n"
	if got != want {
		t.Errorf("append no newline:\n%q\nwant\n%q", got, want)
	}
}

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`code --unity-launch --new-window`, []string{"code", "--unity-launch", "--new-window"}},
		{`"/usr/bin/my app" --flag='a b'`, []string{"/usr/bin/my app", "--flag=a b"}},
		{`sh -c "echo \"hi\""`, []string{"sh", "-c", `echo "hi"`}},
		{`  spaced   out  `, []string{"spaced", "out"}},
		{``, nil},
		{`a\ b`, []string{"a b"}},
		{`'single quoted'`, []string{"single quoted"}},
	}
	for _, c := range cases {
		got := SplitArgs(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitArgs(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestParseDirsConf(t *testing.T) {
	home := "/home/nick"
	text := `# 常用目录配置文件
# 格式: 名称|路径

项目|~/projects
下载|/mnt/c/Users/nick/Downloads
名称带空格 | ~/My Documents 
裸路径
|/absolute/no/name
|   
`
	got := ParseDirsConf(text, home)
	if len(got) != 5 {
		t.Fatalf("bookmarks = %d: %+v", len(got), got)
	}
	want := []Bookmark{
		{Name: "项目", Path: "/home/nick/projects"},
		{Name: "下载", Path: "/mnt/c/Users/nick/Downloads"},
		{Name: "名称带空格", Path: "/home/nick/My Documents"},
		{Name: "裸路径", Path: "裸路径"},
		{Name: "name", Path: "/absolute/no/name"},
	}
	for i, w := range want {
		if got[i].Name != w.Name || got[i].Path != w.Path {
			t.Errorf("bookmark[%d] = %+v, want %+v", i, got[i], w)
		}
	}
}

func TestAppendAndRemoveBookmarkFile(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config", "dir-selector", "dirs.conf")
	if err := os.MkdirAll(filepath.Dir(conf), 0o755); err != nil {
		t.Fatal(err)
	}
	initial := "# dirs\n项目|~/projects\n"
	if err := os.WriteFile(conf, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "develop", "kura")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	added, err := AppendBookmarkFile(conf, home, "", dir)
	if err != nil || !added {
		t.Fatalf("append: added=%v err=%v", added, err)
	}
	// Duplicate path is skipped.
	added, err = AppendBookmarkFile(conf, home, "other-name", dir)
	if err != nil || added {
		t.Fatalf("duplicate append: added=%v err=%v", added, err)
	}
	bs, err := ReadDirsConf(conf, home)
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) != 2 || bs[1].Name != "kura" || bs[1].Path != dir {
		t.Fatalf("bookmarks = %+v", bs)
	}
	data, _ := os.ReadFile(conf)
	if !contains(string(data), "# dirs") || !contains(string(data), "kura|"+dir) {
		t.Errorf("file content = %q", string(data))
	}

	removed, err := RemoveBookmarkFile(conf, home, Bookmark{Name: "kura", Path: dir})
	if err != nil || !removed {
		t.Fatalf("remove: removed=%v err=%v", removed, err)
	}
	bs, _ = ReadDirsConf(conf, home)
	if len(bs) != 1 || bs[0].Name != "项目" {
		t.Fatalf("after remove = %+v", bs)
	}
	data, _ = os.ReadFile(conf)
	if !contains(string(data), "# dirs") {
		t.Errorf("comment lost: %q", string(data))
	}
	// Removing a missing bookmark is a no-op.
	removed, err = RemoveBookmarkFile(conf, home, Bookmark{Name: "ghost", Path: "/nope"})
	if err != nil || removed {
		t.Fatalf("remove missing: removed=%v err=%v", removed, err)
	}
	// Missing file reads as empty and remove is a no-op.
	missing := filepath.Join(home, "missing.conf")
	bs, err = ReadDirsConf(missing, home)
	if err != nil || len(bs) != 0 {
		t.Fatalf("missing conf: %+v %v", bs, err)
	}
	if removed, err := RemoveBookmarkFile(missing, home, Bookmark{Path: "/x"}); err != nil || removed {
		t.Fatalf("remove missing file: %v %v", removed, err)
	}
}

func TestBookmarkName(t *testing.T) {
	if got := BookmarkName("/mnt/d/Android/Projects/app/"); got != "app" {
		t.Errorf("BookmarkName = %q", got)
	}
	if got := BookmarkName("/"); got != "/" {
		t.Errorf("BookmarkName root = %q", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
