// Package fake imitates the sbx and gh programs. Tests and the demo mode use it
// to exercise the whole app without an account and without spending money.
package fake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bjhara/sandbox-studio/internal/run"
	"github.com/bjhara/sandbox-studio/internal/script"
)

// Box is a pretend sandbox.
type Box struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Agent     string     `json:"agent"`
	Status    string     `json:"status"`
	CPUs      int        `json:"cpus"`
	MemoryMiB int        `json:"memory_mib"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// TTL is the full time limit. Like Docker, exec starts it over.
	TTL   time.Duration `json:"ttl"`
	Ports []int         `json:"ports,omitempty"`
	// Allow and Deny are the rules of the sandbox itself.
	Allow []string `json:"allow,omitempty"`
	Deny  []string `json:"deny,omitempty"`
	// Removed holds deny rules that are gone but still listed, as they are for
	// some minutes.
	Removed []string  `json:"removed,omitempty"`
	Traffic []Attempt `json:"traffic,omitempty"`
	// StoppedAt is when a sandbox that is stopping gets there.
	StoppedAt time.Time `json:"stoppedAt"`
	// Activity is what the watcher finds. ClaudeAt is when its state began.
	Activity script.Activity `json:"activity"`
	ClaudeAt time.Time       `json:"claudeAt"`
}

// Attempt is a line in the network log of a sandbox.
type Attempt struct {
	Blocked   bool      `json:"isBlocked"`
	SandboxID string    `json:"sandbox_id"`
	Host      string    `json:"host"`
	ProxyType string    `json:"proxy_type"`
	Rule      string    `json:"rule,omitempty"`
	Count     int       `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// Reach pretends that a program in the sandbox contacted a host.
func (b *Box) Reach(host string, blocked bool, at time.Time) {
	b.Traffic = append(b.Traffic, Attempt{Blocked: blocked, SandboxID: b.ID, Host: host, ProxyType: "forward", Count: 3, FirstSeen: at.UTC(), LastSeen: at.UTC()})
}

// State is the pretend cloud account.
type State struct {
	SignedOut       bool                `json:"signedOut"`
	GitHubSignedOut bool                `json:"githubSignedOut"`
	NoSigningScope  bool                `json:"noSigningScope"`
	NetworkMode     string              `json:"networkMode"`
	Secrets         map[string]string   `json:"secrets"`
	SigningKeys     []string            `json:"signingKeys"`
	TokenExpires    time.Time           `json:"tokenExpires"`
	Boxes           []*Box              `json:"boxes"`
	Snapshots       []string            `json:"snapshots"`
	Repos           []map[string]any    `json:"repos"`
	Work            string              `json:"work"`
	Env             map[string][]string `json:"env"`
	Next            int                 `json:"next"`
	// Calls and Scripts record what the app did, for tests to look at.
	Calls   []string `json:"-"`
	Scripts []string `json:"-"`
	// FailScript makes scripts containing this text fail.
	FailScript string `json:"failScript"`
	// FailText replaces the last line of what a failing script says.
	FailText string `json:"-"`
	// Hang makes the next command that contains this text do its work, but
	// never answer, as when the app is closed in the middle of it.
	Hang string `json:"-"`
	// AccountAllow and AccountDeny are the network rules of the account.
	AccountAllow []string `json:"accountAllow,omitempty"`
	AccountDeny  []string `json:"accountDeny,omitempty"`
	// LogDelay is how long it takes before the network log shows something.
	LogDelay time.Duration `json:"-"`
}

// World is a pretend cloud account that programs can be run against. With a
// Path its state lives in a file, so separate processes share it.
type World struct {
	State
	Path string
	// Delay makes scripts take a while, for demos.
	Delay time.Duration

	mu sync.Mutex
	// token is GH_TOKEN for the running command.
	token string
}

// New returns an account where everything is set up.
func New() *World {
	return &World{State: State{
		NetworkMode:  "allow-all",
		TokenExpires: time.Now().Add(90 * 24 * time.Hour),
		Secrets:      map[string]string{"anthropic": "oauth_refresh", "github": "token"},
		Env:          map[string][]string{},
		Work:         `{"repos":[{"path":".","branch":"main","remote":true,"uncommitted":0,"unpushed":0,"stashes":0}],"looseFiles":0}`,
		Repos: []map[string]any{
			{"full_name": "octo/webshop", "description": "The shop", "private": true, "default_branch": "main", "pushed_at": "2026-12-20T10:00:00Z"},
			{"full_name": "octo/dotfiles", "description": "", "private": false, "default_branch": "main", "pushed_at": "2026-11-02T10:00:00Z"},
		},
	}}
}

