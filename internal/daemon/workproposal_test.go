package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/research"
	"github.com/sushidev-team/lola/internal/work"
)

// Exercise the real helper stdout limit. A complete four-task report can be
// much larger than the 8 KiB that is sufficient for a notification summary.
func TestWorkSecurityReportThroughHelper(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\n/bin/cat >/dev/null\n/bin/cat ./response\n"), 0700); err != nil {
		t.Fatal(err)
	}
	const url = "https://example.org/advisory"
	var tasks []string
	for i := range 4 {
		tasks = append(tasks, fmt.Sprintf(`{"project":"nori","title":"Update package %d","brief":"%s","criteria":"Test the upgrade","evidence":"%s"}`, i, strings.Repeat("ü", 1100), url))
	}
	report := `{"summary":"Check the affected packages","proposals":[` + strings.Join(tasks, ",") + `]}`
	for _, tt := range []struct{ name, reply, wantError string }{
		{"complete", report, ""},
		{"truncated", report[:8192], "incomplete or invalid JSON"},
		{"overflow", report + strings.Repeat(" ", 1<<20), "exceeded 1 MiB"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, nat, apply := workFixture(t)
			if err := os.WriteFile(filepath.Join(helperWorkDir(), "response"), []byte(tt.reply), 0600); err != nil {
				t.Fatal(err)
			}
			tracker := &linear.Fake{}
			d.lin = tracker
			d.cfg.ProjectByName("nori").Repo = "example/nori"
			d.dependabot = func(context.Context, string) string { return "Package updates available" }
			d.workResearch = func(context.Context, research.Request) ([]research.Finding, error) {
				return []research.Finding{{Name: "Example", URL: url, Details: "Update available"}}, nil
			}
			m := *d.workStore.View().Managers[0]
			m.Agent, m.RoutineName, m.Routine, m.Output = "claude", "Security", "Check dependency alerts", "review"
			m.ReportTimes, m.DailyRuns = []string{"09:30"}, 4
			m.Web, m.Dependabot = true, true
			m.Capabilities = &work.Capabilities{Web: true, Dependabot: true}
			apply(work.Change{Op: "manager", Manager: m})
			id := apply(work.Change{Op: "run", ManagerID: m.ID}).LastEvent
			d.workPass(t.Context())
			d.wg.Wait()
			x := d.workStore.View()
			if len(x.Queue) != 0 || x.Manager(m.ID).Busy || x.Manager(m.ID).RunsUsed != 0 || len(x.Tickets) != 0 || len(nat.manualAgentCalls()) != 0 || len(tracker.CallNames()) != 0 {
				t.Fatal("manual review request left work in flight, spent an automatic run, or created tasks")
			}
			last := x.Events[len(x.Events)-1]
			if tt.wantError != "" {
				if len(x.Proposals) != 0 || last.ID != id+1 || last.Kind != "error" || !strings.Contains(last.Text, tt.wantError) || x.Events[len(x.Events)-2].Outcome != "Failed" {
					t.Fatalf("unexpected failure event %+v, proposals %d", last, len(x.Proposals))
				}
				return
			}
			if len(x.Proposals) != 4 || last.ID != id+5 {
				t.Fatalf("last event %+v, proposals %d", last, len(x.Proposals))
			}
			reply := x.Events[len(x.Events)-5]
			if x.Events[len(x.Events)-6].Outcome != "Completed" || reply.ReportID != id || len(reply.Findings) != 1 || reply.Findings[0].URL != url {
				t.Fatal("missing report or sources", reply)
			}
			for _, p := range x.Proposals {
				if p.ReplyID != reply.ID || p.Source != "Security" || p.Publishing || p.IssueID != "" || p.Brief != strings.Repeat("ü", 1100) {
					t.Fatal("proposal missing content or review")
				}
			}
		})
	}
}

