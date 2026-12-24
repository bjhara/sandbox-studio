// Package launch turns a spec into a running sandbox, one visible step at a
// time.
package launch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/gh"
	"github.com/bjhara/sandbox-studio/internal/run"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/script"
	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/store"
)

// Step and launch states.
const (
	Waiting = "waiting"
	Running = "running"
	Done    = "done"
	Warning = "warning" // finished, but something is missing
	Failed  = "failed"
)

const maxLines = 400

// Step is one stage of a launch.
type Step struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Error     string    `json:"error"`
	Lines     []string  `json:"lines"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`

	run func(context.Context, func(string)) error
	// soft steps leave a usable sandbox behind when they fail.
	soft bool
}

// Launch is one attempt to create a sandbox or prebuild a template.
type Launch struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // "sandbox" or "prebuild"
	Name      string    `json:"name"`
	SandboxID string    `json:"sandboxId"`
	Repo      string    `json:"repo"`
	Status    string    `json:"status"`
	Steps     []*Step   `json:"steps"`
	StartedAt time.Time `json:"startedAt"`

	mu     sync.Mutex
	cancel context.CancelFunc
}

// Engine runs launches.
type Engine struct {
	Sbx   *sbx.Client
	GH    *gh.Client
	Store *store.Store
	Run   run.Runner
	Log   *slog.Logger // may be nil
	// Prompt opens a Claude session with a first message and leaves it running.
	Prompt func(ctx context.Context, sandboxID, detachKeys, prompt string) error

	mu       sync.Mutex
	launches []*Launch
}

