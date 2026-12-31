package daemon

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/hubproto"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/scm"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/work"
)

func deliveryFixture(t *testing.T, mode string) (*Daemon, *fakeGitHub, session.Session) {
	t.Helper()
	return deliveryProjectFixture(t, mode, false)
}

func deliveryProjectFixture(t *testing.T, mode string, member bool) (*Daemon, *fakeGitHub, session.Session) {
	t.Helper()
	d, _, apply := workFixture(t)
	if member {
		workStackFixture(d)
	}
	d.listTmuxSessions = nil
	(&fakeReactSeams{}).install(d)
	p := d.cfg.ProjectByName("nori")
	p.DefaultBranch, p.Repo = "main", "acme/nori"
	project := workProject(d.cfg, *p)
	project.Commit = sha(1)
	apply(work.Change{Op: "ticket", Ticket: fixtureTicket()})
	branch := "lola-work/lol-1-1"
	id := runtime.ManualSessionID(p.Name, branch)
	if err := d.workStore.Update(func(x *work.Image) error {
		m, ticket := x.Managers[0], x.Tickets[0]
		m.Output, m.Destination = mode, work.WorkerDestination(project)
		m.Capabilities = &work.Capabilities{Dependabot: true}
		m.Dependabot, m.Routine, m.ReportTimes = true, "Patch", []string{"06:00"}
		m.DailyRuns, m.WorkerCap = 1, 1
		ticket.Delivery, ticket.Sessions, ticket.State, ticket.Agent = mode, []string{id}, "running", project.Agent
		x.Deliveries = map[string]work.Delivery{ticket.ID: {
			Ticket: ticket.ID, Manager: m.ID, Mode: mode, Rev: m.Rev, Project: project, Alerts: []string{"alert-1"}, Manifests: []string{"web/package.json"},
		}}
		x.Attempts = []work.Attempt{{Ticket: ticket.ID, Session: id, Branch: branch, Base: project.Commit, Agent: project.Agent, Project: p.Name, Result: "Worker started"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pr := greenPR(22, sha(2))
	pr.BaseSHA, pr.RepositoryHead, pr.ReviewDecision = project.Commit, branch, ""
	pr.SuccessfulCI, pr.ReviewKnown = []string{"tests"}, true
	pr.Checks = []scm.Check{{Name: "tests", Bucket: "pass"}}
	s := session.Session{ID: id, TmuxName: id, Worktree: t.TempDir(), Branch: branch, Project: p.Name, Repo: p.Repo,
		Kind: session.KindManual, Source: "native", Agent: "claude", WithoutLinear: true, PR: pr}
	s.SetAgentState(state.AgentIdle, "", time.Now())
	s.SetDelivery(state.DeriveDelivery(pr, ""), time.Now())
	d.sessions.Upsert(s)
	fresh := *pr
	gh := &fakeGitHub{prs: map[string]*scm.PR{branch: &fresh}, behind: map[string]int{}}
	gh.install(d)
	d.requiredChecks = func(context.Context, string, string) ([]string, error) { return []string{"tests"}, nil }
	d.verifyReviewHead = func(_ context.Context, dir, head string) error {
		if dir != s.Worktree || head != pr.HeadSHA {
			t.Fatal("wrong checkout or commit")
		}
		return nil
	}
	d.changedFiles = nil // no local overlap reads
	d.prModifiedFiles = func(_ context.Context, repo string, number int, base, head string) ([]string, error) {
		if repo != s.Repo || number != pr.Number || base != pr.BaseSHA || head != pr.HeadSHA {
			t.Fatal("wrong pull request or revisions")
		}
		return []string{"web/package.json", "web/yarn.lock"}, nil
	}
	d.prReadiness = func(_ context.Context, repo string, number int) (scm.PRReadiness, error) {
		if repo != p.Repo || number != pr.Number {
			t.Fatal("wrong pull request")
		}
		return scm.PRReadiness{Number: number, State: "OPEN", Head: pr.HeadSHA, Base: pr.BaseSHA, BaseRef: pr.BaseRef,
			ChecksHead: pr.HeadSHA, Checks: "pass", Mergeable: "MERGEABLE", MergeState: "CLEAN", Review: pr.ReviewDecision}, nil
	}
	return d, gh, s
}

func TestWorkDeliveryConfirmedBeforeCleanup(t *testing.T) {
	for _, name := range []string{"merge", "pr", "app merge", "app pr"} {
		t.Run(name, func(t *testing.T) {
			mode, member := strings.CutPrefix(name, "app ")
			d, gh, s := deliveryProjectFixture(t, mode, member)
			d.cfg.Reactions.Merged.Auto = true
			// A grant works with the general queue off. Turning it on must
			// never upgrade a PR-only grant, even after approval.
			d.cfg.MergeQueue.Enabled = mode == "pr"
			if mode == "pr" {
				s.PR.ReviewDecision = "APPROVED"
				gh.prs[s.Branch].ReviewDecision = "APPROVED"
				d.sessions.Upsert(s)
			}
			d.runMergeQueue(t.Context())
			x := d.workStore.View()
			if x.Tickets[0].State == "done" {
				t.Fatal("closed ticket before GitHub confirmation")
			}
			if mode == "merge" {
				if !slices.Equal(gh.merged(), []int{22}) || x.PendingMerge(s.ID) == "" {
					t.Fatal("expected pinned merge without a required reviewer", gh.merged(), x.Tickets[0].Reason)
				}
			} else if len(gh.merged()) != 0 || !strings.Contains(x.Tickets[0].Reason, "human review") {
				t.Fatal("PR-only work must wait for a human", gh.merged(), x.Tickets[0].Reason)
			}
			gh.prs[s.Branch].State = "MERGED"
			gh.prs[s.Branch].MergedAt = time.Now()
			d.deleteMergedRemoteBranch = func(context.Context, config.Project, string, string) error {
				x := d.workStore.View()
				if !x.DeliveryFinished(x.Tickets[0]) {
					t.Fatal("cleaned up before saving the receipt")
				}
				return nil
			}
			d.observeNative(t.Context())
			if _, ok := d.sessions.Get(s.ID); ok {
				t.Fatal("merged session was not cleaned up")
			}
			x = d.workStore.View()
			if !x.DeliveryFinished(x.Tickets[0]) || !strings.Contains(x.Tickets[0].Evidence, s.PR.HeadSHA) || x.PendingMerge(s.ID) != "" {
				t.Fatal("missing durable receipt", x.Tickets[0])
			}
			reopened, err := work.Open(filepath.Join(d.home, "state", "work.json"))
			if err != nil {
				t.Fatal(err)
			}
			d.workStore = reopened
			d.workPass(t.Context())
			x = d.workStore.View()
			if !x.DeliveryFinished(x.Tickets[0]) || !strings.Contains(x.Tickets[0].Evidence, s.PR.HeadSHA) {
				t.Fatal("lost the receipt after restart and cleanup", x.Tickets[0])
			}
			err = d.workStore.Update(func(x *work.Image) error {
				return x.Observe(work.Context{Now: time.Now(), Projects: map[string]work.Project{s.Project: workProject(d.cfg, *d.cfg.ProjectByName(s.Project))},
					Sessions: map[string]work.Session{s.ID: {ID: s.ID, Project: s.Project, Head: sha(3), Status: "changed"}}})
			})
			if err != nil && !errors.Is(err, work.Unchanged) || d.workStore.View().Tickets[0].State != "done" {
				t.Fatal("observation reopened merged work", err)
			}
		})
	}
}

func TestWorkDeliveryReasonsSurviveWorkPass(t *testing.T) {
	for _, tt := range []struct{ mode, reason string }{{"pr", "human review"}, {"merge", "successful CI"}} {
		t.Run(tt.mode, func(t *testing.T) {
			d, gh, s := deliveryFixture(t, tt.mode)
			s.PR.SuccessfulCI = nil
			d.sessions.Upsert(s)
			d.runMergeQueue(t.Context())
			d.workPass(t.Context())
			x := d.workStore.View()
			if x.Observed[s.ID] == "" || !strings.Contains(x.Tickets[0].Reason, tt.reason) {
				t.Fatal("generic observation replaced delivery message", x.Tickets[0], x.Observed)
			}
			if err := workRequest(d, work.Change{Op: "pause", ManagerID: x.Managers[0].ID, Rev: x.Managers[0].Rev, Request: "pause"}); !err.OK {
				t.Fatal(err.Error)
			}
			s.PR.SuccessfulCI = []string{"tests"}
			s.PR.ChecksState = "pass"
			s.SetAgentState(state.AgentWorking, "", time.Now())
			d.sessions.Upsert(s)
			d.workPass(t.Context())
			d.runMergeQueue(t.Context())
			ticket := d.workStore.View().Tickets[0]
			if len(gh.merged()) != 0 || ticket.Delivery != "" || !strings.Contains(ticket.Reason, "delivery stopped") {
				t.Fatal("revocation left obsolete permissions or reason", ticket)
			}
		})
	}
}

func TestWorkDeliveryPauseAfterSubmission(t *testing.T) {
	d, gh, s := deliveryFixture(t, "merge")
	d.cfg.Reactions.Merged.Auto = true
	d.runMergeQueue(t.Context())
	x := d.workStore.View()
	if x.PendingMerge(s.ID) == "" {
		t.Fatal("missing reservation")
	}
	if r := workRequest(d, work.Change{Op: "pause", ManagerID: x.Managers[0].ID, Rev: x.Managers[0].Rev, Request: "pause"}); !r.OK {
		t.Fatal(r.Error)
	}
	if _, ok := d.workDelivery(s); ok {
		t.Fatal("retained permission to merge")
	}
	d.workPass(t.Context())
	d.runMergeQueue(t.Context())
	if len(gh.merged()) != 1 || !strings.Contains(d.workStore.View().Tickets[0].Reason, "confirmation") {
		t.Fatal("lost pending merge or replayed it")
	}
	gh.prs[s.Branch].MergedAt = time.Now()
	d.observeNative(t.Context())
	x = d.workStore.View()
	if !x.DeliveryFinished(x.Tickets[0]) || x.PendingMerge(s.ID) != "" {
		t.Fatal("lost the receipt for a request submitted before the pause", x.Tickets[0])
	}
}

func TestWorkDeliveryKeepsCheckoutWhenReceiptUnavailable(t *testing.T) {
	d, gh, s := deliveryFixture(t, "pr")
	d.cfg.Reactions.Merged.Auto = true
	gh.prs[s.Branch].State = "MERGED"
	gh.prs[s.Branch].MergedAt = time.Now()
	d.workReadOnly = true
	d.observeNative(t.Context())
	if _, ok := d.sessions.Get(s.ID); !ok || d.workStore.View().Tickets[0].State == "done" {
		t.Fatal("lost the session without a durable receipt")
	}
	d.workReadOnly = false
	d.observeNative(t.Context())
	if _, ok := d.sessions.Get(s.ID); ok || d.workStore.View().Tickets[0].State != "done" {
		t.Fatal("did not reconcile the receipt before cleanup")
	}
}

func TestWorkDeliveryFailsClosed(t *testing.T) {
	for _, name := range []string{
		"no grant", "revoked", "changed project", "attempt mismatch", "ordinary worker", "team policy",
		"foreign branch", "fork", "review required", "changes requested", "unknown review", "draft", "stale",
		"no CI", "skipped CI", "required job skipped", "unknown rules", "Lola review", "wrong head", "new base", "missing required check", "checkout changed",
		"unresolved", "behind", "code changes", "file read failed", "unrelated package", "permission changed during lookup", "project changed during lookup", "agent active",
	} {
		t.Run(name, func(t *testing.T) {
			d, gh, s := deliveryFixture(t, "merge")
			d.cfg.MergeQueue.Enabled, d.cfg.MergeQueue.AllowNoChecks = true, true
			fresh := gh.prs[s.Branch]
			mutate := func(edit func(*work.Image)) {
				if err := d.workStore.Update(func(x *work.Image) error { edit(x); return nil }); err != nil {
					t.Fatal(err)
				}
			}
			switch name {
			case "no grant":
				mutate(func(x *work.Image) { x.Deliveries = nil })
			case "revoked":
				mutate(func(x *work.Image) { x.Managers[0].Rev++ })
			case "changed project":
				d.cfg.ProjectByName(s.Project).DefaultBranch = "other"
			case "attempt mismatch":
				mutate(func(x *work.Image) { x.Attempts[0].Branch = "lola-work/other" })
			case "ordinary worker":
				s.WithoutLinear = false
			case "team policy":
				d.cfg.MergeQueue.Enabled = false
				d.teamPolicy = teamPolicyState{applied: true, keys: []config.AppliedKey{{Key: hubproto.KeyMergeQueue, Value: "false"}}}
			case "foreign branch":
				s.Branch = "lola-work/other"
			case "fork":
				fresh.RepositoryHead = ""
			case "review required":
				fresh.ReviewDecision = "REVIEW_REQUIRED"
			case "changes requested":
				s.PR.ReviewDecision = "CHANGES_REQUESTED"
			case "unknown review":
				fresh.ReviewKnown = false
			case "draft":
				fresh.IsDraft = true
			case "stale":
				s.PRFetchFailures++
			case "no CI":
				fresh.ChecksState, fresh.Checks = "none", nil
			case "skipped CI":
				fresh.SuccessfulCI = nil
			case "required job skipped":
				fresh.SuccessfulCI = []string{"lint"}
			case "unknown rules":
				d.requiredChecks = func(context.Context, string, string) ([]string, error) { return nil, errors.New("unknown rules") }
			case "Lola review":
				p := claudeDesc()
				p.Status = true
				setProviders(d, p)
			case "wrong head":
				fresh.HeadSHA = sha(99)
			case "new base":
				fresh.BaseSHA = sha(99)
			case "missing required check":
				fresh.Checks = []scm.Check{{Name: "other", Bucket: "pass"}}
			case "checkout changed":
				calls := 0
				d.verifyReviewHead = func(context.Context, string, string) error {
					calls++
					if calls > 1 {
						return errors.New("dirty")
					}
					return nil
				}
			case "unresolved", "permission changed during lookup", "project changed during lookup":
				original := d.prReadiness
				d.prReadiness = func(ctx context.Context, repo string, n int) (scm.PRReadiness, error) {
					ready, err := original(ctx, repo, n)
					if name == "unresolved" {
						ready.Threads = []scm.ReviewThread{{ID: "open"}}
					} else if name == "project changed during lookup" {
						d.cfg.ProjectByName(s.Project).Repo = "other/nori"
					} else {
						mutate(func(x *work.Image) { x.Managers[0].Paused = true })
					}
					return ready, err
				}
			case "behind":
				gh.behind[s.PR.HeadSHA] = 1
			case "code changes":
				d.prModifiedFiles = func(context.Context, string, int, string, string) ([]string, error) {
					return []string{"web/package.json", "main.go"}, nil
				}
			case "file read failed":
				d.prModifiedFiles = func(context.Context, string, int, string, string) ([]string, error) {
					return []string{"web/package.json"}, errors.New("incomplete")
				}
			case "unrelated package":
				d.prModifiedFiles = func(context.Context, string, int, string, string) ([]string, error) {
					return []string{"web/package.json", "other/yarn.lock"}, nil
				}
			case "agent active":
				s.SetAgentState(state.AgentWorking, "", time.Now())
			}
			d.sessions.Upsert(s)
			d.runMergeQueue(t.Context())
			if name == "project changed during lookup" || name == "changed project" {
				d.runMergeQueue(t.Context())
				d.workPass(t.Context())
				if !strings.Contains(d.workStore.View().Tickets[0].Reason, "project and worker") {
					t.Fatal("missing project change warning", d.workStore.View().Tickets[0])
				}
			}
			if len(gh.merged()) != 0 || d.workStore.View().PendingMerge(s.ID) != "" {
				t.Fatal("unsafe automatic merge")
			}
		})
	}
}

func TestWorkDeliveryLostResponseIsNotReplayed(t *testing.T) {
	d, _, s := deliveryFixture(t, "merge")
	calls := 0
	d.mergePR = func(_ context.Context, repo string, number int, method, head string) error {
		calls++
		if d.workStore.View().PendingMerge(s.ID) == "" || repo != s.Repo || number != s.PR.Number || head != s.PR.HeadSHA || method != "squash" {
			t.Fatal("missing reservation or incorrect merge target")
		}
		return errors.New("reply lost")
	}
	d.runMergeQueue(t.Context())
	reopened, err := work.Open(filepath.Join(d.home, "state", "work.json"))
	if err != nil {
		t.Fatal(err)
	}
	d.workStore = reopened
	d.runMergeQueue(t.Context())
	if calls != 1 || reopened.View().PendingMerge(s.ID) == "" {
		t.Fatal("replayed a possibly completed merge")
	}
	s.PR.State, s.PR.HeadSHA, s.PR.MergedAt = "MERGED", sha(12), time.Now()
	s.SetDelivery(state.DeliveryMerged, time.Now())
	if d.recordWorkMerge(s) || reopened.View().Tickets[0].State == "done" {
		t.Fatal("accepted a receipt for a different revision")
	}
}

func TestWorkDeliverySharesRepositoryOrder(t *testing.T) {
	for _, tt := range []struct {
		name        string
		queue, held bool
		want        []int
	}{
		{"oldest eligible", true, false, []int{22}},
		{"held for review", true, true, []int{31}},
		{"general queue disabled", false, true, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, gh, s := deliveryFixture(t, "merge")
			d.cfg.MergeQueue.Enabled = tt.queue
			regular := reactSess("NORI-1", "approved", greenPR(31, sha(31)))
			regular.Project, regular.Repo = s.Project, s.Repo
			d.sessions.Upsert(regular)
			gh.prs[regular.Branch] = regular.PR
			if tt.held {
				d.prModifiedFiles = func(context.Context, string, int, string, string) ([]string, error) {
					return []string{"main.go"}, nil
				}
			}
			d.runMergeQueue(t.Context())
			if !slices.Equal(gh.merged(), tt.want) {
				t.Fatal("wrong repository action", gh.merged())
			}
		})
	}
}

func TestWorkDeliveryUsesNamedPermission(t *testing.T) {
	for _, paused := range []bool{false, true} {
		d, gh, _ := deliveryFixture(t, "merge")
		if err := d.workStore.Update(func(x *work.Image) error {
			m, id := x.Managers[0], x.Tickets[0].ID
			grant := x.Deliveries[id]
			grant.Report = "Security"
			x.Deliveries[id] = grant
			m.Automations = []work.Automation{{Name: grant.Report, Prompt: "Patch", Trigger: "daily", At: "06:00", Disabled: paused,
				Output: m.Output, Destination: m.Destination, Dependabot: true}}
			m.Output, m.Destination, m.Dependabot = "", work.Destination{}, false
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		d.runMergeQueue(t.Context())
		if (len(gh.merged()) == 0) != paused {
			t.Fatal("ignored named automation grant or pause", paused, gh.merged())
		}
	}
}

func ruleDeliveryFixture(t *testing.T, mode string) (*Daemon, *fakeGitHub, session.Session) {
	t.Helper()
	d, gh, s := deliveryFixture(t, mode)
	if err := d.workStore.Update(func(x *work.Image) error {
		m, ticket := x.Managers[0], x.Tickets[0]
		grant := x.Deliveries[ticket.ID]
		grant.Rule, grant.Alerts, grant.Manifests = "rule-1", nil, nil
		if mode == "merge" {
			grant.Files = []string{"docs/intro.md", "docs/guide.md"}
		}
		x.Deliveries[ticket.ID] = grant
		ticket.Labels = []string{"maintenance", "docs"}
		m.Dependabot, m.Capabilities, m.Routine, m.ReportTimes = false, &work.Capabilities{}, "", nil
		m.Output, m.Destination = "", work.Destination{}
		m.TicketRules = []work.TicketRule{{
			ID: grant.Rule, Enabled: true, Destination: work.WorkerDestination(grant.Project),
			Mode: mode, Labels: slices.Clone(ticket.Labels), Files: slices.Clone(grant.Files),
		}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return d, gh, s
}

func TestWorkDeliveryTicketRule(t *testing.T) {
	for _, tt := range []struct {
		name, mode string
		files      []string
	}{
		{"human review", "pr", nil},
		{"one allowed file", "merge", []string{"docs/intro.md"}},
		{"all allowed files", "merge", []string{"docs/guide.md", "docs/intro.md"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, gh, s := ruleDeliveryFixture(t, tt.mode)
			d.cfg.MergeQueue.Enabled = tt.mode == "pr"
			if tt.mode == "pr" {
				s.PR.ReviewDecision, gh.prs[s.Branch].ReviewDecision = "APPROVED", "APPROVED"
				d.sessions.Upsert(s)
			}
			d.prModifiedFiles = func(context.Context, string, int, string, string) ([]string, error) {
				if tt.mode == "pr" {
					t.Fatal("PR-only rule reached automatic merge validation")
				}
				return tt.files, nil
			}
			d.runMergeQueue(t.Context())
			x := d.workStore.View()
			if tt.mode == "pr" {
				if len(gh.merged()) != 0 || x.PendingMerge(s.ID) != "" || !strings.Contains(x.Tickets[0].Reason, "human review") {
					t.Fatal("PR-only rule did not wait for review", gh.merged(), x.Tickets[0])
				}
			} else if !slices.Equal(gh.merged(), []int{s.PR.Number}) || x.PendingMerge(s.ID) == "" {
				t.Fatal("missing merge for authorized file set", gh.merged(), x.Tickets[0])
			}
			gh.prs[s.Branch].State, gh.prs[s.Branch].MergedAt = "MERGED", time.Now()
			d.observeNative(t.Context())
			x = d.workStore.View()
			if !x.DeliveryFinished(x.Tickets[0]) || x.PendingMerge(s.ID) != "" {
				t.Fatal("missing ticket rule receipt", x.Tickets[0])
			}
		})
	}
}

func TestWorkDeliveryTicketRuleFailsClosed(t *testing.T) {
	for _, name := range []string{"empty diff", "another directory", "additional file", "case mismatch", "traversal", "duplicate", "unverified diff", "unknown review", "no CI", "rule disabled", "missing label", "permission changed during lookup"} {
		t.Run(name, func(t *testing.T) {
			d, gh, s := ruleDeliveryFixture(t, "merge")
			d.cfg.MergeQueue.Enabled, d.cfg.MergeQueue.AllowNoChecks = true, true
			files := []string{"docs/intro.md"}
			var readErr error
			switch name {
			case "empty diff":
				files = nil
			case "another directory":
				files = []string{"other/intro.md"}
			case "additional file":
				files = append(files, "docs/intro.md.bak")
			case "case mismatch":
				files = []string{"docs/Intro.md"}
			case "traversal":
				files = []string{"docs/../docs/intro.md"}
			case "duplicate":
				files = append(files, files[0])
			case "unverified diff":
				readErr = errors.New("incomplete or non-modification diff")
			case "unknown review":
				gh.prs[s.Branch].ReviewKnown = false
			case "no CI":
				gh.prs[s.Branch].SuccessfulCI = nil
			case "rule disabled", "missing label":
				if err := d.workStore.Update(func(x *work.Image) error {
					if name == "rule disabled" {
						x.Managers[0].TicketRules[0].Enabled = false
					} else {
						x.Tickets[0].Labels = []string{"docs"}
					}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			case "permission changed during lookup":
				read := d.prReadiness
				d.prReadiness = func(ctx context.Context, repo string, number int) (scm.PRReadiness, error) {
					if err := d.workStore.Update(func(x *work.Image) error {
						id := x.Tickets[0].ID
						g := x.Deliveries[id]
						g.Files = []string{"docs/guide.md"}
						x.Managers[0].TicketRules[0].Files = slices.Clone(g.Files)
						x.Deliveries[id] = g
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					return read(ctx, repo, number)
				}
			}
			d.prModifiedFiles = func(context.Context, string, int, string, string) ([]string, error) { return files, readErr }
			d.runMergeQueue(t.Context())
			if len(gh.merged()) != 0 || d.workStore.View().PendingMerge(s.ID) != "" {
				t.Fatal("unsafe ticket rule merge")
			}
		})
	}
}

func TestWorkDeliveryRejectsMixedScopes(t *testing.T) {
	files := []string{"web/package.json"}
	alerts := []string{"alert-1"}
	for _, g := range []work.Delivery{
		{Mode: "merge", Rule: "rule-1"},
		{Mode: "merge", Rule: "rule-1", Files: []string{"docs/*"}},
		{Mode: "pr", Rule: "rule-1", Files: files},
		{Mode: "merge", Rule: "rule-1", Files: files, Report: "weekly"},
		{Mode: "merge", Rule: "rule-1", Files: files, Alerts: alerts},
		{Mode: "merge", Rule: "rule-1", Files: files, Manifests: files},
		{Mode: "merge", Files: files, Alerts: alerts, Manifests: files},
		{Mode: "merge", Files: files},
		{Mode: "pr", Rule: "rule-1", Alerts: alerts, Manifests: files},
	} {
		if validWorkDeliveryScope(g) {
			t.Fatalf("accepted conflicting grant %+v", g)
		}
	}
}

func TestDependencyFilesOnly(t *testing.T) {
	if !dependencyFilesOnly([]string{"go.mod", "go.sum", "server/composer.lock", "client/pnpm-lock.yaml", "client/package.json"}, []string{"go.mod", "server/composer.lock", "client/pnpm-lock.yaml"}) {
		t.Fatal("rejected recognized manifests and lockfiles")
	}
	for _, files := range [][]string{nil, {"/package.json"}, {"../go.mod"}, {".github/package.json"}, {"app/../go.sum"}, {"evil.sh"}, {"pkg/package-lock.json", "README.md"}} {
		if dependencyFilesOnly(files, files) {
			t.Fatal("accepted unexpected paths", files)
		}
	}
	for _, files := range [][]string{{"web/package.json"}, {"web/yarn.lock", "web/pnpm-lock.yaml"}, {"web/yarn.lock", "other/package.json"}, {"web/yarn.lock", "web/go.sum"}} {
		if dependencyFilesOnly(files, []string{"web/yarn.lock"}) {
			t.Fatal("accepted unrelated files", files)
		}
	}
}
