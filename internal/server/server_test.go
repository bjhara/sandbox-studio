package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/bjhara/sandbox-studio/internal/fake"
	"github.com/bjhara/sandbox-studio/internal/gh"
	"github.com/bjhara/sandbox-studio/internal/launch"
	"github.com/bjhara/sandbox-studio/internal/logs"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/store"
	"github.com/bjhara/sandbox-studio/internal/watch"
)

type rig struct {
	t       *testing.T
	world   *fake.World
	app     *Server
	url     string
	prompts []string
	log     bytes.Buffer
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return openRig(t, fake.New(), t.TempDir())
}

// restart closes the app in the middle of whatever it is doing, and starts it
// again with the same account and data folder.
func (r *rig) restart() *rig {
	r.t.Helper()
	r.app.Engine.Close()
	return openRig(r.t, r.world, r.app.Store.Dir())
}

func openRig(t *testing.T, w *fake.World, dir string) *rig {
	t.Helper()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, world: w}
	log := slog.New(slog.NewTextHandler(&r.log, nil))
	programs := logs.Runner{Next: w, Log: log}
	cloud, hub := &sbx.Client{Run: programs}, &gh.Client{Run: programs}
	engine := &launch.Engine{Sbx: cloud, GH: hub, Store: st, Run: programs, Log: log}
	engine.Prompt = func(_ context.Context, _, _, p string) error { r.prompts = append(r.prompts, p); return nil }
	if err := engine.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	r.app = &Server{Sbx: cloud, GH: hub, Store: st, Engine: engine, Version: "test", Log: log,
		Watch: &watch.Watcher{Sbx: cloud, Store: st, Log: log, Launching: engine.Launching},
		Files: fstest.MapFS{"index.html": {Data: []byte("<title>start</title>")}, "assets/a.js": {Data: []byte("js")}}}
	srv := httptest.NewServer(Guard("tok", r.app.Handler()))
	t.Cleanup(srv.Close)
	r.url = srv.URL
	return r
}

func (r *rig) do(method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	code, raw := r.raw(method, path, body)
	out := map[string]any{}
	if strings.HasPrefix(raw, "[") {
		var list []any
		_ = json.Unmarshal([]byte(raw), &list)
		out["list"] = list
	} else if err := json.Unmarshal([]byte(raw), &out); err != nil {
		r.t.Fatalf("%s %s: %v in %q", method, path, err, raw)
	}
	return code, out
}

func (r *rig) raw(method, path string, body any) (int, string) {
	r.t.Helper()
	var in io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		in = strings.NewReader(b)
	default:
		data, _ := json.Marshal(b)
		in = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, r.url+path, in)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: "tok"})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data)
}

func (r *rig) launch(s spec.Spec, template string) *launch.Launch {
	r.t.Helper()
	code, out := r.do("POST", "/api/launches", map[string]any{"spec": s, "template": template})
	if code != 200 {
		r.t.Fatalf("launch: %d %v", code, out)
	}
	return r.wait(out["id"].(string))
}

