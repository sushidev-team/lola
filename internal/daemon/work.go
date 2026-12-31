package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/brain"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/gitrepo"
	"github.com/sushidev-team/lola/internal/goalcheck"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/research"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/usage"
	"github.com/sushidev-team/lola/internal/work"
)

func (d *Daemon) handleWork(ctx context.Context, req protocol.Request) protocol.Response {
	if d.workStore == nil {
		return protocol.Response{Error: "Work store unavailable. Check the daemon log."}
	}
	if isRemoteCall(ctx) {
		if req.Cmd != "work" {
			return protocol.Response{Error: "Work changes require the desktop"}
		}
		return dataResponse(d.workStore.View().Public())
	}
	if req.Cmd == "workChange" {
		if d.workReadOnly {
			return protocol.Response{Error: "Work is read-only. Check LOLA_WORK_READ_ONLY on the daemon host."}
		}
		var a work.Change
		if len(req.Args) > 128<<10 || json.Unmarshal(req.Args, &a) != nil {
			return protocol.Response{Error: "invalid Work action"}
		}
		if a.Op == "previewAvatar" {
			m := a.Manager
			m.Name = strings.TrimSpace(m.Name)
			if m.Name == "" || len(m.Name) > 400 || len(m.Instructions) > 16000 || len(m.AvatarBrief) > 2000 || len(m.AvatarVariant) > 64 || (m.Agent != "" && m.Agent != "claude" && m.Agent != "codex") {
				return protocol.Response{Error: "Invalid avatar request"}
			}
			turn, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			scene, err := d.drawAvatar(turn, &m)
			if err != nil {
				return protocol.Response{Error: err.Error()}
			}
			return dataResponse(scene)
		}
		if a.Op == "dismissProposal" && a.Issue != "" {
			if _, loaded := d.workPublishing.LoadOrStore(a.ProposalID, true); loaded {
				return protocol.Response{Error: "wait for Linear creation to finish"}
			}
			defer d.workPublishing.Delete(a.ProposalID)
		}
		if a.Op == "previewWorker" {
			return d.previewWorker(a.Task.Project)
		}
		if a.Op == "previewDestination" {
			return d.previewDestination(ctx, a.Task.Project)
		}
		if a.Op == "previewProposal" || a.Op == "publishProposal" {
			return d.linearProposal(ctx, a, nil)
		}
		if a.Op == "sync" {
			v, err := d.syncWork(ctx, a)
			if err != nil {
				return protocol.Response{Error: err.Error()}
			}
			return dataResponse(v)
		}
		if a.Op == "integration" {
			if err := d.checkWork(ctx, a, &goalcheck.Runner{}); err != nil {
				return protocol.Response{Error: err.Error()}
			}
			return dataResponse(d.workStore.View().Snapshot)
		}
		if a.Op == "releaseGoal" {
			return d.releaseWorkGoal(a)
		}
		c := d.workContext(ctx, a.Op == "done" || a.Op == "review")
		if a.Op == "saveManagerRules" && !d.workStore.View().Replayed(a) {
			for _, r := range a.Manager.TicketRules {
				if r.Enabled {
					if err := d.ruleProject(r, c.Projects[r.Destination.Repository], false); err != nil {
						return protocol.Response{Error: err.Error()}
					}
				}
			}
		}
		if err := d.pinManagerContext(ctx, a, &c); err != nil {
			return protocol.Response{Error: err.Error()}
		}
		if d.realNative && a.Op == "startTickets" && len(a.Tickets) <= 4 {
			for _, ref := range a.Tickets {
				if err := d.pinWork(ctx, work.Change{Request: a.Request, TicketID: ref.ID, Rev: ref.Rev}, c); err != nil {
					return protocol.Response{Error: err.Error()}
				}
			}
		}
		if d.realNative && (a.Op == "start" || a.Op == "retry") {
			if err := d.pinWork(ctx, a, c); err != nil {
				return protocol.Response{Error: err.Error()}
			}
		}
		if a.Op == "done" && d.goals != nil {
			if t := d.workStore.View().Ticket(a.TicketID); t != nil && strings.HasPrefix(t.Link, "goal:") {
				id := strings.TrimPrefix(t.Link, "goal:")
				g, ok := d.goals.Get(id)
				c.AcceptedGoals = map[string]bool{id: ok && g.State == "accepted"}
			}
		}
		d.workDeliveryMu.Lock()
		err := d.workStore.Update(func(x *work.Image) error { return x.Apply(a, c) })
		d.workDeliveryMu.Unlock()
		if err != nil && !errors.Is(err, work.Unchanged) {
			return protocol.Response{Error: err.Error()}
		}
		if err == nil && (a.Op == "pause" || a.Op == "removeManager") {
			if stop, ok := d.workTurns.Load(a.ManagerID); ok {
				stop.(context.CancelFunc)()
			}
		}
		d.wakeWork()
	}
	return dataResponse(d.workStore.View().Snapshot)
}

