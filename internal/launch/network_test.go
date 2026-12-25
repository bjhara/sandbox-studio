package launch

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/fake"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/spec"
)

func TestRulesRepeatWhatTheAccountAllows(t *testing.T) {
	list := func(s ...string) []string { return s }
	for name, c := range map[string]struct {
		mode                      string
		accountAllow, accountDeny []string
		allow, deny               []string
		packages                  bool
		wantAllow, wantDeny       []string
	}{
		"open account":                {mode: "allow-all"},
		"open account, extra allowed": {mode: "allow-all", allow: list("a.com")},
		"open account, packages":      {mode: "allow-all", packages: true},
		"open account, one blocked":   {mode: "allow-all", allow: list("a.com"), deny: list("b.com"), accountDeny: list("c.com"), wantAllow: list("**"), wantDeny: list("b.com", "c.com")},
		"closed account":              {mode: "deny-all", wantAllow: list(alwaysAllowed)},
		"balanced account":            {mode: "deny-all", accountAllow: list("*.npmjs.org", "z.com"), accountDeny: list("c.com"), wantAllow: list("*.npmjs.org", alwaysAllowed, "z.com"), wantDeny: list("c.com")},
		"balanced account, own rules": {mode: "deny-all", accountAllow: list("z.com"), allow: list("a.com", "z.com"), deny: list("b.com"), wantAllow: list("a.com", alwaysAllowed, "z.com"), wantDeny: list("b.com")},
	} {
		w := fake.New()
		w.NetworkMode, w.AccountAllow, w.AccountDeny = c.mode, c.accountAllow, c.accountDeny
		e := &Engine{Sbx: &sbx.Client{Run: w}}
		o := sbx.CreateOptions{Allow: c.allow, Deny: c.deny}
		var entries []catalog.Entry
		if c.packages {
			entries, _ = catalog.Resolve([]spec.Package{{ID: "go"}})
		}
		if err := e.rules(t.Context(), &o, entries, func(string) {}); err != nil {
			t.Fatal(name, err)
		}
		if !slices.Equal(o.Allow, c.wantAllow) || !slices.Equal(o.Deny, c.wantDeny) {
			t.Errorf("%s: allow %v, deny %v", name, o.Allow, o.Deny)
		}
	}
}

func TestErrorsWaitForTheNetworkLog(t *testing.T) {
	w := fake.New()
	w.LogDelay = 1500 * time.Millisecond
	box := &fake.Box{ID: "sbx_1", Name: "box", Allow: []string{alwaysAllowed}}
	w.Boxes = append(w.Boxes, box)
	e := &Engine{Sbx: &sbx.Client{Run: w}}
	box.Reach("telemetry.example.com:443", true, time.Now().Add(-time.Hour))
	box.Reach("npm.example.com:443", true, time.Now())
	broken := errors.New("npm failed")

	err := e.explain(t.Context(), "sbx_1", time.Now(), broken, func(string) {})
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "blocked npm.example.com:443. ") {
		t.Errorf("got %v", err)
	}
	// Nothing to wait for if nothing can be blocked.
	box.Allow = []string{everything}
	if err := e.explain(t.Context(), "sbx_1", time.Now(), broken, func(l string) { t.Error(l) }); err != broken {
		t.Errorf("got %v", err)
	}
}

func TestAllowedHostsLeaveTheListWhenTheRuleWorks(t *testing.T) {
	w := fake.New()
	box := &fake.Box{ID: "sbx_1", Name: "box"}
	box.Reach("a.example.com", true, time.Now().Add(-time.Hour))
	w.Boxes = append(w.Boxes, box)
	e := &Engine{Sbx: &sbx.Client{Run: w}}
	for since, want := range map[time.Duration]int{time.Minute: 1, 8 * time.Minute: 0} {
		e.allowed = map[string]time.Time{"sbx_1 a.example.com": time.Now().Add(-since)}
		n, err := e.Network(t.Context(), "sbx_1")
		if err != nil || len(n.Blocked) != want {
			t.Errorf("%v after it was allowed: %+v %v", since, n.Blocked, err)
		}
	}
}
