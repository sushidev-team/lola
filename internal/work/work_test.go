package work

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func example(t *testing.T) (*Store, Context) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state", "work.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := Context{Now: time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC), Projects: map[string]Project{"server": {ID: "server"}, "client": {ID: "client"}, "private": {ID: "private"}}, Sessions: map[string]Session{}}
	err = s.Update(func(x *Image) error {
		return x.Apply(Change{Request: "setup", Op: "manager", Manager: Manager{All: true, Exclude: []string{"private"}, Name: "Release", Watch: true, Interval: 15, Routine: "Status", Memory: "secret"}}, c)
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}
func mustChange(t *testing.T, s *Store, c Context, a Change) {
	t.Helper()
	a.Request = fmt.Sprint(s.View().Version)
	if a.TicketID != "" {
		a.Rev = s.View().Ticket(a.TicketID).Rev
	}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err != nil {
		t.Fatal(err)
	}
}

func TestScheduleRespectsPauseAndOnlyReportsNewAttention(t *testing.T) {
	s, c := example(t)
	if Due(s.View().Managers[0], c.Now.Add(time.Minute)) {
		t.Fatal("scheduled early")
	}
	c.Now = c.Now.Add(24 * time.Hour)
	if !Due(s.View().Managers[0], c.Now) {
		t.Fatal("missed run")
	}
	mustChange(t, s, c, Change{Op: "run", ManagerID: "manager-1"})
	if Due(s.View().Managers[0], c.Now.Add(time.Hour)) {
		t.Fatal("overlapping routine")
	}
	mustChange(t, s, c, Change{Op: "pause", ManagerID: "manager-1", Rev: 1})
	if Due(s.View().Managers[0], c.Now.Add(time.Hour)) || len(s.View().Queue) != 0 {
		t.Fatal("paused manager remained active")
	}
	mustChange(t, s, c, Change{Op: "resume", ManagerID: "manager-1", Rev: 2})
	c.Sessions["s"] = Session{ID: "s", Project: "server", Live: true, Attention: true, Status: "failing"}
	c.Sessions["hidden"] = Session{ID: "hidden", Project: "private", Attention: true, Status: "private status"}
	if !s.View().WatchChanged(c) {
		t.Fatal("missed attention")
	}
	count := len(s.View().Events)
	if err := s.Update(func(x *Image) error { return x.Observe(c) }); err != nil {
		t.Fatal(err)
	}
	if len(s.View().Events) != count+1 || s.View().WatchChanged(c) {
		t.Fatal("watch repeated")
	}
	_, p, err := s.View().Prompt(Turn{Rev: 3, Manager: "manager-1"}, c)
	if err != nil || strings.Contains(p, "private status") || !strings.Contains(p, "failing") {
		t.Fatal(p, err)
	}
	b, _ := json.Marshal(s.View().Public())
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), "private status") {
		t.Fatal("phone leaked context")
	}
}

func TestGraphEditsAndStaleDecision(t *testing.T) {
	s, c := example(t)
	root := Ticket{Title: "Goal", Manager: "manager-1", Projects: []string{"server", "client"}}
	mustChange(t, s, c, Change{Op: "ticket", Ticket: root})
	child := Ticket{Title: "A", Manager: "manager-1", Projects: []string{"server"}, Parent: "LOL-1", Brief: "b", Criteria: "c"}
	mustChange(t, s, c, Change{Op: "ticket", Ticket: child})
	rev := s.View().Ticket("LOL-1").Rev
	child.After = []string{"LOL-2"}
	child.Title = "B"
	mustChange(t, s, c, Change{Op: "ticket", Ticket: child})
	change := *s.View().Ticket("LOL-2")
	change.After = []string{"LOL-3"}
	for _, a := range []Change{{Op: "ticket", Ticket: change}, {Op: "start", Rev: rev, TicketID: "LOL-1"}} {
		a.Request = "bad"
		if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil {
			t.Fatal("invalid edit accepted", a)
		}
	}
	if len(s.View().Ticket("LOL-2").After) > 0 {
		t.Fatal("invalid graph leaked")
	}
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	if s.View().Eligibility(s.View().Ticket("LOL-3"), c) == "" {
		t.Fatal("dependency ignored")
	}
	m := *s.View().Managers[0]
	m.Exclude = []string{"server"}
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	for _, ticket := range s.View().Tickets {
		if ticket.State != "draft" {
			t.Fatal("stale authorization", ticket)
		}
	}
}