func (d *Daemon) pinWork(ctx context.Context, a work.Change, c work.Context) error {
	snap := d.workStore.View()
	t := snap.Ticket(a.TicketID)
	if t == nil || t.Rev != a.Rev || snap.Requests[a.Request] != "" {
		return nil
	}
	tasks := snap.Children(t.ID)
	if len(tasks) == 0 {
		tasks = []*work.Ticket{t}
	}
	read, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for _, v := range tasks {
		if len(v.Projects) != 1 || (v.State != "draft" && v.State != "failed") {
			continue
		}
		id := v.Projects[0]
		project := c.Projects[id]
		if project.Commit != "" || project.IsStack || !snap.Manager(v.Manager).Allows(project) {
			continue
		}
		d.mu.Lock()
		p := d.cfg.ProjectByName(id)
		dir := ""
		if p != nil && workProject(d.cfg, *p) == project {
			dir = p.Path
		}
		d.mu.Unlock()
		if dir == "" {
			return fmt.Errorf("check the checkout for %s", id)
		}
		sha, err := (gitrepo.CodeReader{}).BranchCommit(read, dir, project.Base)
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		project.Commit = sha
		c.Projects[id] = project
	}
	return nil
}

func (d *Daemon) wakeWork() {
	select {
	case d.workWake <- struct{}{}:
	default:
	}
}

// Fingerprint the effective launch settings. Persist only the digest, never
// environment, hooks or repository paths, with a ticket's execution grant.
func workProject(cfg *config.Config, p config.Project) work.Project {
	p.Group, p.Label = "", "" // Sidebar presentation is independent of launch authorization.
	b, _ := json.Marshal([]any{p, cfg.Sandbox, cfg.AgentForProject(p.Name)})
	return work.Project{ID: p.Name, Stack: p.Stack, IsStack: p.IsStack(), Agent: cfg.AgentForProject(p.Name), Fingerprint: fmt.Sprintf("%x", sha256.Sum256(b)), Base: p.DefaultBranch}
}