// Hung reports whether the command that Hang waited for has done its work.
func (w *World) Hung() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Hang == ""
}

func (w *World) load() error {
	if w.Path == "" {
		return nil
	}
	data, err := os.ReadFile(w.Path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &w.State)
}

// Save writes the state to Path.
func (w *World) Save() error {
	if w.Path == "" {
		return nil
	}
	data, err := json.MarshalIndent(w.State, "", "  ")
	if err != nil {
		return err
	}
	tmp := w.Path + "." + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, w.Path)
}

// lock keeps other processes away from Path until the returned function is
// called. Otherwise two commands at once would undo each other's changes.
func (w *World) lock() (unlock func()) {
	if w.Path == "" {
		return func() {}
	}
	name := w.Path + ".lock"
	for {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(name) }
		}
		if !errors.Is(err, os.ErrExist) {
			return func() {}
		}
		// A command that was killed leaves its lock behind.
		if i, err := os.Stat(name); err == nil && time.Since(i.ModTime()) > 5*time.Second {
			_ = os.Remove(name)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// Run implements run.Runner.
func (w *World) Run(ctx context.Context, c run.Cmd) (run.Result, error) {
	if ctx.Err() != nil {
		return run.Result{}, ctx.Err()
	}
	w.mu.Lock()
	var out, errOut strings.Builder
	name := strings.TrimSuffix(filepath.Base(c.Name), ".exe")
	call := name + " " + strings.Join(c.Args, " ")
	w.Calls = append(w.Calls, call)
	if w.Hang != "" && strings.Contains(call+c.Stdin, w.Hang) {
		w.Hang = ""
		w.exec(name, c.Args, c.Stdin, &out, &errOut)
		w.mu.Unlock()
		<-ctx.Done()
		return run.Result{}, ctx.Err()
	}
	defer w.mu.Unlock()
	w.token = ""
	for _, e := range c.Env {
		if v, ok := strings.CutPrefix(e, "GH_TOKEN="); ok {
			w.token = v
		}
	}
	code := w.exec(name, c.Args, c.Stdin, &out, &errOut)
	if c.OnLine != nil {
		for l := range strings.Lines(errOut.String() + out.String()) {
			c.OnLine(strings.TrimRight(l, "\n"))
		}
	}
	return run.Result{Stdout: out.String(), Stderr: errOut.String(), Code: code}, nil
}

// Main runs one command the way a real program would.
func (w *World) Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var input string
	if slices.Contains(args, "-s") || slices.Contains(args, "set") {
		data, _ := io.ReadAll(stdin)
		input = string(data)
	}
	defer w.lock()()
	if err := w.load(); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	w.token = os.Getenv("GH_TOKEN")
	code := w.exec(args[0], args[1:], input, stdout, stderr)
	if err := w.Save(); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return code
}

