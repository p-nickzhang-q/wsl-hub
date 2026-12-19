// Package proc starts detached background processes and inspects the launch
// log. Launching is kept behind a function type so the UI can be tested.
package proc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// LogTailLines is how many lines of launch.log are attached to a failure.
const LogTailLines = 6

// StartBackground launches argv detached in a new session, with its working
// directory set to dir (empty = inherit) and stdout/stderr redirected to
// logFile (empty = /dev/null). The returned channel receives nil when the
// process exits successfully, or the exit error. Callers that only care
// about immediate failures should select on it with a timeout.
func StartBackground(argv []string, dir, logFile string) (<-chan error, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, errors.New("proc: empty command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil
	if logFile != "" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0o755); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, err
		}
		cmd.Stdout = f
		cmd.Stderr = f
		// The child keeps its own dup of the descriptor after Start; if Start
		// fails we must still close ours.
		defer func() {
			if cmd.Process == nil {
				_ = f.Close()
			}
		}()
	} else {
		devnull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
		if err == nil {
			cmd.Stdin = devnull
			cmd.Stdout = devnull
			cmd.Stderr = devnull
			defer func() {
				if cmd.Process == nil {
					_ = devnull.Close()
				}
			}()
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动失败: %w", err)
	}
	// Release the parent's copy of the file descriptors for the child.
	if f, ok := cmd.Stdout.(*os.File); ok && f != nil && f.Name() != os.DevNull {
		_ = f.Close()
	}
	if f, ok := cmd.Stdin.(*os.File); ok && f != nil && f.Name() == os.DevNull {
		_ = f.Close()
	}
	ch := make(chan error, 1)
	go func() {
		ch <- cmd.Wait()
		close(ch)
	}()
	return ch, nil
}

// Tail returns the last n non-empty lines of the launch log, sanitised for
// single-line display. Missing files yield "".
func Tail(logFile string, n int) string {
	if n <= 0 {
		n = LogTailLines
	}
	data, err := os.ReadFile(logFile)
	if err != nil {
		return ""
	}
	const maxRead = 32 * 1024
	if len(data) > maxRead {
		data = data[len(data)-maxRead:]
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var out []string
	for _, l := range lines {
		l = strings.TrimSpace(strings.ReplaceAll(l, "\t", " "))
		if l == "" {
			continue
		}
		if len(l) > 160 {
			l = l[:160]
		}
		out = append(out, l)
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return strings.Join(out, " | ")
}

// Command builds an attached exec.Cmd for tea.ExecProcess.
func Command(dir string, argv ...string) *exec.Cmd {
	if len(argv) == 0 {
		return exec.Command("")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	if dir != "" {
		cmd.Dir = dir
	}
	return cmd
}

// ExitCode extracts a process exit code from an error returned by
// exec.Cmd.Run/Wait. nil yields 0, a non-ExitError yields -1.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if code := ee.ExitCode(); code >= 0 {
			return code
		}
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
	}
	return -1
}

// DescribeExit renders the tail of a CLI run for the toast.
func DescribeExit(name string, err error) string {
	code := ExitCode(err)
	if code < 0 {
		return fmt.Sprintf("%s 启动失败：%s", name, firstLine(err.Error()))
	}
	return fmt.Sprintf("%s 已退出（code %d）", name, code)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
