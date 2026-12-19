package files

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestListSortsDirsFirstAndHidesDotfiles(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"beta", "Alpha", ".hiddenDir"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(dir, "zeta.txt"), []byte("zzz"), 0o644)
	os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("aaa"), 0o644)
	os.WriteFile(filepath.Join(dir, ".secret"), []byte("x"), 0o600)

	got, err := List(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Name)
	}
	want := []string{"..", "Alpha", "beta", "alpha.txt", "zeta.txt"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	if !got[0].IsParent || got[0].Path != filepath.Dir(dir) {
		t.Errorf("parent row = %+v", got[0])
	}
	if !got[1].IsDir || got[1].DisplayName() != "Alpha/" {
		t.Errorf("dir row = %+v", got[1])
	}
	fileRow := got[3]
	if fileRow.IsDir || !fileRow.HasInfo || fileRow.Size != 3 {
		t.Errorf("file row = %+v", fileRow)
	}
	if fileRow.Mode == "" || fileRow.ModTime.IsZero() {
		t.Errorf("file metadata missing: %+v", fileRow)
	}

	all, err := List(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	var hidden []string
	for _, e := range all {
		if e.Hidden {
			hidden = append(hidden, e.Name)
		}
	}
	if len(hidden) != 2 {
		t.Fatalf("hidden entries = %v", hidden)
	}
}

func TestListRootHasNoParent(t *testing.T) {
	// Use "/" only for the root check; reading it is cheap.
	entries, err := List("/", false)
	if err != nil {
		t.Skipf("cannot read /: %v", err)
	}
	for _, e := range entries {
		if e.IsParent {
			t.Fatalf("root listing must not include a parent row")
		}
	}
}

func TestListMissingDirErrors(t *testing.T) {
	if _, err := List(filepath.Join(t.TempDir(), "nope"), false); err == nil {
		t.Fatal("expected error for missing directory")
	}
}

func TestFilter(t *testing.T) {
	entries := []Entry{
		{Name: "..", IsDir: true, IsParent: true},
		{Name: "main.go"},
		{Name: "README.md"},
		{Name: "Makefile"},
	}
	got := Filter(entries, "MA")
	if len(got) != 3 || got[0].Name != ".." || got[1].Name != "main.go" || got[2].Name != "Makefile" {
		t.Errorf("filtered = %+v", got)
	}
	if out := Filter(entries, "  "); len(out) != len(entries) {
		t.Errorf("blank query should keep everything")
	}
	if out := Filter(entries, "zzz"); len(out) != 1 || !out[0].IsParent {
		t.Errorf("parent row must survive filtering: %+v", out)
	}
}

func TestIsBinary(t *testing.T) {
	if IsBinary([]byte("hello world\n")) {
		t.Error("text flagged as binary")
	}
	if !IsBinary([]byte{'P', 'K', 0x03, 0x04, 0, 0}) {
		t.Error("NUL byte not detected as binary")
	}
	// NUL after the first 8KB is ignored.
	data := make([]byte, 9000)
	for i := range data {
		data[i] = 'a'
	}
	data[8500] = 0
	if IsBinary(data) {
		t.Error("NUL beyond 8KB should not count")
	}
}

func TestTextPreviewCapsAndTruncation(t *testing.T) {
	// Line cap
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString("line\n")
	}
	lines, binary, truncated, err := TextPreview(strings.NewReader(sb.String()), MaxPreviewBytes, MaxPreviewLines)
	if err != nil || binary || !truncated {
		t.Fatalf("lines=%d binary=%v truncated=%v err=%v", len(lines), binary, truncated, err)
	}
	if len(lines) != MaxPreviewLines {
		t.Errorf("lines = %d, want %d", len(lines), MaxPreviewLines)
	}
	if lines[0] != "line" {
		t.Errorf("first line = %q", lines[0])
	}
	// Byte cap
	big := strings.Repeat("abcdefghij", 100) // 1000 bytes
	lines, binary, truncated, err = TextPreview(strings.NewReader(big), 100, 10)
	if err != nil || binary || !truncated {
		t.Fatalf("byte cap: lines=%d binary=%v truncated=%v err=%v", len(lines), binary, truncated, err)
	}
	if len(lines) != 1 || len(lines[0]) != 100 {
		t.Errorf("byte-capped line = %d chars", len(lines[0]))
	}
	// Binary detection
	_, binary, _, err = TextPreview(strings.NewReader("abc\x00def"), 0, 0)
	if err != nil || !binary {
		t.Fatalf("binary = %v err = %v", binary, err)
	}
	// CRLF + tabs are normalised; trailing newline does not add an empty line
	lines, binary, truncated, _ = TextPreview(strings.NewReader("a\tb\r\nc\r\n"), 0, 0)
	if binary || truncated || !reflect.DeepEqual(lines, []string{"a    b", "c"}) {
		t.Errorf("normalised lines = %#v binary=%v truncated=%v", lines, binary, truncated)
	}
	// Exact fit is not truncated
	lines, _, truncated, _ = TextPreview(strings.NewReader("one\ntwo\n"), 100, 2)
	if truncated || len(lines) != 2 {
		t.Errorf("exact fit: lines=%v truncated=%v", lines, truncated)
	}
}

