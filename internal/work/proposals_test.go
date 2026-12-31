package work

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/research"
)

const proposalReply = `{"summary":"Review the evidence","proposals":[{"project":"server","title":"Review update","brief":"Verify compatibility","criteria":"Build passes","evidence":"Source A"}]}`

func TestReportOffersWithoutCreating(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Interval = 0
	m.Automations = []Automation{{Name: "Daily updates", Trigger: "daily", At: "09:00", Prompt: "Check", Web: true, Output: "review"}}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	run := func() {
		t.Helper()
		if err := s.Update(func(x *Image) error {
			if err := x.Schedule(x.Manager(m.ID), c); err != nil {
				return err
			}
			if len(x.Queue) != 1 {
				t.Fatal("page check skipped")
			}
			q := x.Queue[0]
			if q.Report != "Daily updates" || !q.Web || q.Output != "review" {
				t.Fatal(q)
			}
			prior := x.ResearchRequest(q, c.Now).PreviouslySeen
			c.Findings = []research.Finding{{Name: "Client", Details: "New upstream release", URL: "https://example.org/feed"}}
			inst, input, err := x.Prompt(q, c)
			if err != nil || !strings.Contains(inst, "proposals") || !strings.Contains(input, "New upstream release") {
				t.Fatal(inst, input, err)
			}
			if len(prior) > 0 && !strings.Contains(input, `"previousReport":"Review the evidence"`) {
				t.Fatal("missing summary of prior check", input)
			}
			if err = x.BeginTurn(q); err != nil {
				return err
			}
			return x.FinishTurn(q, c, strings.Replace(proposalReply, "Source A", "https://example.org/feed", 1), nil)
		}); err != nil {
			t.Fatal(err)
		}
	}
	c.Now = c.Now.Add(time.Hour)
	run()
	c.Now = c.Now.Add(24 * time.Hour)
	run()
	x := s.View()
	if len(x.Tickets) != 0 || len(x.Proposals) != 1 || len(x.Attempts) != 0 || len(x.Public().Proposals) != 0 || len(x.ResearchRequest(Turn{Manager: m.ID, Report: "Daily updates"}, c.Now).PreviouslySeen) != 1 {
		t.Fatal(x)
	}
	raw, _ := json.Marshal(x.Public())
	if strings.Contains(string(raw), "New upstream release") {
		t.Fatal("leaked private observations")
	}
	p := x.Proposals[0]
	a := Change{Op: "acceptProposal", ProposalID: p.ID, ManagerID: p.Manager, Rev: x.Manager(p.Manager).Rev, Task: p.Task, Request: "review"}
	a.Task.Title = "Edited title"
	a.Task.Project = "private"
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil {
		t.Fatal("accepted excluded repository")
	}
	a.Task.Project = "client"
	mustChange(t, s, c, a)
	x = s.View()
	if len(x.Proposals) != 0 || len(x.Tickets) != 1 || x.Tickets[0].Title != "Edited title" || x.Tickets[0].State != "draft" || len(x.Grants) != 0 {
		t.Fatal(x)
	}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil {
		t.Fatal("proposal created twice")
	}
	c.Now = c.Now.Add(24 * time.Hour)
	run()
	if len(s.View().Proposals) > 0 {
		t.Fatal("same finding offered again")
	}
}

func TestManualProposalAndDismissal(t *testing.T) {
	s, c := example(t)
	m := s.View().Managers[0]
	mustChange(t, s, c, Change{Op: "propose", ManagerID: m.ID, Text: "Check supplied release notes"})
	q := s.View().Queue[0]
	finish := func(raw string) error {
		return s.Update(func(x *Image) error {
			if err := x.BeginTurn(q); err != nil {
				return err
			}
			return x.FinishTurn(q, c, raw, nil)
		})
	}
	for _, bad := range []string{"text", strings.Replace(proposalReply, "server", "private", 1), strings.Replace(proposalReply, "Source A", "", 1)} {
		if err := finish(bad); err == nil || len(s.View().Proposals) > 0 {
			t.Fatal("accepted invalid reply", bad)
		}
	}
	if err := finish(proposalReply); err != nil {
		t.Fatal(err)
	}
	p := s.View().Proposals[0]
	mustChange(t, s, c, Change{Op: "dismissProposal", ManagerID: m.ID, Rev: m.Rev, ProposalID: p.ID})
	if len(s.View().Proposals) > 0 || len(s.View().Tickets) > 0 {
		t.Fatal(s.View())
	}
}

