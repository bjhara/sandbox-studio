// Package script writes the bash that prepares a sandbox. Every script is safe
// to run again, so a failed launch can be retried from where it stopped.
package script

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/spec"
)

// Workspace is where Claude starts, so the repository is cloned right into it.
const Workspace = "/home/agent/workspace"

const prelude = `set -euo pipefail
conf="$HOME/.config/sandbox-studio"
mkdir -p "$conf" "$HOME/.local/share/sandbox-studio"
export PATH="$HOME/.cargo/bin:$HOME/.local/bin:$HOME/.local/share/mise/shims:$PATH"
put() { mkdir -p "$(dirname "$1")"; base64 -d > "$1"; }
`

// quote makes s safe to use as one bash word.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// file writes content to a path without any quoting trouble. The path is
// expanded by bash, so it may contain variables but never user input.
func file(path, content string) string {
	return fmt.Sprintf("put \"%s\" <<'EOF_B64'\n%s\nEOF_B64\n", path, base64.StdEncoding.EncodeToString([]byte(content)))
}

// Identity is who commits are made by.
type Identity struct {
	Name  string
	Email string
	// SigningKey is an OpenSSH private key, or empty to leave commits unsigned.
	SigningKey string
	// SigningPub is the matching public key line.
	SigningPub string
}

// Claude applies the Claude Code settings. It holds nothing secret, so it is
// also used for snapshots.
func Claude(s spec.Spec, installed []catalog.Entry) string {
	// The image has a CLAUDE.md in the home folder. Without this setting Claude
	// Code reads that one and skips the AGENTS.md of the repository.
	managed := map[string]any{
		"pluginConfigs": map[string]any{"cc-plugin-agents-md@builtin": map[string]any{
			"options": map[string]any{"instructionFiles": "claude-md-and-agents-md"},
		}},
		"hooks": hooks(),
	}
	if !s.Claude.Attribution {
		managed["attribution"] = map[string]any{"commit": "", "pr": "", "sessionUrl": false}
	}
	// The sandbox starts Claude with --dangerously-skip-permissions. Only
	// managed settings can overrule that flag.
	if s.Claude.PermissionMode != spec.PermBypass {
		managed["permissions"] = map[string]any{
			"defaultMode": s.Claude.PermissionMode, "disableBypassPermissionsMode": "disable",
		}
	}
	// Claude Code ignores an effort level in the user's settings for its newer
	// models. The highest level is no setting at all, only a variable, which
	// /effort cannot overrule.
	switch s.Claude.Effort {
	case "":
	case "max":
		managed["env"] = map[string]any{"CLAUDE_CODE_EFFORT_LEVEL": "max"}
	default:
		managed["effortLevel"] = s.Claude.Effort
	}
	user := map[string]any{}
	if s.Claude.Model != "" {
		user["model"] = s.Claude.Model
	}

	var b strings.Builder
	b.WriteString(prelude)
	b.WriteString(file("$conf/claude-state", stateScript))
	b.WriteString("chmod +x \"$conf/claude-state\"\n[ -e \"$conf/state\" ] || \"$conf/claude-state\" " + ClaudeReady + "\n")
	b.WriteString(file("$conf/managed.json", mustJSON(managed)))
	b.WriteString("sudo mkdir -p /etc/claude-code\nsudo install -m 0644 \"$conf/managed.json\" /etc/claude-code/managed-settings.json\n")
	b.WriteString(file("$conf/user.json", mustJSON(user)))
	b.WriteString(`python3 - "$conf/user.json" "$HOME/.claude/settings.json" <<'EOF_PY'
import json, os, sys
extra = json.load(open(sys.argv[1]))
path = sys.argv[2]
settings = json.load(open(path)) if os.path.exists(path) else {}
settings.update(extra)
os.makedirs(os.path.dirname(path), exist_ok=True)
with open(path + ".new", "w") as f:
    json.dump(settings, f, indent=2)
os.replace(path + ".new", path)
EOF_PY
`)
	b.WriteString(file("$HOME/.claude/CLAUDE.md", memory(s, installed)))
	return b.String()
}

func memory(s spec.Spec, installed []catalog.Entry) string {
	var b strings.Builder
	if t := strings.TrimSpace(s.Claude.Instructions); t != "" {
		b.WriteString(t + "\n\n")
	}
	b.WriteString("## This sandbox\n\n")
	if len(installed) > 0 {
		b.WriteString("Installed and ready to use:\n\n")
		for _, e := range installed {
			fmt.Fprintf(&b, "- %s: %s\n", e.Label(), e.Description)
		}
		b.WriteString("\n")
	}
	b.WriteString("Docker, git and the GitHub CLI are available too. Install more tools with `mise use -g <tool>` or `sudo apt-get install`.\n")
	return b.String()
}