func (r *rig) wait(id string) *launch.Launch {
	r.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		if l, ok := r.app.Engine.Get(id); ok && l.Status != launch.Running {
			return l
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("the launch never finished")
	return nil
}

func step(l *launch.Launch, id string) *launch.Step {
	for _, s := range l.Steps {
		if s.ID == id {
			return s
		}
	}
	return &launch.Step{}
}

func request(name string) spec.Spec {
	s := spec.Default()
	s.Name = name
	return s
}

func TestLaunchWithEverything(t *testing.T) {
	r := newRig(t)
	s := request("shop")
	s.Packages = []spec.Package{{ID: "node", Version: "24"}, {ID: "postgres"}}
	s.Repo = spec.Repo{Mode: spec.RepoNew, FullName: "fresh", AgentsMD: "Be nice"}
	s.Env = []spec.EnvVar{{Key: "SECRET", Value: "hunter2"}}
	s.Setup = "npm test"
	s.Claude.FirstPrompt = "Build it"
	s.DetachKeys = "ctrl-q"
	l := r.launch(s, "")
	if l.Status != launch.Done {
		t.Fatalf("%+v", l)
	}
	if l.Repo != "octo/fresh" {
		t.Errorf("repo %q", l.Repo)
	}
	if got := r.world.Env[l.SandboxID]; !slices.Equal(got, []string{"SECRET=hunter2"}) {
		t.Errorf("env %v", got)
	}
	if !slices.Equal(r.prompts, []string{"Build it"}) {
		t.Errorf("prompts %v", r.prompts)
	}
	for _, c := range r.world.Calls {
		if strings.Contains(c, "hunter2") || strings.Contains(c, "PRIVATE KEY") {
			t.Errorf("a secret is visible on a command line: %s", c)
		}
	}
	_, out := r.do("GET", "/api/sandboxes", nil)
	box := out["list"].([]any)[0].(map[string]any)
	if box["attach"] != `sbx --cloud attach --detach-keys "ctrl-q" shop` || box["repo"] != "octo/fresh" {
		t.Errorf("%v", box)
	}
}

func TestLaunchStopsBeforeSpendingWhenLoginsAreMissing(t *testing.T) {
	for name, edit := range map[string]func(*fake.World){
		"Claude": func(w *fake.World) { delete(w.Secrets, "anthropic") },
		"GitHub": func(w *fake.World) { delete(w.Secrets, "github") },
		"Docker": func(w *fake.World) { w.SignedOut = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			edit(r.world)
			s := request("box")
			s.Repo = spec.Repo{Mode: spec.RepoNew, FullName: "fresh"}
			l := r.launch(s, "")
			if l.Status != launch.Failed || !strings.Contains(step(l, "logins").Error, name) {
				t.Errorf("%s: %q", l.Status, step(l, "logins").Error)
			}
			if len(r.world.Boxes) != 0 || len(r.world.Repos) != 2 {
				t.Error("nothing may be created before the logins are in order")
			}
		})
	}
}

func TestRetryContinuesWithoutCreatingTwice(t *testing.T) {
	r := newRig(t)
	r.world.FailScript = "git clone"
	s := request("box")
	s.Repo = spec.Repo{Mode: spec.RepoExisting, FullName: "octo/webshop"}
	l := r.launch(s, "")
	if l.Status != launch.Failed || step(l, "repo").Error != "Something failed" {
		t.Fatalf("%s %+v", l.Status, step(l, "repo"))
	}
	r.world.FailScript = ""
	if code, out := r.do("POST", "/api/launches/"+l.ID+"/retry", map[string]any{}); code != 200 {
		t.Fatal(out)
	}
	if l = r.wait(l.ID); l.Status != launch.Done || len(r.world.Boxes) != 1 {
		t.Errorf("%s with %d sandboxes", l.Status, len(r.world.Boxes))
	}
}

func TestBrokenPackageLeavesAUsableSandbox(t *testing.T) {
	r := newRig(t)
	r.world.FailScript = "job() {"
	s := request("box")
	s.Packages = []spec.Package{{ID: "go"}}
	l := r.launch(s, "")
	if l.Status != launch.Warning || step(l, "packages").Status != launch.Warning || step(l, "check").Status != launch.Done {
		t.Errorf("%s %+v", l.Status, step(l, "packages"))
	}
}

func TestNameInUse(t *testing.T) {
	r := newRig(t)
	r.launch(request("box"), "")
	if l := r.launch(request("BOX"), ""); l.Status != launch.Failed || !strings.Contains(step(l, "logins").Error, "already have") {
		t.Errorf("%s", l.Status)
	}
}

func TestInvalidRequestNamesTheField(t *testing.T) {
	r := newRig(t)
	code, out := r.do("POST", "/api/launches", map[string]any{"spec": request("-"), "template": ""})
	if code != 422 || out["fields"].(map[string]any)["name"] == nil {
		t.Errorf("%d %v", code, out)
	}
}

func TestRestrictedAccountGetsTheHostsItNeeds(t *testing.T) {
	r := newRig(t)
	r.world.NetworkMode = "deny-all"
	s := request("box")
	s.Packages = []spec.Package{{ID: "go"}}
	r.launch(s, "")
	if !slices.ContainsFunc(r.world.Calls, func(c string) bool { return strings.Contains(c, "--allow-network proxy.golang.org:443") }) {
		t.Error("package hosts were not allowed")
	}
}

