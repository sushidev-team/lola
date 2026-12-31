package work

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Additional reports share their manager's authorization, queue and daily cap.
// Only the daemon advances their clocks and pending flags.
type Automation struct {
	TicketLabels []string    `json:"ticketLabels,omitempty"`
	AlsoOn       string      `json:"alsoOn,omitempty"`
	ReportDays   []int       `json:"reportDays,omitempty"`
	MonthDay     int         `json:"monthDay,omitempty"`
	ReportTimes  []string    `json:"reportTimes,omitempty"`
	Interval     int         `json:"interval,omitempty"`
	Web          bool        `json:"web,omitempty"`
	LegacyPages  string      `json:"pages,omitempty"` // Previous fixed watches require explicit reconfiguration.
	Output       string      `json:"output,omitempty"`
	Destination  Destination `json:"destination,omitzero"`
	Name         string      `json:"name"`
	Prompt       string      `json:"prompt"`
	Trigger      string      `json:"trigger"`
	At           string      `json:"at,omitempty"`
	Dependabot   bool        `json:"dependabot,omitempty"`
	Disabled     bool        `json:"disabled,omitempty"`
	LastRun      string      `json:"lastRun,omitempty"`
	Pending      bool        `json:"pending,omitempty"`
}

func (m *Manager) resetReports(now time.Time) {
	for i := range m.Automations {
		a := &m.Automations[i]
		a.LastRun = stamp(now)
		a.Pending = false
	}
}

// Both the selector and the source of labels are permissions. Older clients
// that do not know about them must not silently remove or replace either.
func (m *Manager) hasTicketPolicy() bool {
	return m != nil && (len(m.TicketRules) > 0 || len(m.TicketLabels) > 0 || slices.ContainsFunc(m.Automations, func(a Automation) bool {
		return len(a.TicketLabels) > 0
	}))
}

