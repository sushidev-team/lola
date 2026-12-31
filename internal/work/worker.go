package work

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Patch comes from the repository alert API. Its only model-generated
// companion is the separate, display-only report. Tests and manual runs can
// present the same ticket without issuing a launch or publication grant.
type Patch struct {
	Task              Task
	Evidence          string
	Note              string
	Alerts, Manifests []string
	Priority          int
}

func (x *Image) workerProject(q Turn, c Context) (Project, error) {
	p := c.Projects[q.Destination.Repository]
	m := x.Manager(q.Manager)
	if m == nil || q.CheckReport(m) != nil || !WorkerOutput(q.Output) || p.Commit == "" {
		return Project{}, errors.New("worker permission or base revision is missing")
	}
	r := *m
	if q.Report != "" {
		index := slices.IndexFunc(m.Automations, func(a Automation) bool { return a.Name == q.Report })
		if index < 0 {
			return Project{}, stale
		}
		r = m.report(m.Automations[index])
	}
	if err := r.validateDelivery(c, q.Output, q.Destination, true); err != nil {
		return Project{}, err
	}
	return p, nil
}

func (x *Image) offerFix(q Turn, c Context, summary string) error {
	patch := c.Patch
	if patch == nil || strings.TrimSpace(summary) == "" || !valid(summary, 16000) {
		return errors.New("missing dependency check or invalid summary")
	}
	if patch.Note != "" {
		summary += "\n\n" + patch.Note
	}
	reply := reportSuggestions{Summary: summary}
	if len(patch.Alerts) > 0 {
		if len(patch.Alerts) > 6 || len(patch.Manifests) == 0 || len(distinct(patch.Alerts)) != len(patch.Alerts) || patch.Task.Project != q.Destination.Repository {
			return errors.New("incomplete dependency fix scope")
		}
		// Another manager could have claimed the same finding while this report
		// was running. Never start overlapping patches or reissue a consumed fix.
		if x.PatchInProgress(patch.Task.Project) || slices.ContainsFunc(patch.Alerts, x.PatchSeen) {
			reply.Summary += "\n\nA ticket already covers these dependency fixes."
		} else {
			reply.Proposals = []suggestion{{Task: patch.Task, Evidence: patch.Evidence}}
		}
	}
	return x.recordOffers(q, c, reply)
}

func (x *Image) PatchSeen(alert string) bool { return x.Observed["fix:"+alert] != "" }

func (x *Image) PatchInProgress(project string) bool {
	for _, d := range x.Deliveries {
		if d.Project.ID == project && Publishes(d.Mode) {
			if t := x.Ticket(d.Ticket); t != nil && t.State != "done" && t.State != "cancelled" && t.State != "failed" {
				return true
			}
		}
	}
	return false
}

func (x *Image) queueWorker(q Turn, c Context, t *Ticket) error {
	p, err := x.workerProject(q, c)
	if err != nil {
		return err
	}
	d := Delivery{Ticket: t.ID, Manager: q.Manager, Report: q.Report, Rev: q.Rev, Mode: q.Output, Project: p}
	if Publishes(q.Output) {
		patch := c.Patch
		if patch == nil || len(patch.Alerts) == 0 || len(patch.Manifests) == 0 || patch.Task.Project != p.ID || patch.Task.Title != t.Title || patch.Task.Brief != t.Brief || patch.Task.Criteria != t.Criteria {
			return errors.New("missing verified dependency scope")
		}
		d.Alerts, d.Manifests = slices.Clone(patch.Alerts), slices.Clone(patch.Manifests)
		for _, alert := range d.Alerts {
			if alert == "" || x.PatchSeen(alert) {
				return stale
			}
			x.Observed["fix:"+alert] = t.ID
		}
		t.Priority = patch.Priority
		t.Labels = []string{"Security", "Dependencies"}
	}
	if err := x.changeTicket(Change{Op: "start", TicketID: t.ID, Rev: t.Rev}, c); err != nil {
		return fmt.Errorf("queue worker: %w", err)
	}
	if x.Deliveries == nil {
		x.Deliveries = map[string]Delivery{}
	}
	x.Deliveries[t.ID] = d
	t.Delivery = q.Output
	return nil
}
