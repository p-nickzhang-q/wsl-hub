package proc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTail(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "launch.log")
	var sb strings.Builder
	for i := 0; i < 20; i++ {
		sb.WriteString("line-" + string(rune('a'+i)) + "\n")
	}
	sb.WriteString("\n\n")
	os.WriteFile(log, []byte(sb.String()+"last-line"), 0o644)
	got := Tail(log, 3)
	if got != "line-s | line-t | last-line" {
		t.Errorf("Tail = %q", got)
	}
	if Tail(filepath.Join(dir, "missing.log"), 3) != "" {
		t.Error("missing log should yield empty tail")
	}
	if Tail(log, 0) == "" {
		t.Error("n<=0 should use default line count")
	}
	// Odd bytes and tabs are sanitised to one line.
	os.WriteFile(log, []byte("bad\ttab\nnext\r\n"), 0o644)
	if got := Tail(log, 5); strings.Contains(got, "\n") || strings.Contains(got, "\t") {
		t.Errorf("tail not sanitised: %q", got)
	}
}

func TestExitCodeAndDescribeExit(t *testing.T) {
	if ExitCode(nil) != 0 {
		t.Errorf("nil exit code = %d", ExitCode(nil))
	}
	if ExitCode(errors.New("boom")) != -1 {
		t.Errorf("non-exit error = %d", ExitCode(errors.New("boom")))
	}
	cmd := exec.Command("sh", "-c", "exit 7")
	err := cmd.Run()
	if got := ExitCode(err); got != 7 {
		t.Errorf("exit code = %d, want 7", got)
	}
	if got := DescribeExit("nvim", err); got != "nvim 已退出（code 7）" {
		t.Errorf("DescribeExit = %q", got)
	}
	if got := DescribeExit("nvim", nil); got != "nvim 已退出（code 0）" {
		t.Errorf("DescribeExit nil = %q", got)
	}
	if got := DescribeExit("nvim", errors.New("exec: not found")); !strings.Contains(got, "启动失败") {
		t.Errorf("DescribeExit failure = %q", got)
	}
}

func TestStartBackgroundSuccessAndFailure(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "launch.log")
	// A short-lived successful process: exit 0.
	ch, err := StartBackground([]string{"sh", "-c", "echo hello-log; exit 0"}, dir, log)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ch:
		if err != nil {
			t.Fatalf("unexpected exit error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for background process")
	}
	if tail := Tail(log, 5); tail != "hello-log" {
		t.Errorf("log tail = %q", tail)
	}
	// A failing process: non-zero exit error is reported.
	ch, err = StartBackground([]string{"sh", "-c", "echo boom >&2; exit 3"}, dir, log)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ch:
		if err == nil || ExitCode(err) != 3 {
			t.Fatalf("expected exit code 3, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out")
	}
	if tail := Tail(log, 5); tail != "boom" {
		t.Errorf("failure log tail = %q", tail)
	}
	// A missing executable fails at Start time.
	if _, err := StartBackground([]string{"definitely-not-a-real-command-xyz"}, dir, log); err == nil {
		t.Error("missing command should fail to start")
	}
	if _, err := StartBackground(nil, dir, log); err == nil {
		t.Error("empty argv should error")
	}
	// A detached sleeper keeps running after the 1.5s probe window.
	ch, err = StartBackground([]string{"sleep", "5"}, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ch:
		t.Fatalf("sleep exited early: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestCommand(t *testing.T) {
	dir := t.TempDir()
	cmd := Command(dir, "sh", "-c", "pwd")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != dir {
		t.Errorf("cmd.Dir not set: %q", string(out))
	}
}
