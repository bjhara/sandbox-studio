// Package server is the HTTP API behind the web page.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/gh"
	"github.com/bjhara/sandbox-studio/internal/launch"
	"github.com/bjhara/sandbox-studio/internal/logs"
	"github.com/bjhara/sandbox-studio/internal/run"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/script"
	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/store"
	"github.com/bjhara/sandbox-studio/internal/watch"
)

// Server answers the web page's requests.
type Server struct {
	Sbx     *sbx.Client
	GH      *gh.Client
	Store   *store.Store
	Engine  *launch.Engine
	Files   fs.FS
	Version string
	Log     *slog.Logger
	Watch   *watch.Watcher
}

// problem is an error with a status code the page can act on.
type problem struct {
	status int
	msg    string
}

func (p *problem) Error() string { return p.msg }

func bad(msg string) error { return &problem{http.StatusBadRequest, msg} }

type handler func(r *http.Request) (any, error)

// Handler returns all routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	on := func(pattern string, h handler) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			v, err := h(r)
			if err != nil {
				s.Log.Warn("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
			}
			reply(w, v, err)
		})
	}
	on("GET /api/meta", s.meta)
	on("GET /api/checks", s.checks)
	on("POST /api/fix/github-access", s.fixGitHubAccess)
	on("POST /api/fix/github-token", s.fixGitHubToken)
	on("POST /api/fix/signing-key", s.fixSigningKey)
	on("GET /api/settings", s.getSettings)
	on("PUT /api/settings", s.putSettings)

	on("GET /api/repos", func(r *http.Request) (any, error) { return s.GH.Repos(r.Context()) })
	on("GET /api/repos/{owner}/{repo}/branches", s.branches)

	on("GET /api/templates", s.templates)
	on("POST /api/templates", s.saveTemplate)
	on("PUT /api/templates/{id}", s.saveTemplate)
	on("DELETE /api/templates/{id}", s.deleteTemplate)
	on("POST /api/templates/import", s.importTemplate)
	on("POST /api/templates/{id}/prebuild", s.prebuild)
	on("DELETE /api/templates/{id}/prebuild", s.dropPrebuilt)
	mux.HandleFunc("GET /api/templates/{id}/export", s.exportTemplate)

	on("GET /api/launches", func(*http.Request) (any, error) { return s.Engine.List(), nil })
	on("POST /api/launches", s.launch)
	on("GET /api/launches/{id}", s.getLaunch)
	on("POST /api/launches/{id}/retry", s.retry)
	on("DELETE /api/launches/{id}", func(r *http.Request) (any, error) { s.Engine.Dismiss(r.PathValue("id")); return nil, nil })
	on("POST /api/launches/{id}/cancel", func(r *http.Request) (any, error) { s.Engine.Cancel(r.PathValue("id")); return nil, nil })

	on("GET /api/sandboxes", s.sandboxes)
	on("POST /api/sandboxes/{id}/start", s.box(s.startBox))
	on("POST /api/sandboxes/{id}/stop", s.box(func(r *http.Request, id string) (any, error) { return nil, s.Sbx.Stop(r.Context(), id) }))
	on("POST /api/sandboxes/{id}/extend", s.box(s.extend))
	on("POST /api/sandboxes/{id}/keep", s.box(func(_ *http.Request, id string) (any, error) { s.Watch.Touch(id); return nil, nil }))
	on("DELETE /api/sandboxes/{id}", s.box(s.remove))
	on("GET /api/sandboxes/{id}/work", s.box(s.work))
	on("GET /api/sandboxes/{id}/network", s.box(func(r *http.Request, id string) (any, error) { return s.Engine.Network(r.Context(), id) }))
	on("POST /api/sandboxes/{id}/network", s.box(s.allow))
	on("GET /api/sandboxes/{id}/ports", s.box(func(r *http.Request, id string) (any, error) { return s.Sbx.Ports(r.Context(), id) }))
	on("POST /api/sandboxes/{id}/ports/{port}", s.box(s.port((*sbx.Client).Publish)))
	on("DELETE /api/sandboxes/{id}/ports/{port}", s.box(s.port((*sbx.Client).Unpublish)))

	mux.HandleFunc("GET /api/terminal", s.terminal)
	mux.HandleFunc("GET /api/log", s.showLog)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, nil, &problem{http.StatusNotFound, "There is no such address in the API."})
	})
	mux.HandleFunc("/", s.page)
	return mux
}

