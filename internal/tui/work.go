package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

// Work reads the same daemon snapshot as the CLI. Keep selection stable by
// record ID when a new ticket appears above the cursor or a manager is removed.
type workModel struct {
	back, gen, scroll, session int
	loading, detail            bool
	selected, err              string
	rows                       []workRow
	data                       work.Snapshot
}

type workRow struct {
	id, title string
	manager   *work.Manager
	ticket    *work.Ticket
}

type workMsg struct {
	gen  int
	data work.Snapshot
	err  string
}

func (m *rootModel) enterWork() (tea.Model, tea.Cmd) {
	m.work = workModel{back: m.view, gen: m.work.gen}
	m.view = viewWork
	return m, m.refreshWork()
}

func (m *rootModel) refreshWork() tea.Cmd {
	v := &m.work
	if v.loading {
		return nil
	}
	v.loading = true
	v.gen++
	gen := v.gen
	return func() tea.Msg {
		msg := workMsg{gen: gen}
		resp, err := requestFn(protocol.Request{Cmd: "work"})
		if err != nil {
			msg.err = err.Error()
		} else if !resp.OK {
			msg.err = resp.Error
			if msg.err == "" {
				msg.err = "Work unavailable. Check your daemon version."
			}
		} else if err := json.Unmarshal(resp.Data, &msg.data); err != nil {
			msg.err = err.Error()
		}
		return msg
	}
}

func (v *workModel) index() int {
	return slices.IndexFunc(v.rows, func(r workRow) bool { return r.id == v.selected })
}

func (m *rootModel) handleWork(msg workMsg) {
	v := &m.work
	if m.view != viewWork || msg.gen != v.gen {
		return
	}
	v.loading, v.err = false, msg.err
	if v.err != "" {
		return
	}
	v.data = msg.data
	v.rows = nil
	byManager := map[string][]*work.Ticket{}
	for _, t := range v.data.Tickets {
		if t != nil {
			byManager[t.Manager] = append(byManager[t.Manager], t)
		}
	}
	for _, manager := range v.data.Managers {
		if manager == nil {
			continue
		}
		scope := strings.Join(manager.Projects, ", ")
		if manager.All {
			scope = "all projects"
		}
		if len(manager.Exclude) > 0 {
			scope += " except " + strings.Join(manager.Exclude, ", ")
		}
		state := "active"
		if manager.Paused {
			state = "paused"
		} else if manager.Busy {
			state = "busy"
		}
		title := fmt.Sprintf("%s · %s · %s · %s", manager.Name, manager.ID, state, scope)
		v.rows = append(v.rows, workRow{id: manager.ID, title: title, manager: manager})
		for _, t := range byManager[manager.ID] {
			title := fmt.Sprintf("  %s · %s", t.ID, t.State)
			if t.Reason != "" {
				title += " · " + t.Reason
			}
			title += " · " + t.Title
			if t.Parent != "" {
				title += " (under " + t.Parent + ")"
			}
			v.rows = append(v.rows, workRow{id: t.ID, title: title, ticket: t})
		}
	}
	if v.index() < 0 {
		v.detail, v.scroll, v.session, v.selected = false, 0, 0, ""
		if len(v.rows) > 0 {
			v.selected = v.rows[0].id
		}
	}
}

func (m *rootModel) updateWork(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	v := &m.work
	i := v.index()
	switch k.String() {
	case "esc", "left", "h":
		if v.detail {
			v.detail, v.scroll = false, 0
		} else {
			m.view = v.back
		}
	case "q":
		m.closeAllTerms()
		return m, tea.Quit
	case "r":
		return m, m.refreshWork()
	case "enter", "right", "l":
		if i >= 0 {
			v.detail, v.scroll = !v.detail, 0
		}
	case "up", "k", "down", "j", "tab", "shift+tab":
		step := 1
		if k.String() == "up" || k.String() == "k" || k.String() == "shift+tab" {
			step = -1
		}
		if v.detail && !strings.Contains(k.String(), "tab") {
			v.scroll = max(0, v.scroll+step)
		} else if i >= 0 && i+step >= 0 && i+step < len(v.rows) {
			v.selected, v.scroll, v.session = v.rows[i+step].id, 0, 0
		}
	case "s", "[", "]":
		if i < 0 || v.rows[i].ticket == nil {
			return m, nil
		}
		ids := v.rows[i].ticket.Sessions
		if len(ids) == 0 {
			return m, nil
		}
		if k.String() == "[" {
			v.session = min(len(ids)-1, v.session+1)
			return m, nil
		}
		if k.String() == "]" {
			v.session = max(0, v.session-1)
			return m, nil
		}
		id := ids[max(0, len(ids)-1-v.session)]
		// Avoid opening a different session if an old attempt has been pruned.
		if m.sessions.data == nil || indexOfID(m.sessions.data.Sessions, id) < 0 {
			v.err = "Session unavailable: " + id
			return m, fetchSessionsCmd
		}
		m.sessions.filter = Filter{}
		m.sessions.selID = id
		m.sessions.cursor = indexOfID(m.sessions.data.Sessions, id)
		return m.openGlobalSessions()
	}
	return m, nil
}

