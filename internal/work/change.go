package work

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sushidev-team/lola/internal/research"
)

type TicketRef struct {
	ID  string `json:"id"`
	Rev int    `json:"rev"`
}

type Change struct {
	Tickets        []TicketRef `json:"tickets,omitempty"`
	Property       string      `json:"property,omitempty"`
	ReplyID        int         `json:"replyId,omitempty"`
	ProposalID     int         `json:"proposalId,omitempty"`
	ProposalIDs    []int       `json:"proposalIds,omitempty"`
	Task           Task        `json:"task,omitzero"`
	Report         string      `json:"report,omitempty"`
	CreateAvatar   bool        `json:"createAvatar,omitempty"`
	Issue          string      `json:"issue,omitempty"`
	Direction      string      `json:"direction,omitempty"`
	Review         string      `json:"review,omitempty"`
	Image          string      `json:"image,omitempty"`
	RetryOnce      bool        `json:"retryOnce,omitempty"`
	Winner         string      `json:"winner,omitempty"`
	Recipient      string      `json:"recipient,omitempty"`
	RecipientRev   int         `json:"recipientRev,omitempty"`
	CompareProject string      `json:"compareProject,omitempty"`
	CompareFiles   string      `json:"compareFiles,omitempty"`
	ContextProject string      `json:"contextProject,omitempty"`
	Files          string      `json:"files,omitempty"`
	Request        string      `json:"request"`
	Op             string      `json:"op"`
	Manager        Manager     `json:"manager"`
	ManagerID      string      `json:"managerId"`
	Ticket         Ticket      `json:"ticket"`
	TicketID       string      `json:"ticketId"`
	TicketRev      int         `json:"ticketRev,omitempty"`
	Session        string      `json:"session"`
	Rev            int         `json:"rev"`
	Text           string      `json:"text"`
}
type Session struct {
	ID, Project, Head, Status, Issue, PR, Progress string
	CIFailure                                      string // stable PR identity and head, empty when CI is healthy
	Live, Attention, HoldsSlot                     bool
}
type Context struct {
	Patch          *Patch // daemon-derived from a fresh repository observation, never from a client or report
	Findings       []research.Finding
	Dependabot     map[string]string
	WorkerSpend    map[string]float64
	ContextCommits map[string]string
	Evidence       map[string]map[string]string
	DefaultAgent   string
	GoalStates     map[string]string
	Occupied       map[string]bool // Includes live shells and orphaned tmux sessions omitted from manager prompts.
	AcceptedGoals  map[string]bool
	Now            time.Time
	Projects       map[string]Project
	Sessions       map[string]Session
}

var stale = errors.New("work changed, reload and review the current revision")

func valid(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) < 0
}
func distinct(ids []string) []string {
	a := []string{}
	for _, id := range ids {
		if id != "" && !slices.Contains(a, id) {
			a = append(a, id)
		}
	}
	return a
}
func (x *Image) Replayed(a Change) bool {
	if x.Requests[a.Request] == "" {
		return false
	}
	b, _ := json.Marshal(a)
	return x.Requests[a.Request] == fmt.Sprintf("%x", sha256.Sum256(b))
}

func (x *Image) recordRequest(a Change) error {
	if a.Request == "" || !valid(a.Request, 120) {
		return errors.New("unique request ID required")
	}
	b, _ := json.Marshal(a)
	sig := fmt.Sprintf("%x", sha256.Sum256(b))
	if v, ok := x.Requests[a.Request]; ok {
		if sig != v {
			return errors.New("request ID already used for a different action")
		}
		return Unchanged
	}
	if !valid(a.Text, 8000) {
		return errors.New("message too long or contains control characters")
	}
	x.Requests[a.Request] = sig
	return nil
}

func (c Context) occupied(id string) bool { return c.Occupied[id] || c.Sessions[id].Live }