// Git sets the commit identity and, when a key is given, signing.
func Git(id Identity) string {
	var b strings.Builder
	b.WriteString(prelude)
	set := func(k, v string) { fmt.Fprintf(&b, "git config --global %s %s\n", k, quote(v)) }
	set("user.name", id.Name)
	set("user.email", id.Email)
	set("init.defaultBranch", "main")
	set("push.autoSetupRemote", "true")
	if id.SigningKey == "" {
		return b.String()
	}
	b.WriteString("umask 077\n")
	b.WriteString(file("$conf/signing_key", id.SigningKey))
	b.WriteString(file("$conf/signing_key.pub", id.SigningPub+"\n"))
	b.WriteString(file("$conf/allowed_signers", id.Email+" "+id.SigningPub+"\n"))
	b.WriteString("chmod 600 \"$conf/signing_key\"\n")
	b.WriteString(`git config --global gpg.format ssh
git config --global user.signingkey "$conf/signing_key"
git config --global gpg.ssh.allowedSignersFile "$conf/allowed_signers"
git config --global commit.gpgsign true
git config --global tag.gpgsign true
`)
	return b.String()
}

// Packages installs the chosen software. Independent installers run side by
// side. It carries on past failures and exits with 1 if anything is missing.
func Packages(entries []catalog.Entry) string {
	// Tools that need extra libraries start a little later than the others.
	var early, late, libs, apt []string
	for _, e := range entries {
		if len(e.Libs) > 0 {
			late = append(late, e.Mise...)
			libs = append(libs, e.Libs...)
		} else {
			early = append(early, e.Mise...)
		}
		apt = append(apt, e.Apt...)
	}
	mise := slices.Concat(early, late)
	var b strings.Builder
	b.WriteString(prelude)
	b.WriteString(`logs=$(mktemp -d)
trap 'rm -rf "$logs"' EXIT
# job TITLE COMMAND... runs a command quietly and reports how it went.
job() {
  local title=$1 log="$logs/$RANDOM$RANDOM" t0=$SECONDS rc=0; shift
  echo "… $title"
  # Not "if ( ... )": bash ignores set -e inside a condition.
  set +e; ( set -e; "$@" ) >"$log" 2>&1; rc=$?; set -e
  if [ $rc -eq 0 ]; then
    echo "✓ $title ($((SECONDS - t0))s)"
  else
    echo "✗ $title failed:"; tail -n 6 "$log" | sed 's/^/    /'
    touch "$logs/failed"
  fi
}
`)
	if len(mise) > 0 {
		b.WriteString(`get_mise() { command -v mise || curl -fsSL https://mise.run | sh; }
get_tool() { mise install -y "$1"; }
room() { while [ "$(jobs -rp | wc -l)" -ge 5 ]; do wait -n || true; done; }
job "Tool manager" get_mise
`)
	}
	tools := func(list []string) {
		for _, m := range list {
			fmt.Fprintf(&b, "room; job %s get_tool %s &\n", quote(toolTitle(m)), quote(m))
		}
	}
	tools(early)
	if len(apt)+len(libs) > 0 {
		b.WriteString(`prepare_apt() {
  # The hardened base image lacks a group that some packages expect.
  getent group adm >/dev/null || sudo groupadd -r adm
  # Wait for other installers instead of failing, and skip slow disk syncs.
  echo 'DPkg::Lock::Timeout "300";' | sudo tee /etc/apt/apt.conf.d/99sandbox-studio >/dev/null
  echo force-unsafe-io | sudo tee /etc/dpkg/dpkg.cfg.d/99sandbox-studio >/dev/null
  sudo dpkg --configure -a
  # The network can need a moment right after a sandbox is created.
  for try in 1 2 3; do sudo apt-get update -qq && break; [ $try -lt 3 ]; sleep 3; done
  [ $# -eq 0 ] || use_apt "$@"
}
use_apt() { sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends "$@"; }
`)
		fmt.Fprintf(&b, "job 'Package index' prepare_apt %s\n", quoteAll(libs))
	}
	if len(apt) > 0 {
		fmt.Fprintf(&b, "job %s use_apt %s &\n", quote("System packages ("+strings.Join(apt, ", ")+")"), quoteAll(apt))
	}
	tools(late)
	b.WriteString("wait\n")
	// Activating rewrites one shared file, so it happens one tool at a time.
	for _, m := range mise {
		fmt.Fprintf(&b, "mise use -g -y %s >/dev/null 2>&1 || true\n", quote(m))
	}

	for i, e := range entries {
		if e.Run == "" {
			continue
		}
		fmt.Fprintf(&b, "run_%d() {\n%s}\njob %s run_%d\n", i, e.Run, quote(e.Label()), i)
	}

	// Everything a shell needs, in one file that all shells read.
	b.WriteString(`{
  echo 'case ":$PATH:" in *":$HOME/.local/share/mise/shims:"*) ;; *) export PATH="$HOME/.cargo/bin:$HOME/.local/share/mise/shims:$PATH" ;; esac'
  if command -v mise >/dev/null && java=$(mise where java 2>/dev/null); then echo "export JAVA_HOME='$java'"; fi
`)
	for _, e := range entries {
		if e.ID == "postgres" {
			b.WriteString("  echo 'export PGHOST=localhost PGUSER=postgres'\n")
		}
	}
	b.WriteString(`} > "$conf/env.sh"
line='[ -f "$HOME/.config/sandbox-studio/env.sh" ] && . "$HOME/.config/sandbox-studio/env.sh"'
for f in /etc/sandbox-persistent.sh "$HOME/.bashrc"; do
  grep -qF sandbox-studio/env.sh "$f" 2>/dev/null || echo "$line" >> "$f"
done
`)

	var start strings.Builder
	start.WriteString("export PATH=\"$HOME/.local/bin:$PATH\"\n")
	for _, e := range entries {
		if e.Start != "" {
			fmt.Fprintf(&start, "# %s\n(\n%s) || { echo %s; failed=1; }\n", e.Name, e.Start, quote(e.Name+" did not start"))
		}
	}
	start.WriteString("exit ${failed:-0}\n")
	b.WriteString(file("$conf/services.sh", start.String()))
	if strings.Contains(start.String(), "# ") {
		b.WriteString("start_all() { bash \"$conf/services.sh\"; }\njob 'Start databases' start_all\n")
	}
	b.WriteString("[ ! -e \"$logs/failed\" ]\n")
	return b.String()
}

