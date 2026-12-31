package work

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func ticketSelection(t *testing.T) (*Store, Context, Change) {
	t.Helper()
	s, c := example(t)
	c.Projects["suite"] = Project{ID: "suite", IsStack: true}
	c.Projects["server"] = Project{ID: "server", Stack: "suite", Base: "main", Commit: "server-sha", Fingerprint: "server-settings", Agent: "codex"}
	c.Projects["client"] = Project{ID: "client", Base: "stable", Commit: "client-sha", Fingerprint: "client-settings", Agent: "claude"}
	mustChange(t, s, c, Change{Op: "manager", Manager: Manager{Name: "Backend", Projects: []string{"suite"}}})
	m := s.View().Managers[0]
	a := Change{Request: "selected", Op: "startTickets", ManagerID: m.ID, Rev: m.Rev}
	for i, project := range []string{"server", "client", "server", "client", "server"} {
		mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{
			Manager: m.ID, Title: fmt.Sprintf("Update %d", i), Projects: []string{project},
			Brief: "Check dependencies", Criteria: "Build passes", Agent: "codex",
		}})
		if i < 4 {
			v := s.View().Tickets[i]
			a.Tickets = append(a.Tickets, TicketRef{ID: v.ID, Rev: v.Rev})
		}
	}
	c.Now = c.Now.Add(time.Minute)
	return s, c, a
}

func TestStartTicketsAtomicSelection(t *testing.T) {
	s, c, batch := ticketSelection(t)
	before := s.View()
	// Most invalid members are last so the transaction must undo the previous
	// approvals, events and request receipt as well as the ticket state.
	for _, test := range []struct {
		name string
		edit func(*Image, *Change, *Ticket)
	}{
		{"empty", func(_ *Image, a *Change, _ *Ticket) { a.Tickets = nil }},
		{"five", func(x *Image, a *Change, _ *Ticket) {
			last := x.Tickets[4]
			a.Tickets = append(a.Tickets, TicketRef{ID: last.ID, Rev: last.Rev})
		}},
		{"missing manager", func(_ *Image, a *Change, _ *Ticket) { a.ManagerID = "missing" }},
		{"manager edited", func(_ *Image, a *Change, _ *Ticket) { a.Rev++ }},
		{"paused", func(x *Image, _ *Change, _ *Ticket) { x.Managers[0].Paused = true }},
		{"repeated", func(_ *Image, a *Change, _ *Ticket) { a.Tickets[3] = a.Tickets[0] }},
		{"stale", func(_ *Image, a *Change, _ *Ticket) { a.Tickets[3].Rev++ }},
		{"missing ticket", func(_ *Image, a *Change, _ *Ticket) { a.Tickets[3].ID = "LOL-99" }},
		{"other manager", func(x *Image, _ *Change, v *Ticket) { v.Manager = x.Managers[1].ID }},
		{"subtask", func(_ *Image, _ *Change, v *Ticket) { v.Parent = "LOL-5" }},
		{"plan", func(x *Image, _ *Change, v *Ticket) { x.Tickets[4].Parent = v.ID }},
		{"linked", func(_ *Image, _ *Change, v *Ticket) { v.Link = "linear:example" }},
		{"previous session", func(_ *Image, _ *Change, v *Ticket) { v.Sessions = []string{"previous"} }},
		{"already queued", func(_ *Image, _ *Change, v *Ticket) { v.State = "ready" }},
		{"missing criteria", func(_ *Image, _ *Change, v *Ticket) { v.Criteria = "" }},
		{"scope", func(_ *Image, _ *Change, v *Ticket) { v.Projects = []string{"private"} }},
		{"stack", func(_ *Image, _ *Change, v *Ticket) { v.Projects = []string{"suite"} }},
		{"launch limit", func(_ *Image, _ *Change, v *Ticket) { v.Attempts = v.Limit }},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := batch
			a.Tickets = slices.Clone(batch.Tickets)
			err := s.Update(func(x *Image) error {
				test.edit(x, &a, x.Ticket(a.Tickets[3].ID))
				return x.Apply(a, c)
			})
			if err == nil || errors.Is(err, Unchanged) || s.View() != before || s.View().Replayed(a) {
				t.Fatal("invalid selection committed or consumed its request", err)
			}
		})
	}
	// A batch never grants retries or consumes a client-supplied ticket body.
	batch.RetryOnce = true
	batch.Ticket = Ticket{Agent: "opencode", Delivery: "merge", Limit: 16}
	if err := s.Update(func(x *Image) error { return x.Apply(batch, c) }); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	x := reopened.View()
	if x.Version != before.Version+1 || len(x.Events) != len(before.Events)+4 || len(x.Grants) != 4 ||
		len(x.Attempts) != 0 || !reflect.DeepEqual(before.Tickets[4], x.Tickets[4]) {
		t.Fatal("expected one persisted approval for exactly four selected drafts")
	}
	for _, ref := range batch.Tickets {
		v := x.Ticket(ref.ID)
		if v.State != "ready" || v.Rev != ref.Rev+1 || v.RetryOnce || v.Delivery != "" || v.Agent != "codex" ||
			v.Limit != before.Ticket(ref.ID).Limit || x.Grants[v.ID] != c.Projects[v.Projects[0]] {
			t.Fatalf("unexpected execution grant for %+v", v)
		}
	}
	if err := reopened.Update(func(x *Image) error { return x.Apply(batch, c) }); !errors.Is(err, Unchanged) || reopened.View() != x {
		t.Fatal("replaying the approved selection after restart changed the store", err)
	}
	batch.Tickets[0] = TicketRef{ID: x.Tickets[4].ID, Rev: x.Tickets[4].Rev}
	if err := reopened.Update(func(x *Image) error { return x.Apply(batch, c) }); err == nil || !strings.Contains(err.Error(), "request ID") || reopened.View() != x {
		t.Fatal("an existing authorization covered a different selection", err)
	}
}

