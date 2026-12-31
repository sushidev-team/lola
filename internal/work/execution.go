package work

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Eligibility is checked again inside the launch transaction. A change to the
// resolved project, branch, worker profile or sandbox invalidates the grant.
func (x *Image) Eligibility(t *Ticket, c Context) string {
	if t.State != "ready" || len(t.Projects) != 1 {
		return "This ticket needs review"
	}
	m := x.Manager(t.Manager)
	if m == nil || m.Paused {
		return "Manager paused"
	}
	if t.Delivery != "" {
		if _, ok := x.delivery(t, c.Projects[t.Projects[0]]); !ok {
			return "Automatic work authorization changed. Review the ticket."
		}
	}
	if t.Attempts > 0 && slices.ContainsFunc(t.Sessions, c.occupied) {
		return "Waiting for earlier workers to stop"
	}
	if m.WorkerUSD > 0 {
		spent, ok := c.WorkerSpend[m.ID]
		if !ok {
			return "Waiting for worker usage data"
		}
		if spent >= m.WorkerUSD {
			return fmt.Sprintf("Estimated daily worker cost limit reached ($%.2f of $%.2f)", spent, m.WorkerUSD)
		}
	}
	if m.WorkerCap > 0 {
		// Include persisted in-flight launches even before tmux reports a session.
		active := 0
		for _, attempt := range x.Attempts {
			owner := x.Ticket(attempt.Ticket)
			if owner == nil || owner.Manager != m.ID {
				continue
			}
			// A fast launch can finish after this pass took its session snapshot.
			live := c.Sessions[attempt.Session]
			unseen := live.ID == "" && owner.State == "running" && len(owner.Sessions) > 0 && owner.Sessions[len(owner.Sessions)-1] == attempt.Session
			if attempt.Result == "" || live.HoldsSlot || unseen {
				active++
				if active >= m.WorkerCap {
					if m.WorkerCap == 1 && live.HoldsSlot {
						return "Waiting for a worker slot · " + owner.ID + " has an open session"
					}
					return "Waiting for manager capacity"
				}
			}
		}
	}
	p := c.Projects[t.Projects[0]]
	grant := x.Grants[t.ID]
	grant.Commit = ""
	p.Commit = ""
	if !m.Allows(p) || p != grant {
		return "Project changed. Cancel and review the plan again."
	}
	if why := x.dependency(t, c); why != "" {
		return why
	}
	if t.Parent != "" {
		root := x.Root(t)
		if root.State != "running" {
			return "Review parent before continuing"
		}
		pending := map[string]bool{}
		for _, a := range x.Attempts {
			if a.Result == "" {
				pending[a.Session] = true
			}
		}
		active := 0
		for _, v := range x.Children(root.ID) {
			// A cancellation or failure does not kill its tmux worker. Count
			// pending launches even before the session store can see them.
			if v.State == "done" || v.State == "review" {
				continue
			}
			if v.State == "running" || slices.ContainsFunc(v.Sessions, func(id string) bool { return pending[id] || c.occupied(id) }) {
				active++
			}
		}
		if active >= 2 {
			return "Waiting for a worker slot on this plan"
		}
	}
	return ""
}
func (x *Image) BeginLaunch(id string, rev int, a Attempt, c Context) error {
	t := x.Ticket(id)
	if t == nil || t.Rev != rev {
		return stale
	}
	if why := x.Eligibility(t, c); why != "" {
		return errors.New(why)
	}
	if t.Delivery != "" && (a.Agent != x.Grants[id].Agent || a.Base == "" || a.Base != x.Deliveries[id].Project.Commit) {
		return stale
	}
	if commit := x.Grants[id].Commit; commit != "" && a.Base != commit {
		return stale
	}
	if t.Projects[0] != a.Project || a.Ticket != id || a.Session == "" || a.Branch == "" {
		return errors.New("attempt does not match approval")
	}
	for _, prior := range x.Attempts {
		if prior.Session == a.Session {
			return errors.New("attempt already recorded")
		}
	}
	a.Started = stamp(c.Now)
	a.Result = ""
	x.Attempts = append(x.Attempts, a)
	t.Sessions = append(t.Sessions, a.Session)
	t.Attempts++
	t.State = "running"
	t.Reason = "Starting worker"
	if !t.RetryOnce {
		delete(x.Grants, t.ID)
	}
	x.Touch(t, c.Now)
	x.Add(c.Now, t.Manager, t.ID, "status", "Starting "+a.Agent+" on "+a.Branch, a.Session)
	// Both manual and scheduled tickets can have a "start" decision. Keep
	// what we asked this particular worker to do even after a revocation.
	mode := t.Delivery
	if mode == "" {
		mode = "worker"
	}
	x.Events[len(x.Events)-1].LaunchMode = mode
	return nil
}

func (x *Image) clearRetry(t *Ticket) {
	if t.RetryOnce {
		t.RetryOnce = false
		if t.State != "ready" {
			delete(x.Grants, t.ID)
		}
	}
}

func (x *Image) revokeRetries(manager string, now time.Time) {
	for _, t := range x.Tickets {
		if t.Manager == manager && t.RetryOnce {
			x.clearRetry(t)
			x.Touch(t, now)
		}
	}
}

func (x *Image) FinishLaunch(index int, ok bool, detail string, now time.Time) {
	a := &x.Attempts[index]
	if a.Result != "" {
		return
	}
	a.Result = detail
	t := x.Ticket(a.Ticket)
	if t.State == "running" && t.Sessions[len(t.Sessions)-1] == a.Session {
		if !ok {
			t.State = "blocked"
		}
		t.Reason = detail
		x.Touch(t, now)
	}
	x.Add(now, t.Manager, t.ID, "status", detail, a.Session)
}