func quoteAll(list []string) string {
	q := make([]string, len(list))
	for i, s := range list {
		q[i] = quote(s)
	}
	return strings.Join(q, " ")
}

func toolTitle(m string) string {
	name, version, _ := strings.Cut(m, "@")
	if version == "latest" {
		return name
	}
	return name + " " + version
}

// StartServices brings up databases. Used after creation and after a restart.
const StartServices = `f="$HOME/.config/sandbox-studio/services.sh"
[ ! -f "$f" ] || bash "$f"
`

// Clone checks out an existing repository.
func Clone(fullName, branch string) string {
	b := prelude + "cd " + Workspace + "\n"
	args := ""
	if branch != "" {
		args = "--branch " + quote(branch) + " "
	}
	// It arrives in a folder of its own and .git is moved last, so half a clone
	// from an attempt that was interrupted never looks like a finished one.
	return b + fmt.Sprintf(`if [ -d .git ]; then echo "Already cloned"; exit 0; fi
tmp=$(mktemp -d -p "$HOME/.local/share/sandbox-studio")
trap 'rm -rf "$tmp"' EXIT
git clone %s-- %s "$tmp/repo"
if [ -d .git ]; then echo "Already cloned"; exit 0; fi
if [ -n "$(ls -A)" ]; then echo "There are already files in the project folder" >&2; exit 1; fi
find "$tmp/repo" -mindepth 1 -maxdepth 1 ! -name .git -exec mv -t . {} +
mv "$tmp/repo/.git" .
git log -1 --format='On %%h: %%s' 2>/dev/null || echo "The repository is empty"
`, args, quote("https://github.com/"+fullName+".git"))
}

// InitRepo fills a new, empty repository with a first commit and pushes it.
func InitRepo(fullName, description, agentsMD string, installed []catalog.Entry) string {
	_, name, _ := strings.Cut(fullName, "/")
	readme := "# " + name + "\n"
	if d := strings.TrimSpace(description); d != "" {
		readme += "\n" + d + "\n"
	}
	var b strings.Builder
	b.WriteString(prelude)
	b.WriteString("cd " + Workspace + "\n[ -d .git ] || git init -q -b main\n")
	fmt.Fprintf(&b, "git remote get-url origin >/dev/null 2>&1 || git remote add origin %s\n", quote("https://github.com/"+fullName+".git"))
	b.WriteString("if ! git rev-parse -q --verify HEAD >/dev/null; then\n")
	b.WriteString(file("README.md", readme))
	b.WriteString(file(".gitignore", catalog.Gitignore(installed)))
	if t := strings.TrimSpace(agentsMD); t != "" {
		b.WriteString(file("AGENTS.md", t+"\n"))
	}
	b.WriteString("git add -A\ngit commit -q -m 'Start the project'\nfi\ngit push -q -u origin main\necho 'Pushed the first commit'\n")
	return b.String()
}