// Fingerprint identifies what a snapshot contains.
func Fingerprint(s spec.Spec) (string, error) {
	entries, err := catalog.Resolve(s.Packages)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintln(h, "v1", s.Size)
	for _, e := range entries {
		fmt.Fprintln(h, e.ID, e.Default)
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// Start validates a request and begins launching it.
func (e *Engine) Start(s spec.Spec, templateID string) (*Launch, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	entries, err := catalog.Resolve(s.Packages)
	if err != nil {
		return nil, spec.Problems{"packages": err.Error()}
	}
	templateName, snapshot := "", ""
	if templateID != "" {
		t, err := e.Store.Template(templateID)
		if err == nil {
			templateName = t.Name
			if fp, err := Fingerprint(s); err == nil && t.Prebuilt != nil && t.Prebuilt.Fingerprint == fp {
				snapshot = t.Prebuilt.Snapshot
			}
		}
	}

	l := &Launch{Kind: "sandbox", Name: s.Name}
	repo := ""
	if s.Repo.Mode == spec.RepoExisting {
		repo = s.Repo.FullName
		l.Repo = repo
	}
	usesGitHub := s.Repo.Mode == spec.RepoExisting || s.Repo.Mode == spec.RepoNew

	add := func(id, title string, soft bool, f func(context.Context, func(string)) error) {
		l.Steps = append(l.Steps, &Step{ID: id, Title: title, Status: Waiting, Lines: []string{}, run: f, soft: soft})
	}
	// Asked when needed, since the user may change it before trying again.
	limited := func() bool { a, err := e.Store.Access(); return err == nil && a.Limited }
	inSandbox := func(id, title string, soft bool, text func(context.Context) (string, error)) {
		add(id, title, soft, func(ctx context.Context, log func(string)) error {
			body, err := text(ctx)
			if err != nil {
				return err
			}
			_, err = e.Sbx.Script(ctx, l.sandbox(), body, log)
			if err = shorten(err); err != nil && id == "repo" && ctx.Err() == nil && limited() {
				return fmt.Errorf("%w. Your GitHub token for sandboxes may not include %s. Add the repository to the token on https://github.com/settings/personal-access-tokens and try again", err, repo)
			}
			return err
		})
	}

	add("logins", "Check your logins", false, func(ctx context.Context, log func(string)) error {
		return e.preflight(ctx, s, usesGitHub, l.sandbox() == "", log)
	})
	if s.Repo.Mode == spec.RepoNew {
		add("newrepo", "Create the GitHub repository", false, func(ctx context.Context, log func(string)) error {
			if repo != "" {
				return nil
			}
			r, err := e.GH.CreateRepo(ctx, s.Repo.FullName, s.Repo.Description, !s.Repo.Public)
			if err != nil {
				return err
			}
			repo = r.FullName
			l.set(func() { l.Repo = repo })
			log("Created https://github.com/" + repo)
			return nil
		})
	}
	add("create", "Create the sandbox", false, func(ctx context.Context, log func(string)) error {
		if l.sandbox() != "" {
			return nil
		}
		opts := sbx.CreateOptions{
			Name: s.Name, Size: s.Size, TTL: s.TTL, OnTimeout: s.OnTimeout, Snapshot: snapshot,
			Allow: slices.Clone(s.Network.Allow), Deny: s.Network.Deny,
		}
		if s.TTL == "none" {
			opts.OnTimeout = ""
		}
		for _, v := range s.Env {
			opts.Env = append(opts.Env, v.Key+"="+v.Value)
		}
		// Installers need their hosts opened when the account blocks by default.
		if mode, err := e.Sbx.NetworkMode(ctx); err == nil && mode != "allow-all" {
			log("Your account blocks unknown hosts, so the hosts your packages need are allowed")
			opts.Allow = append(opts.Allow, catalog.Hosts(entries)...)
		}
		id, err := e.Sbx.Create(ctx, opts, log)
		var ce *sbx.Error
		if snapshot != "" && errors.As(err, &ce) && ce.Code != 0 && !strings.Contains(ce.Message, "already exists") {
			log("The prebuilt image did not work, so everything is installed from scratch: " + ce.Message)
			snapshot, opts.Snapshot = "", ""
			id, err = e.Sbx.Create(ctx, opts, log)
		}
		if err != nil {
			return err
		}
		l.set(func() { l.SandboxID = id })
		var deadline time.Time
		if d, err := time.ParseDuration(s.TTL); err == nil {
			deadline = time.Now().Add(d).UTC().Truncate(time.Second)
		}
		return e.Store.Remember(id, &store.Memory{DetachKeys: s.DetachKeys, Repo: repo, Template: templateName, OnTimeout: s.OnTimeout, IdleStop: s.IdleStop, Size: s.Size, Deadline: deadline})
	})
	inSandbox("claude", "Apply your Claude settings", false, func(context.Context) (string, error) {
		return script.Claude(s, entries), nil
	})
	inSandbox("git", "Set up git and signing", false, func(ctx context.Context) (string, error) {
		id, err := e.identity(ctx, s.Sign)
		return script.Git(id), err
	})
	if len(entries) > 0 {
		title := "Install " + summary(entries)
		inSandbox("packages", title, true, func(context.Context) (string, error) {
			if snapshot != "" {
				return "echo 'Already in the prebuilt image'\n" + script.StartServices, nil
			}
			return script.Packages(entries), nil
		})
	}
	switch s.Repo.Mode {
	case spec.RepoExisting:
		inSandbox("repo", "Clone "+s.Repo.FullName, false, func(context.Context) (string, error) {
			return script.Clone(repo, s.Repo.Branch), nil
		})
	case spec.RepoNew:
		inSandbox("repo", "Fill the new repository", false, func(context.Context) (string, error) {
			return script.InitRepo(repo, s.Repo.Description, s.Repo.AgentsMD, entries), nil
		})
	}
	if strings.TrimSpace(s.Setup) != "" {
		inSandbox("setup", "Run your setup commands", true, func(context.Context) (string, error) {
			return script.Setup(s.Setup), nil
		})
	}
	inSandbox("check", "Check that everything works", true, func(context.Context) (string, error) {
		return script.Check(s, repo, limited()), nil
	})
	if p := strings.TrimSpace(s.Claude.FirstPrompt); p != "" {
		add("prompt", "Give Claude its first task", true, func(ctx context.Context, _ func(string)) error {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			return e.Prompt(ctx, l.sandbox(), s.DetachKeys, p)
		})
	}
	e.begin(l)
	return l, nil
}

// Prebuild installs a template's packages once and saves the result as a cloud
// snapshot. No repository, keys or variables are included.
func (e *Engine) Prebuild(templateID string) (*Launch, error) {
	t, err := e.Store.Template(templateID)
	if err != nil {
		return nil, err
	}
	entries, err := catalog.Resolve(t.Spec.Packages)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, errors.New("this template has no packages, so there is nothing to prebuild")
	}
	if t.Spec.Size == "included" {
		return nil, errors.New("the included size cannot be prebuilt; choose a paid size for the template")
	}
	fp, err := Fingerprint(t.Spec)
	if err != nil {
		return nil, err
	}
	suffix := randomID()[:6]
	snapshot := "studio-" + trim(t.ID, 40) + "-" + suffix
	l := &Launch{Kind: "prebuild", Name: t.Name}
	add := func(id, title string, f func(context.Context, func(string)) error) {
		l.Steps = append(l.Steps, &Step{ID: id, Title: title, Status: Waiting, Lines: []string{}, run: f})
	}
	add("create", "Create a temporary sandbox", func(ctx context.Context, log func(string)) error {
		if l.sandbox() != "" {
			return nil
		}
		opts := sbx.CreateOptions{Name: "studio-build-" + suffix, Size: t.Spec.Size, TTL: "1h", OnTimeout: "delete"}
		if mode, err := e.Sbx.NetworkMode(ctx); err == nil && mode != "allow-all" {
			opts.Allow = catalog.Hosts(entries)
		}
		id, err := e.Sbx.Create(ctx, opts, log)
		if err == nil {
			l.set(func() { l.SandboxID = id })
		}
		return err
	})
	add("packages", "Install "+summary(entries), func(ctx context.Context, log func(string)) error {
		_, err := e.Sbx.Script(ctx, l.sandbox(), script.Packages(entries), log)
		return shorten(err)
	})
	add("save", "Save it as a prebuilt image", func(ctx context.Context, log func(string)) error {
		if err := e.Sbx.SaveSnapshot(ctx, l.sandbox(), snapshot, "Sandbox Studio template: "+t.Name, log); err != nil {
			return err
		}
		// The template may have been edited in the meantime.
		current, err := e.Store.Template(templateID)
		if err != nil {
			return err
		}
		old := current.Prebuilt
		current.Prebuilt = &store.Prebuilt{Snapshot: snapshot, Fingerprint: fp, BuiltAt: time.Now().UTC().Truncate(time.Second)}
		if _, err := e.Store.SaveTemplate(current); err != nil {
			return err
		}
		if old != nil {
			if err := e.Sbx.RemoveSnapshot(ctx, old.Snapshot); err != nil {
				log("The previous image could not be removed: " + err.Error())
			}
		}
		return nil
	})
	add("clean", "Remove the temporary sandbox", func(ctx context.Context, _ func(string)) error {
		return e.Sbx.Remove(ctx, l.sandbox())
	})
	e.begin(l)
	return l, nil
}

func (e *Engine) preflight(ctx context.Context, s spec.Spec, github, fresh bool, log func(string)) error {
	secrets, err := e.Sbx.Secrets(ctx)
	if errors.Is(err, sbx.ErrSignedOut) {
		return errors.New("you are not signed in to Docker. Fix this under Logins, then try again")
	}
	if err != nil {
		return err
	}
	has := func(name string) bool {
		return slices.ContainsFunc(secrets, func(x sbx.Secret) bool { return x.Name == name })
	}
	if !has("anthropic") {
		return errors.New("your Claude login is not stored yet. Fix this under Logins, then try again")
	}
	log("✓ Claude login is stored")
	if github {
		if !has("github") {
			return errors.New("sandboxes have no GitHub access yet. Fix this under Logins, then try again")
		}
		if a, err := e.Store.Access(); err == nil && a.Expired() {
			return errors.New("the GitHub token for sandboxes has expired. Make a new one under Logins, then try again")
		}
		log("✓ GitHub access is stored")
	}
	if fresh {
		all, err := e.Sbx.List(ctx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(all, func(x sbx.Sandbox) bool { return strings.EqualFold(x.Name, s.Name) }) {
			return fmt.Errorf("you already have a sandbox named %s. Choose another name", s.Name)
		}
	}
	return nil
}

// Identity works out who commits are made by: the app's settings first, then
// this computer's git configuration, then the GitHub account.
func (e *Engine) Identity(ctx context.Context) (name, email string, err error) {
	set, err := e.Store.Settings()
	if err != nil {
		return "", "", err
	}
	name, email = set.GitName, set.GitEmail
	local := func(key string) string {
		res, err := e.Run.Run(ctx, run.Cmd{Name: "git", Args: []string{"config", "--global", key}})
		if err != nil || res.Code != 0 {
			return ""
		}
		return strings.TrimSpace(res.Stdout)
	}
	if name == "" {
		name = local("user.name")
	}
	if email == "" {
		email = local("user.email")
	}
	if name != "" && email != "" {
		return name, email, nil
	}
	me, err := e.GH.Me(ctx)
	if err != nil {
		return "", "", fmt.Errorf("no git name and email found, and GitHub could not be asked: %w", err)
	}
	if name == "" {
		if name = me.Name; name == "" {
			name = me.Login
		}
	}
	if email == "" {
		email = me.NoReplyEmail()
	}
	return name, email, nil
}

func (e *Engine) identity(ctx context.Context, sign bool) (script.Identity, error) {
	name, email, err := e.Identity(ctx)
	if err != nil {
		return script.Identity{}, err
	}
	id := script.Identity{Name: name, Email: email}
	if sign {
		id.SigningKey, id.SigningPub, err = e.Store.SigningKey()
	}
	return id, err
}

func (e *Engine) begin(l *Launch) {
	l.ID = randomID()
	l.StartedAt = time.Now()
	e.mu.Lock()
	e.launches = append(e.launches, l)
	if len(e.launches) > 30 {
		e.launches = slices.DeleteFunc(e.launches, func(x *Launch) bool {
			return x != l && x != e.launches[len(e.launches)-1] && x.status() != Running && time.Since(x.StartedAt) > time.Hour
		})
	}
	e.mu.Unlock()
	e.start(l, 0)
}

func (e *Engine) start(l *Launch, from int) {
	ctx, cancel := context.WithCancel(context.Background())
	l.set(func() {
		l.Status, l.cancel = Running, cancel
		for _, s := range l.Steps[from:] {
			s.Status, s.Error, s.Lines = Waiting, "", []string{}
			s.StartedAt, s.EndedAt = time.Time{}, time.Time{}
		}
	})
	go func() {
		defer cancel()
		result := Done
		for _, s := range l.Steps[from:] {
			l.set(func() { s.Status, s.StartedAt = Running, time.Now() })
			err := s.run(ctx, func(line string) {
				l.set(func() {
					if len(s.Lines) >= maxLines {
						s.Lines = s.Lines[1:]
					}
					s.Lines = append(s.Lines, line)
				})
			})
			status := Done
			if err != nil {
				status = Failed
				if s.soft && ctx.Err() == nil {
					status, result = Warning, Warning
				}
				if ctx.Err() != nil {
					err = errors.New("cancelled")
				}
			}
			e.logStep(l, s, status, err)
			l.set(func() {
				s.Status, s.EndedAt = status, time.Now()
				if err != nil {
					s.Error = err.Error()
				}
			})
			if status == Failed {
				result = Failed
				break
			}
		}
		l.set(func() { l.Status = result })
	}()
}

func (e *Engine) logStep(l *Launch, s *Step, status string, err error) {
	if e.Log == nil {
		return
	}
	attrs := []any{"launch", l.ID, "name", l.Name, "step", s.ID, "status", status}
	switch {
	case err == nil:
		e.Log.Info("step", attrs...)
	case s.ID == "setup":
		// The user's own commands may print secrets.
		e.Log.Warn("step", attrs...)
	default:
		e.Log.Warn("step", append(attrs, "error", err)...)
	}
}

// Get returns a snapshot of one launch.
func (e *Engine) Get(id string) (*Launch, bool) {
	l := e.find(id)
	if l == nil {
		return nil, false
	}
	return l.copy(), true
}

// List returns all launches since the app started, newest first.
func (e *Engine) List() []*Launch {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*Launch, 0, len(e.launches))
	for _, l := range slices.Backward(e.launches) {
		out = append(out, l.copy())
	}
	return out
}

// Retry continues from the first step that did not succeed.
func (e *Engine) Retry(id string) error {
	l := e.find(id)
	if l == nil {
		return errors.New("that launch is no longer known")
	}
	if l.status() == Running {
		return errors.New("that launch is still running")
	}
	i := slices.IndexFunc(l.copy().Steps, func(s *Step) bool { return s.Status != Done })
	if i < 0 {
		return errors.New("there is nothing to retry")
	}
	e.start(l, i)
	return nil
}

// Cancel stops a running launch. A sandbox that exists by then is kept.
func (e *Engine) Cancel(id string) {
	if l := e.find(id); l != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.cancel != nil {
			l.cancel()
		}
	}
}

