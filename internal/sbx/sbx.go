// Package sbx wraps the Docker Sandboxes CLI. Every call goes to the cloud.
package sbx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/run"
)

// Client drives the sbx program.
type Client struct {
	Run run.Runner
	// Program is the name or path of the CLI. Empty means "sbx".
	Program string
}

// Sandbox is one cloud sandbox as reported by the CLI.
type Sandbox struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Agent     string    `json:"agent"`
	Status    string    `json:"status"`
	CPUs      int       `json:"cpus"`
	MemoryMiB int       `json:"memory_mib"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Port is one published port.
type Port struct {
	Port int    `json:"sandbox_port"`
	URL  string `json:"url"`
}

// Secret is the metadata of a stored credential. The value is never readable.
type Secret struct {
	Name string `json:"name"`
	Type string `json:"secret_type"`
}

// Snapshot is a saved cloud template.
type Snapshot struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	SizeBytes int64     `json:"total_size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// Error is a failed CLI call with the CLI's own explanation.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrSignedOut means the CLI has no Docker session.
var ErrSignedOut = errors.New("sbx is not signed in to Docker")

func (c *Client) program() string {
	if c.Program != "" {
		return c.Program
	}
	return "sbx"
}

// Command returns the full command line for a cloud call.
func (c *Client) Command(args ...string) (string, []string) {
	return c.program(), append([]string{"--cloud"}, args...)
}

func (c *Client) call(ctx context.Context, cmd run.Cmd, args ...string) (run.Result, error) {
	cmd.Name, cmd.Args = c.Command(args...)
	if online := cmd.OnLine; online != nil {
		cmd.OnLine = func(l string) {
			if l = Clean(l); l != "" {
				online(l)
			}
		}
	}
	return c.Run.Run(ctx, cmd)
}

func (c *Client) ok(ctx context.Context, args ...string) (string, error) {
	res, err := c.call(ctx, run.Cmd{}, args...)
	if err != nil {
		return "", err
	}
	return res.Stdout, asError(res)
}

func (c *Client) json(ctx context.Context, into any, args ...string) error {
	out, err := c.ok(ctx, append(args, "--format", "json")...)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(out), into); err != nil {
		return fmt.Errorf("could not understand the answer from sbx: %w", err)
	}
	return nil
}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

// Clean strips terminal colours and the CLI's harmless telemetry warning.
func Clean(line string) string {
	line = strings.TrimSpace(ansiRE.ReplaceAllString(line, ""))
	if strings.HasPrefix(line, "WARN: analytics") || strings.HasPrefix(line, `info: "claude" now ships as a kit`) {
		return ""
	}
	return line
}

func asError(res run.Result) error {
	if res.Code == 0 {
		return nil
	}
	var msg []string
	for l := range strings.Lines(res.Stderr + "\n" + res.Stdout) {
		if l = Clean(l); l != "" {
			msg = append(msg, l)
		}
	}
	text := strings.Join(msg, "\n")
	if i := strings.Index(text, "error: "); i >= 0 {
		text = text[i+len("error: "):]
	}
	if strings.Contains(text, "not signed in") {
		return ErrSignedOut
	}
	if strings.Contains(text, "included_grant_unavailable") {
		text = "Your Docker plan has no included sandbox available. Choose a paid size instead."
	}
	if text == "" {
		text = fmt.Sprintf("sbx stopped with exit code %d", res.Code)
	}
	return &Error{Code: res.Code, Message: text}
}

// List returns every cloud sandbox on the account.
func (c *Client) List(ctx context.Context) ([]Sandbox, error) {
	var out []Sandbox
	return out, c.json(ctx, &out, "ls")
}

// CreateOptions are the choices that can only be made at creation.
type CreateOptions struct {
	Name, Size, TTL, OnTimeout string
	// Snapshot creates from a saved template instead of the Claude kit. It
	// brings its own size.
	Snapshot    string
	Env         []string
	Allow, Deny []string
}

var idRE = regexp.MustCompile(`\bsbx_[0-9a-z]+\b`)

// Create makes a new sandbox and returns its ID.
func (c *Client) Create(ctx context.Context, o CreateOptions, onLine func(string)) (string, error) {
	args := []string{"create", "--no-input", "--no-progress", "--name", o.Name, "--ttl", o.TTL}
	if o.OnTimeout != "" {
		args = append(args, "--on-timeout", o.OnTimeout)
	}
	if o.Snapshot != "" {
		args = append(args, "--template", o.Snapshot)
	} else {
		args = append(args, "--type", o.Size)
	}
	for _, h := range o.Allow {
		args = append(args, "--allow-network", h)
	}
	for _, h := range o.Deny {
		args = append(args, "--deny-network", h)
	}
	// Values go through a private file so they never show up in process lists.
	if len(o.Env) > 0 {
		path, cleanup, err := privateFile(strings.Join(o.Env, "\n") + "\n")
		if err != nil {
			return "", err
		}
		defer cleanup()
		args = append(args, "--env-file", path)
	}
	if o.Snapshot == "" {
		args = append(args, "claude")
	}
	res, err := c.call(ctx, run.Cmd{OnLine: onLine}, args...)
	if err != nil {
		return "", err
	}
	if err := asError(res); err != nil {
		return "", err
	}
	id := idRE.FindString(res.Stdout + "\n" + res.Stderr)
	if id == "" {
		return "", errors.New("sbx created the sandbox but did not report its ID")
	}
	return id, nil
}