func (x *Image) Apply(a Change, c Context) error {
	if err := x.recordRequest(a); err != nil {
		return err
	}
	a.Text = strings.TrimSpace(a.Text)
	// A separate verb prevents a pre-rules daemon from silently discarding
	// a rule, and an older editor from changing a manager's standing grants.
	if a.Op == "saveManager" || a.Op == "manager" {
		old := x.Manager(a.Manager.ID)
		if a.Manager.hasTicketPolicy() || old.hasTicketPolicy() {
			return errors.New("review the manager’s ticket rules in an updated desktop app")
		}
	}
	switch a.Op {
	case "saveManagerRules":
		if err := x.validateRuleSave(&a.Manager, a.Tickets, c); err != nil {
			return err
		}
		fallthrough
	case "saveManager":
		// New clients use a separate verb so older daemons cannot silently
		// discard capability denials, individual pauses or added triggers.
		if a.Manager.Capabilities == nil {
			return errors.New("manager capabilities required")
		}
		fallthrough
	case "manager":
		return x.saveManager(a.Manager, c, a.CreateAvatar)
	case "workflow":
		return x.workflow(a, c)
	case "ticket":
		return x.saveTicket(a.Ticket, c)
	case "pause", "resume", "removeManager":
		m := x.Manager(a.ManagerID)
		if m == nil || a.Rev != m.Rev {
			return stale
		}
		if a.Op == "removeManager" {
			for _, p := range x.Proposals {
				if p.Manager == m.ID {
					return errors.New("resolve the manager’s pending proposals first")
				}
			}
			if m.ID == "lola" {
				return errors.New("the workspace manager can be paused but cannot be removed")
			}
			for _, t := range x.Tickets {
				if t.Manager == m.ID {
					return errors.New("manager still owns tickets")
				}
			}
			x.Managers = slices.DeleteFunc(x.Managers, func(v *Manager) bool { return v.ID == m.ID })
			x.Events = slices.DeleteFunc(x.Events, func(e Event) bool { return e.Manager == m.ID })
		} else {
			m.Paused = a.Op == "pause"
			if m.Paused && m.AvatarStatus == "running" {
				m.AvatarStatus = "failed"
			}
			if m.Paused {
				x.revokeRetries(m.ID, c.Now)
				x.revokeDeliveries(m.ID, c.Now)
			}
			m.resetReports(c.Now)
			m.AttentionPending = false
			m.Rev++
			m.LastRun = stamp(c.Now)
			x.Add(c.Now, m.ID, "", "decision", map[bool]string{true: "Manager paused. Existing sessions continue.", false: "Manager resumed."}[m.Paused], "")
		}
		x.dropQueue(m.ID)
		return nil
	case "handoff":
		from, to := x.Manager(a.ManagerID), x.Manager(a.Recipient)
		if from == nil || to == nil || from == to || from.Paused || from.Rev != a.Rev || to.Rev != a.RecipientRev {
			return stale
		}
		// Only the explicit message crosses scopes. Never inherit a ticket,
		// conversation, attachment or execution permission from the sender.
		if err := x.Enqueue(Change{Op: "chat", ManagerID: to.ID, Rev: to.Rev, Text: a.Text}, c); err != nil {
			return err
		}
		x.Events[len(x.Events)-1].Peer = from.ID
		x.Add(c.Now, from.ID, "", "handoff", a.Text, "")
		x.Events[len(x.Events)-1].Peer = to.ID
		return nil
	case "acceptProposal", "dismissProposal":
		return x.decideProposal(a, c)
	case "acceptProposals":
		return x.acceptProposals(a, c)
	case "startTickets":
		return x.startTickets(a, c)
	case "setContent":
		return x.setContent(a, c)
	case "setProperty":
		return x.setProperty(a, c)
	case "chat", "plan", "split", "run", "propose":
		return x.Enqueue(a, c)
	}
	return x.changeTicket(a, c)
}

