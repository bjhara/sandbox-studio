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
	// once steps are not repeated after they have succeeded.
	once bool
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
	// Interrupted means that the app was closed before the launch was finished.
	Interrupted bool `json:"interrupted"`
	// Needs names variables whose values have to be typed again, because they
	// are not kept on disk.
	Needs []string `json:"needs"`

	mu     sync.Mutex
	cancel context.CancelFunc
	req    *store.Request
	// tried is when the app asked Docker or GitHub to create something and did
	// not hear how it went. It may exist by now.
	tried time.Time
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
	// allowed is when the user opened a host for a sandbox, by both names.
	allowed map[string]time.Time

	// saving is held while the launches are written to disk.
	saving sync.Mutex
	closed bool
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
	req := &store.Request{Spec: s, Template: templateID}
	if templateID != "" {
		t, err := e.Store.Template(templateID)
		if err == nil {
			req.TemplateName = t.Name
			if fp, err := Fingerprint(s); err == nil && t.Prebuilt != nil && t.Prebuilt.Fingerprint == fp {
				req.Snapshot = t.Prebuilt.Snapshot
			}
		}
	}
	l := &Launch{Kind: "sandbox", Name: s.Name, req: req}
	if s.Repo.Mode == spec.RepoExisting {
		l.Repo = s.Repo.FullName
	}
	if err := e.plan(l); err != nil {
		return nil, err
	}
	e.begin(l)
	return l, nil
}

// plan fills in the steps of a launch from its request. The steps keep what they
// find out in the launch, so that it can continue after a restart.
func (e *Engine) plan(l *Launch) error {
	entries, err := catalog.Resolve(l.req.Spec.Packages)
	if err != nil {
		return spec.Problems{"packages": err.Error()}
	}
	l.Steps = nil
	if l.Kind == "prebuild" {
		e.planPrebuild(l, entries)
	} else {
		e.planSandbox(l, entries)
	}
	return nil
}

func (e *Engine) planSandbox(l *Launch, entries []catalog.Entry) {
	s := l.req.Spec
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
			started := time.Now()
			_, err = e.Sbx.Script(ctx, l.sandbox(), body, log)
			if err = shorten(err); err != nil && id == "repo" && ctx.Err() == nil && limited() {
				err = fmt.Errorf("%w. Your GitHub token for sandboxes may not include %s. Add the repository to the token on https://github.com/settings/personal-access-tokens and try again", err, l.repo())
			}
			if id == "packages" || id == "repo" || id == "setup" {
				err = e.explain(ctx, l.sandbox(), started, err, log)
			}
			return err
		})
	}

	add("logins", "Check your logins", false, func(ctx context.Context, log func(string)) error {
		return e.preflight(ctx, s, usesGitHub, l.sandbox() == "", log)
	})
	if s.Repo.Mode == spec.RepoNew {
		add("newrepo", "Create the GitHub repository", false, func(ctx context.Context, log func(string)) error {
			if l.repo() != "" {
				return nil
			}
			r, err := e.createRepo(ctx, l, s.Repo)
			if err != nil {
				return err
			}
			l.set(func() { l.Repo, l.tried = r.FullName, time.Time{} })
			log("Created https://github.com/" + r.FullName)
			return nil
		})
	}
	add("create", "Create the sandbox", false, func(ctx context.Context, log func(string)) error {
		known, err := e.Store.Memories()
		if err != nil {
			return err
		}
		id := l.sandbox()
		// Without a deadline here, the app takes over the one that Docker has.
		var deadline time.Time
		if id == "" {
			if id, err = e.leftover(ctx, l, s.Name, known); err != nil {
				return err
			}
			if id != "" {
				log("The sandbox was already created")
			}
		}
		if id == "" {
			if id, err = e.createSandbox(ctx, l, entries, log); err != nil {
				return err
			}
			if d, err := time.ParseDuration(s.TTL); err == nil {
				deadline = time.Now().Add(d).UTC().Truncate(time.Second)
			}
		}
		e.created(l, id)
		if _, ok := known[id]; ok {
			return nil
		}
		return e.Store.Remember(id, &store.Memory{DetachKeys: s.DetachKeys, Repo: l.repo(), Template: l.req.TemplateName, OnTimeout: s.OnTimeout, IdleStop: s.IdleStop, Size: s.Size, Deadline: deadline})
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
			if l.snapshot() != "" {
				return "echo 'Already in the prebuilt image'\n" + script.StartServices, nil
			}
			return script.Packages(entries), nil
		})
	}
	switch s.Repo.Mode {
	case spec.RepoExisting:
		inSandbox("repo", "Clone "+s.Repo.FullName, false, func(context.Context) (string, error) {
			return script.Clone(l.repo(), s.Repo.Branch), nil
		})
	case spec.RepoNew:
		inSandbox("repo", "Fill the new repository", false, func(context.Context) (string, error) {
			return script.InitRepo(l.repo(), s.Repo.Description, s.Repo.AgentsMD, entries), nil
		})
	}
	if strings.TrimSpace(s.Setup) != "" {
		inSandbox("setup", "Run your setup commands", true, func(context.Context) (string, error) {
			return script.Setup(s.Setup), nil
		})
	}
	inSandbox("check", "Check that everything works", true, func(context.Context) (string, error) {
		return script.Check(s, l.repo(), limited()), nil
	})
	if p := strings.TrimSpace(s.Claude.FirstPrompt); p != "" {
		add("prompt", "Give Claude its first task", true, func(ctx context.Context, _ func(string)) error {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			return e.Prompt(ctx, l.sandbox(), s.DetachKeys, p)
		})
		l.Steps[len(l.Steps)-1].once = true
	}
}

