package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/coder/websocket"

	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/term"
)

// command decides what a terminal runs. Only these programs can be started
// from the page, and the only free input is a checked sandbox ID.
func (s *Server) command(kind, id string) (name string, args []string, keys []byte, err error) {
	cloud := func(a ...string) { name, args = s.Sbx.Command(a...) }
	switch kind {
	case "claude", "shell":
		if !boxID.MatchString(id) {
			return "", nil, nil, bad("That is not a sandbox ID.")
		}
		if kind == "shell" {
			cloud("exec", "-it", id, "bash", "-l")
			return name, args, nil, nil
		}
		detach := spec.Default().DetachKeys
		known, err := s.Store.Memories()
		if err != nil {
			return "", nil, nil, err
		}
		if m, ok := known[id]; ok && spec.CheckDetachKeys(m.DetachKeys) == nil {
			detach = m.DetachKeys
		}
		cloud("attach", "--detach-keys", detach, id)
		return name, args, spec.DetachBytes(detach), nil
	case "docker-login":
		cloud()
		return name, []string{"login"}, nil, nil
	case "claude-login":
		cloud("secret", "set", "anthropic", "--oauth")
	case "ssh-setup":
		cloud("setup", "ssh")
	case "github-login":
		name, args = s.gh(), []string{"auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web"}
	case "signing-scope":
		name, args = s.gh(), []string{"auth", "refresh", "--hostname", "github.com", "--scopes", "admin:ssh_signing_key"}
	default:
		return "", nil, nil, bad("Unknown terminal.")
	}
	return name, args, nil, nil
}

func (s *Server) gh() string {
	if s.GH.Program != "" {
		return s.GH.Program
	}
	return "gh"
}

// terminal connects a browser terminal to a program. Binary messages carry the
// terminal's bytes. Text messages carry JSON: sizes from the page, and the
// exit code to it.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name, args, keys, err := s.command(q.Get("kind"), q.Get("id"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	size := func(key string, fallback int) int {
		if n, err := strconv.Atoi(q.Get(key)); err == nil && n >= 2 && n <= 1000 {
			return n
		}
		return fallback
	}
	// Guard has already compared the Origin with the Host.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(4 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	session, err := term.Start(size("cols", 100), size("rows", 30), name, args...)
	kind := q.Get("kind")
	if err != nil {
		s.Log.Error("terminal did not start", "kind", kind, "error", err)
		_ = conn.Write(ctx, websocket.MessageBinary, []byte(err.Error()+"\r\n"))
		_ = sendExit(ctx, conn, 127)
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return
	}
	s.Log.Info("terminal opened", "kind", kind, "sandbox", q.Get("id"))
	defer func() { session.Close(keys) }()

	go func() {
		defer cancel()
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if kind == websocket.MessageBinary {
				if id := q.Get("id"); id != "" {
					s.Watch.Touch(id)
				}
				if _, err := session.Write(data); err != nil {
					return
				}
				continue
			}
			var m struct {
				Cols int `json:"cols"`
				Rows int `json:"rows"`
			}
			if json.Unmarshal(data, &m) == nil {
				_ = session.Resize(m.Cols, m.Rows)
			}
		}
	}()

	output := make(chan []byte)
	go func() {
		defer close(output)
		for {
			buf := make([]byte, 32*1024)
			n, err := session.Read(buf)
			if n > 0 {
				select {
				case output <- buf[:n]:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case data, ok := <-output:
			if !ok {
				select {
				case <-session.Done():
				case <-ctx.Done():
					return
				}
				keys = nil
				s.Log.Info("terminal ended", "kind", kind, "exit", session.Code())
				_ = sendExit(ctx, conn, session.Code())
				_ = conn.Close(websocket.StatusNormalClosure, "")
				return
			}
			if err := conn.Write(ctx, websocket.MessageBinary, data); err != nil && !errors.Is(err, context.Canceled) {
				return
			}
		}
	}
}

func sendExit(ctx context.Context, conn *websocket.Conn, code int) error {
	data, _ := json.Marshal(map[string]int{"exit": code})
	return conn.Write(ctx, websocket.MessageText, data)
}
