package script

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/store"
)

const hostile = "it's \"$(touch pwned)\" `touch pwned` \\ EOF_B64\nEOF_B64\n$HOME"

func bash(t *testing.T, home, script string, args ...string) (string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("scripts run inside Linux sandboxes")
	}
	cmd := exec.Command("bash", append(args, "-s")...)
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	cmd.Dir = home
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func everything(t *testing.T) []catalog.Entry {
	t.Helper()
	var all []spec.Package
	for _, e := range catalog.All {
		all = append(all, spec.Package{ID: e.ID})
	}
	entries, err := catalog.Resolve(all)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestScriptsAreValidBash(t *testing.T) {
	s := spec.Default()
	s.Claude.Instructions, s.Claude.Model, s.Claude.PermissionMode = hostile, "opus", spec.PermPlan
	id := Identity{Name: hostile, Email: "a@b.c", SigningKey: "KEY\n", SigningPub: "ssh-ed25519 AAAA"}
	for name, body := range map[string]string{
		"claude": Claude(s, everything(t)), "git": Git(id), "packages": Packages(everything(t)),
		"packages+start": Packages(everything(t)) + StartServices, "none": Packages(nil),
		"clone": Clone("o/r", "feature/x"), "init": InitRepo("o/r", hostile, hostile, everything(t)),
		"setup": Setup(hostile), "check": Check(s, hostile, true), "work": WorkState, "probe": Probe,
	} {
		if out, err := bash(t, t.TempDir(), body, "-n"); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestGitIdentityAndSigning(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	private, public, err := st.SigningKey()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	id := Identity{Name: "O'Neil $(touch pwned)", Email: "o@example.com", SigningKey: private, SigningPub: public}
	// Run it twice: every script must be repeatable.
	body := Git(id) + Git(id) + `cd "$HOME"; git init -q r; cd r; git commit -q --allow-empty -m x; git log -1 --format='%G?|%an|%ae'`
	out, err := bash(t, home, body)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "G|O'Neil $(touch pwned)|o@example.com"; !strings.Contains(out, want) {
		t.Errorf("got %q, want %q", out, want)
	}
	if info, err := os.Stat(filepath.Join(home, ".config/sandbox-studio/signing_key")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the private key must only be readable by its owner: %v %v", info.Mode(), err)
	}
	if _, err := os.Stat(filepath.Join(home, "pwned")); err == nil {
		t.Error("text from the user was executed")
	}
}

func TestPackageFailuresAreReported(t *testing.T) {
	entries := []catalog.Entry{
		{ID: "a", Name: "Good", Run: "true\n"},
		// The first command fails and the last succeeds, which must still count as a failure.
		{ID: "b", Name: "Broken", Run: "echo the reason\nfalse\ntrue\n"},
		{ID: "c", Name: "Later", Run: "true\n"},
	}
	home := t.TempDir()
	// Do not touch the real /etc of the computer running the tests.
	body := strings.ReplaceAll(Packages(entries), "/etc/sandbox-persistent.sh", "$HOME/persistent.sh")
	out, err := bash(t, home, body)
	if err == nil {
		t.Error("a failed package must fail the script")
	}
	for _, want := range []string{"✓ Good", "✗ Broken failed:", "the reason", "✓ Later"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config/sandbox-studio/services.sh")); err != nil {
		t.Error("the rest of the setup must still happen:", err)
	}
}

func TestSetupStopsAtTheFirstError(t *testing.T) {
	body := strings.ReplaceAll(Setup("echo one\nfalse\necho two"), Workspace, "$HOME")
	out, err := bash(t, t.TempDir(), body)
	if err == nil || !strings.Contains(out, "one") || strings.Contains(out, "two") {
		t.Errorf("err=%v out=%q", err, out)
	}
}

func TestCloneAfterAnInterruption(t *testing.T) {
	home := t.TempDir()
	setup := `set -e; git config --global user.name x; git config --global user.email x@x
git config --global url."file://$HOME/remotes/".insteadOf https://github.com/
git init -q -b main src; cd src; echo hi > a.txt; echo x > .hidden; mkdir "d r"; echo y > "d r/b"; git add -A; git commit -q -m one; cd ..
git clone -q --bare src remotes/o/r.git; git init -q --bare remotes/o/empty.git; mkdir ws
mkdir -p .local/share/sandbox-studio/tmp.half/repo/.git
`
	clone := func(repo string) string { return strings.ReplaceAll(Clone(repo, ""), Workspace, home+"/ws") }
	if out, err := bash(t, home, setup); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	status := "\ncd " + home + "/ws; git status --porcelain; git remote get-url origin; ls -A \"$HOME/.local/share/sandbox-studio\""
	for i, want := range []string{"one", "Already cloned"} {
		out, err := bash(t, home, clone("o/r"))
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("run %d: %v\n%s", i, err, out)
		}
	}
	if out, _ := bash(t, home, status); strings.Contains(out, "??") || strings.Contains(out, " D ") || !strings.Contains(out, "github.com/o/r.git") && !strings.Contains(out, "remotes/o/r.git") || strings.Count(out, "tmp.") != 1 {
		t.Errorf("the clone is not clean:\n%s", out)
	}
	for _, f := range []string{"a.txt", ".hidden", "d r/b"} {
		if _, err := os.Stat(filepath.Join(home, "ws", f)); err != nil {
			t.Error(err)
		}
	}
	if out, err := bash(t, home, "rm -rf ws; mkdir ws"+"\n"+clone("o/empty")); err != nil || !strings.Contains(out, "empty") {
		t.Errorf("an empty repository: %v\n%s", err, out)
	}
	if out, err := bash(t, home, "rm -rf ws; mkdir ws; echo mine > ws/file"+"\n"+clone("o/r")); err == nil || !strings.Contains(out, "already files") {
		t.Errorf("files of the user: %v\n%s", err, out)
	}
	if data, _ := os.ReadFile(filepath.Join(home, "ws/file")); string(data) != "mine\n" {
		t.Error("a file of the user was touched")
	}
}

func TestAttributionIsOffUnlessAsked(t *testing.T) {
	s := spec.Default()
	off := Claude(s, nil)
	s.Claude.Attribution = true
	if off == Claude(s, nil) {
		t.Error("the setting has no effect")
	}
	if !strings.Contains(Check(spec.Default(), "", false), "attribution") {
		t.Error("the final check must cover attribution")
	}
}

func TestWorkState(t *testing.T) {
	home := t.TempDir()
	setup := `set -e; git config --global user.name x; git config --global user.email x@x; cd "$HOME"
git init -q --bare remote.git; mkdir ws; cd ws; git clone -q ../remote.git app 2>/dev/null; cd app
git commit -q --allow-empty -m one; git push -q origin HEAD 2>/dev/null
git commit -q --allow-empty -m two; touch new
`
	out, err := bash(t, home, setup+strings.ReplaceAll(WorkState, Workspace, home+"/ws"))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{`"path": "app"`, `"uncommitted": 1`, `"unpushed": 1`, `"remote": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
}

func TestEffortIsAManagedSetting(t *testing.T) {
	for effort, want := range map[string][2]string{"": {}, "low": {"low", ""}, "xhigh": {"xhigh", ""}, "max": {"", "max"}} {
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".local/bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		// Keep the script away from the real /etc.
		if err := os.WriteFile(filepath.Join(home, ".local/bin/sudo"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		s := spec.Default()
		s.Claude.Effort = effort
		if out, err := bash(t, home, Claude(s, nil)); err != nil {
			t.Fatal(err, out)
		}
		data, err := os.ReadFile(filepath.Join(home, ".config/sandbox-studio/managed.json"))
		if err != nil {
			t.Fatal(err)
		}
		var managed struct {
			EffortLevel string
			Env         map[string]string
		}
		if err := json.Unmarshal(data, &managed); err != nil {
			t.Fatal(err)
		}
		if got := [2]string{managed.EffortLevel, managed.Env["CLAUDE_CODE_EFFORT_LEVEL"]}; got != want {
			t.Errorf("%q: the setting and the variable are %q, want %q", effort, got, want)
		}
		// Newer models ignore it there.
		user, err := os.ReadFile(filepath.Join(home, ".claude/settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(user), "effortLevel") {
			t.Errorf("%q: the user's settings are %s", effort, user)
		}
	}
}

func TestClaudeGetsItsManagedSettings(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".local/bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Keep the script away from the real /etc.
	if err := os.WriteFile(filepath.Join(home, ".local/bin/sudo"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := bash(t, home, Claude(spec.Default(), nil)); err != nil {
		t.Fatal(err, out)
	}
	data, err := os.ReadFile(filepath.Join(home, ".config/sandbox-studio/managed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var managed struct {
		PluginConfigs map[string]struct{ Options map[string]string }
		Hooks         map[string][]any
	}
	if err := json.Unmarshal(data, &managed); err != nil {
		t.Fatal(err)
	}
	if got := managed.PluginConfigs["cc-plugin-agents-md@builtin"].Options["instructionFiles"]; got != "claude-md-and-agents-md" {
		t.Errorf("instructionFiles is %q", got)
	}
	if len(managed.Hooks) != len(hooks()) {
		t.Errorf("the hooks are %v", managed.Hooks)
	}
	if a := probe(t, home); a.Claude != ClaudeReady {
		t.Errorf("a new sandbox reports %+v", a)
	}
	if !strings.Contains(InitRepo("o/r", "", "Be nice", nil), `put "AGENTS.md"`) {
		t.Error("a new repository must get an AGENTS.md")
	}
}
