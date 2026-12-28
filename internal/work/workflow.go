package work

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Templates expand only into editable drafts in the same store transaction.
// The usual start, dependency, grant and acceptance paths own execution.
func (x *Image) workflow(a Change, c Context) error {
	root := a.Ticket
	root.Projects = distinct(root.Projects)
	if root.ID != "" || root.Parent != "" || len(root.After) > 0 || len(root.Projects) == 0 || len(root.Projects) > 4 || strings.TrimSpace(root.Brief) == "" || strings.TrimSpace(root.Criteria) == "" {
		return errors.New("provide a brief, criteria and one to four repositories")
	}
	compare := a.Text == "compare"
	verify := a.Text == "verify" || compare
	if (!verify && a.Text != "parallel") || (!verify && len(root.Projects) < 2) || (verify && len(root.Projects) != 1) {
		return errors.New("choose one repository for verification or two to four for parallel work")
	}
	if err := x.saveTicket(root, c); err != nil {
		return err
	}
	parent := x.Tickets[len(x.Tickets)-1]
	if parent.Limit < max(2, len(root.Projects)) {
		return errors.New("raise the launch limit to cover every step")
	}
	for _, id := range root.Projects {
		if c.Projects[id].IsStack {
			return errors.New("select an app instead of its stack")
		}
		task := Ticket{Manager: root.Manager, Parent: parent.ID, Projects: []string{id}, Title: root.Title, Brief: root.Brief, Criteria: root.Criteria, Agent: root.Agent, Priority: root.Priority}
		if compare {
			parent.Comparison = true
			for _, agent := range []string{"claude", "codex"} {
				task.Agent = agent
				task.Title = fmt.Sprintf("%s · %.220s", agent, root.Title)
				if err := x.saveTicket(task, c); err != nil {
					return err
				}
			}
			return nil
		}
		if err := x.saveTicket(task, c); err != nil {
			return err
		}
		if verify {
			task.After = []string{x.Tickets[len(x.Tickets)-1].ID}
			task.Title = fmt.Sprintf("Verify %.230s", root.Title)
			task.Brief = "Verify the accepted prerequisite commit against the criteria below. Report the exact revision, checks and failures. Do not edit files. If the commit is unavailable or the work is uncommitted, report a blocker."
			if err := x.saveTicket(task, c); err != nil {
				return err
			}
		}
	}
	return nil
}

// Share revision identities only. Other checkouts, private transcripts and
// approval notes stay out of the downstream worker's instructions.
func (x *Image) Prerequisites(t *Ticket) string {
	var lines []string
	for _, id := range t.After {
		dep := x.Ticket(id)
		if dep == nil || dep.Manager != t.Manager || dep.Parent != t.Parent || dep.State != "done" || len(dep.Projects) != 1 {
			continue
		}
		_, sha, ok := strings.Cut(x.Accepted[id], ":")
		if !ok || (len(sha) != 40 && len(sha) != 64) || strings.Trim(sha, "0123456789abcdef") != "" {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s project %q checkout commit %s", id, dep.Projects[0], sha))
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\nAccepted prerequisites (separate checkouts, no automatic merge). Verify availability before claiming integration. Do not access other checkouts.\n" + strings.Join(lines, "\n")
}

func (x *Image) RecordCheck(a Change, now time.Time, revisions string) error {
	if err := x.recordRequest(a); err != nil {
		return err
	}
	t := x.Ticket(a.TicketID)
	if t == nil || t.Rev != a.Rev {
		return stale
	}
	x.Add(now, t.Manager, t.ID, "integration", "Started · "+a.Image+"\n"+revisions+"\n"+a.Text, "")
	return nil
}
