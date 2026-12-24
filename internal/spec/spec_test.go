package spec

import (
	"errors"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestValidate(t *testing.T) {
	ok := Default()
	ok.Name = "my-box"
	if err := ok.Validate(); err != nil {
		t.Fatalf("the defaults must be valid: %v", err)
	}
	tests := map[string]struct {
		field string
		edit  func(*Spec)
	}{
		"one letter":        {"name", func(s *Spec) { s.Name = "a" }},
		"reserved":          {"name", func(s *Spec) { s.Name = "Default" }},
		"looks like a flag": {"name", func(s *Spec) { s.Name = "--force" }},
		"dots":              {"name", func(s *Spec) { s.Name = "a.b" }},
		"size":              {"size", func(s *Spec) { s.Size = "huge" }},
		"short ttl":         {"ttl", func(s *Spec) { s.TTL = "1m" }},
		"nonsense ttl":      {"ttl", func(s *Spec) { s.TTL = "soon" }},
		"idle":              {"idleStop", func(s *Spec) { s.IdleStop = "1m" }},
		"delete, no end":    {"onTimeout", func(s *Spec) { s.TTL, s.OnTimeout = "none", "delete" }},
		"detach":            {"detachKeys", func(s *Spec) { s.DetachKeys = "ctrl-x, ctrl-d" }},
		"repo":              {"repo", func(s *Spec) { s.Repo = Repo{Mode: RepoExisting, FullName: "noslash"} }},
		"repo flag":         {"branch", func(s *Spec) { s.Repo = Repo{Mode: RepoExisting, FullName: "a/b", Branch: "--upload-pack=x"} }},
		"new repo":          {"repo", func(s *Spec) { s.Repo = Repo{Mode: RepoNew, FullName: "a/b"} }},
		"env name":          {"env", func(s *Spec) { s.Env = []EnvVar{{"A-B", ""}} }},
		"env newline":       {"env", func(s *Spec) { s.Env = []EnvVar{{"A", "x\nB=y"}} }},
		"host":              {"network", func(s *Spec) { s.Network.Allow = []string{"a b"} }},
		"model":             {"model", func(s *Spec) { s.Claude.Model = "a b" }},
		"permission":        {"permissionMode", func(s *Spec) { s.Claude.PermissionMode = "x" }},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := ok
			tt.edit(&s)
			var p Problems
			if !errors.As(s.Validate(), &p) || p[tt.field] == "" {
				t.Errorf("want a problem with %s, got %v", tt.field, p)
			}
		})
	}
}

func TestDetachBytes(t *testing.T) {
	for keys, want := range map[string]string{"ctrl-x,ctrl-d": "\x18\x04", "ctrl-]": "\x1d", `ctrl-\`: "\x1c", "ctrl-p,q": "\x10q", "ctrl-@": "\x00"} {
		if err := CheckDetachKeys(keys); err != nil {
			t.Errorf("%s: %v", keys, err)
		}
		if got := string(DetachBytes(keys)); got != want {
			t.Errorf("%s: got %q, want %q", keys, got, want)
		}
	}
}

func TestTemplatesFromVersion010KeepTheirInstructions(t *testing.T) {
	for source, want := range map[string]string{
		"repo:\n  mode: new\n  claudeMd: old\n":                  "old",
		"repo:\n  mode: new\n  agentsMd: new\n":                  "new",
		"repo:\n  mode: new\n  agentsMd: new\n  claudeMd: old\n": "new",
	} {
		s := Default()
		if err := yaml.Unmarshal([]byte(source), &s); err != nil {
			t.Fatal(err)
		}
		if s.Repo.AgentsMD != want || s.Repo.Mode != RepoNew {
			t.Errorf("%q gave %+v", source, s.Repo)
		}
	}
}

func TestOldTemplatesGetTheDefaultIdleStop(t *testing.T) {
	for source, want := range map[string]string{"size: small\n": "1h", "size: small\nidleStop: never\n": Never} {
		var s Spec
		if err := yaml.Unmarshal([]byte(source), &s); err != nil {
			t.Fatal(err)
		}
		if s.IdleStop != want || s.Size != "small" {
			t.Errorf("%q gave %+v", source, s)
		}
	}
}
