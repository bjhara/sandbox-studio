package launch

import (
	"testing"
	"time"

	"github.com/bjhara/sandbox-studio/internal/fake"
	"github.com/bjhara/sandbox-studio/internal/sbx"
)

func TestAllowedHostsLeaveTheListWhenTheRuleWorks(t *testing.T) {
	w := fake.New()
	box := &fake.Box{ID: "sbx_1", Name: "box"}
	box.Reach("a.example.com", true, time.Now().Add(-time.Hour))
	w.Boxes = append(w.Boxes, box)
	e := &Engine{Sbx: &sbx.Client{Run: w}}
	for since, want := range map[time.Duration]int{time.Minute: 1, 6 * time.Minute: 0} {
		e.allowed = map[string]time.Time{"sbx_1 a.example.com": time.Now().Add(-since)}
		n, err := e.Network(t.Context(), "sbx_1")
		if err != nil || len(n.Blocked) != want {
			t.Errorf("%v after it was allowed: %+v %v", since, n.Blocked, err)
		}
	}
}
