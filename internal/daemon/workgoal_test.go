package daemon

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/goalpolicy"
	"github.com/sushidev-team/lola/internal/work"
)

func TestLocalGoalHandoffExcludesNativeExecution(t *testing.T) {
	for _, mode := range []string{"accepted", "stale", "scope", "interrupted", "release-planned", "release-canceled", "release-interrupted"} {
		t.Run(mode, func(t *testing.T) {
			d, _, r, calls := goalPlanFixture(t)
			d.lin = noLinearGoals{}
			var err error
			path := filepath.Join(t.TempDir(), "work.json")
			d.workStore, err = work.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			r.Tracker = goal.TrackerLocal
			r.TicketID, r.TicketRevision = "LOL-1", 1
			err = d.workStore.Update(func(x *work.Image) error {
				x.Managers = append(x.Managers, &work.Manager{ID: "manager", Name: "Manager", All: true, Rev: 1})
				x.Tickets = append(x.Tickets, &work.Ticket{ID: r.TicketID, Rev: 1, Projects: []string{r.Project}, Manager: "manager", Title: r.Title, State: "draft", Limit: 1})
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			plan, err := d.proposeGoal(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			if d.workStore.View().Ticket(r.TicketID).Link != "" {
				t.Fatal("planning transferred ownership")
			}
			accept := goalPlanArgs{plan.ID, plan.Revision}
			switch mode {
			case "scope", "stale":
				err = d.workStore.Update(func(x *work.Image) error {
					if mode == "scope" {
						x.Manager("manager").Exclude = []string{r.Project}
					} else {
						x.Touch(x.Ticket(r.TicketID), time.Now())
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = d.acceptGoalPlan(ctx, accept); err == nil || len(d.goals.List()) != 0 {
					t.Fatal("accepted after ticket or scope changed")
				}
				return
			case "interrupted":
				// Simulate the first durable write succeeding before a process crash.
				m := plan.Input.Members[0]
				pending, err := goal.NewLocal(plan.Output.Draft(r), map[string]goal.SourcePin{r.Project: {Source: m.Snapshot.Source, Repo: m.Repo, Target: m.Snapshot.Target, Commit: m.Snapshot.Commit}})
				if err != nil {
					t.Fatal(err)
				}
				pending.ID, pending.PlanningID, pending.TicketID = plan.GoalID, plan.ID, r.TicketID
				if _, err = d.goals.Save(pending); err != nil {
					t.Fatal(err)
				}
				if err = d.goalBindingsCurrent(ctx, pending); err == nil {
					t.Fatal("authorized partially persisted transfer")
				}
			}
			for range 2 {
				g, err := d.acceptGoalPlan(ctx, accept)
				if err != nil {
					t.Fatal(err)
				}
				if !g.Local() || g.Key() != r.TicketID || g.Execution != nil || *calls != 1 {
					t.Fatal("handoff started execution or lost ticket")
				}
				if err = d.goalBindingsCurrent(ctx, g); err != nil {
					t.Fatal(err)
				}
				d.workStore, err = work.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				ticket := d.workStore.View().Ticket(r.TicketID)
				if ticket.State != "review" || ticket.Link != "goal:"+g.ID || ticket.Rev != 2 {
					t.Fatal("missing or duplicate handoff")
				}
				for _, op := range []string{"start", "cancel", "reopen", "done"} {
					err = d.workStore.Update(func(x *work.Image) error {
						return x.Apply(work.Change{Op: op, Request: goal.NewID(), Rev: ticket.Rev, TicketID: ticket.ID, Text: "Check"}, work.Context{})
					})
					if err == nil {
						t.Fatalf("allowed %s after transfer", op)
					}
				}
			}
			if strings.HasPrefix(mode, "release-") {
				checkWorkGoalRelease(t, d, plan.GoalID, path, mode)
			}
		})
	}
}

func checkWorkGoalRelease(t *testing.T, d *Daemon, id, path, mode string) {
	t.Helper()
	g, _ := d.goals.Get(id)
	req := work.Change{Op: "releaseGoal", TicketID: g.TicketID, Rev: 2, Request: goal.NewID()}
	stale := req
	stale.Rev--
	if workRequest(d, stale).OK {
		t.Fatal("released a stale ticket")
	}
	start, err := d.goalStartOptions(id)
	if err != nil {
		t.Fatal(err)
	}
	auth := start.Authorization
	auth.Policy.Checks = []goalpolicy.Check{{ID: "tests", Command: "true", Image: "sha256:" + strings.Repeat("a", 64), TimeoutSeconds: 30}}
	switch mode {
	case "release-planned":
		// A racing authorization already passed its ownership check.
		if err = g.BeginPreparation(auth.Policy, time.Now()); err != nil {
			t.Fatal(err)
		}
	case "release-canceled":
		g, err = d.authorizeGoal(t.Context(), auth)
		if err != nil {
			t.Fatal(err)
		}
		if workRequest(d, req).OK {
			t.Fatal("released an authorized Goal")
		}
		if _, err = d.controlGoal(t.Context(), goal.ControlRequest{ID: id, Revision: g.Revision, Action: "cancel"}); err != nil {
			t.Fatal(err)
		}
		d.goalJobs = map[string]context.CancelFunc{id: func() {}}
		if workRequest(d, req).OK {
			t.Fatal("released a stopping Goal")
		}
		delete(d.goalJobs, id)
	case "release-interrupted":
		// Simulate failure after the cancellation and before the Work commit.
		g.State = "canceled"
		if _, err = d.goals.Save(g); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if r := workRequest(d, req); !r.OK {
			t.Fatal(r.Error)
		}
		d.workStore, err = work.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		d.goals, err = goal.Open(filepath.Join(d.home, "state", "goals.json"))
		if err != nil {
			t.Fatal(err)
		}
		ticket := d.workStore.View().Ticket(req.TicketID)
		if ticket.Rev != 3 || ticket.State != "draft" || ticket.Link != "" {
			t.Fatal("release lost or applied twice")
		}
		canceled, _ := d.goals.Get(id)
		if canceled.State != "canceled" || canceled.TicketID != ticket.ID {
			t.Fatal("lost prior goal")
		}
		if _, err = d.authorizeGoal(t.Context(), auth); err == nil {
			t.Fatal("released Goal could start")
		}
	}
	if mode == "release-planned" {
		if _, err = d.goals.Save(g); err == nil {
			t.Fatal("racing start displaced cancellation")
		}
	}
}

func TestLocalGoalScopeRespectsExcludedStackMembers(t *testing.T) {
	scope := work.GoalScope{Project: work.Project{ID: "app", IsStack: true}, Members: []work.Project{{ID: "api", Stack: "app"}, {ID: "frontend", Stack: "app"}}}
	manager := &work.Manager{ID: "manager", Projects: []string{"app"}, Exclude: []string{"frontend"}}
	if scope.AllowedBy(manager) {
		t.Fatal("planner would have access to an excluded stack member")
	}
	manager.Exclude = nil
	if !scope.AllowedBy(manager) {
		t.Fatal("rejected permitted stack scope")
	}
}
