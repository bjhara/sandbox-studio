// Package spec defines what a sandbox should look like, and checks that a
// request makes sense before any money is spent on it.
package spec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Spec is everything the user can choose about a sandbox. Templates store the
// same structure, minus the name and the repository.
type Spec struct {
	Name      string `json:"name" yaml:"name,omitempty"`
	Size      string `json:"size" yaml:"size"`
	TTL       string `json:"ttl" yaml:"ttl"`
	OnTimeout string `json:"onTimeout" yaml:"onTimeout"`
	// IdleStop is how long nothing may happen before the app stops the sandbox,
	// or "never".
	IdleStop   string    `json:"idleStop" yaml:"idleStop"`
	DetachKeys string    `json:"detachKeys" yaml:"detachKeys"`
	Packages   []Package `json:"packages" yaml:"packages"`
	Repo       Repo      `json:"repo" yaml:"repo"`
	Claude     Claude    `json:"claude" yaml:"claude"`
	Sign       bool      `json:"sign" yaml:"signCommits"`
	Env        []EnvVar  `json:"env" yaml:"env,omitempty"`
	Setup      string    `json:"setup" yaml:"setup,omitempty"`
	Network    Network   `json:"network" yaml:"network,omitempty"`
}

// UnmarshalYAML gives templates saved before IdleStop existed the default.
func (s *Spec) UnmarshalYAML(decode func(any) error) error {
	type plain Spec
	if err := decode((*plain)(s)); err != nil {
		return err
	}
	if s.IdleStop == "" {
		s.IdleStop = Default().IdleStop
	}
	return nil
}

// Never is the IdleStop of a sandbox that is left alone.
const Never = "never"

// Package selects one entry of the catalogue at a version.
type Package struct {
	ID      string `json:"id" yaml:"id"`
	Version string `json:"version" yaml:"version,omitempty"`
}

// Repo modes.
const (
	RepoNone     = "none"
	RepoExisting = "existing"
	RepoNew      = "new"
)

// Repo says which GitHub repository the sandbox works on.
type Repo struct {
	Mode string `json:"mode" yaml:"mode,omitempty"`
	// FullName is owner/name for an existing repo and just a name for a new one.
	FullName    string `json:"fullName" yaml:"-"`
	Branch      string `json:"branch" yaml:"-"`
	Description string `json:"description" yaml:"-"`
	Public      bool   `json:"public" yaml:"public,omitempty"`
	// AgentsMD is written to AGENTS.md in a newly created repository.
	AgentsMD string `json:"agentsMd" yaml:"agentsMd,omitempty"`
}

// UnmarshalYAML also accepts claudeMd, the name used in templates saved by
// version 0.1.0.
func (r *Repo) UnmarshalYAML(decode func(any) error) error {
	type plain Repo
	var old struct {
		ClaudeMD string `yaml:"claudeMd"`
	}
	if err := decode((*plain)(r)); err != nil {
		return err
	}
	if err := decode(&old); err != nil {
		return err
	}
	if r.AgentsMD == "" {
		r.AgentsMD = old.ClaudeMD
	}
	return nil
}

// Permission modes for Claude Code.
const (
	PermBypass = "bypassPermissions"
	PermAuto   = "auto"
	PermEdits  = "acceptEdits"
	PermPlan   = "plan"
	PermAsk    = "default"
)

// Claude holds the Claude Code settings to apply.
type Claude struct {
	Model          string `json:"model" yaml:"model,omitempty"`
	Effort         string `json:"effort" yaml:"effort,omitempty"`
	PermissionMode string `json:"permissionMode" yaml:"permissionMode"`
	// Attribution is false unless the user asks for it.
	Attribution  bool   `json:"attribution" yaml:"attribution"`
	Instructions string `json:"instructions" yaml:"instructions,omitempty"`
	FirstPrompt  string `json:"firstPrompt" yaml:"firstPrompt,omitempty"`
}

// EnvVar is one environment variable.
type EnvVar struct {
	Key   string `json:"key" yaml:"key"`
	Value string `json:"value" yaml:"value"`
}

// Network holds extra outbound rules.
type Network struct {
	Allow []string `json:"allow" yaml:"allow,omitempty"`
	Deny  []string `json:"deny" yaml:"deny,omitempty"`
}

// Size is a machine shape offered by Docker.
type Size struct {
	ID       string `json:"id"`
	CPUs     int    `json:"cpus"`
	MemoryGB int    `json:"memoryGb"`
	Note     string `json:"note"`
}

// PricePerCPUHour is what Docker charges in US dollars for each hour a sandbox
// runs. See https://www.docker.com/pricing, last checked in December 2026.
const PricePerCPUHour = 0.07

// Sizes lists the shapes from smallest to largest. "included" comes with the
// sbx + plan only.
var Sizes = []Size{
	{"included", 0, 0, "One free sandbox with the sbx + plan"},
	{"micro", 1, 2, "Notes and scripts; slow to install large toolchains"},
	{"small", 2, 4, "Good default for most projects"},
	{"medium", 4, 8, "Java, Rust and larger builds"},
	{"large", 8, 16, "Heavy builds and big test suites"},
	{"xl", 16, 32, "The largest size"},
}