func (w *World) exec(name string, args []string, stdin string, out, errOut io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(errOut, "error: "+format+"\n", a...)
		return 1
	}
	switch name {
	case "git":
		return 1 // no configuration on this computer
	case "gh":
		return w.gh(args, out, errOut)
	}
	if len(args) > 0 && args[0] == "--cloud" {
		args = args[1:]
	}
	fmt.Fprintln(errOut, "WARN: analytics: failed to get machine ID: no machine-id found")
	if w.SignedOut {
		return fail("not signed in to Docker\n  try: sbx login")
	}
	flag := func(name string) string {
		if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	printJSON := func(v any) int { return emit(out, v) }
	last := args[len(args)-1]
	for _, b := range w.Boxes {
		if b.Status == "stopping" && !time.Now().Before(b.StoppedAt) {
			b.Status = "stopped"
		}
	}

	switch strings.Join(args[:min(2, len(args))], " ") {
	case "ls --format":
		boxes := w.Boxes
		if boxes == nil {
			boxes = []*Box{}
		}
		return printJSON(boxes)
	case "policy ls":
		mode, allow, deny := w.NetworkMode, w.AccountAllow, w.AccountDeny
		if args[2] != "--format" {
			b := w.box(args[2])
			if b == nil {
				return fail("sandbox '%s' not found", args[2])
			}
			mode, allow, deny = w.policy(b)
		}
		return printJSON(map[string]any{"mode": mode, "allow_networks": allow, "deny_networks": deny, "http": []string{}})
	case "policy log":
		b := w.box(args[2])
		if b == nil {
			return fail("sandbox '%s' not found", args[2])
		}
		lists := map[bool][]Attempt{true: {}, false: {}}
		for _, a := range b.Traffic {
			if w.LogDelay == 0 || time.Since(a.LastSeen) > w.LogDelay {
				lists[a.Blocked] = append(lists[a.Blocked], a)
			}
		}
		return printJSON(map[string]any{"updated_at": time.Now().UTC(), "allowed": lists[false], "blocked": lists[true]})
	case "policy allow":
		b := w.box(flag("--sandbox"))
		if b == nil {
			return fail("sandbox '%s' not found", flag("--sandbox"))
		}
		if len(b.Allow)+len(b.Deny) == 0 {
			return fail("cloud network policy %q: this account's network policy is in Docker governance, where this sandbox's own rules can only be set when it is created; manage your policies at https://app.docker.com", b.ID)
		}
		b.Allow = append(b.Allow, last)
		return 0
	case "policy rm":
		b, rule := w.box(flag("--sandbox")), flag("--resource")
		if b == nil {
			return fail("sandbox '%s' not found", flag("--sandbox"))
		}
		if !slices.Contains(args, "--force") {
			return fail("stdin is not a terminal; run the command in an interactive terminal to confirm removal")
		}
		if !slices.Contains(b.Allow, rule) && !slices.Contains(b.Deny, rule) {
			return fail("no allow or deny rule matches %s", rule)
		}
		same := func(h string) bool { return h == rule }
		b.Allow, b.Deny = slices.DeleteFunc(b.Allow, same), slices.DeleteFunc(b.Deny, same)
		return 0
	case "secret ls":
		list := []map[string]string{}
		for _, k := range []string{"anthropic", "github"} {
			if t, ok := w.Secrets[k]; ok {
				list = append(list, map[string]string{"scope": "global", "name": k, "secret_type": t})
			}
		}
		return printJSON(map[string]any{"secrets": list})
	case "secret set":
		if stdin == "" && !slices.Contains(args, "--oauth") {
			return fail("empty secret")
		}
		w.Secrets[args[2]] = "token"
		return 0
	case "template save":
		if w.box(args[2]) == nil {
			return fail("sandbox '%s' not found", args[2])
		}
		w.Snapshots = append(w.Snapshots, args[3])
		fmt.Fprintln(errOut, "Snapshot complete (71 MiB).")
		return 0
	case "template rm":
		i := slices.Index(w.Snapshots, last)
		if i < 0 {
			return fail("template '%s' not found", last)
		}
		w.Snapshots = slices.Delete(w.Snapshots, i, i+1)
		return 0
	case "port ls":
		b := w.box(args[2])
		if b == nil {
			return fail("sandbox '%s' not found", args[2])
		}
		list := []map[string]any{}
		for _, p := range b.Ports {
			list = append(list, map[string]any{"sandbox_port": p, "url": fmt.Sprintf("https://%d-%s.example.test", p, b.Name)})
		}
		return printJSON(list)
	case "port publish", "port unpublish":
		b := w.box(args[2])
		if b == nil {
			return fail("sandbox '%s' not found", args[2])
		}
		p, _ := strconv.Atoi(last)
		b.Ports = slices.DeleteFunc(b.Ports, func(x int) bool { return x == p })
		if args[1] == "publish" {
			b.Ports = append(b.Ports, p)
		}
		return 0
	}

	switch args[0] {
	case "create":
		n := flag("--name")
		if w.box(n) != nil {
			return fail(`create cloud sandbox: sandbox with name "%s" already exists`, n)
		}
		if flag("--type") == "included" {
			return fail("create cloud sandbox: included_grant_unavailable: The account does not have an available grant")
		}
		if t := flag("--template"); t != "" && !slices.Contains(w.Snapshots, t) {
			return fail("template '%s' not found", t)
		}
		w.Next++
		b := &Box{ID: fmt.Sprintf("sbx_%04d", w.Next), Name: n, Agent: "claude", Status: "running", CPUs: 2, MemoryMiB: 4096, CreatedAt: time.Now().UTC(),
			Activity: script.Activity{Claude: script.ClaudeReady, Typed: -1}, ClaudeAt: time.Now()}
		if d, err := time.ParseDuration(flag("--ttl")); err == nil {
			t := b.CreatedAt.Add(d)
			b.ExpiresAt, b.TTL = &t, d
		}
		for i, a := range args {
			switch a {
			case "--allow-network":
				b.Allow = append(b.Allow, args[i+1])
			case "--deny-network":
				b.Deny = append(b.Deny, args[i+1])
				b.Reach(strings.ReplaceAll(args[i+1], "*", "www"), true, time.Now())
			}
		}
		b.Reach("api.anthropic.com:443", false, time.Now())
		if f := flag("--env-file"); f != "" {
			data, err := os.ReadFile(f)
			if err != nil {
				return fail("%v", err)
			}
			w.Env[b.ID] = strings.Split(strings.TrimSpace(string(data)), "\n")
		}
		w.Boxes = append(w.Boxes, b)
		fmt.Fprintf(errOut, "  ✓ Created sandbox claude/%s (%s)\n", n, b.ID)
		fmt.Fprintln(out, b.ID)
		return 0
	case "exec":
		i := 1
		for i < len(args) && strings.HasPrefix(args[i], "-") {
			i++
		}
		b := w.box(args[i])
		if b == nil {
			fail("sandbox '%s' not found", args[i])
			return 125
		}
		if b.Status == "stopping" {
			return fail("sandbox '%s' is stopping; retry once it stops", b.ID)
		}
		b.Status = "running"
		if t := time.Now().UTC().Add(b.TTL); b.ExpiresAt != nil && t.After(*b.ExpiresAt) {
			b.ExpiresAt = &t
		}
		if stdin == script.Probe {
			a := b.Activity
			a.Age = int(time.Since(b.ClaudeAt).Seconds())
			return emit(out, a)
		}
		if stdin == script.Knock {
			b.Reach(script.KnockHost+":443", false, time.Now())
			fmt.Fprintln(out, time.Now().UTC().Format(time.RFC3339))
			return 0
		}
		w.Scripts = append(w.Scripts, stdin)
		return w.script(stdin, out)
	case "stop", "ttl", "rm":
		b := w.box(last)
		if b == nil {
			return fail("sandbox '%s' not found", last)
		}
		if b.Status == "stopping" {
			return fail("sandbox '%s' is stopping; retry once it stops", b.ID)
		}
		switch args[0] {
		case "stop":
			b.Status, b.StoppedAt = "stopping", time.Now().Add(15*w.Delay)
			if w.Delay == 0 {
				b.Status = "stopped"
			}
		case "rm":
			w.Boxes = slices.DeleteFunc(w.Boxes, func(x *Box) bool { return x == b })
		case "ttl":
			d, err := time.ParseDuration(strings.TrimPrefix(args[1], "+"))
			if err != nil || b.ExpiresAt == nil {
				return fail("cannot extend")
			}
			t := b.ExpiresAt.Add(d)
			b.ExpiresAt = &t
		}
		return 0
	}
	return fail("the fake does not know %q", strings.Join(args, " "))
}