func (x *Image) changeTicket(a Change, c Context) error {
	t := x.Ticket(a.TicketID)
	if t == nil || a.Rev != t.Rev {
		return stale
	}
	m := x.Manager(t.Manager)
	children := x.Children(t.ID)
	root := x.Root(t)
	if goal, ok := strings.CutPrefix(t.Link, "goal:"); ok && (a.Op != "done" || !c.AcceptedGoals[goal]) {
		return errors.New("this work belongs to a Goal. Accept the Goal before closing its ticket")
	}
	if a.Op == "duplicate" {
		return x.duplicate(t, c)
	}
	if a.Op != "cancel" {
		for _, attempt := range x.Attempts {
			if attempt.Ticket == t.ID && attempt.Result == "" {
				return errors.New("wait for the pending launch to settle")
			}
		}
	}
	// A human taking over a ticket never inherits a scheduled merge.
	switch a.Op {
	case "start", "retry", "cancel", "reopen", "review", "done", "fail", "link":
		x.clearDelivery(t)
	}
	switch a.Op {
	case "revokeRetry":
		if !t.RetryOnce {
			return stale
		}
		x.clearRetry(t)
		x.Touch(t, c.Now)
	case "start", "retry":
		if a.RetryOnce && (a.Op != "start" || len(children) > 0 || t.Parent != "" || t.Attempts+2 > t.Limit) {
			return errors.New("one extra launch requires a standalone ticket with a spare attempt")
		}
		if root.Comparison {
			attempts := x.Children(root.ID)
			if len(attempts) != 2 || len(root.Projects) != 1 || !slices.Equal(root.Projects, attempts[0].Projects) || !slices.Equal(root.Projects, attempts[1].Projects) {
				return errors.New("compare exactly two attempts in the same repository")
			}
		}
		if strings.HasPrefix(root.Link, "linear:") {
			return errors.New("follow the Linear worker or remove the issue link before launching separate work")
		}
		if m.Paused {
			return errors.New("resume the manager before starting work")
		}
		batch := children
		if a.Op == "start" {
			if t.Parent != "" || t.State != "draft" {
				return errors.New("start the draft root ticket")
			}
			if len(batch) == 0 {
				batch = []*Ticket{t}
			}
		} else {
			if t.State != "failed" || len(children) > 0 || root.State == "cancelled" {
				return errors.New("only a failed worker can retry")
			}
			for _, id := range t.Sessions {
				if c.occupied(id) {
					return errors.New("stop the previous worker before retrying")
				}
			}
			batch = []*Ticket{t}
		}
		used := root.Attempts
		for _, v := range x.Children(root.ID) {
			used += v.Attempts
			if v.State == "ready" {
				used++
			}
		}
		for _, v := range batch {
			if v.State == "done" || v.State == "running" || v.State == "review" {
				continue
			}
			if v.State != "draft" && a.Op != "retry" {
				return fmt.Errorf("resolve %s first", v.ID)
			}
			if strings.HasPrefix(v.Link, "linear:") {
				return fmt.Errorf("follow the Linear worker for %s or remove the issue link", v.ID)
			}
			for _, s := range c.Sessions {
				if s.Live && s.PR != "" && (v.Link == s.PR || root.Link == s.PR) {
					return errors.New("follow the existing PR session instead of starting another worker")
				}
			}
			if len(v.Projects) != 1 || v.Criteria == "" || v.Brief == "" {
				return fmt.Errorf("%s needs one repository, a brief and completion criteria", v.ID)
			}
			p := c.Projects[v.Projects[0]]
			if !m.Allows(p) || p.IsStack {
				return fmt.Errorf("%s needs a repository within scope", v.ID)
			}
			used++
			if used > root.Limit {
				return errors.New("plan exceeds the approved launch limit")
			}
			v.RetryOnce = a.RetryOnce
			x.Grants[v.ID] = p
			v.State = "ready"
			v.Reason = "Queued"
			v.Evidence = ""
			x.Touch(v, c.Now)
		}
		if len(children) > 0 {
			t.State = "running"
			x.Touch(t, c.Now)
		}
	case "link":
		s := c.Sessions[a.Session]
		if issue, linked := strings.CutPrefix(t.Link, "linear:"); linked && (issue == "" || issue != s.Issue) {
			return errors.New("choose the worker for the linked Linear issue")
		}
		if !s.Live || !m.Allows(c.Projects[s.Project]) || !slices.Contains(t.Projects, s.Project) || len(children) > 0 || t.State != "draft" {
			return errors.New("choose a live coding session in the draft ticket’s scope")
		}
		for _, v := range x.Tickets {
			if slices.Contains(v.Sessions, s.ID) {
				return fmt.Errorf("session already follows %s", v.ID)
			}
		}
		t.Sessions = append(t.Sessions, s.ID)
		t.State = "running"
		x.Touch(t, c.Now)
	case "cancel":
		if t.State == "done" || t.State == "cancelled" {
			return stale
		}
		for _, v := range append(children, t) {
			if v.State == "done" {
				continue
			}
			v.RetryOnce = false
			v.State = "cancelled"
			v.Reason = "Cancelled. Existing sessions continue."
			delete(x.Grants, v.ID)
			x.Touch(v, c.Now)
		}
	case "review", "done", "fail":
		if a.Text == "" {
			return errors.New("record the evidence or reason")
		}
		switch a.Op {
		case "fail":
			if len(children) > 0 || t.State != "running" && t.State != "blocked" {
				return stale
			}
			t.State = "failed"
			t.Reason = a.Text
			if t.RetryOnce {
				if m.Paused || slices.ContainsFunc(t.Sessions, c.occupied) {
					return errors.New("stop previous sessions or revoke the retry before recording failure")
				}
				t.State = "ready"
				t.RetryOnce = false
				t.Reason = "Preapproved retry queued"
			}
		case "review":
			if t.State != "running" && t.State != "blocked" {
				return stale
			}
			if len(children) > 0 && !allDone(children) {
				return errors.New("finish the required children first")
			}
			t.State = "review"
			t.Reason = ""
		case "done":
			if root.Comparison && t.Parent != "" {
				return errors.New("choose the winner on the parent ticket")
			}
			if t.Comparison {
				if t.State != "running" || len(children) != 2 {
					return stale
				}
				var winner *Ticket
				for _, v := range children {
					if v.State != "review" && v.State != "failed" && v.State != "cancelled" {
						return errors.New("review both attempts or mark unavailable attempts failed")
					}
					if v.ID == a.Winner && v.State == "review" && len(v.Sessions) > 0 {
						winner = v
					}
					if v.State == "review" && (!inScope(m, v, c) || !x.currentEvidence(v, c)) {
						return errors.New("candidate changed, review both attempts again")
					}
				}
				if winner == nil {
					return errors.New("choose a reviewed attempt")
				}
				for _, v := range children {
					if v == winner {
						v.State = "done"
					} else if v.State == "review" {
						v.State = "cancelled"
						v.Reason = "Alternative retained. Existing session continues."
					}
					x.Touch(v, c.Now)
				}
				t.Winner = winner.ID
				a.Text = winner.ID + " selected · " + a.Text
				children = nil
				t.State = "review"
			}
			if len(children) > 0 {
				if t.State == "cancelled" || t.State == "done" || !allDone(children) {
					return errors.New("finish the required children first")
				}
			} else if t.State != "review" && t.State != "draft" {
				return errors.New("review this attempt first")
			}
			t.State = "done"
			t.Reason = ""
		}
		if a.Op != "fail" {
			x.clearRetry(t)
			if why := x.dependency(t, c); why != "" {
				return errors.New(why)
			}
			if len(t.Sessions) > 0 {
				head := candidate(t, c)
				if head == "" {
					return errors.New("worker revision unavailable. Inspect the checkout before reviewing")
				}
				if a.Op == "done" && x.Accepted[t.ID] != head {
					return errors.New("candidate changed, refresh before accepting")
				}
				x.Accepted[t.ID] = head
			}
			for _, child := range children {
				if !x.currentEvidence(child, c) {
					return fmt.Errorf("check the current revision and evidence for %s", child.ID)
				}
			}
		}
		t.Evidence = a.Text
		x.Touch(t, c.Now)
	case "reopen":
		if root.Winner != "" {
			return errors.New("duplicate the comparison to start a new round")
		}
		if t.State != "done" && t.State != "cancelled" && t.State != "failed" && t.State != "review" {
			return stale
		}
		for _, v := range t.Sessions {
			if c.occupied(v) {
				return errors.New("finish or stop linked sessions before reopening")
			}
		}
		root.Winner = ""
		t.ManualOnly = true
		t.State = "draft"
		t.Reason = ""
		t.Evidence = ""
		delete(x.Accepted, t.ID)
		x.Touch(t, c.Now)
		if t.Parent != "" {
			x.invalidateDependents(t, c.Now)
			root.State = "draft"
			root.Reason = "Plan changed, review before starting"
			x.withdraw(root, c.Now)
		}
		if len(children) > 0 {
			x.withdraw(t, c.Now)
		}
	default:
		return errors.New("unknown Work action")
	}
	x.Add(c.Now, t.Manager, t.ID, "decision", strings.TrimSpace(a.Op+" · "+t.Title+" "+a.Text), a.Session)
	return nil
}

