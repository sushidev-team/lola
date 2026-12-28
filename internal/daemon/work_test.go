package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/gitrepo"
	"github.com/sushidev-team/lola/internal/goalcheck"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/scm"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/usage"
	"github.com/sushidev-team/lola/internal/work"
)

func workRequest(d *Daemon, a work.Change) protocol.Response {
	b, _ := json.Marshal(a)
	return d.handle(context.Background(), protocol.Request{Cmd: "workChange", Args: b})
}
func workFixture(t *testing.T) (*Daemon, *fakeNative, func(work.Change) *work.Image) {
	t.Helper()
	nat := &fakeNative{}
	cfg := nativeTestConfig(nativePoll("nori"), nativePoll("donso"))
	cfg.Defaults.GlobalCap = 4
	d := newTestDaemon(t, cfg, &linear.Fake{}, nat)
	i := 0
	apply := func(a work.Change) *work.Image {
		t.Helper()
		i++
		if a.Request == "" {
			a.Request = fmt.Sprint(i)
		}
		if a.TicketID != "" && a.Rev == 0 {
			a.Rev = d.workStore.View().Ticket(a.TicketID).Rev
		}
		if r := workRequest(d, a); !r.OK {
			t.Fatal(a.Op, r.Error)
		}
		return d.workStore.View()
	}
	apply(work.Change{Op: "manager", Manager: work.Manager{Name: "Delivery", Projects: []string{"nori", "donso"}, Memory: "private instructions"}})
	return d, nat, apply
}
func fixtureTicket() work.Ticket {
	return work.Ticket{Title: "Fix retries", Manager: "manager-1", Projects: []string{"nori"}, Brief: "Retry edits", Criteria: "Preserve IDs", Agent: "codex"}
}

func TestWorkMultirepoPlanAndRecovery(t *testing.T) {
	d, nat, apply := workFixture(t)
	d.planSummarize = func(ctx context.Context, instruction, input string) (string, error) {
		if !strings.Contains(input, "both projects") {
			t.Error(input)
		}
		return `{"title":"Sync","criteria":"compatible","steps":[{"project":"nori","title":"Server","criteria":"idempotent","brief":"Add checks"},{"project":"donso","title":"Client","criteria":"retains IDs","brief":"Keep IDs"},{"project":"donso","title":"Verify","criteria":"both directions","brief":"Run integration tests","after":[1,2]}]}`, nil
	}
	apply(work.Change{Op: "plan", ManagerID: "manager-1", Text: "both projects"})
	pass := func() { d.workPass(context.Background()); d.wg.Wait() }
	pass()
	x := d.workStore.View()
	if len(x.Tickets) != 4 || len(nat.manualAgentCalls()) != 0 || x.Managers[0].Busy {
		t.Fatalf("expected 4 unstarted tickets: %+v", x)
	}
	start := work.Change{Op: "start", TicketID: "LOL-1", Rev: x.Tickets[0].Rev, Request: "same"}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if r := workRequest(d, start); !r.OK {
				t.Error(r.Error)
			}
		})
	}
	wg.Wait()
	pass()
	pass()
	if len(nat.manualAgentCalls()) != 2 {
		t.Fatal(nat.manualAgentCalls())
	}
	x = d.workStore.View()
	if !strings.Contains(x.Ticket("LOL-4").Reason, "LOL-2") {
		t.Fatal(x.Ticket("LOL-4"))
	}
	for _, id := range []string{"LOL-2", "LOL-3"} {
		worker, ok := d.sessions.Get(x.Ticket(id).Sessions[0])
		if !ok {
			t.Fatal("worker missing")
		}
		worker.PR = &scm.PR{HeadSHA: "candidate-" + id}
		d.sessions.Upsert(worker)
		apply(work.Change{Op: "review", TicketID: id, Text: "reviewed"})
		apply(work.Change{Op: "done", TicketID: id, Text: "checked in preview"})
	}
	pass()
	if len(nat.manualAgentCalls()) != 3 {
		t.Fatal(nat.manualAgentCalls())
	}
	reopened, err := work.Open(filepath.Join(d.home, "state", "work.json"))
	if err != nil {
		t.Fatal(err)
	}
	d.workStore = reopened
	pass()
	if len(nat.manualAgentCalls()) != 3 {
		t.Fatal("restart repeated a launch")
	}
	if r := workRequest(d, work.Change{Op: "done", Request: "too-early", TicketID: "LOL-1", Rev: reopened.View().Ticket("LOL-1").Rev, Text: "ok"}); r.OK {
		t.Error("accepted an unfinished plan")
	}
}