func TestSetPropertyWorkerScope(t *testing.T) {
	s, c, _ := ticketSelection(t)
	before := s.View()
	v, recipient := before.Tickets[0], before.Managers[1]
	change := Change{Request: "edit", Op: "setProperty", TicketID: v.ID, Rev: v.Rev, RecipientRev: recipient.Rev}
	for _, test := range []struct {
		name, property, value string
		edit                  func(*Image, *Ticket)
	}{
		{"missing recipient", "assignee", "gone", nil},
		{"stale recipient", "assignee", recipient.ID, func(x *Image, _ *Ticket) { x.Managers[1].Rev++ }},
		{"paused recipient", "assignee", recipient.ID, func(x *Image, _ *Ticket) { x.Managers[1].Paused = true }},
		{"partial scope", "assignee", recipient.ID, func(_ *Image, v *Ticket) { v.Projects = append(v.Projects, "client") }},
		{"excluded stack", "assignee", recipient.ID, func(x *Image, _ *Ticket) { x.Managers[1].Exclude = []string{"suite"} }},
		{"stack", "project", "suite", nil},
		{"excluded repository", "project", "private", nil},
		{"missing repository", "project", "missing", nil},
		{"linked", "project", "client", func(_ *Image, v *Ticket) { v.Link = "linear:example" }},
		{"unknown agent", "agent", "other", nil},
		{"previous session", "agent", "claude", func(_ *Image, v *Ticket) { v.Sessions = []string{"worker"} }},
		{"queued", "project", "client", func(_ *Image, v *Ticket) { v.State = "ready" }},
		{"running", "assignee", recipient.ID, func(_ *Image, v *Ticket) { v.State = "running" }},
		{"review", "agent", "claude", func(_ *Image, v *Ticket) { v.State = "review" }},
		{"plan", "agent", "claude", func(x *Image, v *Ticket) { x.Tickets[2].Parent = v.ID }},
		{"subtask", "project", "client", func(_ *Image, v *Ticket) { v.Parent = "LOL-3" }},
		{"running plan", "agent", "claude", func(x *Image, v *Ticket) {
			v.Parent = "LOL-3"
			x.Ticket(v.Parent).State = "running"
		}},
		{"goal-owned metadata", "priority", "", func(_ *Image, v *Ticket) { v.Link = "goal:accepted" }},
		{"status requires a decision", "status", "done", nil},
		{"delivery requires a grant", "delivery", "merge", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := change
			a.Property, a.Text = test.property, test.value
			err := s.Update(func(x *Image) error {
				if test.edit != nil {
					test.edit(x, x.Ticket(a.TicketID))
				}
				return x.Apply(a, c)
			})
			if err == nil || errors.Is(err, Unchanged) || s.View() != before {
				t.Fatal("invalid property change committed", err)
			}
		})
	}
	// The recipient's stack includes server. It must not be possible to
	// change the project to client once the new assignee owns the ticket.
	change.Property, change.Text = "assignee", recipient.ID
	if err := s.Update(func(x *Image) error { return x.Apply(change, c) }); err != nil {
		t.Fatal(err)
	}
	if s.View().Ticket(v.ID).Manager != recipient.ID {
		t.Fatal("failed to reassign to manager with access through a stack")
	}
	change.Request, change.Rev, change.Property, change.Text = "project", v.Rev+1, "project", "client"
	if err := s.Update(func(x *Image) error { return x.Apply(change, c) }); err == nil {
		t.Fatal("used the original manager's project scope after reassignment")
	}
	for _, agent := range []string{"opencode", "claude", ""} {
		mustChange(t, s, c, Change{Op: "setProperty", Property: "agent", TicketID: v.ID, Text: agent})
		if s.View().Ticket(v.ID).Agent != agent || len(s.View().Grants) != 0 {
			t.Fatal("worker preference did not remain a draft setting", agent)
		}
	}
}

