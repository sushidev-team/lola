package work

import (
	"testing"
	"time"
)

func TestIndependentReports(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Interval = 0
	m.Watch = false
	m.DailyRuns = 2
	m.Automations = []Automation{{Name: "Morning", Trigger: "daily", At: "09:00", Prompt: "one", Dependabot: true}, {Name: "Failures", Trigger: "ci", Prompt: "two"}, {Name: "Third", Trigger: "daily", At: "10:00", Prompt: "three"}}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	c.Now = c.Now.Add(time.Hour)
	c.Sessions["s"] = Session{ID: "s", Project: "server", Status: "failed", CIFailure: "pr:1", Attention: true}
	if err := s.Update(func(x *Image) error { x.observeWatches(c); return nil }); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"one", "two"} {
		if err := s.Update(func(x *Image) error {
			cur := x.Manager(m.ID)
			if !Due(cur, c.Now) {
				t.Fatal("missing report", i)
			}
			if err := x.Schedule(cur, c); err != nil {
				return err
			}
			q := x.Queue[0]
			if q.Text != want || q.UsesAlerts(cur) != (i == 0) || Due(cur, c.Now) || cur.RunsUsed != i+1 {
				t.Fatal(q, cur)
			}
			if err := x.BeginTurn(q); err != nil {
				return err
			}
			if err := x.FinishTurn(q, c, "ok", nil); err != nil {
				return err
			}
			e := x.Events[len(x.Events)-2]
			if e.Run != m.Automations[i].Name || e.Outcome != "Completed" {
				t.Fatal(e)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if Due(s.View().Manager(m.ID), c.Now.Add(time.Hour)) {
		t.Fatal("shared limit ignored")
	}
}

func TestOverlappingLocalWatchesDoNotEnqueue(t *testing.T) {
	x := Image{Observed: map[string]string{}}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		x.Managers = append(x.Managers, &Manager{ID: name, All: true, Watch: true, Routine: "Manual only"})
	}
	c := Context{Now: time.Now(), Projects: map[string]Project{"p": {ID: "p"}}, Sessions: map[string]Session{"s": {ID: "s", Project: "p", Status: "question", Attention: true}}}
	x.observeWatches(c)
	x.observeWatches(c)
	if len(x.Events) != 5 || len(x.Queue) != 0 || x.WatchChanged(c) {
		t.Fatal("expected one local entry per subscriber")
	}
	for _, m := range x.Managers {
		if m.AttentionPending || Due(m, c.Now.Add(time.Hour)) {
			t.Fatal("watch scheduled a paid turn")
		}
	}
}

func TestCalendarTriggers(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Interval = 0
	m.ReportDays = []int{1, 4}
	m.ReportTimes = []string{"16:00", "09:00"}
	m.Automations = []Automation{
		{Name: "Month end", Prompt: "Summarize", Trigger: "monthly", MonthDay: 31, ReportTimes: []string{"07:00"}},
		{Name: "On Tuesdays", Prompt: "Research", Trigger: "weekly", ReportDays: []int{2}, ReportTimes: []string{"15:00", "08:00"}},
		{Name: "Every two hours", Prompt: "Triage", Trigger: "interval", Interval: 120},
	}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	m = *s.View().Manager(m.ID)
	at := func(v string) time.Time {
		t.Helper()
		d, err := time.Parse("2006-01-02 15:04", v)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	check := func(m Manager, v string, want bool) {
		t.Helper()
		if reportDue(&m, at(v)) != want {
			t.Errorf("%s at %s expected %v", m.Routine, v, want)
		}
	}
	check(m, "2026-01-01 09:00", true)
	m.LastRun = stamp(at("2026-01-01 09:10"))
	check(m, "2026-01-01 15:59", false)
	check(m, "2026-01-01 16:00", true)
	check(m, "2026-01-02 16:00", false)
	month := m.report(m.Automations[0])
	check(month, "2026-02-27 21:00", false)
	check(month, "2026-02-28 07:00", true)
	check(month, "2028-02-28 21:00", false)
	check(month, "2028-02-29 07:00", true)
	weekly := m.report(m.Automations[1])
	check(weekly, "2026-01-05 16:00", false)
	check(weekly, "2026-01-06 08:00", true)
	interval := m.report(m.Automations[2])
	check(interval, "2026-01-01 09:59", false)
	check(interval, "2026-01-01 10:00", true)
	for _, a := range []Automation{
		{Trigger: "weekly", ReportTimes: []string{"10:00"}},
		{Trigger: "weekly", ReportDays: []int{7}, At: "10:00"},
		{Trigger: "weekly", ReportDays: []int{0, 0}, At: "10:00"},
		{Trigger: "monthly", MonthDay: 32, At: "10:00"},
		{Trigger: "daily", ReportTimes: []string{"06:00", "06:00"}},
		{Trigger: "interval", Interval: 10},
		{Trigger: "ci", Interval: 30},
	} {
		a.Name, a.Prompt = "Check", "Test"
		m.Automations = []Automation{a}
		if err := m.validateReports(c); err == nil {
			t.Error("accepted invalid trigger", a)
		}
	}
}
