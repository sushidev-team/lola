package desktop

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/secrets"
)

// LinearService exposes the Linear metadata the poll editor needs to offer real
// cascading pickers (team → project/cycle/state/label/assignee) instead of raw
// UUIDs. It resolves the API key the same way the daemon/TUI do — from the
// keychain or an env var, by *name* (secrets.LinearAPIKey) — so the key never
// touches config, argv, or a log line. Per-team metadata is cached in memory;
// pass refresh=true to bypass it.
type LinearService struct {
	mu    sync.Mutex
	cache map[string]LinearTeamMeta
}

func NewLinearService() *LinearService {
	return &LinearService{cache: map[string]LinearTeamMeta{}}
}

// LinearOption is one selectable {id,label} — the id is the Linear UUID stored
// in config, the label is what the picker shows.
type LinearOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type LinearTeam struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

// LinearIssueBrief is the source task context shown in a session's overview.
type LinearIssueBrief struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// IssueBrief reads the task itself, independently of the agent's progress report.
func (s *LinearService) IssueBrief(identifier string) (LinearIssueBrief, error) {
	c, err := linearClient()
	if err != nil {
		return LinearIssueBrief{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	issue, err := c.IssueDetail(ctx, identifier)
	if err != nil {
		return LinearIssueBrief{}, err
	}
	return LinearIssueBrief{Title: issue.Title, Description: issue.Description}, nil
}

type LinearTeamMeta struct {
	Projects      []LinearOption `json:"projects"`
	Cycles        []LinearOption `json:"cycles"`
	ActiveCycleID string         `json:"activeCycleId"`
	States        []LinearOption `json:"states"`
	Labels        []LinearOption `json:"labels"`
	Members       []LinearOption `json:"members"`
}

func linearClient() (linear.API, error) {
	cfg, _, err := loadConfig()
	if err != nil {
		return nil, err
	}
	return linearClientFor(cfg)
}

func linearClientFor(cfg *config.Config) (linear.API, error) {
	if !cfg.Linear.Configured() {
		return nil, fmt.Errorf("connect Linear in Settings to use this feature")
	}
	key, err := secrets.LinearAPIKey(cfg.Linear.APIKeyKeychain, cfg.Linear.APIKeyEnv)
	if err != nil {
		return nil, err
	}
	return linear.New(cfg.Linear.Endpoint, key), nil
}

// Teams lists the workspace's teams for the top-level picker.
func (s *LinearService) Teams() ([]LinearTeam, error) {
	c, err := linearClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ts, err := c.Teams(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LinearTeam, 0, len(ts))
	for _, t := range ts {
		out = append(out, LinearTeam{ID: t.ID, Key: t.Key, Name: t.Name})
	}
	return out, nil
}

// WorkspaceLabels lists the ORGANISATION-level labels — those belonging to no
// single team, and so valid across every team in the workspace.
//
// These are what the GLOBAL settings must offer for the [defaults] label keys:
// a shared default is inherited by projects on any team, and a team-scoped
// label cannot match issues outside its own team. Per-project label pickers
// keep using TeamMeta, where a team label is the right answer.
func (s *LinearService) WorkspaceLabels() ([]LinearOption, error) {
	c, err := linearClient()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	ls, err := c.WorkspaceLabels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LinearOption, 0, len(ls))
	for _, l := range ls {
		out = append(out, LinearOption{ID: l.ID, Label: labelDisplay(l)})
	}
	return out, nil
}

// TeamMeta fetches everything the poll form's dependent pickers need for a team.
func (s *LinearService) TeamMeta(teamID string, refresh bool) (LinearTeamMeta, error) {
	if teamID == "" {
		return LinearTeamMeta{}, nil
	}
	if !refresh {
		s.mu.Lock()
		if m, ok := s.cache[teamID]; ok {
			s.mu.Unlock()
			return m, nil
		}
		s.mu.Unlock()
	}

	c, err := linearClient()
	if err != nil {
		return LinearTeamMeta{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// The six picker queries are independent, so fan them out on the shared ctx
	// rather than paying five round-trips in series. errgroup cancels the ctx on
	// the first failure and returns that error; each result lands in its own
	// variable, so no lock is needed. Assembly stays sequential below.
	var (
		projects []linear.Project
		active   *linear.Cycle
		cycles   []linear.Cycle
		states   []linear.State
		labels   []linear.Label
		wsLabels []linear.Label
		members  []linear.User
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { projects, err = c.Projects(gctx, teamID); return })
	g.Go(func() (err error) { active, cycles, err = c.Cycles(gctx, teamID); return })
	g.Go(func() (err error) { states, err = c.States(gctx, teamID); return })
	g.Go(func() (err error) { labels, err = c.Labels(gctx, teamID); return })
	// Workspace labels are valid on every team's issues, so a project may
	// legitimately filter on one — and the label picker marks any selected id it
	// cannot list as "no longer in Linear". Offering only the team's own labels
	// made every workspace label read as dead.
	g.Go(func() (err error) { wsLabels, err = c.WorkspaceLabels(gctx); return })
	g.Go(func() (err error) { members, err = c.Members(gctx, teamID); return })
	if err := g.Wait(); err != nil {
		return LinearTeamMeta{}, err
	}

	meta := LinearTeamMeta{}
	for _, p := range projects {
		meta.Projects = append(meta.Projects, LinearOption{ID: p.ID, Label: p.Name})
	}
	for _, cy := range cycles {
		meta.Cycles = append(meta.Cycles, LinearOption{ID: cy.ID, Label: cycleLabel(cy)})
	}
	if active != nil {
		meta.ActiveCycleID = active.ID
	}
	for _, st := range states {
		meta.States = append(meta.States, LinearOption{ID: st.ID, Label: st.Name})
	}
	seenLabel := map[string]bool{}
	for _, l := range labels {
		seenLabel[l.ID] = true
		meta.Labels = append(meta.Labels, LinearOption{ID: l.ID, Label: labelDisplay(l)})
	}
	for _, l := range wsLabels {
		if !seenLabel[l.ID] {
			meta.Labels = append(meta.Labels, LinearOption{ID: l.ID, Label: labelDisplay(l) + " · workspace"})
		}
	}
	for _, u := range members {
		if !u.Active {
			continue
		}
		meta.Members = append(meta.Members, LinearOption{ID: u.ID, Label: memberLabel(u)})
	}

	s.mu.Lock()
	s.cache[teamID] = meta
	s.mu.Unlock()
	return meta, nil
}

func cycleLabel(c linear.Cycle) string {
	if c.Name == "" {
		return "Cycle " + strconv.Itoa(c.Number)
	}
	return "Cycle " + strconv.Itoa(c.Number) + " — " + c.Name
}

// labelDisplay mirrors internal/tui: a child label shows "Parent / Child".
func labelDisplay(l linear.Label) string {
	if l.Parent != nil && l.Parent.Name != "" {
		return l.Parent.Name + " / " + l.Name
	}
	return l.Name
}

func memberLabel(u linear.User) string {
	if u.Email != "" {
		return u.Name + " (" + u.Email + ")"
	}
	return u.Name
}