func (x *Image) Observe(c Context) error {
	changed := x.observeWatches(c)
	pending := map[string]bool{}
	for _, a := range x.Attempts {
		if a.Result == "" {
			pending[a.Session] = true
		}
	}
	for _, t := range x.Tickets {
		if x.DeliveryFinished(t) || len(t.Sessions) == 0 || t.State == "draft" || t.State == "ready" || t.State == "cancelled" || t.State == "failed" {
			continue
		}
		m := x.Manager(t.Manager)
		if !inScope(m, t, c) {
			continue
		}
		id := t.Sessions[len(t.Sessions)-1]
		if pending[id] {
			continue
		}
		s := c.Sessions[id]
		if s.ID == "" || !slices.Contains(t.Projects, s.Project) {
			if t.State == "running" {
				t.State = "blocked"
				t.Reason = "Worker missing. Inspect the last attempt before retrying."
				x.Add(c.Now, t.Manager, t.ID, "status", t.Reason, id)
				changed = true
				x.Touch(t, c.Now)
			}
			continue
		}
		if prev := x.Observed[id]; prev != s.Status {
			x.Observed[id] = s.Status
			if s.Attention || prev == "" || !s.Live || strings.Contains(s.Status, "merged") {
				x.Add(c.Now, t.Manager, t.ID, "status", s.Status, id)
			}
			if t.State == "running" {
				t.Reason = s.Status
				if !s.Live {
					t.State = "blocked"
					t.Reason = "Worker ended. Inspect its result."
				}
				if reason := x.deliveryReason(s); reason != "" {
					t.Reason = reason
				}
				x.Touch(t, c.Now)
			}
			changed = true
		}
		if head := x.Accepted[t.ID]; (t.State == "review" || t.State == "done") && s.Head != "" && s.Head != head {
			t.State = "running"
			t.Reason = "Candidate changed since review. Check the new revision."
			t.Evidence = ""
			delete(x.Accepted, t.ID)
			if p := x.Ticket(t.Parent); p != nil && p.State != "cancelled" {
				p.State = "running"
				p.Winner = ""
				p.Evidence = ""
				p.Reason = t.Reason
				x.invalidateDependents(t, c.Now)
			}
			x.Touch(t, c.Now)
			x.Add(c.Now, t.Manager, t.ID, "status", t.Reason, id)
			changed = true
		}
	}
	if !changed {
		return Unchanged
	}
	return nil
}

func (x *Image) invalidateDependents(t *Ticket, now time.Time) {
	for _, v := range x.Children(t.Parent) {
		if !slices.Contains(v.After, t.ID) {
			continue
		}
		if v.State == "done" || v.State == "review" {
			v.State = "blocked"
			v.Evidence = ""
			v.Reason = fmt.Sprintf("Recheck after %s changed", t.ID)
			x.Touch(v, now)
			x.invalidateDependents(v, now)
		}
	}
}

func (x *Image) Rename(from, to string, now time.Time) error {
	changed := false
	replace := func(list []string) bool {
		i := slices.Index(list, from)
		if i < 0 {
			return false
		}
		list[i] = to
		changed = true
		return true
	}
	for _, m := range x.Managers {
		a, b := replace(m.Projects), replace(m.Exclude)
		if a || b {
			m.Rev++
			x.dropQueue(m.ID)
			x.Add(now, m.ID, "", "status", "Manager settings saved", "")
		}
	}
	for _, t := range x.Tickets {
		if replace(t.Projects) {
			x.clearRetry(t)
			if t.State == "ready" {
				x.withdraw(x.Root(t), now)
				t.State = "draft"
				x.Root(t).State = "draft"
				delete(x.Grants, t.ID)
			}
			x.Touch(t, now)
		}
	}
	if !changed {
		return Unchanged
	}
	return nil
}

// A watch surfaces transitions from the same observation as Code. It never
// executes project text, forwards a transcript or starts a paid manager turn.
func (x *Image) watchChanges(c Context, write bool) bool {
	changed := false
	for _, m := range x.Managers {
		if m.Paused || !m.listens() {
			continue
		}
		for _, s := range c.Sessions {
			if !m.Allows(c.Projects[s.Project]) {
				continue
			}
			// CI-only reports follow the failing PR head, independent of agent activity.
			ciKey := "ci:" + m.ID + ":" + s.ID
			if x.Observed[ciKey] != s.CIFailure {
				if !write {
					return true
				}
				changed = true
				if s.CIFailure == "" {
					delete(x.Observed, ciKey)
				} else {
					x.Observed[ciKey] = s.CIFailure
					m.signal("ci")
				}
			}
			key := "watch:" + m.ID + ":" + s.ID
			want := ""
			if s.Attention {
				want = s.Status
			}
			if x.Observed[key] == want {
				continue
			}
			if !write {
				return true
			}
			changed = true
			if want == "" {
				delete(x.Observed, key)
				continue
			}
			x.Observed[key] = want
			m.signal("attention")
			linked := slices.ContainsFunc(x.Tickets, func(t *Ticket) bool { return t.Manager == m.ID && slices.Contains(t.Sessions, s.ID) })
			if m.Watch && !linked {
				x.Add(c.Now, m.ID, "", "status", s.Project+" · "+s.Status, s.ID)
			}
		}
	}
	return changed
}
func (x *Image) WatchChanged(c Context) bool   { return x.watchChanges(c, false) }
func (x *Image) observeWatches(c Context) bool { return x.watchChanges(c, true) }
