package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

func runWorkCLI(input string, args ...string) (string, error) {
	c := workCmd()
	c.SetIn(strings.NewReader(input))
	c.SetArgs(args)
	var out bytes.Buffer
	c.SetOut(&out)
	c.SetErr(io.Discard)
	c.SilenceUsage = true
	err := c.Execute()
	return out.String(), err
}

// Run through the same revision and request checks as the daemon, with a
// private store and no live agent providers or daemon socket.
func TestWorkCLI(t *testing.T) {
	store, err := work.Open(filepath.Join(t.TempDir(), "work.json"))
	if err != nil {
		t.Fatal(err)
	}
	old := workRequest
	t.Cleanup(func() { workRequest = old })
	workRequest = func(req protocol.Request) (json.RawMessage, error) {
		switch req.Cmd {
		case "work":
		case "workChange":
			var a work.Change
			if err := json.Unmarshal(req.Args, &a); err != nil {
				return nil, err
			}
			c := work.Context{Now: time.Now(), Projects: map[string]work.Project{"web": {ID: "web"}, "api": {ID: "api"}}}
			err := store.Update(func(x *work.Image) error { return x.Apply(a, c) })
			if err != nil && !errors.Is(err, work.Unchanged) {
				return nil, err
			}
		default:
			t.Fatalf("unexpected command %q", req.Cmd)
		}
		return json.Marshal(store.View().Snapshot)
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := runWorkCLI("", args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	run("manager", "create", "Release", "--project", "web,api", "--request", "create-1")
	run("manager", "create", "Release", "--project", "web,api", "--request", "create-1")
	run("manager", "create", "General", "--all", "--exclude", "api", "--watch")
	if store.View().Manager("manager-1").Watch || !store.View().Manager("manager-2").Watch {
		t.Fatal("expected local watch only on explicit opt-in")
	}
	run("manager", "create", "Research", "--all", "--web", "--dependabot")
	research := store.View().Manager("manager-3")
	if research.Capabilities == nil || !research.Capabilities.Web || !research.Capabilities.Dependabot || research.Web || research.Dependabot || research.Routine != "" {
		t.Fatalf("access alone configured a report: %+v", research)
	}
	run("manager", "create", "Incidents", "--all", "--routine", "Check failures", "--dependabot", "--on-ci", "--daily-runs", "4")
	incidents := store.View().Manager("manager-4")
	if incidents.Capabilities == nil || !incidents.Capabilities.Dependabot || !incidents.Dependabot || incidents.Watch || !incidents.OnCI {
		t.Fatalf("unexpected report inputs or watch settings: %+v", incidents)
	}
	if got := run("list"); !strings.Contains(got, "web,api") || !strings.Contains(got, "all except api") {
		t.Fatal(got)
	}
	run("ticket", "create", "Health check", "--manager", "manager-1", "--project", "web", "--brief", "Render status", "--criteria", "Tested")
	run("ticket", "edit", "LOL-1", "--rev", "1", "--title", "Show health", "--label", "ui")
	got := store.View().Ticket("LOL-1")
	if got.Rev != 2 || got.Title != "Show health" || got.Brief != "Render status" || got.Criteria != "Tested" || len(got.Labels) != 1 {
		t.Fatalf("bad edit: %+v", got)
	}
	if _, err := runWorkCLI("", "start", "LOL-1", "--rev", "1"); err == nil {
		t.Fatal("approved a stale revision")
	}
	run("start", "LOL-1", "--rev", "2")
	if store.View().Ticket("LOL-1").State != "ready" {
		t.Fatal("did not queue a worker")
	}
	run("chat", "manager-1", "Progress?", "--ticket", "LOL-1")
	run("plan", "manager-2", "Review README")
	if len(store.View().Queue) != 2 || store.View().Queue[1].Op != "plan" {
		t.Fatal("turns not queued")
	}
	out := run("show", "manager-1", "--json")
	if !json.Valid([]byte(out)) || !strings.Contains(out, "Progress?") || strings.Contains(out, "Review README") {
		t.Fatalf("unexpected conversation %s", out)
	}
	_, err = runWorkCLI(`{"op":"pause","managerId":"manager-2","rev":1}`, "change", "-")
	if err != nil || !store.View().Manager("manager-2").Paused {
		t.Fatalf("stdin: %v", err)
	}
}

func TestWorkCLIRejectsInvalidInputBeforeSocket(t *testing.T) {
	old := workRequest
	t.Cleanup(func() { workRequest = old })
	workRequest = func(protocol.Request) (json.RawMessage, error) { t.Fatal("unexpected daemon request"); return nil, nil }
	for _, args := range [][]string{
		{"manager", "create", "No scope"},
		{"manager", "create", "Ambiguous", "--all", "--project", "api"},
		{"ticket", "create", "No manager"},
		{"ticket", "edit", "LOL-1", "--brief", "No revision"},
		{"start", "LOL-1"}, {"start", "LOL-1", "--rev", "0"},
		{"change", `{"op":"start","typo":1}`}, {"change", `{}{}`},
		{"change", `{"op":"chat","request":"old"}`, "--request", "new"},
	} {
		if _, err := runWorkCLI("", args...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