func TestRecoverUnsettledEffects(t *testing.T) {
	s, c := example(t)
	mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{Title: "A", Manager: "manager-1", Projects: []string{"server"}, Brief: "b", Criteria: "c"}})
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	mustChange(t, s, c, Change{Op: "chat", ManagerID: "manager-1", Text: "Question"})
	if err := s.Update(func(x *Image) error {
		if err := x.BeginTurn(x.Queue[0]); err != nil {
			return err
		}
		return x.BeginLaunch("LOL-1", x.Tickets[0].Rev, Attempt{Project: "server", Ticket: "LOL-1", Session: "s", Branch: "b"}, c)
	}); err != nil {
		t.Fatal(err)
	}
	next, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Update(func(x *Image) error { return x.Recover(c) }); err != nil {
		t.Fatal(err)
	}
	x := next.View()
	if x.Tickets[0].State != "blocked" || len(x.Queue) > 0 || x.Managers[0].Busy {
		t.Fatal("uncertain action retried")
	}
	if err = next.Update(func(x *Image) error { return x.Recover(c) }); !errors.Is(err, Unchanged) {
		t.Fatal(err)
	}
	if err = os.WriteFile(s.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Open(s.path); err == nil {
		t.Fatal("corrupt store accepted")
	}
}

func TestEvidenceExpiresOnNewHead(t *testing.T) {
	s, c := example(t)
	c.Sessions["s"] = Session{ID: "s", Project: "server", Head: "first", Live: true}
	mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{Title: "A", Manager: "manager-1", Projects: []string{"server"}}})
	mustChange(t, s, c, Change{Op: "link", TicketID: "LOL-1", Session: "s"})
	mustChange(t, s, c, Change{Op: "review", TicketID: "LOL-1", Text: "passed"})
	c.Sessions["s"] = Session{ID: "s", Project: "server", Head: "second", Live: true}
	if err := s.Update(func(x *Image) error {
		return x.Apply(Change{Op: "done", Request: "stale", Text: "old", TicketID: "LOL-1", Rev: x.Tickets[0].Rev}, c)
	}); err == nil {
		t.Fatal("accepted wrong candidate")
	}
	if err := s.Update(func(x *Image) error { return x.Observe(c) }); err != nil {
		t.Fatal(err)
	}
	if s.View().Tickets[0].State != "running" || s.View().Tickets[0].Evidence != "" {
		t.Fatal("stale evidence")
	}
}

func TestReviseDraftAndIgnoreFutureMessages(t *testing.T) {
	s, c := example(t)
	v := Ticket{Title: "Original", Manager: "manager-1", Projects: []string{"server"}, Link: "linear:id"}
	mustChange(t, s, c, Change{Op: "ticket", Ticket: v})
	ask := Change{Op: "plan", ManagerID: v.Manager, TicketID: "LOL-1", Text: "Add tests"}
	mustChange(t, s, c, ask)
	mustChange(t, s, c, Change{Op: "chat", ManagerID: v.Manager, Text: "future request"})
	q := s.View().Queue[0]
	if err := s.Update(func(x *Image) error { return x.BeginTurn(q) }); err != nil {
		t.Fatal(err)
	}
	_, body, err := s.View().Prompt(q, c)
	if err != nil || strings.Contains(body, "future request") {
		t.Fatalf("bad context %v %s", err, body)
	}
	out := `{"steps":[{"project":"server","title":"Revised","brief":"Add checks","criteria":"Green tests","after":[]}]}`
	if err = s.Update(func(x *Image) error { return x.FinishTurn(q, c, out, nil) }); err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if len(x.Tickets) != 1 || x.Tickets[0].Title != "Revised" || x.Tickets[0].Link != v.Link || len(x.Attempts) > 0 {
		t.Fatal("failed to revise in place")
	}
	if err = s.Update(func(x *Image) error {
		return x.Apply(Change{Op: "start", TicketID: "LOL-1", Rev: 2, Request: "run"}, c)
	}); err == nil || !strings.Contains(err.Error(), "Linear") {
		t.Fatalf("duplicate issue: %v", err)
	}
	c.Sessions["existing"] = Session{ID: "existing", Project: "server", Issue: "id", Live: true}
	mustChange(t, s, c, Change{Op: "link", TicketID: "LOL-1", Session: "existing"})
}

