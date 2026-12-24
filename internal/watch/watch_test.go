package watch

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/bjhara/sandbox-studio/internal/fake"
	"github.com/bjhara/sandbox-studio/internal/logs"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/script"
	"github.com/bjhara/sandbox-studio/internal/store"
)

// scene is one running sandbox that has been idle since it was made. Time is
// simulated.
type scene struct {
	*testing.T
	w     *Watcher
	box   *fake.Box
	world *fake.World
}

func (s *scene) pass(d time.Duration) {
	s.Helper()
	for range int(d / interval) {
		time.Sleep(interval)
		if err := s.w.Check(s.Context()); err != nil {
			s.Fatal(err)
		}
		synctest.Wait()
	}
}

func (s *scene) is(status string) {
	s.Helper()
	if s.box.Status != status {
		s.Fatalf("the sandbox is %s, want %s: %+v", s.box.Status, status, s.w.Get("sbx_1"))
	}
}

func TestIdleSandboxesAreStopped(t *testing.T) {
	const hour, minute = time.Hour, time.Minute
	// always checks that a sandbox in some state keeps running.
	always := func(set func(*fake.Box)) func(*scene) {
		return func(s *scene) {
			set(s.box)
			s.pass(5 * hour)
			s.is("running")
		}
	}
	for name, tt := range map[string]struct {
		idleStop string
		play     func(*scene)
	}{
		"after the chosen time": {"1h", func(s *scene) {
			s.pass(59 * minute)
			s.is("running")
			if at := s.w.Get("sbx_1").StopsAt; at == nil || time.Until(*at) > 2*minute {
				s.Errorf("the page must know when it stops, got %v", at)
			}
			s.pass(2 * minute)
			s.is("stopped")
			s.pass(minute)
			if !s.w.Get("sbx_1").WasIdle {
				s.Error("the page must know why it stopped")
			}
		}},
		"never": {"never", always(func(*fake.Box) {})},
		"not when made before the choice existed": {"", always(func(*fake.Box) {})},
		"not when Claude tells nothing":           {"1h", always(func(b *fake.Box) { b.Activity.Claude = "" })},
		"not while a build runs":                  {"1h", always(func(b *fake.Box) { b.Activity.Load = 1.5 })},
		"not with an editor connected":            {"1h", always(func(b *fake.Box) { b.Activity.Editor = true })},
		"not while someone types":                 {"1h", always(func(b *fake.Box) { b.Activity.Typed = 60 })},
		"but with a forgotten shell": {"1h", func(s *scene) {
			s.box.Activity.Typed = 9000
			s.pass(62 * minute)
			s.is("stopped")
		}},
		"not while Claude works": {"1h", func(s *scene) {
			s.box.Activity.Claude = script.ClaudeWorking
			s.pass(5 * hour)
			s.is("running")
			s.box.Activity.Claude, s.box.ClaudeAt = script.ClaudeWaiting, time.Now()
			s.pass(59 * minute)
			s.is("running")
			s.pass(2 * minute)
			s.is("stopped")
		}},
		"later when asked to keep it": {"1h", func(s *scene) {
			s.pass(50 * minute)
			s.w.Touch("sbx_1")
			s.pass(50 * minute)
			s.is("running")
			s.pass(11 * minute)
			s.is("stopped")
		}},
		"not right after the computer wakes up": {"1h", func(s *scene) {
			s.pass(10 * minute)
			time.Sleep(8 * hour)
			s.pass(10 * minute)
			s.is("running")
		}},
		"not right after a start from a terminal": {"1h", func(s *scene) {
			s.pass(62 * minute)
			s.is("stopped")
			s.box.Status = "running"
			s.pass(10 * minute)
			s.is("running")
			if s.w.Get("sbx_1").WasIdle {
				s.Error("it is running again")
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { tt.play(newScene(t, store.Memory{IdleStop: tt.idleStop}, 0)) })
		})
	}
}

// newScene makes a sandbox with a time limit, or without one if it is zero.
func newScene(t *testing.T, m store.Memory, ttl time.Duration) *scene {
	t.Helper()
	world := fake.New()
	box := &fake.Box{ID: "sbx_1", Name: "box", Status: "running", ClaudeAt: time.Now(), TTL: ttl,
		Activity: script.Activity{Claude: script.ClaudeDone, Typed: -1}}
	if ttl > 0 {
		end := time.Now().Add(ttl)
		box.ExpiresAt, m.Deadline = &end, end
	}
	world.Boxes = []*fake.Box{box}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Remember("sbx_1", &m); err != nil {
		t.Fatal(err)
	}
	w := &Watcher{Sbx: &sbx.Client{Run: world}, Store: st, Log: logs.Discard, Launching: func(string) bool { return false }}
	return &scene{t, w, box, world}
}

// Docker starts its countdown over at every look, so it alone would never end.
func TestTheTimeLimitHoldsWhileTheAppIsLooking(t *testing.T) {
	const hour, minute = time.Hour, time.Minute
	never := store.Memory{IdleStop: "never", OnTimeout: "stop"}
	for name, play := range map[string]func(*testing.T){
		"stop": func(t *testing.T) {
			s := newScene(t, never, 2*hour)
			s.box.Activity.Claude = script.ClaudeWorking
			s.pass(119 * minute)
			s.is("running")
			if left := time.Until(*s.box.ExpiresAt); left < 110*minute {
				t.Fatalf("the fake must renew like Docker does, but has %v left", left)
			}
			s.pass(2 * minute)
			s.is("stopped")
			if s.w.Get("sbx_1").WasIdle {
				t.Error("it was not idle")
			}
			// Started again, it gets the time Docker gives it.
			end := time.Now().Add(2 * hour)
			s.box.Status, s.box.ExpiresAt = "running", &end
			s.pass(119 * minute)
			s.is("running")
			s.pass(2 * minute)
			s.is("stopped")
		},
		"delete": func(t *testing.T) {
			s := newScene(t, store.Memory{IdleStop: "never", OnTimeout: "delete"}, hour)
			s.pass(59 * minute)
			if len(s.world.Boxes) != 1 {
				t.Fatal("deleted too early")
			}
			s.pass(2 * minute)
			if len(s.world.Boxes) != 0 {
				t.Fatal("it must be deleted")
			}
			if all, err := s.w.Store.Memories(); err != nil || len(all) != 0 {
				t.Errorf("it must be forgotten: %v %v", all, err)
			}
		},
		"an old answer after a start is not used": func(t *testing.T) {
			s := newScene(t, never, hour)
			s.box.Status = "stopped"
			s.pass(3 * hour)
			s.box.Status, s.box.TTL = "running", 0
			s.pass(10 * minute)
			s.is("running")
		},
		"used while the app was closed": func(t *testing.T) {
			s := newScene(t, never, hour)
			s.pass(30 * minute)
			time.Sleep(40 * minute)
			end := time.Now().Add(50 * minute)
			s.box.ExpiresAt, s.box.TTL = &end, 0
			s.pass(49 * minute)
			s.is("running")
			s.pass(2 * minute)
			s.is("stopped")
		},
	} {
		t.Run(name, func(t *testing.T) { synctest.Test(t, play) })
	}
}