func TestFollowUpOnSelectedReport(t *testing.T) {
	s, c := example(t)
	m := s.View().Managers[0]
	mustChange(t, s, c, Change{Op: "run", ManagerID: m.ID})
	q := s.View().Queue[0]
	finish := func(raw string) {
		t.Helper()
		if err := s.Update(func(x *Image) error {
			if err := x.BeginTurn(q); err != nil {
				return err
			}
			return x.FinishTurn(q, c, raw, nil)
		}); err != nil {
			t.Fatal(err)
		}
	}
	finish("Review this dependency")
	x := s.View()
	var id int
	for _, e := range x.Events {
		if e.Kind == "reply" && e.ReportID == q.EventID && e.ReportOnly {
			id = e.ID
		}
	}
	if id == 0 || len(x.Proposals)+len(x.Tickets) != 0 {
		t.Fatal(x)
	}
	a := Change{Op: "propose", ManagerID: m.ID, ReplyID: id}
	mustChange(t, s, c, a)
	x = s.View()
	q = x.Queue[0]
	_, input, err := x.Prompt(q, c)
	if err != nil || !strings.Contains(input, `"selectedReport":"Review this dependency"`) || strings.Count(input, "Review this dependency") != 1 || q.Web || q.WithAlerts {
		t.Fatal(input, err)
	}
	finish(proposalReply)
	x = s.View()
	if len(x.Proposals) != 1 || x.Proposals[0].ReplyID != id || len(x.Tickets) != 0 {
		t.Fatal(x)
	}
	m = x.Manager(m.ID)
	m.Exclude = append(m.Exclude, "client")
	mustChange(t, s, c, Change{Op: "manager", Manager: *m})
	if err := s.View().Enqueue(a, c); err == nil || !strings.Contains(err.Error(), "last settings change") {
		t.Fatal(err)
	}
}

func TestReportCreationPermissions(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	check := func(m Manager) {
		t.Helper()
		err := s.Update(func(x *Image) error {
			return x.Apply(Change{Op: "manager", Request: "invalid", Manager: m}, c)
		})
		if err == nil {
			t.Fatal("invalid automatic output accepted", m)
		}
	}
	m.Output = "other"
	check(m)
	m.Output = "lola"
	check(m) // No daily limit.
	m.DailyRuns = 1
	m.Output = "linear"
	check(m) // No destination.
	m.Destination = Destination{Repository: "private", Team: "Team", Token: "checked"}
	check(m)
	m.Destination.Repository = "server"
	m.Output = "review"
	check(m) // Stale standing permission.
	m.Destination = Destination{}
	m.Automations = []Automation{{Name: "Extra", Trigger: "daily", At: "07:00", Prompt: "Watch", Output: "linear"}}
	check(m)
	m.Automations[0].Destination = Destination{Repository: "server", Team: "Team", Token: "checked"}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	mustChange(t, s, c, Change{Op: "run", ManagerID: m.ID, Report: "Extra"})
	q := s.View().Queue[0]
	if q.Output != "review" || q.Destination != (Destination{}) {
		t.Fatal(q)
	}
}

func TestAutomaticDraftDoesNotRepeatOnRewordedEvidence(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.DailyRuns, m.Output, m.Dependabot = 2, "lola", true
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	for _, out := range []string{proposalReply, strings.Replace(proposalReply, "Source A", "New wording", 1)} {
		c.Now = c.Now.Add(16 * time.Minute)
		if err := s.Update(func(x *Image) error {
			if err := x.Schedule(x.Manager(m.ID), c); err != nil {
				return err
			}
			q := x.Queue[0]
			if err := x.BeginTurn(q); err != nil {
				return err
			}
			return x.FinishTurn(q, c, out, nil)
		}); err != nil {
			t.Fatal(err)
		}
	}
	x, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	state := x.View()
	if len(state.Tickets) != 1 || len(state.Proposals) != 0 || state.Tickets[0].State != "draft" || state.Manager(m.ID).RunsUsed != 2 {
		t.Fatal(state)
	}
}
