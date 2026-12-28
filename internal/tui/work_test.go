package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

func TestWorkNavigationAndSelection(t *testing.T) {
	m := homeRoot(t)
	m.width, m.height = 72, 16
	var got []protocol.Request
	data := work.Snapshot{
		Managers: []*work.Manager{{ID: "manager-1", Name: "Release", All: true, Exclude: []string{"legacy"}}},
		Tickets:  []*work.Ticket{{ID: "LOL-1", Manager: "manager-1", Title: "API", Reason: "Waiting for LOL-2", State: "ready", Criteria: "Run tests", Sessions: []string{"first", "current"}}},
		Events:   []work.Event{{Manager: "manager-1", Kind: "reply", Text: "Draft\x1b[31m ready"}},
	}
	fakeRequest(t, &got, mustData(t, data), nil)
	_, cmd := m.Update(keyMsg("W"))
	if m.view != viewWork || cmd == nil {
		t.Fatal("no Work screen")
	}
	m.Update(cmd())
	if len(got) != 1 || got[0].Cmd != "work" || !strings.Contains(m.viewString(), "Waiting for LOL-2") {
		t.Fatalf("missing queue reason: %s", m.viewString())
	}
	m.Update(keyMsg("enter"))
	if !strings.Contains(m.viewString(), "Draft ready") || !strings.Contains(m.viewString(), "except legacy") {
		t.Fatalf("missing manager scope or unsafe text: %s", m.viewString())
	}
	m.Update(keyMsg("tab"))
	m.handleWork(workMsg{gen: m.work.gen - 1})
	if !strings.Contains(m.viewString(), "Run tests") || !strings.Contains(m.viewString(), "current") {
		t.Fatal("missing ticket details")
	}
	m.Update(keyMsg("["))
	m.sessions.filter = Filter{AttentionOnly: true}
	m.sessions.data = &protocol.SessionsData{Sessions: []protocol.SessionInfo{{ID: "current"}, {ID: "first"}}}
	m.Update(keyMsg("s"))
	if m.view != viewCockpit || m.focus != focusSessions || m.sessions.selID != "first" || m.sessions.selected().ID != "first" || m.sessions.filter != (Filter{}) {
		t.Fatal("did not open the selected session")
	}
}

func TestWorkCompactTerminalAndBack(t *testing.T) {
	m := homeRoot(t)
	m.width, m.height = 38, 8
	m.Update(keyMsg("W"))
	m.handleWork(workMsg{gen: m.work.gen, data: work.Snapshot{Managers: []*work.Manager{{ID: "manager-1", Name: "Release", Instructions: strings.Repeat("Long text ", 50)}}}})
	m.Update(keyMsg("enter"))
	m.Update(keyMsg("down"))
	lines := m.workLines()
	if len(lines) != m.height {
		t.Fatalf("height %d", len(lines))
	}
	for _, s := range lines {
		if lipgloss.Width(s) > m.width {
			t.Fatalf("overflow: %s", s)
		}
	}
	m.Update(keyMsg("esc"))
	m.Update(keyMsg("esc"))
	if m.view != viewHome {
		t.Fatal("did not return to projects")
	}
}
