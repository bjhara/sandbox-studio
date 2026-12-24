// Package logs writes what the app does to a file, so that problems on
// someone's computer can be traced afterwards.
//
// The log must never hold tokens, keys, tasks or the values of environment
// variables. Programs running in a sandbox can print anything, so their output
// is not logged either.
package logs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bjhara/sandbox-studio/internal/run"
)

const (
	name = "sandbox-studio.log"
	// limit is when the file is moved aside. One older file is kept.
	limit = 2 << 20
)

// Discard is for tests and code without a log.
var Discard = slog.New(slog.DiscardHandler)

// Path is where the log of a data folder is.
func Path(dir string) string { return filepath.Join(dir, name) }

// Open starts logging to a file in dir.
func Open(dir string) (*slog.Logger, io.Closer, error) {
	f := &file{path: Path(dir), limit: limit}
	if err := f.open(); err != nil {
		return nil, nil, err
	}
	return slog.New(slog.NewTextHandler(f, nil)), f, nil
}

type file struct {
	path  string
	limit int64

	mu   sync.Mutex
	f    *os.File
	size int64
}

func (w *file) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.f, w.size = f, info.Size()
	return nil
}

func (w *file) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.limit {
		// Windows cannot rename an open file.
		_ = w.f.Close()
		w.f = nil
		_ = os.Rename(w.path, w.path+".old")
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *file) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// Runner logs every program that Next runs.
type Runner struct {
	Next run.Runner
	Log  *slog.Logger
}

// Run implements run.Runner.
func (r Runner) Run(ctx context.Context, c run.Cmd) (run.Result, error) {
	start := time.Now()
	res, err := r.Next.Run(ctx, c)
	args := slices.DeleteFunc(slices.Clone(c.Args), func(a string) bool { return a == "--cloud" })
	attrs := []any{"command", c.Name + " " + strings.Join(args, " "), "took", time.Since(start).Round(time.Millisecond)}
	switch {
	case ctx.Err() != nil:
		r.Log.Info("cancelled", attrs...)
	case err != nil:
		r.Log.Error("could not run", append(attrs, "error", err)...)
	case res.Code != 0:
		attrs = append(attrs, "exit", res.Code)
		if len(args) > 0 && args[0] != "exec" {
			attrs = append(attrs, "stderr", tail(res.Stderr, 1000))
		}
		r.Log.Warn("failed", attrs...)
	case len(args) > 0 && args[0] == "ls":
		// The page asks for the list all the time.
	default:
		r.Log.Info("ran", attrs...)
	}
	return res, err
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = "…" + strings.ToValidUTF8(s[len(s)-n:], "")
	}
	return s
}
