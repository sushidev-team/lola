package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

type proposalPreview struct {
	Team        string `json:"team"`
	Project     string `json:"project"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Review      string `json:"review"`
}

// Only the human-selected repository supplies tracker placement. Never copy
// labels, state, assignment, or other dispatch settings from the poll.
func (d *Daemon) proposalTarget(ctx context.Context, api linear.API, task work.Task, project work.Project) (proposalPreview, linear.IssueCreate, error) {
	var view proposalPreview
	var in linear.IssueCreate
	d.mu.Lock()
	p := d.cfg.ProjectByName(task.Project)
	if p != nil && !p.IsStack() && p.Polls() && workProject(d.cfg, *p) == project {
		in.TeamID, in.ProjectID = p.TeamID, p.ProjectID
	}
	d.mu.Unlock()
	if in.TeamID == "" {
		return view, in, errors.New("set a Linear team on this repository in project settings or choose a Lola draft")
	}
	teams, err := api.Teams(ctx)
	if err != nil {
		return view, in, d.linearErr("check Linear team", err)
	}
	for _, t := range teams {
		if t.ID == in.TeamID {
			view.Team = t.Name + " (" + t.Key + ")"
			break
		}
	}
	if view.Team == "" {
		return view, in, errors.New("the configured Linear team is unavailable")
	}
	if in.ProjectID != "" {
		projects, err := api.Projects(ctx, in.TeamID)
		if err != nil {
			return view, in, d.linearErr("check Linear project", err)
		}
		for _, p := range projects {
			if p.ID == in.ProjectID {
				view.Project = p.Name
				break
			}
		}
		if view.Project == "" {
			return view, in, errors.New("the configured Linear project is unavailable for this team")
		}
	}
	return view, in, nil
}

func linearDestination(repo string, view proposalPreview, in linear.IssueCreate) work.Destination {
	return work.Destination{Repository: repo, Team: view.Team, Project: view.Project, Token: verificationID(repo, in.TeamID, in.ProjectID, view.Team, view.Project)}
}

func (d *Daemon) previewDestination(ctx context.Context, repo string) protocol.Response {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	api, err := d.goalAPI()
	if err != nil {
		return protocol.Response{Error: err.Error()}
	}
	view, in, err := d.proposalTarget(ctx, api, work.Task{Project: repo}, d.workContext(ctx, false).Projects[repo])
	if err != nil {
		return protocol.Response{Error: err.Error()}
	}
	return dataResponse(linearDestination(repo, view, in))
}

// Only the scheduler can supply a standing destination. Public requests
// always require a matching preview of the entire issue.
func (d *Daemon) linearProposal(ctx context.Context, a work.Change, standing *work.Destination) protocol.Response {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	if _, loaded := d.workPublishing.LoadOrStore(a.ProposalID, true); loaded {
		return protocol.Response{Error: "this proposal is being checked, refresh before retrying"}
	}
	defer d.workPublishing.Delete(a.ProposalID)
	x := d.workStore.View()
	if p := x.Proposal(a.ProposalID); p != nil && p.Publishing && standing == nil {
		return protocol.Response{Error: "automatic Linear creation is in progress"}
	}
	if a.Op == "publishProposal" && x.Proposal(a.ProposalID) == nil && x.Replayed(a) {
		return dataResponse(x.Snapshot)
	}
	c := d.workContext(ctx, false)
	task, err := x.ReviewTask(a, c)
	if err != nil {
		return protocol.Response{Error: err.Error()}
	}
	api, err := d.goalAPI()
	if err != nil {
		return protocol.Response{Error: err.Error()}
	}
	project := c.Projects[task.Project]
	view, in, err := d.proposalTarget(ctx, api, task, project)
	if err != nil {
		return protocol.Response{Error: err.Error()}
	}
	in.Title = task.Title
	in.Description = task.Brief + "\n\nAcceptance criteria\n" + task.Criteria
	if d.goalHold("", in.Description) != "" {
		return protocol.Response{Error: "reserved issue text or unavailable goal records"}
	}
	view.Title, view.Description = in.Title, in.Description
	p := x.Proposal(a.ProposalID)
	// Bind both the actual IDs and displayed names to the reviewed text.
	raw, _ := json.Marshal([]any{p.ID, p.Manager, task, view, in})
	view.Review = verificationID(string(raw))
	if p.IssueID != "" && p.Review != view.Review {
		return protocol.Response{Error: "Linear destination changed. Check the original issue " + p.IssueID + " before retrying."}
	}
	if standing != nil {
		if p.IssueID != "" || *standing != linearDestination(task.Project, view, in) {
			return protocol.Response{Error: "The Linear destination changed. Check the report settings."}
		}
		a.Review = view.Review
	}
	if a.Op == "previewProposal" {
		return dataResponse(view)
	}
	if a.Review != view.Review {
		return protocol.Response{Error: "the issue or destination changed. Preview Linear again."}
	}
	in.ID = p.IssueID
	if in.ID == "" {
		in.ID = goal.NewID()
	}
	// First check for an interrupted create. A read failure is not proof of absence.
	found, err := api.LookupGoalIssue(ctx, in.ID)
	if err != nil {
		return protocol.Response{Error: d.linearErr("check issue", err).Error()}
	}
	if found != nil && (p.IssueID == "" || found.ID != in.ID || found.TeamID != in.TeamID || found.ProjectID != in.ProjectID || found.Title != in.Title || found.Description != in.Description || found.ArchivedAt != "" || found.Identifier == "") {
		return protocol.Response{Error: "Linear issue " + in.ID + " differs from the submitted proposal. Check it in Linear."}
	}
	current := d.workContext(ctx, false)
	if current.Projects[task.Project] != project {
		return protocol.Response{Error: "repository settings changed, preview again"}
	}
	err = d.workStore.Update(func(cur *work.Image) error {
		return cur.ReserveIssue(a, current, in.ID)
	})
	if err != nil && !errors.Is(err, work.Unchanged) {
		return protocol.Response{Error: err.Error()}
	}
	// A replayed request may have been completed or superseded.
	live := d.workStore.View()
	pending := live.Proposal(a.ProposalID)
	if pending == nil || pending.IssueID != in.ID || pending.Review != a.Review {
		return protocol.Response{Error: "proposal changed, refresh Work"}
	}
	if _, err := live.ReviewTask(a, current); err != nil {
		return protocol.Response{Error: err.Error()}
	}
	var identifier string
	if found != nil {
		identifier = found.Identifier
	} else {
		id, key, err := api.CreateIssue(ctx, in)
		if err != nil || id != in.ID || key == "" {
			msg := "Linear creation unconfirmed. Refresh Work and retry this proposal to check the same issue."
			if err != nil {
				msg += " " + d.linearErr("create issue", err).Error()
			}
			return protocol.Response{Error: msg}
		}
		identifier = key
	}
	err = d.workStore.Update(func(cur *work.Image) error { return cur.ConfirmIssue(p.ID, in.ID, identifier, time.Now()) })
	if err != nil {
		return protocol.Response{Error: fmt.Sprintf("Linear created %s. Retry this proposal to reconcile the receipt.", identifier)}
	}
	return dataResponse(d.workStore.View().Snapshot)
}

// A failed or interrupted automatic creation stays in Needs you. Do not retry
// the batch, or send tasks for a different repository to the selected team.
func (d *Daemon) createReportIssues(ctx context.Context, q work.Turn, tasks []work.Proposal) {
	for _, p := range tasks {
		var msg string
		switch {
		case ctx.Err() != nil:
			msg = "Automatic Linear creation was interrupted."
		case q.CheckReport(d.workStore.View().Manager(q.Manager)) != nil:
			msg = "Automation settings changed before Linear creation."
		case q.Destination.Repository != p.Project:
			msg = "Task belongs to another repository."
		default:
			a := work.Change{Op: "publishProposal", ManagerID: q.Manager, Rev: q.Rev, ProposalID: p.ID, Task: p.Task, Request: fmt.Sprintf("report-%d-%d", q.EventID, p.ID)}
			result := d.linearProposal(ctx, a, &q.Destination)
			if result.OK {
				continue
			}
			msg = result.Error
		}
		if err := d.workStore.Update(func(x *work.Image) error {
			return x.RequireReview(p.ID, msg, time.Now())
		}); err != nil && !errors.Is(err, work.Unchanged) {
			d.logf("", "Work issue receipt failed: %v", err)
		}
	}
}
