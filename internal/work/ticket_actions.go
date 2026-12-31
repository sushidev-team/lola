package work

import (
	"errors"
	"strings"
)

// One confirmation pins every standalone ticket. If any selection changed,
// the caller's single Store.Update rolls the entire queue operation back.
func (x *Image) startTickets(a Change, c Context) error {
	m := x.Manager(a.ManagerID)
	if m == nil || m.Rev != a.Rev || len(a.Tickets) == 0 || len(a.Tickets) > 4 {
		return stale
	}
	for _, ref := range a.Tickets {
		t := x.Ticket(ref.ID)
		if t == nil || t.Manager != m.ID || t.Rev != ref.Rev || t.State != "draft" || t.Parent != "" || len(x.Children(t.ID)) > 0 || len(t.Sessions) > 0 || t.Link != "" {
			return stale
		}
		if err := x.changeTicket(Change{Op: "start", TicketID: t.ID, Rev: t.Rev}, c); err != nil {
			return err
		}
	}
	return nil
}

// Never reconstruct a ticket from a list row. Apply only the field that was
// actually edited, keeping the server's task, lineage, launch and evidence data.
func (x *Image) setProperty(a Change, c Context) error {
	t := x.Ticket(a.TicketID)
	if t == nil || t.Rev != a.Rev {
		return stale
	}
	if strings.HasPrefix(t.Link, "goal:") {
		return errors.New("this ticket belongs to a Goal")
	}
	switch a.Property {
	case "priority":
		if a.Ticket.Priority < 0 || a.Ticket.Priority > 2 {
			return errors.New("choose a ticket priority")
		}
		t.Priority = a.Ticket.Priority
	case "labels":
		labels := distinct(a.Ticket.Labels)
		if len(labels) > 20 {
			return errors.New("choose up to 20 labels")
		}
		for _, l := range labels {
			if strings.TrimSpace(l) != l || !valid(l, 80) {
				return errors.New("check label length and spelling")
			}
		}
		t.Labels = labels
		if d, ok := x.Deliveries[t.ID]; ok && d.Rule != "" && t.Delivery != "" && !x.DeliveryFinished(t) {
			if _, ok := x.delivery(t, c.Projects[d.Project.ID]); !ok {
				x.revokeDelivery(t, d, c.Now)
				return nil
			}
		}
	case "automation":
		if t.State != "draft" || t.Parent != "" || len(t.Sessions) > 0 || t.Link != "" || len(x.Children(t.ID)) > 0 || t.Attempts != 0 {
			return errors.New("choose an unstarted standalone ticket")
		}
		t.ManualOnly = a.Ticket.ManualOnly
		t.Reason = ""
	case "assignee", "project", "agent":
		if t.State != "draft" || x.Root(t).State != "draft" || len(t.Sessions) > 0 || len(x.Children(t.ID)) > 0 {
			return errors.New("edit the unstarted ticket or plan first")
		}
		switch a.Property {
		case "assignee":
			m := x.Manager(a.Text)
			if t.Parent != "" || m == nil || a.RecipientRev != m.Rev || m.Paused {
				return stale
			}
			for _, id := range t.Projects {
				if !m.Allows(c.Projects[id]) {
					return errors.New("assignee needs access to all ticket projects")
				}
			}
			t.Manager = m.ID
		case "project":
			p := c.Projects[a.Text]
			if t.Link != "" || t.Parent != "" || p.ID == "" || p.IsStack || !x.Manager(t.Manager).Allows(p) {
				return errors.New("choose a repository in scope for a standalone ticket")
			}
			t.Projects = []string{p.ID}
		case "agent":
			switch a.Text {
			case "", "claude", "codex", "opencode":
				t.Agent = a.Text
			default:
				return errors.New("unknown coding agent")
			}
		}
	default:
		return errors.New("unknown ticket property")
	}
	x.Touch(t, c.Now)
	return x.validateGraph()
}

// Save the document as one revision. A blur or a keyboard shortcut must
// never reset the worker, change the scope or add a new plan to the thread.
func (x *Image) setContent(a Change, c Context) error {
	t := x.Ticket(a.TicketID)
	if t == nil || t.Rev != a.Rev {
		return stale
	}
	root := x.Root(t)
	if t.State != "draft" || root.State != "draft" || strings.HasPrefix(t.Link, "goal:") || strings.HasPrefix(root.Link, "goal:") {
		return errors.New("only To do tickets can be edited")
	}
	title := strings.TrimSpace(a.Ticket.Title)
	brief := strings.TrimSpace(a.Ticket.Brief)
	criteria := strings.TrimSpace(a.Ticket.Criteria)
	if title == "" || !valid(title, 240) || strings.ContainsAny(title, "\n\r\t") {
		return errors.New("use a one-line title of up to 240 characters")
	}
	if !valid(brief, 8000) || !valid(criteria, 4000) {
		return errors.New("use up to 8,000 characters for the description and 4,000 for the acceptance criteria")
	}
	t.Title, t.Brief, t.Criteria = title, brief, criteria
	x.Touch(t, c.Now)
	return nil
}
