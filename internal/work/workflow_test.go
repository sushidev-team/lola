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
	x = s.View()
	if event := x.Events[len(x.Events)-1]; event.Session != "w" || event.LaunchMode != "worker" {
		t.Fatal("manual launch did not record local delivery", event)
	}
	if events := x.Public().Events; len(events) == 0 || events[len(events)-1].LaunchMode != "" {
		t.Fatal("unexpected phone projection", events)
	}
	c.Sessions = map[string]Session{"w": {ID: "w", Live: true, HoldsSlot: true, Status: "idle · none"}}
	if why := s.View().Eligibility(two, c); why != "Waiting for a worker slot · "+one.ID+" has an open session" {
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

func TestLocalComparisonRequiresFreshReviews(t *testing.T) {
	s, c := example(t)
	mustChange(t, s, c, Change{Op: "workflow", Text: "compare", Ticket: Ticket{Title: "Compare", Brief: "Build", Criteria: "Tests", Manager: s.View().Managers[0].ID, Projects: []string{"server"}}})
	x := s.View()
	if !x.Tickets[0].Comparison || x.Tickets[1].Agent != "claude" || x.Tickets[2].Agent != "codex" {
		t.Fatal(x.Tickets)
	}
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	c.Sessions = map[string]Session{}
	for _, v := range s.View().Children("LOL-1") {
		id := v.ID
		c.Sessions[id] = Session{ID: id, Project: "server", Head: "revision"}
		if err := s.Update(func(x *Image) error {
			if err := x.BeginLaunch(id, v.Rev, Attempt{Ticket: id, Session: id, Branch: id, Project: "server"}, c); err != nil {
				return err
			}
			x.FinishLaunch(len(x.Attempts)-1, true, "started", c.Now)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		mustChange(t, s, c, Change{Op: "review", TicketID: id, Text: "reviewed"})
	}
	a := Change{Op: "done", TicketID: "LOL-1", Rev: s.View().Ticket("LOL-1").Rev, Winner: "LOL-2", Text: "simpler", Request: "pick"}
	old := c.Sessions["LOL-3"]
	c.Sessions["LOL-3"] = Session{ID: "LOL-3", Project: "server", Head: "new"}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil {
		t.Fatal("accepted stale attempt")
	}
	c.Sessions["LOL-3"] = old
	mustChange(t, s, c, a)
	x = s.View()
	if x.Ticket("LOL-1").Winner != "LOL-2" || x.Ticket("LOL-2").State != "done" || x.Ticket("LOL-3").State != "cancelled" {
		t.Fatal("incorrect result")
	}
}

func TestBudgetAndPreapprovedRetry(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		s, c := example(t)
		m := *s.View().Managers[0]
		m.WorkerUSD = 5
		mustChange(t, s, c, Change{Op: "manager", Manager: m})
		mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{Title: "Fix", Manager: m.ID, Projects: []string{"server"}, Brief: "Fix", Criteria: "Tests", Limit: 2}})
		mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1", RetryOnce: true})
		cur := func() *Ticket { return s.View().Ticket("LOL-1") }
		if s.View().Eligibility(cur(), c) == "" {
			t.Fatal("missing usage allowed")
		}
		c.WorkerSpend = map[string]float64{m.ID: 5}
		if reason := s.View().Eligibility(cur(), c); reason != "Estimated daily worker cost limit reached ($5.00 of $5.00)" {
			t.Fatalf("expected a hold with estimated costs, got %q", reason)
		}
		c.WorkerSpend[m.ID] = 1
		if err := s.Update(func(x *Image) error {
			if err := x.BeginLaunch("LOL-1", x.Ticket("LOL-1").Rev, Attempt{Ticket: "LOL-1", Session: "worker", Branch: "test", Project: "server"}, c); err != nil {
				return err
			}
			x.FinishLaunch(0, true, "started", c.Now)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if revoke {
			mustChange(t, s, c, Change{Op: "revokeRetry", TicketID: "LOL-1"})
		}
		c.Occupied = map[string]bool{"worker": true}
		if !revoke {
			if err := s.Update(func(x *Image) error {
				return x.Apply(Change{Op: "fail", TicketID: "LOL-1", Rev: x.Ticket("LOL-1").Rev, Text: "failed", Request: "live"}, c)
			}); err == nil {
				t.Fatal("retried live worker")
			}
		}
		c.Occupied = nil
		mustChange(t, s, c, Change{Op: "fail", TicketID: "LOL-1", Text: "test failed"})
		if cur().RetryOnce || revoke && cur().State != "failed" || !revoke && s.View().Eligibility(cur(), c) != "" {
			t.Fatal(cur())
		}
	}
}