func TestPrebuiltTemplate(t *testing.T) {
	r := newRig(t)
	_, tpl := r.do("POST", "/api/templates", map[string]any{"name": "My Go", "description": "", "spec": func() spec.Spec {
		s := spec.Default()
		s.Packages = []spec.Package{{ID: "go"}}
		return s
	}()})
	id := tpl["id"].(string)
	if id != "my-go" {
		t.Errorf("id %q", id)
	}
	_, out := r.do("POST", "/api/templates/"+id+"/prebuild", nil)
	if l := r.wait(out["id"].(string)); l.Status != launch.Done {
		t.Fatalf("%+v", l)
	}
	if len(r.world.Snapshots) != 1 || len(r.world.Boxes) != 0 {
		t.Fatalf("snapshots %v, boxes %d", r.world.Snapshots, len(r.world.Boxes))
	}
	if all := strings.Join(r.world.Scripts, "\n"); strings.Contains(all, "signing_key") {
		t.Error("a snapshot must never contain the signing key")
	}

	s := request("fast")
	s.Packages = []spec.Package{{ID: "go"}}
	l := r.launch(s, id)
	uses := func() bool {
		return slices.ContainsFunc(r.world.Calls, func(c string) bool { return strings.Contains(c, "--template "+r.world.Snapshots[0]) })
	}
	if l.Status != launch.Done || !uses() {
		t.Error("the prebuilt image was not used")
	}

	// Different packages must not get the old image.
	r.world.Calls = nil
	s.Name, s.Packages = "other", []spec.Package{{ID: "go", Version: "1.26"}}
	if r.launch(s, id); uses() {
		t.Error("an outdated image was used")
	}

	// A vanished image falls back to a normal install.
	r.world.Snapshots = nil
	s.Name, s.Packages = "again", []spec.Package{{ID: "go"}}
	if l := r.launch(s, id); l.Status != launch.Done {
		t.Errorf("no fallback: %s %+v", l.Status, step(l, "create"))
	}
	if code, _ := r.do("DELETE", "/api/templates/"+id, nil); code != 200 {
		t.Error("a template with a vanished image must still be deletable")
	}
}

func TestTemplates(t *testing.T) {
	r := newRig(t)
	_, out := r.do("GET", "/api/templates", nil)
	if n := len(out["templates"].([]any)); n != 5 {
		t.Errorf("%d starters", n)
	}
	code, file := r.raw("GET", "/api/templates/web-app/export", nil)
	if code != 200 || !strings.Contains(file, "name: Web app") {
		t.Fatalf("%d %s", code, file)
	}
	code, copied := r.do("POST", "/api/templates/import", file)
	if code != 200 || copied["id"] != "web-app-2" {
		t.Errorf("%d %v", code, copied)
	}
	for _, bad := range []string{"", "name: x\nspec: {size: huge}", "name: x\nspec: {packages: [{id: nope}]}", "::::"} {
		if code, _ := r.do("POST", "/api/templates/import", bad); code != 400 {
			t.Errorf("%q gave %d", bad, code)
		}
	}
	if code, _ := r.do("DELETE", "/api/templates/..%2F..%2Fsettings", nil); code != 404 {
		t.Errorf("path tricks gave %d", code)
	}
}

func TestChecks(t *testing.T) {
	r := newRig(t)
	state := func() map[string]string {
		_, out := r.do("GET", "/api/checks", nil)
		m := map[string]string{}
		for _, c := range out["list"].([]any) {
			c := c.(map[string]any)
			m[c["id"].(string)] = c["state"].(string) + "/" + c["fix"].(string)
		}
		return m
	}
	if s := state(); s["claude"] != "ok/" || s["signing"] != "missing/signing-key" {
		t.Errorf("%v", s)
	}
	r.world.NoSigningScope = true
	if _, out := r.do("POST", "/api/fix/signing-key", nil); out["needsScope"] != true {
		t.Errorf("%v", out)
	}
	r.world.NoSigningScope = false
	r.do("POST", "/api/fix/signing-key", nil)
	delete(r.world.Secrets, "github")
	delete(r.world.Secrets, "anthropic")
	if s := state(); s["signing"] != "ok/" || s["claude"] != "missing/claude-login" || s["github-access"] != "missing/github-access" {
		t.Errorf("%v", s)
	}
	r.do("POST", "/api/fix/github-access", nil)
	if s := state(); s["github-access"] != "ok/github-access" {
		t.Errorf("%v", s)
	}
	r.world.SignedOut, r.world.GitHubSignedOut = true, true
	if s := state(); s["docker"] != "missing/docker-login" || s["github"] != "missing/github-login" {
		t.Errorf("%v", s)
	}
}

