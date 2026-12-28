package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/work"
)

type issueText struct{ Title, Description string }
type workPreview struct {
	Ticket, Issue, Identifier string
	Revision                  int
	Local, Linear             issueText
	Review                    string
}

// No automatic last-writer-wins. Bind the human's choice to both reviewed
// texts and re-read Linear before any write. Never transfer execution state.
func (d *Daemon) syncWork(ctx context.Context, a work.Change) (workPreview, error) {
	var v workPreview
	x := d.workStore.View()
	t := x.Ticket(a.TicketID)
	if t == nil || t.State != "draft" || t.Rev != a.Rev || len(t.Projects) != 1 || len(t.Sessions) > 0 || x.Root(t).Comparison || x.Root(t).State != "draft" {
		return v, errors.New("choose a current single-project draft")
	}
	c := d.workContext(ctx, false)
	p := c.Projects[t.Projects[0]]
	m := x.Manager(t.Manager)
	if m == nil || m.Paused || !m.Allows(p) || p.IsStack {
		return v, errors.New("choose an active manager and scoped repository")
	}
	id, linked := strings.CutPrefix(t.Link, "linear:")
	if !linked && t.Link == "" && t.Parent != "" {
		id = a.Issue
	}
	if id == "" || linked && a.Issue != "" && a.Issue != id {
		return v, errors.New("use a linked issue or specify an exported sub-issue")
	}
	api, err := d.ensureLinear()
	if err != nil {
		return v, err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	remote, err := api.IssueDetail(ctx, id)
	if err != nil {
		return v, err
	}
	if remote.ID == "" || remote.TeamID == "" || remote.ArchivedAt != "" || linked && remote.ID != id || d.goalHold(remote.ID, remote.Description, remote.IssueRelations) != "" {
		return v, errors.New("issue is unavailable for Work sync")
	}
	if _, err := d.planProject(p.ID, remote.TeamID); err != nil {
		return v, err
	}
	if !linked && (remote.ParentID == "" || x.Root(t).Link != "linear:"+remote.ParentID) {
		return v, errors.New("the issue must belong to the linked Linear parent")
	}
	for _, other := range x.Tickets {
		if other.ID != t.ID && other.Link == "linear:"+remote.ID {
			return v, errors.New("another ticket already links this issue")
		}
	}
	prefix := remote.Identifier + " · "
	v = workPreview{Ticket: t.ID, Revision: t.Rev, Issue: remote.ID, Identifier: remote.Identifier, Local: issueText{strings.TrimPrefix(t.Title, prefix), t.Brief}, Linear: issueText{remote.Title, remote.Description}}
	// Keep the generated plan footer and separate acceptance criteria intact.
	if t.Parent != "" {
		_, footer, found := strings.Cut(remote.Description, "\n\n---\n_Step ")
		v.Local.Description += "\n\nAcceptance criteria\n" + t.Criteria
		if found {
			v.Local.Description += "\n\n---\n_Step " + footer
		}
	}
	raw, _ := json.Marshal(v)
	v.Review = verificationID(string(raw), p.Fingerprint, m.ID, fmt.Sprint(m.Rev))
	if a.Direction == "" {
		return v, nil
	}
	if a.Request == "" || len(a.Request) > 120 || x.Requests[a.Request] != "" {
		return v, errors.New("use a new sync request ID")
	}
	if a.Review != v.Review || a.Direction != "pull" && a.Direction != "push" {
		return v, errors.New("review the latest local and Linear text before syncing")
	}
	update := *t
	update.Link = "linear:" + remote.ID
	if a.Direction == "pull" {
		update.Title, update.Brief = remote.Title, remote.Description
		if strings.HasPrefix(t.Title, prefix) {
			update.Title = prefix + update.Title
		}
		if t.Parent != "" {
			body, _, _ := strings.Cut(remote.Description, "\n\n---\n_Step ")
			if brief, criteria, ok := strings.Cut(body, "\n\nAcceptance criteria\n"); ok {
				update.Brief, update.Criteria = brief, criteria
			} else {
				update.Brief = body
			}
		}
	}
	if a.Direction == "push" {
		if d.goalHold(remote.ID, v.Local.Description) != "" || strings.TrimSpace(v.Local.Title) == "" {
			return v, errors.New("invalid or reserved issue text")
		}
		writer, ok := api.(interface {
			UpdateIssueText(context.Context, string, string, string) error
		})
		if !ok {
			return v, errors.New("Linear text updates unavailable")
		}
		if current := d.workStore.View(); current.Manager(m.ID) == nil || current.Manager(m.ID).Rev != m.Rev || current.Root(current.Ticket(t.ID)).Rev != x.Root(t).Rev || d.managerSource(p) == "" {
			return v, errors.New("workspace changed, preview again")
		}
		if v.Local != v.Linear {
			if err := writer.UpdateIssueText(ctx, remote.ID, v.Local.Title, v.Local.Description); err != nil {
				return v, err
			}
		}
	}
	err = d.workStore.Update(func(cur *work.Image) error {
		if cur.Manager(m.ID) == nil || cur.Manager(m.ID).Rev != m.Rev || cur.Root(cur.Ticket(t.ID)).Rev != x.Root(t).Rev {
			return errors.New("ticket changed, preview again")
		}
		if err := cur.Apply(work.Change{Op: "ticket", Ticket: update, Request: a.Request}, c); err != nil {
			return err
		}
		cur.Add(c.Now, m.ID, t.ID, "decision", "Linear "+a.Direction+" · "+remote.Identifier, "")
		return nil
	})
	if err != nil && a.Direction == "push" {
		return v, fmt.Errorf("Linear may be updated, preview again before retrying: %w", err)
	}
	return v, err
}