func TestWorkProposalReportToLinear(t *testing.T) {
	for _, lost := range []bool{false, true} {
		d, nat, apply := workFixture(t)
		d.cfg.ProjectByName("nori").ProjectID = "proj"
		f := &linear.Fake{TeamList: []linear.Team{{ID: "team-1", Name: "Product", Key: "PRD"}}, ProjectsByTeam: map[string][]linear.Project{"team-1": {{ID: "proj", Name: "Store"}}}}
		d.lin = f
		if lost {
			d.lin = lostGoalResponse{f}
		}
		m := *d.workStore.View().Managers[0]
		m.Automations = []work.Automation{{Name: "Competitor watch", Prompt: "Compare", Trigger: "daily", At: "06:00", Web: true, Output: "review"}}
		apply(work.Change{Op: "manager", Manager: m})
		d.workResearch = func(_ context.Context, r research.Request) ([]research.Finding, error) {
			if r.Prompt != m.Automations[0].Prompt || len(r.PreviouslySeen) > 0 {
				t.Error(r)
			}
			return []research.Finding{{Name: "Example", Details: "Example pricing", URL: "https://example.org/pricing"}}, nil
		}
		d.planSummarize = func(_ context.Context, instruction, input string) (string, error) {
			if !strings.Contains(instruction, "proposals") || !strings.Contains(input, "Example pricing") {
				t.Error(instruction, input)
			}
			return `{"summary":"Pricing review","proposals":[{"project":"nori","title":"Review free tier","brief":"Measure churn","criteria":"Compare cohorts","evidence":"Private report https://example.org/pricing"}]}`, nil
		}
		apply(work.Change{Op: "run", ManagerID: m.ID, Report: "Competitor watch"})
		d.workPass(t.Context())
		d.wg.Wait()
		x := d.workStore.View()
		if len(x.Proposals) != 1 || len(x.Tickets) > 0 || len(f.CallNames()) > 0 {
			t.Fatal(x.Events, f.CallNames())
		}
		p := x.Proposals[0]
		a := work.Change{Op: "previewProposal", ProposalID: p.ID, ManagerID: p.Manager, Rev: x.Manager(p.Manager).Rev, Task: p.Task}
		a.Task.Title = "Review pricing"
		r := workRequest(d, a)
		var view proposalPreview
		if !r.OK || json.Unmarshal(r.Data, &view) != nil || view.Team != "Product (PRD)" || view.Project != "Store" || view.Title != a.Task.Title || view.Review == "" || len(f.Created) > 0 {
			t.Fatal(r.Error, view)
		}
		a.Op, a.Review, a.Request = "publishProposal", view.Review, "publish-1"
		changed := a
		changed.Task.Criteria = "different"
		if workRequest(d, changed).OK {
			t.Fatal("changed criteria allowed")
		}
		d.cfg.ProjectByName("nori").ProjectID = ""
		if workRequest(d, a).OK || len(f.Created) > 0 {
			t.Fatal("destination change allowed")
		}
		d.cfg.ProjectByName("nori").ProjectID = "proj"
		r = workRequest(d, a)
		if lost {
			if r.OK || d.workStore.View().Proposal(p.ID).IssueID == "" {
				t.Fatal("lost create not reserved", r.Error)
			}
			other := a
			other.Op, other.Request = "acceptProposal", "new"
			if workRequest(d, other).OK {
				t.Fatal("accepted uncertain submission locally")
			}
			a.Request = "publish-2"
			r = workRequest(d, a)
		}
		if !r.OK || !workRequest(d, a).OK || len(f.Created) != 1 || countCalls(f.CallNames(), "CreateIssue") != 1 {
			t.Fatal(r.Error, f.CallNames())
		}
		create := f.Created[0]
		if create.ID == "" || create.ProjectID != "proj" || create.TeamID != "team-1" || len(create.LabelIDs) > 0 || create.Title != view.Title || create.Description != view.Description || strings.Contains(create.Description, "Private report") {
			t.Fatal(create)
		}
		x = d.workStore.View()
		if len(x.Tickets)+len(x.Proposals)+len(nat.manualAgentCalls()) != 0 || !strings.Contains(x.Events[len(x.Events)-1].Text, "NEW-1") {
			t.Fatal(x)
		}
	}
}

