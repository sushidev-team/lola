package work

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Use the same manager and ticket operations as the desktop. Only the
// resolved project and the daemon's local base revision are supplied here.
func ticketRulePreview(t *testing.T, drafts int) (*Store, Context, Change) {
	t.Helper()
	s, c := example(t)
	p := Project{ID: "server", Fingerprint: "checked", Commit: strings.Repeat("a", 40), Base: "main", Agent: "codex"}
	c.Projects[p.ID] = p
	m := *s.View().Managers[0]
	m.Capabilities, m.DailyRuns, m.WorkerCap = &Capabilities{}, 2, 1
	m.TicketRules = []TicketRule{{
		ID: "docs", Mode: "merge", Enabled: true, Destination: WorkerDestination(p),
		Labels: []string{"maintenance", "docs"}, Files: []string{"docs/intro.md", "README.md"},
	}}
	save := Change{Request: "save-rules", Op: "saveManagerRules", Manager: m}
	for i := range drafts {
		mustChange(t, s, c, Change{Op: "ticket", Ticket: Ticket{
			Manager: m.ID, Title: fmt.Sprintf("Update %d", i), Projects: []string{p.ID},
			Brief: "Refresh the example", Criteria: "Examples compile", Labels: []string{"docs", "maintenance", "general"},
		}})
		v := s.View().Tickets[i]
		save.Tickets = append(save.Tickets, TicketRef{ID: v.ID, Rev: v.Rev})
	}
	return s, c, save
}

func TestTicketRuleValidation(t *testing.T) {
	s, c, save := ticketRulePreview(t, 0)
	before := s.View()
	for _, tt := range []struct {
		name string
		edit func(*Manager, *TicketRule)
	}{
		{"missing capabilities", func(m *Manager, _ *TicketRule) { m.Capabilities = nil }},
		{"no daily cap", func(m *Manager, _ *TicketRule) { m.DailyRuns = 0 }},
		{"no worker cap", func(m *Manager, _ *TicketRule) { m.WorkerCap = 0 }},
		{"outside manager scope", func(m *Manager, _ *TicketRule) { m.Exclude = []string{"server"} }},
		{"changed fingerprint", func(_ *Manager, r *TicketRule) { r.Destination.Token = "old" }},
		{"changed branch", func(_ *Manager, r *TicketRule) { r.Destination.Branch = "other" }},
		{"changed agent", func(_ *Manager, r *TicketRule) { r.Destination.Agent = "claude" }},
		{"invalid ID", func(_ *Manager, r *TicketRule) { r.ID = "bad id" }},
		{"too many rules", func(m *Manager, r *TicketRule) {
			for i := range 16 {
				other := *r
				other.ID, other.Enabled = fmt.Sprintf("disabled-%d", i), false
				m.TicketRules = append(m.TicketRules, other)
			}
		}},
		{"duplicate ID", func(m *Manager, r *TicketRule) {
			other := *r
			other.Enabled = false
			m.TicketRules = append(m.TicketRules, other)
		}},
		{"same filter", func(m *Manager, r *TicketRule) {
			other := *r
			other.ID = "other"
			other.Match = "all"
			other.Labels = []string{"docs", "maintenance"}
			m.TicketRules = append(m.TicketRules, other)
		}},
		{"unknown output", func(_ *Manager, r *TicketRule) { r.Mode = "linear"; r.Files = nil }},
		{"unknown match", func(_ *Manager, r *TicketRule) { r.Match = "contains" }},
		{"project publication", func(_ *Manager, r *TicketRule) { r.Match = "project"; r.Labels = nil }},
		{"no labels", func(_ *Manager, r *TicketRule) { r.Labels = nil }},
		{"too many labels", func(_ *Manager, r *TicketRule) {
			r.Labels = make([]string, 21)
			for i := range r.Labels {
				r.Labels[i] = fmt.Sprintf("label-%d", i)
			}
		}},
		{"duplicate labels", func(_ *Manager, r *TicketRule) { r.Labels = []string{"docs", "docs"} }},
		{"untrimmed label", func(_ *Manager, r *TicketRule) { r.Labels = []string{" docs"} }},
		{"multiline label", func(_ *Manager, r *TicketRule) { r.Labels = []string{"docs\nurgent"} }},
		{"PR with files", func(_ *Manager, r *TicketRule) { r.Mode = "pr" }},
		{"worker with files", func(_ *Manager, r *TicketRule) { r.Mode = "worker" }},
		{"merge without files", func(_ *Manager, r *TicketRule) { r.Files = nil }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := save
			a.Manager.TicketRules = slices.Clone(save.Manager.TicketRules)
			tt.edit(&a.Manager, &a.Manager.TicketRules[0])
			if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil || errors.Is(err, Unchanged) || s.View() != before || before.Replayed(a) {
				t.Fatal("invalid rule changed the manager or consumed the request", err)
			}
		})
	}
	// A stale repository must not prevent disabling its rule.
	save.Manager.TicketRules[0].Enabled = false
	save.Manager.TicketRules[0].Destination.Token = "old"
	mustChange(t, s, c, save)
}