func (v *workModel) details(row workRow) []string {
	body := []string{row.title}
	if t := row.ticket; t != nil {
		body = append(body, fmt.Sprintf("Revision %d · %s · %s · %d/%d launches", t.Rev, t.Manager, strings.Join(t.Projects, ", "), t.Attempts, t.Limit))
		if len(t.Sessions) > 0 {
			body = append(body, "Session · "+t.Sessions[max(0, len(t.Sessions)-1-v.session)])
		}
		if len(t.After) > 0 {
			body = append(body, "After · "+strings.Join(t.After, ", "))
		}
		body = append(body, "Brief · "+t.Brief, "Acceptance · "+t.Criteria)
		if t.Evidence != "" {
			body = append(body, "Evidence · "+t.Evidence)
		}
		for _, r := range v.rows {
			if r.ticket != nil && r.ticket.Parent == t.ID {
				body = append(body, r.title)
			}
		}
	} else if a := row.manager; a != nil {
		body = append(body, fmt.Sprintf("Revision %d · %s", a.Rev, a.Instructions))
		if a.Memory != "" {
			body = append(body, "Memory · "+a.Memory)
		}
		if a.Interval != 0 {
			body = append(body, fmt.Sprintf("Every %d min · %s", a.Interval, a.Routine))
		}
	}
	for i := len(v.data.Events) - 1; i >= 0; i-- {
		e := v.data.Events[i]
		if e.Manager == row.id || e.Ticket == row.id {
			body = append(body, e.At+" · "+e.Kind+" · "+e.Text)
		}
	}
	return body
}

func (m *rootModel) workLines() []string {
	v := &m.work
	w, h := m.width, m.height
	if w <= 0 {
		w = 100
	}
	if h <= 0 {
		h = 24
	}
	out := []string{m.vitalsBar(w), previewLine(titleStyle.Render("Work · Managers and local tickets"), w)}
	height := max(1, h-4)
	var body []string
	keys := "↑↓ move · enter inspect · s session · r refresh · esc back"
	i := v.index()
	switch {
	case i < 0 && v.loading:
		body = append(body, "Loading work…")
	case i < 0 && v.err == "":
		body = append(body, "No managers yet. Create one in Work or run lola work manager create --help.")
	case v.detail && i >= 0:
		keys = "↑↓ scroll · tab next · [ ] attempt · s session · esc back"
		style := lipgloss.NewStyle().Width(w)
		for _, s := range v.details(v.rows[i]) {
			body = append(body, strings.Split(style.Render(goalText(s)), "\n")...)
		}
		v.scroll = min(v.scroll, max(0, len(body)-height))
		body = body[v.scroll:]
	default:
		start := max(0, i-height+1)
		for j, row := range v.rows[start:] {
			line := goalText(row.title)
			if j+start == i {
				line = selStyle.Render("› " + line)
			} else {
				line = "  " + line
			}
			body = append(body, line)
			if len(body) == height {
				break
			}
		}
	}
	for _, s := range body[:min(height, len(body))] {
		out = append(out, previewLine(s, w))
	}
	for len(out) < h-2 {
		out = append(out, "")
	}
	out = append(out, previewLine(badText.Render(goalText(v.err)), w), previewLine(faintText.Render(keys), w))
	return fitHeight(out, h)
}