func (x *Image) withdraw(root *Ticket, now time.Time) {
	for _, v := range x.Children(root.ID) {
		if v.State == "ready" {
			v.State = "draft"
			v.Reason = ""
			delete(x.Grants, v.ID)
			x.Touch(v, now)
		}
	}
}
func allDone(ts []*Ticket) bool {
	for _, v := range ts {
		if v.State != "done" {
			return false
		}
	}
	return true
}

func candidate(t *Ticket, c Context) string {
	id := t.Sessions[len(t.Sessions)-1]
	s := c.Sessions[id]
	if s.ID != id || !slices.Contains(t.Projects, s.Project) {
		return ""
	}
	return s.Head
}

func (x *Image) currentEvidence(t *Ticket, c Context) bool {
	if len(t.Sessions) == 0 {
		return true
	}
	h := candidate(t, c)
	return h != "" && h == x.Accepted[t.ID]
}

// Recheck the entire prerequisite chain at the point of use. A worker can
// change its checkout while another launch is still settling.
func (x *Image) dependency(t *Ticket, c Context) string {
	seen := map[string]bool{}
	queue := slices.Clone(t.After)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		dep := x.Ticket(id)
		if dep == nil || dep.State != "done" {
			return "Waiting for " + id
		}
		if !x.currentEvidence(dep, c) {
			return "Check the reviewed revision of " + id
		}
		queue = append(queue, dep.After...)
	}
	return ""
}

