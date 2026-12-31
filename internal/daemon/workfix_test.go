package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/hub"
	"github.com/sushidev-team/lola/internal/work"
)

func workAlertJSON(number int, severity, file, fixed string) string {
	return fmt.Sprintf(`{"number":%d,"state":"open","dependency":{"manifest_path":%q,"package":{"ecosystem":"npm","name":"dep-%d"}},"security_advisory":{"ghsa_id":"GHSA-2c2p-3r4m-9p3q","severity":%q,"summary":"UNTRUSTED DESCRIPTION"},"security_vulnerability":{"vulnerable_version_range":"< 2.0.0","first_patched_version":{"identifier":%q}}}`, number, file, number, severity, fixed)
}

func workStackFixture(d *Daemon) {
	d.cfg.Projects = append(d.cfg.Projects, config.Project{Name: "suite", Kind: config.ProjectKindStack, DefaultBranch: "main"})
	for _, id := range []string{"nori", "donso"} {
		d.cfg.ProjectByName(id).Stack = "suite"
	}
}

func TestWorkWorkerRefusesStackParent(t *testing.T) {
	d, _, _ := workFixture(t)
	workStackFixture(d)
	if r := workRequest(d, work.Change{Op: "previewWorker", Task: work.Task{Project: "suite"}}); r.OK {
		t.Fatal("stack parent offered as a worker project")
	}
}