func TestSetPropertyPreservesReviewAndRejectsStaleEdits(t *testing.T) {
	s, c, _ := ticketSelection(t)
	c.Sessions["worker"] = Session{ID: "worker", Live: true, Project: "server", Head: "reviewed"}
	mustChange(t, s, c, Change{Op: "link", TicketID: "LOL-1", Session: "worker"})
	mustChange(t, s, c, Change{Op: "review", TicketID: "LOL-1", Text: "Verified release"})
	before := s.View()
	want := *before.Tickets[0]
	c.Now = c.Now.Add(time.Minute)
	a := Change{Op: "setProperty", Request: "metadata", TicketID: want.ID, Rev: want.Rev, Property: "priority",
		Ticket: Ticket{Priority: 2, State: "done", Delivery: "merge", RetryOnce: true, Limit: 16, Evidence: "other",
			Sessions: []string{"other"}, Manager: "manager-2", Agent: "opencode", Projects: []string{"client"}, Labels: []string{"other"}}}
	apply := func(a Change) error { return s.Update(func(x *Image) error { return x.Apply(a, c) }) }
	if err := apply(a); err != nil {
		t.Fatal(err)
	}
	want.Priority, want.Updated, want.Rev = 2, stamp(c.Now), want.Rev+1
	after := s.View()
	if !reflect.DeepEqual(want, *after.Tickets[0]) || after.Accepted[want.ID] != "reviewed" || len(after.Grants) != 0 {
		t.Fatalf("priority overwrote protected ticket fields: %+v", after.Tickets[0])
	}
	if err := apply(a); !errors.Is(err, Unchanged) || s.View() != after {
		t.Fatal("retry changed priority a second time", err)
	}
	a.Property = "labels"
	if err := apply(a); err == nil || !strings.Contains(err.Error(), "request ID") || s.View() != after {
		t.Fatal("reused a request for a different property", err)
	}
	a.Request = "labels"
	if err := apply(a); !errors.Is(err, stale) || s.View() != after {
		t.Fatal("accepted a stale label edit", err)
	}
	a.Rev, a.Ticket.Labels = want.Rev, []string{"Release", "QA", "Release"}
	if err := apply(a); err != nil {
		t.Fatal(err)
	}
	want.Labels, want.Rev = []string{"Release", "QA"}, want.Rev+1
	if !reflect.DeepEqual(want, *s.View().Tickets[0]) || !s.View().currentEvidence(&want, c) {
		t.Fatal("labels changed the reviewed candidate or evidence")
	}
}

func TestSetPropertyMetadataBounds(t *testing.T) {
	s, c, _ := ticketSelection(t)
	before := s.View()
	tooMany := []string{}
	for i := range 21 {
		tooMany = append(tooMany, fmt.Sprint(i))
	}
	for _, invalid := range []Ticket{
		{Priority: -1}, {Priority: 3}, {Labels: tooMany}, {Labels: []string{" padded"}},
		{Labels: []string{strings.Repeat("x", 81)}}, {Labels: []string{"bad\x00label"}},
	} {
		property := "priority"
		if invalid.Labels != nil {
			property = "labels"
		}
		a := Change{Request: "invalid", Op: "setProperty", Property: property, Ticket: invalid, TicketID: before.Tickets[0].ID, Rev: before.Tickets[0].Rev}
		if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil || errors.Is(err, Unchanged) || s.View() != before {
			t.Fatal("invalid ticket metadata persisted", invalid, err)
		}
	}
}

