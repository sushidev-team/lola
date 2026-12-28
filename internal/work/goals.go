package work

import (
	"errors"
	"time"
)

// GoalScope includes every repository the planner can read, even if its
// reviewed output eventually only assigns work to a subset of the stack.
type GoalScope struct {
	Project
	Members []Project
}

func (s GoalScope) AllowedBy(m *Manager) bool {
	if m == nil || !m.Allows(s.Project) || (s.IsStack && len(s.Members) == 0) {
		return false
	}
	for _, member := range s.Members {
		if member.Stack != s.ID || !m.Allows(member) {
			return false
		}
	}
	return true
}

// CheckHandoff is read-only. Recheck it under the store lock on acceptance.
// Only a standalone idle root may transfer execution to a Goal.
func (x *Image) CheckHandoff(id string, revision int, project GoalScope) error {
	t := x.Ticket(id)
	if t == nil || revision <= 0 || t.Rev != revision {
		return stale
	}
	if t.State != "draft" || t.Link != "" || t.Parent != "" || len(t.After)+len(t.Sessions)+len(x.Children(id))+t.Attempts != 0 {
		return errors.New("only an unstarted draft without links, dependencies or children can become a goal")
	}
	if len(t.Projects) != 1 || t.Projects[0] != project.ID || project.Stack != "" {
		return errors.New("handoff requires a single owning goal project")
	}
	m := x.Manager(t.Manager)
	if !project.AllowedBy(m) || m.Paused {
		return errors.New("handoff requires an active manager with access to the project")
	}
	return nil
}

// Handoff is internal to Goal acceptance. There is deliberately no command
// that lets a client create a goal reference or bypass the reviewed proposal.
func (x *Image) Handoff(id string, revision int, project GoalScope, goalID string, now time.Time) error {
	t := x.Ticket(id)
	if goalID == "" {
		return errors.New("missing goal identity")
	}
	if t != nil && t.Link == "goal:"+goalID && t.State == "review" && t.Rev == revision+1 {
		return Unchanged
	}
	if err := x.CheckHandoff(id, revision, project); err != nil {
		return err
	}
	t.Link = "goal:" + goalID
	t.State = "review"
	t.Reason = "Handed to a Goal. Authorize and follow execution in Goals."
	x.Touch(t, now)
	x.Add(now, t.Manager, t.ID, "decision", "Transferred "+t.ID+" to local Goal "+goalID+". Execution requires separate authorization.", "")
	return nil
}