func (w *World) script(body string, out io.Writer) int {
	time.Sleep(w.Delay)
	if w.FailScript != "" && strings.Contains(body, w.FailScript) {
		if w.FailText != "" {
			fmt.Fprintln(out, w.FailText)
			return 1
		}
		fmt.Fprintln(out, "✗ Something failed:")
		fmt.Fprintln(out, "    details about it")
		return 1
	}
	switch {
	case strings.Contains(body, `"looseFiles"`):
		fmt.Fprintln(out, w.Work)
	case strings.Contains(body, "claude auth status"):
		fmt.Fprint(out, "✓ Claude is logged in\n✓ Claude attribution is off\n✓ Commits are signed\n")
		if strings.Contains(body, "push --dry-run") {
			fmt.Fprintln(out, "✓ Can push")
		}
	case strings.Contains(body, "job() {"):
		for l := range strings.Lines(body) {
			if _, rest, ok := strings.Cut(l, "job '"); ok {
				title, _, _ := strings.Cut(rest, "'")
				fmt.Fprintf(out, "✓ %s (3s)\n", title)
			}
		}
	}
	return 0
}

// SetClaude changes what Claude is doing in a sandbox.
func (w *World) SetClaude(ref, state string) error {
	defer w.lock()()
	if err := w.load(); err != nil {
		return err
	}
	b := w.box(ref)
	if b == nil {
		return fmt.Errorf("no sandbox %s", ref)
	}
	b.Activity.Claude, b.ClaudeAt = state, time.Now()
	return w.Save()
}

