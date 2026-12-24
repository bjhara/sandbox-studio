// Package watch keeps an eye on running sandboxes. The page shows what Claude is
// doing in them, and those that nobody uses are stopped to save money.
package watch

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/script"
	"github.com/bjhara/sandbox-studio/internal/store"
)

const (
	interval = 15 * time.Second
	// pause is the interval when Docker cannot be asked, for example when
	// nobody is signed in.
	pause = time.Minute
	// gap is a time without looks after which nothing is known, for example
	// because the computer was asleep.
	gap = 5 * time.Minute
	// quiet is the load average of a machine that does nothing of note.
	quiet = 0.5
)

// Status is what is known about a sandbox.
type Status struct {
	// Claude is one of the states in the script package, or empty.
	Claude string `json:"claude"`
	// ClaudeSince is when that state began.
	ClaudeSince time.Time `json:"claudeSince"`
	// StopsAt is when the sandbox will be stopped if nothing happens.
	StopsAt *time.Time `json:"stopsAt"`
	// WasIdle says that the app stopped the sandbox because nothing happened.
	WasIdle bool `json:"wasIdle"`

	stopped bool
}

// Watcher looks into the sandboxes this app has made.
type Watcher struct {
	Sbx   *sbx.Client
	Store *store.Store
	Log   *slog.Logger
	// Launching reports whether a sandbox is still being prepared.
	Launching func(id string) bool
	// Every is the time between looks. Zero means the default.
	Every time.Duration

	mu   sync.Mutex
	seen map[string]Status
	last time.Time
	// used is when each sandbox was last known to be in use.
	used map[string]time.Time
	// idled holds the sandboxes the app has stopped.
	idled map[string]bool
}

// Run watches until the context ends.
func (w *Watcher) Run(ctx context.Context) {
	for {
		next := interval
		if w.Every > 0 {
			next = w.Every
		}
		if err := w.Check(ctx); err != nil {
			next = pause
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}

// Get returns the latest status of a sandbox.
func (w *Watcher) Get(id string) Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.seen[id]
}

// Touch notes that someone is using a sandbox right now.
func (w *Watcher) Touch(id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.used == nil {
		w.used = map[string]time.Time{}
	}
	w.used[id] = time.Now()
	if s, ok := w.seen[id]; ok {
		s.StopsAt = nil
		w.seen[id] = s
	}
}

// Check looks at every running sandbox once. The list is fetched right before,
// because any command would start a sandbox that is stopped.
func (w *Watcher) Check(ctx context.Context) error {
	known, err := w.Store.Memories()
	if err != nil {
		return err
	}
	if len(known) == 0 {
		return nil
	}
	all, err := w.Sbx.List(ctx)
	if err != nil {
		return err
	}
	w.mu.Lock()
	if time.Since(w.last) > gap {
		w.seen, w.used = nil, nil
	}
	w.last = time.Now()
	w.mu.Unlock()

	var wg sync.WaitGroup
	var mu sync.Mutex
	now := map[string]Status{}
	for _, b := range all {
		m, ours := known[b.ID]
		if !ours || w.Launching(b.ID) {
			continue
		}
		if b.Status != "running" {
			w.mu.Lock()
			now[b.ID] = Status{WasIdle: w.idled[b.ID], stopped: true}
			w.mu.Unlock()
			continue
		}
		wg.Go(func() {
			s := w.look(ctx, b, m)
			mu.Lock()
			defer mu.Unlock()
			now[b.ID] = s
		})
	}
	wg.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seen = now
	return nil
}

func (w *Watcher) look(ctx context.Context, b sbx.Sandbox, m store.Memory) Status {
	old, known := w.running(b.ID)
	if !known {
		// It has just started, or the app has.
		w.Touch(b.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := w.Sbx.Look(ctx, b.ID, script.Probe)
	if err != nil {
		return old
	}
	a, err := script.ParseActivity(out)
	if err != nil {
		w.Log.Warn("could not read the activity of a sandbox", "name", b.Name, "error", err)
		return old
	}
	s := Status{Claude: a.Claude}
	if a.Claude != "" {
		s.ClaudeSince = secondsAgo(a.Age)
		// Rounding must not make the same moment look like a new one.
		if old.Claude == a.Claude && s.ClaudeSince.Sub(old.ClaudeSince).Abs() <= 2*time.Second {
			s.ClaudeSince = old.ClaudeSince
		}
	}
	limit, err := time.ParseDuration(m.IdleStop)
	if err != nil {
		return s // "never", or unknown
	}
	stops := w.lastUse(b.ID, a, s.ClaudeSince).Add(limit)
	if busy(a) {
		return s
	}
	s.StopsAt = &stops
	if !time.Now().Before(stops) {
		go w.stop(b, limit)
	}
	return s
}

// running returns the previous status of a sandbox, if it was running then.
func (w *Watcher) running(id string) (Status, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.idled, id)
	s, ok := w.seen[id]
	if !ok || s.stopped {
		return Status{}, false
	}
	return s, true
}

// busy reports whether something is going on right now. Without news from
// Claude the sandbox gets the benefit of the doubt.
func busy(a script.Activity) bool {
	return a.Claude == "" || a.Claude == script.ClaudeWorking || a.Editor || a.Load >= quiet
}

// lastUse works out when a sandbox was last in use, and remembers it.
func (w *Watcher) lastUse(id string, a script.Activity, claude time.Time) time.Time {
	latest := claude
	if a.Typed >= 0 {
		latest = later(latest, secondsAgo(a.Typed))
	}
	if busy(a) {
		latest = time.Now()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.used[id] = later(w.used[id], latest)
	return w.used[id]
}

func (w *Watcher) stop(b sbx.Sandbox, limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	// A second attempt waits a full period.
	w.Touch(b.ID)
	w.Log.Info("stopping an idle sandbox", "name", b.Name, "idle", limit)
	if err := w.Sbx.Stop(ctx, b.ID); err != nil {
		return // already in the log
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.idled == nil {
		w.idled = map[string]bool{}
	}
	w.idled[b.ID] = true
}

func secondsAgo(n int) time.Time {
	return time.Now().Add(-time.Duration(n) * time.Second).Truncate(time.Second)
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