func TestWorkGatesAndMobile(t *testing.T) {
	d, nat, apply := workFixture(t)
	x := apply(work.Change{Op: "ticket", Ticket: fixtureTicket()})
	rev := x.Tickets[0].Rev
	apply(work.Change{Op: "start", TicketID: "LOL-1", Rev: rev})
	if r := workRequest(d, work.Change{Op: "start", TicketID: "LOL-1", Rev: rev, Request: "stale"}); r.OK {
		t.Error("stale revision succeeded")
	}
	release, ok := d.reserveSlots("nori", 4, noProjectCap, 4)
	if !ok {
		t.Fatal("capacity")
	}
	d.workPass(context.Background())
	release()
	if len(nat.manualAgentCalls()) != 0 {
		t.Fatal("cap bypassed")
	}
	apply(work.Change{Op: "pause", ManagerID: "manager-1", Rev: 1})
	d.workPass(context.Background())
	if len(nat.manualAgentCalls()) != 0 {
		t.Fatal("pause bypassed")
	}
	apply(work.Change{Op: "resume", ManagerID: "manager-1", Rev: 2})
	d.cfg.Projects[0].Path += "/different"
	d.workPass(context.Background())
	if len(nat.manualAgentCalls()) != 0 {
		t.Fatal("stale permission reused")
	}
	r := d.handleRemote(context.Background(), protocol.Request{Cmd: "work"})
	if !r.OK || strings.Contains(string(r.Data), "private instructions") || strings.Contains(string(r.Data), "Retry edits") {
		t.Fatal(string(r.Data), r.Error)
	}
	if d.handleRemote(context.Background(), protocol.Request{Cmd: "workChange"}).OK {
		t.Error("remote mutation permitted")
	}
}

func TestWorkBadProposalIsAtomic(t *testing.T) {
	d, nat, apply := workFixture(t)
	d.planSummarize = func(context.Context, string, string) (string, error) {
		return `{"title":"Try","steps":[{"project":"nori","title":"ok","brief":"a","criteria":"a"},{"project":"outsider","title":"no","brief":"b","criteria":"b"}]}`, nil
	}
	apply(work.Change{Op: "plan", ManagerID: "manager-1", Text: "test"})
	d.workPass(context.Background())
	d.wg.Wait()
	v := d.workStore.View()
	if len(v.Tickets) > 0 || v.Managers[0].Busy || v.Events[len(v.Events)-1].Kind != "error" || len(nat.manualAgentCalls()) != 0 {
		t.Fatal("invalid plan executed or partially retained", v)
	}
}

func TestWorkReadOnlyPreservesHistory(t *testing.T) {
	d, _, _ := workFixture(t)
	d.workReadOnly = true
	if r := workRequest(d, work.Change{Op: "ticket", Ticket: fixtureTicket(), Request: "edit"}); r.OK || !strings.Contains(r.Error, "read-only") {
		t.Fatalf("accepted edit %v", r)
	}
	if r := d.handle(context.Background(), protocol.Request{Cmd: "work"}); !r.OK || !strings.Contains(string(r.Data), "Delivery") {
		t.Fatalf("history unavailable: %v", r)
	}
}