func privateFile(content string) (string, func(), error) {
	f, err := os.CreateTemp("", "sandbox-studio-*.env")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, werr := f.WriteString(content)
	if err := errors.Join(werr, f.Close()); err != nil {
		cleanup()
		return "", nil, err
	}
	return f.Name(), cleanup, nil
}

// Script runs a bash script inside a sandbox, starting it first if needed. The
// script travels over standard input, so nothing in it reaches a command line.
func (c *Client) Script(ctx context.Context, sandbox, script string, onLine func(string)) (string, error) {
	res, err := c.call(ctx, run.Cmd{Stdin: script, OnLine: onLine}, "exec", "-i", sandbox, "bash", "-s")
	if err != nil {
		return "", err
	}
	return res.Stdout, asError(res)
}

// Look runs a script that only reads, many times over, so it is kept out of the
// log unless it fails.
func (c *Client) Look(ctx context.Context, sandbox, script string) (string, error) {
	res, err := c.call(ctx, run.Cmd{Stdin: script, Quiet: true}, "exec", "-i", sandbox, "bash", "-s")
	if err != nil {
		return "", err
	}
	return res.Stdout, asError(res)
}

// Stop pauses a sandbox, keeping its files.
func (c *Client) Stop(ctx context.Context, sandbox string) error {
	_, err := c.ok(ctx, "stop", sandbox)
	return err
}

// Remove deletes a sandbox and everything in it.
func (c *Client) Remove(ctx context.Context, sandbox string) error {
	_, err := c.ok(ctx, "rm", "--force", sandbox)
	return err
}

// Extend adds time to a sandbox's deadline.
func (c *Client) Extend(ctx context.Context, sandbox string, d time.Duration) error {
	_, err := c.ok(ctx, "ttl", "+"+d.String(), sandbox)
	return err
}

// Ports lists published ports.
func (c *Client) Ports(ctx context.Context, sandbox string) ([]Port, error) {
	out := []Port{}
	return out, c.json(ctx, &out, "port", "ls", sandbox)
}

// Publish exposes a port on a public URL.
func (c *Client) Publish(ctx context.Context, sandbox string, port int) error {
	_, err := c.ok(ctx, "port", "publish", sandbox, fmt.Sprint(port))
	return err
}

// Unpublish removes a public URL.
func (c *Client) Unpublish(ctx context.Context, sandbox string, port int) error {
	_, err := c.ok(ctx, "port", "unpublish", sandbox, fmt.Sprint(port))
	return err
}

// Secrets lists the account-wide stored credentials.
func (c *Client) Secrets(ctx context.Context) ([]Secret, error) {
	var out struct {
		Secrets []Secret `json:"secrets"`
	}
	return out.Secrets, c.json(ctx, &out, "secret", "ls", "--global")
}

// SetSecret stores a credential in Docker's cloud store.
func (c *Client) SetSecret(ctx context.Context, service, value string) error {
	res, err := c.call(ctx, run.Cmd{Stdin: value}, "secret", "set", service)
	if err != nil {
		return err
	}
	return asError(res)
}

// Snapshots lists saved cloud templates.
func (c *Client) Snapshots(ctx context.Context) ([]Snapshot, error) {
	var out []Snapshot
	return out, c.json(ctx, &out, "template", "ls")
}

// SaveSnapshot captures a sandbox's disk as a reusable template.
func (c *Client) SaveSnapshot(ctx context.Context, sandbox, name, description string, onLine func(string)) error {
	res, err := c.call(ctx, run.Cmd{OnLine: onLine}, "template", "save", sandbox, name, "--description", description)
	if err != nil {
		return err
	}
	return asError(res)
}

// RemoveSnapshot deletes a saved template.
func (c *Client) RemoveSnapshot(ctx context.Context, name string) error {
	_, err := c.ok(ctx, "template", "rm", "--force", name)
	return err
}

// Attempt is a host that something in a sandbox tried to reach.
type Attempt struct {
	Host     string    `json:"host"`
	Count    int       `json:"count"`
	LastSeen time.Time `json:"last_seen"`
	// Rule and Reason say why it was allowed or blocked, if Docker knows.
	Rule   string `json:"rule"`
	Reason string `json:"reason"`
}

// Traffic is what the network rules allowed and blocked.
type Traffic struct {
	Allowed []Attempt `json:"allowed"`
	Blocked []Attempt `json:"blocked"`
}

