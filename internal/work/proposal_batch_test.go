package work

import (
	"errors"
	"slices"
	"testing"
)

func TestProposalChangeReplayCompatibility(t *testing.T) {
	a := Change{Request: "previous", Op: "acceptProposal", ManagerID: "manager-1", Rev: 1, ProposalID: 3, Task: Task{Project: "server", Title: "Update", Brief: "Upgrade", Criteria: "Build passes"}}
	// Recorded by the daemon before proposalIds existed.
	x := &Image{Requests: map[string]string{a.Request: "ae59027ef8556f3891f4c79fe6d51ee40c6c6e971cab40864148fb4e81d2050b"}}
	if !x.Replayed(a) || !errors.Is(x.recordRequest(a), Unchanged) {
		t.Fatal("a retry after upgrading should keep the original request hash")
	}
}

func proposalBatch(t *testing.T) (*Store, Context, Change) {
	t.Helper()
	s, c := example(t)
	m := s.View().Managers[0]
	if err := s.Update(func(x *Image) error {
		return x.offer(Turn{Op: "propose", Manager: m.ID, Output: "review"}, c, `{"summary":"Check updates","proposals":[
			{"project":"server","title":"Upgrade","brief":"Update backend","criteria":"Build passes","evidence":"Source A"},
			{"project":"client","title":"Upgrade","brief":"Update frontend","criteria":"Tests pass","evidence":"Source B"},
			{"project":"server","title":"Audit","brief":"Review dependencies","criteria":"No alerts","evidence":"Source C"},
			{"project":"client","title":"Check","brief":"Review release notes","criteria":"No regressions","evidence":"Source D"}
		]}`)
	}); err != nil {
		t.Fatal(err)
	}
	p := s.View().Proposals
	return s, c, Change{Request: "batch", Op: "acceptProposals", ManagerID: m.ID, Rev: m.Rev, ReplyID: p[0].ReplyID,
		ProposalIDs: []int{p[0].ID, p[1].ID, p[2].ID, p[3].ID}}
}

func TestAcceptProposalsUsesOnlySelectedStoredTasks(t *testing.T) {
	s, c, a := proposalBatch(t)
	before := s.View()
	a.ProposalIDs = a.ProposalIDs[:2]
	a.Task = Task{Project: "client", Title: "Unreviewed", Brief: "Other", Criteria: "Other"}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err != nil {
		t.Fatal(err)
	}
	s, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if x.Version != before.Version+1 || len(x.Tickets) != 2 || len(x.Proposals) != 2 || len(x.Events) != len(before.Events)+4 {
		t.Fatal("expected one commit with two drafts, two decisions and two untouched proposals")
	}
	for i, ticket := range x.Tickets {
		p := before.Proposals[i]
		if ticket.State != "draft" || ticket.Manager != p.Manager || !slices.Equal(ticket.Projects, []string{p.Project}) || ticket.Title != p.Title || ticket.Brief != p.Brief || ticket.Criteria != p.Criteria || ticket.Link != "" {
			t.Fatalf("unexpected draft %+v", ticket)
		}
		decision := x.Events[len(before.Events)+i*2+1]
		if decision.Kind != "decision" || decision.Ticket != ticket.ID || decision.ProposalID != p.ID || x.Proposal(p.ID) != nil {
			t.Fatalf("missing proposal decision %+v", decision)
		}
	}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); !errors.Is(err, Unchanged) || s.View() != x {
		t.Fatal("retry after reopening changed persisted batch", err)
	}
	a.ProposalIDs = []int{x.Proposals[0].ID, x.Proposals[1].ID}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil || errors.Is(err, Unchanged) || s.View() != x {
		t.Fatal("same request ID with another selection must be refused", err)
	}
}

func TestAcceptProposalsRejectsWholeBatch(t *testing.T) {
	s, c, batch := proposalBatch(t)
	before := s.View()
	for _, test := range []struct {
		name   string
		change func(*Change, *Image, *Proposal)
	}{
		{"empty", func(a *Change, _ *Image, _ *Proposal) { a.ProposalIDs = nil }},
		{"one", func(a *Change, _ *Image, _ *Proposal) { a.ProposalIDs = a.ProposalIDs[:1] }},
		{"five", func(a *Change, x *Image, p *Proposal) {
			extra := *p
			extra.ID, extra.Title = x.LastEvent+1, "Follow up"
			x.Add(c.Now, p.Manager, "", "proposal", extra.Title, "")
			x.Proposals = append(x.Proposals, &extra)
			a.ProposalIDs = append(a.ProposalIDs, extra.ID)
		}},
		{"repeated", func(a *Change, _ *Image, _ *Proposal) { a.ProposalIDs[3] = a.ProposalIDs[0] }},
		{"already resolved", func(a *Change, _ *Image, _ *Proposal) { a.ProposalIDs[3] = 999 }},
		{"missing reply", func(a *Change, x *Image, _ *Proposal) {
			a.ReplyID = 0
			for _, p := range x.Proposals {
				p.ReplyID = 0
			}
		}},
		{"wrong reply", func(_ *Change, _ *Image, p *Proposal) { p.ReplyID++ }},
		{"wrong manager", func(_ *Change, _ *Image, p *Proposal) { p.Manager = "other" }},
		{"old revision", func(a *Change, _ *Image, _ *Proposal) { a.Rev++ }},
		{"paused", func(_ *Change, x *Image, _ *Proposal) { x.Managers[0].Paused = true }},
		{"out of scope", func(_ *Change, _ *Image, p *Proposal) { p.Project = "private" }},
		{"invalid task", func(_ *Change, _ *Image, p *Proposal) { p.Criteria = "" }},
		{"publishing", func(_ *Change, _ *Image, p *Proposal) { p.Publishing = true }},
		{"reserved", func(_ *Change, _ *Image, p *Proposal) { p.IssueID, p.Review = "reserved", "receipt" }},
		{"duplicate in batch", func(_ *Change, _ *Image, p *Proposal) { p.Title = " UPGRADE " }},
		{"existing ticket", func(_ *Change, x *Image, p *Proposal) {
			x.Tickets = append(x.Tickets, &Ticket{ID: "LOL-1", Manager: "other", Title: "CHECK", Projects: []string{"server", p.Project}})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := s.Update(func(x *Image) error {
				a := batch
				a.ProposalIDs = slices.Clone(batch.ProposalIDs)
				test.change(&a, x, x.Proposals[3])
				return x.Apply(a, c)
			})
			if err == nil || errors.Is(err, Unchanged) || s.View() != before || s.View().Replayed(batch) {
				t.Fatal("invalid batch was accepted or partially applied", err)
			}
		})
	}
	if err := s.Update(func(x *Image) error { return x.Apply(batch, c) }); err != nil || len(s.View().Tickets) != 4 || len(s.View().Proposals) != 0 {
		t.Fatal("failed requests should leave all four proposals available", err)
	}
}