func TestWorkAdoptedPaneBlocksDuplicateLaunch(t *testing.T) {
	for _, axis := range []state.AgentState{state.AgentShell, state.AgentOrphaned} {
		t.Run(string(axis), func(t *testing.T) {
			d, nat, apply := workFixture(t)
			apply(work.Change{Op: "ticket", Ticket: fixtureTicket()})
			apply(work.Change{Op: "start", TicketID: "LOL-1"})
			ctx := t.Context()
			c := d.workContext(ctx, false)
			const id = "lola-nori-open-lola-work-lol-1-1"
			err := d.workStore.Update(func(x *work.Image) error {
				return x.BeginLaunch("LOL-1", x.Ticket("LOL-1").Rev, work.Attempt{Ticket: "LOL-1", Project: "nori", Session: id, Branch: "lola-work/lol-1-1"}, c)
			})
			if err != nil {
				t.Fatal(err)
			}
			// The worktree and pane were created before the daemon lost its
			// session receipt. Adoption only knows this is a manual checkout.
			d.sessions.Upsert(session.Session{ID: id, Source: "native", Project: "nori", TmuxName: id, Manual: true, Agentless: true, AgentState: axis})
			c = d.workContext(ctx, false)
			if !c.Occupied[id] || c.Sessions[id].ID != "" {
				t.Fatal("unverified pane must occupy its ID but never become a coding session")
			}
			if err = d.workStore.Update(func(x *work.Image) error { return x.Recover(c) }); err != nil {
				t.Fatal(err)
			}
			v := apply(work.Change{Op: "fail", TicketID: "LOL-1", Text: "missing receipt"})
			for _, op := range []string{"retry", "reopen"} {
				r := workRequest(d, work.Change{Request: op, Op: op, TicketID: "LOL-1", Rev: v.Ticket("LOL-1").Rev})
				if r.OK || !strings.Contains(r.Error, "stop") {
					t.Fatalf("unexpected %s response: %v", op, r)
				}
			}
			d.workPass(ctx)
			d.wg.Wait()
			if len(nat.manualAgentCalls()) != 0 {
				t.Fatal("duplicate worker")
			}
			d.sessions.Delete(id)
			apply(work.Change{Op: "retry", TicketID: "LOL-1"})
		})
	}
}

func TestWorkProjectPresentationAndWorkerName(t *testing.T) {
	d, _, _ := workFixture(t)
	p := *d.cfg.ProjectByName("nori")
	before := workProject(d.cfg, p)
	p.Label, p.Group = "Backend", "Client"
	if workProject(d.cfg, p) != before {
		t.Fatal("presentation change invalidated grant")
	}
	p.Env = map[string]string{"ACTUAL_CHANGE": "true"}
	if workProject(d.cfg, p) == before {
		t.Fatal("launch settings must invalidate grant")
	}
	name := workSessionName("Test\n  changes\t" + strings.Repeat("ü", 150))
	if !strings.HasPrefix(name, "Test changes ") || len([]rune(name)) != 100 || validateSessionName(name) != nil {
		t.Fatalf("invalid worker name %q", name)
	}
}

func TestWorkUnsupportedManagerDefault(t *testing.T) {
	d, _, apply := workFixture(t)
	d.cfg.Defaults.Agent = "opencode"
	apply(work.Change{Op: "ticket", Ticket: fixtureTicket()})
	a := work.Change{Op: "chat", Request: "ask", ManagerID: "manager-1", Text: "Any blockers?"}
	if r := workRequest(d, a); r.OK || !strings.Contains(r.Error, "Claude or Codex") || len(d.workStore.View().Queue) > 0 {
		t.Fatalf("expected provider guidance, got %v", r)
	}
	m := *d.workStore.View().Manager(a.ManagerID)
	m.Agent = "codex"
	apply(work.Change{Op: "manager", Manager: m})
	apply(a)
}

func TestGoalReviewCredentialsExcludeLinearAgentAliases(t *testing.T) {
	d, _, _ := workFixture(t)
	d.cfg.Sandbox.UseAPIKey = true
	d.cfg.Sandbox.PassEnv = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "NORMAL"}
	d.cfg.LinearAgent.ClientSecretEnv = "ANTHROPIC_API_KEY"
	d.cfg.LinearAgent.WebhookSecretEnv = "OPENAI_API_KEY"
	if got := goalPassEnv(d.cfg); len(got) != 1 || got[0] != "NORMAL" {
		t.Fatalf("specialist credential aliases not filtered: %v", got)
	}
}