func TestWorkScheduledTaskCreation(t *testing.T) {
	for _, test := range []string{"lola", "linear", "changed team", "lost response", "wrong repository", "run once"} {
		t.Run(test, func(t *testing.T) {
			d, nat, apply := workFixture(t)
			f := &linear.Fake{TeamList: []linear.Team{{ID: "team-1", Name: "Product", Key: "PRD"}, {ID: "other", Name: "Other", Key: "OTH"}}}
			d.lin = f
			m := *d.workStore.View().Managers[0]
			m.DailyRuns, m.Interval, m.Routine = 2, 15, "Summarize"
			if test == "lola" {
				m.Output = "lola"
			} else {
				m.Output = "linear"
				r := workRequest(d, work.Change{Op: "previewDestination", Task: work.Task{Project: "nori"}})
				if !r.OK || json.Unmarshal(r.Data, &m.Destination) != nil || m.Destination.Token == "" || m.Destination.Team != "Product (PRD)" {
					t.Fatal(r.Error, m)
				}
			}
			apply(work.Change{Op: "manager", Manager: m})
			if test == "changed team" {
				d.cfg.ProjectByName("nori").TeamID = "other"
			}
			if test == "lost response" {
				d.lin = lostGoalResponse{f}
			}
			d.planSummarize = func(context.Context, string, string) (string, error) {
				project := "nori"
				if test == "wrong repository" {
					project = "donso"
				}
				return `{"summary":"Pricing review","proposals":[{"project":"` + project + `","title":"Review free tier","brief":"Measure churn","criteria":"Compare cohorts","evidence":"Private report"}]}`, nil
			}
			if test == "run once" {
				apply(work.Change{Op: "run", ManagerID: m.ID})
			} else {
				c := d.workContext(t.Context(), false)
				c.Now = c.Now.Add(16 * time.Minute)
				if err := d.workStore.Update(func(x *work.Image) error { return x.Schedule(x.Manager(m.ID), c) }); err != nil {
					t.Fatal(err)
				}
			}
			d.workPass(t.Context())
			d.wg.Wait()
			x := d.workStore.View()
			tickets, pending, issues := 0, 1, 0
			switch test {
			case "lola":
				tickets, pending = 1, 0
			case "linear":
				pending, issues = 0, 1
			case "lost response":
				issues = 1
			}
			if len(x.Proposals) != pending || len(x.Tickets) != tickets || len(f.Created) != issues || len(nat.manualAgentCalls()) != 0 || len(x.Grants) > 0 {
				t.Fatal(x.Events, f.CallNames())
			}
			if tickets == 1 && x.Tickets[0].State != "draft" {
				t.Fatal(x.Tickets[0])
			}
			if issues == 1 && (f.Created[0].TeamID != "team-1" || strings.Contains(f.Created[0].Description, "Private report")) {
				t.Fatal(f.Created[0])
			}
			if pending == 1 {
				p := x.Proposals[0]
				last := x.Events[len(x.Events)-1]
				if p.Publishing || test != "run once" && (last.Kind != "error" || last.ProposalID != p.ID) {
					t.Fatalf("proposal must be available for a single manual review: %+v, %+v", p, last)
				}
			}
			if test == "lost response" && x.Proposals[0].IssueID != f.Created[0].ID {
				t.Fatal(x.Proposals[0])
			}
		})
	}
}