// showLog sends the end of the log as plain text.
func (s *Server) showLog(w http.ResponseWriter, _ *http.Request) {
	const most = 256 << 10
	f, err := os.Open(logs.Path(s.Store.Dir()))
	if err != nil {
		http.Error(w, "There is no log yet.", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err == nil && info.Size() > most {
		_, _ = f.Seek(-most, io.SeekEnd)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, f)
}

// page serves the frontend. Unknown paths get the start page, because the
// frontend handles its own addresses.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if info, err := fs.Stat(s.Files, name); name == "" || err != nil || info.IsDir() {
		r.URL.Path = "/"
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.FileServerFS(s.Files).ServeHTTP(w, r)
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err == nil {
		if v == nil {
			v = struct{}{}
		}
		_ = json.NewEncoder(w).Encode(v)
		return
	}
	body := map[string]any{"error": err.Error()}
	status := http.StatusBadGateway
	var p *problem
	var fields spec.Problems
	var missing *run.NotInstalledError
	switch {
	case errors.As(err, &fields):
		status = http.StatusUnprocessableEntity
		body["fields"] = fields
	case errors.As(err, &p):
		status = p.status
	case errors.Is(err, store.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, sbx.ErrSignedOut), errors.Is(err, gh.ErrSignedOut), errors.Is(err, gh.ErrMissingScope), errors.As(err, &missing):
		status = http.StatusConflict
		body["login"] = true
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func read[T any](r *http.Request) (T, error) {
	var v T
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return v, bad("The request could not be understood: " + err.Error())
	}
	return v, nil
}

func (s *Server) meta(*http.Request) (any, error) {
	return map[string]any{
		"version": s.Version, "sizes": spec.Sizes, "packages": catalog.All,
		"defaults": spec.Default(), "folder": s.Store.Dir(), "workspace": script.Workspace,
		"pricePerCpuHour": spec.PricePerCPUHour,
	}, nil
}

// Check is one line of the login overview.
type Check struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	State string `json:"state"` // ok, missing, optional or unknown
	// Limited is set when sandboxes only reach chosen repositories.
	Limited bool   `json:"limited"`
	Detail  string `json:"detail"`
	// Fix names what the page can do about it: a terminal command or an action.
	Fix string `json:"fix"`
}

func (s *Server) checks(r *http.Request) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var secrets []sbx.Secret
	var secretsErr, meErr, keysErr error
	var me gh.User
	var registered bool
	wg.Go(func() { secrets, secretsErr = s.Sbx.Secrets(ctx) })
	wg.Go(func() {
		if me, meErr = s.GH.Me(ctx); meErr != nil {
			return
		}
		var pub string
		if _, pub, keysErr = s.Store.SigningKey(); keysErr != nil {
			return
		}
		var keys []string
		keys, keysErr = s.GH.SigningKeys(ctx, me.Login)
		registered = slices.ContainsFunc(keys, func(k string) bool { return sameKey(k, pub) })
	})
	wg.Wait()

	docker := Check{ID: "docker", Title: "Docker"}
	claude := Check{ID: "claude", Title: "Claude"}
	access := Check{ID: "github-access", Title: "GitHub in sandboxes"}
	var missing *run.NotInstalledError
	switch {
	case secretsErr == nil:
		docker.State, docker.Detail = "ok", "Signed in"
		claude.State, claude.Detail, claude.Fix = "missing", "Sandboxes would ask you to log in", "claude-login"
		access.State, access.Detail, access.Fix = "missing", "Sandboxes cannot clone private repositories or push", "github-access"
		for _, x := range secrets {
			switch x.Name {
			case "anthropic":
				claude.State, claude.Detail, claude.Fix = "ok", "Subscription login stored for all sandboxes", ""
				if x.Type == "token" {
					claude.Detail = "API key stored for all sandboxes"
				}
			case "github":
				access = s.accessCheck()
			}
		}
	case errors.As(secretsErr, &missing):
		docker.State, docker.Detail, docker.Fix = "missing", "The sbx program is not installed", "install-sbx"
	case errors.Is(secretsErr, sbx.ErrSignedOut):
		docker.State, docker.Detail, docker.Fix = "missing", "Not signed in", "docker-login"
	default:
		docker.State, docker.Detail = "unknown", secretsErr.Error()
	}
	if secretsErr != nil {
		claude.State, claude.Detail = "unknown", "Sign in to Docker first"
		access.State, access.Detail = "unknown", "Sign in to Docker first"
	}

	github := Check{ID: "github", Title: "GitHub"}
	signing := Check{ID: "signing", Title: "Signed commits"}
	switch {
	case meErr == nil:
		github.State, github.Detail = "ok", "Signed in as "+me.Login
		switch {
		case keysErr != nil:
			signing.State, signing.Detail = "unknown", keysErr.Error()
		case registered:
			signing.State, signing.Detail = "ok", "GitHub shows commits as verified"
		default:
			signing.State, signing.Detail, signing.Fix = "missing", "GitHub does not know your signing key yet", "signing-key"
		}
	case errors.As(meErr, &missing):
		github.State, github.Detail, github.Fix = "missing", "The gh program is not installed", "install-gh"
	case errors.Is(meErr, gh.ErrSignedOut):
		github.State, github.Detail, github.Fix = "missing", "Not signed in", "github-login"
	default:
		github.State, github.Detail = "unknown", meErr.Error()
	}
	if meErr != nil {
		signing.State, signing.Detail = "unknown", "Sign in to GitHub first"
		if access.State == "missing" {
			access.Fix = ""
		}
	}
	return []Check{docker, claude, github, access, signing}, nil
}

