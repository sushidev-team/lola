package work

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// TicketRule is an opt-in standing permission for one manager in one
// repository. It never grants access to a project outside the manager scope.
// Labels are exact local ticket labels, never Linear IDs or model output.
type TicketRule struct {
	ID          string      `json:"id"`
	Enabled     bool        `json:"enabled"`
	Destination Destination `json:"destination"`
	Mode        string      `json:"mode"`
	Labels      []string    `json:"labels"`
	Match       string      `json:"match,omitempty"` // all (default), any, or project (local only)
	Files       []string    `json:"files,omitempty"`
}

const RuleHoldPrefix = "Ticket rule · "

var ruleID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
var ruleFile = regexp.MustCompile(`^[a-zA-Z0-9_@+][-A-Za-z0-9_.@+/]{0,255}$`)

// A merge scope is an explicit list of existing files. No directory prefixes,
// hidden paths (including workflows), globs, absolute or normalized aliases.
func ValidRuleFiles(paths []string) bool {
	if len(paths) == 0 || len(paths) > 32 {
		return false
	}
	for i, file := range paths {
		if !ruleFile.MatchString(file) || path.Clean(file) != file || strings.Contains(file, "/.") || slices.Contains(paths[:i], file) {
			return false
		}
	}
	return true
}

func validRuleLabels(labels []string) bool {
	if len(labels) == 0 || len(labels) > 20 {
		return false
	}
	for i, label := range labels {
		if label == "" || strings.TrimSpace(label) != label || !valid(label, 80) || strings.ContainsAny(label, "\r\n\t") || slices.Contains(labels[:i], label) {
			return false
		}
	}
	return true
}

func (r TicketRule) validate(m *Manager, c Context) error {
	if !ruleID.MatchString(r.ID) || !WorkerOutput(r.Mode) || r.Destination.Repository == "" {
		return errors.New("choose a project and action for each ticket rule")
	}
	switch r.Match {
	case "project":
		if r.Mode != "worker" || len(r.Labels) != 0 {
			return errors.New("choose specific ticket labels to publish a pull request")
		}
	case "", "all", "any":
		if !validRuleLabels(r.Labels) {
			return errors.New("choose 1–20 distinct ticket labels")
		}
	default:
		return errors.New("choose how the ticket labels should match")
	}
	if r.Mode == "merge" && !ValidRuleFiles(r.Files) || r.Mode != "merge" && len(r.Files) != 0 {
		return errors.New("only automatic merges take a list of 1–32 exact, visible file paths")
	}
	// A disabled rule has no authority. It can be saved before checking the
	// worker and turned off even if its repository was removed or changed.
	if !r.Enabled {
		return nil
	}
	// Reuse the single-repository worker checks. Publication for this source is
	// authorized by the explicit rule, never the dependency-alert report.
	return m.validateDelivery(c, "worker", r.Destination, true)
}

func (r TicketRule) matches(t *Ticket) bool {
	if !r.Enabled || len(t.Projects) != 1 || t.Projects[0] != r.Destination.Repository {
		return false
	}
	if r.Match == "project" {
		return true
	}
	if len(r.Labels) == 0 {
		return false
	}
	for _, label := range r.Labels {
		if slices.Contains(t.Labels, label) {
			if r.Match == "any" {
				return true
			}
		} else if r.Match != "any" {
			return false
		}
	}
	return r.Match != "any"
}

// Ambiguous matches never escalate to the most permissive rule. Reject them
// even if one of the two rules has a stale project fingerprint.
func (m *Manager) ticketRule(t *Ticket) (*TicketRule, bool) {
	var matched *TicketRule
	for i := range m.TicketRules {
		r := &m.TicketRules[i]
		if !r.matches(t) {
			continue
		}
		if matched != nil {
			return nil, true
		}
		matched = r
	}
	return matched, false
}

func ruleCandidate(m *Manager, t *Ticket, hasChildren bool) bool {
	return t.Manager == m.ID && t.State == "draft" && !t.ManualOnly && t.Delivery == "" && t.Parent == "" && !t.Comparison && t.Link == "" &&
		len(t.Sessions) == 0 && len(t.After) == 0 && t.Attempts == 0 && t.Limit > 0 && len(t.Projects) == 1 &&
		strings.TrimSpace(t.Brief) != "" && strings.TrimSpace(t.Criteria) != "" && !hasChildren
}

func (x *Image) ticketParents() map[string]bool {
	parents := make(map[string]bool)
	for _, t := range x.Tickets {
		if t.Parent != "" {
			parents[t.Parent] = true
		}
	}
	return parents
}