func TestTicketRuleExactPaths(t *testing.T) {
	var paths []string
	for i := range 32 {
		paths = append(paths, fmt.Sprintf("pkg/%d/file.go", i))
	}
	if !ValidRuleFiles(paths) {
		t.Fatal("valid 32-file limit rejected")
	}
	for _, bad := range [][]string{nil, {""}, {"."}, {"../file"}, {"a/../file"}, {"./file"}, {"a//file"}, {"docs/"}, {"/absolute"}, {".github/workflows/check.yml"}, {"a/.env"}, {"a\\file"}, {"docs/*.md"}, {"a?b"}, {"a[0]"}, {"A", "A"}, append(paths, "extra")} {
		if ValidRuleFiles(bad) {
			t.Fatal("accepted invalid file scope", bad)
		}
	}
}

func TestTicketRuleMatchesAndCandidateGuards(t *testing.T) {
	s, c, save := ticketRulePreview(t, 1)
	for _, tt := range []struct {
		match  string
		labels []string
		want   bool
	}{
		{"", []string{"maintenance", "other", "docs"}, true},
		{"all", []string{"docs"}, false},
		{"all", []string{"Docs", "maintenance"}, false},
		{"any", []string{"maintenance"}, true},
		{"any", []string{"docs"}, true},
		{"any", []string{"documentation", "Docs", "docs-extra"}, false},
		{"any", nil, false},
		{"project", nil, true},
	} {
		r := save.Manager.TicketRules[0]
		r.Match = tt.match
		if r.Match == "project" {
			r.Mode, r.Labels, r.Files = "worker", nil, nil
		}
		v := *s.View().Tickets[0]
		v.Labels = tt.labels
		if r.matches(&v) != tt.want || r.validate(&save.Manager, c) != nil {
			t.Errorf("%q %v expected %v", tt.match, tt.labels, tt.want)
		}
	}
	mustChange(t, s, c, save)
	for _, tt := range []struct {
		name string
		edit func(*Image, *Manager, *Ticket)
	}{
		{"paused", func(_ *Image, m *Manager, _ *Ticket) { m.Paused = true }},
		{"disabled", func(_ *Image, m *Manager, _ *Ticket) { m.TicketRules[0].Enabled = false }},
		{"manual only", func(_ *Image, _ *Manager, v *Ticket) { v.ManualOnly = true }},
		{"wrong agent", func(_ *Image, _ *Manager, v *Ticket) { v.Agent = "claude" }},
		{"other project", func(_ *Image, _ *Manager, v *Ticket) { v.Projects = []string{"client"} }},
		{"multiple projects", func(_ *Image, _ *Manager, v *Ticket) { v.Projects = append(v.Projects, "client") }},
		{"existing worker", func(_ *Image, _ *Manager, v *Ticket) { v.Sessions = []string{"existing"} }},
		{"previous attempt", func(_ *Image, _ *Manager, v *Ticket) { v.Attempts = 1 }},
		{"external link", func(_ *Image, _ *Manager, v *Ticket) { v.Link = "linear:issue" }},
		{"missing brief", func(_ *Image, _ *Manager, v *Ticket) { v.Brief = " " }},
		{"missing criteria", func(_ *Image, _ *Manager, v *Ticket) { v.Criteria = "" }},
		{"child", func(_ *Image, _ *Manager, v *Ticket) { v.Parent = "LOL-2" }},
		{"plan", func(x *Image, _ *Manager, v *Ticket) { x.Tickets = append(x.Tickets, &Ticket{Parent: v.ID}) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := s.View()
			err := s.Update(func(x *Image) error {
				m, v := x.Managers[0], x.Tickets[0]
				tt.edit(x, m, v)
				if r, _ := x.RuleForTicket(v, c); r != nil {
					t.Fatal("unsafe candidate selected")
				}
				return x.QueueRuleTicket(save.Tickets[0], m.Rev, "docs", c)
			})
			if err == nil || s.View() != before {
				t.Fatal("unsafe candidate queued")
			}
		})
	}
}

