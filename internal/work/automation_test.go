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