func TestDuplicatePlanResetsGrantsAndRemapsPrerequisites(t *testing.T) {
	s, c := example(t)
	v := Ticket{Title: "Workflow", Manager: "manager-1", Projects: []string{"server"}, Brief: "Fix", Criteria: "Tests"}
	add := func() { mustChange(t, s, c, Change{Op: "ticket", Ticket: v}) }
	add()
	v.Parent = "LOL-1"
	add()
	v.After = []string{"LOL-2"}
	add()
	p := c.Projects["server"]
	p.Commit = "pinned"
	c.Projects["server"] = p
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	mustChange(t, s, c, Change{Op: "duplicate", TicketID: "LOL-1"})
	x := s.View()
	if len(x.Tickets) != 6 || x.Ticket("LOL-6").Parent != "LOL-4" || x.Ticket("LOL-6").After[0] != "LOL-5" || x.Ticket("LOL-5").State != "draft" || len(x.Grants) != 2 {
		t.Fatal("duplicate inherited execution or dependencies")
	}
	if err := s.Update(func(x *Image) error {
		return x.BeginLaunch("LOL-2", x.Ticket("LOL-2").Rev, Attempt{Project: "server", Ticket: "LOL-2", Session: "work", Branch: "b", Base: "moved"}, c)
	}); !errors.Is(err, stale) {
		t.Fatalf("base changed: %v", err)
	}
}

