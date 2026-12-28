package work

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTurnRejectsStaleManagerAndTicket(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Routine = "Another routine"
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{Title: "Draft", Manager: m.ID, Projects: []string{"server"}}})
	draft := *s.View().Tickets[0]
	draft.Title = "Changed"
	mustChange(t, s, c, Change{Op: "ticket", Ticket: draft})
	snapshot := s.View()
	for _, op := range []string{"chat", "plan", "run"} {
		a := Change{Request: "stale", Op: op, ManagerID: m.ID, Rev: m.Rev, Text: "Check"}
		if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); !errors.Is(err, stale) {
			t.Fatalf("%s with stale manager: %v", op, err)
		}
		a.Rev, a.TicketID, a.TicketRev = snapshot.Manager(m.ID).Rev, draft.ID, draft.Rev
		if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); !errors.Is(err, stale) {
			t.Fatalf("%s with stale ticket: %v", op, err)
		}
	}
	if s.View() != snapshot {
		t.Fatal("stale send modified manager state")
	}
	// A CLI request omitting both revisions still pins them at enqueue.
	a := Change{Request: "current", Op: "chat", ManagerID: m.ID, TicketID: draft.ID, Text: "Check"}
	if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err != nil {
		t.Fatal(err)
	}
	q := s.View().Queue[0]
	if q.Rev != snapshot.Manager(m.ID).Rev || q.TicketRev != snapshot.Ticket(draft.ID).Rev {
		t.Fatal("turn does not pin the current revisions")
	}
}

func TestFocusedTurnRechecksOwnershipAndScope(t *testing.T) {
	for _, mutation := range []string{"reassign", "edit", "remove project"} {
		t.Run(mutation, func(t *testing.T) {
			s, c := example(t)
			mustChange(t, s, c, Change{Op: "manager", Manager: Manager{Name: "Second", All: true}})
			mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{Manager: "manager-1", Title: "Draft", Projects: []string{"server"}}})
			draft := *s.View().Tickets[0]
			mustChange(t, s, c, Change{Op: "chat", ManagerID: draft.Manager, TicketID: draft.ID, TicketRev: draft.Rev, Text: "Private request"})
			mustChange(t, s, c, Change{Op: "chat", ManagerID: draft.Manager, Text: "Next request"})
			q := s.View().Queue[0]
			if err := s.Update(func(x *Image) error { return x.BeginTurn(q) }); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.View().Prompt(q, c); err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "reassign":
				draft.Manager = "manager-2"
				mustChange(t, s, c, Change{Op: "ticket", Ticket: draft})
			case "edit":
				draft.Title = "New brief"
				mustChange(t, s, c, Change{Op: "ticket", Ticket: draft})
			case "remove project":
				delete(c.Projects, "server")
			}
			if _, _, err := s.View().Prompt(q, c); !errors.Is(err, stale) {
				t.Fatalf("queued request remained eligible: %v", err)
			}
			if err := s.Update(func(x *Image) error { return x.FinishTurn(q, c, "Obsolete answer", nil) }); err != nil {
				t.Fatal(err)
			}
			x := s.View()
			last := x.Events[len(x.Events)-1]
			if last.Kind != "error" || last.Ticket != "" || len(x.Queue) != 1 || !x.Manager(q.Manager).Busy {
				t.Fatalf("unexpected result %+v, queue %+v", last, x.Queue)
			}
			if _, body, err := x.Prompt(x.Queue[0], c); err != nil || strings.Contains(body, "Obsolete answer") ||
				(mutation != "edit" && strings.Contains(body, "Private request")) {
				t.Fatalf("unexpected manager context %q, %v", body, err)
			}
		})
	}
}

func TestRoutineSkipsUnsupportedDefaultWithoutRepeatingErrors(t *testing.T) {
	s, c := example(t)
	c.DefaultAgent = "opencode"
	before := len(s.View().Events)
	for range 2 {
		c.Now = c.Now.Add(time.Hour)
		if err := s.Update(func(x *Image) error { return x.Schedule(x.Managers[0], c) }); err != nil {
			t.Fatal(err)
		}
		x := s.View()
		if Due(x.Managers[0], c.Now) || len(x.Queue) > 0 || len(x.Events) != before+1 || x.Events[before].Kind != "error" {
			t.Fatal("unsupported schedule did not advance quietly")
		}
	}
	c.Now = c.Now.Add(time.Hour)
	c.DefaultAgent = "codex"
	if err := s.Update(func(x *Image) error { return x.Schedule(x.Managers[0], c) }); err != nil || len(s.View().Queue) != 1 {
		t.Fatalf("schedule did not recover: %v", err)
	}
}

