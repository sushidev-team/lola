package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/research"
	"github.com/sushidev-team/lola/internal/work"
)

func TestWorkCapabilitiesBlockAllExternalCalls(t *testing.T) {
	for _, test := range []struct {
		name        string
		permissions work.Capabilities
	}{
		{"web search", work.Capabilities{Dependabot: true}},
		{"dependency alerts", work.Capabilities{Web: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, nat, apply := workFixture(t)
			d.cfg.ProjectByName("nori").Repo = "example/nori"
			tracker := &linear.Fake{}
			d.lin = tracker
			d.dependabot = func(context.Context, string) string {
				t.Error("unexpected Dependabot read")
				return ""
			}
			d.workResearch = func(context.Context, research.Request) ([]research.Finding, error) {
				t.Error("unexpected web search")
				return nil, errors.New("unexpected web search")
			}
			d.planSummarize = func(context.Context, string, string) (string, error) {
				t.Error("unexpected manager invocation")
				return "", errors.New("unexpected manager invocation")
			}
			m := *d.workStore.View().Managers[0]
			m.Capabilities = &test.permissions
			m.DailyRuns = 1
			m.Automations = []work.Automation{{Name: "Updates", Prompt: "Check", Trigger: "interval", Interval: 15, Web: true, Dependabot: true, Output: "linear", Destination: work.Destination{Repository: "nori", Token: "team", Team: "Engineering"}}}
			apply(work.Change{Op: "manager", Manager: m})
			r := workRequest(d, work.Change{Op: "run", ManagerID: m.ID, Report: "Updates", Request: "run-now"})
			if r.OK || !strings.Contains(r.Error, test.name) {
				t.Fatal(r)
			}
			c := d.workContext(t.Context(), false)
			c.Now = c.Now.Add(16 * time.Minute)
			if err := d.workStore.Update(func(x *work.Image) error {
				cur := x.Manager(m.ID)
				if err := x.Schedule(cur, c); !errors.Is(err, work.Unchanged) || cur.RunsUsed != 0 || len(x.Queue) != 0 {
					t.Fatal("held report was scheduled", err, cur)
				}
				// Simulate a queued run restored without all of its grants.
				cur.Capabilities = &work.Capabilities{Web: true, Dependabot: true}
				if err := x.Schedule(cur, c); err != nil {
					return err
				}
				cur.Capabilities = &test.permissions
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			d.workPass(t.Context())
			d.wg.Wait()
			x := d.workStore.View()
			last := x.Events[len(x.Events)-1]
			if last.Kind != "error" || !strings.Contains(last.Text, test.name) || x.Manager(m.ID).Busy || len(x.Queue)+len(x.Proposals)+len(x.Tickets)+len(nat.manualAgentCalls())+len(tracker.CallNames()) != 0 {
				t.Fatal(x.Events, tracker.CallNames())
			}
		})
	}
}