func TestSetContentIsTextOnly(t *testing.T) {
	s, c, _ := ticketSelection(t)
	before := s.View()
	old := before.Tickets[0]
	change := Change{Request: "document", Op: "setContent", TicketID: old.ID, Rev: old.Rev, Ticket: Ticket{
		Title: " Improve sign in ", Brief: "Follow **these** steps.\n\n1. Test\n2. Publish",
		Criteria: "- Works on mobile\n- Documented",
		ID:       "LOL-91", State: "running", Manager: "different", Projects: []string{"other"}, Priority: 2,
		Agent: "opencode", Limit: 16, RetryOnce: true, Link: "goal:other", Delivery: "merge", Sessions: []string{"unrelated"},
	}}
	for _, test := range []struct {
		name   string
		modify func(*Ticket, *Change)
	}{
		{"stale", func(v *Ticket, a *Change) { a.Rev++ }},
		{"wrong ticket", func(v *Ticket, a *Change) { a.TicketID = "missing" }},
		{"queued", func(v *Ticket, a *Change) { v.State = "ready" }},
		{"linked goal", func(v *Ticket, a *Change) { v.Link = "goal:running" }},
		{"blank", func(v *Ticket, a *Change) { a.Ticket.Title = "  " }},
		{"line break", func(v *Ticket, a *Change) { a.Ticket.Title = "first\nsecond" }},
		{"title limit", func(v *Ticket, a *Change) { a.Ticket.Title = strings.Repeat("x", 241) }},
		{"description limit", func(v *Ticket, a *Change) { a.Ticket.Brief = strings.Repeat("é", 8001) }},
		{"criteria limit", func(v *Ticket, a *Change) { a.Ticket.Criteria = strings.Repeat("x", 4001) }},
		{"control", func(v *Ticket, a *Change) { a.Ticket.Criteria = "deploy\x1b" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := change
			if err := s.Update(func(x *Image) error { test.modify(x.Tickets[0], &a); return x.Apply(a, c) }); err == nil || s.View() != before {
				t.Fatal("invalid edit committed")
			}
		})
	}
	if err := s.Update(func(x *Image) error {
		x.Tickets[0].Parent = x.Tickets[1].ID
		x.Tickets[1].State = "running"
		return x.Apply(change, c)
	}); err == nil || s.View() != before {
		t.Fatal("edited child of active plan")
	}
	if err := s.Update(func(x *Image) error { return x.Apply(change, c) }); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	after := reopened.View()
	expected := *old
	expected.Title, expected.Brief, expected.Criteria = "Improve sign in", change.Ticket.Brief, change.Ticket.Criteria
	expected.Updated = stamp(c.Now)
	expected.Rev++
	if !reflect.DeepEqual(&expected, after.Tickets[0]) || !reflect.DeepEqual(before.Events, after.Events) || len(after.Grants) != 0 {
		t.Fatalf("edit changed unrelated ticket data or added activity: %+v", after.Tickets[0])
	}
	if err := reopened.Update(func(x *Image) error { return x.Apply(change, c) }); !errors.Is(err, Unchanged) || reopened.View() != after {
		t.Fatal("request was not idempotent", err)
	}
}

func TestWorkerAccessCanBeWithdrawn(t *testing.T) {
	s, c, _ := ticketSelection(t)
	m := *s.View().Managers[0]
	m.All, m.Projects = true, nil
	m.DailyRuns, m.WorkerCap, m.Interval, m.Routine = 4, 1, 15, "Review alerts"
	m.Output, m.Dependabot, m.Capabilities = "merge", true, &Capabilities{Dependabot: true}
	m.Destination = WorkerDestination(c.Projects["client"])
	mustChange(t, s, c, Change{Op: "saveManager", Manager: m})
	m = *s.View().Managers[0]
	m.Capabilities = &Capabilities{}
	mustChange(t, s, c, Change{Op: "saveManager", Manager: m})
	held := s.View().Managers[0]
	if held.routineHold() == nil || held.validateDelivery(c, held.Output, held.Destination, true) == nil {
		t.Error("revoked permission still valid")
	}
	for _, field := range []string{"agent", "base", "scope", "capabilities", "stack parent", "excluded stack", "excluded member", "sibling only"} {
		t.Run(field, func(t *testing.T) {
			p := c.Projects["client"]
			v := m
			v.Capabilities = &Capabilities{Dependabot: true}
			switch field {
			case "agent":
				p.Agent = ""
			case "base":
				p.Base = ""
			case "scope":
				v.All, v.Projects = false, []string{"other"}
			case "capabilities":
				v.Capabilities = nil
			case "stack parent":
				p.IsStack = true
			case "excluded stack":
				p.Stack, v.Exclude = "suite", []string{"suite"}
			case "excluded member":
				p.Stack, v.Projects, v.All, v.Exclude = "suite", []string{"suite"}, false, []string{p.ID}
			case "sibling only":
				p.Stack, v.Projects, v.All = "suite", []string{"server"}, false
			}
			if v.validateDelivery(Context{Projects: map[string]Project{p.ID: p}}, v.Output, WorkerDestination(p), true) == nil {
				t.Error("allowed incomplete grant")
			}
		})
	}
}
