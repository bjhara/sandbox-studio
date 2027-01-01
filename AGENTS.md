# Sandbox Studio

A local web page that launches Docker cloud sandboxes for Claude Code. One Go program with an embedded Svelte 5 page. It drives the user's own `sbx` and `gh` programs. It must run natively on Windows as well as on Linux, including a 64-bit Raspberry Pi.

## Commands

```bash
./setup.sh                                       # once per clone
./check.sh                                       # every check, about 45 s; must pass before you are done
go test ./internal/server -run TestTemplates     # one Go test
cd web && npx vitest run src/lib/format.test.ts  # one unit test file
cd web && npx playwright test -g 'packages bring'  # one browser test; run `npm run build` first
web/e2e/start.sh 7391                            # try the app with a simulated account: http://127.0.0.1:7391/?token=demo
```

The browser tests share one simulated account and run in order, so a test further down may need those above it. `SHOTS=<folder>` makes them save screenshots. Look at those after changing the page.

`check.sh` also looks up known vulnerabilities, so it needs the internet and can start failing without a change here. Update the library then.

There is no hosted CI, on purpose: `check.sh` is the only gate. Do not add GitHub Actions.

## Where things are

- `internal/spec`: what a sandbox should look like, and its validation
- `internal/catalog/catalog.yaml`: the packages. Most changes to packages need only this file
- `internal/script`: all bash that runs inside a sandbox
- `internal/launch`: the steps of a launch or prebuild. `saved.go` keeps them on disk, so they continue after a restart
- `internal/server`: HTTP API, access guard, browser terminals
- `internal/sbx`, `internal/gh`: wrappers for the two programs. Read `docs/sbx.md` before changing how `sbx` is called
- `internal/logs`: the log file
- `internal/tray`: the icon in the system tray, and messages to the user, on Windows. The program has no terminal there, so do not rely on printed text. `icon.ico` is `web/public/favicon.svg` in seven sizes
- `internal/watch`: looks into running sandboxes to see what Claude is doing, and stops idle ones
- `internal/fake`: imitates `sbx` and `gh` for tests and the demo
- `web/src`: the page. `lib/api.ts` has the types, `pages/` one file per page. `pages/Help.svelte` is the overview for users

`launch`, `sbx`, `gh`, `store` and `term` have few or no tests of their own. The tests in `internal/server` run them through the API, against the fake. Add tests there.

## Conventions

- `web/src/lib/api.ts` is written by hand to match the Go structs. Change both together.
- A new choice for sandboxes usually touches `spec.go`, `script.go` or `launch.go`, `api.ts` and `SpecForm.svelte`. Explain it in `web/src/lib/help.ts`, which has the text behind the small i next to each setting, and change that text when the behaviour changes.
- When you add, change or remove a feature, read `web/src/pages/Help.svelte` and make sure that it is still true and mentions what a new user needs to know. Keep it an overview: details about a setting belong in `help.ts`, and about installing and files in `README.md`, which has to be up to date too.
- When the app starts using another `sbx` or `gh` command, teach `internal/fake` the same output as the real program.
- Scripts in `internal/script` must be safe to run twice, because a failed launch is retried from the step that failed.
- What one step finds out and a later one needs belongs in `Launch` and `store.Launch`, or it is lost when the app restarts.
- Start programs through `internal/run`, and quote every value from the user with `quote` or `file` in `internal/script`.
- The page is Svelte with plain CSS. No React and no component library. Colours come from the variables in `web/src/app.css` and must work in light and dark.
- Text in the page is short, plain English that says what to do next.

## Safety

- Real `sbx --cloud` commands cost the user money and act on their account. Use the fake. Ask before creating real sandboxes, name them `sbxstudio-test-*`, give them a time limit, and delete only those.
- Never run `sbx --cloud secret set`: it replaces the user's stored logins.
- The server listens on 127.0.0.1 only and every request passes `server.Guard`. Whoever gets past it can use the user's logins, so keep both.
- Never log or print tokens, the signing key, tasks, the values of environment variables, or output from inside a sandbox. `launches.json` follows the same rule, except that it holds the task and setup commands until the launch is finished.

## Review

Before you create a pull request, have a subagent review the changes. This applies to every pull request, and there is no need to ask the user first. If you cannot start one, tell the user and let them decide.

1. Get `./check.sh` to pass and commit the work on its branch, so the review is about what the checks cannot find.
2. Start a new subagent with the model `sonnet`, not a fork: it should see the code without your reasoning. Tell it what the change is meant to do, and to read this file and `git diff origin/main...HEAD`. Ask for bugs, broken rules from this file (above all Safety) and missing tests, each with file, line and how it goes wrong. It must not edit files or run real `sbx --cloud` commands.
3. Check each finding against the code yourself. Fix the real ones, run `./check.sh` again and commit. If the fixes change more than a few lines, have the new changes reviewed too.
4. Create the pull request. Tell the user what the review found, and which findings you did not fix and why.

If you push more changes to an open pull request, have those reviewed before you push.

## Git

- Work on a branch and open a pull request against `main`. It is squash-merged, so the PR title becomes the commit: imperative and without a prefix, like "Describe how to build the program".
- Do not credit AI tools in commits or pull requests: no "Co-Authored-By" or "Generated with" lines.

## Release

On an up-to-date `main`: `git tag -a vX.Y.Z -m "..."`, `./check.sh --build`, push the tag, then `gh release create vX.Y.Z dist/*`. Tag first, because the version is built into the programs. Only release when the user asks.
