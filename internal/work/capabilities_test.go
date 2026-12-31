package work

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestManagerCapabilitiesHoldOnlyRequestedReports(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Web, m.OnCI, m.Watch = true, true, false
	m.Capabilities = &Capabilities{Dependabot: true}
	m.Automations = []Automation{
		{Name: "Combined", Prompt: "Research", Trigger: "daily", At: "09:00", Web: true, Dependabot: true, AlsoOn: "attention"},
		{Name: "Allowed", Prompt: "Check", Trigger: "interval", Interval: 15, Dependabot: true},
	}
	m.DailyRuns = 1
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	c.Now = c.Now.Add(time.Hour)
	c.Sessions["s"] = Session{ID: "s", Project: "server", Attention: true, CIFailure: "pr:1", Status: "failed"}
	x := s.View()
	if x.WatchChanged(c) {
		t.Fatal("only held reports watch for events")
	}
	for _, name := range []string{"", "Combined"} {
		err := s.Update(func(x *Image) error {
			return x.Enqueue(Change{Op: "run", ManagerID: m.ID, Report: name}, c)
		})
		if err == nil || !strings.Contains(err.Error(), "web search") {
			t.Fatal("expected an actionable web search restriction", err)
		}
	}
	before := x.Manager(m.ID)
	if len(x.Queue) > 0 || before.RunsUsed != 0 || !Due(before, c.Now) {
		t.Fatal("held reports charged or blocked their sibling", x.Queue, before)
	}
	if err := s.Update(func(x *Image) error { return x.Schedule(x.Manager(m.ID), c) }); err != nil {
		t.Fatal(err)
	}
	x = s.View()
	cur := x.Manager(m.ID)
	if len(x.Queue) != 1 || x.Queue[0].Report != "Allowed" || !x.Queue[0].UsesAlerts(cur) || x.Queue[0].Web || cur.RunsUsed != 1 || cur.LastRun != before.LastRun || cur.Automations[0].LastRun != before.Automations[0].LastRun {
		t.Fatal("wrong schedule or billing", cur, x.Queue)
	}
}

func TestManagerCapabilitiesPreserveExplicitDenials(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.RoutineName = "  Pulse  "
	m.RoutineDisabled = true
	m.Capabilities = &Capabilities{}
	m.Dependabot = true
	m.Automations = []Automation{{Name: "Updates", Prompt: "Check", Trigger: "daily", At: "09:00", Web: true, Output: "lola"}}
	mustChange(t, s, c, Change{Op: "saveManager", Manager: m})
	// Neither mutation of the caller's payload nor an older client's save
	// can clear explicit denials.
	m.Capabilities.Web = true
	old := *s.View().Manager(m.ID)
	if old.Capabilities.Web || old.RoutineName != "Pulse" {
		t.Fatal(old)
	}
	old.Capabilities, old.RoutineDisabled, old.RoutineName = nil, false, ""
	old.Memory = "edited"
	if err := s.Update(func(x *Image) error {
		return x.Apply(Change{Op: "saveManager", Manager: old, Request: "missing-access"}, c)
	}); err == nil || !strings.Contains(err.Error(), "capabilities required") {
		t.Fatal("new manager editor saved without explicit access settings", err)
	}
	mustChange(t, s, c, Change{Op: "manager", Manager: old})
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	cur := reopened.View().Manager(m.ID)
	if cur.Capabilities == nil || *cur.Capabilities != (Capabilities{}) || !cur.RoutineDisabled || cur.RoutineName != "Pulse" || !cur.Dependabot || !cur.Automations[0].Web || Due(cur, c.Now.Add(time.Hour)) {
		t.Fatal(cur)
	}
	raw, _ := json.Marshal(cur)
	if !strings.Contains(string(raw), `"capabilities":{"web":false,"dependabot":false}`) {
		t.Fatal(string(raw))
	}
	allow := *cur
	allow.RoutineDisabled = false
	allow.Capabilities = &Capabilities{Web: true}
	if err := reopened.Update(func(x *Image) error { return x.saveManager(allow, c, false) }); err == nil {
		t.Fatal("enabled direct creation without a budget")
	}
	allow.DailyRuns = 3
	mustChange(t, reopened, c, Change{Op: "manager", Manager: allow})
	if err := reopened.Update(func(x *Image) error { return x.Enqueue(Change{Op: "run", ManagerID: m.ID}, c) }); err == nil || !strings.Contains(err.Error(), "dependency alerts") {
		t.Fatal("expected Dependabot restriction", err)
	}
	if err := reopened.Update(func(x *Image) error {
		return x.Enqueue(Change{Op: "run", ManagerID: m.ID, Report: "Updates", Rev: cur.Rev}, c)
	}); !errors.Is(err, stale) {
		t.Fatal("stale run accepted", err)
	}
	mustChange(t, reopened, c, Change{Op: "run", ManagerID: m.ID, Report: "Updates"})
	if q := reopened.View().Queue[0]; !q.Web || q.Output != "review" {
		t.Fatal("manual report did not request just its granted inputs for review", q)
	}
}

