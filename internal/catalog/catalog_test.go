package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/bjhara/sandbox-studio/internal/spec"
)

func TestCatalogueIsConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range All {
		if seen[e.ID] {
			t.Errorf("%s is listed twice", e.ID)
		}
		seen[e.ID] = true
		if e.Name == "" || e.Group == "" || e.Description == "" {
			t.Errorf("%s lacks a name, group or description", e.ID)
		}
		if len(e.Mise)+len(e.Apt) == 0 && e.Run == "" {
			t.Errorf("%s installs nothing", e.ID)
		}
		if len(e.Versions) > 0 && !slices.Contains(e.Versions, e.Default) {
			t.Errorf("%s: default %q is not a choice", e.ID, e.Default)
		}
		text := strings.Join(e.Mise, "") + strings.Join(e.Apt, "") + e.Run
		if (len(e.Versions) > 0) != strings.Contains(text, "{v}") {
			t.Errorf("%s: the version choice is not used", e.ID)
		}
		for _, n := range e.Needs {
			if _, ok := find(n); !ok {
				t.Errorf("%s needs unknown %s", e.ID, n)
			}
		}
	}
}

func TestResolve(t *testing.T) {
	got, err := Resolve([]spec.Package{{ID: "playwright"}, {ID: "node", Version: "24"}, {ID: "rust"}})
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, e := range got {
		labels = append(labels, e.Label())
	}
	if want := "Node.js 24|Rust stable|C/C++ compiler|Playwright"; strings.Join(labels, "|") != want {
		t.Errorf("got %v, want %s", labels, want)
	}
	if got[0].Mise[0] != "node@24" {
		t.Errorf("version not filled in: %v", got[0].Mise)
	}
	for _, bad := range []spec.Package{{ID: "nope"}, {ID: "node", Version: "1; rm -rf /"}} {
		if _, err := Resolve([]spec.Package{bad}); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}