func TestTicketRulePreviewConflictAndSaveIsolation(t *testing.T) {
	s, c, save := ticketRulePreview(t, 1)
	// Either rule on its own would act, but a conflict must hold the ticket.
	other := save.Manager.TicketRules[0]
	other.ID, other.Mode, other.Files, other.Labels = "maintenance", "worker", nil, []string{"maintenance"}
	conflict := save
	conflict.Manager.TicketRules = append(slices.Clone(save.Manager.TicketRules), other)
	conflict.Tickets = nil
	mustChange(t, s, c, conflict)
	x := s.View()
	if r, hold := x.RuleForTicket(x.Tickets[0], c); r != nil || !strings.Contains(hold, "Multiple") {
		t.Fatal("overlap must require a human decision", r, hold)
	}
	// Resolving an overlap grants authority over a previously held ticket.
	// Its revision must be present in the new preview.
	save.Manager.Rev = x.Managers[0].Rev
	for _, bad := range [][]TicketRef{nil, {{"LOL-1", save.Tickets[0].Rev + 1}}, {{"LOL-2", 1}}, {save.Tickets[0], save.Tickets[0]}} {
		a := save
		a.Tickets = bad
		if err := s.Update(func(v *Image) error { return v.Apply(a, c) }); err == nil || s.View() != x || x.Replayed(a) {
			t.Fatal("stale, missing, or repeated preview accepted", bad)
		}
	}
	if err := s.Update(func(x *Image) error { return x.Apply(save, c) }); err != nil {
		t.Fatal(err)
	}
	x = s.View()
	if r, hold := x.RuleForTicket(x.Tickets[0], c); r == nil || r.ID != "docs" || hold != "" {
		t.Fatal(r, hold)
	}
	// Mutating the editor's rule after a successful transaction cannot
	// change the grant held by the live store.
	save.Manager.TicketRules[0].ID = "other"
	save.Manager.TicketRules[0].Labels[0] = "unrelated"
	save.Manager.TicketRules[0].Files[0] = "other.go"
	r := x.Managers[0].TicketRules[0]
	if r.ID != "docs" || r.Labels[0] != "maintenance" || r.Files[0] != "docs/intro.md" {
		t.Fatal("manager kept writable request data", r)
	}
	for _, op := range []string{"manager", "saveManager"} {
		m := *x.Managers[0]
		m.TicketRules = nil
		a := Change{Request: "old", Op: op, Manager: m}
		if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil || s.View() != x {
			t.Fatal("old editor silently discarded an active rule")
		}
	}
}