// Setup runs the user's own commands in the workspace.
func Setup(commands string) string {
	return prelude + "[ ! -f \"$conf/env.sh\" ] || . \"$conf/env.sh\"\ncd " + Workspace + "\n" +
		file("$conf/setup.sh", commands+"\n") + "bash -eo pipefail \"$conf/setup.sh\" </dev/null\n"
}

// Check proves that the promises made by the launch hold. Each line starts
// with ✓ or ✗. The repository may be empty. If sandboxes have limited access to
// GitHub, not being able to push is a failure. Otherwise it is only noted, since
// the repository may belong to someone else.
func Check(s spec.Spec, repo string, limited bool) string {
	var b strings.Builder
	b.WriteString(prelude + "bad=0\nok() { echo \"✓ $1\"; }\nno() { echo \"✗ $1\"; bad=1; }\n")
	b.WriteString(`auth=$(claude auth status 2>/dev/null) || true
grep -q '"loggedIn": true' <<<"$auth" && ok "Claude is logged in" || no "Claude is not logged in"
`)
	if !s.Claude.Attribution {
		b.WriteString(`python3 -c 'import json; a = json.load(open("/etc/claude-code/managed-settings.json"))["attribution"]; assert a["commit"] == "" and a["pr"] == ""' 2>/dev/null && ok "Claude attribution is off" || no "Could not turn off Claude attribution"
`)
	}
	if s.Sign {
		b.WriteString(`t=$(mktemp -d); sig=$(cd "$t" && git init -q && git commit -q --allow-empty -m test 2>/dev/null && git log -1 --format='%G?' 2>/dev/null) || true; rm -rf "$t"
[ "$sig" = G ] && ok "Commits are signed" || no "Commit signing does not work"
`)
	}
	if repo != "" {
		b.WriteString(`gh api user --jq .login >/dev/null 2>&1 && ok "GitHub access works" || no "GitHub access does not work"
`)
		// Asks GitHub for permission to push, without sending anything.
		denied := `echo "Note: you cannot push to $repo"`
		if limited {
			denied = `no "Cannot push to $repo. Add it to your GitHub token on https://github.com/settings/personal-access-tokens"`
		}
		b.WriteString("repo=" + quote(repo) + "\ngit -C " + Workspace + " push --dry-run --no-verify -q origin HEAD:refs/heads/sandbox-studio-check >/dev/null 2>&1 && ok \"Can push to $repo\" || " + denied + "\n")
	}
	b.WriteString("exit $bad\n")
	return b.String()
}

// WorkState reports work that would be lost if the sandbox were deleted, one
// JSON object per repository.
const WorkState = `python3 - <<'EOF_PY'
import json, os, subprocess
def git(d, *a):
    r = subprocess.run(["git", "-C", d, *a], capture_output=True, text=True)
    return r.stdout.strip() if r.returncode == 0 else ""
def count(s): return len(s.splitlines())
root = "/home/agent/workspace"
found = []
for d, dirs, files in os.walk(root):
    depth = d[len(root):].count("/")
    if ".git" in dirs or ".git" in files:
        has_remote = bool(git(d, "remote"))
        found.append({
            "path": d[len(root):].lstrip("/") or ".",
            "branch": git(d, "branch", "--show-current"),
            "remote": has_remote,
            "uncommitted": count(git(d, "status", "--porcelain")),
            "unpushed": count(git(d, "log", "--branches", "--not", "--remotes", "--oneline")),
            "stashes": count(git(d, "stash", "list")),
        })
    dirs[:] = [] if depth >= 3 else [x for x in dirs if x not in (".git", "node_modules", "target", ".venv")]
loose = 0 if found else len(os.listdir(root))
print(json.dumps({"repos": found, "looseFiles": loose}))
EOF_PY
`

// PromptStarted succeeds once Claude has begun a conversation.
const PromptStarted = `ls "$HOME"/.claude/projects/*/*.jsonl >/dev/null 2>&1`

func mustJSON(v any) string {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		panic(err)
	}
	return string(b)
}
