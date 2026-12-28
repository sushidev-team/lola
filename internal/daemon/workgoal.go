package daemon

import (
	"errors"
	"time"

	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/goalplan"
	"github.com/sushidev-team/lola/internal/work"
)

func (d *Daemon) goalTicketProject(project string) (work.GoalScope, error) {
	if d.workReadOnly {
		return work.GoalScope{}, errors.New("Work is read-only")
	}
	if d.workStore == nil {
		return work.GoalScope{}, errors.New("ticket store unavailable")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.cfg.ProjectByName(project)
	if p == nil || p.InStack() || !p.GoalMode || !p.Sandboxed() {
		return work.GoalScope{}, errors.New("handoff requires a configured Docker goal project")
	}
	scope := work.GoalScope{Project: workProject(d.cfg, *p)}
	if p.IsStack() {
		for _, member := range d.cfg.StackMembers(project) {
			scope.Members = append(scope.Members, workProject(d.cfg, member))
		}
	}
	return scope, nil
}

func (d *Daemon) checkGoalTicket(r goalplan.Request) error {
	if r.TicketID == "" {
		return nil
	}
	p, err := d.goalTicketProject(r.Project)
	if err != nil {
		return err
	}
	return d.workStore.View().CheckHandoff(r.TicketID, r.TicketRevision, p)
}

// Commit the reviewed goal while holding the ticket writer lock. The
// proposal acknowledgement follows both durable writes. Until it exists,
// authorizeGoal refuses dispatch. Replaying a lost reply finishes the same
// transfer, never another goal, even if only the goal write completed.
func (d *Daemon) saveGoalPlan(g goal.Goal, r goalplan.Request) (goal.Goal, error) {
	if r.TicketID == "" {
		if g.Revision != 0 {
			return g, nil
		}
		return d.goals.Save(g)
	}
	if !g.Local() || g.TicketID != r.TicketID || g.Project != r.Project {
		return g, errors.New("handoff differs from reviewed proposal")
	}
	p, err := d.goalTicketProject(g.Project)
	if err != nil {
		return g, err
	}
	err = d.workStore.Update(func(x *work.Image) error {
		if err := x.Handoff(r.TicketID, r.TicketRevision, p, g.ID, time.Now()); err != nil {
			return err
		}
		if g.Revision != 0 {
			return nil
		}
		saved, err := d.goals.Save(g)
		if err == nil {
			g = saved
		}
		return err
	})
	if errors.Is(err, work.Unchanged) && g.Revision != 0 {
		err = nil
	}
	return g, err
}

func (d *Daemon) checkGoalOwner(g goal.Goal) error {
	if g.TicketID == "" {
		return nil
	}
	p, err := d.goalTicketProject(g.Project)
	if err != nil {
		return err
	}
	x := d.workStore.View()
	t := x.Ticket(g.TicketID)
	if t == nil || t.Link != "goal:"+g.ID || t.State != "review" || len(t.Projects) != 1 || t.Projects[0] != g.Project {
		return errors.New("local Goal ticket ownership changed")
	}
	m := x.Manager(t.Manager)
	if !p.AllowedBy(m) {
		return errors.New("goal project outside manager scope")
	}
	return nil
}
