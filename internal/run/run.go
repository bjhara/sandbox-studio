// Package run starts external programs. It is the single place where the app
// touches the operating system's process API, so tests can swap in a fake.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Cmd describes one invocation of an external program.
type Cmd struct {
	Name  string
	Args  []string
	Stdin string
	// Env is added to the environment, as NAME=value. It is never logged.
	Env []string
	// OnLine, when set, receives each line of combined output as it arrives.
	OnLine func(string)
	// Quiet keeps routine work that succeeds out of the log.
	Quiet bool
}

// Result is what a finished program produced.
type Result struct {
	Stdout string
	Stderr string
	Code   int
}

// Runner runs external programs.
type Runner interface {
	Run(ctx context.Context, c Cmd) (Result, error)
}

// OS runs programs for real.
type OS struct{}

// Run executes c. A non-zero exit is reported through Result.Code, not as an
// error; an error means the program could not be run at all.
func (OS) Run(ctx context.Context, c Cmd) (Result, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	hide(cmd)
	cmd.WaitDelay = 3 * time.Second
	if len(c.Env) > 0 {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	if c.Stdin != "" {
		cmd.Stdin = strings.NewReader(c.Stdin)
	}
	var stdout, stderr bytes.Buffer
	outLines, errLines := &lineWriter{fn: c.OnLine}, &lineWriter{fn: c.OnLine}
	cmd.Stdout = io.MultiWriter(&stdout, outLines)
	cmd.Stderr = io.MultiWriter(&stderr, errLines)

	err := cmd.Run()
	outLines.flush()
	errLines.flush()

	res := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		res.Code = exit.ExitCode()
		return res, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return res, &NotInstalledError{Program: c.Name}
	}
	if err != nil {
		return res, fmt.Errorf("could not run %s: %w", c.Name, err)
	}
	return res, nil
}

// NotInstalledError means the program is missing from PATH.
type NotInstalledError struct{ Program string }

func (e *NotInstalledError) Error() string {
	return e.Program + " is not installed, or not on your PATH"
}

// lineWriter splits a byte stream into lines. Carriage returns count as line
// ends so progress bars do not pile up into one endless line.
type lineWriter struct {
	fn  func(string)
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	if w.fn == nil {
		return len(p), nil
	}
	for _, b := range p {
		if b == '\n' || b == '\r' {
			w.flush()
			continue
		}
		w.buf = append(w.buf, b)
	}
	return len(p), nil
}

func (w *lineWriter) flush() {
	if w.fn != nil && len(bytes.TrimSpace(w.buf)) > 0 {
		w.fn(string(w.buf))
	}
	w.buf = w.buf[:0]
}