func TestPreviewPath(t *testing.T) {
	dir := t.TempDir()
	textPath := filepath.Join(dir, "hello.txt")
	os.WriteFile(textPath, []byte("package main\n\nfunc main() {}\n"), 0o640)
	p := PreviewPath(textPath, "hello.txt")
	if p.Kind != PreviewText || len(p.Lines) != 3 || p.Lines[0] != "package main" || p.Truncated {
		t.Errorf("text preview = %+v", p)
	}
	if p.Size == 0 || p.Mode == "" || p.ModTime.IsZero() || p.LineCount != 3 {
		t.Errorf("text metadata = %+v", p)
	}

	binPath := filepath.Join(dir, "blob.bin")
	os.WriteFile(binPath, []byte{0x7f, 'E', 'L', 'F', 0, 1, 2, 3}, 0o644)
	p = PreviewPath(binPath, "blob.bin")
	if p.Kind != PreviewBinary || p.Message == "" {
		t.Errorf("binary preview = %+v", p)
	}

	emptyPath := filepath.Join(dir, "empty.txt")
	os.WriteFile(emptyPath, nil, 0o644)
	if p = PreviewPath(emptyPath, "empty.txt"); p.Kind != PreviewEmpty {
		t.Errorf("empty preview = %+v", p)
	}

	sub := filepath.Join(dir, "sub")
	os.MkdirAll(filepath.Join(sub, "nested"), 0o755)
	os.WriteFile(filepath.Join(sub, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(sub, ".hidden"), []byte("h"), 0o644)
	p = PreviewPath(sub, "sub")
	if p.Kind != PreviewDir || !p.IsDir || p.Dir.DirCount != 1 || p.Dir.FileCount != 2 {
		t.Errorf("dir preview = %+v", p)
	}
	if len(p.Dir.Top) != 2 || p.Dir.Top[0].Name != "nested" || p.Dir.Top[1].Name != "a.txt" {
		t.Errorf("dir top = %+v", p.Dir.Top)
	}
	if p.Dir.Top[1].Size != 1 || !p.Dir.Top[1].HasInfo {
		t.Errorf("dir top file info = %+v", p.Dir.Top[1])
	}
	if p.Dir.CountLabel() != "1 个目录 · 2 个文件" {
		t.Errorf("count label = %q", p.Dir.CountLabel())
	}

	missing := PreviewPath(filepath.Join(dir, "missing"), "missing")
	if missing.Kind != PreviewError || missing.Message == "" {
		t.Errorf("missing preview = %+v", missing)
	}
}

func TestPreviewManyLinesTruncated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "many.txt")
	var sb strings.Builder
	for i := 0; i < 60; i++ {
		sb.WriteString("line\n")
	}
	os.WriteFile(path, []byte(sb.String()), 0o644)
	p := PreviewPath(path, "many.txt")
	if p.Kind != PreviewText || !p.Truncated || len(p.Lines) != MaxPreviewLines {
		t.Errorf("many preview: kind=%v truncated=%v lines=%d", p.Kind, p.Truncated, len(p.Lines))
	}
}

func TestStatDirTopCap(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 20; i++ {
		os.WriteFile(filepath.Join(dir, "f"+string(rune('a'+i))+".txt"), []byte("x"), 0o644)
	}
	st := StatDir(dir, 5)
	if st.FileCount != 20 || len(st.Top) != 5 {
		t.Errorf("StatDir = %+v", st)
	}
	if st.Err != nil {
		t.Errorf("unexpected err: %v", st.Err)
	}
	missing := StatDir(filepath.Join(dir, "nope"), 5)
	if missing.Err == nil {
		t.Error("expected error for missing dir")
	}
	_ = time.Now
}