// sameKey compares two public keys and ignores their comments.
func sameKey(a, b string) bool {
	x, y := strings.Fields(a), strings.Fields(b)
	return len(x) >= 2 && len(y) >= 2 && x[0] == y[0] && x[1] == y[1]
}

func (s *Server) fixGitHubAccess(r *http.Request) (any, error) {
	token, err := s.GH.Token(r.Context())
	if err != nil {
		return nil, err
	}
	if err := s.Sbx.SetSecret(r.Context(), "github", token); err != nil {
		return nil, err
	}
	return nil, s.Store.SaveAccess(store.Access{})
}

var limitedToken = regexp.MustCompile(`^github_pat_[A-Za-z0-9_]+$`)

// fixGitHubToken stores a token that only reaches the repositories the user
// chose on GitHub. It goes to Docker's secret store and is not kept here.
func (s *Server) fixGitHubToken(r *http.Request) (any, error) {
	in, err := read[struct {
		Token string `json:"token"`
	}](r)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(in.Token)
	if !limitedToken.MatchString(token) {
		return nil, bad("That is not a fine-grained token. They start with github_pat_.")
	}
	_, expires, err := s.GH.Inspect(r.Context(), token)
	if errors.Is(err, gh.ErrSignedOut) {
		return nil, bad("GitHub does not accept this token. Check that you copied all of it.")
	}
	if err != nil {
		return nil, err
	}
	if err := s.Sbx.SetSecret(r.Context(), "github", token); err != nil {
		return nil, err
	}
	return nil, s.Store.SaveAccess(store.Access{Limited: true, Expires: expires})
}

// accessCheck describes the GitHub token that sandboxes use.
func (s *Server) accessCheck() Check {
	c := Check{ID: "github-access", Title: "GitHub in sandboxes", State: "ok", Fix: "github-access",
		Detail: "Sandboxes can reach everything your GitHub login can"}
	a, err := s.Store.Access()
	if err != nil {
		c.State, c.Detail = "unknown", err.Error()
		return c
	}
	if !a.Limited {
		return c
	}
	c.Limited, c.Detail = true, "Sandboxes only reach the repositories you chose"
	switch left := time.Until(a.Expires); {
	case a.Expires.IsZero():
	case left <= 0:
		c.State, c.Detail = "missing", "The token has expired"
	case left < 14*24*time.Hour:
		c.Detail += fmt.Sprintf(". The token expires on %s", a.Expires.Format("January 2"))
	}
	return c
}

