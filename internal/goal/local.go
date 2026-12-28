package goal

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"
)

// Tracker is a durable choice. A missing credential never changes ownership.
// Version 1–3 records predate this field and always use the Linear adapter.
const (
	TrackerLocal  = "local"
	TrackerLinear = "linear"
)

type SourcePin struct {
	Source string `json:"source"`
	Repo   string `json:"repo"`
	Target string `json:"target"`
	Commit string `json:"commit"`
}

func (g Goal) Local() bool { return g.Tracker == TrackerLocal }

func (g Goal) Key() string {
	if g.Local() {
		if g.TicketID != "" {
			return g.TicketID
		}
		return "GOAL-" + g.ID[:min(8, len(g.ID))]
	}
	return g.Parent.Identifier
}

func (g Goal) TaskKey(t Task) string {
	if g.Local() {
		return "TASK-" + t.ID[:min(8, len(t.ID))]
	}
	return t.Issue.Identifier
}

// NewLocal accepts a reviewed graph. It reserves no remote identities, and
// cannot start a worker without a separate, revision-bound authorization.
func NewLocal(d Draft, pins map[string]SourcePin) (Goal, error) {
	if d.Tracker != TrackerLocal {
		return Goal{}, errors.New("explicit local tracking required")
	}
	if err := ValidateDraft(d); err != nil {
		return Goal{}, err
	}
	g := Goal{ID: NewID(), Tracker: TrackerLocal, Sources: pins, Project: d.Project, Title: d.Title, Outcome: d.Outcome, Acceptance: d.Acceptance, NonGoals: d.NonGoals, State: "planned", CreatedAt: time.Now().UTC()}
	for _, t := range d.Tasks {
		g.Tasks = append(g.Tasks, Task{ID: NewID(), TaskDraft: t})
	}
	return g, g.validateLocal()
}

var sourceCommit = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

// Returning a reviewed, unstarted ticket cancels its plan. Keep the Goal and
// proposal as history without creating a fictitious execution authorization.
func (g Goal) canceledHandoff() bool {
	return g.Local() && g.TicketID != "" && g.PlanningID != "" && g.Execution == nil && g.State == "canceled"
}

func (g Goal) validateLocal() error {
	if g.TeamID != "" || g.LinearProjectID != "" || g.Parent != (Binding{}) || g.Milestone != (Binding{}) || g.MilestoneName != "" || g.PendingBrief != "" || len(g.BriefSources)+len(g.BriefRevisions)+len(g.ProgressUpdates)+len(g.Workflow) > 0 || g.ProgressError != "" || g.WorkflowError != "" {
		return errors.New("local goal cannot contain Linear data")
	}
	if g.Execution == nil && g.State != "planned" && !g.canceledHandoff() {
		return errors.New("local goal requires an accepted plan")
	}
	ids := map[string]bool{}
	used := map[string]bool{}
	for _, t := range g.Tasks {
		if t.ID == "" || ids[t.ID] || t.Issue != (Binding{}) || len(t.Relations) != 0 || t.Adoption != nil || t.ExistingIssueID != "" || len(t.LabelIDs) > 0 {
			return errors.New("invalid local goal task or unexpected Linear binding")
		}
		ids[t.ID] = true
		apps := t.Apps
		if len(apps) == 0 {
			apps = []string{g.Project}
		}
		seen := map[string]bool{}
		for _, id := range apps {
			pin, ok := g.Sources[id]
			if !ok || id == "" || seen[id] || !filepath.IsAbs(pin.Source) || pin.Target == "" || !sourceCommit.MatchString(pin.Commit) {
				return fmt.Errorf("invalid local goal source for %q", id)
			}
			seen[id], used[id] = true, true
		}
	}
	if e := g.Execution; e != nil {
		if len(e.Policy.Members) != len(g.Sources) {
			return errors.New("local goal policy does not cover its reviewed sources")
		}
		for _, m := range e.Policy.Members {
			pin, ok := g.Sources[m.ID]
			if !ok || m.Project != m.ID || filepath.Clean(pin.Source) != filepath.Clean(m.Source) || pin.Repo != m.Repo || pin.Target != m.Target {
				return errors.New("local goal policy differs from reviewed source")
			}
		}
	}
	if len(used) != len(g.Sources) {
		return errors.New("local goal pins an unrouted repository")
	}
	return nil
}