func TestWorkIntakeHoldsOrdinaryDispatch(t *testing.T) {
	p := labelPoll("p1")
	p.WorkManager = "manager-1"
	fake := &linear.Fake{Issues: []linear.Issue{testIssue("FE-1", 1, "2024-01-01T00:00:00Z")}}
	d := newTestDaemon(t, testConfig(p), fake, &fakeNative{})
	tick := func(dry bool) {
		res, err := d.tick(t.Context(), "p1", dry)
		if err != nil || findMatch(t, res, "FE-1").Action != "skipped" || len(d.sessions.Snapshot()) != 0 {
			t.Fatal(res, err)
		}
	}
	tick(false)
	if r := workRequest(d, work.Change{Op: "manager", Request: "setup", Manager: work.Manager{Name: "Inbox", Projects: []string{"p1"}}}); !r.OK {
		t.Fatal(r.Error)
	}
	tick(true)
	if len(d.workStore.View().Tickets) != 0 {
		t.Fatal("dry run wrote a ticket")
	}
	tick(false)
	tick(false)
	x := d.workStore.View()
	if len(x.Tickets) != 1 || x.Tickets[0].Link != "linear:uuid-FE-1" || len(x.Queue) != 0 || len(x.Grants) != 0 {
		t.Fatal(x.Tickets)
	}
}

func TestWorkLabelUsesOrdinaryDispatchOnlyWhenActive(t *testing.T) {
	p := labelPoll("p1")
	p.WorkManager = "manager-1"
	p.WorkAutoLabel = "allowed"
	is := testIssue("FE-1", 1, "2024-01-01T00:00:00Z")
	is.LabelIDs = append(is.LabelIDs, "allowed")
	fake := &linear.Fake{Issues: []linear.Issue{is}}
	d := newTestDaemon(t, testConfig(p), fake, &fakeNative{})
	if r := workRequest(d, work.Change{Op: "manager", Request: "setup", Manager: work.Manager{Name: "Inbox", Projects: []string{"p1"}}}); !r.OK {
		t.Fatal(r.Error)
	}
	for i, op := range []string{"pause", "resume"} {
		if r := workRequest(d, work.Change{Op: op, Request: op, ManagerID: p.WorkManager, Rev: i + 1}); !r.OK {
			t.Fatal(r.Error)
		}
		res, err := d.tick(t.Context(), "p1", false)
		if err != nil || len(d.sessions.Snapshot()) != i {
			t.Fatal(res, err)
		}
	}
	x := d.workStore.View()
	if len(x.Tickets) != 0 || x.Events[len(x.Events)-1].Session == "" {
		t.Fatal(x.Events)
	}
}

func TestWorkPinsBothRepositoriesBeforeEnqueue(t *testing.T) {
	d, _, apply := workFixture(t)
	for _, id := range []string{"nori", "donso"} {
		p := d.cfg.ProjectByName(id)
		p.Path, p.DefaultBranch = gitRepo(t), "main"
	}
	apply(work.Change{Op: "chat", ManagerID: "manager-1", Text: "Compare layouts", ContextProject: "nori", Files: ".", CompareProject: "donso", CompareFiles: "."})
}