func TestTicketRuleQueuePersistsOnceAndRespectsLimits(t *testing.T) {
	s, c, save := ticketRulePreview(t, 3)
	save.Manager.WorkerUSD = 10
	if err := s.Update(func(x *Image) error { return x.Apply(save, c) }); err != nil {
		t.Fatal(err)
	}
	before := s.View()
	rev, ref := before.Managers[0].Rev, save.Tickets[0]
	for _, name := range []string{"ticket changed", "manager changed", "different rule", "unresolved base", "different project", "withdrawn label", "transaction aborted"} {
		t.Run(name, func(t *testing.T) {
			err := s.Update(func(x *Image) error {
				input := c
				p := c.Projects["server"]
				switch name {
				case "ticket changed":
					x.Tickets[0].Rev++
				case "manager changed":
					x.Managers[0].Rev++
				case "different rule":
					x.Managers[0].TicketRules[0].ID = "new-id"
				case "unresolved base":
					p.Commit = ""
				case "different project":
					p.Fingerprint = "changed"
				case "withdrawn label":
					x.Tickets[0].Labels = []string{"docs"}
				}
				input.Projects = map[string]Project{"server": p}
				err := x.QueueRuleTicket(ref, rev, "docs", input)
				if name == "transaction aborted" {
					if err != nil || x.Managers[0].RunsUsed != 1 || len(x.Grants) != 1 || len(x.Deliveries) != 1 {
						t.Fatal("expected prepared approval", err)
					}
					return errors.New("abort after preparing approval")
				}
				return err
			})
			if err == nil || s.View() != before {
				t.Fatal("failed queue operation mutated persistent state")
			}
		})
	}
	queue := func(i int) error {
		return s.Update(func(x *Image) error { return x.QueueRuleTicket(save.Tickets[i], rev, "docs", c) })
	}
	if err := queue(0); err != nil {
		t.Fatal(err)
	}
	var err error
	s, err = Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	x := s.View()
	m, ticket := x.Managers[0], x.Tickets[0]
	g := x.Deliveries[ticket.ID]
	p := c.Projects["server"]
	receipt := x.Events[len(x.Events)-1]
	if m.RunsUsed != 1 || ticket.State != "ready" || ticket.Rev != ref.Rev+1 || ticket.Delivery != "merge" || x.Grants[ticket.ID] != p ||
		g.Rule != "docs" || g.Mode != "merge" || g.Rev != m.Rev || g.Project != p || !slices.Equal(g.Files, m.TicketRules[0].Files) ||
		len(x.Events) != len(before.Events)+1 || receipt.Ticket != ticket.ID || receipt.Outcome != "Queued" || len(x.Attempts) != 0 {
		t.Fatal("incomplete or duplicated approval after restart", ticket, g, receipt)
	}
	if err := s.Update(func(x *Image) error { return x.Apply(save, c) }); !errors.Is(err, Unchanged) || queue(0) == nil || s.View() != x {
		t.Fatal("replayed manager request or queue operation changed a prior decision", err)
	}
	if len(x.Public().Managers[0].TicketRules) != 0 {
		t.Fatal("private permissions exposed in phone snapshot")
	}
	if err := queue(1); err != nil {
		t.Fatal(err)
	}
	if err := queue(2); err == nil || s.View().Managers[0].RunsUsed != 2 {
		t.Fatal("exceeded daily cap", err)
	}
	x = s.View()
	if why := x.Eligibility(x.Ticket(ref.ID), c); why == "" {
		t.Fatal("missing cost data did not hold the launch")
	}
	c.WorkerSpend = map[string]float64{m.ID: 10}
	if why := x.Eligibility(x.Ticket(ref.ID), c); why == "" {
		t.Fatal("spent budget did not hold the launch")
	}
	c.WorkerSpend[m.ID] = 0
	a := Attempt{Ticket: ticket.ID, Session: "worker", Branch: "lola-work/lol-1-1", Agent: p.Agent, Base: p.Commit, Project: p.ID}
	for _, name := range []string{"agent", "base"} {
		bad := a
		if name == "agent" {
			bad.Agent = "claude"
		} else {
			bad.Base = "different"
		}
		if err := s.Update(func(x *Image) error { return x.BeginLaunch(ticket.ID, ticket.Rev, bad, c) }); err == nil {
			t.Fatal("launched with changed", name)
		}
	}
	if err := s.Update(func(x *Image) error { return x.BeginLaunch(ticket.ID, ticket.Rev, a, c) }); err != nil {
		t.Fatal(err)
	}
	x = s.View()
	if _, ok := x.DeliveryFor(a.Session, p); ok || !strings.Contains(x.Eligibility(x.Tickets[1], c), "capacity") {
		t.Fatal("pending worker could publish or was not counted toward the cap")
	}
	if err := s.Update(func(x *Image) error { x.FinishLaunch(0, true, "Worker started", c.Now); return nil }); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.View().DeliveryFor(a.Session, p); !ok || !got.SameGrant(g) {
		t.Fatal("lost the authorized scope on launch", got)
	}
	c.Now = c.Now.Add(24 * time.Hour)
	if err := queue(2); err != nil || s.View().Managers[0].RunsUsed != 1 {
		t.Fatal("daily cap did not reset", err)
	}
}

