package goal

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalGoalsMigrateWithoutChangingLinearOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "goals.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := New(testDraft(), "team", "project")
	if err != nil {
		t.Fatal(err)
	}
	legacy.Tracker = ""
	legacy, err = s.Save(legacy)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	draft := testDraft()
	draft.Tracker = TrackerLocal
	pin := SourcePin{Source: t.TempDir(), Target: "main", Commit: strings.Repeat("a", 40)}
	local, err := NewLocal(draft, map[string]SourcePin{draft.Project: pin})
	if err != nil {
		t.Fatal(err)
	}
	local, err = s.Save(local)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(path + ".pre-local")
	if err != nil || !bytes.Equal(backup, before) {
		t.Fatal("missing or changed migration backup", err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	g, ok := s.Get(local.ID)
	if !ok || !g.Local() || g.Parent.ID != "" || g.Tasks[0].Issue.ID != "" || g.Tasks[0].ID == g.Tasks[1].ID || g.Tasks[1].BlockedBy[0] != 1 || s.data.Version != 4 || !s.OwnsIssue(legacy.Tasks[0].Issue.ID) {
		t.Fatal("migration lost task identity, dependency or reservation")
	}
	if _, err := s.Save(legacy); err != nil || s.data.Version != 4 {
		t.Fatal("mixed workspace downgraded schema", err)
	}
	for _, version := range []int{1, 2, 3} {
		if err := validateSnapshot(snapshot{Version: version, Goals: s.data.Goals}); err == nil {
			t.Fatal("accepted local graph in legacy schema")
		}
	}
	for _, change := range []func(*Goal){
		func(g *Goal) { g.Tracker = "" },
		func(g *Goal) { g.Tracker = "unknown" },
		func(g *Goal) { g.Tasks[0].Issue.ID = legacy.Tasks[0].Issue.ID },
		func(g *Goal) { g.Sources = nil },
		func(g *Goal) { g.Tasks[0].ID = g.Tasks[1].ID },
	} {
		bad := copyGoal(g)
		change(&bad)
		if err := validateSnapshot(snapshot{Version: 4, Goals: map[string]Goal{bad.ID: bad}}); err == nil {
			t.Fatal("accepted corrupt local journal")
		}
	}
	pin.Commit = strings.Repeat("b", 40)
	g.Sources[g.Project] = pin
	if _, err := s.Save(g); err == nil {
		t.Fatal("replaced reviewed source pin")
	}
	legacy.Parent.ID = ""
	if err := validateSnapshot(snapshot{Version: 4, Goals: map[string]Goal{legacy.ID: legacy}}); err == nil {
		t.Fatal("lost placement inferred local")
	}
}

func TestGoalPublicationPreviewReflectsReservations(t *testing.T) {
	d := testDraft()
	d.MilestoneName = "Release"
	g, err := New(d, "team-id", "project-id")
	if err != nil {
		t.Fatal(err)
	}
	g.Tasks[0].Issue.Confirmed = true
	preview := strings.Join(g.PublicationPreview(), "\n")
	for _, want := range []string{"team-id", "project-id", "Release", g.Parent.ID, "Verify child issue #1", g.Tasks[0].Issue.ID, g.Tasks[1].Relations[0].ID, "#1 blocks #2"} {
		if !strings.Contains(preview, want) {
			t.Fatalf("missing %s in %s", want, preview)
		}
	}
	if len((Goal{Tracker: TrackerLocal, State: "draft"}).PublicationPreview()) != 0 {
		t.Fatal("local goal offered Linear actions")
	}
}