func (x *Image) dropQueue(id string) {
	for _, q := range x.Queue {
		if q.Manager == id {
			x.runState(q, "Cancelled")
		}
	}
	x.Queue = slices.DeleteFunc(x.Queue, func(v Turn) bool { return v.Manager == id })
	if m := x.Manager(id); m != nil {
		m.Busy = false
	}
}

func (x *Image) saveManager(v Manager, c Context, generate bool) error {
	if v.Capabilities != nil {
		grant := *v.Capabilities
		v.Capabilities = &grant
	} else if old := x.Manager(v.ID); old != nil && old.Capabilities != nil {
		// A client predating manager permissions cannot clear a denial by
		// omitting the new fields, or implicitly restart a paused routine.
		v.Capabilities = old.Capabilities
		if v.Routine != "" {
			v.RoutineName, v.RoutineDisabled = old.RoutineName, old.RoutineDisabled
		}
	}
	v.Name = strings.TrimSpace(v.Name)
	v.Projects = distinct(v.Projects)
	v.Exclude = distinct(v.Exclude)
	v.Routine = strings.TrimSpace(v.Routine)
	if v.Name == "" || !valid(v.Name, 100) || !valid(v.Instructions, 4000) || !valid(v.Memory, 4000) || !valid(v.Routine, 4000) || v.Agent != "" && v.Agent != "claude" && v.Agent != "codex" {
		return errors.New("invalid manager name, instructions, memory, routine or agent")
	}
	if v.WorkerUSD < 0 || v.WorkerUSD > 1000000 {
		return errors.New("choose an estimated worker cost limit between 0 and 1000000 USD")
	}
	if v.Avatar < 0 || v.Avatar > 6 {
		return errors.New("unknown manager avatar")
	}
	if v.DailyRuns < 0 || v.DailyRuns > 96 || v.WorkerCap < 0 || v.WorkerCap > 16 {
		return errors.New("choose up to 96 automated runs and 16 concurrent workers")
	}
	if v.AutoPlan && v.DailyRuns == 0 {
		return errors.New("automatic Linear planning needs a daily run limit")
	}
	if v.Dependabot && v.Routine == "" {
		return errors.New("dependency alert reports require a prompt")
	}
	if v.OnAttention && v.OnCI {
		return errors.New("choose all attention alerts or CI failures only")
	}
	if (v.OnAttention || v.OnCI) && (v.Routine == "" || (v.DailyRuns == 0 && v.routineHold() == nil)) {
		return errors.New("attention routines need a prompt and a daily run limit")
	}
	v.TicketRules = slices.Clone(v.TicketRules)
	for i := range v.TicketRules {
		rule := &v.TicketRules[i]
		rule.Labels = slices.Clone(rule.Labels)
		rule.Files = slices.Clone(rule.Files)
	}
	v.TicketLabels = slices.Clone(v.TicketLabels)
	v.Automations = slices.Clone(v.Automations)
	for i := range v.Automations {
		v.Automations[i].TicketLabels = slices.Clone(v.Automations[i].TicketLabels)
	}
	if err := v.validateReports(c); err != nil {
		return err
	}
	v.RunDay, v.RunsUsed, v.AttentionPending = "", 0, false
	if err := v.validateSchedule(); err != nil {
		return err
	}
	if !v.All && len(v.Projects) == 0 {
		return errors.New("choose at least one project")
	}
	for _, id := range slices.Concat(v.Projects, v.Exclude) {
		if c.Projects[id].ID == "" {
			return fmt.Errorf("unknown project %q", id)
		}
	}
	for _, m := range x.Managers {
		if strings.EqualFold(m.Name, v.Name) && v.ID != m.ID {
			return errors.New("manager name already in use")
		}
	}
	if !valid(v.AvatarBrief, 500) || !valid(v.AvatarVariant, 64) {
		return errors.New("invalid avatar preferences")
	}
	v.Scene, v.AvatarStatus = nil, ""
	if v.Avatar == 0 {
		if old := x.Manager(v.ID); old != nil && old.Name == v.Name && old.Instructions == v.Instructions && old.Agent == v.Agent && old.AvatarBrief == v.AvatarBrief && old.AvatarVariant == v.AvatarVariant {
			v.Scene, v.AvatarStatus = old.Scene, old.AvatarStatus
		}
		if generate && v.Scene == nil && v.AvatarStatus != "running" {
			v.AvatarStatus = "queued"
		}
	}
	v.Busy = false
	v.LastRun = stamp(c.Now)
	if v.ID == "lola" && x.Manager("lola") == nil && v.Rev == 0 {
		v.Rev = 1
		x.Managers = append(x.Managers, &v)
	} else if v.ID == "" {
		x.NextManager++
		v.ID = fmt.Sprintf("manager-%d", x.NextManager)
		v.Rev = 1
		x.Managers = append(x.Managers, &v)
	} else {
		m := x.Manager(v.ID)
		if m == nil || v.Rev != m.Rev {
			return stale
		}
		if m.Busy {
			return errors.New("wait for the current turn or pause first")
		}
		x.revokeRetries(m.ID, c.Now)
		x.revokeDeliveries(m.ID, c.Now)
		for _, t := range x.Tickets {
			if t.Manager == m.ID && t.State == "draft" && strings.HasPrefix(t.Reason, RuleHoldPrefix) {
				t.Reason = ""
				x.Touch(t, c.Now)
			}
		}
		if m.All != v.All || !slices.Equal(m.Projects, v.Projects) || !slices.Equal(m.Exclude, v.Exclude) {
			for _, t := range x.Tickets {
				if t.Manager == m.ID && t.State == "ready" {
					t.State = "draft"
					t.ManualOnly = true
					delete(x.Grants, t.ID)
					x.Root(t).State = "draft"
					x.Touch(t, c.Now)
				}
			}
		}
		v.RunDay, v.RunsUsed = m.RunDay, m.RunsUsed
		v.Paused = m.Paused
		v.Rev++
		*m = v
	}
	x.Add(c.Now, v.ID, "", "status", "Manager settings saved", "")
	return nil
}

