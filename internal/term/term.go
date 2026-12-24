// Package term runs interactive programs in a pseudo-terminal, on Windows as
// well as on Unix.
package term

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/aymanbagabas/go-pty"

	"github.com/bjhara/sandbox-studio/internal/run"
)

// Session is one running program and its terminal.
type Session struct {
	pty    pty.Pty
	cmd    *pty.Cmd
	done   chan struct{}
	code   int
	closed sync.Once
}

// Start runs a program in a new terminal of the given size.
func Start(cols, rows int, name string, args ...string) (*Session, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, &run.NotInstalledError{Program: name}
	}
	p, err := pty.New()
	if err != nil {
		return nil, err
	}
	if err := p.Resize(cols, rows); err != nil {
		_ = p.Close()
		return nil, err
	}
	cmd := p.Command(path, args...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	if err := cmd.Start(); err != nil {
		_ = p.Close()
		return nil, err
	}
	s := &Session{pty: p, cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		if cmd.ProcessState != nil {
			s.code = cmd.ProcessState.ExitCode()
		}
		close(s.done)
		// Give the reader a moment to collect the last output.
		time.Sleep(200 * time.Millisecond)
		s.closePTY()
	}()
	return s, nil
}

func (s *Session) closePTY() { s.closed.Do(func() { _ = s.pty.Close() }) }

// Read returns terminal output. It ends with io.EOF when the program is gone.
func (s *Session) Read(p []byte) (int, error) {
	n, err := s.pty.Read(p)
	if err != nil && n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

// Write sends key presses.
func (s *Session) Write(p []byte) (int, error) { return s.pty.Write(p) }

// Resize changes the terminal size.
func (s *Session) Resize(cols, rows int) error {
	if cols < 2 || rows < 2 || cols > 1000 || rows > 1000 {
		return errors.New("unreasonable terminal size")
	}
	return s.pty.Resize(cols, rows)
}

// Done is closed when the program has ended.
func (s *Session) Done() <-chan struct{} { return s.done }

// Code is the exit code, valid after Done.
func (s *Session) Code() int { return s.code }

// Close asks the program to leave with the given keys, then ends it. For an
// attached sandbox those are the detach keys, which keep Claude running.
func (s *Session) Close(keys []byte) {
	for _, k := range keys {
		_, _ = s.pty.Write([]byte{k})
		time.Sleep(50 * time.Millisecond)
	}
	if len(keys) > 0 {
		select {
		case <-s.done:
			return
		case <-time.After(3 * time.Second):
		}
	}
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	s.closePTY()
}

// Until runs a program in a hidden terminal until ready reports true, then
// leaves it with the detach keys.
func Until(ctx context.Context, ready func(context.Context) bool, keys []byte, name string, args ...string) error {
	s, err := Start(120, 40, name, args...)
	if err != nil {
		return err
	}
	go func() { _, _ = io.Copy(io.Discard, s) }()
	defer s.Close(keys)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.Done():
			if s.Code() != 0 {
				return errors.New("the session ended before it was ready")
			}
			return nil
		case <-tick.C:
			if ready(ctx) {
				return nil
			}
		}
	}
}