// policy returns the rules that apply in a sandbox. Its own rules replace what
// the account allows, as Docker does it.
func (w *World) policy(b *Box) (mode string, allow, deny []string) {
	deny = slices.Concat(b.Deny, b.Removed, w.AccountDeny)
	switch {
	case len(b.Allow)+len(b.Deny) == 0:
		return w.NetworkMode, w.AccountAllow, deny
	case slices.Contains(b.Allow, "**"):
		return "allow-all", b.Allow, deny
	}
	return "deny-all", b.Allow, deny
}

func (w *World) box(ref string) *Box {
	for _, b := range w.Boxes {
		if b.ID == ref || b.Name == ref {
			return b
		}
	}
	return nil
}

func (w *World) gh(args []string, out, errOut io.Writer) int {
	if w.GitHubSignedOut {
		fmt.Fprintln(errOut, "To get started with GitHub CLI, please run:  gh auth login")
		return 4
	}
	value := func(key string) string {
		for _, a := range args {
			if v, ok := strings.CutPrefix(a, key+"="); ok {
				return v
			}
		}
		return ""
	}
	if args[0] == "auth" {
		fmt.Fprintln(out, "gho_fake")
		return 0
	}
	if args[1] == "-i" {
		// GitHub knows every token but this one.
		if strings.HasSuffix(w.token, "_wrong") {
			fmt.Fprint(out, "HTTP/2.0 401 Unauthorized\r\n\r\n{}")
			fmt.Fprintln(errOut, "gh: Bad credentials (HTTP 401)")
			return 1
		}
		fmt.Fprintf(out, "HTTP/2.0 200 OK\r\nGithub-Authentication-Token-Expiration: %s\r\n\r\n", w.TokenExpires.UTC().Format("2006-01-02 15:04:05 MST"))
		args = slices.Delete(slices.Clone(args), 1, 2)
	}
	p, _, _ := strings.Cut(args[1], "?")
	post := slices.Contains(args, "POST")
	switch {
	case p == "user":
		return emit(out, map[string]any{"id": 583231, "login": "octo", "name": "Octo Cat"})
	case p == "user/repos" && !post:
		return emit(out, w.Repos)
	case p == "user/repos":
		full := "octo/" + value("name")
		if slices.ContainsFunc(w.Repos, func(r map[string]any) bool { return r["full_name"] == full }) {
			fmt.Fprintln(errOut, "gh: name already exists on this account (HTTP 422)")
			return 1
		}
		r := map[string]any{"full_name": full, "description": value("description"), "private": value("private") == "true", "default_branch": "main", "pushed_at": time.Now().UTC(), "created_at": time.Now().UTC()}
		w.Repos = append([]map[string]any{r}, w.Repos...)
		return emit(out, r)
	case strings.HasPrefix(p, "repos/") && strings.Count(p, "/") == 2:
		if i := slices.IndexFunc(w.Repos, func(r map[string]any) bool { return "repos/"+r["full_name"].(string) == p }); i >= 0 {
			return emit(out, w.Repos[i])
		}
	case strings.HasSuffix(p, "/branches"):
		return emit(out, []map[string]string{{"name": "main"}, {"name": "feature/cart"}})
	case p == "user/ssh_signing_keys":
		if w.NoSigningScope {
			fmt.Fprintln(errOut, `gh: This API operation needs the "admin:ssh_signing_key" scope.`)
			return 1
		}
		w.SigningKeys = append(w.SigningKeys, value("key"))
		return emit(out, map[string]string{})
	case strings.HasSuffix(p, "/ssh_signing_keys"):
		keys := []map[string]string{}
		for _, k := range w.SigningKeys {
			keys = append(keys, map[string]string{"key": k})
		}
		return emit(out, keys)
	}
	fmt.Fprintln(errOut, "gh: Not Found (HTTP 404)")
	return 1
}

func emit(out io.Writer, v any) int {
	_ = json.NewEncoder(out).Encode(v)
	return 0
}
