package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjhara/sandbox-studio/internal/launch"
	"github.com/bjhara/sandbox-studio/internal/spec"
	"github.com/bjhara/sandbox-studio/internal/store"
)

// hang begins a launch that gets stuck in a step. Whatever the step was doing
// is done, but the app never hears about it.
func (r *rig) hang(s spec.Spec, at, text string) string {
	r.t.Helper()
	r.world.Hang = text
	code, out := r.do("POST", "/api/launches", map[string]any{"spec": s, "template": ""})
	if code != 200 {
		r.t.Fatalf("launch: %d %v", code, out)
	}
	id := out["id"].(string)
	r.t.Cleanup(func() { r.app.Engine.Cancel(id) })
	r.stuck(id, at)
	return id
}

func (r *rig) stuck(id, at string) {
	r.t.Helper()
	for range 500 {
		l, _ := r.app.Engine.Get(id)
		saved, err := r.app.Store.Launches()
		if err != nil {
			r.t.Fatal(err)
		}
		written := len(saved) > 0 && slices.ContainsFunc(saved[len(saved)-1].Steps, func(s store.LaunchStep) bool { return s.ID == at && s.Status == launch.Running })
		if step(l, at).Status == launch.Running && written && r.world.Hung() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatalf("the launch never got to %s", at)
}

func (r *rig) retry(id string, env map[string]string) *launch.Launch {
	r.t.Helper()
	if code, out := r.do("POST", "/api/launches/"+id+"/retry", map[string]any{"env": env}); code != 200 {
		r.t.Fatalf("retry: %d %v", code, out)
	}
	return r.wait(id)
}

func busySpec() spec.Spec {
	s := request("shop")
	s.Packages = []spec.Package{{ID: "go"}}
	s.Repo = spec.Repo{Mode: spec.RepoExisting, FullName: "octo/webshop"}
	s.Env = []spec.EnvVar{{Key: "API_KEY", Value: "s3cret-env"}, {Key: "EMPTY"}}
	s.Setup, s.Claude.FirstPrompt = "make", "Build it"
	return s
}

func TestClosedDuringCreation(t *testing.T) {
	r := newRig(t)
	id := r.hang(busySpec(), "create", "--name shop")
	r = r.restart()

	l, _ := r.app.Engine.Get(id)
	if l == nil || l.Status != launch.Failed || !l.Interrupted || step(l, "create").Status != launch.Failed || step(l, "logins").Status != launch.Done {
		t.Fatalf("%+v", l)
	}
	if !slices.Equal(l.Needs, []string{"API_KEY"}) {
		t.Errorf("it must ask for the value that was not saved: %v", l.Needs)
	}
	if code, out := r.do("POST", "/api/launches/"+id+"/retry", map[string]any{}); code != 422 || !strings.Contains(out["error"].(string), "API_KEY") {
		t.Errorf("continued without the value: %d %v", code, out)
	}
	l = r.retry(id, map[string]string{"API_KEY": "s3cret-env"})
	if l.Status != launch.Done || len(r.world.Boxes) != 1 || l.SandboxID != r.world.Boxes[0].ID {
		t.Errorf("%s with %d sandboxes: %+v", l.Status, len(r.world.Boxes), step(l, "create"))
	}
	if m, _ := r.app.Store.Memories(); m[l.SandboxID].Repo != "octo/webshop" {
		t.Errorf("the sandbox is not remembered: %v", m)
	}
	if len(r.prompts) != 1 {
		t.Errorf("the task was given %d times", len(r.prompts))
	}
}

func TestClosedBeforeAnythingWasCreated(t *testing.T) {
	r := newRig(t)
	id := r.hang(busySpec(), "create", "--name shop")
	r.world.Boxes = nil // the request never reached Docker
	r = r.restart()
	l := r.retry(id, map[string]string{"API_KEY": "typed again"})
	if l.Status != launch.Done || len(r.world.Boxes) != 1 {
		t.Fatalf("%s with %d sandboxes", l.Status, len(r.world.Boxes))
	}
	if got := r.world.Env[l.SandboxID]; !slices.Contains(got, "API_KEY=typed again") {
		t.Errorf("the variables are %v", got)
	}
}

func TestSomeoneElsesSandboxIsLeftAlone(t *testing.T) {
	r := newRig(t)
	id := r.hang(busySpec(), "create", "--name shop")
	r.world.Boxes[0].CreatedAt = time.Now().Add(-time.Hour)
	r = r.restart()
	l := r.retry(id, map[string]string{"API_KEY": "x"})
	if l.Status != launch.Failed || !strings.Contains(step(l, "create").Error, "already exists") || l.SandboxID != "" {
		t.Errorf("%s %+v", l.Status, step(l, "create"))
	}
}

func TestClosedDuringPackages(t *testing.T) {
	r := newRig(t)
	id := r.hang(busySpec(), "packages", "job() {")
	box := r.world.Boxes[0].ID
	r = r.restart()
	l, _ := r.app.Engine.Get(id)
	if l.Status != launch.Failed || l.SandboxID != box || step(l, "packages").Status != launch.Failed || len(l.Needs) != 0 {
		t.Fatalf("%+v", l)
	}
	unfinished := func() any {
		_, out := r.do("GET", "/api/sandboxes", nil)
		return out["list"].([]any)[0].(map[string]any)["launch"]
	}
	if got := unfinished(); got != id {
		t.Errorf("the list does not say that it is unfinished: %v", got)
	}
	r.world.Scripts = nil
	if l = r.retry(id, nil); l.Status != launch.Done || len(r.world.Boxes) != 1 {
		t.Errorf("%s with %d sandboxes", l.Status, len(r.world.Boxes))
	}
	if !strings.Contains(r.world.Scripts[0], "job() {") {
		t.Errorf("it must continue with the packages, not with:\n%s", r.world.Scripts[0])
	}
	if got := unfinished(); got != "" {
		t.Errorf("still marked as unfinished: %v", got)
	}
	r = r.restart()
	if l, _ := r.app.Engine.Get(id); l == nil || l.Status != launch.Done {
		t.Errorf("a finished launch must stay finished: %+v", l)
	}
}

func TestClosedWhileCreatingARepository(t *testing.T) {
	r := newRig(t)
	s := request("fresh")
	s.Repo = spec.Repo{Mode: spec.RepoNew, FullName: "fresh"}
	id := r.hang(s, "newrepo", "name=fresh")
	r = r.restart()
	if l := r.retry(id, nil); l.Status != launch.Done || l.Repo != "octo/fresh" {
		t.Errorf("%s %+v", l.Status, step(l, "newrepo"))
	}
}

func TestClosedDuringPrebuild(t *testing.T) {
	r := newRig(t)
	for _, at := range []struct{ step, text string }{{"create", "studio-build-"}, {"packages", "job() {"}, {"save", "template save"}} {
		r.world.Hang = at.text
		_, out := r.do("POST", "/api/templates/rust/prebuild", nil)
		id := out["id"].(string)
		r.stuck(id, at.step)
		stop := r.app.Engine
		t.Cleanup(func() { stop.Cancel(id) })
		r = r.restart()
		if at.step == "packages" {
			r.world.Boxes = nil // its hour was up
		}
		if l := r.retry(id, nil); l.Status != launch.Done || len(r.world.Boxes) != 0 || len(r.world.Snapshots) != 1 {
			t.Errorf("%s: %s, %d sandboxes, images %v", at.step, l.Status, len(r.world.Boxes), r.world.Snapshots)
		}
		if tpl, err := r.app.Store.Template("rust"); err != nil || tpl.Prebuilt == nil || tpl.Prebuilt.Snapshot != r.world.Snapshots[0] {
			t.Errorf("%s: the template does not use the image: %+v %v", at.step, tpl.Prebuilt, err)
		}
	}
}

func TestSecretsStayOutOfTheDataFolder(t *testing.T) {
	r := newRig(t)
	clean := func(when string) {
		t.Helper()
		err := filepath.WalkDir(r.app.Store.Dir(), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			if strings.Contains(string(data), "s3cret") {
				t.Errorf("%s: a secret value is in %s", when, filepath.Base(p))
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
	r.hang(busySpec(), "create", "--name shop")
	clean("while creating")
	r.app.Engine.Cancel(r.app.Engine.List()[0].ID)

	// Output from the sandbox may contain anything.
	r.world.FailScript, r.world.FailText = "setup.sh", "password=s3cret-output"
	s := busySpec()
	s.Name = "other"
	if l := r.launch(s, ""); !strings.Contains(step(l, "setup").Error, "s3cret-output") {
		t.Errorf("the page should show what went wrong: %+v", step(l, "setup"))
	}
	r.app.Engine.Close()
	clean("after a failure")

	r = r.restart()
	r.do("POST", "/api/launches/"+r.app.Engine.List()[1].ID+"/retry", map[string]any{"env": map[string]string{"API_KEY": "s3cret-again"}})
	r.wait(r.app.Engine.List()[1].ID)
	r.app.Engine.Close()
	clean("after continuing")
}

func TestForgettingLaunches(t *testing.T) {
	r := newRig(t)
	r.world.FailScript = "git clone"
	a, b := busySpec(), busySpec()
	b.Name = "other"
	first, second := r.launch(a, ""), r.launch(b, "")
	r.do("DELETE", "/api/launches/"+first.ID, nil)
	r.do("DELETE", "/api/sandboxes/"+second.SandboxID, nil)
	r = r.restart()
	if left := r.app.Engine.List(); len(left) != 0 {
		t.Errorf("still there: %+v", left)
	}
	if len(r.world.Boxes) != 1 {
		t.Error("dismissing a launch must not touch its sandbox")
	}

	id := r.launch(request("old"), "").ID
	r.app.Engine.Close()
	saved, err := r.app.Store.Launches()
	if err != nil || len(saved) != 1 || saved[0].Request != nil {
		t.Fatalf("a finished launch needs no request: %+v %v", saved, err)
	}
	saved[0].StartedAt = time.Now().Add(-25 * time.Hour)
	if err := r.app.Store.SaveLaunches(saved); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.restart().app.Engine.Get(id); ok {
		t.Error("finished launches are only kept for a day")
	}
}

// task is the launch that the list says has yet to give Claude its first task.
func (r *rig) task() any {
	r.t.Helper()
	_, out := r.do("GET", "/api/sandboxes", nil)
	return out["list"].([]any)[0].(map[string]any)["task"]
}

func TestTheListSaysWhenTheFirstTaskIsStillToCome(t *testing.T) {
	for at, text := range map[string]string{"create": "--name shop", "packages": "job() {"} {
		t.Run(at, func(t *testing.T) {
			r := newRig(t)
			id := r.hang(busySpec(), at, text)
			if got := r.task(); got != id {
				t.Errorf("during the launch: %v", got)
			}
			r = r.restart()
			if got := r.task(); got != id {
				t.Errorf("after a restart: %v", got)
			}
			var env map[string]string
			if at == "create" {
				env = map[string]string{"API_KEY": "x"}
			}
			if l := r.retry(id, env); l.Status != launch.Done {
				t.Fatalf("the launch is %s", l.Status)
			}
			if got := r.task(); got != "" {
				t.Errorf("the task was given: %v", got)
			}
		})
	}
}

func TestATaskThatCouldNotBeGivenIsStillToCome(t *testing.T) {
	r := newRig(t)
	r.app.Engine.Prompt = func(context.Context, string, string, string) error { return errors.New("no answer") }
	s := request("shop")
	s.Claude.FirstPrompt = "Build it"
	l := r.launch(s, "")
	if l.Status != launch.Warning {
		t.Fatalf("the launch is %s", l.Status)
	}
	if got := r.task(); got != l.ID {
		t.Errorf("got %v", got)
	}
	r.app.Engine.Dismiss(l.ID)
	if got := r.task(); got != "" {
		t.Errorf("the launch is forgotten, got %v", got)
	}
}

func TestTheFirstTaskIsGivenOnce(t *testing.T) {
	r := newRig(t)
	r.world.FailScript = "setup.sh"
	l := r.launch(busySpec(), "")
	if l.Status != launch.Warning || step(l, "prompt").Status != launch.Done {
		t.Fatalf("%s %+v", l.Status, step(l, "prompt"))
	}
	r.world.FailScript, r.world.Hang = "", "setup.sh"
	if code, out := r.do("POST", "/api/launches/"+l.ID+"/retry", map[string]any{}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	r.stuck(l.ID, "setup")
	if got := r.task(); got != "" {
		t.Errorf("Claude already has its task, got %v", got)
	}
	r = r.restart()
	if l = r.retry(l.ID, nil); l.Status != launch.Done || step(l, "prompt").Status != launch.Done {
		t.Errorf("%s %+v", l.Status, step(l, "prompt"))
	}
	if len(r.prompts) != 0 {
		t.Error("the task was given again")
	}
}

func TestAnotherSandboxWithTheSameNameHasNoTaskToCome(t *testing.T) {
	r := newRig(t)
	r.hang(busySpec(), "create", "--name shop")
	r.world.Boxes = nil // the request never reached Docker
	r = r.restart()
	r.launch(request("shop"), "")
	if got := r.task(); got != "" {
		t.Errorf("got %v", got)
	}
}
