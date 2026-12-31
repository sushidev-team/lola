package work

import (
	"errors"
	"slices"
	"time"
)

// A Delivery is daemon-owned. Neither a ticket's public badge nor a branch
// prefix conveys permission to publish. Bind the report and resolved project
// to one specific ticket before queuing the first and only automatic launch.
type Delivery struct {
	Ticket, Manager, Report, Mode string
	Rev                           int
	Project                       Project
	Alerts, Manifests             []string
	Rule                          string   `json:",omitempty"` // mutually exclusive with report or dependency evidence
	Files                         []string `json:",omitempty"`
}

func WorkerOutput(mode string) bool { return mode == "worker" || Publishes(mode) }
func Publishes(mode string) bool    { return mode == "pr" || mode == "merge" }

func WorkerDestination(p Project) Destination {
	return Destination{Repository: p.ID, Token: p.Fingerprint, Agent: p.Agent, Branch: p.Base}
}

func (m Manager) validateDelivery(c Context, mode string, target Destination, enabled bool) error {
	if !WorkerOutput(mode) {
		return errors.New("unknown worker delivery")
	}
	if enabled && (m.DailyRuns < 1 || m.WorkerCap < 1) {
		return errors.New("choose a daily run limit and a maximum number of workers")
	}
	if Publishes(mode) {
		// Revoking access must be saveable. routineHold suspends the report,
		// and delivery() always revalidates with enabled=true before acting.
		if !m.Dependabot || m.Capabilities == nil || (enabled && !m.Capabilities.Dependabot) {
			return errors.New("allow dependency alerts to open a security pull request")
		}
		switch target.Severity {
		case "", "low", "moderate", "high", "critical":
		default:
			return errors.New("choose a valid minimum severity")
		}
		target.Severity = ""
	}
	p := c.Projects[target.Repository]
	// Work checks out one repository, including when it belongs to a stack.
	// The parent has no checkout. The member's fingerprint binds membership,
	// and Allows rechecks exclusions for both the app and its parent.
	if p.ID == "" || p.IsStack || !m.Allows(p) || p.Fingerprint == "" || p.Agent == "" || p.Base == "" || WorkerDestination(p) != target {
		return errors.New("check the worker repository again. Its scope or configuration changed")
	}
	return nil
}

// Recheck the standing permission at execution and at the merge boundary.
func (x *Image) delivery(t *Ticket, p Project) (Delivery, bool) {
	d, ok := x.Deliveries[t.ID]
	m := x.Manager(t.Manager)
	if !ok || d.Ticket != t.ID || d.Mode != t.Delivery || !WorkerOutput(d.Mode) ||
		m == nil || m.ID != d.Manager || m.Paused || m.Rev != d.Rev || len(t.Projects) != 1 ||
		t.Projects[0] != p.ID || t.Parent != "" || t.Link != "" || d.Project.Commit == "" {
		return Delivery{}, false
	}
	p.Commit = d.Project.Commit
	if d.Project != p {
		return Delivery{}, false
	}
	if d.Rule != "" {
		rule, _ := m.ticketRule(t)
		if rule == nil || rule.ID != d.Rule || rule.Mode != d.Mode || d.Report != "" || len(d.Alerts)+len(d.Manifests) > 0 ||
			t.ManualOnly || t.Agent != "" && t.Agent != p.Agent || !slices.Equal(d.Files, rule.Files) ||
			rule.validate(m, Context{Projects: map[string]Project{p.ID: p}}) != nil {
			return Delivery{}, false
		}
		return d, true
	}
	if len(d.Files) != 0 {
		return Delivery{}, false
	}
	r, ok := m.reportByName(d.Report)
	if !ok || r.Output != d.Mode || r.Paused || !r.automatic() || r.routineHold() != nil ||
		r.validateDelivery(Context{Projects: map[string]Project{p.ID: p}}, r.Output, r.Destination, true) != nil {
		return Delivery{}, false
	}
	return d, true
}

func (x *Image) DeliveryFor(session string, project Project) (Delivery, bool) {
	return x.sessionDelivery(session, project, false)
}

// DeliveryReceiptFor may reconcile an already submitted merge after a
// manager pause. It never authorizes a new action.
func (x *Image) DeliveryReceiptFor(session string, project Project) (Delivery, bool) {
	return x.sessionDelivery(session, project, true)
}

func (x *Image) sessionDelivery(session string, project Project, receipt bool) (Delivery, bool) {
	if session == "" || len(x.Deliveries) == 0 {
		return Delivery{}, false
	}
	for i := len(x.Attempts) - 1; i >= 0; i-- {
		a := x.Attempts[i]
		if a.Session != session {
			continue
		}
		t := x.Ticket(a.Ticket)
		if t == nil || (t.State != "running" && t.State != "blocked") || len(t.Sessions) != 1 || t.Sessions[0] != session ||
			a.Result != "Worker started" || a.Project != project.ID || a.Base != x.Deliveries[t.ID].Project.Commit {
			return Delivery{}, false
		}
		if receipt && x.PendingMerge(session) != "" {
			d := x.Deliveries[t.ID]
			project.Commit = d.Project.Commit
			return d, d.Mode == "merge" && d.Ticket == t.ID && d.Manager == t.Manager && d.Project == project &&
				len(t.Projects) == 1 && t.Projects[0] == project.ID
		}
		return x.delivery(t, project)
	}
	return Delivery{}, false
}

func (x *Image) clearDelivery(t *Ticket) {
	for _, id := range t.Sessions {
		x.clearDeliveryState(id)
	}
	delete(x.Deliveries, t.ID)
	t.Delivery = ""
}

func (x *Image) revokeDeliveries(manager string, now time.Time) {
	for id, d := range x.Deliveries {
		if d.Manager != manager {
			continue
		}
		t := x.Ticket(id)
		if t == nil || t.State == "done" {
			continue
		}
		x.revokeDelivery(t, d, now)
	}
}

func (x *Image) revokeDelivery(t *Ticket, d Delivery, now time.Time) {
	// Revocation ends unattended actions immediately. A merge already
	// submitted to GitHub can still return a receipt for that exact head.
	if len(t.Sessions) == 1 && d.Mode == "merge" && x.PendingMerge(t.Sessions[0]) != "" {
		t.Delivery = ""
		t.Reason = "Automation stopped after requesting a merge. Check GitHub for confirmation."
		x.Observed["delivery:"+t.Sessions[0]] = t.Reason
	} else {
		x.clearDelivery(t)
		if Publishes(d.Mode) && len(t.Sessions) == 1 {
			t.Reason = "Automatic delivery stopped. Review the worker and any open pull request."
			x.Observed["delivery:"+t.Sessions[0]] = t.Reason
		}
	}
	if t.State == "ready" {
		delete(x.Grants, t.ID)
		t.ManualOnly = true
		t.State = "draft"
		t.Reason = "Automation changed. Start manually or cancel this ticket."
	}
	x.Touch(t, now)
	x.Add(now, t.Manager, t.ID, "status", "Automatic work permission withdrawn. Existing workers continue.", "")
}