// Launching reports whether a sandbox is still being prepared.
func (e *Engine) Launching(sandboxID string) bool {
	return slices.ContainsFunc(e.List(), func(l *Launch) bool { return l.Status == Running && l.SandboxID == sandboxID })
}

// Busy reports whether anything is running.
func (e *Engine) Busy() bool {
	return slices.ContainsFunc(e.List(), func(l *Launch) bool { return l.Status == Running })
}

func (e *Engine) find(id string) *Launch {
	e.mu.Lock()
	defer e.mu.Unlock()
	if i := slices.IndexFunc(e.launches, func(l *Launch) bool { return l.ID == id }); i >= 0 {
		return e.launches[i]
	}
	return nil
}

func (l *Launch) set(f func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f()
}

func (l *Launch) sandbox() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.SandboxID
}

func (l *Launch) status() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Status
}

func (l *Launch) copy() *Launch {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := &Launch{
		ID: l.ID, Kind: l.Kind, Name: l.Name, SandboxID: l.SandboxID, Repo: l.Repo,
		Status: l.Status, StartedAt: l.StartedAt, Steps: make([]*Step, len(l.Steps)),
	}
	for i, s := range l.Steps {
		c := *s
		c.Lines = slices.Clone(s.Lines)
		out.Steps[i] = &c
	}
	return out
}

func summary(entries []catalog.Entry) string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Label()
	}
	if len(names) > 3 {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:2], ", "), len(names)-2)
	}
	return strings.Join(names, ", ")
}

// shorten keeps the last lines of a script's error. The full output is already
// in the step's log.
func shorten(err error) error {
	var se *sbx.Error
	if !errors.As(err, &se) {
		return err
	}
	lines := strings.Split(strings.TrimSpace(se.Message), "\n")
	var bad []string
	for _, l := range lines {
		if strings.HasPrefix(l, "✗ ") {
			bad = append(bad, strings.TrimSuffix(strings.TrimPrefix(l, "✗ "), ":"))
		}
	}
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, ". "))
	}
	return errors.New(lines[len(lines)-1])
}

func trim(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.Trim(s, "-")
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