func TestTicketRuleDoesNotRearmAfterWithdrawal(t *testing.T) {
	for _, name := range []string{"cancel and reopen", "remove and restore label", "manager pause and resume", "manager edited", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			s, c, save := ticketRulePreview(t, 1)
			mustChange(t, s, c, save)
			m := s.View().Managers[0]
			id := save.Tickets[0].ID
			if err := s.Update(func(x *Image) error { return x.QueueRuleTicket(save.Tickets[0], m.Rev, "docs", c) }); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "cancel and reopen":
				mustChange(t, s, c, Change{Op: "cancel", TicketID: id})
				mustChange(t, s, c, Change{Op: "reopen", TicketID: id})
			case "remove and restore label":
				for _, labels := range [][]string{{"docs"}, {"docs", "maintenance"}} {
					mustChange(t, s, c, Change{Op: "setProperty", Property: "labels", TicketID: id, Ticket: Ticket{Labels: labels}})
				}
			case "manager pause and resume":
				mustChange(t, s, c, Change{Op: "pause", ManagerID: m.ID, Rev: m.Rev})
				mustChange(t, s, c, Change{Op: "resume", ManagerID: m.ID, Rev: m.Rev + 1})
			case "manager edited":
				edited := *m
				edited.Name = "Updated"
				mustChange(t, s, c, Change{Op: "saveManagerRules", Manager: edited})
			case "duplicate":
				mustChange(t, s, c, Change{Op: "duplicate", TicketID: id})
				id = "LOL-2"
			}
			// A full-ticket edit from a client predating manualOnly must
			// not opt the ticket back in, even after the store reopens.
			edit := *s.View().Ticket(id)
			edit.ManualOnly = false
			edit.Title = "Edited"
			mustChange(t, s, c, Change{Op: "ticket", Ticket: edit})
			reopened, err := Open(s.path)
			if err != nil {
				t.Fatal(err)
			}
			x := reopened.View()
			v := x.Ticket(id)
			r, _ := x.RuleForTicket(v, c)
			if r != nil || v.State != "draft" || !v.ManualOnly || v.Delivery != "" || x.Grants[id].ID != "" || x.Deliveries[id].Ticket != "" || x.Managers[0].RunsUsed != 1 {
				t.Fatal("ticket rearmed without express consent", v, r)
			}
			if err := reopened.Update(func(x *Image) error { return x.QueueRuleTicket(TicketRef{v.ID, v.Rev}, x.Managers[0].Rev, "docs", c) }); err == nil || reopened.View() != x {
				t.Fatal("manual ticket could be queued")
			}
			mustChange(t, reopened, c, Change{Op: "setProperty", Property: "automation", TicketID: id, Ticket: Ticket{ManualOnly: false}})
			x = reopened.View()
			if r, hold := x.RuleForTicket(x.Ticket(id), c); r == nil || hold != "" {
				t.Fatal("explicit reauthorization ignored", r, hold)
			}
		})
	}
}

