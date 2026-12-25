package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/spec"
)

const launchesFile = "launches.json"

// Launch is what is kept about a launch, so it can continue after a restart.
type Launch struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"`
	Name      string       `json:"name"`
	SandboxID string       `json:"sandboxId,omitempty"`
	Repo      string       `json:"repo,omitempty"`
	Status    string       `json:"status"`
	StartedAt time.Time    `json:"startedAt"`
	Steps     []LaunchStep `json:"steps"`
	// Tried is set while it is unknown whether something was created.
	Tried time.Time `json:"tried"`
	// Needs names the variables whose values the user has to type again.
	Needs []string `json:"needs,omitempty"`
	// Request is nil when the launch has nothing left to do.
	Request *Request `json:"request,omitempty"`
}

// LaunchStep is how far one step got. Its output is not kept, because the
// programs of the user can print secrets.
type LaunchStep struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
}

// Request is what a launch was asked to make.
type Request struct {
	Spec         spec.Spec `json:"spec"`
	Template     string    `json:"template,omitempty"`
	TemplateName string    `json:"templateName,omitempty"`
	// Snapshot is the image to start from, or the one a prebuild makes.
	Snapshot string `json:"snapshot,omitempty"`
}

// Launches returns what SaveLaunches saved.
func (s *Store) Launches() ([]Launch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(s.dir, launchesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Launch
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", launchesFile, err)
	}
	return out, nil
}

// SaveLaunches replaces the saved launches. The values of environment variables
// are left out, whatever the caller passes in.
func (s *Store) SaveLaunches(all []Launch) error {
	out := make([]Launch, len(all))
	for i, l := range all {
		out[i] = withoutValues(l)
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(filepath.Join(s.dir, launchesFile), data)
}

func withoutValues(l Launch) Launch {
	if l.Request == nil {
		return l
	}
	r := *l.Request
	r.Spec.Env = slices.Clone(r.Spec.Env)
	l.Needs, l.Steps, l.Request = slices.Clone(l.Needs), slices.Clone(l.Steps), &r
	for i, v := range r.Spec.Env {
		if v.Value == "" {
			continue
		}
		r.Spec.Env[i].Value = ""
		if !slices.Contains(l.Needs, v.Key) {
			l.Needs = append(l.Needs, v.Key)
		}
		for j := range l.Steps {
			l.Steps[j].Error = strings.ReplaceAll(l.Steps[j].Error, v.Value, "…")
		}
	}
	return l
}