// Saving a rule can pick up existing To do tickets. Bind the preview to
// exactly the matching ticket revisions, including when removing a conflict.
func (x *Image) validateRuleSave(m *Manager, refs []TicketRef, c Context) error {
	if len(m.TicketRules) > 16 {
		return errors.New("choose up to 16 ticket rules per manager")
	}
	for i, r := range m.TicketRules {
		if err := r.validate(m, c); err != nil {
			return fmt.Errorf("ticket rule %d: %w", i+1, err)
		}
		for _, other := range m.TicketRules[:i] {
			if r.ID == other.ID {
				return errors.New("duplicate ticket rule ID")
			}
			if r.Enabled && other.Enabled && r.Destination.Repository == other.Destination.Repository &&
				(r.Match == "project" || other.Match == "project" || len(r.Labels) == len(other.Labels) && (len(r.Labels) == 1 || (r.Match == "any") == (other.Match == "any")) &&
					!slices.ContainsFunc(r.Labels, func(label string) bool { return !slices.Contains(other.Labels, label) })) {
				return errors.New("choose distinct ticket filters for each rule in this project")
			}
		}
	}
	var expected []TicketRef
	parents := x.ticketParents()
	for _, t := range x.Tickets {
		if r, _ := m.ticketRule(t); r != nil && (t.Agent == "" || t.Agent == r.Destination.Agent) && ruleCandidate(m, t, parents[t.ID]) {
			expected = append(expected, TicketRef{t.ID, t.Rev})
		}
	}
	if !slices.Equal(expected, refs) {
		return errors.New("matching To do tickets changed. Review the current selection again")
	}
	return nil
}

// RuleForTicket is read-only. The daemon pins the base outside the store and
// calls QueueRuleTicket in a transaction to re-check the entire decision.
func (x *Image) RuleForTicket(t *Ticket, c Context) (*TicketRule, string) {
	return x.Manager(t.Manager).ruleForTicket(t, c, len(x.Children(t.ID)) > 0)
}

// RuleCandidate holds one read-only decision from the current Work snapshot.
// An empty rule with an empty hold clears a previous rule warning.
type RuleCandidate struct {
	Ticket *Ticket
	Rule   *TicketRule
	Hold   string
}

// RuleCandidates pre-indexes parents and managers once per pass so an
// idle loop over a large backlog does not scan every ticket for every rule.
func (x *Image) RuleCandidates(c Context) []RuleCandidate {
	managers := make(map[string]*Manager, len(x.Managers))
	for _, m := range x.Managers {
		managers[m.ID] = m
	}
	parents := x.ticketParents()
	var out []RuleCandidate
	for _, t := range x.Tickets {
		if t.State != "draft" {
			continue
		}
		r, hold := managers[t.Manager].ruleForTicket(t, c, parents[t.ID])
		if r != nil || hold != "" || strings.HasPrefix(t.Reason, RuleHoldPrefix) {
			out = append(out, RuleCandidate{t, r, hold})
		}
	}
	slices.SortStableFunc(out, func(a, b RuleCandidate) int { return b.Ticket.Priority - a.Ticket.Priority })
	return out
}

func (m *Manager) ruleForTicket(t *Ticket, c Context, hasChildren bool) (*TicketRule, string) {
	if m == nil || m.Paused || len(m.TicketRules) == 0 || !ruleCandidate(m, t, hasChildren) {
		return nil, ""
	}
	r, conflict := m.ticketRule(t)
	if r == nil && !conflict {
		return nil, ""
	}
	if conflict {
		return nil, "Multiple ticket rules match. Choose one set of labels or start manually."
	}
	if r.validate(m, c) != nil {
		return nil, "Check the ticket rule’s project and worker settings."
	}
	if t.Agent != "" && t.Agent != r.Destination.Agent {
		return nil, "The ticket agent differs from the checked worker. Use the project default or start manually."
	}
	if m.budgetUsed(c.Now) {
		return nil, "Waiting for the manager’s daily run limit to reset."
	}
	return r, ""
}

func (x *Image) QueueRuleTicket(ref TicketRef, managerRev int, rule string, c Context) error {
	t := x.Ticket(ref.ID)
	if t == nil || t.Rev != ref.Rev {
		return stale
	}
	r, _ := x.RuleForTicket(t, c)
	if r == nil || r.ID != rule {
		return stale
	}
	m := x.Manager(t.Manager)
	p := c.Projects[r.Destination.Repository]
	if m.Rev != managerRev || p.Commit == "" {
		return stale
	}
	if err := x.changeTicket(Change{Op: "start", TicketID: t.ID, Rev: t.Rev}, c); err != nil {
		return err
	}
	if x.Deliveries == nil {
		x.Deliveries = map[string]Delivery{}
	}
	x.Deliveries[t.ID] = Delivery{Ticket: t.ID, Manager: m.ID, Rule: r.ID, Mode: r.Mode, Rev: m.Rev, Project: p, Files: slices.Clone(r.Files)}
	t.Delivery = r.Mode
	m.chargeRun(c.Now)
	// changeTicket appends the approval event. Keep one receipt in the
	// ticket and automation history, without suggesting a human started it.
	e := &x.Events[len(x.Events)-1]
	e.Text = map[string]string{"worker": "Queued a local worker", "pr": "Queued a worker to open a pull request", "merge": "Queued a worker with permission to merge after checks"}[r.Mode]
	e.Run, e.Outcome = "Ticket rule · "+t.ID, "Queued"
	return nil
}