func (d *Daemon) workContext(ctx context.Context, heads bool) work.Context {
	c := work.Context{Occupied: map[string]bool{}, Now: time.Now(), Projects: map[string]work.Project{}, Sessions: map[string]work.Session{}}
	d.mu.Lock()
	c.DefaultAgent = d.cfg.AgentForProject("")
	for _, p := range d.cfg.Projects {
		c.Projects[p.Name] = workProject(d.cfg, p)
	}
	d.mu.Unlock()
	var check = map[string]bool{}
	if heads {
		for _, t := range d.workStore.View().Tickets {
			if len(t.Sessions) > 0 && (t.State == "review" || t.State == "done" || t.State == "running" || t.State == "blocked") {
				check[t.Sessions[len(t.Sessions)-1]] = true
			}
		}
	}
	read, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	for _, s := range d.sessions.Snapshot() {
		if s.Source != "native" || s.Location == runtime.LocationSSH {
			continue
		}
		s.EnsureAxes()
		// Adoption can identify a surviving manual tmux session before it
		// knows which agent was running. Never start a second worker over it.
		if s.AgentState != state.AgentDead && s.AgentState != state.AgentExited {
			c.Occupied[s.ID] = true
		}
		if s.IsAgentless() || s.GoalManaged() || s.AgentState == state.AgentOrphaned {
			continue
		}
		ws := work.Session{ID: s.ID, Issue: s.IssueUUID, Project: s.Project, Status: string(s.AgentState) + " · " + string(s.Delivery), Live: s.AgentState != state.AgentDead && s.AgentState != state.AgentExited && s.AgentState != state.AgentOrphaned, Attention: state.Attention(s.AgentState, s.Delivery)}
		ws.HoldsSlot = state.HoldsSlot(s.AgentState, s.Delivery)
		if s.PR != nil {
			if s.Delivery == state.DeliveryCIFailed {
				ws.CIFailure = fmt.Sprintf("%d:%s", s.PR.Number, s.PR.HeadSHA)
			}
			ws.PR = s.PR.URL
			major, blockers := 0, 0
			for _, r := range s.ReviewTallies {
				if r.PR == s.PR.Number {
					major += r.Major
					blockers += r.Blocker
				}
			}
			if major+blockers > 0 {
				ws.Progress += fmt.Sprintf(" review reports: %d blockers, %d major", blockers, major)
			}
			ws.Head = s.PR.HeadSHA
			ws.Status += fmt.Sprintf(" · PR #%d · checks %s · %s", s.PR.Number, s.PR.ChecksState, s.PR.HeadSHA)
		}
		if check[s.ID] && d.realNative && s.Worktree != "" {
			if h, err := (gitrepo.CodeReader{}).Head(read, s.Worktree); err == nil {
				ws.Head += ":" + h
			} else {
				ws.Head = ""
			}
		}
		if pct, _, ok := s.Board.Percent(); ok {
			ws.Progress += fmt.Sprintf(" reported progress %d%%", pct)
		}
		if s.Board.Phase != "" {
			ws.Progress += " phase " + string(s.Board.Phase)
		}
		if s.Board.Blocked != "" {
			ws.Progress += " worker reports a blocker"
		}
		c.Sessions[s.ID] = ws
	}
	return c
}

func (d *Daemon) workLoop(ctx context.Context) {
	defer d.wg.Done()
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	recovery := d.workContext(ctx, false)
	if err := d.workStore.Update(func(x *work.Image) error { return x.Recover(recovery) }); err != nil && !errors.Is(err, work.Unchanged) {
		d.logf("", "Work recovery stopped: %v", err)
		return
	}
	for ctx.Err() == nil {
		d.workPass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-d.workWake:
		}
	}
}