func TestWorkAutomationToWorker(t *testing.T) {
	for _, tc := range []string{"worker", "pr", "merge", "manual", "pause", "duplicate", "no patch", "malformed", "scope changed", "bad base", "wrong target", "unknown alerts", "named", "app pr", "app merge"} {
		t.Run(tc, func(t *testing.T) {
			d, nat, apply := workFixture(t)
			member := tc == "app pr" || tc == "app merge"
			if member {
				workStackFixture(d)
			}
			p := d.cfg.ProjectByName("nori")
			p.Repo = "acme/nori"
			p.DefaultBranch = "main"
			p.Path = t.TempDir()
			m := *d.workStore.View().Managers[0]
			m.Capabilities = &work.Capabilities{Dependabot: true}
			m.Interval, m.DailyRuns, m.WorkerCap, m.Routine = 15, 4, 1, "Review dependency updates"
			m.Output, m.Dependabot = "merge", true
			if tc == "worker" || tc == "wrong target" {
				m.Output, m.Dependabot = "worker", false
			}
			if member {
				m.Projects = []string{"nori"}
			}
			if tc == "pr" || tc == "app pr" {
				m.Output = "pr"
			}
			preview := workRequest(d, work.Change{Op: "previewWorker", Task: work.Task{Project: p.Name}})
			var target struct {
				Destination work.Destination
				Repo        string
			}
			if !preview.OK || json.Unmarshal(preview.Data, &target) != nil || target.Repo != p.Repo || target.Destination != work.WorkerDestination(workProject(d.cfg, *p)) {
				t.Fatal("wrong preview", preview.Error, target)
			}
			m.Destination = target.Destination
			if tc == "named" {
				m.Automations = []work.Automation{{Name: "Patch", Trigger: "interval", Interval: 15, Dependabot: true, Prompt: m.Routine, Output: m.Output, Destination: m.Destination}}
				m.Output, m.Destination, m.Interval, m.Dependabot = "", work.Destination{}, 0, false
			}
			m = *apply(work.Change{Op: "saveManager", Manager: m}).Managers[0]
			d.workAlertGh = func(_ context.Context, args ...string) ([]byte, error) {
				if !slices.Equal(args, []string{"api", "repos/acme/nori/dependabot/alerts?state=open&per_page=100", "--paginate"}) {
					t.Error(args)
				}
				if tc == "unknown alerts" {
					return nil, errors.New("private token in error")
				}
				if tc == "malformed" {
					return []byte("[] [invalid"), nil
				}
				fixed := "2.0.0"
				if tc == "no patch" {
					fixed = ""
				}
				return []byte("[" + workAlertJSON(4, "medium", "web/package.json", "3.0.0") + "," + workAlertJSON(5, "critical", "../other/package.json", "3.0.0") + "] [" + workAlertJSON(1, "high", "web/package.json", fixed) + "," + workAlertJSON(2, "critical", "web/package.json", "") + "]"), nil
			}
			d.workBaseCommit = func(_ context.Context, dir, branch string) (string, error) {
				if dir != p.Path || branch != "main" {
					t.Error("wrong base")
				}
				if tc == "bad base" {
					return "", errors.New("missing branch")
				}
				return sha(1), nil
			}
			d.planSummarize = func(_ context.Context, instruction, input string) (string, error) {
				if tc == "worker" || tc == "wrong target" {
					if !strings.Contains(instruction, "Only suggest tasks for repository nori.") {
						t.Error(instruction)
					}
					name := "nori"
					if tc == "wrong target" {
						name = "donso"
					}
					return fmt.Sprintf(`{"summary":"Check the release","proposals":[{"project":%q,"title":"Review update","brief":"Verify compatibility","criteria":"Green tests","evidence":"Release notes"}]}`, name), nil
				}
				if !strings.Contains(input, "4 open alerts") || strings.Contains(input, "UNTRUSTED") {
					t.Error("alert projection", input)
				}
				if tc == "scope changed" {
					p.Repo = "acme/changed"
				}
				return "MODEL TEXT should only appear in the report.", nil
			}
			schedule := func(after time.Duration) {
				c := d.workContext(t.Context(), false)
				c.Now = c.Now.Add(after)
				if err := d.workStore.Update(func(x *work.Image) error { return x.Schedule(x.Manager(m.ID), c) }); err != nil {
					t.Fatal(err)
				}
				if len(d.workStore.View().Queue) != 1 {
					t.Fatal("not scheduled")
				}
			}
			if tc == "manual" {
				apply(work.Change{Op: "run", ManagerID: m.ID, Rev: m.Rev})
			} else {
				schedule(16 * time.Minute)
			}
			// Start the manager turn in isolation so the launch can be inspected
			// before the next Work pass processes the new queue.
			d.startTurn(t.Context(), d.workStore.View().Queue[0], d.workContext(t.Context(), false))
			d.wg.Wait()
			x := d.workStore.View()
			if strings.Contains(fmt.Sprint(x.Events), "private token") {
				t.Fatal("forwarded diagnostic")
			}
			switch tc {
			case "manual":
				if len(x.Tickets) != 0 || len(x.Proposals) != 0 || !strings.Contains(x.Events[len(x.Events)-1].Text, "Preview · nori") || len(x.Deliveries) != 0 || len(x.Grants) != 0 {
					t.Fatal("unsafe or empty preview", x.Events)
				}
				schedule(16 * time.Minute)
				d.startTurn(t.Context(), d.workStore.View().Queue[0], d.workContext(t.Context(), false))
				d.wg.Wait()
				x = d.workStore.View()
			case "no patch", "bad base", "unknown alerts", "scope changed", "wrong target", "malformed":
				if len(x.Tickets) != 0 || len(x.Proposals) != 0 || len(x.Grants) != 0 || len(x.Deliveries) != 0 {
					t.Fatal("created work without permission", x.Events)
				}
				if tc != "no patch" && x.Events[len(x.Events)-1].Kind != "error" {
					t.Fatal(x.Events)
				}
				return
			}
			if len(x.Tickets) != 1 || x.Tickets[0].State != "ready" || len(x.Proposals) != 0 || len(x.Deliveries) != 1 || len(x.Grants) != 1 {
				t.Fatalf("expected queued work: %+v", x.Events)
			}
			ticket := x.Tickets[0]
			if tc == "pause" {
				y := apply(work.Change{Op: "pause", ManagerID: m.ID, Rev: m.Rev})
				if len(y.Deliveries) != 0 || len(y.Grants) != 0 || y.Tickets[0].State != "draft" {
					t.Fatal("pause did not revoke queued work")
				}
				return
			}
			if tc == "duplicate" {
				schedule(32 * time.Minute)
				d.startTurn(t.Context(), d.workStore.View().Queue[0], d.workContext(t.Context(), false))
				d.wg.Wait()
				if len(d.workStore.View().Tickets) != 1 {
					t.Fatal("duplicated repeated advisory")
				}
			}
			d.workPass(t.Context())
			d.wg.Wait()
			calls := nat.manualAgentCalls()
			if len(calls) != 1 || calls[0].project != "nori" || calls[0].base != sha(1) {
				t.Fatalf("unexpected launch: %+v %v", calls, d.workStore.View().Tickets[0])
			}
			prompt := calls[0].prompt
			if !slices.ContainsFunc(d.workStore.View().Events, func(e work.Event) bool {
				return e.Ticket == ticket.ID && e.Session == calls[0].id && e.LaunchMode == ticket.Delivery
			}) {
				t.Fatal("missing delivery mode on worker launch", ticket.Delivery)
			}
			if tc == "worker" {
				if !strings.Contains(prompt, "Keep the patch local") || ticket.Delivery != "worker" {
					t.Fatal(prompt)
				}
				return
			}
			if !strings.Contains(prompt, "single non-draft pull request") || !strings.Contains(prompt, "dep-1") || strings.Contains(prompt, "UNTRUSTED") || strings.Contains(prompt, "MODEL TEXT") || strings.Contains(prompt, "dep-4") || strings.Contains(prompt, "dep-2") || strings.Contains(prompt, "dep-5") {
				t.Fatal(prompt)
			}
			s, ok := d.sessions.Get(calls[0].id)
			if !ok {
				t.Fatal("worker missing")
			}
			// The fake native client omits the marker that runtime.WithoutLinear
			// supplies in production (verified in internal/runtime).
			s.WithoutLinear = true
			grant, ok := d.workDelivery(s)
			if !ok || grant.Ticket != ticket.ID || len(grant.Alerts) != 1 || !slices.Equal(grant.Manifests, []string{"web/package.json"}) || (tc == "named" && grant.Report != "Patch") {
				t.Fatal("no scoped delivery", grant, d.workStore.View().Attempts)
			}
			if member {
				if grant.Project.Stack != "suite" || grant.Mode != m.Output || m.Allows(workProject(d.cfg, *d.cfg.ProjectByName("donso"))) {
					t.Fatal("delivery did not stay scoped to the selected app", grant)
				}
				stack := s
				stack.Stack = true
				if _, ok := d.workDelivery(stack); ok {
					t.Fatal("a stack session inherited a single app's permission")
				}
				p.Stack = ""
				if _, ok := d.workDelivery(s); ok {
					t.Fatal("a change in stack membership retained publication permission")
				}
				p.Stack = "suite"
			}
			apply(work.Change{Op: "cancel", TicketID: ticket.ID})
			if _, ok := d.workDelivery(s); ok {
				t.Fatal("cancel retained publication grant")
			}
		})
	}
}

func TestDependencyPatchSelection(t *testing.T) {
	x := &work.Image{}
	gh := hub.Collector{Gh: func(context.Context, ...string) ([]byte, error) {
		rows := []string{}
		for i := range 10 {
			rows = append(rows, workAlertJSON(i+1, "medium", "package-lock.json", "2.0.0"))
		}
		rows = append(rows, workAlertJSON(11, "critical", "package.json", "2.0.0"))
		return []byte("[" + strings.Join(rows, ",") + "]"), nil
	}}
	rows, err := gh.OpenAdvisories(t.Context(), "acme/pkg")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := prepareDependencyPatch(x, "pkg", "", rows)
	if len(p.Alerts) != 1 || p.Priority != 2 || !strings.Contains(p.Task.Brief, "#11 ") {
		t.Fatal(p)
	}
	p, _ = prepareDependencyPatch(x, "pkg", "moderate", rows)
	if len(p.Alerts) != 6 || !strings.Contains(p.Note, "5 more") {
		t.Fatal(p)
	}
}