// Default is the starting point for a new sandbox.
func Default() Spec {
	return Spec{
		Size:       "small",
		TTL:        "4h",
		OnTimeout:  "stop",
		IdleStop:   "1h",
		DetachKeys: "ctrl-x,ctrl-d",
		Packages:   []Package{},
		Repo:       Repo{Mode: RepoNone},
		Claude:     Claude{PermissionMode: PermBypass},
		Sign:       true,
		Env:        []EnvVar{},
		Network:    Network{Allow: []string{}, Deny: []string{}},
	}
}

var (
	nameRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,61}[A-Za-z0-9]$`)
	repoRE     = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	repoNameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	branchRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	envKeyRE   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	modelRE    = regexp.MustCompile(`^[A-Za-z0-9._-]*(\[1m\])?$`)
	hostRE     = regexp.MustCompile(`^[A-Za-z0-9*.:/_-]+$`)
	keyRE      = regexp.MustCompile(`^(ctrl-[a-z@\[\]\\^_]|[a-z0-9])$`)
)

// Problems maps a form field to what is wrong with it.
type Problems map[string]string

func (p Problems) Error() string {
	parts := make([]string, 0, len(p))
	for _, v := range p {
		parts = append(parts, v)
	}
	slices.Sort(parts)
	return strings.Join(parts, "; ")
}

// Validate checks a complete sandbox request.
func (s Spec) Validate() error {
	p := s.problems()
	if !nameRE.MatchString(s.Name) || strings.EqualFold(s.Name, "default") {
		p["name"] = "Use 2–63 letters, numbers or hyphens, starting and ending with a letter or number"
	}
	switch s.Repo.Mode {
	case RepoNone, "":
	case RepoExisting:
		if !repoRE.MatchString(s.Repo.FullName) {
			p["repo"] = "Choose a repository, written as owner/name"
		}
		if s.Repo.Branch != "" && (!branchRE.MatchString(s.Repo.Branch) || strings.Contains(s.Repo.Branch, "..")) {
			p["branch"] = "That is not a valid branch name"
		}
	case RepoNew:
		if !repoNameRE.MatchString(s.Repo.FullName) || s.Repo.FullName == "." || s.Repo.FullName == ".." {
			p["repo"] = "Use letters, numbers, dots, hyphens or underscores for the repository name"
		}
	default:
		p["repo"] = "Unknown repository choice"
	}
	return p.orNil()
}

// ValidateTemplate checks the parts of a spec that a template stores.
func (s Spec) ValidateTemplate() error { return s.problems().orNil() }

func (p Problems) orNil() error {
	if len(p) == 0 {
		return nil
	}
	return p
}

func (s Spec) problems() Problems {
	p := Problems{}
	if !slices.ContainsFunc(Sizes, func(z Size) bool { return z.ID == s.Size }) {
		p["size"] = "Unknown size"
	}
	if s.TTL != "none" {
		if d, err := time.ParseDuration(s.TTL); err != nil || d < 5*time.Minute {
			p["ttl"] = "Use a lifetime of at least 5 minutes, such as 4h"
		}
	}
	switch s.OnTimeout {
	case "stop", "delete":
	default:
		p["onTimeout"] = "Choose stop or delete"
	}
	if s.IdleStop != Never {
		if d, err := time.ParseDuration(s.IdleStop); err != nil || d < 10*time.Minute {
			p["idleStop"] = "Use at least 10 minutes, such as 1h, or never"
		}
	}
	if s.TTL == "none" && s.OnTimeout == "delete" {
		p["onTimeout"] = "A sandbox without a deadline cannot be deleted by one"
	}
	if err := CheckDetachKeys(s.DetachKeys); err != nil {
		p["detachKeys"] = err.Error()
	}
	switch s.Claude.PermissionMode {
	case PermBypass, PermAuto, PermEdits, PermPlan, PermAsk:
	default:
		p["permissionMode"] = "Unknown permission mode"
	}
	if !modelRE.MatchString(s.Claude.Model) {
		p["model"] = "That is not a valid model name"
	}
	if !slices.Contains([]string{"", "low", "medium", "high", "xhigh", "max"}, s.Claude.Effort) {
		p["effort"] = "Unknown effort level"
	}
	for _, e := range s.Env {
		if !envKeyRE.MatchString(e.Key) {
			p["env"] = fmt.Sprintf("%q is not a valid variable name", e.Key)
		} else if strings.ContainsAny(e.Value, "\r\n\x00") {
			p["env"] = e.Key + " cannot contain line breaks"
		}
	}
	for _, h := range slices.Concat(s.Network.Allow, s.Network.Deny) {
		if !hostRE.MatchString(h) {
			p["network"] = fmt.Sprintf("%q is not a valid host", h)
		}
	}
	return p
}

// CheckDetachKeys validates a Docker-style key sequence such as "ctrl-x,ctrl-d".
func CheckDetachKeys(keys string) error {
	for k := range strings.SplitSeq(keys, ",") {
		if !keyRE.MatchString(k) {
			return fmt.Errorf("write detach keys like ctrl-x,ctrl-d")
		}
	}
	return nil
}

// DetachBytes turns a key sequence into the bytes a terminal would send.
func DetachBytes(keys string) []byte {
	var out []byte
	for k := range strings.SplitSeq(keys, ",") {
		if c, ok := strings.CutPrefix(k, "ctrl-"); ok && len(c) == 1 {
			b := c[0]
			if b >= 'a' && b <= 'z' {
				b -= 'a' - 'A'
			}
			out = append(out, b&0x1f)
		} else {
			out = append(out, k...)
		}
	}
	return out
}