// createRepo makes the new repository, or finds the one that an earlier attempt
// made without hearing about it.
func (e *Engine) createRepo(ctx context.Context, l *Launch, want spec.Repo) (gh.Repo, error) {
	if tried := l.triedAt(); !tried.IsZero() {
		me, err := e.GH.Me(ctx)
		if err != nil {
			return gh.Repo{}, err
		}
		if r, err := e.GH.Repo(ctx, me.Login+"/"+want.FullName); err == nil && r.CreatedAt.After(tried.Add(-clockError)) {
			return r, nil
		}
	}
	e.trying(l)
	r, err := e.GH.CreateRepo(ctx, want.FullName, want.Description, !want.Public)
	var refused *gh.Error
	if errors.As(err, &refused) && ctx.Err() == nil {
		l.set(func() { l.tried = time.Time{} })
	}
	return r, err
}

func (e *Engine) createSandbox(ctx context.Context, l *Launch, entries []catalog.Entry, log func(string)) (string, error) {
	s := l.spec()
	opts := sbx.CreateOptions{
		Name: s.Name, Size: s.Size, TTL: s.TTL, OnTimeout: s.OnTimeout, Snapshot: l.snapshot(),
		Allow: slices.Clone(s.Network.Allow), Deny: s.Network.Deny,
	}
	if s.TTL == "none" {
		opts.OnTimeout = ""
	}
	for _, v := range s.Env {
		opts.Env = append(opts.Env, v.Key+"="+v.Value)
	}
	if err := e.rules(ctx, &opts, entries, log); err != nil {
		return "", err
	}
	id, err := e.create(ctx, l, opts, log)
	var ce *sbx.Error
	if opts.Snapshot != "" && errors.As(err, &ce) && ce.Code != 0 && !strings.Contains(ce.Message, "already exists") {
		log("The prebuilt image did not work, so everything is installed from scratch: " + ce.Message)
		l.set(func() { l.req.Snapshot = "" })
		opts.Snapshot = ""
		id, err = e.create(ctx, l, opts, log)
	}
	return id, err
}

// clockError is how much the clocks of this computer and the cloud may differ.
const clockError = 2 * time.Minute

// create asks Docker for a sandbox. If the answer never arrives, the launch
// remembers that the sandbox may exist.
func (e *Engine) create(ctx context.Context, l *Launch, o sbx.CreateOptions, log func(string)) (string, error) {
	e.trying(l)
	id, err := e.Sbx.Create(ctx, o, log)
	var refused *sbx.Error
	if errors.As(err, &refused) && ctx.Err() == nil && !strings.Contains(refused.Message, "already exists") {
		l.set(func() { l.tried = time.Time{} })
	}
	return id, err
}

// leftover finds a sandbox that an earlier attempt made without hearing about
// it. The name was free before that attempt, so nobody else made it.
func (e *Engine) leftover(ctx context.Context, l *Launch, name string, known map[string]store.Memory) (string, error) {
	tried := l.triedAt()
	if tried.IsZero() {
		return "", nil
	}
	all, err := e.Sbx.List(ctx)
	if err != nil {
		return "", err
	}
	for _, b := range all {
		if _, ours := known[b.ID]; !ours && madeBy(b, name, tried) {
			return b.ID, nil
		}
	}
	return "", nil
}

// madeBy reports whether a sandbox that the app does not know yet comes from an
// attempt at that time.
func madeBy(b sbx.Sandbox, name string, tried time.Time) bool {
	return !tried.IsZero() && strings.EqualFold(b.Name, name) && b.CreatedAt.After(tried.Add(-clockError))
}