func TestScheduledTurnSkipsUnchangedScope(t *testing.T) {
	s, c := example(t)
	tick := func(want int) {
		t.Helper()
		c.Now = c.Now.Add(24 * time.Hour)
		if err := s.Update(func(x *Image) error { return x.Schedule(x.Managers[0], c) }); err != nil {
			t.Fatal(err)
		}
		if len(s.View().Queue) != want {
			t.Fatalf("queued %d turns, expected %d", len(s.View().Queue), want)
		}
		if want > 0 {
			q := s.View().Queue[0]
			if err := s.Update(func(x *Image) error {
				if err := x.BeginTurn(q); err != nil {
					return err
				}
				return x.FinishTurn(q, c, "Status report", nil)
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	tick(1)
	tick(0)
	c.Sessions["hidden"] = Session{ID: "hidden", Project: "private", Status: "error"}
	tick(0)
	c.Sessions["new"] = Session{ID: "new", Project: "server", Status: "waiting"}
	tick(1)
	tick(0)
}

func TestPendingLaunchDoesNotHideStalePrerequisite(t *testing.T) {
	s, c := example(t)
	v := Ticket{Manager: "manager-1", Projects: []string{"server"}, Title: "Plan", Brief: "Work", Criteria: "Checked"}
	add := func(after ...string) { v.After = after; mustChange(t, s, c, Change{Op: "ticket", Ticket: v}) }
	add()
	v.Parent = "LOL-1"
	add()
	add("LOL-2")
	add("LOL-3")
	add()
	c.Sessions["a"] = Session{ID: "a", Project: "server", Live: true}
	mustChange(t, s, c, Change{Op: "link", TicketID: "LOL-2", Session: "a"})
	review := Change{Request: "empty-head", Op: "review", TicketID: "LOL-2", Text: "check", Rev: s.View().Ticket("LOL-2").Rev}
	if err := s.Update(func(x *Image) error { return x.Apply(review, c) }); err == nil {
		t.Fatal("review accepted without a revision")
	}
	c.Sessions["a"] = Session{ID: "a", Project: "server", Head: "accepted", Live: true}
	mustChange(t, s, c, review)
	mustChange(t, s, c, Change{Op: "done", TicketID: "LOL-2", Text: "accepted"})
	mustChange(t, s, c, Change{Op: "done", TicketID: "LOL-3", Text: "checked"})
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	launch := func(id string) error {
		return s.Update(func(x *Image) error {
			return x.BeginLaunch(id, x.Ticket(id).Rev, Attempt{Ticket: id, Project: "server", Session: id, Branch: "worker"}, c)
		})
	}
	if err := launch("LOL-5"); err != nil {
		t.Fatal(err)
	}
	delete(c.Sessions, "a")
	if err := launch("LOL-4"); err == nil {
		t.Fatal("missing prerequisite launched")
	}
	c.Sessions["a"] = Session{ID: "a", Project: "server", Head: "new", Live: true}
	if err := launch("LOL-4"); err == nil {
		t.Fatal("stale transitive prerequisite launched")
	}
	if err := s.Update(func(x *Image) error { return x.Observe(c) }); err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if x.Ticket("LOL-2").State != "running" || x.Ticket("LOL-5").State != "running" || x.Ticket("LOL-3").State == "done" {
		t.Fatal("pending attempt hid or lost a transition")
	}
}

func TestPlanWorkerCountIncludesLiveCancelledAndPendingAttempts(t *testing.T) {
	s, c := example(t)
	v := Ticket{Title: "Work", Manager: "manager-1", Projects: []string{"server"}, Brief: "Fix", Criteria: "Verify"}
	for range 4 {
		mustChange(t, s, c, Change{Op: "ticket", Ticket: v})
		v.Parent = "LOL-1"
	}
	mustChange(t, s, c, Change{Op: "start", TicketID: "LOL-1"})
	for _, id := range []string{"LOL-2", "LOL-3"} {
		if err := s.Update(func(x *Image) error {
			return x.BeginLaunch(id, x.Ticket(id).Rev, Attempt{Ticket: id, Session: id, Project: "server", Branch: "worker"}, c)
		}); err != nil {
			t.Fatal(err)
		}
		mustChange(t, s, c, Change{Op: "cancel", TicketID: id})
	}
	x := s.View()
	if x.Eligibility(x.Ticket("LOL-4"), c) == "" {
		t.Fatal("pending attempts did not count")
	}
	if err := s.Update(func(x *Image) error {
		for i, a := range x.Attempts {
			c.Sessions[a.Session] = Session{ID: a.Session, Project: "server", Live: true}
			x.FinishLaunch(i, true, "started", c.Now)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	x = s.View()
	if x.Eligibility(x.Ticket("LOL-4"), c) == "" {
		t.Fatal("live cancelled sessions did not count")
	}
	delete(c.Sessions, "LOL-2")
	if why := x.Eligibility(x.Ticket("LOL-4"), c); why != "" {
		t.Fatal(why)
	}
}

func TestLocalReportTimes(t *testing.T) {
	s, c := example(t)
	c.Now = time.Date(2026, 1, 2, 5, 55, 0, 0, time.FixedZone("local", 3600))
	m := *s.View().Managers[0]
	m.Interval = 0
	m.ReportTimes = []string{"16:00", "06:00"}
	m.WeekdaysOnly = true
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	saved := *s.View().Managers[0]
	cur := &saved
	if Due(cur, c.Now) || !Due(cur, c.Now.Add(5*time.Minute)) {
		t.Fatal("local morning")
	}
	cur.LastRun = stamp(c.Now.Add(6 * time.Minute))
	if Due(cur, c.Now.Add(time.Hour)) || !Due(cur, c.Now.Add(11*time.Hour)) {
		t.Fatal("afternoon catch-up")
	}
	if Due(cur, c.Now.Add(25*time.Hour)) || !Due(cur, c.Now.Add(73*time.Hour)) {
		t.Fatal("weekend")
	}
	cur.OnAttention = true
	cur.DailyRuns = 1
	cur.AttentionPending = true
	if !Due(cur, c.Now.Add(25*time.Hour)) {
		t.Fatal("independent weekend alert")
	}
	cur.RunDay = c.Now.UTC().Format(time.DateOnly)
	cur.RunsUsed = 1
	if Due(cur, c.Now.Add(11*time.Hour)) {
		t.Fatal("budget")
	}
	for _, times := range [][]string{{"06:00", "06:00"}, {"25:00"}, {"6:00"}, nil} {
		m.ReportTimes = times
		m.Rev = cur.Rev
		if err := s.Update(func(x *Image) error { return x.Apply(Change{Op: "manager", Manager: m, Request: "invalid"}, c) }); err == nil {
			t.Fatalf("accepted %v", times)
		}
	}
}

func TestCIOnlyReport(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Interval = 0
	m.OnCI = true
	m.DailyRuns = 3
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	c.Now = c.Now.Add(time.Hour)
	for i, step := range []struct {
		status, failure string
		pending         bool
	}{
		{"question", "", false}, {"ci_failed", "1:abc", true}, {"working · ci_failed", "1:abc", false}, {"ci_failed", "1:def", true}, {"green", "", false}, {"ci_failed", "1:def", true},
	} {
		c.Sessions["s"] = Session{ID: "s", Project: "server", Status: step.status, Attention: step.status != "green", CIFailure: step.failure}
		if err := s.Update(func(x *Image) error {
			x.observeWatches(c)
			cur := x.Managers[0]
			if Due(cur, c.Now) != step.pending {
				t.Fatalf("step %d", i)
			}
			cur.AttentionPending = false
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
