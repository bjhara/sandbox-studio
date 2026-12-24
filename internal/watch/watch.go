// Package watch keeps an eye on running sandboxes, so the page can say what
// Claude is doing in each of them.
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
)

// Status is what is known about a running sandbox.
type Status struct {
	// Claude is one of the states in the script package, or empty.
	Claude string `json:"claude"`
	// ClaudeSince is when that state began.
	ClaudeSince time.Time `json:"claudeSince"`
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
	var wg sync.WaitGroup
	var mu sync.Mutex
	now := map[string]Status{}
	for _, b := range all {
		if _, ours := known[b.ID]; !ours || b.Status != "running" || w.Launching(b.ID) {
			continue
		}
		wg.Go(func() {
			s, ok := w.look(ctx, b)
			if !ok {
				s = w.Get(b.ID)
			}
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

func (w *Watcher) look(ctx context.Context, b sbx.Sandbox) (Status, bool) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := w.Sbx.Look(ctx, b.ID, script.Probe)
	if err != nil {
		return Status{}, false
	}
	a, err := script.ParseActivity(out)
	if err != nil {
		w.Log.Warn("could not read the activity of a sandbox", "name", b.Name, "error", err)
		return Status{}, false
	}
	if a.Claude == "" {
		return Status{}, true
	}
	since := time.Now().Add(-time.Duration(a.Age) * time.Second).Truncate(time.Second)
	// Rounding must not make the same moment look like a new one.
	if old := w.Get(b.ID); old.Claude == a.Claude && since.Sub(old.ClaudeSince).Abs() <= 2*time.Second {
		since = old.ClaudeSince
	}
	return Status{Claude: a.Claude, ClaudeSince: since}, true
}
