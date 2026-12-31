package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/work"
)

func TestWorkTicketRules(t *testing.T) {
	for _, tc := range []string{"worker", "pr", "merge", "future ticket", "disabled", "paused", "bad base", "no remote", "config changed", "old client", "changed during pin", "unhealthy", "no label", "wrong agent", "overlap", "over budget", "manual", "highest priority", "stack member"} {
		t.Run(tc, func(t *testing.T) {
			d, nat, apply := workFixture(t)
			if tc == "stack member" {
				workStackFixture(d)
			}
			p := d.cfg.ProjectByName("nori")
			p.Repo = "acme/nori"
			p.DefaultBranch = "trunk"
			p.Path = t.TempDir()
			if tc == "no remote" {
				p.Repo = ""
			}
			ticket := fixtureTicket()
			ticket.Agent = ""
			ticket.Labels = []string{"docs", "approved"}
			if tc == "wrong agent" {
				ticket.Agent = "codex"
			}
			if tc == "no label" {
				ticket.Labels = ticket.Labels[:1]
			}
			if tc == "manual" {
				ticket.ManualOnly = true
			}
			var refs []work.TicketRef
			if tc != "future ticket" {
				apply(work.Change{Op: "ticket", Ticket: ticket})
				refs = []work.TicketRef{{ID: "LOL-1", Rev: 1}}
			}
			m := *d.workStore.View().Managers[0]
			if tc == "stack member" {
				m.Projects = []string{"nori"}
			}
			m.DailyRuns, m.WorkerCap = 1, 1
			m.Capabilities = &work.Capabilities{}
			r := work.TicketRule{ID: "ticket-1", Enabled: true, Destination: work.WorkerDestination(workProject(d.cfg, *p)), Mode: "merge", Files: []string{"docs/help.md"}, Labels: []string{"docs", "approved"}}
			if tc == "worker" || tc == "pr" {
				r.Mode = tc
				r.Files = nil
			}
			if tc == "disabled" {
				r.Enabled = false
			}
			if slices.Contains([]string{"disabled", "manual", "no label", "wrong agent", "overlap"}, tc) {
				refs = nil
			}
			m.TicketRules = []work.TicketRule{r}
			if tc == "overlap" {
				alt := r
				alt.ID, alt.Mode, alt.Labels, alt.Files = "ticket-2", "worker", []string{"approved"}, nil
				m.TicketRules = append(m.TicketRules, alt)
			}
			save := work.Change{Op: "saveManagerRules", Manager: m, Tickets: refs}
			if tc == "old client" || tc == "no remote" {
				if tc == "old client" {
					save.Op = "saveManager"
				}
				save.Request = "rejected"
				if res := workRequest(d, save); res.OK || len(d.workStore.View().Managers[0].TicketRules) > 0 {
					t.Fatal("unreviewed or unconfigured grant", res)
				}
				return
			}
			m = *apply(save).Managers[0]
			if tc == "paused" {
				apply(work.Change{Op: "pause", ManagerID: m.ID, Rev: m.Rev})
			}
			if tc == "config changed" {
				p.Repo = "other/repo"
			}
			if tc == "future ticket" {
				apply(work.Change{Op: "ticket", Ticket: ticket})
			}
			if tc == "over budget" || tc == "highest priority" || tc == "bad base" {
				if tc == "highest priority" {
					ticket.Priority = 2
				}
				ticket.Title = "Second change"
				apply(work.Change{Op: "ticket", Ticket: ticket})
			}
			if tc == "unhealthy" {
				d.runtimeHealth = func(string) error { return errors.New("tmux missing") }
			}
			pins := 0
			d.workBaseCommit = func(ctx context.Context, dir, branch string) (string, error) {
				if dir != p.Path || branch != "trunk" {
					t.Fatal("wrong project or branch")
				}
				pins++
				if tc == "bad base" {
					return "", errors.New("unavailable")
				}
				if tc == "changed during pin" {
					apply(work.Change{Op: "setProperty", Property: "labels", TicketID: "LOL-1", Ticket: work.Ticket{Labels: []string{"hold"}}})
				}
				return sha(1), nil
			}
			for range 2 {
				d.workPass(t.Context())
				d.wg.Wait()
			}
			x := d.workStore.View()
			calls := nat.manualAgentCalls()
			if !slices.Contains([]string{"worker", "pr", "merge", "over budget", "highest priority", "future ticket", "stack member"}, tc) {
				if len(calls) != 0 || x.Tickets[0].State != "draft" || len(x.Attempts) > 0 || x.Managers[0].RunsUsed != 0 || len(x.Deliveries) != 0 {
					t.Fatal("unsafe start", calls, x.Tickets[0])
				}
				if tc == "bad base" && (pins != 2 || !strings.HasPrefix(x.Tickets[0].Reason, work.RuleHoldPrefix) || x.Tickets[0].Reason != x.Tickets[1].Reason || x.Tickets[0].Rev != 2 || x.Tickets[1].Rev != 2) {
					t.Fatal("expected one pin per pass and one notice per ticket", pins, x.Tickets)
				}
				if tc == "overlap" && !strings.Contains(x.Tickets[0].Reason, "Multiple ticket rules") {
					t.Fatal(x.Tickets[0])
				}
				return
			}
			idx := 0
			if tc == "highest priority" {
				idx = 1
			}
			v := x.Tickets[idx]
			if len(calls) != 1 || pins != 1 || v.State != "running" || v.Delivery != r.Mode || x.Managers[0].RunsUsed != 1 || len(x.Deliveries) != 1 || v.Attempts != 1 {
				t.Fatal("expected one launch", calls, pins, v, x.Managers)
			}
			call := calls[0]
			if call.base != sha(1) || call.project != "nori" || !strings.Contains(call.prompt, v.Title) {
				t.Fatal("wrong worker", call)
			}
			if r.Mode == "worker" {
				if !strings.Contains(call.prompt, "Keep the patch local") {
					t.Fatal(call.prompt)
				}
			} else if !strings.Contains(call.prompt, "single non-draft pull request against trunk") || !strings.Contains(call.prompt, call.branch) || !strings.Contains(call.prompt, "acme/nori") || strings.Contains(call.prompt, "docs/help.md") != (r.Mode == "merge") || strings.Contains(call.prompt, "Verify all alerts") {
				t.Fatal(call.prompt)
			}
			if len(x.Tickets) == 2 && (x.Tickets[1-idx].State != "draft" || !strings.Contains(x.Tickets[1-idx].Reason, "daily run limit")) {
				t.Fatal("run cap bypassed")
			}
		})
	}
}
