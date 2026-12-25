package launch

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/sbx"
)

// settle is how long a running sandbox may need to pick up a new rule.
const settle = 5 * time.Minute

// alwaysAllowed is given to sandboxes that would have no rules of their own.
// Docker only lets the rules of a sandbox be changed later if it was created
// with one, and every sandbox needs this host.
const alwaysAllowed = "api.anthropic.com:443"

// Host is a host that something in a sandbox tried to reach.
type Host struct {
	sbx.Attempt
	// Waiting means that the user has allowed it, but that it may not work yet.
	Waiting bool `json:"waiting"`
}

// Network is what the network rules did to a sandbox.
type Network struct {
	Blocked []Host        `json:"blocked"`
	Allowed []sbx.Attempt `json:"allowed"`
}

// Network returns the hosts that are blocked now and those that were reached.
func (e *Engine) Network(ctx context.Context, sandboxID string) (Network, error) {
	t, err := e.Sbx.Traffic(ctx, sandboxID)
	if err != nil {
		return Network{}, err
	}
	out := Network{Blocked: []Host{}, Allowed: t.Allowed}
	for _, b := range t.Blocked {
		// The list also holds what was blocked before the rules were changed.
		if slices.ContainsFunc(t.Allowed, func(a sbx.Attempt) bool { return a.Host == b.Host && a.LastSeen.After(b.LastSeen) }) {
			continue
		}
		h := Host{Attempt: b}
		if at := e.allowedAt(sandboxID, b.Host); !at.IsZero() && b.LastSeen.Before(at.Add(settle)) {
			if time.Since(at) > settle {
				continue
			}
			h.Waiting = true
		}
		out.Blocked = append(out.Blocked, h)
	}
	return out, nil
}

// Allow opens a host for one sandbox.
func (e *Engine) Allow(ctx context.Context, sandboxID, host string) error {
	if err := e.Sbx.Allow(ctx, sandboxID, host); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.allowed == nil {
		e.allowed = map[string]time.Time{}
	}
	e.allowed[sandboxID+" "+host] = time.Now()
	return nil
}

func (e *Engine) allowedAt(sandboxID, host string) time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.allowed[sandboxID+" "+host]
}

// openHosts allows what the installers need when the account blocks by default.
func (e *Engine) openHosts(ctx context.Context, o *sbx.CreateOptions, entries []catalog.Entry, log func(string)) {
	mode, err := e.Sbx.NetworkMode(ctx)
	if err != nil || mode == "allow-all" {
		return
	}
	if hosts := catalog.Hosts(entries); len(hosts) > 0 {
		log("Your account blocks unknown hosts, so the hosts your packages need are allowed")
		o.Allow = append(o.Allow, hosts...)
	}
	if len(o.Allow)+len(o.Deny) == 0 {
		o.Allow = []string{alwaysAllowed}
	}
}

// explain adds the hosts that were blocked to the error of a step that uses the
// network, since programs seldom say that this was the reason.
func (e *Engine) explain(ctx context.Context, sandboxID string, err error) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	n, nerr := e.Network(ctx, sandboxID)
	if nerr != nil || len(n.Blocked) == 0 {
		return err
	}
	const most = 5
	var names []string
	for _, h := range n.Blocked[:min(most, len(n.Blocked))] {
		names = append(names, h.Host)
	}
	if more := len(n.Blocked) - most; more > 0 {
		names = append(names, fmt.Sprintf("%d more", more))
	}
	return fmt.Errorf("%w. The network rules blocked %s. If this step needs that, open the sandbox, allow it under Network and try again after a few minutes", err, strings.Join(names, ", "))
}
