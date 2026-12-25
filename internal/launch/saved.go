package launch

import (
	"slices"
	"time"

	"github.com/bjhara/sandbox-studio/internal/store"
)

// save writes all launches to disk, so they survive a restart.
func (e *Engine) save() {
	e.saving.Lock()
	defer e.saving.Unlock()
	if e.closed {
		return
	}
	e.mu.Lock()
	all := slices.Clone(e.launches)
	e.mu.Unlock()
	out := make([]store.Launch, len(all))
	for i, l := range all {
		out[i] = l.saved()
	}
	if err := e.Store.SaveLaunches(out); err != nil && e.Log != nil {
		e.Log.Error("could not save the launches", "error", err)
	}
}

func (l *Launch) saved() store.Launch {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := store.Launch{
		ID: l.ID, Kind: l.Kind, Name: l.Name, SandboxID: l.SandboxID, Repo: l.Repo, Status: l.Status,
		StartedAt: l.StartedAt, Tried: l.tried, Needs: slices.Clone(l.Needs),
	}
	if l.req != nil && l.Status != Done {
		req := *l.req
		out.Request = &req
	}
	for _, s := range l.Steps {
		v := store.LaunchStep{ID: s.ID, Title: s.Title, Status: s.Status, Error: s.Error, StartedAt: s.StartedAt, EndedAt: s.EndedAt}
		if s.ID == "setup" && v.Error != "" {
			// This is output from the user's own commands.
			v.Error = "Your setup commands failed"
		}
		out.Steps = append(out.Steps, v)
	}
	return out
}

// Load brings back the launches from before the app was closed. Those that were
// running have stopped, and can be continued with Retry.
func (e *Engine) Load() error {
	all, err := e.Store.Launches()
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, v := range all {
		if l := e.restore(v); !old(l) {
			e.launches = append(e.launches, l)
		}
	}
	return nil
}

func (e *Engine) restore(v store.Launch) *Launch {
	l := &Launch{
		ID: v.ID, Kind: v.Kind, Name: v.Name, SandboxID: v.SandboxID, Repo: v.Repo, Status: v.Status,
		StartedAt: v.StartedAt, req: v.Request, tried: v.Tried,
	}
	if l.SandboxID == "" && l.req != nil {
		l.Needs = v.Needs
	}
	// A new version of the app may have other steps or packages.
	if l.req == nil || e.plan(l) != nil {
		for _, s := range v.Steps {
			l.Steps = append(l.Steps, &Step{ID: s.ID, Title: s.Title, Status: Waiting})
		}
	}
	for _, s := range l.Steps {
		s.Lines = []string{}
		if i := slices.IndexFunc(v.Steps, func(x store.LaunchStep) bool { return x.ID == s.ID }); i >= 0 {
			was := v.Steps[i]
			s.Status, s.Error, s.StartedAt, s.EndedAt = was.Status, was.Error, was.StartedAt, was.EndedAt
		}
	}
	if l.Status != Running {
		return l
	}
	i := slices.IndexFunc(l.Steps, func(s *Step) bool { return s.Status == Running || s.Status == Waiting })
	if i < 0 {
		// Everything was done, but there was no time to write that down.
		l.Status = Done
		if slices.ContainsFunc(l.Steps, func(s *Step) bool { return s.Status == Warning }) {
			l.Status = Warning
		}
		return l
	}
	s := l.Steps[i]
	s.Status, s.Error, s.EndedAt = Failed, "Sandbox Studio was closed before this was finished", time.Time{}
	l.Status, l.Interrupted = Failed, true
	return l
}

// Close stops writing to disk. What is running is about to fail because the app
// is closing, and that must not be saved as the result.
func (e *Engine) Close() {
	e.saving.Lock()
	defer e.saving.Unlock()
	e.closed = true
}