func TestWorkDiscoverCompetitors(t *testing.T) {
	d, nat, apply := workFixture(t)
	m := *d.workStore.View().Managers[0]
	m.Interval, m.DailyRuns, m.Routine, m.Output = 15, 4, "Look for competitors in appointment scheduling for salons", "review"
	m.Web = true
	apply(work.Change{Op: "manager", Manager: m})
	calls, analysis := 0, 0
	d.workResearch = func(ctx context.Context, r research.Request) ([]research.Finding, error) {
		calls++
		if r.Prompt != m.Routine || r.Date == "" {
			t.Error(r)
		}
		if calls == 1 && len(r.PreviouslySeen) != 0 || calls > 1 && (len(r.PreviouslySeen) == 0 || r.PreviouslySeen[0] != "Existing") {
			t.Error("wrong public context", r)
		}
		if calls == 3 {
			return nil, errors.New("Search unavailable")
		}
		hits := []research.Finding{{Name: "Existing", URL: "https://example.org/pricing", Details: "Free tier"}}
		if calls == 2 {
			hits = append(hits, research.Finding{Name: "New entrant", URL: "https://new.example.org/", Details: "Added waitlists"})
		}
		return hits, nil
	}
	d.planSummarize = func(ctx context.Context, instruction, input string) (string, error) {
		analysis++
		if !strings.Contains(input, m.Routine) || !strings.Contains(input, m.Memory) || !strings.Contains(input, "Free tier") {
			t.Error(input)
		}
		if analysis == 1 {
			return `{"summary":"Private market baseline","proposals":[]}`, nil
		}
		if !strings.Contains(input, `"previousReport":"Private market baseline"`) || !strings.Contains(input, `"new":true`) {
			t.Error(input)
		}
		return `{"summary":"New entrant launched waitlists","proposals":[{"project":"nori","title":"Test waitlists","brief":"Verify demand","criteria":"Compare bookings","evidence":"https://new.example.org/ announced waitlists"}]}`, nil
	}
	for i := 1; i <= 3; i++ {
		c := d.workContext(t.Context(), false)
		c.Now = c.Now.Add(time.Duration(i) * 16 * time.Minute)
		if err := d.workStore.Update(func(x *work.Image) error { return x.Schedule(x.Manager(m.ID), c) }); err != nil {
			t.Fatal(err)
		}
		d.workPass(t.Context())
		d.wg.Wait()
	}
	x := d.workStore.View()
	if calls != 3 || analysis != 2 || len(x.Proposals) != 1 || len(x.Tickets) != 0 || len(nat.manualAgentCalls()) != 0 || x.Events[len(x.Events)-1].Kind != "error" {
		t.Fatal(calls, analysis, x.Events)
	}
	if x.Manager(m.ID).RunsUsed != 3 {
		t.Fatal("daily runs count automations")
	}
}

func TestWorkPublishingReservedUntilRecovery(t *testing.T) {
	d, _, _ := workFixture(t)
	m := d.workStore.View().Managers[0]
	p := work.Proposal{ID: 55, Manager: m.ID, Publishing: true, Task: work.Task{Title: "Scheduled task", Project: "nori"}}
	if err := d.workStore.Update(func(x *work.Image) error {
		x.Proposals = append(x.Proposals, &p)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"previewProposal", "publishProposal", "dismissProposal", "acceptProposal"} {
		r := workRequest(d, work.Change{Op: op, Request: "review-" + op, ManagerID: m.ID, Rev: m.Rev, ProposalID: p.ID, Task: p.Task})
		if r.OK || !strings.Contains(r.Error, "in progress") {
			t.Fatalf("%s: %s", op, r.Error)
		}
	}
	c := d.workContext(t.Context(), false)
	if err := d.workStore.Update(func(x *work.Image) error {
		x.Proposal(p.ID).IssueID = "reserved-id"
		return x.Recover(c)
	}); err != nil {
		t.Fatal(err)
	}
	x := d.workStore.View()
	last := x.Events[len(x.Events)-1]
	if x.Proposal(p.ID).Publishing || x.Proposal(p.ID).IssueID != "reserved-id" || last.ProposalID != p.ID || last.Kind != "error" {
		t.Fatal(x.Proposals, last)
	}
	if err := d.workStore.Update(func(x *work.Image) error { return x.Recover(c) }); !errors.Is(err, work.Unchanged) {
		t.Fatal("automatic publishing was replayed", err)
	}
}