func (d *Daemon) workPass(ctx context.Context) {
	snap := d.workStore.View()
	if len(snap.Managers) == 0 {
		return
	}
	c := d.workContext(ctx, true)
	// Quiet checks are local. No model or GitHub request is made by this pass.
	observe := snap.WatchChanged(c)
	for _, t := range snap.Tickets {
		if snap.DeliveryFinished(t) || len(t.Sessions) == 0 || t.State == "draft" || t.State == "cancelled" || t.State == "failed" || t.State == "ready" {
			continue
		}
		id := t.Sessions[len(t.Sessions)-1]
		if _, starting := d.workActive.Load(id); starting {
			continue
		}
		s := c.Sessions[id]
		if s.Status != snap.Observed[id] || s.ID == "" && t.State == "running" || s.Head != "" && (t.State == "review" || t.State == "done") && s.Head != snap.Accepted[t.ID] {
			observe = true
			break
		}
	}
	if observe {
		var staleObservation bool
		if err := d.workStore.Update(func(x *work.Image) error {
			if x.Version != snap.Version {
				staleObservation = true
				return work.Unchanged
			}
			return x.Observe(c)
		}); err != nil && !errors.Is(err, work.Unchanged) {
			d.logf("", "Work observation failed: %v", err)
			return
		}
		if staleObservation {
			d.wakeWork()
			return
		}
	} else if snap.Version != d.workStore.View().Version {
		d.wakeWork()
		return
	}
	for _, m := range snap.Managers {
		if work.Due(m, c.Now) {
			err := d.workStore.Update(func(x *work.Image) error {
				cur := x.Manager(m.ID)
				if cur == nil || !work.Due(cur, c.Now) || cur.Rev != m.Rev {
					return work.Unchanged
				}
				return x.Schedule(cur, c)
			})
			if err != nil && !errors.Is(err, work.Unchanged) {
				d.logf("", "Work schedule: %v", err)
			}
		}
	}
	// Do not dispatch a burst of simultaneous paid turns after downtime.
	active := 0
	d.workTurns.Range(func(_, _ any) bool { active++; return true })
	for _, q := range d.workStore.View().Queue {
		if active >= 2 {
			break
		}
		if ctx.Err() != nil {
			return
		}
		if q.Started {
			continue
		}
		if _, busy := d.workTurns.Load(q.Manager); busy {
			continue
		}
		d.startTurn(ctx, q, c)
		active++
	}
	for _, m := range d.workStore.View().Managers {
		if active >= 2 || ctx.Err() != nil {
			break
		}
		if m.AvatarStatus != "queued" || m.Paused || m.Busy {
			continue
		}
		if _, busy := d.workTurns.Load(m.ID); !busy {
			d.startAvatar(ctx, m)
			active++
		}
	}
	d.queueWorkRules(ctx, c)
	ready := slices.Clone(d.workStore.View().Tickets)
	slices.SortStableFunc(ready, func(a, b *work.Ticket) int { return b.Priority - a.Priority })
	for _, t := range ready {
		if t.State != "ready" || ctx.Err() != nil {
			continue
		}
		if hold := d.tryWorkLaunch(ctx, t, c); hold != "" && hold != t.Reason {
			err := d.workStore.Update(func(x *work.Image) error {
				cur := x.Ticket(t.ID)
				if cur.State != "ready" || cur.Rev != t.Rev {
					return work.Unchanged
				}
				cur.Reason = hold
				x.Touch(cur, c.Now)
				return nil
			})
			if err != nil && !errors.Is(err, work.Unchanged) {
				d.logf("", "Work hold: %v", err)
			}
		}
	}
}