func TestManagerGrantsAndLegacyRequestsAreNotGlobalInputs(t *testing.T) {
	for _, permissions := range []*Capabilities{nil, {Web: true, Dependabot: true}} {
		s, c := example(t)
		m := *s.View().Managers[0]
		m.Capabilities = permissions
		m.Automations = []Automation{{Name: "Manual", Trigger: "manual", Prompt: "Look up updates", Web: true, Dependabot: true, Output: "lola"}}
		m.Interval = 0
		mustChange(t, s, c, Change{Op: "manager", Manager: m})
		x := s.View()
		cur := x.Manager(m.ID)
		if Due(cur, c.Now.Add(24*time.Hour)) {
			t.Fatal("manual automation was due")
		}
		mustChange(t, s, c, Change{Op: "run", ManagerID: m.ID})
		q := s.View().Queue[0]
		if q.Web || q.UsesAlerts(cur) {
			t.Fatal(q)
		}
		q.Web = true
		if q.CheckReport(cur) == nil {
			t.Fatal("legacy or granted access was used without a request")
		}
		mustChange(t, s, c, Change{Op: "run", ManagerID: m.ID, Report: "Manual"})
		q = s.View().Queue[1]
		if !q.Web || !q.UsesAlerts(cur) || q.Output != "review" || s.View().Manager(m.ID).RunsUsed != 0 {
			t.Fatal(q)
		}
	}
}

func TestNamedPrimaryAndSecondaryEventTriggers(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Watch = false
	m.RoutineName = "Pulse"
	m.Output = "review"
	m.OnCI = true
	m.Interval = 0
	m.DailyRuns = 4
	m.Automations = []Automation{{Name: "Weekly", Prompt: "Overview", Trigger: "weekly", ReportDays: []int{1}, At: "12:00", AlsoOn: "attention"}}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	c.Now = c.Now.Add(16 * time.Minute)
	c.Sessions["s"] = Session{ID: "s", Project: "server", Attention: true, Status: "failed", CIFailure: "pr:1"}
	if err := s.Update(func(x *Image) error {
		cur := x.Manager(m.ID)
		n := len(x.Events)
		if !x.observeWatches(c) || !cur.AttentionPending || !cur.Automations[0].Pending || len(x.Events) != n {
			t.Fatal("event triggers should work without local copies", cur, x.Events)
		}
		if err := x.Schedule(cur, c); err != nil {
			return err
		}
		q := x.Queue[0]
		if q.Report != "" || x.Events[n].Run != "Pulse" {
			t.Fatal("primary key or run label", q, x.Events)
		}
		if err := x.BeginTurn(q); err != nil {
			return err
		}
		if err := x.FinishTurn(q, c, `{"summary":"Outage","proposals":[{"project":"server","title":"Verify delivery","brief":"Investigate","criteria":"Regression passes","evidence":"CI failed"}]}`, nil); err != nil {
			return err
		}
		if x.Events[n+1].ReportName != "" || len(x.Proposals) != 1 || x.Proposals[0].Source != "Pulse" {
			t.Fatal(x.Events, x.Proposals)
		}
		if err := x.Schedule(cur, c); err != nil {
			return err
		}
		q = x.Queue[0]
		if q.Report != "Weekly" || cur.Automations[0].Pending || cur.AttentionPending {
			t.Fatal(q, cur)
		}
		if err := x.BeginTurn(q); err != nil {
			return err
		}
		if err := x.FinishTurn(q, c, "done", nil); err != nil {
			return err
		}
		if Due(cur, c.Now.Add(time.Hour)) || !Due(cur, c.Now.Add(4*24*time.Hour+5*time.Hour)) {
			t.Fatal("lost weekly trigger")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDisabledPrimaryAndInvalidSecondaryTriggers(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Watch = false
	m.RoutineDisabled = true
	m.RoutineName = "Updates"
	m.OnAttention = true
	m.Automations = []Automation{{Name: "More", Prompt: "Summary", Trigger: "interval", Interval: 60, AlsoOn: "ci"}}
	m.DailyRuns = 3
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	if err := s.Update(func(x *Image) error { return x.Enqueue(Change{Op: "run", ManagerID: m.ID}, c) }); err == nil || !strings.Contains(err.Error(), "resume") {
		t.Fatal(err)
	}
	cur := *s.View().Manager(m.ID)
	cur.signal("attention")
	if cur.AttentionPending || Due(&cur, c.Now.Add(16*time.Minute)) || !Due(&cur, c.Now.Add(time.Hour)) {
		t.Fatal("paused primary affected secondary", cur)
	}
	for _, a := range []Automation{
		{Name: " updates ", Trigger: "manual"},
		{Trigger: "manual", AlsoOn: "attention"},
		{Trigger: "manual", At: "08:00"},
		{Trigger: "manual", Interval: 15},
		{Trigger: "manual", ReportTimes: []string{"08:00"}},
		{Trigger: "ci", AlsoOn: "attention"},
		{Trigger: "daily", At: "12:00", AlsoOn: "manual"},
	} {
		if a.Name == "" {
			a.Name = "More"
		}
		a.Prompt = "Summary"
		cur.Automations = []Automation{a}
		if err := cur.validateReports(c); err == nil {
			t.Fatalf("invalid automation accepted: %#v", a)
		}
	}
	cur.Automations = nil
	cur.RoutineName = strings.Repeat("x", 81)
	if err := cur.validateReports(c); err == nil {
		t.Fatal("long primary label accepted")
	}
}

func TestRecoverHoldsDeniedQueueButRetainsSibling(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Web = true
	m.Capabilities = &Capabilities{Web: true}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	mustChange(t, s, c, Change{Op: "run", ManagerID: m.ID})
	mustChange(t, s, c, Change{Op: "chat", ManagerID: m.ID, Text: "Hello"})
	if err := s.Update(func(x *Image) error {
		cur := x.Manager(m.ID)
		cur.Capabilities.Web = false
		if _, _, err := x.Prompt(x.Queue[0], c); err == nil {
			t.Fatal("prompt accepted after denial")
		}
		return x.Recover(c)
	}); err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if len(x.Queue) != 1 || x.Queue[0].Op != "chat" || !x.Manager(m.ID).Busy {
		t.Fatal(x.Queue)
	}
}
