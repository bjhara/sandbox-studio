package server

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjhara/sandbox-studio/internal/launch"
	"github.com/bjhara/sandbox-studio/internal/spec"
)

func TestBlockedHosts(t *testing.T) {
	r := newRig(t)
	r.world.NetworkMode = "deny-all"
	id := r.launch(request("box"), "").SandboxID
	box, at := r.world.Boxes[0], "/api/sandboxes/"+id+"/network"
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	box.Reach("slow.example.com", true, ago(time.Hour))
	box.Reach("npm.example.com:443", true, ago(time.Minute))
	box.Reach("npm.example.com:443", true, ago(2*time.Minute)) // by another rule
	box.Reach("fixed.example.com", true, ago(time.Hour))
	box.Reach("fixed.example.com", false, ago(time.Minute))

	blocked := func() string {
		t.Helper()
		code, out := r.do("GET", at, nil)
		if code != 200 {
			t.Fatal(code, out)
		}
		var s []string
		for _, x := range out["blocked"].([]any) {
			h := x.(map[string]any)
			line := h["host"].(string)
			if h["count"].(float64) == 6 {
				line += " twice"
			}
			if h["waiting"].(bool) {
				line += " waiting"
			}
			s = append(s, line)
		}
		return strings.Join(s, ", ")
	}
	if got := blocked(); got != "npm.example.com:443 twice, slow.example.com" {
		t.Errorf("got %s", got)
	}
	for _, wrong := range []string{"", "--force", "**", "*.example.com", "a.com,b.com", "a b"} {
		if code, _ := r.do("POST", at, map[string]string{"host": wrong}); code != 400 {
			t.Errorf("%q was accepted: %d", wrong, code)
		}
	}
	if code, out := r.do("POST", at, map[string]string{"host": "npm.example.com:443"}); code != 200 {
		t.Fatal(code, out)
	}
	if !slices.Contains(box.Allow, "npm.example.com:443") {
		t.Errorf("the rules are %v", box.Allow)
	}
	if got := blocked(); got != "npm.example.com:443 twice waiting, slow.example.com" {
		t.Errorf("got %s", got)
	}
	// Still blocked long after it was allowed, so another rule wins.
	box.Reach("npm.example.com:443", true, time.Now().Add(8*time.Minute))
	if got := blocked(); strings.Contains(got, "waiting") || !strings.Contains(got, "npm.example.com:443") {
		t.Errorf("got %s", got)
	}

	box.Allow = nil
	if code, out := r.do("POST", at, map[string]string{"host": "x.example.com"}); code != 502 || !strings.Contains(out["error"].(string), "can only be set when it is created") {
		t.Errorf("%d %v", code, out)
	}
}

func TestFailedStepsNameTheBlockedHosts(t *testing.T) {
	for at, text := range map[string]string{"packages": "job() {", "repo": "git clone", "setup": "setup.sh"} {
		r := newRig(t)
		r.world.FailScript = text
		s := request("box")
		s.Packages, s.Setup = []spec.Package{{ID: "go"}}, "make"
		s.Repo = spec.Repo{Mode: spec.RepoExisting, FullName: "octo/webshop"}
		s.Network.Deny = []string{"proxy.example.com"}
		if e := step(r.launch(s, ""), at).Error; !strings.HasPrefix(e, "Something failed. The network rules blocked proxy.example.com. ") {
			t.Errorf("%s: %q", at, e)
		}
		s.Name, s.Network.Deny = "open", nil
		if e := step(r.launch(s, ""), at).Error; e != "Something failed" {
			t.Errorf("%s without blocked hosts: %q", at, e)
		}
	}
}

func TestAllowingAHostRemovesTheRuleThatBlocksIt(t *testing.T) {
	r := newRig(t)
	s := request("box")
	s.Network.Deny = []string{"ads.example.com", "npm.example.com:443", "other.example.com"}
	id := r.launch(s, "").SandboxID
	box := r.world.Boxes[0]
	for _, h := range []string{"ads.example.com:443", "npm.example.com:443"} {
		if code, out := r.do("POST", "/api/sandboxes/"+id+"/network", map[string]string{"host": h}); code != 200 {
			t.Fatal(code, out)
		}
		if !slices.Contains(box.Allow, h) {
			t.Errorf("%s is not allowed: %v", h, box.Allow)
		}
	}
	if !slices.Equal(box.Deny, []string{"other.example.com"}) {
		t.Errorf("still denied: %v", box.Deny)
	}
	r.world.AccountDeny = []string{"evil.example.com"}
	if code, out := r.do("POST", "/api/sandboxes/"+id+"/network", map[string]string{"host": "evil.example.com:443"}); code != 502 || !strings.Contains(out["error"].(string), "belongs to your Docker account") {
		t.Errorf("%d %v", code, out)
	}
}

