package script

import "encoding/json"

// What Claude is doing, as written by the hooks below.
const (
	ClaudeReady   = "ready"   // has not been given a task
	ClaudeWorking = "working" // busy
	ClaudeWaiting = "waiting" // needs an answer or a permission
	ClaudeDone    = "done"    // finished, or interrupted
	ClaudeFailed  = "failed"  // stopped by an error, such as a usage limit
	ClaudeEnded   = "ended"   // the session was closed
)

// stateScript notes what Claude is doing. It replaces the file in one step and
// never fails, so it cannot get in Claude's way. A session that ends without
// getting a task changes nothing: the image runs a short one of its own when a
// sandbox is made.
//
// When Claude ends its turn, Claude Code lists what still runs in the background.
// With a subagent or workflow among it Claude is not done: it goes on when that
// has finished, and then ends its turn once more. A question that is open by then
// is probably from a subagent, so it stays. It may have been answered already,
// since no hook tells, but a sandbox must not run on for a question nobody sees.
// Shells do not count, or a forgotten web server would keep the sandbox running,
// and neither do the teammates of an agent team, which may be listed while they
// are idle. Quotes inside texts are escaped in JSON, so the pattern cannot match
// what somebody wrote.
const stateScript = `#!/bin/sh
f="$HOME/.config/sandbox-studio/state"
[ "$1" = ended ] && grep -q "^ready " "$f" 2>/dev/null && exit 0
if [ "$1" = done ] && grep -Eq '"type": *"(subagent|workflow)"'; then
  grep -q "^waiting " "$f" 2>/dev/null && exit 0
  set -- working
fi
printf '%s %s\n' "$1" "$(date +%s)" > "$f.$$" 2>/dev/null && mv -f "$f.$$" "$f"
exit 0
`

// hooks makes Claude Code call the script when something changes.
func hooks() map[string]any {
	on := func(state, matcher string) []any {
		h := map[string]any{"hooks": []any{map[string]any{
			"type": "command", "command": `"$HOME/.config/sandbox-studio/claude-state" ` + state, "timeout": 5,
		}}}
		if matcher != "" {
			h["matcher"] = matcher
		}
		return []any{h}
	}
	return map[string]any{
		"SessionStart":     on(ClaudeReady, "startup|resume|clear"),
		"UserPromptSubmit": on(ClaudeWorking, ""),
		"PreToolUse":       on(ClaudeWaiting, "AskUserQuestion|ExitPlanMode"),
		// Also the sign that a question or permission was answered.
		"PostToolUse":        on(ClaudeWorking, ""),
		"PostToolUseFailure": on(ClaudeWorking, ""),
		"Notification":       on(ClaudeWaiting, "permission_prompt|elicitation_dialog|elicitation_url_dialog"),
		"Stop":               on(ClaudeDone, ""),
		"StopFailure":        on(ClaudeFailed, ""),
		"Interrupt":          on(ClaudeDone, ""),
		"SessionEnd":         on(ClaudeEnded, ""),
	}
}

// Activity is what the Probe script prints. Times are seconds ago, so the
// clocks of the sandbox and this computer do not have to agree.
type Activity struct {
	Claude string `json:"claude"`
	Age    int    `json:"age"`
	// Typed is how long ago someone typed in a shell, or -1 without a shell.
	Typed  int     `json:"typed"`
	Editor bool    `json:"editor"`
	Load   float64 `json:"load"`
}

// ParseActivity reads the output of Probe.
func ParseActivity(out string) (Activity, error) {
	var a Activity
	return a, json.Unmarshal([]byte(out), &a)
}

// Probe reports whether Claude or a person is using the sandbox. The terminal
// Claude runs in does not count: its read time changes without anyone typing,
// and the programs Claude starts can share it.
const Probe = `now=$(date +%s); claude=; at=$now; typed=-1; editor=false; own=" "; seen=
[ -r "$HOME/.config/sandbox-studio/state" ] && read -r claude at < "$HOME/.config/sandbox-studio/state"
for p in /proc/[0-9]*; do
  cmd=$(tr '\0' ' ' 2>/dev/null < "$p/cmdline") || continue
  case $cmd in *vscode-server*|*cursor-server*) editor=true;; esac
  case $(readlink "$p/fd/0" 2>/dev/null) in /dev/pts/*) ;; *) continue;; esac
  t=$(stat -L -c '%d:%i %X' "$p/fd/0" 2>/dev/null) || continue
  case $cmd in *claude*) own="$own${t% *} ";; *) seen="$seen$t
";; esac
done 2>/dev/null
while read -r tty t; do
  case "$own" in *" $tty "*) continue;; esac
  [ -n "$t" ] || continue
  t=$((now - t)); [ "$t" -ge 0 ] || t=0
  if [ "$typed" -lt 0 ] || [ "$t" -lt "$typed" ]; then typed=$t; fi
done <<EOF_SEEN
$seen
EOF_SEEN
read -r _ load _ < /proc/loadavg
printf '{"claude":"%s","age":%d,"typed":%d,"editor":%s,"load":%s}\n' "$claude" "$((now - at))" "$typed" "$editor" "$load"
`

// KnockHost is a host that every sandbox may reach.
const KnockHost = "api.anthropic.com"

// Knock prints the time in the sandbox and then contacts KnockHost, which leaves
// a line in the network log.
const Knock = `date -u +%Y-%m-%dT%H:%M:%SZ; curl -s -m 10 -o /dev/null https://` + KnockHost + ` || true`
