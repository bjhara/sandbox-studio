// Package catalog lists the software a sandbox can be created with.
package catalog

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/bjhara/sandbox-studio/internal/spec"
)

//go:embed catalog.yaml
var source []byte

// Entry is one installable package. See catalog.yaml for what the fields mean.
type Entry struct {
	ID          string            `json:"id" yaml:"id"`
	Name        string            `json:"name" yaml:"name"`
	Group       string            `json:"group" yaml:"group"`
	Description string            `json:"description" yaml:"description"`
	Versions    []string          `json:"versions" yaml:"versions"`
	Labels      map[string]string `json:"labels" yaml:"labels"`
	Default     string            `json:"default" yaml:"default"`
	Needs       []string          `json:"needs" yaml:"needs"`
	Mise        []string          `json:"-" yaml:"mise"`
	Apt         []string          `json:"-" yaml:"apt"`
	Libs        []string          `json:"-" yaml:"libs"`
	Run         string            `json:"-" yaml:"run"`
	Start       string            `json:"-" yaml:"start"`
	Ignore      []string          `json:"-" yaml:"ignore"`
	Hosts       []string          `json:"-" yaml:"hosts"`
}

// All returns the catalogue in display order.
var All = mustLoad()

func mustLoad() []Entry {
	var out []Entry
	if err := yaml.UnmarshalWithOptions(source, &out, yaml.Strict()); err != nil {
		panic(fmt.Sprintf("catalog.yaml: %v", err))
	}
	return out
}

func find(id string) (Entry, bool) {
	i := slices.IndexFunc(All, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return Entry{}, false
	}
	return All[i], true
}

// Resolve expands a selection: it fills in versions, adds what the chosen
// packages need, and returns entries in catalogue order.
func Resolve(selected []spec.Package) ([]Entry, error) {
	versions := map[string]string{}
	var add func(id, version string) error
	add = func(id, version string) error {
		e, ok := find(id)
		if !ok {
			return fmt.Errorf("unknown package %q", id)
		}
		if version != "" && !slices.Contains(e.Versions, version) {
			return fmt.Errorf("%s has no version %q", e.Name, version)
		}
		if have, seen := versions[id]; !seen || have == "" {
			versions[id] = version
		}
		for _, n := range e.Needs {
			if _, seen := versions[n]; seen {
				continue
			}
			if err := add(n, ""); err != nil {
				return err
			}
		}
		return nil
	}
	for _, p := range selected {
		if err := add(p.ID, p.Version); err != nil {
			return nil, err
		}
	}
	var out []Entry
	for _, e := range All {
		v, ok := versions[e.ID]
		if !ok {
			continue
		}
		if v == "" {
			v = e.Default
		}
		out = append(out, e.at(v))
	}
	return out, nil
}

func (e Entry) at(v string) Entry {
	fill := func(in []string) []string {
		out := make([]string, len(in))
		for i, s := range in {
			out[i] = strings.ReplaceAll(s, "{v}", v)
		}
		return out
	}
	e.Default = v
	e.Mise, e.Apt = fill(e.Mise), fill(e.Apt)
	e.Run = strings.ReplaceAll(e.Run, "{v}", v)
	e.Start = strings.ReplaceAll(e.Start, "{v}", v)
	return e
}

// Label describes an entry with its version, such as "Python 3.14".
func (e Entry) Label() string {
	if len(e.Versions) == 0 {
		return e.Name
	}
	return e.Name + " " + e.Default
}

// baseHosts are needed by the installers themselves.
var baseHosts = []string{
	"mise.run:443", "mise.jdx.dev:443", "mise-versions.jdx.dev:443",
	"github.com:443", "api.github.com:443", "objects.githubusercontent.com:443",
	"release-assets.githubusercontent.com:443", "deb.debian.org:80", "dhi.io:80", "dhi.io:443",
}

// Hosts returns every host the entries need, for accounts that block by default.
func Hosts(entries []Entry) []string {
	out := slices.Clone(baseHosts)
	for _, e := range entries {
		out = append(out, e.Hosts...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Gitignore builds the .gitignore of a new repository.
func Gitignore(entries []Entry) string {
	var b strings.Builder
	b.WriteString("# Editors and operating systems\n.idea/\n.vscode/\n.DS_Store\nThumbs.db\n\n# Secrets\n.env\n.env.*\n!.env.example\n")
	seen := map[string]bool{}
	for _, e := range entries {
		var lines []string
		for _, l := range e.Ignore {
			if !seen[l] {
				seen[l] = true
				lines = append(lines, l)
			}
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "\n# %s\n%s\n", e.Name, strings.Join(lines, "\n"))
		}
	}
	return b.String()
}
