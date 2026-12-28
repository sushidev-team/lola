package daemon

import (
	"context"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/work"
	"testing"
)

func TestWorkDependabotScope(t *testing.T) {
	cfg := &config.Config{Projects: []config.Project{
		{Name: "web", Repo: "owner/web"}, {Name: "other", Repo: "owner/web"}, {Name: "private", Repo: "owner/private"}, {Name: "changed", Repo: "owner/changed"},
	}}
	c := work.Context{Projects: map[string]work.Project{}}
	for _, p := range cfg.Projects {
		c.Projects[p.Name] = workProject(cfg, p)
	}
	cfg.Projects[3].Repo = "owner/replaced"
	calls := 0
	d := Daemon{cfg: cfg, dependabot: func(_ context.Context, repo string) string {
		calls++
		if repo != "owner/web" {
			t.Fatalf("out of scope: %s", repo)
		}
		return "example"
	}}
	got := d.workAlerts(t.Context(), &work.Manager{All: true, Exclude: []string{"private"}}, c)
	if calls != 1 || len(got) != 2 || got["web"] != "example" || got["other"] != "example" {
		t.Fatalf("calls=%d alerts=%v", calls, got)
	}
}
