package work

import (
	"errors"
	"strings"
	"time"
)

// Additional reports share their manager's authorization, queue and daily cap.
// Only the daemon advances their clocks and pending flags.
type Automation struct {
	Name       string `json:"name"`
	Prompt     string `json:"prompt"`
	Trigger    string `json:"trigger"`
	At         string `json:"at,omitempty"`
	Dependabot bool   `json:"dependabot,omitempty"`
	Disabled   bool   `json:"disabled,omitempty"`
	LastRun    string `json:"lastRun,omitempty"`
	Pending    bool   `json:"pending,omitempty"`
}

func (m *Manager) resetReports(now time.Time) {
	for i := range m.Automations {
		a := &m.Automations[i]
		a.LastRun = stamp(now)
		a.Pending = false
	}
}

func (m *Manager) validateReports(now time.Time) error {
	if len(m.Automations) > 8 {
		return errors.New("choose up to eight additional reports")
	}
	names := map[string]bool{}
	for i := range m.Automations {
		a := &m.Automations[i]
		a.Name = strings.TrimSpace(a.Name)
		a.Prompt = strings.TrimSpace(a.Prompt)
		key := strings.ToLower(a.Name)
		if a.Name == "" || names[key] || !valid(a.Name, 80) || a.Prompt == "" || !valid(a.Prompt, 4000) {
			return errors.New("each report needs a unique name and a prompt")
		}
		names[key] = true
		switch a.Trigger {
		case "daily", "weekdays":
			if _, err := time.Parse("15:04", a.At); err != nil || len(a.At) != 5 {
				return errors.New("choose a report time")
			}
		case "ci", "attention":
			if !a.Disabled && m.DailyRuns == 0 {
				return errors.New("alert reports require a daily limit")
			}
		default:
			return errors.New("unknown report trigger")
		}
	}
	m.resetReports(now)
	return nil
}

func (m *Manager) report(a Automation) Manager {
	r := *m
	r.Automations = nil
	r.Routine, r.LastRun, r.Dependabot = a.Prompt, a.LastRun, a.Dependabot
	r.Interval, r.ReportTimes = 0, nil
	r.WeekdaysOnly = a.Trigger == "weekdays"
	if a.Trigger == "daily" || r.WeekdaysOnly {
		r.ReportTimes = []string{a.At}
	}
	r.OnAttention, r.OnCI = a.Trigger == "attention", a.Trigger == "ci"
	r.Watch, r.AttentionPending = true, a.Pending
	r.Paused = m.Paused || a.Disabled
	return r
}

func (m *Manager) listens() bool {
	if m.Watch {
		return true
	}
	for _, a := range m.Automations {
		if !a.Disabled && (a.Trigger == "ci" || a.Trigger == "attention") {
			return true
		}
	}
	return false
}
func (m *Manager) signal(trigger string) {
	for i, a := range m.Automations {
		if !a.Disabled && a.Trigger == trigger {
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