func TestWorkSyncReviewedText(t *testing.T) {
	d, _, apply := workFixture(t)
	issue := linear.IssueDetail{TeamID: "team-1", ID: "abc", Identifier: "ENG-2", Title: "Original", Description: "old"}
	f := &linear.Fake{Details: []linear.IssueDetail{issue}}
	d.lin = f
	draft := fixtureTicket()
	draft.Link = "linear:abc"
	x := apply(work.Change{Op: "ticket", Ticket: draft})
	a := work.Change{Op: "sync", TicketID: "LOL-1", Rev: x.Tickets[0].Rev, Request: "sync1"}
	view, err := d.syncWork(t.Context(), a)
	if err != nil || view.Linear.Title != "Original" {
		t.Fatal(err, view)
	}
	a.Review, a.Direction = view.Review, "push"
	f.Details[0].Title = "changed"
	if _, err := d.syncWork(t.Context(), a); err == nil || f.Details[0].Title != "changed" {
		t.Fatal("overwrote concurrent edit")
	}
	f.Details[0] = issue
	if _, err := d.syncWork(t.Context(), a); err != nil || f.Details[0].Title != draft.Title {
		t.Fatal(err)
	}
	f.Details[0].Description = "remote change"
	a.Rev, a.Direction, a.Request = d.workStore.View().Tickets[0].Rev, "", "sync2"
	view, err = d.syncWork(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	a.Review, a.Direction = view.Review, "pull"
	if _, err := d.syncWork(t.Context(), a); err != nil || d.workStore.View().Tickets[0].Brief != "remote change" {
		t.Fatal(err)
	}
}

func TestWorkIntegratedCommits(t *testing.T) {
	d, _, apply := workFixture(t)
	repos := []string{"nori", "donso"}
	commits := map[string]string{}
	for _, id := range repos {
		dir := gitRepo(t)
		d.cfg.ProjectByName(id).Path = dir
		if err := os.WriteFile(filepath.Join(dir, "value"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		goalFixtureGit(t, dir, "add", "value")
		goalFixtureGit(t, dir, "commit", "-m", "fixture")
		h, err := (gitrepo.CodeReader{}).Head(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		commits[id] = h
	}
	ticket := fixtureTicket()
	ticket.Projects = repos
	apply(work.Change{Op: "workflow", Text: "parallel", Ticket: ticket})
	apply(work.Change{Op: "start", TicketID: "LOL-1"})
	for range 2 {
		d.workPass(t.Context())
		d.wg.Wait()
	}
	for _, v := range d.workStore.View().Children("LOL-1") {
		if len(v.Sessions) == 0 {
			t.Fatal(v)
		}
		s, _ := d.sessions.Get(v.Sessions[0])
		s.PR = &scm.PR{HeadSHA: ":" + commits[s.Project]}
		d.sessions.Upsert(s)
		apply(work.Change{Op: "review", TicketID: v.ID, Text: "review"})
		apply(work.Change{Op: "done", TicketID: v.ID, Text: "accept"})
	}
	a := work.Change{Op: "integration", TicketID: "LOL-1", Rev: d.workStore.View().Ticket("LOL-1").Rev, Request: "check", Image: "local@sha256:" + strings.Repeat("a", 64), Text: "test -d nori"}
	var mounted string
	runner := goalcheck.Runner{Run: func(ctx context.Context, bin string, args []string) (string, error) {
		for _, arg := range args {
			if strings.HasPrefix(arg, "type=bind,source=") {
				mounted = strings.TrimSuffix(strings.TrimPrefix(arg, "type=bind,source="), ",target=/workspace")
			}
		}
		for _, id := range repos {
			if b, err := os.ReadFile(filepath.Join(mounted, id, "value")); err != nil || string(b) != id {
				t.Fatal(err, id)
			}
		}
		return "ok", nil
	}}
	if err := d.checkWork(t.Context(), a, &runner); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mounted); !os.IsNotExist(err) {
		t.Fatal("workspace not removed")
	}
	x := d.workStore.View()
	if !strings.Contains(x.Events[len(x.Events)-1].Text, "Passed") || x.Ticket("LOL-1").State != "running" {
		t.Fatal("missing receipt or auto-accepted")
	}
}

func TestWorkBrainDisplayOnly(t *testing.T) {
	d, _, apply := workFixture(t)
	apply(work.Change{Op: "manager", Manager: work.Manager{ID: "lola", Name: "Lola", Projects: []string{"nori"}, Watch: true}})
	s := session.Session{ID: "worker", Project: "donso"}
	before := d.workStore.View()
	d.workBrainNote(s, "Blocked", "private")
	if d.workStore.View() != before {
		t.Fatal("out of scope summary")
	}
	s.Project = "nori"
	d.workBrainNote(s, "Blocked", "private")
	x := apply(work.Change{Op: "chat", ManagerID: "lola", Text: "What happened?"})
	if x.Events[len(x.Events)-2].Kind != "brain" || len(x.Public().Events) > 0 {
		t.Fatal("wrong summary visibility")
	}
	_, input, err := x.Prompt(x.Queue[0], d.workContext(t.Context(), false))
	if err != nil || strings.Contains(input, "private") {
		t.Fatal("summary in prompt", err)
	}
}

func TestWorkSpendAttributesOnlyLaunchedWorkers(t *testing.T) {
	d, _, apply := workFixture(t)
	snap := apply(work.Change{Op: "ticket", Ticket: fixtureTicket()})
	x := &work.Image{Snapshot: snap.Snapshot, Attempts: []work.Attempt{{Ticket: "LOL-1", Session: "retired"}}}
	now := time.Now()
	for _, id := range []string{"retired", "unrelated", helperSource} {
		d.spend.ledger.Set(now.Format(usage.DayFormat), id, usage.Entry{Totals: usage.Totals{CostUSD: 1.75}})
	}
	if got := d.workSpend(x, now)["manager-1"]; got != 1.75 {
		t.Fatal(got)
	}
	if got := d.workSpend(x, now.AddDate(0, 0, 1))["manager-1"]; got != 0 {
		t.Fatal(got)
	}
}

func TestWorkAvatarRetry(t *testing.T) {
	d, _, _ := workFixture(t)
	calls := 0
	d.planSummarize = func(context.Context, string, string) (string, error) {
		calls++
		if calls == 1 {
			return "private provider reply", nil
		}
		return `{"gear":{"prop":"book"},"frames":[[1]]}`, nil
	}
	req := work.Change{Op: "previewAvatar", Manager: work.Manager{Name: "Librarian"}}
	if r := workRequest(d, req); r.OK || r.Error != "The provider returned unreadable avatar data." {
		t.Fatalf("unexpected preview error: %v", r)
	}
	for range 2 {
		r := workRequest(d, req)
		scene := work.ParseAvatar(string(r.Data))
		if !r.OK || scene == nil || scene.Gear == nil || scene.Gear.Prop != "book" || calls != 2 {
			t.Fatalf("expected only successful preview to be cached: %v, calls %d", r, calls)
		}
	}
}

func TestWorkAvatar(t *testing.T) {
	d, _, apply := workFixture(t)
	calls := 0
	d.planSummarize = func(_ context.Context, _, input string) (string, error) {
		calls++
		if !strings.Contains(input, "Orchard") || !strings.Contains(input, "Cotton apron") || !strings.Contains(input, "Harvest") || strings.Contains(input, "private") {
			t.Error(input)
		}
		return `{"gear":{"outfit":"apron"},"layers":[["badge","#ffaa33","oval",20,0,28,12],{"fill":"#ffaa33","points":[0,-30,30,30,-30,30]}],"frames":[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}`, nil
	}
	save := func(m work.Manager) *work.Manager {
		return apply(work.Change{Op: "manager", Manager: m, CreateAvatar: true}).Manager(m.ID)
	}
	m := *d.workStore.View().Managers[0]
	m.Name = "Orchard"
	m.Instructions = "Harvest"
	m.AvatarBrief = "Cotton apron"
	before := d.workStore.View().Version
	preview := workRequest(d, work.Change{Op: "previewAvatar", Manager: m})
	scene := work.ParseAvatar(string(preview.Data))
	if !preview.OK || scene == nil || calls != 1 || before != d.workStore.View().Version {
		t.Fatalf("preview failed: %v", preview)
	}
	if scene.Gear == nil || scene.Gear.Outfit != "apron" || len(scene.Layers) != 1 || len(scene.Frames) != 3 {
		t.Fatalf("expected apron, valid layer and custom motion: %+v", scene)
	}
	if save(m).AvatarStatus != "queued" {
		t.Fatal("missing job")
	}
	d.workPass(t.Context())
	d.wg.Wait()
	m = *d.workStore.View().Manager(m.ID)
	if calls != 1 || !reflect.DeepEqual(m.Scene, scene) || save(m).Scene == nil {
		t.Fatal("missing cached scene")
	}
	m = *d.workStore.View().Manager(m.ID)
	m.AvatarVariant = "fresh"
	if next := save(m); next.Scene != nil || next.AvatarStatus != "queued" {
		t.Fatal("did not regenerate")
	}
	d.workPass(t.Context())
	d.wg.Wait()
	m = *d.workStore.View().Manager(m.ID)
	if calls != 2 || m.Scene == nil {
		t.Fatal("missing replacement")
	}
	m.Instructions = "Changed"
	if next := save(m); next.Scene != nil || next.AvatarStatus != "queued" {
		t.Fatal("stale scene")
	}
}
