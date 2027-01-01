# Sandbox Studio

A local web page for starting Docker cloud sandboxes with Claude Code. Pick a template, choose a repository, press Launch.

It makes sure, every time, that:

- you are logged in to Docker, Claude and GitHub before anything is created
- Claude does not credit itself in commits and pull requests (a setting, off by default)
- commits have your name and are signed
- Claude reads the repository's `AGENTS.md`, which it otherwise skips in Docker's sandboxes

![A finished launch](docs/launch.png)

You can choose size, lifetime, detach keys, packages with versions, an existing or new GitHub repository, Claude's model, permissions and instructions, a first task, environment variables, setup commands and network rules. Everything except the name and the repository can be saved as a template.

![Claude in the browser](docs/sandbox.png)

## Install on Windows

You need Windows 11 on an Intel or AMD processor.

1. Install the two programs it uses, then open a new terminal:

   ```powershell
   winget install -h Docker.sbx
   winget install GitHub.cli
   ```

2. Get `sandbox-studio.exe`, either from the [latest release](../../releases/latest) if it is attached there or by [building it yourself](#build-it-yourself), and run it. Your browser opens, and an icon appears in the system tray, next to the clock. Windows may hide it under the arrow there. Click it to open the page again, or right-click it for the log and to quit. Quitting asks first if a launch is running.

   The program is not code signed, so Windows may warn about it the first time.

3. The start page lists what is left to set up, with a button for each:

   | | What the button does | By hand |
   |---|---|---|
   | Docker | Signs in | `sbx login` |
   | Claude | Stores your subscription login for all sandboxes | `sbx --cloud secret set anthropic --oauth` |
   | GitHub | Signs in | `gh auth login` |
   | GitHub in sandboxes | Stores your `gh` login for all sandboxes | |
   | Signed commits | Adds a signing key made for this app to your GitHub account | see below |

## GitHub in sandboxes

**Settings** lets you choose what sandboxes can reach on GitHub:

- **Only the repositories you choose.** The page opens GitHub's form for a fine-grained token with the right permissions filled in. You pick the repositories and paste the token. This is the safer choice, because programs in a sandbox can use the access.
- **Everything your GitHub login can reach.** This uses the login of `gh` on your computer.

Either way the token is stored with Docker, and the app keeps no copy. With a limited token, a repository that the app creates must be added to the token before the first push. The launch stops there and tells you, and continues when you try again. Fine-grained tokens cannot push to repositories where you are an outside collaborator, or to other people's public repositories.

## Signed commits

The app makes its own SSH key, 3072-bit RSA, the first time it needs one. If there already is a key, it is kept, whatever its type. The key can only sign. It gives no access to your repositories, but it is copied into each sandbox that signs commits, so a program there could sign as you.

Adding it to GitHub needs a permission that `gh` does not ask for by default. The button takes you through it. By hand:

```console
gh auth refresh -h github.com -s admin:ssh_signing_key
```

or paste the public key from **Settings** on [GitHub's key page](https://github.com/settings/ssh/new) with the type **Signing key**. GitHub only shows a commit as verified if its email address belongs to your account.

## Leaving and coming back

Press the detach keys (Ctrl+X, Ctrl+D unless you change them) to leave Claude working. Closing the browser tab does the same. Each sandbox page has the command for attaching from your own terminal, an SSH address and a VS Code link. The commands can also be copied from the list on the start page, and the one for attaching from the launch page when the launch is finished.

When the time is up, a sandbox stops and keeps its files, unless you chose to delete it. The app sees to that while it is running. If you close it, Docker takes over, but Docker counts the full time again from the last time something was connected to the sandbox. Stop and Delete look for work that is not pushed first.

## If a launch is interrupted

You can close the app, or lose it, in the middle of a launch. Start it again and the launch is on the start page, with a button that continues from the step where it stopped. It does not create a second sandbox. The list marks sandboxes whose launch never finished, so you know that packages or settings may be missing. If Claude has not been given its first task yet, the sandbox page waits with opening Claude, because the task would be lost.

What the launch still has to do is kept in the app's folder until it is finished, but not the values of environment variables. If they are still needed, you type them again.

## What Claude is doing

The list shows if Claude is working, done or needs an answer, and the browser tab counts the sandboxes that need you. Tick **Notify me** above the list to get a notification as well. It arrives while the page is open, also in a background tab.

This works for sandboxes made with version 0.2 or later. The app looks into running sandboxes every 15 seconds, and never into stopped ones.

## Cost

Docker charges $0.07 per CPU and hour while a sandbox runs, also when nothing happens in it, and nothing for running it while it is stopped. The app shows this price for each size and for what is running now. It was last checked in December 2026, so see [Docker's price list](https://www.docker.com/pricing) for what applies to you.

A sandbox that is idle for an hour is stopped. You can choose another time, or never, for each sandbox and template. It is idle when neither Claude nor its subagents are working, nobody is typing in a terminal, no editor is connected and the machine has little to do. A web server that you only look at in the browser does not count as use. The page warns 20 minutes ahead and has a button to keep it running.

This only works while Sandbox Studio is running on your computer. Otherwise the sandbox runs until its time is up. Sandboxes made with version 0.1 are never stopped for being idle.

## Blocked hosts

If your Docker account blocks hosts by default, or the sandbox has rules of its own, the sandbox page lists what was blocked under **Network**, with a button to allow a host for that sandbox. New attempts show up after a minute or two, and it can take five minutes before a change works. If a pattern such as `*.example.com` blocks the host, the app asks before it removes the whole pattern, because Docker has no exceptions to a rule that blocks. Rules in your Docker account that block a host can only be changed at Docker. If the packages, the repository or your setup commands fail during a launch, the error names the hosts that were blocked. The app waits up to a minute and a half for Docker's log to find them.

Docker only lets the rules of a sandbox be changed if it was created with at least one. The app sees to that if your account blocks hosts by default. Otherwise, and for sandboxes made earlier or elsewhere, you may have to create a new sandbox.

## Prebuilt templates

**Prebuild** on the Templates page installs a template's packages in a temporary sandbox and saves the result with Docker. New sandboxes from that template then skip the installation. If you change the template's packages, the image is ignored until you rebuild it.

## Linux and Raspberry Pi

`sbx` supports Ubuntu 24.04 or later, on Intel, AMD and 64-bit Arm. On a Raspberry Pi, use 64-bit Ubuntu and `sandbox-studio-linux-arm64`. This has not been tried on a real Pi yet.

```console
curl -fsSL https://get.docker.com | sudo REPO_ONLY=1 sh
sudo apt install docker-sbx gh
install -Dm755 sandbox-studio-linux-arm64 ~/.local/bin/sandbox-studio
```

To keep it running, save this as `~/.config/systemd/user/sandbox-studio.service`:

```ini
[Unit]
Description=Sandbox Studio

[Service]
ExecStart=%h/.local/bin/sandbox-studio --no-browser
Restart=on-failure

[Install]
WantedBy=default.target
```

```console
systemctl --user enable --now sandbox-studio
loginctl enable-linger
journalctl --user -u sandbox-studio     # shows the link to open
```

The app only accepts connections from the computer it runs on, because whoever can open it can use your logins. To reach it from another computer, use an SSH tunnel and open the same link there:

```console
ssh -L 7391:127.0.0.1:7391 you@raspberrypi
```

Log in with the commands in the table above, over SSH. A login page that wants to return to a local address needs a browser on the Pi or a tunnel for that port too.

## Files

Settings, templates (one YAML file each) and the signing key are in `%AppData%\sandbox-studio` on Windows and `~/.config/sandbox-studio` on Linux. Use `--data` for another folder and `--port` for another port. Environment variables in a template are stored as plain text. `launches.json` holds launches that can be continued, without the values of their variables.

If something goes wrong, look in `sandbox-studio.log` in the same folder, or open it from **Settings**. It holds no tokens, tasks or variable values, but it does name your sandboxes and repositories.

## Build it yourself

You need [Git](https://git-scm.com/), [Go](https://go.dev/dl/) 1.26 or later and [Node.js](https://nodejs.org/) 24 or later. On Windows:

```powershell
winget install Git.Git
winget install GoLang.Go
winget install OpenJS.NodeJS.LTS
```

Open a new terminal, then:

```powershell
gh repo clone bjhara/sandbox-studio
cd sandbox-studio
npm --prefix web ci
npm --prefix web run build
go build -ldflags "-H windowsgui" -o sandbox-studio.exe .
.\sandbox-studio.exe
```

If PowerShell refuses to run `npm`, write `npm.cmd` instead. Build the page before the program, because `go build` puts the finished page inside it. Without `-H windowsgui` the program works too, but keeps a terminal window open.

On Linux the steps are the same, but build with `go build -o sandbox-studio .` and start it with `./sandbox-studio`. To build for a Raspberry Pi on another Linux computer, use `GOOS=linux GOARCH=arm64 go build -o sandbox-studio-linux-arm64 .`

`./check.sh --build` runs every check and then builds all the programs into `dist/`. It needs bash and `./setup.sh` to have been run once.

## Development

Go with a Svelte page that is built into the program. The scripts need bash.

```console
./setup.sh                  # once: dependencies and the browser for the tests
./check.sh                  # every check; there is no hosted CI
./check.sh --build          # also writes programs to dist/
web/e2e/start.sh 7391       # try it with a simulated account: http://127.0.0.1:7391/?token=demo
cd web && npm run dev       # page with live reload, uses the app on port 7391
```

[AGENTS.md](AGENTS.md) describes the code, its conventions and how to work on it, for people as well as coding agents.

## License

Copyright © 2026 Hampus ([bjhara](https://github.com/bjhara))

Sandbox Studio is free software under the [GNU General Public License, version 3](LICENSE). It comes without any warranty.
