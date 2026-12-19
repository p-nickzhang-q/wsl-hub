// Package execx wraps external command execution behind an interface so that
// packages which shell out (win, places, apps, ui) can be unit tested with a
// fake runner.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Runner is the minimal command-execution surface used by wsl-hub.
type Runner interface {
	// Output runs name with args in the current directory and returns stdout.
	Output(ctx context.Context, name string, args ...string) (string, error)
	// RunDir runs name with args in dir and returns combined stdout+stderr.
	RunDir(ctx context.Context, dir, name string, args ...string) (string, error)
	// Input runs name with args feeding stdin and returns combined output.
	Input(ctx context.Context, stdin, name string, args ...string) (string, error)
	// LookPath resolves an executable on PATH.
	LookPath(name string) (string, error)
}

// Real is the production Runner backed by os/exec.
type Real struct{}

// Output runs the command and returns trimmed stdout. On failure the error
// includes stderr tail for diagnostics.
func (Real) Output(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return strings.TrimSpace(stdout.String()), fmt.Errorf("%s %s: %w%s", name, strings.Join(args, " "), err, stderrSuffix(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// RunDir runs the command in dir and returns combined output.
func (Real) RunDir(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("%s %s: %w%s", name, strings.Join(args, " "), err, stderrSuffix(s))
	}
	return s, nil
}

// Input pipes stdin to the command and returns combined output.
func (Real) Input(ctx context.Context, stdin, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		return s, fmt.Errorf("%s %s: %w%s", name, strings.Join(args, " "), err, stderrSuffix(s))
	}
	return s, nil
}

// LookPath resolves name against PATH.
func (Real) LookPath(name string) (string, error) { return exec.LookPath(name) }

func stderrSuffix(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return ": " + s
}

// Fake is an in-memory Runner for tests. Matching precedence:
//  1. Respond func, if non-nil.
//  2. Out[full command key] ("name arg1 arg2").
//  3. Out[name].
//  4. Paths[name] for LookPath ("": not found), otherwise zero values.
type Fake struct {
	Respond func(name string, args []string) (string, error)
	Out     map[string]string
	Errs    map[string]error
	Paths   map[string]string
	Calls   []Call
}

// Call records one invocation of the fake runner.
type Call struct {
	Name string
	Args []string
	In   string
}

func key(name string, args []string) string {
	if len(args) == 0 {
		return name
	}
	return name + " " + strings.Join(args, " ")
}

// Output implements Runner.
func (f *Fake) Output(_ context.Context, name string, args ...string) (string, error) {
	f.Calls = append(f.Calls, Call{Name: name, Args: append([]string(nil), args...)})
	if f.Respond != nil {
		return f.Respond(name, args)
	}
	return f.lookup(name, args)
}

// RunDir implements Runner.
func (f *Fake) RunDir(_ context.Context, _, name string, args ...string) (string, error) {
	return f.Output(context.Background(), name, args...)
}

// Input implements Runner.
func (f *Fake) Input(_ context.Context, stdin, name string, args ...string) (string, error) {
	f.Calls = append(f.Calls, Call{Name: name, Args: append([]string(nil), args...), In: stdin})
	if f.Respond != nil {
		return f.Respond(name, args)
	}
	return f.lookup(name, args)
}

// LookPath implements Runner.
func (f *Fake) LookPath(name string) (string, error) {
	if p, ok := f.Paths[name]; ok {
		if p == "" {
			return "", exec.ErrNotFound
		}
		return p, nil
	}
	return "", exec.ErrNotFound
}

func (f *Fake) lookup(name string, args []string) (string, error) {
	k := key(name, args)
	if err, ok := f.Errs[k]; ok {
		return f.Out[k], err
	}
	if err, ok := f.Errs[name]; ok {
		return f.Out[k], err
	}
	if out, ok := f.Out[k]; ok {
		return out, nil
	}
	if out, ok := f.Out[name]; ok {
		return out, nil
	}
	return "", errors.New("execx: fake has no response for " + k)
}