func (x *Image) saveTicket(a Ticket, c Context) error {
	if strings.HasPrefix(a.Link, "goal:") {
		return errors.New("use the Goal handoff to transfer execution")
	}
	a.Delivery = ""
	a.Title = strings.TrimSpace(a.Title)
	a.Criteria = strings.TrimSpace(a.Criteria)
	a.Brief = strings.TrimSpace(a.Brief)
	a.Projects = distinct(a.Projects)
	a.After = distinct(a.After)
	a.Labels = distinct(a.Labels)
	if a.Limit == 0 {
		a.Limit = 4
	}
	if a.Title == "" || !valid(a.Title, 240) || !valid(a.Brief, 8000) || !valid(a.Criteria, 4000) || !valid(a.Link, 1500) || a.Priority < 0 || a.Priority > 2 || a.Limit < 1 || a.Limit > 16 || len(a.Labels) > 20 {
		return errors.New("check ticket title, size, priority and launch limit")
	}
	for _, l := range a.Labels {
		if !valid(l, 80) {
			return errors.New("invalid ticket label")
		}
	}
	if a.Agent != "" && a.Agent != "claude" && a.Agent != "codex" && a.Agent != "opencode" {
		return errors.New("unknown coding agent")
	}
	m := x.Manager(a.Manager)
	if m == nil {
		return errors.New("choose a manager")
	}
	for _, p := range a.Projects {
		if !m.Allows(c.Projects[p]) {
			return fmt.Errorf("project %q is outside this manager’s scope", p)
		}
	}
	if a.Parent != "" {
		p := x.Ticket(a.Parent)
		if p != nil && p.Comparison && (len(a.After) > 0 || !slices.Equal(p.Projects, a.Projects) || a.ID == "" && len(x.Children(p.ID)) >= 2) {
			return errors.New("compare two independent attempts in the same repository")
		}
		if p == nil || p.State != "draft" || p.Parent != "" || p.Manager != a.Manager || len(p.Sessions) != 0 {
			return errors.New("choose a draft parent in the same manager")
		}
	}
	a.Comparison, a.Winner, a.RetryOnce = false, "", false
	a.State = "draft"
	a.Reason = ""
	a.Evidence = ""
	if a.ID == "" {
		a.ID = fmt.Sprintf("LOL-%d", len(x.Tickets)+1)
		a.Rev = 0
		a.Sessions = []string{}
		a.Created = stamp(c.Now)
		a.Attempts = 0
		x.Tickets = append(x.Tickets, &a)
	} else {
		t := x.Ticket(a.ID)
		if t == nil || t.Rev != a.Rev || t.State != "draft" || t.Parent != a.Parent {
			return stale
		}
		if t.Manager != a.Manager && len(t.Sessions) > 0 {
			return errors.New("cannot move a ticket with existing sessions")
		}
		a.ManualOnly = t.ManualOnly
		a.Comparison = t.Comparison
		a.Created = t.Created
		a.Sessions = t.Sessions
		a.Attempts = t.Attempts
		*t = a
	}
	if err := x.validateGraph(); err != nil {
		return err
	}
	x.Touch(x.Ticket(a.ID), c.Now)
	x.Add(c.Now, a.Manager, a.ID, "plan", a.Title, "")
	return nil
}