func (d *Daemon) startTurn(ctx context.Context, q work.Turn, c work.Context) {
	if err := d.workStore.Update(func(x *work.Image) error { return x.BeginTurn(q) }); err != nil {
		return
	}
	timeout := planTimeout
	if q.Web {
		timeout += planTimeout
	}
	turn, cancel := context.WithTimeout(ctx, timeout)
	d.workTurns.Store(q.Manager, cancel)
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer d.wakeWork()
		defer d.workTurns.Delete(q.Manager)
		defer cancel()
		snapshot := d.workStore.View()
		m := snapshot.Manager(q.Manager)
		// Check the complete report before either input. Losing web access
		// must also stop a requested Dependabot read, and vice versa.
		err := q.CheckReport(m)
		c.Evidence = map[string]map[string]string{}
		for _, src := range q.Sources {
			if err != nil {
				break
			}
			if src.Project == "" {
				continue
			}
			c.Evidence[src.Project], err = d.managerEvidence(turn, q, src, c, m)
		}
		if d.goals != nil && m != nil {
			c.GoalStates = map[string]string{}
			for _, ticket := range snapshot.Tickets {
				if ticket.Manager != m.ID || len(ticket.Projects) != 1 || !strings.HasPrefix(ticket.Link, "goal:") {
					continue
				}
				if g, ok := d.goals.Get(strings.TrimPrefix(ticket.Link, "goal:")); ok && g.Local() && g.TicketID == ticket.ID && g.Project == ticket.Projects[0] {
					c.GoalStates[ticket.ID] = string(g.State)
				}
			}
		}
		if err == nil && (work.Publishes(q.Preview) || work.Publishes(q.Output)) {
			c.Patch, c.Dependabot, err = d.dependencyPatch(turn, q, snapshot, c)
		} else if err == nil && q.UsesAlerts(m) {
			c.Dependabot = d.workAlerts(turn, m, c)
		}
		if err == nil && q.Web {
			if why := d.dispatchHold(turn, "", time.Now()); why != "" {
				err = errors.New(why)
			} else {
				request := snapshot.ResearchRequest(q, c.Now)
				c.Findings, err = d.researchWork(turn, m.Agent, request)
				for i, f := range c.Findings {
					c.Findings[i].New = len(request.PreviouslySeen) > 0 && !slices.ContainsFunc(request.PreviouslySeen, func(name string) bool { return strings.EqualFold(name, f.Name) })
				}
			}
		}
		var instruction, input string
		if err == nil {
			instruction, input, err = snapshot.Prompt(q, c)
		}
		var out string
		if err == nil {
			if why := d.dispatchHold(turn, "", time.Now()); why != "" {
				err = errors.New(why)
			} else {
				out, err = d.managerComplete(turn, m.Agent, "plan", instruction, input)
				if errors.Is(err, brain.ErrOutputTooLarge) {
					err = errors.New("The manager’s response exceeded 1 MiB. No tasks were created. Ask for a shorter response or split the request.")
				} else if err != nil {
					err = errors.New("Manager turn failed. Check the selected agent, authentication and usage limits before retrying.")
				}
			}
		}
		now := d.workContext(ctx, false)
		now.Findings = c.Findings
		for id, p := range c.Projects {
			if p != now.Projects[id] && m != nil && m.Allows(p) {
				err = errors.New("Project scope changed. Submit the request again.")
				break
			}
		}
		now.Patch = c.Patch
		if err == nil && work.WorkerOutput(q.Output) {
			// Pin once, outside the store lock, and only after checking that
			// the effective project has not changed during the report.
			err = d.pinWorker(turn, q, now)
		}
		var publish []work.Proposal
		finish := func(failed error) error {
			return d.workStore.Update(func(x *work.Image) error {
				last := x.LastEvent
				if e := x.FinishTurn(q, now, out, failed); e != nil {
					return e
				}
				// Collect only this turn's tasks. Never sweep the review inbox,
				// including after a crash or a change to the manager's settings.
				if failed == nil && q.Op == "run" && q.Output == "linear" {
					for _, p := range x.Proposals {
						if p.ID > last && p.Manager == q.Manager {
							p.Publishing = true
							publish = append(publish, *p)
						}
					}
				}
				return nil
			})
		}
		// An invalid proposal rolls back the entire graph, then records just the failure.
		if e := finish(err); e == nil {
			d.createReportIssues(turn, q, publish)
		} else if !errors.Is(e, work.Unchanged) {
			if e = finish(e); e != nil && !errors.Is(e, work.Unchanged) {
				d.logf("", "Work turn failed to save: %v", e)
			}
		}
	}()
}

// Keep the research tool surface separate from the manager's private inputs.
func (d *Daemon) researchWork(ctx context.Context, kind string, request research.Request) ([]research.Finding, error) {
	ctx, cancel := context.WithTimeout(ctx, planTimeout)
	defer cancel()
	if d.workResearch != nil {
		return d.workResearch(ctx, request)
	}
	d.mu.Lock()
	if kind == "" {
		kind = d.cfg.AgentForProject("")
	}
	profile, enabled := d.cfg.AIProfile(kind, "plan")
	omit := d.cfg.LinearCredentialNames()
	d.mu.Unlock()
	client := research.Client{Kind: agent.Kind(kind), Dir: helperWorkDir(), OmitEnv: omit}
	if enabled {
		client.Model, client.Effort = profile.Model, profile.Effort
	}
	return client.Search(ctx, request)
}

