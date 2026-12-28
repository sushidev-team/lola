package daemon

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/goalpolicy"
	"github.com/sushidev-team/lola/internal/linear"
)

// The embedded nil adapter panics immediately on any remote call.
type noLinearGoals struct{ linear.GoalAPI }

func localGoalDraft(d *goal.Draft, _ *linear.Fake) {
	d.Tracker = goal.TrackerLocal
	d.MilestoneName = ""
	for i := range d.Tasks {
		d.Tasks[i].LabelIDs = nil
	}
}

func TestLocalGoalProposalAndSourcePin(t *testing.T) {
	ctx := context.Background()
	d, _, req, _ := goalPlanFixture(t)
	d.lin = noLinearGoals{}
	d.cfg.Linear.APIKeyEnv = "OPENAI_API_KEY"
	d.cfg.Sandbox.UseAPIKey = true
	d.cfg.Sandbox.PassEnv = []string{"LINEAR_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"}
	if !slices.Equal(goalPassEnv(d.cfg), []string{"ANTHROPIC_API_KEY"}) {
		t.Fatal("planner would receive tracker credentials")
	}
	p := d.cfg.ProjectByName(req.Project)
	p.TeamID, p.ProjectID = "", ""
	r, err := d.proposeGoal(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	g, err := d.acceptGoalPlan(ctx, goalPlanArgs{r.ID, r.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if !g.Local() || g.State != "planned" || g.Execution != nil || g.Sources[p.Name].Commit != r.Input.Members[0].Snapshot.Commit {
		t.Fatal("missing local plan or source")
	}
	if _, err := d.publishGoal(ctx, g.ID); err == nil {
		t.Fatal("accepted Linear publication")
	}
	if err := d.goalBindingsCurrent(ctx, g); err != nil {
		t.Fatal(err)
	}
	goalFixtureGit(t, p.Path, "commit", "--allow-empty", "-m", "unreviewed")
	if err := d.goalBindingsCurrent(ctx, g); err == nil {
		t.Fatal("accepted changed source")
	}
}

func TestLocalGoalExecutesVerifiesAndAcceptsAfterRestart(t *testing.T) {
	ctx := context.Background()
	d, g, _, launched := submittedGoalFixture(t, nil, localGoalDraft)
	d, g = readyGoalFixture(t, d, g)
	if !g.LocalResult() || g.Delivered() || *launched != 2 {
		t.Fatalf("invalid result %s / %d launches", g.State, *launched)
	}
	var err error
	d.goals, err = goal.Open(filepath.Join(d.home, "state", "goals.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := goal.ControlRequest{ID: g.ID, Revision: g.Revision, Action: "accept-delivery", Reason: "I reviewed the final local commits"}
	g, err = d.controlGoal(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if g.State != "accepted" || g.Execution.HumanAcceptance == nil || g.Delivered() {
		t.Fatal("missing local receipt or invented delivery")
	}
	if _, err = d.controlGoal(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err = d.runGoal(ctx, g.ID); err != nil || *launched != 2 {
		t.Fatal("replayed local work", err)
	}
}

func TestLocalGoalResumeRejectsConfigurationDriftAndAllowsCancel(t *testing.T) {
	ctx := context.Background()
	d, _, g, p, _ := goalExecutionFixture(t, localGoalDraft)
	g, err := d.authorizeGoal(ctx, goal.Authorization{ID: g.ID, Revision: g.Revision, Policy: p})
	if err != nil {
		t.Fatal(err)
	}
	g, err = d.controlGoal(ctx, goal.ControlRequest{ID: g.ID, Revision: g.Revision, Action: "pause", Reason: "Check scope"})
	if err != nil {
		t.Fatal(err)
	}
	d.cfg.ProjectByName(g.Project).DefaultBranch = "other"
	if _, err = d.controlGoal(ctx, goal.ControlRequest{ID: g.ID, Revision: g.Revision, Action: "resume"}); err == nil {
		t.Fatal("resumed despite changed target")
	}
	g, err = d.controlGoal(ctx, goal.ControlRequest{ID: g.ID, Revision: g.Revision, Action: "cancel", Reason: "Scope changed"})
	if err != nil || g.State != "canceled" {
		t.Fatal("could not cancel", err)
	}
}

func TestLocalGoalCanPublishToGitHubIndependently(t *testing.T) {
	d, g, _, _ := submittedGoalFixture(t, func(p *goalpolicy.Policy) { p.PublishPR = true }, localGoalDraft)
	d, g = readyGoalFixture(t, d, g)
	if g.LocalResult() {
		t.Fatal("PR delivery gate bypassed")
	}
	testGoalPublication(t, d, g)
}

func TestLocalGoalReplansWithoutRemoteIssues(t *testing.T) {
	d, _, g, calls, _ := goalReplanFixture(t, localGoalDraft)
	if err := d.runGoal(context.Background(), g.ID); err != nil {
		t.Fatal(err)
	}
	d.connWg.Wait()
	g, _ = d.goals.Get(g.ID)
	if g.State != "running" || g.Execution.PendingReplan != "" || *calls != 1 || len(g.Tasks) != 4 {
		t.Fatalf("replan did not complete: %s %s", g.State, g.Execution.Reason)
	}
	for _, task := range g.Tasks[2:] {
		if task.Issue.ID != "" || len(task.Relations) > 0 || task.DecomposedFrom != g.Tasks[0].ID {
			t.Fatal("local replacement escaped task ownership")
		}
	}
}