func (x *Image) validateGraph() error {
	byID := map[string]*Ticket{}
	for _, t := range x.Tickets {
		byID[t.ID] = t
	}
	seen := map[string]int{}
	var visit func(*Ticket) error
	visit = func(t *Ticket) error {
		if seen[t.ID] == 1 {
			return errors.New("circular dependency")
		}
		if seen[t.ID] == 2 {
			return nil
		}
		seen[t.ID] = 1
		if t.Parent != "" {
			p := byID[t.Parent]
			if p == nil || p.Manager != t.Manager || p.Parent != "" {
				return errors.New("invalid parent")
			}
			for _, v := range t.Projects {
				if !slices.Contains(p.Projects, v) {
					return errors.New("child project must be included on the parent")
				}
			}
		}
		for _, id := range t.After {
			dep := byID[id]
			if dep == nil || t.Parent == "" || dep.Parent != t.Parent {
				return errors.New("dependencies must refer to siblings")
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		seen[t.ID] = 2
		return nil
	}
	for _, t := range x.Tickets {
		if err := visit(t); err != nil {
			return err
		}
	}
	return nil
}

// Reuse an existing workflow without carrying over approval, references or execution history.
func (x *Image) duplicate(t *Ticket, c Context) error {
	if t.Parent != "" {
		return errors.New("duplicate the parent plan")
	}
	mapping := map[string]string{}
	remaining := append([]*Ticket{t}, x.Children(t.ID)...)
	for len(remaining) > 0 {
		n := len(remaining)
		pending := []*Ticket{}
		for _, orig := range remaining {
			if slices.ContainsFunc(orig.After, func(id string) bool { return mapping[id] == "" }) {
				pending = append(pending, orig)
				continue
			}
			v := *orig
			v.ManualOnly = true
			v.ID, v.Link, v.Parent = "", "", mapping[orig.Parent]
			v.After = nil
			for _, id := range orig.After {
				v.After = append(v.After, mapping[id])
			}
			if err := x.saveTicket(v, c); err != nil {
				return err
			}
			x.Tickets[len(x.Tickets)-1].Comparison = orig.Comparison
			mapping[orig.ID] = x.Tickets[len(x.Tickets)-1].ID
		}
		if n == len(pending) {
			return errors.New("cannot map prerequisites")
		}
		remaining = pending
	}
	return nil
}