func (d *Daemon) managerComplete(ctx context.Context, kind, action, instruction, input string) (string, error) {
	d.mu.Lock()
	run := d.planSummarize
	if kind == "" {
		kind = d.cfg.AgentForProject("")
	}
	profile, enabled := d.cfg.AIProfile(kind, action)
	if action == "draft" && !enabled {
		// Keep artwork independent of the model used for planning.
		profile = config.DefaultAIProvider(kind).Profiles["fast"]
		if kind == "codex" {
			profile.Effort = "low"
		}
		enabled = true
	}
	omit := d.cfg.LinearCredentialNames()
	d.mu.Unlock()
	if run != nil {
		return run(ctx, instruction, input)
	}
	if kind != "codex" && kind != "claude" {
		return "", errors.New("choose Claude or Codex for tool-free manager turns")
	}
	cl := brain.Client{Agent: agent.Parse(kind), Timeout: planTimeout, Dir: helperWorkDir(), OmitEnv: omit}
	if enabled {
		cl.Model = profile.Model
		cl.Effort = profile.Effort
	}
	return cl.Complete(ctx, instruction, input)
}

// Include retired sessions from the persisted daily ledger. Helper calls
// share a global source and cannot be attributed to individual managers.
func (d *Daemon) workSpend(x *work.Image, now time.Time) map[string]float64 {
	if d.spend == nil {
		return nil
	}
	owners := make(map[string]string, len(x.Tickets))
	for _, t := range x.Tickets {
		owners[t.ID] = t.Manager
	}
	out := map[string]float64{}
	for _, m := range x.Managers {
		out[m.ID] = 0
	}
	d.spend.mu.Lock()
	defer d.spend.mu.Unlock()
	if d.spend.ledger == nil {
		return nil
	}
	entries := d.spend.ledger.Days[now.Format(usage.DayFormat)]
	for _, a := range x.Attempts {
		out[owners[a.Ticket]] += entries[a.Session].CostUSD
	}
	return out
}