func TestSandboxActions(t *testing.T) {
	r := newRig(t)
	id := r.launch(request("box"), "").SandboxID
	at := "/api/sandboxes/" + id
	for _, a := range []struct {
		method, path string
		body         any
		want         int
	}{
		{"POST", at + "/extend", map[string]int{"minutes": 60}, 200},
		{"POST", at + "/extend", map[string]int{"minutes": 0}, 400},
		{"POST", at + "/ports/8080", nil, 200},
		{"POST", at + "/ports/99999", nil, 400},
		{"GET", at + "/work", nil, 200},
		{"POST", at + "/stop", nil, 200},
		{"POST", at + "/start", nil, 200},
		{"POST", "/api/sandboxes/--force/stop", nil, 400},
		{"DELETE", "/api/sandboxes/sbx_unknown", nil, 502},
	} {
		if code, out := r.do(a.method, a.path, a.body); code != a.want {
			t.Errorf("%s %s: %d %v", a.method, a.path, code, out)
		}
	}
	_, ports := r.do("GET", at+"/ports", nil)
	if p := ports["list"].([]any)[0].(map[string]any); p["sandbox_port"] != 8080.0 || p["url"] == "" {
		t.Errorf("%v", p)
	}
	if code, _ := r.do("DELETE", at, nil); code != 200 || len(r.world.Boxes) != 0 {
		t.Error("not deleted")
	}
	if m, _ := r.app.Store.Memories(); len(m) != 0 {
		t.Error("a deleted sandbox is still remembered")
	}
}

func TestPages(t *testing.T) {
	r := newRig(t)
	for path, want := range map[string]string{"/": "start", "/sandboxes/sbx_1": "start", "/assets/a.js": "js", "/api/nope": "no such address"} {
		if _, body := r.raw("GET", path, nil); !strings.Contains(body, want) {
			t.Errorf("%s: %q", path, body)
		}
	}
}

// TestTerminal runs a real program in a real pseudo-terminal.
func TestTerminal(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sbx")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/fakesbx").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	r := newRig(t)
	r.app.Sbx.Program = bin
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dial := func(query string) (*websocket.Conn, error) {
		c, _, err := websocket.Dial(ctx, strings.Replace(r.url, "http", "ws", 1)+"/api/terminal?"+query,
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookieName + "=tok"}}})
		return c, err
	}
	if _, err := dial("kind=claude&id=--help"); err == nil {
		t.Error("an invalid sandbox ID must be refused")
	}
	c, err := dial("kind=shell&id=sbx_1&cols=90&rows=20")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(c.Write(ctx, websocket.MessageText, []byte(`{"cols":100,"rows":30}`)),
		c.Write(ctx, websocket.MessageBinary, []byte("hello\rexit\r"))); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for {
		kind, data, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("no exit message: %v\n%s", err, seen.String())
		}
		if kind == websocket.MessageText {
			if string(data) != `{"exit":3}` {
				t.Errorf("exit message %s", data)
			}
			break
		}
		seen.Write(data)
	}
	if !strings.Contains(seen.String(), "you said: hello") {
		t.Errorf("output %q", seen.String())
	}
}

func TestSecretsStayOutOfTheLog(t *testing.T) {
	r := newRig(t)
	r.world.FailScript = "setup.sh"
	s := request("quiet")
	s.Repo = spec.Repo{Mode: spec.RepoExisting, FullName: "octo/webshop"}
	s.Env = []spec.EnvVar{{Key: "API_KEY", Value: "s3cret-env"}}
	s.Setup, s.Claude.FirstPrompt, s.Claude.Instructions = "echo s3cret-setup", "s3cret-task", "s3cret-instructions"
	r.launch(s, "")
	r.do("POST", "/api/fix/github-access", nil)
	r.do("POST", "/api/sandboxes/sbx_9999/stop", nil)
	got := r.log.String()
	for _, bad := range []string{"s3cret", "gho_fake", "PRIVATE KEY"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q was logged:\n%s", bad, got)
		}
	}
	for _, want := range []string{"sbx create", "step=setup status=warning", "path=/api/sandboxes/sbx_9999/stop"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in:\n%s", want, got)
		}
	}
}

