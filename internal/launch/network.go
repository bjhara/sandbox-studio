package launch

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bjhara/sandbox-studio/internal/catalog"
	"github.com/bjhara/sandbox-studio/internal/sbx"
	"github.com/bjhara/sandbox-studio/internal/script"
)

// settle is how long a running sandbox may need to pick up a new rule. We have
// seen five minutes.
const settle = 7 * time.Minute

// alwaysAllowed is given to sandboxes that would have no rules of their own.
// Docker only lets the rules of a sandbox be changed later if it was created
// with one, and every sandbox needs this host.
const alwaysAllowed = "api.anthropic.com:443"

// everything is the pattern for all hosts.
const everything = "**"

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

// Allow opens a host for one sandbox. If that takes removing patterns that the
// user has not agreed to, it returns them and changes nothing.
func (e *Engine) Allow(ctx context.Context, sandboxID, host string, agreed []string) ([]string, error) {
	patterns, err := e.Sbx.Allow(ctx, sandboxID, host, agreed)
	if err != nil || len(patterns) > 0 {
		return patterns, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.allowed == nil {
		e.allowed = map[string]time.Time{}
	}
	e.allowed[sandboxID+" "+host] = time.Now()
	return []string{}, nil
}

func (e *Engine) allowedAt(sandboxID, host string) time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.allowed[sandboxID+" "+host]
}

// rules completes the network rules of a new sandbox. A sandbox with a rule of
// its own blocks every host that its rules do not allow, even if the account
// allows it. So they have to repeat what the account allows.
func (e *Engine) rules(ctx context.Context, o *sbx.CreateOptions, entries []catalog.Entry, log func(string)) error {
	account, err := e.Sbx.Policy(ctx, "")
	if err != nil {
		if len(o.Allow)+len(o.Deny) == 0 {
			return nil
		}
		return fmt.Errorf("could not read the network rules of your Docker account, which this sandbox needs a copy of: %w", err)
	}
	if account.Mode == "allow-all" {
		o.Allow = nil
		if len(o.Deny) > 0 {
			o.Allow, o.Deny = []string{everything}, union(o.Deny, account.Deny)
		}
		return nil
	}
	var needed []string
	if len(entries) > 0 {
		log("Your account blocks unknown hosts, so the hosts your packages need are allowed")
		needed = catalog.Hosts(entries)
	}
	o.Allow = union([]string{alwaysAllowed}, o.Allow, needed, account.Allow)
	o.Deny = union(o.Deny, account.Deny)
	return nil
}

func union(lists ...[]string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(lists...))))
}

// explain adds the hosts that were blocked to the error of a step that uses the
// network, since programs seldom say that this was the reason.
func (e *Engine) explain(ctx context.Context, sandboxID string, started time.Time, err error, log func(string)) error {
	if err == nil || ctx.Err() != nil {
		return err
	}
	took := time.Since(started)
	ctx, cancel := context.WithTimeout(ctx, logDelay)
	defer cancel()
	if p, perr := e.Sbx.Policy(ctx, sandboxID); perr != nil || p.Open() {
		return err
	}
	log("Checking whether the network rules blocked something. This can take a minute and a half.")
	end, merr := e.logged(ctx, sandboxID)
	if merr != nil {
		return err
	}
	n, nerr := e.Network(ctx, sandboxID)
	if nerr != nil {
		return err
	}
	const most = 5
	var names []string
	for _, h := range n.Blocked {
		// Something else in the sandbox may have been blocked earlier.
		if !h.LastSeen.Before(end.Add(-took - 5*time.Second)) {
			names = append(names, h.Host)
		}
	}
	if len(names) == 0 {
		return err
	}
	if more := len(names) - most; more > 0 {
		names = append(names[:most], fmt.Sprintf("%d more", more))
	}
	return fmt.Errorf("%w. The network rules blocked %s. If this step needs that, open the sandbox, allow it under Network and try again after a few minutes", err, strings.Join(names, ", "))
}

// logDelay is how long to wait for the network log. Docker writes it about once
// a minute.
const logDelay = 100 * time.Second

// logged waits until the network log has everything that happened until now, by
// making a request and waiting for it to show up. It returns when that was,
// by the clock of the sandbox, which is also the one of the log.
func (e *Engine) logged(ctx context.Context, sandboxID string) (time.Time, error) {
	out, err := e.Sbx.Look(ctx, sandboxID, script.Knock)
	if err != nil {
		return time.Time{}, err
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(out))
	if err != nil {
		return time.Time{}, err
	}
	for {
		t, err := e.Sbx.Traffic(ctx, sandboxID)
		if err != nil {
			return time.Time{}, err
		}
		if slices.ContainsFunc(slices.Concat(t.Allowed, t.Blocked), func(a sbx.Attempt) bool {
			return strings.HasPrefix(a.Host, script.KnockHost) && !a.LastSeen.Before(at)
		}) {
			return at, nil
		}
		select {
		case <-ctx.Done():
			return time.Time{}, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
