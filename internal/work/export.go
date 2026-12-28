package work

import (
	"errors"
	"slices"
	"strings"

	"github.com/sushidev-team/lola/internal/planner"
	"github.com/sushidev-team/lola/internal/protocol"
)

// LinearPlan builds a preview for the existing planApply flow. Linear placement
// uses one poll, so never flatten a cross-repository plan into that poll.
func (x *Image) LinearPlan(id string, rev int, issue string) (protocol.PlanData, error) {
	t := x.Ticket(id)
	if t == nil || t.Comparison || t.Rev != rev || t.Parent != "" || t.State != "draft" || len(t.Projects) != 1 || strings.TrimSpace(issue) == "" {
		return protocol.PlanData{}, errors.New("choose a current draft root for one repository and a Linear issue")
	}
	if v, ok := strings.CutPrefix(t.Link, "linear:"); ok && v != issue {
		return protocol.PlanData{}, errors.New("use the linked Linear UUID")
	}
	children := x.Children(id)
	var steps []protocol.PlanStep
	positions := map[string]int{}
	for len(positions) < len(children) {
		count := len(positions)
		for _, c := range children {
			if c.State != "draft" || !slices.Equal(c.Projects, t.Projects) || c.Criteria == "" || c.Brief == "" || len(c.Sessions) > 0 || c.Link != "" {
				return protocol.PlanData{}, errors.New("each step needs a draft in the same project with a brief, criteria and no linked work")
			}
			if positions[c.ID] != 0 || slices.ContainsFunc(c.After, func(dep string) bool { return positions[dep] == 0 }) {
				continue
			}
			step := protocol.PlanStep{Title: c.Title, Description: c.Brief + "\n\nAcceptance criteria\n" + c.Criteria}
			for _, dep := range c.After {
				step.BlockedBy = append(step.BlockedBy, positions[dep])
			}
			steps = append(steps, step)
			positions[c.ID] = len(steps)
		}
		if count == len(positions) {
			return protocol.PlanData{}, errors.New("unresolved dependencies")
		}
	}
	checked, err := planner.Validate(steps)
	if err != nil {
		return protocol.PlanData{}, err
	}
	for i, s := range checked {
		if s.Title != steps[i].Title || s.Description != steps[i].Description {
			return protocol.PlanData{}, errors.New("shorten step titles or descriptions before exporting")
		}
	}
	return protocol.PlanData{Issue: issue, Title: t.Title, Steps: checked}, nil
}
