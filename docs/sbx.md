# Notes on `sbx`

What we learned by running `sbx` 0.57.0 against real cloud sandboxes, where it is not obvious from `--help`. Check again when `sbx` is updated.

- `sbx --cloud exec -i NAME bash -s` takes a script on stdin and passes on its exit code. Exit code 125 means the sandbox does not exist.
- `exec` starts a stopped sandbox. Right after `stop` it fails with "is stopping" instead, for up to two minutes. `startBox` in `internal/server` waits for that.
- The first task is given with `sbx --cloud run --detach-keys KEYS ID -- "task"`. The form with `--name NAME claude -- "task"` fails for sandboxes made from a snapshot. The task is ignored if Claude already has a session.
- `run` and `attach` need a terminal, so `internal/term` gives them one.
- Values in `--env-file` are taken literally. Quotes are kept, and line breaks are not possible.
- `port ls --format json` calls the port `sandbox_port`.
- Sandboxes made from a snapshot report no agent, but `attach` still opens Claude, and the stored logins work.
- Saving a snapshot took 13 seconds for a small sandbox and over a minute with a browser installed.

- The time limit is not counted from the creation. Every `exec`, `cp` or open session starts it over, at most once a minute and a few seconds late. Only `ls` does not. We found no way to look into a sandbox without this.
- `policy log SANDBOX --format json` works with `--cloud`, although `--help` does not say so. It prints `{"allowed": [], "blocked": []}` with `host` (always with a port), `count`, `first_seen`, `last_seen`, `rule` and `reason`. It is written about once a minute, so after a failure the app makes a request of its own and waits until that shows up.
- A sandbox that is created with `--allow-network` or `--deny-network` blocks everything that its own rules do not allow, also when the account allows everything. Even `--deny-network example.com` alone blocks GitHub. `--allow-network '**'` keeps the rest open. So the app repeats what the account allows. A list of 150 rules works. We have not tried an account that blocks by default.
- `policy allow network --sandbox ID HOST` only works for sandboxes that were created with a rule, so the app gives them one when the account blocks by default.
- A deny rule wins over an allow rule, so it has to be removed with `policy rm network --sandbox ID --resource RULE --force`. This also removes an allow rule with the same text.
- In a rule, `*` stands for one part of a host name or a piece of one: `*.amazonaws.com` covers `s3.amazonaws.com` but not `s3.us-east-1.amazonaws.com`, and `w*.iana.org` covers `www.iana.org`. `**.example.org` covers all names below `example.org` and also `example.org` itself, which `--help` does not say. A rule for a range of addresses, such as `1.1.1.1/32`, does not block a name that leads there. With a port, such as `*.wikipedia.org:80`, the other ports stay open.
- A deny rule with a pattern has no exceptions, so the app asks the user before it removes one.
- A host that does not exist is refused with the same 403 as a blocked one, but it is not in `policy log`.
- A running sandbox picked up changed rules after between one and five minutes. Until then `policy ls ID` shows the old ones.

The app runs `exec` in running sandboxes all the time to see what Claude is doing. So it keeps the deadline itself, in `internal/watch`, and Docker's is only the fallback for when the app is closed. The app lists the sandboxes right before, since `exec` would start a stopped one and that costs money.

Docker's proxy replaces the GitHub token in requests from a sandbox. When you develop this app inside one, even a made-up `GH_TOKEN` answers as you, so checking a pasted token can only be tried on a normal computer.

Inside a sandbox:

- There is no git identity, no Node.js and no C compiler. `python3`, `git`, `gh`, `docker`, `curl` and `make` are there.
- The group `adm` is missing, which breaks the Debian package of Redis until it is created.
- Node.js 26 needs `libatomic1`.
- `apt-get update` can fail in the first seconds after creation, so it is tried three times.
- Claude reads `/etc/claude-code/managed-settings.json`, which wins over settings in the repository. This is how attribution is turned off.
- Claude Code ignores `effortLevel` in `~/.claude/settings.json` for Opus 5.5, Sonnet 5.5, Haiku 5.5, Fable 5.2 and newer, so the effort is in the managed settings. `max` is not allowed there and is set with the variable `CLAUDE_CODE_EFFORT_LEVEL`, which neither `/effort` nor the `effort` of a subagent or skill can overrule. Tried with Claude Code 2.1.358 and Opus 5.6.
- The image runs a short Claude session of its own right after the sandbox is made. It can still be running when the app installs its hooks.
- Hooks in the managed settings note what Claude is doing in `~/.config/sandbox-studio/state`. After a permission is given, the state stays `waiting` until the tool has finished, because no hook tells about the answer.
- The `Stop` hook also runs when Claude ends its turn while subagents go on in the background. Its input lists them in `background_tasks`. When they finish or are killed, Claude gets another turn and `Stop` runs again. The input of `Interrupt` has no such list, so after Esc the state is `done` until a subagent finishes its next tool. Tried with Claude Code 2.1.358.
- Every `exec -it` has terminals of its own, so `/dev/pts` does not list the others. They are found through `/proc/*/fd/0`.
- The image has a `CLAUDE.md` in `/home/agent`, above the workspace. By default Claude Code then ignores an `AGENTS.md` in the repository, so the managed settings tell it to read both.