func (s *Server) fixSigningKey(r *http.Request) (any, error) {
	_, pub, err := s.Store.SigningKey()
	if err != nil {
		return nil, err
	}
	err = s.GH.AddSigningKey(r.Context(), "Sandbox Studio", pub)
	if errors.Is(err, gh.ErrMissingScope) {
		return map[string]any{"needsScope": true, "publicKey": pub}, nil
	}
	return map[string]any{"needsScope": false, "publicKey": pub}, err
}

func (s *Server) getSettings(r *http.Request) (any, error) {
	set, err := s.Store.Settings()
	if err != nil {
		return nil, err
	}
	_, pub, err := s.Store.SigningKey()
	if err != nil {
		return nil, err
	}
	out := map[string]any{"settings": set, "publicKey": pub, "folder": s.Store.Dir()}
	if name, email, err := s.Engine.Identity(r.Context()); err == nil {
		out["identity"] = map[string]string{"name": name, "email": email}
	}
	return out, nil
}

func (s *Server) putSettings(r *http.Request) (any, error) {
	v, err := read[store.Settings](r)
	if err != nil {
		return nil, err
	}
	v.GitName, v.GitEmail = strings.TrimSpace(v.GitName), strings.TrimSpace(v.GitEmail)
	if v.GitEmail != "" && !regexp.MustCompile(`^[^\s@<>]+@[^\s@<>]+$`).MatchString(v.GitEmail) {
		return nil, spec.Problems{"gitEmail": "That is not a valid email address"}
	}
	if strings.ContainsAny(v.GitName, "<>\r\n") {
		return nil, spec.Problems{"gitName": "A name cannot contain < or >"}
	}
	return v, s.Store.SaveSettings(v)
}

var repoPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (s *Server) branches(r *http.Request) (any, error) {
	owner, repo := r.PathValue("owner"), r.PathValue("repo")
	if !repoPart.MatchString(owner) || !repoPart.MatchString(repo) {
		return nil, bad("That is not a repository name.")
	}
	return s.GH.Branches(r.Context(), owner+"/"+repo)
}

type templateView struct {
	store.Template
	// PrebuiltState is "", "ready" or "outdated".
	PrebuiltState string `json:"prebuiltState"`
}

func view(t store.Template) templateView {
	v := templateView{Template: t}
	if t.Prebuilt != nil {
		v.PrebuiltState = "outdated"
		if fp, err := launch.Fingerprint(t.Spec); err == nil && fp == t.Prebuilt.Fingerprint {
			v.PrebuiltState = "ready"
		}
	}
	return v
}

func (s *Server) templates(*http.Request) (any, error) {
	list, broken, err := s.Store.Templates()
	views := make([]templateView, len(list))
	for i, t := range list {
		views[i] = view(t)
	}
	return map[string]any{"templates": views, "broken": broken}, err
}

type templateInput struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Spec        spec.Spec `json:"spec"`
}

func (s *Server) saveTemplate(r *http.Request) (any, error) {
	in, err := read[templateInput](r)
	if err != nil {
		return nil, err
	}
	if _, err := catalog.Resolve(in.Spec.Packages); err != nil {
		return nil, spec.Problems{"packages": err.Error()}
	}
	t := store.Template{ID: r.PathValue("id"), Name: in.Name, Description: strings.TrimSpace(in.Description), Spec: in.Spec}
	if t.ID != "" {
		old, err := s.Store.Template(t.ID)
		if err != nil {
			return nil, err
		}
		t.Prebuilt = old.Prebuilt
	}
	t, err = s.Store.SaveTemplate(t)
	return view(t), err
}

func (s *Server) deleteTemplate(r *http.Request) (any, error) {
	t, err := s.Store.Template(r.PathValue("id"))
	if err == nil && t.Prebuilt != nil {
		if err := s.removeSnapshot(r.Context(), t.Prebuilt.Snapshot); err != nil {
			return nil, err
		}
	}
	return nil, s.Store.DeleteTemplate(r.PathValue("id"))
}

// removeSnapshot treats an image that is already gone as removed.
func (s *Server) removeSnapshot(ctx context.Context, name string) error {
	err := s.Sbx.RemoveSnapshot(ctx, name)
	var ce *sbx.Error
	if errors.As(err, &ce) && strings.Contains(ce.Message, "not found") {
		return nil
	}
	return err
}