// trying notes that something is about to be created. It is saved first, since
// the app can be closed at any moment.
func (e *Engine) trying(l *Launch) {
	l.set(func() {
		if l.tried.IsZero() {
			l.tried = time.Now()
		}
	})
	e.save()
}

func (e *Engine) created(l *Launch, id string) {
	l.set(func() { l.SandboxID, l.tried, l.Needs = id, time.Time{}, nil })
	e.save()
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
	suffix := randomID()[:6]
	want := t.Spec
	want.Name, want.Env = "studio-build-"+suffix, nil
	l := &Launch{Kind: "prebuild", Name: t.Name, req: &store.Request{
		Spec: want, Template: templateID, TemplateName: t.Name, Snapshot: "studio-" + trim(t.ID, 40) + "-" + suffix,
	}}
	if err := e.plan(l); err != nil {
		return nil, err
	}
	e.begin(l)
	return l, nil
}

func (e *Engine) planPrebuild(l *Launch, entries []catalog.Entry) {
	req := *l.req
	add := func(id, title string, f func(context.Context, func(string)) error) {
		l.Steps = append(l.Steps, &Step{ID: id, Title: title, Status: Waiting, Lines: []string{}, run: f})
	}
	add("create", "Create a temporary sandbox", func(ctx context.Context, log func(string)) error {
		if l.sandbox() != "" {
			return nil
		}
		id, err := e.leftover(ctx, l, req.Spec.Name, nil)
		if err != nil {
			return err
		}
		if id == "" {
			opts := sbx.CreateOptions{Name: req.Spec.Name, Size: req.Spec.Size, TTL: "1h", OnTimeout: "delete"}
			if err := e.rules(ctx, &opts, entries, log); err != nil {
				return err
			}
			if id, err = e.create(ctx, l, opts, log); err != nil {
				return err
			}
		}
		e.created(l, id)
		return nil
	})
	add("packages", "Install "+summary(entries), func(ctx context.Context, log func(string)) error {
		started := time.Now()
		_, err := e.Sbx.Script(ctx, l.sandbox(), script.Packages(entries), log)
		return e.explain(ctx, l.sandbox(), started, shorten(err), log)
	})
	add("save", "Save it as a prebuilt image", func(ctx context.Context, log func(string)) error {
		if !l.triedAt().IsZero() {
			// An earlier attempt may have saved it, or a part of it.
			_ = e.Sbx.RemoveSnapshot(ctx, req.Snapshot)
		}
		e.trying(l)
		if err := e.Sbx.SaveSnapshot(ctx, l.sandbox(), req.Snapshot, "Sandbox Studio template: "+req.TemplateName, log); err != nil {
			return err
		}
		fp, err := Fingerprint(req.Spec)
		if err != nil {
			return err
		}
		// The template may have been edited in the meantime.
		current, err := e.Store.Template(req.Template)
		if err != nil {
			return err
		}
		old := current.Prebuilt
		current.Prebuilt = &store.Prebuilt{Snapshot: req.Snapshot, Fingerprint: fp, BuiltAt: time.Now().UTC().Truncate(time.Second)}
		if _, err := e.Store.SaveTemplate(current); err != nil {
			return err
		}
		if old != nil && old.Snapshot != req.Snapshot {
			if err := e.Sbx.RemoveSnapshot(ctx, old.Snapshot); err != nil {
				log("The previous image could not be removed: " + err.Error())
			}
		}
		return nil
	})
	add("clean", "Remove the temporary sandbox", func(ctx context.Context, _ func(string)) error {
		err := e.Sbx.Remove(ctx, l.sandbox())
		if err != nil && strings.Contains(err.Error(), "not found") {
			return nil // its time was up
		}
		return err
	})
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
	e.launches = append(slices.DeleteFunc(e.launches, old), l)
	e.mu.Unlock()
	e.start(l, 0)
}

// old reports whether a launch has been kept long enough. One that did not
// finish stays longer, because its sandbox may still be used.
func old(l *Launch) bool {
	limit := 30 * 24 * time.Hour
	if l.status() == Done {
		limit = 24 * time.Hour
	}
	return l.status() != Running && time.Since(l.StartedAt) > limit
}

