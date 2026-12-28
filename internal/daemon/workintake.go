package daemon

import (
	"fmt"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/work"
)

// A missing manager or failed intake never falls through to ordinary
// dispatch. Dry runs, holds and repeated observations write nothing.
func (d *Daemon) intakeWork(manager, defaultAgent string, p work.Project, is linear.Issue, now time.Time, dry bool) string {
	if d.workStore == nil || d.workReadOnly || p.IsStack || is.ID == "" {
		return "Work intake unavailable. Check the manager and repository"
	}
	if d.managerSource(p) == "" {
		return "Work intake configuration changed"
	}
	snap := d.workStore.View()
	m := snap.Manager(manager)
	if m == nil || !m.Allows(p) || m.Paused {
		return "Work intake needs an active manager in scope"
	}
	key := "intake:" + manager + ":" + p.ID + ":" + is.ID
	if id := snap.Observed[key]; id != "" {
		return "Routed to Work " + id
	}
	if dry {
		return "Would route to Work " + manager
	}
	title := []rune(strings.TrimSpace(is.Identifier + " · " + is.Title))
	brief := []rune(strings.ReplaceAll(is.Description, "\r\n", "\n"))
	ticket := work.Ticket{Manager: manager, Title: string(title[:min(240, len(title))]), Projects: []string{p.ID}, Brief: string(brief[:min(8000, len(brief))]), Link: "linear:" + is.ID}
	err := d.workStore.Update(func(x *work.Image) error {
		cur := x.Manager(manager)
		if cur == nil || cur.Rev != m.Rev || cur.Paused || !cur.Allows(p) || x.Observed[key] != "" {
			return work.Unchanged
		}
		for _, t := range x.Tickets {
			if t.Link == ticket.Link && t.Manager == manager {
				x.Observed[key] = t.ID
				return nil
			}
		}
		c := work.Context{DefaultAgent: defaultAgent, Now: now, Projects: map[string]work.Project{p.ID: p}}
		if err := x.Apply(work.Change{Op: "ticket", Ticket: ticket, Request: fmt.Sprintf("intake-%d-%d", x.Version, x.LastEvent)}, c); err != nil {
			return err
		}
		id := x.Tickets[len(x.Tickets)-1].ID
		x.Observed[key] = id
		if !x.QueueIntakePlan(id, c) {
			x.Add(now, manager, id, "question", "Review "+is.Identifier+" and decide how to proceed.", "")
		}
		return nil
	})
	if err != nil {
		return "Work intake held: " + err.Error()
	}
	return "Routed to Work " + d.workStore.View().Observed[key]
}

// An explicit label authorizes only the ordinary poll. Never reinterpret
// previously routed work, a manager proposal or a ticket edit as a launch.
func (d *Daemon) workRouteHold(manager string, p work.Project, is linear.Issue) string {
	if d.workStore == nil || d.workReadOnly || is.ID == "" || p.IsStack {
		return "Work dispatch unavailable"
	}
	d.mu.Lock()
	cfg := d.cfg.ProjectByName(p.ID)
	current := cfg != nil && workProject(d.cfg, *cfg) == p
	d.mu.Unlock()
	if !current {
		return "Work dispatch configuration changed"
	}
	x := d.workStore.View()
	m := x.Manager(manager)
	if m == nil || m.Paused || !m.Allows(p) {
		return "Work dispatch needs an active manager in scope"
	}
	if id := x.Observed["intake:"+manager+":"+p.ID+":"+is.ID]; id != "" {
		return "Already routed to Work " + id
	}
	for _, t := range x.Tickets {
		if t.Link == "linear:"+is.ID {
			return "Already tracked by " + t.ID
		}
	}
	return ""
}

// Dispatch owns seen, live claims, delivery and write-back even if recording
// a receipt fails. A best-of group has no winner at launch; record each attempt
// without picking a candidate on behalf of the reviewer.
func (d *Daemon) recordRoutedSessions(manager string, p work.Project, is linear.Issue, started []session.Session) {
	err := d.workStore.Update(func(x *work.Image) error {
		m := x.Manager(manager)
		if m == nil || !m.Allows(p) {
			return work.Unchanged
		}
		now := time.Now()
		for _, s := range started {
			x.Add(now, manager, "", "status", is.Identifier+" · Started by Linear dispatch", s.ID)
		}
		return nil
	})
	if err != nil {
		d.logf(p.ID, "Work could not record the dispatched sessions for %s: %v", is.Identifier, err)
	}
}