func (s *Server) importTemplate(r *http.Request) (any, error) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, bad("The file is too large.")
	}
	t, err := store.ParseTemplate(data)
	if err != nil {
		return nil, bad("This is not a valid template: " + err.Error())
	}
	if _, err := catalog.Resolve(t.Spec.Packages); err != nil {
		return nil, bad("This is not a valid template: " + err.Error())
	}
	t.ID, t.Prebuilt = "", nil
	t, err = s.Store.SaveTemplate(t)
	return view(t), err
}

func (s *Server) exportTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := s.Store.Template(r.PathValue("id"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	data, err := store.FormatTemplate(t)
	if err != nil {
		reply(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Content-Disposition", `attachment; filename="`+t.ID+`.yaml"`)
	_, _ = w.Write(data)
}

func (s *Server) prebuild(r *http.Request) (any, error) {
	l, err := s.Engine.Prebuild(r.PathValue("id"))
	if err != nil {
		return nil, bad(err.Error())
	}
	return map[string]string{"id": l.ID}, nil
}

func (s *Server) dropPrebuilt(r *http.Request) (any, error) {
	t, err := s.Store.Template(r.PathValue("id"))
	if err != nil || t.Prebuilt == nil {
		return nil, err
	}
	if err := s.removeSnapshot(r.Context(), t.Prebuilt.Snapshot); err != nil {
		return nil, err
	}
	t.Prebuilt = nil
	t, err = s.Store.SaveTemplate(t)
	return view(t), err
}

func (s *Server) launch(r *http.Request) (any, error) {
	in, err := read[struct {
		Spec     spec.Spec `json:"spec"`
		Template string    `json:"template"`
	}](r)
	if err != nil {
		return nil, err
	}
	l, err := s.Engine.Start(in.Spec, in.Template)
	if err != nil {
		return nil, err
	}
	return map[string]string{"id": l.ID}, nil
}

func (s *Server) getLaunch(r *http.Request) (any, error) {
	l, ok := s.Engine.Get(r.PathValue("id"))
	if !ok {
		return nil, &problem{http.StatusNotFound, "This launch is no longer known."}
	}
	return l, nil
}

// retry continues a launch. After a restart it needs the values of environment
// variables again.
func (s *Server) retry(r *http.Request) (any, error) {
	in, err := read[struct {
		Env map[string]string `json:"env"`
	}](r)
	if err != nil {
		return nil, err
	}
	return nil, s.Engine.Retry(r.Context(), r.PathValue("id"), in.Env)
}

type boxView struct {
	sbx.Sandbox
	store.Memory
	Expires *time.Time `json:"expires"`
	// Attach is the command to paste into a terminal.
	Attach string `json:"attach"`
	SSH    string `json:"ssh"`
	// Activity is what Claude is doing, as far as known.
	Activity watch.Status `json:"activity"`
	// Launch is the launch that stopped before the sandbox was finished.
	Launch string `json:"launch"`
	// Task is the launch that has yet to give Claude its first task.
	Task string `json:"task"`
}

func (s *Server) sandboxes(r *http.Request) (any, error) {
	list, err := s.Sbx.List(r.Context())
	if err != nil {
		return nil, err
	}
	known, err := s.Store.Memories()
	if err != nil {
		return nil, err
	}
	out := make([]boxView, len(list))
	for i, b := range list {
		m, ok := known[b.ID]
		if !ok {
			m.DetachKeys = spec.Default().DetachKeys
		}
		v := boxView{Sandbox: b, Memory: m, SSH: "ssh " + b.ID + "@sbx_cloud"}
		v.Activity, v.Launch = s.Watch.Get(b.ID), s.Engine.Unfinished(b.ID)
		v.Task = s.Engine.TaskWaiting(b, ok)
		if !b.ExpiresAt.IsZero() {
			v.Expires = &b.ExpiresAt
		}
		if !m.Deadline.IsZero() {
			v.Expires = &m.Deadline
		}
		v.Attach = `sbx --cloud attach --detach-keys "` + m.DetachKeys + `" ` + b.Name
		out[i] = v
	}
	slices.SortFunc(out, func(a, b boxView) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

var boxID = regexp.MustCompile(`^sbx_[0-9a-z]+$`)

func (s *Server) box(h func(*http.Request, string) (any, error)) handler {
	return func(r *http.Request) (any, error) {
		id := r.PathValue("id")
		if !boxID.MatchString(id) {
			return nil, bad("That is not a sandbox ID.")
		}
		return h(r, id)
	}
}

func (s *Server) startBox(r *http.Request, id string) (any, error) {
	// Any command wakes a stopped sandbox; this one also revives databases. A
	// sandbox that is still on its way down has to get there first.
	s.Watch.Touch(id)
	deadline := time.Now().Add(3 * time.Minute)
	for {
		_, err := s.Sbx.Script(r.Context(), id, script.StartServices, nil)
		if err == nil || !strings.Contains(err.Error(), "is stopping") || time.Now().After(deadline) {
			return nil, err
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Server) extend(r *http.Request, id string) (any, error) {
	in, err := read[struct {
		Minutes int `json:"minutes"`
	}](r)
	if err != nil {
		return nil, err
	}
	if in.Minutes < 1 || in.Minutes > 24*60 {
		return nil, bad("Extend by between one minute and 24 hours.")
	}
	s.Watch.Touch(id)
	extra := time.Duration(in.Minutes) * time.Minute
	known, err := s.Store.Memories()
	if err != nil {
		return nil, err
	}
	deadline := known[id].Deadline
	if deadline.IsZero() {
		return nil, s.Sbx.Extend(r.Context(), id, extra)
	}
	// Docker often has more time left than the app, and refuses to go beyond a
	// limit. It only needs to know if its own deadline would come first.
	deadline = deadline.Add(extra)
	all, err := s.Sbx.List(r.Context())
	if err != nil {
		return nil, err
	}
	for _, b := range all {
		if short := deadline.Sub(b.ExpiresAt); b.ID == id && !b.ExpiresAt.IsZero() && short > 0 {
			if err := s.Sbx.Extend(r.Context(), id, short.Truncate(time.Second)+time.Second); err != nil {
				return nil, err
			}
		}
	}
	return nil, s.Store.SetDeadline(id, deadline)
}

func (s *Server) remove(r *http.Request, id string) (any, error) {
	if err := s.Sbx.Remove(r.Context(), id); err != nil {
		return nil, err
	}
	s.Engine.Removed(id)
	return nil, s.Store.Remember(id, nil)
}

func (s *Server) work(r *http.Request, id string) (any, error) {
	out, err := s.Sbx.Script(r.Context(), id, script.WorkState, nil)
	if err != nil {
		return nil, err
	}
	var v struct {
		Repos []struct {
			Path        string `json:"path"`
			Branch      string `json:"branch"`
			Remote      bool   `json:"remote"`
			Uncommitted int    `json:"uncommitted"`
			Unpushed    int    `json:"unpushed"`
			Stashes     int    `json:"stashes"`
		} `json:"repos"`
		LooseFiles int `json:"looseFiles"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		return nil, errors.New("the sandbox gave an unexpected answer about its files")
	}
	return v, nil
}

// oneHost has no wildcards, since the page only offers hosts that were blocked.
var oneHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]*$`)

func (s *Server) allow(r *http.Request, id string) (any, error) {
	in, err := read[struct {
		Host string `json:"host"`
		// Agreed holds the patterns that the user lets go of.
		Agreed []string `json:"agreed"`
	}](r)
	if err != nil {
		return nil, err
	}
	if !oneHost.MatchString(in.Host) {
		return nil, bad("That is not a host name.")
	}
	patterns, err := s.Engine.Allow(r.Context(), id, in.Host, in.Agreed)
	return map[string]any{"patterns": patterns}, err
}

func (s *Server) port(f func(*sbx.Client, context.Context, string, int) error) func(*http.Request, string) (any, error) {
	return func(r *http.Request, id string) (any, error) {
		n, err := strconv.Atoi(r.PathValue("port"))
		if err != nil || n < 1 || n > 65535 {
			return nil, bad("Use a port between 1 and 65535.")
		}
		return nil, f(s.Sbx, r.Context(), id, n)
	}
}