// start runs a launch from one of its steps, unless it is running already.
func (e *Engine) start(l *Launch, from int) bool {
	ctx, cancel := context.WithCancel(context.Background())
	busy := false
	l.set(func() {
		if busy = l.Status == Running; busy {
			return
		}
		l.Status, l.Interrupted, l.cancel = Running, false, cancel
		for _, s := range l.Steps[from:] {
			if s.once && s.Status == Done {
				continue
			}
			s.Status, s.Error, s.Lines = Waiting, "", []string{}
			s.StartedAt, s.EndedAt = time.Time{}, time.Time{}
		}
	})
	if busy {
		cancel()
		return false
	}
	go func() {
		defer cancel()
		result := Done
		for _, s := range l.Steps[from:] {
			if s.once && s.Status == Done {
				continue
			}
			l.set(func() { s.Status, s.StartedAt = Running, time.Now() })
			e.save()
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
		e.save()
	}()
	return true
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

// List returns the launches that are still kept, newest first.
func (e *Engine) List() []*Launch {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*Launch, 0, len(e.launches))
	for _, l := range slices.Backward(e.launches) {
		out = append(out, l.copy())
	}
	return out
}

// Retry continues from the first step that did not succeed. The values are for
// the variables in Needs.
func (e *Engine) Retry(ctx context.Context, id string, values map[string]string) error {
	l := e.find(id)
	if l == nil {
		return errors.New("that launch is no longer known")
	}
	now := l.copy()
	if now.Status == Running {
		return errors.New("that launch is still running")
	}
	i := slices.IndexFunc(now.Steps, func(s *Step) bool { return s.Status != Done })
	if i < 0 {
		return errors.New("there is nothing to retry")
	}
	if now.Steps[i].run == nil {
		return errors.New("this launch cannot continue, because its packages are no longer available. Launch a new sandbox")
	}
	if len(now.Needs) > 0 {
		if err := l.fill(values); err != nil {
			return err
		}
	}
	if now.SandboxID != "" && e.gone(ctx, now.SandboxID) {
		if l.Kind != "prebuild" {
			return errors.New("this sandbox no longer exists. Launch a new one")
		}
		// The temporary sandbox only lives for an hour.
		if now.Steps[i].ID != "clean" {
			l.set(func() { l.SandboxID = "" })
			i = 0
		}
	}
	if !e.start(l, i) {
		return errors.New("that launch is still running")
	}
	return nil
}

func (e *Engine) gone(ctx context.Context, sandboxID string) bool {
	all, err := e.Sbx.List(ctx)
	return err == nil && !slices.ContainsFunc(all, func(b sbx.Sandbox) bool { return b.ID == sandboxID })
}

// fill puts back the values that were not kept on disk.
func (l *Launch) fill(values map[string]string) error {
	want := l.spec()
	want.Env = slices.Clone(want.Env)
	for i, v := range want.Env {
		if !slices.Contains(l.copy().Needs, v.Key) {
			continue
		}
		value, ok := values[v.Key]
		if !ok {
			return spec.Problems{"env": "Type the value of " + v.Key + " again"}
		}
		want.Env[i].Value = value
	}
	if err := want.Validate(); err != nil {
		return err
	}
	l.set(func() { l.req.Spec, l.Needs = want, nil })
	return nil
}

// Dismiss forgets a launch that is not running. Its sandbox is left alone.
func (e *Engine) Dismiss(id string) {
	e.forget(func(l *Launch) bool { return l.ID == id })
}

// Removed forgets the launch of a sandbox that has been deleted.
func (e *Engine) Removed(sandboxID string) {
	e.forget(func(l *Launch) bool { return l.sandbox() == sandboxID })
}

func (e *Engine) forget(which func(*Launch) bool) {
	e.mu.Lock()
	e.launches = slices.DeleteFunc(e.launches, func(l *Launch) bool { return l.status() != Running && which(l) })
	e.mu.Unlock()
	e.save()
}

// Unfinished returns the launch that stopped before its sandbox was finished,
// or an empty string.
func (e *Engine) Unfinished(sandboxID string) string {
	for _, l := range e.List() {
		if l.SandboxID == sandboxID && l.Status == Failed {
			return l.ID
		}
	}
	return ""
}

// TaskWaiting returns the launch that has yet to give Claude its first task in
// a sandbox, or an empty string. It may be running, or have to be tried again. A
// sandbox is not known until the launch has heard that it was created.
func (e *Engine) TaskWaiting(b sbx.Sandbox, known bool) string {
	for _, l := range e.List() {
		made := l.SandboxID == b.ID || !known && l.SandboxID == "" && madeBy(b, l.Name, l.tried)
		if made && slices.ContainsFunc(l.Steps, func(s *Step) bool { return s.ID == "prompt" && s.Status != Done }) {
			return l.ID
		}
	}
	return ""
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

func (l *Launch) repo() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Repo
}

func (l *Launch) snapshot() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.req.Snapshot
}

func (l *Launch) spec() spec.Spec {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.req.Spec
}

func (l *Launch) triedAt() time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.tried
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
		Status: l.Status, StartedAt: l.StartedAt, Interrupted: l.Interrupted, tried: l.tried,
		Needs: append([]string{}, l.Needs...), Steps: make([]*Step, len(l.Steps)),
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
