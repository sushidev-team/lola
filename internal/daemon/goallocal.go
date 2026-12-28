package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/goalwork"
	"github.com/sushidev-team/lola/internal/linear"
)

// Only new requests may default to local. Never run this resolver for a
// persisted goal or proposal. Their binding survives disconnection and reload.
func (d *Daemon) newGoalTracker(project, tracker string) string {
	if tracker != "" {
		return tracker
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.cfg.ProjectByName(project)
	if p != nil && p.TeamID == "" && p.ProjectID == "" {
		return goal.TrackerLocal
	}
	return goal.TrackerLinear
}

// A local graph is routed by explicit repository IDs. No label lookup,
// implicit expansion, placeholder team or Linear credentials are involved.
func (d *Daemon) goalRoute(ctx context.Context, tracker, project string, tasks []goal.TaskDraft) (config.Project, linear.GoalAPI, error) {
	if tracker != goal.TrackerLocal {
		api, err := d.goalAPI()
		if err != nil {
			return config.Project{}, nil, err
		}
		p, err := d.goalPlacement(ctx, api, project, tasks)
		return p, api, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.cfg.ProjectByName(project)
	if p == nil || p.InStack() || !p.GoalMode || !p.Sandboxed() {
		return config.Project{}, nil, errors.New("enable autonomous goals on the owning Docker project or stack")
	}
	for i, t := range tasks {
		if len(t.LabelIDs) > 0 || t.ExistingIssueID != "" {
			return config.Project{}, nil, errors.New("local goal cannot use Linear bindings")
		}
		if p.IsStack() && len(t.Apps) == 0 {
			return config.Project{}, nil, fmt.Errorf("task %d must select stack members", i+1)
		}
		for j, id := range t.Apps {
			member := d.cfg.ProjectByName(id)
			if member == nil || member.IsStack() || (p.IsStack() && member.Stack != p.Name) || (!p.IsStack() && id != p.Name) || slices.Contains(t.Apps[:j], id) {
				return config.Project{}, nil, fmt.Errorf("task %d selects an unavailable or duplicate repository %q", i+1, id)
			}
		}
	}
	return cloneProject(*p), nil, nil
}

// Capture only the members selected by this graph. Recheck path, repository
// and target after edits. Before preparation, also recheck the committed base.
// Once initialized the isolated goal journal owns the exact manifest and
// advancing the project's target is handled by the reviewed refresh policy.
func (d *Daemon) localGoalSources(ctx context.Context, project string, tasks []goal.TaskDraft, readCommits bool) (map[string]goal.SourcePin, error) {
	pins := map[string]goal.SourcePin{}
	d.mu.Lock()
	for _, t := range tasks {
		names := t.Apps
		if len(names) == 0 {
			names = []string{project}
		}
		for _, id := range names {
			p := d.cfg.ProjectByName(id)
			if p == nil || p.IsStack() || (id != project && p.Stack != project) {
				d.mu.Unlock()
				return nil, fmt.Errorf("repository %q no longer belongs to the goal", id)
			}
			target := p.DefaultBranch
			if target == "" {
				target = config.DefaultBranchName
			}
			pins[id] = goal.SourcePin{Source: p.Path, Repo: p.Repo, Target: target}
		}
	}
	d.mu.Unlock()
	if readCommits {
		m := &goalwork.Manager{}
		for id, pin := range pins {
			snapshot, err := m.Snapshot(ctx, id, pin.Source, pin.Target, nil)
			if err != nil {
				return nil, fmt.Errorf("capture %s: %w", id, err)
			}
			pin.Commit = snapshot.Commit
			pins[id] = pin
		}
	}
	return pins, nil
}

func (d *Daemon) localGoalBindingsCurrent(ctx context.Context, g goal.Goal, drafts []goal.TaskDraft) error {
	if err := d.checkGoalOwner(g); err != nil {
		return err
	}
	if _, _, err := d.goalRoute(ctx, g.Tracker, g.Project, drafts); err != nil {
		return err
	}
	beforeStart := g.Execution == nil || !g.Execution.Initialized
	pins, err := d.localGoalSources(ctx, g.Project, drafts, beforeStart)
	if err != nil {
		return err
	}
	for id, pin := range pins {
		if !beforeStart {
			pin.Commit = g.Sources[id].Commit
		}
		if g.Sources[id] != pin {
			return fmt.Errorf("repository %s changed since local goal review; check its target and source revision", id)
		}
	}
	return nil
}