func TestManagerContextScope(t *testing.T) {
	s, c := example(t)
	c.ContextCommits = map[string]string{"server": "pinned", "client": "client-rev", "private": "excluded"}
	x := s.View()
	a := Change{ManagerID: "manager-1", Op: "plan", Text: "plan", ContextProject: "private"}
	if x.Enqueue(a, c) == nil {
		t.Fatal("excluded repository")
	}
	a.ContextProject = "server"
	a.CompareProject = "client"
	if err := s.Update(func(y *Image) error { return y.Enqueue(a, c) }); err != nil {
		t.Fatal(err)
	}
	x = s.View()
	q := x.Queue[0]
	c.Evidence = map[string]map[string]string{"server": {"README.md": "sample excerpt"}}
	if _, input, err := x.Prompt(q, c); err != nil || !strings.Contains(input, "sample excerpt") || !strings.Contains(input, "pinned") || !strings.Contains(input, "client-rev") {
		t.Fatal(input, err)
	}
	delete(c.Projects, "client")
	if _, _, err := x.Prompt(q, c); err == nil {
		t.Fatal("stale repository")
	}
}

func TestManagerHandoff(t *testing.T) {
	s, c := example(t)
	mustChange(t, s, c, Change{Op: "manager", Manager: Manager{Name: "Triage", Projects: []string{"client"}, Avatar: 3}})
	from, to := s.View().Managers[0], s.View().Managers[1]
	a := Change{Op: "handoff", Request: "cross", ManagerID: from.ID, Rev: from.Rev, Recipient: to.ID, RecipientRev: to.Rev + 1, Text: "Check regression", ContextProject: "server", Files: "private", TicketID: "LOL-42"}
	apply := func(x *Image) error { return x.Apply(a, c) }
	if err := s.Update(apply); !errors.Is(err, stale) {
		t.Fatal(err)
	}
	a.RecipientRev = to.Rev
	if err := s.Update(apply); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(apply); !errors.Is(err, Unchanged) {
		t.Fatal(err)
	}
	x := s.View()
	if len(x.Queue) != 1 || x.Queue[0].Manager != to.ID || x.Queue[0].Ticket != "" || x.Queue[0].Sources != [2]Source{} || x.Queue[0].Text != a.Text {
		t.Fatal(x.Queue)
	}
	if x.Events[len(x.Events)-1].Peer != to.ID || x.Events[len(x.Events)-2].Peer != from.ID || x.Public().Managers[1].Avatar != 3 {
		t.Fatal("missing links or avatar")
	}
}

func TestWorkspaceManagerProtected(t *testing.T) {
	s, c := example(t)
	mustChange(t, s, c, Change{Op: "manager", Manager: Manager{ID: "lola", Name: "Lola", Projects: []string{"server"}}})
	m := s.View().Manager("lola")
	if m == nil || m.All || m.Watch || m.Interval != 0 {
		t.Fatal(m)
	}
	if err := s.Update(func(x *Image) error {
		return x.Apply(Change{Op: "removeManager", Request: "remove", ManagerID: m.ID, Rev: m.Rev}, c)
	}); err == nil {
		t.Fatal("removed workspace manager")
	}
	mustChange(t, s, c, Change{Op: "pause", ManagerID: m.ID, Rev: m.Rev})
	if !s.View().Manager("lola").Paused {
		t.Fatal("cannot pause")
	}
}

func TestDependabotOnlyInScopedReports(t *testing.T) {
	s, c := example(t)
	m := *s.View().Managers[0]
	m.Dependabot = true
	mustChange(t, s, c, Change{Op: "manager", Manager: m})
	x := s.View()
	c.Dependabot = map[string]string{"server": "INCLUDED", "private": "EXCLUDED"}
	for _, op := range []string{"run", "chat"} {
		_, body, err := x.Prompt(Turn{Op: op, Manager: m.ID, Rev: x.Manager(m.ID).Rev}, c)
		if err != nil || strings.Contains(body, "EXCLUDED") || strings.Contains(body, "INCLUDED") != (op == "run") {
			t.Fatalf("%s %v %s", op, err, body)
		}
	}
}