func TestTicketRuleLabelChangeWithdrawsLivePermission(t *testing.T) {
	s, c, save := ticketRulePreview(t, 1)
	mustChange(t, s, c, save)
	ref := save.Tickets[0]
	p := c.Projects["server"]
	a := Attempt{Ticket: ref.ID, Project: p.ID, Agent: p.Agent, Base: p.Commit, Session: "worker", Branch: "lola-work/lol-1-1"}
	if err := s.Update(func(x *Image) error {
		if err := x.QueueRuleTicket(ref, x.Managers[0].Rev, "docs", c); err != nil {
			return err
		}
		if err := x.BeginLaunch(ref.ID, x.Ticket(ref.ID).Rev, a, c); err != nil {
			return err
		}
		x.FinishLaunch(0, true, "Worker started", c.Now)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for i, labels := range [][]string{{"maintenance", "docs", "extra"}, {"docs"}, {"maintenance", "docs"}} {
		mustChange(t, s, c, Change{Op: "setProperty", Property: "labels", TicketID: ref.ID, Ticket: Ticket{Labels: labels}})
		x := s.View()
		if _, ok := x.DeliveryFor(a.Session, p); ok != (i == 0) || x.Ticket(ref.ID).State != "running" || x.Managers[0].RunsUsed != 1 {
			t.Fatal("unexpected permission or worker state", labels, x.Ticket(ref.ID))
		}
	}
}

func TestTicketRuleRemovingLastRuleClearsOnlyItsHolds(t *testing.T) {
	s, c, save := ticketRulePreview(t, 2)
	mustChange(t, s, c, save)
	if err := s.Update(func(x *Image) error {
		x.Tickets[0].Reason = RuleHoldPrefix + "Check worker settings."
		x.Tickets[1].Reason = "Needs review"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	m := *s.View().Managers[0]
	m.TicketRules = nil
	mustChange(t, s, c, Change{Op: "saveManagerRules", Manager: m})
	x := s.View()
	if x.Tickets[0].Reason != "" || x.Tickets[1].Reason != "Needs review" {
		t.Fatal("stale rule explanation or unrelated ticket changed", x.Tickets)
	}
}

func TestTicketRuleAutomationLabels(t *testing.T) {
	for _, name := range []string{"", "Named check"} {
		t.Run(name, func(t *testing.T) {
			s, c, save := ticketRulePreview(t, 0)
			m := &save.Manager
			want := []string{"maintenance", "docs"}
			m.Output, m.TicketLabels = "lola", slices.Clone(want)
			if name != "" {
				m.Interval, m.TicketLabels = 0, []string{"other"}
				m.Automations = []Automation{{Name: name, Prompt: "Read the release notes", Trigger: "interval", Interval: 15, Output: "lola", TicketLabels: slices.Clone(want)}}
			}
			mustChange(t, s, c, save)
			m.TicketLabels[0] = "tampered"
			if name != "" {
				m.Automations[0].TicketLabels[0] = "tampered"
			}
			c.Now = c.Now.Add(16 * time.Minute)
			if err := s.Update(func(x *Image) error {
				if err := x.Schedule(x.Manager(m.ID), c); err != nil {
					return err
				}
				q := x.Queue[0]
				if q.Report != name || q.Output != "lola" {
					t.Fatalf("wrong report: %#v", q)
				}
				if err := x.BeginTurn(q); err != nil {
					return err
				}
				// Even a response that claims different labels cannot select a rule.
				out := strings.Replace(proposalReply, "\"project\":\"server\"", "\"labels\":[\"imposter\"],\"project\":\"server\"", 1)
				return x.FinishTurn(q, c, out, nil)
			}); err != nil {
				t.Fatal(err)
			}
			x := s.View()
			if len(x.Tickets) != 1 || !slices.Equal(x.Tickets[0].Labels, want) || x.Tickets[0].State != "draft" || len(x.Deliveries) != 0 {
				t.Fatalf("wrong ticket state: %+v", x.Tickets)
			}
			draft := x.Tickets[0]
			r, hold := x.RuleForTicket(draft, c)
			if r == nil || r.ID != "docs" || hold != "" {
				t.Fatalf("missing match: %v %q", r, hold)
			}
			if err := s.Update(func(next *Image) error {
				return next.QueueRuleTicket(TicketRef{draft.ID, draft.Rev}, x.Manager(m.ID).Rev, r.ID, c)
			}); err != nil {
				t.Fatal(err)
			}
			x = s.View()
			if x.Manager(m.ID).RunsUsed != 2 || x.Ticket(draft.ID).Delivery != "merge" || x.Deliveries[draft.ID].Rule != "docs" {
				t.Fatalf("wrong grant or budget: %+v", x.Deliveries)
			}
		})
	}
}

func TestTicketRuleLabelChangesRequireExplicitSave(t *testing.T) {
	s, c, save := ticketRulePreview(t, 0)
	save.Manager.TicketRules = nil
	save.Manager.Output = "lola"
	save.Manager.TicketLabels = []string{"security"}
	reject := func(a Change) {
		t.Helper()
		if err := s.Update(func(x *Image) error { return x.Apply(a, c) }); err == nil {
			t.Fatalf("accepted unsafe labels: %+v", a)
		}
	}
	old := save
	old.Op = "saveManager"
	reject(old)
	invalid := save
	invalid.Manager.Output = "review"
	reject(invalid)
	invalid.Manager.Output = "lola"
	invalid.Manager.TicketLabels = []string{"security", "security"}
	reject(invalid)
	invalid.Manager.TicketLabels = nil
	invalid.Manager.Automations = []Automation{{Name: "Other", Prompt: "Check", Trigger: "daily", At: "07:00", Output: "review", TicketLabels: []string{"wrong"}}}
	reject(invalid)
	mustChange(t, s, c, save)
	old.Manager = *s.View().Managers[0]
	old.Manager.TicketLabels = nil
	reject(old)
	mustChange(t, s, c, Change{Op: "run", ManagerID: save.Manager.ID})
	if err := s.Update(func(x *Image) error {
		q := x.Queue[0]
		if q.Output != "review" {
			t.Fatal("manual run has creation permission")
		}
		if err := x.BeginTurn(q); err != nil {
			return err
		}
		return x.FinishTurn(q, c, proposalReply, nil)
	}); err != nil {
		t.Fatal(err)
	}
	x := s.View()
	if len(x.Tickets) != 0 || len(x.Proposals) != 1 {
		t.Fatal("manual preview created work")
	}
	p := x.Proposals[0]
	mustChange(t, s, c, Change{Op: "acceptProposal", ManagerID: p.Manager, Rev: x.Manager(p.Manager).Rev, ProposalID: p.ID, Task: p.Task})
	if len(s.View().Tickets[0].Labels) != 0 {
		t.Fatal("manually accepted task inherited automatic labels")
	}
}