func (d *Daemon) tryWorkLaunch(ctx context.Context, t *work.Ticket, c work.Context) string {
	snap := d.workStore.View()
	if m := snap.Manager(t.Manager); m != nil && m.WorkerUSD > 0 {
		c.WorkerSpend = d.workSpend(snap, c.Now)
	}
	if hold := snap.Eligibility(t, c); hold != "" {
		return hold
	}
	base := d.workStore.View().Grants[t.ID].Commit
	if base == "" && d.realNative {
		return "Base revision missing. Review this plan again."
	}
	name := t.Projects[0]
	if why := d.dispatchHold(ctx, name, c.Now); why != "" {
		return why
	}
	d.mu.Lock()
	cfg := d.cfg
	p := cfg.ProjectByName(name)
	if d.cfgErr != "" || p == nil || workProject(cfg, *p) != c.Projects[name] || d.native == nil {
		d.mu.Unlock()
		return "Check the project configuration"
	}
	project := cloneProject(*p)
	nat := d.native
	cap, global := cfg.EffectiveCap(p), cfg.Defaults.GlobalCap
	kind := t.Agent
	if kind == "" {
		kind = cfg.AgentForProject(name)
	}
	binary := sandboxedBin(cfg, name, agent.Parse(kind).Binary())
	health := d.runtimeHealth
	d.mu.Unlock()
	if err := health(binary); err != nil {
		return "Runtime unavailable: " + err.Error()
	}
	branch := fmt.Sprintf("lola-work/%s-%d", strings.ToLower(t.ID), t.Attempts+1)
	id := runtime.ManualSessionID(name, branch)
	if d.sessionRecorded(id) {
		return "Worker already exists. Inspect it in Runs."
	}
	release, ok := d.reserveSlots(name, 1, cap, global)
	if !ok {
		return "Waiting for project or global capacity"
	}
	if base == "" {
		base = project.DefaultBranch
	}
	a := work.Attempt{Ticket: t.ID, Project: name, Branch: branch, Session: id, Agent: kind, Base: base}
	d.workActive.Store(id, true)
	var index int
	var grant work.Delivery
	err := d.workStore.Update(func(x *work.Image) error {
		grant = x.Deliveries[t.ID]
		index = len(x.Attempts)
		return x.BeginLaunch(t.ID, t.Rev, a, c)
	})
	if err != nil {
		d.workActive.Delete(id)
		release()
		return err.Error()
	}
	prompt := fmt.Sprintf("Work on local Lola ticket %s. Keep the patch local for review. Do not publish, push, merge, or modify any tracker. Report tests and unresolved questions. Use lola report blocked for blockers. If an independent follow-up needs a decision, propose it with lola report note and wait for approval. Do not start another worker.\n\n%s\n\n%s\n\nAcceptance criteria\n%s", t.ID, t.Title, t.Brief, t.Criteria) + d.workStore.View().Prerequisites(t)
	if work.Publishes(t.Delivery) && grant.Rule != "" {
		prompt = ticketPRPrompt(t, grant, project.Repo, branch, project.DefaultBranch)
	} else if work.Publishes(t.Delivery) {
		prompt = dependencyPrompt(t, project.Repo, branch, project.DefaultBranch)
	}
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer d.wakeWork()
		defer d.workActive.Delete(id)
		defer release()
		run, cancel := context.WithTimeout(runtime.WithoutLinear(ctx), nativeSpawnTimeout)
		defer cancel()
		sess, err := nat.OpenManualAgent(run, project, id, branch, base, prompt, kind)
		detail := "Worker started"
		if err == nil {
			sess.Name = workSessionName(t.Title)
			sess.Repo = project.Repo
			d.sessions.Upsert(sess)
			d.recordSessionEvent("", sess)
			d.noteInitial(id, prompt, "")
			if err = d.sessions.Save(); err != nil {
				detail = "Session persistence uncertain. Inspect the worktree."
			}
		} else {
			detail = "Worker launch failed. Inspect the worktree and daemon log before retrying."
			d.logf(name, "Work %s: %v", t.ID, err)
		}
		if e := d.workStore.Update(func(x *work.Image) error { x.FinishLaunch(index, err == nil, detail, time.Now()); return nil }); e != nil {
			d.logf(name, "Work launch receipt: %v", e)
		}
	}()
	return ""
}

func workSessionName(title string) string {
	name := []rune(strings.Join(strings.Fields(title), " "))
	return string(name[:min(100, len(name))])
}

// Fetch only during a report turn. Copy repository identities under the config
// lock and release it before running gh. Bound total time and provider input.
func (d *Daemon) workAlerts(ctx context.Context, m *work.Manager, c work.Context) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	repos := map[string]string{}
	d.mu.Lock()
	for _, p := range d.cfg.Projects {
		if scope, ok := c.Projects[p.Name]; ok && !scope.IsStack && m.Allows(scope) && scope == workProject(d.cfg, p) && p.Repo != "" {
			repos[p.Name] = p.Repo
		}
	}
	d.mu.Unlock()
	var ids []string
	for id := range repos {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	results := map[string]string{}
	seen := map[string]string{}
	for _, id := range ids {
		repo := repos[id]
		if _, ok := seen[repo]; !ok {
			if len(seen) >= 12 || ctx.Err() != nil {
				results[id] = "Skipped due to report limits."
				continue
			}
			seen[repo] = d.dependabot(ctx, repo)
		}
		results[id] = seen[repo]
	}
	return results
}