func TestTheListSaysWhatClaudeIsDoing(t *testing.T) {
	r := newRig(t)
	r.launch(request("mine"), "")
	r.launch(request("paused"), "")
	r.world.Boxes[1].Status = "stopped"
	r.world.Boxes = append(r.world.Boxes, &fake.Box{ID: "sbx_other", Name: "other", Status: "running"})
	if err := r.world.SetClaude("mine", "waiting"); err != nil {
		t.Fatal(err)
	}
	before := len(r.world.Calls)
	if err := r.app.Watch.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.world.Calls[before:] {
		if strings.Contains(c, "exec") && !strings.Contains(c, r.world.Boxes[0].ID) {
			t.Errorf("a sandbox was disturbed: %s", c)
		}
	}
	if r.world.Boxes[1].Status != "stopped" {
		t.Error("looking started a stopped sandbox, which costs money")
	}
	_, out := r.do("GET", "/api/sandboxes", nil)
	for _, x := range out["list"].([]any) {
		b := x.(map[string]any)
		want := ""
		if b["name"] == "mine" {
			want = "waiting"
		}
		if got := b["activity"].(map[string]any)["claude"]; got != want {
			t.Errorf("%s: got %q, want %q", b["name"], got, want)
		}
	}
}

func TestSandboxesCanBeLimitedToChosenRepositories(t *testing.T) {
	r := newRig(t)
	access := func() map[string]any {
		_, out := r.do("GET", "/api/checks", nil)
		for _, c := range out["list"].([]any) {
			if c := c.(map[string]any); c["id"] == "github-access" {
				return c
			}
		}
		return nil
	}
	set := func(token string) (int, map[string]any) {
		return r.do("POST", "/api/fix/github-token", map[string]string{"token": token})
	}
	for _, wrong := range []string{"", "gho_full", "github_pat_x --help", "github_pat_wrong"} {
		if code, out := set(wrong); code != 400 {
			t.Errorf("%q was accepted: %d %v", wrong, code, out)
		}
	}
	if access()["limited"] != false {
		t.Error("nothing should have changed yet")
	}

	const token = "github_pat_11AAA_s3cret"
	if code, out := set(" " + token + "\n"); code != 200 {
		t.Fatal(code, out)
	}
	if c := access(); c["limited"] != true || c["state"] != "ok" || strings.Contains(c["detail"].(string), "expires") {
		t.Errorf("got %v", c)
	}
	err := filepath.WalkDir(r.app.Store.Dir(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if data, _ := os.ReadFile(p); bytes.Contains(data, []byte(token)) {
			t.Errorf("the token was written to %s", p)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
	if strings.Contains(r.log.String(), "s3cret") {
		t.Error("the token was logged")
	}

	// A repository that is not in the token gives a hint that helps.
	r.world.FailScript = "git clone"
	s := request("limited")
	s.Repo = spec.Repo{Mode: spec.RepoExisting, FullName: "octo/webshop"}
	l := r.launch(s, "")
	if e := step(l, "repo").Error; !strings.Contains(e, "may not include octo/webshop") {
		t.Errorf("got %q", e)
	}
	r.world.FailScript = ""

	r.world.TokenExpires = time.Now().Add(5 * 24 * time.Hour)
	set(token)
	if c := access(); !strings.Contains(c["detail"].(string), "expires on") {
		t.Errorf("no warning before the token expires: %v", c)
	}
	r.world.TokenExpires = time.Now().Add(-time.Hour)
	set(token)
	if c := access(); c["state"] != "missing" {
		t.Errorf("an expired token must be replaced: %v", c)
	}
	s.Name = "late"
	if e := step(r.launch(s, ""), "logins").Error; !strings.Contains(e, "expired") {
		t.Errorf("got %q", e)
	}

	r.do("POST", "/api/fix/github-access", nil)
	if c := access(); c["limited"] != false || c["state"] != "ok" {
		t.Errorf("full access must replace the token: %v", c)
	}
}

func TestAddedTimeCountsFromTheDeadline(t *testing.T) {
	r := newRig(t)
	s := request("timed")
	s.TTL = "2h"
	r.launch(s, "")
	left := func() time.Duration {
		_, out := r.do("GET", "/api/sandboxes", nil)
		at, err := time.Parse(time.RFC3339, out["list"].([]any)[0].(map[string]any)["expires"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return time.Until(at).Round(time.Minute)
	}
	if got := left(); got != 2*time.Hour {
		t.Errorf("a new sandbox has %v", got)
	}
	for _, want := range []time.Duration{3 * time.Hour, 4 * time.Hour} {
		if code, out := r.do("POST", "/api/sandboxes/"+r.world.Boxes[0].ID+"/extend", map[string]int{"minutes": 60}); code != 200 {
			t.Fatal(code, out)
		}
		if got := left(); got != want {
			t.Errorf("got %v, want %v", got, want)
		}
		if docker := time.Until(*r.world.Boxes[0].ExpiresAt); docker < want-time.Minute {
			t.Errorf("Docker would stop it after %v, before %v", docker, want)
		}
	}
}