func TestPatternsAreOnlyRemovedWhenTheUserAgrees(t *testing.T) {
	r := newRig(t)
	s := request("box")
	s.Network.Deny = []string{"*.example.com", "**.example.com", "*.other.org"}
	id := r.launch(s, "").SandboxID
	box := r.world.Boxes[0]
	before := slices.Clone(box.Allow)
	allow := func(agreed ...string) (int, map[string]any) {
		return r.do("POST", "/api/sandboxes/"+id+"/network", map[string]any{"host": "www.example.com:443", "agreed": agreed})
	}
	for _, agreed := range [][]string{nil, {"*.example.com"}, {"*.other.org"}} {
		code, out := allow(agreed...)
		// All of them every time, so that agreeing to the answer is enough.
		if code != 200 || !slices.Equal(out["patterns"].([]any), []any{"**.example.com", "*.example.com"}) {
			t.Errorf("agreed to %v: %d %v", agreed, code, out)
		}
		if len(box.Deny) != 3 || !slices.Equal(box.Allow, before) {
			t.Fatalf("agreed to %v, and the rules were changed: %v %v", agreed, box.Allow, box.Deny)
		}
	}
	// Nothing was allowed, so the page must not say so.
	_, out := r.do("GET", "/api/sandboxes/"+id+"/network", nil)
	for _, h := range out["blocked"].([]any) {
		if h.(map[string]any)["waiting"].(bool) {
			t.Errorf("waiting for %v", h)
		}
	}
	if code, out := allow("*.example.com", "**.example.com", "*.other.org"); code != 200 || len(out["patterns"].([]any)) != 0 {
		t.Errorf("%d %v", code, out)
	}
	if !slices.Equal(box.Deny, []string{"*.other.org"}) || !slices.Contains(box.Allow, "www.example.com:443") {
		t.Errorf("the rules are %v %v", box.Allow, box.Deny)
	}

	// The account's rules stay, whatever the user agrees to here.
	r.world.AccountDeny, before = []string{"*.example.com"}, slices.Clone(box.Allow)
	if code, out := allow("*.example.com"); code != 502 || !strings.Contains(out["error"].(string), "*.example.com blocks www.example.com:443. It belongs to your Docker account") {
		t.Errorf("%d %v", code, out)
	}
	if !slices.Equal(box.Allow, before) {
		t.Errorf("the rules were changed: %v", box.Allow)
	}
}

func TestARuleThatWasJustRemovedIsNoObstacle(t *testing.T) {
	r := newRig(t)
	s := request("box")
	s.Network.Deny = []string{"**.example.com", "www.example.com"}
	id := r.launch(s, "").SandboxID
	box := r.world.Boxes[0]
	for _, host := range []string{"api.example.com:443", "www.example.com:443", "www.example.com:443"} {
		code, out := r.do("POST", "/api/sandboxes/"+id+"/network", map[string]any{"host": host, "agreed": []string{"**.example.com"}})
		if code != 200 || len(out["patterns"].([]any)) != 0 || !slices.Contains(box.Allow, host) {
			t.Errorf("%s: %d %v %v", host, code, out, box.Allow)
		}
		box.Removed = []string{"**.example.com", "www.example.com"}
	}
	if len(box.Deny) != 0 {
		t.Errorf("still denied: %v", box.Deny)
	}
}

func TestRulesCanBeChangedLater(t *testing.T) {
	r := newRig(t)
	if r.launch(request("open"), "").Status != launch.Done || len(r.world.Boxes[0].Allow) != 0 {
		t.Error("an account that allows everything needs no rules")
	}
	r.world.NetworkMode = "deny-all"
	r.launch(request("closed"), "")
	if code, out := r.do("POST", "/api/sandboxes/"+r.world.Boxes[1].ID+"/network", map[string]string{"host": "example.com"}); code != 200 {
		t.Errorf("%d %v", code, out)
	}
}
