package work

import (
	"strings"
	"testing"
	"time"
)

func TestWorkflowDraftAndCapacity(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.WorkerCap = 1
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	a := Change{Op: "workflow", Text: "parallel", Ticket: Ticket{Title: "Ship", Brief: "Build", Criteria: "Tests", Manager: m.ID, Projects: []string{"server", "client"}}}
	mustChange(t, s, c, a)
	if len(s.View().Tickets) != 3 || len(s.View().Grants) != 0 {
		t.Fatal("expected drafts only")
	}
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	x := s.View()
	one, two := x.Tickets[1], x.Tickets[2]
	if why := x.Eligibility(two, c); why != "" {
		t.Fatal(why)
	}
	if err := s.Update(func(v *Image) error {
		return v.BeginLaunch(one.ID, one.Rev, Attempt{Ticket: one.ID, Project: "server", Branch: "test", Session: "w"}, c)
	}); err != nil {
		t.Fatal(err)
	}
	if why := s.View().Eligibility(two, c); why != "Waiting for manager capacity" {
		t.Fatal(why)
	}
	a.Text = "verify"
	a.Ticket.Projects = []string{"client"}
	mustChange(t, s, c, a)
	x = s.View()
	task, verify := x.Tickets[4], x.Tickets[5]
	if len(verify.After) != 1 || verify.After[0] != task.ID {
		t.Fatal(verify)
	}
	sha := strings.Repeat("b", 40)
	if err := s.Update(func(v *Image) error { v.Ticket(task.ID).State = "done"; v.Accepted[task.ID] = ":" + sha; return nil }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.View().Prerequisites(verify), sha) {
		t.Fatal("missing verified identity")
	}
}

func TestAttentionAutomationBudget(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.OnAttention = true
	m.DailyRuns = 1
	m.Interval = 0
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	c.Sessions["s"] = Session{ID: "s", Project: "private", Attention: true, Status: "blocked"}
	if s.View().WatchChanged(c) {
		t.Fatal("excluded session")
	}
	c.Sessions["s"] = Session{ID: "s", Project: "client", Attention: true, Status: "blocked"}
	if err := s.Update(func(x *Image) error { return x.Observe(c) }); err != nil {
		t.Fatal(err)
	}
	c.Now = c.Now.Add(15 * time.Minute)
	if err := s.Update(func(x *Image) error { return x.Schedule(x.Managers[0], c) }); err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if len(x.Queue) != 1 || x.Queue[0].Op != "run" || x.Managers[0].AttentionPending || x.WatchChanged(c) {
		t.Fatal("did not consume transition once")
	}
	mustChange(t, s, c, Change{Op: "pause", ManagerID: m.ID, Rev: x.Managers[0].Rev})
	mustChange(t, s, c, Change{Op: "resume", ManagerID: m.ID, Rev: s.View().Managers[0].Rev})
	m = *s.View().Managers[0]
	m.RunsUsed = 0
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	c.Sessions["s"] = Session{ID: "s", Project: "client", Attention: true, Status: "ci_failed"}
	if err := s.Update(func(x *Image) error { return x.Observe(c) }); err != nil {
		t.Fatal(err)
	}
	cur := s.View().Managers[0]
	if Due(cur, c.Now.Add(time.Hour)) || !Due(cur, c.Now.Add(24*time.Hour)) {
		t.Fatal("budget did not survive edit or reset next day")
	}
}

func TestManagerLinearExport(t *testing.T) {
	s, c := example(t)
	mustChange(t, s, c, Change{Op: "workflow", Text: "verify", Ticket: Ticket{Title: "Export", Brief: "Build", Criteria: "Check", Manager: "manager-1", Projects: []string{"server"}}})
	x := s.View()
	d, err := x.LinearPlan("LOL-1", x.Tickets[0].Rev, "TEST-1")
	if err != nil || len(d.Steps) != 2 || len(d.Steps[1].BlockedBy) != 1 || d.Steps[1].BlockedBy[0] != 1 || !strings.Contains(d.Steps[0].Description, "Check") {
		t.Fatal(d, err)
	}
	if _, err := x.LinearPlan("LOL-1", 0, "TEST-1"); err == nil {
		t.Fatal("exported stale plan")
	}
}

func TestAutoPlanKeepsLinearOwnership(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.AutoPlan = true
	m.DailyRuns = 1
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{Title: "Original", Manager: m.ID, Projects: []string{"server"}, Link: "linear:issue"}})
	if err := s.Update(func(x *Image) error {
		if !x.QueueIntakePlan("LOL-1", c) {
			t.Fatal("not planned")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	q := s.View().Queue[0]
	if err := s.Update(func(x *Image) error { return x.BeginTurn(q) }); err != nil {
		t.Fatal(err)
	}
	out := `{"steps":[{"project":"server","title":"A","criteria":"test","brief":"first"},{"project":"server","title":"B","criteria":"check","brief":"second","after":[1]}]}`
	if err := s.Update(func(x *Image) error { return x.FinishTurn(q, c, out, nil) }); err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if len(x.Tickets) != 3 || x.Tickets[0].Link != "linear:issue" || len(x.Grants) != 0 || x.QueueIntakePlan("LOL-1", c) {
		t.Fatal("unexpected intake result")
	}
	if err := s.Update(func(v *Image) error {
		return v.Apply(Change{Op: "start", TicketID: "LOL-1", Rev: x.Tickets[0].Rev, Request: "start"}, c)
	}); err == nil {
		t.Fatal("started duplicate worker")
	}
}
