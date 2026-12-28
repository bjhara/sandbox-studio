package script

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bjhara/sandbox-studio/internal/term"
)

func probe(t *testing.T, home string) Activity {
	t.Helper()
	out, err := bash(t, home, Probe)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	a, err := ParseActivity(out)
	if err != nil {
		t.Fatalf("%v in %q", err, out)
	}
	return a
}

func TestHooksTellTheProbeWhatClaudeIsDoing(t *testing.T) {
	home := t.TempDir()
	if a := probe(t, home); a.Claude != "" {
		t.Errorf("without the hooks nothing is known, got %+v", a)
	}
	conf := filepath.Join(home, ".config", "sandbox-studio")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "claude-state"), []byte(stateScript), 0o700); err != nil {
		t.Fatal(err)
	}
	for event, h := range hooks() {
		data, _ := json.Marshal(h)
		var parsed []struct{ Hooks []struct{ Command string } }
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatal(err)
		}
		cmd := parsed[0].Hooks[0].Command
		if out, err := bash(t, home, `"$HOME/.config/sandbox-studio/claude-state" working; `+cmd); err != nil || out != "" {
			t.Fatalf("%s: %v %q", event, err, out)
		}
		if a := probe(t, home); !strings.HasSuffix(cmd, " "+a.Claude) || a.Age > 5 {
			t.Errorf("%s: %q gave %+v", event, cmd, a)
		}
	}
}

func TestClaudeIsNotDoneWhileSubagentsWork(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config", "sandbox-studio")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "claude-state"), []byte(stateScript), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct{ before, state, input, want string }{
		"a subagent": {ClaudeWorking, ClaudeDone, `{"background_tasks":[{"id":"a1","type":"subagent","status":"running","agent_type":"Explore"}]}`, ClaudeWorking},
		"a workflow": {ClaudeWorking, ClaudeDone, `{"background_tasks": [{"id": "w1", "type": "workflow", "status": "running"}]}`, ClaudeWorking},
		"one of several": {ClaudeWorking, ClaudeDone,
			`{"background_tasks":[{"id":"b1","type":"shell","command":"npm run dev"},{"id":"a1","type":"subagent"}]}`, ClaudeWorking},
		"only a shell":                    {ClaudeWorking, ClaudeDone, `{"background_tasks":[{"id":"b1","type":"shell","command":"npm run dev"}]}`, ClaudeDone},
		"nothing":                         {ClaudeWorking, ClaudeDone, `{"background_tasks":[]}`, ClaudeDone},
		"an interruption":                 {ClaudeWorking, ClaudeDone, `{"hook_event_name":"Interrupt","source":"user"}`, ClaudeDone},
		"only words":                      {ClaudeWorking, ClaudeDone, `{"last_assistant_message":"use \"type\":\"subagent\"","background_tasks":[]}`, ClaudeDone},
		"an error":                        {ClaudeWorking, ClaudeFailed, `{"background_tasks":[{"id":"a1","type":"subagent"}]}`, ClaudeFailed},
		"a subagent that needs an answer": {ClaudeWaiting, ClaudeDone, `{"background_tasks":[{"id":"a1","type":"subagent"}]}`, ClaudeWaiting},
		"an answer nobody needs any more": {ClaudeWaiting, ClaudeDone, `{"background_tasks":[]}`, ClaudeDone},
	} {
		s := `"$HOME/.config/sandbox-studio/claude-state" `
		script := s + tt.before + "\n" + s + tt.state + " <<'EOF_IN'\n" + tt.input + "\nEOF_IN\n"
		if out, err := bash(t, home, script); err != nil || out != "" {
			t.Fatalf("%s: %v %q", name, err, out)
		}
		if a := probe(t, home); a.Claude != tt.want {
			t.Errorf("%s: got %q, want %q", name, a.Claude, tt.want)
		}
	}
}

func TestASessionWithoutATaskLeavesClaudeReady(t *testing.T) {
	home := t.TempDir()
	conf := filepath.Join(home, ".config", "sandbox-studio")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conf, "claude-state"), []byte(stateScript), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := bash(t, home, `s="$HOME/.config/sandbox-studio/claude-state"; "$s" ready; "$s" ended`); err != nil {
		t.Fatal(err, out)
	}
	if a := probe(t, home); a.Claude != ClaudeReady {
		t.Errorf("got %+v", a)
	}
}

func TestProbeSeesAnOpenShell(t *testing.T) {
	home := t.TempDir()
	probe(t, home) // skips on Windows
	s, err := term.Start(80, 24, "cat")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(nil)
	go func() { _, _ = io.Copy(io.Discard, s) }()
	time.Sleep(100 * time.Millisecond)
	if a := probe(t, home); a.Typed < 0 || a.Typed > 10 {
		t.Errorf("the shell was not seen: %+v", a)
	}
}
