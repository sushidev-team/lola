package daemon

import (
	"errors"
	"time"

	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/goalplan"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

// Release never stops active work. A planned Goal must be canceled durably
// before the ticket can launch other work. The goal revision check in Save
// fences concurrent authorization. If only that first write succeeds, retrying
// the same request sees a canceled Goal and safely finishes the transfer.
func (d *Daemon) releaseWorkGoal(a work.Change) protocol.Response {
	if d.workReadOnly || d.workStore == nil || d.goals == nil || d.goalsErr != nil {
		return protocol.Response{Error: "Work or Goals unavailable for changes"}
	}
	d.goalMu.Lock()
	defer d.goalMu.Unlock()
	err := d.workStore.Update(func(x *work.Image) error {
		id, err := x.ReleaseGoal(a, time.Now())
		if err != nil {
			return err
		}
		g, ok := d.goals.Get(id)
		if !ok || !g.Local() || g.TicketID != a.TicketID || g.Project != x.Ticket(a.TicketID).Projects[0] {
			return errors.New("Goal does not own this ticket")
		}
		if g.State == "planned" && g.Execution == nil {
			g.State = "canceled"
			_, err = d.goals.Save(g)
			return err
		}
		if g.State != "canceled" {
			return errors.New("only an unstarted or canceled Goal can return a ticket to draft")
		}
		d.goalJobsMu.Lock()
		stopping := d.goalJobs[id] != nil
		d.goalJobsMu.Unlock()
		if g.Execution != nil {
			for _, attempt := range g.Execution.Attempts {
				if attempt.State == "reserved" || attempt.State == "running" {
					stopping = true
				}
			}
		}
		if stopping {
			return errors.New("wait for the Goal workers to stop before returning the ticket to draft")
		}
		return nil
	})
	if err != nil && !errors.Is(err, work.Unchanged) {
		return protocol.Response{Error: err.Error()}
	}
	return dataResponse(d.workStore.View().Snapshot)
}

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