// Traffic returns the hosts a sandbox tried to reach, the latest first. The page
// asks often, so it is kept out of the log unless it fails.
func (c *Client) Traffic(ctx context.Context, sandbox string) (Traffic, error) {
	var out Traffic
	res, err := c.call(ctx, run.Cmd{Quiet: true}, "policy", "log", sandbox, "--limit", "100", "--format", "json")
	if err != nil {
		return out, err
	}
	if err := asError(res); err != nil {
		return out, err
	}
	if strings.TrimSpace(res.Stdout) != "" {
		if err := json.Unmarshal([]byte(res.Stdout), &out); err != nil {
			return out, fmt.Errorf("could not understand the network log from sbx: %w", err)
		}
	}
	out.Allowed, out.Blocked = perHost(out.Allowed), perHost(out.Blocked)
	return out, nil
}

// perHost adds up the entries of a host, which can have one for each rule.
func perHost(list []Attempt) []Attempt {
	out := []Attempt{}
	for _, a := range list {
		i := slices.IndexFunc(out, func(x Attempt) bool { return x.Host == a.Host })
		if i < 0 {
			out = append(out, a)
			continue
		}
		total := out[i].Count + a.Count
		if a.LastSeen.After(out[i].LastSeen) {
			out[i] = a
		}
		out[i].Count = total
	}
	slices.SortStableFunc(out, func(a, b Attempt) int { return b.LastSeen.Compare(a.LastSeen) })
	return out
}

// Policy is a set of network rules. A deny rule wins over an allow rule.
type Policy struct {
	// Mode is what happens to other hosts: "allow-all" or "deny-all".
	Mode  string   `json:"mode"`
	Allow []string `json:"allow_networks"`
	Deny  []string `json:"deny_networks"`
}

// Open reports whether nothing at all is blocked.
func (p Policy) Open() bool { return p.Mode == "allow-all" && len(p.Deny) == 0 }

// Policy returns the rules of a running sandbox, or those of the account if
// sandbox is empty.
func (c *Client) Policy(ctx context.Context, sandbox string) (Policy, error) {
	args := []string{"policy", "ls"}
	if sandbox != "" {
		args = append(args, sandbox)
	}
	var out Policy
	return out, c.json(ctx, &out, args...)
}

// Allow opens a host for one sandbox and removes the rules of the sandbox that
// deny it, since a deny rule always wins. It takes a few minutes to have effect.
//
// A rule with a pattern denies other hosts as well, and there are no exceptions
// to it. So they are only removed if the user agreed to all of them. If not,
// nothing is changed and the patterns are returned.
func (c *Client) Allow(ctx context.Context, sandbox, host string, agreed []string) ([]string, error) {
	account, err := c.Policy(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, rule := range account.Deny {
		if covers(rule, host) {
			return nil, fmt.Errorf("the rule %s blocks %s. It belongs to your Docker account, where you can change it on https://app.docker.com", rule, host)
		}
	}
	p, err := c.Policy(ctx, sandbox)
	if err != nil {
		return nil, err
	}
	var rules, patterns []string
	ask := false
	for _, rule := range slices.Compact(slices.Sorted(slices.Values(p.Deny))) {
		if !covers(rule, host) {
			continue
		}
		rules = append(rules, rule)
		if strings.ContainsAny(rule, "*/") {
			patterns = append(patterns, rule)
			ask = ask || !slices.Contains(agreed, rule)
		}
	}
	if ask {
		return patterns, nil
	}
	allow := func() error {
		_, err := c.ok(ctx, "policy", "allow", "network", "--sandbox", sandbox, host)
		return err
	}
	if err := allow(); err != nil {
		return nil, err
	}
	for _, rule := range rules {
		_, err := c.ok(ctx, "policy", "rm", "network", "--sandbox", sandbox, "--resource", rule, "--force")
		// A rule is listed for some minutes after it was removed.
		if err != nil && !strings.Contains(err.Error(), "no allow or deny rule matches") {
			return nil, fmt.Errorf("the rule %s still blocks %s, and could not be removed: %w", rule, host, err)
		}
		if rule == host {
			// That removed the new rule as well.
			if err := allow(); err != nil {
				return nil, err
			}
		}
	}
	return nil, nil
}

// covers reports whether a network rule applies to a host. In a rule, * stands
// for one part of a name and ** for one or more, but **.example.com also covers
// example.com. Without a port it applies to all of them.
func covers(rule, host string) bool {
	split := func(s string) (name, port string) {
		if name, port, err := net.SplitHostPort(s); err == nil {
			return strings.ToLower(name), port
		}
		return strings.ToLower(strings.Trim(s, "[]")), ""
	}
	pattern, only := split(rule)
	name, port := split(host)
	if port == "" {
		port = "443" // as sbx does
	}
	if only != "" && only != port {
		return false
	}
	if pattern == name {
		return true
	}
	if network, err := netip.ParsePrefix(pattern); err == nil {
		addr, err := netip.ParseAddr(name)
		return err == nil && network.Contains(addr)
	}
	expr := strings.NewReplacer(`\*\*`, `.+`, `\*`, `[^.]+`).Replace(regexp.QuoteMeta(pattern))
	if below, ok := strings.CutPrefix(expr, `.+\.`); ok {
		expr = `(.+\.)?` + below
	}
	ok, err := regexp.MatchString("^"+expr+"$", name)
	return err == nil && ok
}