// Destination pins the repository and the displayed Linear placement. The
// daemon also checks the underlying IDs against the token before every write.
type Destination struct {
	Agent      string `json:"agent,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Severity   string `json:"severity,omitempty"`
	Repository string `json:"repository"`
	Team       string `json:"team"`
	Project    string `json:"project"`
	Token      string `json:"token"`
}

func (m *Manager) validateOutput(c Context, mode string, target Destination, enabled bool) error {
	if len(m.TicketLabels) > 0 && (mode != "lola" || !validRuleLabels(m.TicketLabels)) {
		return errors.New("choose up to 20 distinct labels for automatic Lola tickets only")
	}
	switch mode {
	case "", "review":
	case "worker", "pr", "merge":
		return m.validateDelivery(c, mode, target, enabled)
	case "lola", "linear":
		if enabled && m.DailyRuns == 0 {
			return errors.New("automatic creation needs a daily run limit")
		}
		if mode == "linear" {
			p := c.Projects[target.Repository]
			if !m.Allows(p) || p.IsStack || p.Stack != "" || target.Token == "" || target.Team == "" || !valid(target.Token, 128) || !valid(target.Team, 512) || !valid(target.Project, 512) {
				return errors.New("check the Linear destination for a repository in scope")
			}
			return nil
		}
	default:
		return errors.New("unknown report output")
	}
	if target != (Destination{}) {
		return errors.New("only automatic Linear issues take a destination")
	}
	return nil
}

func (m *Manager) validateSchedule() error {
	if m.MonthDay < 0 || m.MonthDay > 31 || (m.MonthDay != 0 && len(m.ReportDays) > 0) || ((m.MonthDay != 0 || len(m.ReportDays) > 0) && (len(m.ReportTimes) == 0 || m.WeekdaysOnly)) {
		return errors.New("choose one calendar schedule with local times")
	}
	m.ReportDays = slices.Clone(m.ReportDays)
	slices.Sort(m.ReportDays)
	for i, day := range m.ReportDays {
		if day < 0 || day > 6 || (i > 0 && m.ReportDays[i-1] == day) {
			return errors.New("choose distinct days of the week")
		}
	}
	if m.WeekdaysOnly && len(m.ReportTimes) == 0 {
		return errors.New("choose a weekday report time")
	}
	if len(m.ReportTimes) > 0 {
		if m.Interval != 0 || m.Routine == "" || len(m.ReportTimes) > 8 {
			return errors.New("choose a prompt and up to eight report times without an interval")
		}
		m.ReportTimes = slices.Clone(m.ReportTimes)
		slices.Sort(m.ReportTimes)
		for i, clock := range m.ReportTimes {
			if _, err := time.Parse("15:04", clock); err != nil || len(clock) != 5 || (i > 0 && clock == m.ReportTimes[i-1]) {
				return errors.New("choose distinct report times in HH:MM format")
			}
		}
	}
	if m.Interval != 0 && (m.Routine == "" || m.Interval < 15 || m.Interval > 10080) {
		return errors.New("choose a routine and an interval of 15 to 10080 minutes")
	}
	return nil
}

func (m *Manager) matchesDay(now time.Time) bool {
	if m.MonthDay != 0 {
		last := time.Date(now.Year(), now.Month()+1, 0, 12, 0, 0, 0, now.Location()).Day()
		return now.Day() == min(last, m.MonthDay)
	}
	if len(m.ReportDays) > 0 {
		return slices.Contains(m.ReportDays, int(now.Weekday()))
	}
	return !m.WeekdaysOnly || now.Weekday() != time.Saturday && now.Weekday() != time.Sunday
}

func (m *Manager) automatic() bool {
	return m.Interval != 0 || len(m.ReportTimes) > 0 || m.OnAttention || m.OnCI
}

func (m *Manager) validateReports(c Context) error {
	m.RoutineName = strings.TrimSpace(m.RoutineName)
	if !valid(m.RoutineName, 80) {
		return errors.New("choose an automation name of up to 80 characters")
	}
	if err := m.validateOutput(c, m.Output, m.Destination, m.automatic() && m.routineHold() == nil); err != nil {
		return err
	}
	if (m.Web || m.Output != "") && m.Routine == "" {
		return errors.New("web research and proposals need a report prompt")
	}
	if len(m.Automations) > 8 {
		return errors.New("choose up to eight additional reports")
	}
	names := map[string]bool{strings.ToLower(m.RoutineName): true}
	for i := range m.Automations {
		a := &m.Automations[i]
		a.Name = strings.TrimSpace(a.Name)
		a.Prompt = strings.TrimSpace(a.Prompt)
		key := strings.ToLower(a.Name)
		if a.Name == "" || names[key] || !valid(a.Name, 80) || a.Prompt == "" || !valid(a.Prompt, 4000) {
			return errors.New("each report needs a unique name and a prompt")
		}
		names[key] = true
		if a.AlsoOn != "" && a.AlsoOn != "ci" && a.AlsoOn != "attention" {
			return errors.New("choose CI failures or attention alerts as the additional trigger")
		}
		switch a.Trigger {
		case "daily", "weekdays", "weekly", "monthly":
			if (a.Trigger == "weekly") != (len(a.ReportDays) > 0) || (a.Trigger == "monthly") != (a.MonthDay != 0) || a.Interval != 0 {
				return errors.New("check the days for this schedule")
			}
			// Older named reports store one clock in At.
			if len(a.ReportTimes) == 0 {
				a.ReportTimes = []string{a.At}
			}
		case "interval":
			if a.Interval == 0 || len(a.ReportTimes) > 0 || len(a.ReportDays) > 0 || a.MonthDay != 0 {
				return errors.New("choose a repeat interval")
			}
		case "manual", "ci", "attention":
			if a.AlsoOn != "" || a.Interval != 0 || len(a.ReportTimes) > 0 || len(a.ReportDays) > 0 || a.MonthDay != 0 || (a.Trigger == "manual" && a.At != "") {
				return errors.New("choose a single trigger")
			}
		default:
			return errors.New("unknown report trigger")
		}
		r := m.report(*a)
		active := r.automatic() && r.routineHold() == nil
		if err := r.validateOutput(c, a.Output, a.Destination, active); err != nil {
			return err
		}
		if (r.OnCI || r.OnAttention) && active && m.DailyRuns == 0 {
			return errors.New("alert reports require a daily limit")
		}
		if err := r.validateSchedule(); err != nil {
			return err
		}
		a.ReportTimes, a.ReportDays, a.At = r.ReportTimes, r.ReportDays, ""
		if len(a.ReportTimes) > 0 {
			a.At = a.ReportTimes[0]
		}
	}
	m.resetReports(c.Now)
	return nil
}

// An empty name identifies the original manager routine. A renamed or
// removed automation must never fall back to that routine's permissions.
func (m *Manager) reportByName(name string) (Manager, bool) {
	if name == "" {
		return *m, true
	}
	for _, a := range m.Automations {
		if a.Name == name {
			return m.report(a), true
		}
	}
	return Manager{}, false
}

func (m *Manager) report(a Automation) Manager {
	r := *m
	r.Automations = nil
	r.RoutineName, r.RoutineDisabled = a.Name, a.Disabled
	r.Web, r.Output, r.Destination = a.Web, a.Output, a.Destination
	r.TicketLabels = a.TicketLabels
	r.LegacyPages = a.LegacyPages
	r.Routine, r.LastRun, r.Dependabot = a.Prompt, a.LastRun, a.Dependabot
	r.Interval, r.ReportTimes, r.ReportDays, r.MonthDay = a.Interval, a.ReportTimes, a.ReportDays, a.MonthDay
	r.WeekdaysOnly = a.Trigger == "weekdays"
	if len(r.ReportTimes) == 0 && (a.Trigger == "daily" || r.WeekdaysOnly) {
		r.ReportTimes = []string{a.At}
	}
	r.OnAttention, r.OnCI = a.Trigger == "attention" || a.AlsoOn == "attention", a.Trigger == "ci" || a.AlsoOn == "ci"
	r.AttentionPending = a.Pending
	r.Paused = m.Paused || a.Disabled
	return r
}

// Check the selected routine, never the union of a manager's sources. A
// partial grant holds the whole report, including its creation permissions.
func (m Manager) routineHold() error {
	if m.RoutineDisabled {
		return errors.New("resume this automation before running it")
	}
	if m.LegacyPages != "" {
		return errors.New("replace the retired page watch in manager settings first")
	}
	if p := m.Capabilities; p != nil {
		if m.Web && !p.Web {
			return errors.New("enable web search in manager capabilities or remove it from this automation")
		}
		if m.Dependabot && !p.Dependabot {
			return errors.New("enable dependency alerts in manager capabilities or remove this input from the automation")
		}
	}
	return nil
}

// CheckReport also guards persisted queue entries before any provider call.
// Neither a legacy manager nor a granted capability is a blanket opt-in.
func (q Turn) CheckReport(m *Manager) error {
	if q.Op != "run" {
		if q.Web || q.WithAlerts || q.Pages != "" || q.Preview != "" || WorkerOutput(q.Output) {
			return stale
		}
		return nil
	}
	if m == nil || m.ID != q.Manager || m.Paused || m.Rev != q.Rev {
		return stale
	}
	r, ok := m.reportByName(q.Report)
	if !ok {
		return stale
	}
	if err := r.routineHold(); err != nil {
		return err
	}
	if q.Pages != "" || q.Web != r.Web || (q.Web && q.Text != r.Routine) || q.UsesAlerts(m) != r.Dependabot {
		return stale
	}
	if q.Preview != "" && (q.Output != "review" || !WorkerOutput(q.Preview) || q.Preview != r.Output || q.Destination != r.Destination) {
		return stale
	}
	if (q.Preview != "" || WorkerOutput(q.Output)) && (q.Text != r.Routine || q.Ticket != "" || q.ReplyID != 0) {
		return stale
	}
	if (q.Output == "lola" || q.Output == "linear" || WorkerOutput(q.Output)) && (!r.automatic() || q.Output != r.Output || q.Destination != r.Destination) {
		return stale
	}
	return nil
}

func (m *Manager) listens() bool {
	if m.Watch || (m.OnAttention || m.OnCI) && m.routineHold() == nil {
		return true
	}
	for _, a := range m.Automations {
		if (a.Trigger == "ci" || a.Trigger == "attention" || a.AlsoOn != "") && m.report(a).routineHold() == nil {
			return true
		}
	}
	return false
}
func (m *Manager) signal(trigger string) {
	if (trigger == "ci" && m.OnCI || trigger == "attention" && m.OnAttention) && m.routineHold() == nil {
		m.AttentionPending = true
	}
	for i, a := range m.Automations {
		if (a.Trigger == trigger || a.AlsoOn == trigger) && m.report(a).routineHold() == nil {
			m.Automations[i].Pending = true
		}
	}
}

func (x *Image) runState(q Turn, state string) {
	for i := len(x.Events) - 1; i >= 0; i-- {
		e := &x.Events[i]
		if e.ID == q.EventID && e.Manager == q.Manager {
			if e.Run != "" {
				e.Outcome = state
			}
			return
		}
		if e.ID < q.EventID {
			return
		}
	}
}

func (q Turn) UsesAlerts(m *Manager) bool {
	return q.Op == "run" && (q.WithAlerts || q.Report == "" && m.Dependabot)
}
