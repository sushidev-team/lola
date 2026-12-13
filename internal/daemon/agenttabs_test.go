package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/usage"
)

func TestClosePrimaryShellKeepsCheckoutAndOtherTabs(t *testing.T) {
	d := newTestDaemon(t, nativeTestConfig(nativePoll("p1")), &linear.Fake{}, &fakeNative{})
	owner := session.Session{ID: "lola-local-shell", Source: "native", Location: "checkout", Kind: session.KindLocal, Worktree: t.TempDir(), Agentless: true}
	child := session.Session{ID: "lola-local-agent", Source: "native", AgentTabParent: owner.ID}
	tm := newFakeDevTmux(owner.ID, child.ID, owner.ID+"-ssh-1", owner.ID+"-shell-1")
	d.devTmux = func() devTmux { return tm }
	d.listTmuxSessions = tm.ListSessions
	d.sessions.Upsert(owner)
	d.sessions.Upsert(child)
	if _, err := d.handleClosePrimaryShell(t.Context(), child.ID); err == nil || len(tm.tree) > 0 {
		t.Fatal("agent accepted as original shell")
	}
	out, err := d.handleClosePrimaryShell(t.Context(), owner.ID)
	if err != nil || out.Removed || !slices.Equal(tm.tree, []string{owner.ID}) {
		t.Fatal(out, err, tm.tree)
	}
	if got, ok := d.sessions.Get(owner.ID); !ok || !got.PrimaryShellClosed || got.Worktree != owner.Worktree {
		t.Fatal(got)
	}
	if _, err := os.Stat(owner.Worktree); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{child.ID, owner.ID + "-ssh-1", owner.ID + "-shell-1"} {
		if !tm.Has(t.Context(), name) {
			t.Fatalf("%s was closed", name)
		}
	}
	d.sessions.Delete(child.ID)
	out, err = d.handleCloseExitedTemporary(t.Context(), owner.ID)
	if err != nil || out.Removed {
		t.Fatal("remaining terminals lost", out, err)
	}
	delete(tm.sessions, owner.ID+"-shell-1")
	delete(tm.sessions, owner.ID+"-ssh-1")
	out, err = d.handleCloseExitedTemporary(t.Context(), owner.ID)
	if err != nil || !out.Removed {
		t.Fatal("empty shell session not retired", out, err)
	}
	if _, err := os.Stat(owner.Worktree); err != nil {
		t.Fatal(err)
	}
}

func TestAgentTabsShareCheckoutAndCloseIndependently(t *testing.T) {
	nat := &fakeNative{}
	d := newTestDaemon(t, nativeTestConfig(nativePoll("p1")), &linear.Fake{}, nat)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	owner := session.Session{ID: "original", Project: "p1", Source: "native", Kind: session.KindPR, Agent: "codex", Worktree: dir}
	d.sessions.Upsert(owner)
	args := protocol.OpenManualArgs{ParentSession: owner.ID, Location: runtime.LocationAgentTab}
	ctx := context.Background()
	first, err := d.handleOpenManual(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	second, err := d.handleOpenManual(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if first.SessionID == second.SessionID || first.Worktree != dir || second.Worktree != dir {
		t.Fatal(first, second)
	}
	for _, id := range []string{first.SessionID, second.SessionID} {
		tab, ok := d.sessions.Get(id)
		if !ok || tab.Agent != owner.Agent || tab.AgentTabParent != owner.ID || tab.TmuxName != id || tab.OwnsBranch() {
			t.Fatal(tab)
		}
	}
	if _, err := d.handleKill(ctx, first.SessionID, false, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.sessions.Get(owner.ID); !ok {
		t.Fatal("owner removed")
	}
	if _, ok := d.sessions.Get(second.SessionID); !ok {
		t.Fatal("sibling removed")
	}
	d.cfg.ProjectByName(owner.Project).Sandbox = config.SandboxDocker
	if _, err := d.handleOpenManual(ctx, args); err == nil {
		t.Fatal("opened a tab without verifying the original host launch")
	}
	nat.alive = map[string]bool{owner.ID: true}
	d.syncGitPins()
	var binary string
	d.runtimeHealth = func(bin string) error { binary = bin; return nil }
	inherited, err := d.handleOpenManual(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	tab, ok := d.sessions.Get(inherited.SessionID)
	if !ok || tab.Sandbox != "" || tab.Worktree != dir || binary != owner.Agent {
		t.Fatalf("expected host agent %s in %s, got binary %s, tab %+v", owner.Agent, dir, binary, tab)
	}

	unrelated := session.Session{ID: "other", Project: owner.Project, Worktree: dir}
	d.sessions.Upsert(unrelated)
	result, err := d.handleKill(ctx, owner.ID, false, false)
	if err != nil || !result.Removed {
		t.Fatalf("kill owner: %+v, %v", result, err)
	}
	calls := nat.killCalls()
	if len(calls) != 4 || calls[3] != (nativeKillCall{id: owner.ID, removeWorktree: true}) {
		t.Fatalf("expected the owner to be removed last: %+v", calls)
	}
	for _, id := range []string{second.SessionID, inherited.SessionID} {
		if !slices.Contains(calls[1:3], nativeKillCall{id: id, removeWorktree: true}) {
			t.Fatalf("agent tab %s was not closed: %+v", id, calls)
		}
	}
	if remaining := d.sessions.Snapshot(); len(remaining) != 1 || remaining[0].ID != unrelated.ID {
		t.Fatalf("remaining sessions: %+v", remaining)
	}
}

func TestHostStackAgentTabBorrowsFolderAndSelectsAgent(t *testing.T) {
	cfg := nativeTestConfig(nativePoll("p1"))
	p := cfg.ProjectByName("p1")
	p.Kind = config.ProjectKindStack
	p.Path = ""
	d := newTestDaemon(t, cfg, &linear.Fake{}, &fakeNative{})
	dir := gitCanonical(t.TempDir())
	owner := session.Session{ID: "original", Project: p.Name, Source: "native", Kind: session.KindLinear,
		Agent: "claude", Worktree: dir, Stack: true, Apps: []session.App{{Name: "web", Worktree: filepath.Join(dir, "web")}}}
	d.sessions.Upsert(owner)
	if !d.sessionsData().Sessions[0].CanOpenAgentTab {
		t.Fatal("stack tab not offered")
	}
	var checked string
	d.runtimeHealth = func(bin string) error { checked = bin; return nil }
	args := protocol.OpenManualArgs{ParentSession: owner.ID, Location: runtime.LocationAgentTab, AgentKind: "codex", Agent: true}
	result, err := d.handleOpenManual(t.Context(), args)
	if err != nil {
		t.Fatal(err)
	}
	tab, ok := d.sessions.Get(result.SessionID)
	if !ok || tab.AgentTabParent != owner.ID || tab.Worktree != dir || tab.Agent != "codex" || checked != "codex" ||
		tab.Stack || tab.OwnsBranch() || tab.Branch != "" {
		t.Fatalf("unexpected tab %+v, checked %q", tab, checked)
	}
	if original, _ := d.sessions.Get(owner.ID); original.Agent != "claude" || len(original.Apps) != 1 {
		t.Fatal("changed the original agent or stack")
	}
	for _, kind := range []string{"opencode", "unknown"} {
		args.AgentKind = kind
		if _, err := d.handleOpenManual(t.Context(), args); err == nil {
			t.Fatalf("accepted %s tab", kind)
		}
	}
	args.AgentKind = "codex"
	p.Sandbox = config.SandboxDocker
	if _, err := d.handleOpenManual(t.Context(), args); err == nil {
		t.Fatal("launched a host tab after switching to Docker")
	}
	if _, err := d.handleRevive(t.Context(), tab.ID); err == nil {
		t.Fatal("revived a host tab after switching to Docker")
	}
	p.Sandbox = ""
	owner.Sandbox = config.SandboxDocker
	if agentTabKind(owner, cfg) != "" {
		t.Fatal("offered a host tab on a Docker stack")
	}
}

func TestKillOwnerRetriesFailedAgentTabBeforeRemovingCheckout(t *testing.T) {
	nat := &fakeNative{killErr: errors.New("tab still running")}
	d := newTestDaemon(t, nativeTestConfig(nativePoll("p1")), &linear.Fake{}, nat)
	owner := nativeSess("FE-1", "working")
	tab := session.Session{ID: "tab", Project: owner.Project, Kind: session.KindLocal, AgentTabParent: owner.ID}
	d.sessions.Upsert(owner)
	d.sessions.Upsert(tab)

	if _, err := d.handleKill(t.Context(), owner.ID, true, false); !errors.Is(err, nat.killErr) {
		t.Fatalf("kill owner: %v", err)
	}
	closeTab := nativeKillCall{id: tab.ID, removeWorktree: true}
	if calls := nat.killCalls(); !slices.Equal(calls, []nativeKillCall{closeTab}) || len(d.sessions.Snapshot()) != 2 {
		t.Fatalf("failed tab shutdown must keep both sessions: %+v", calls)
	}
	nat.killErr = nil
	if _, err := d.handleKill(t.Context(), owner.ID, true, false); err != nil {
		t.Fatal(err)
	}
	want := []nativeKillCall{closeTab, closeTab, {id: owner.ID, removeWorktree: true, force: true}}
	if calls := nat.killCalls(); !slices.Equal(calls, want) || len(d.sessions.Snapshot()) != 0 {
		t.Fatalf("retry: got %+v, want %+v", calls, want)
	}
}

func TestAgentTabReadsOnlyItsConversation(t *testing.T) {
	r := newFeedRig(t)
	tab := r.s
	tab.ID, tab.TmuxName, tab.AgentTabParent = "second", "second", r.s.ID
	tab.AgentCWD = filepath.Join(r.d.home, "local-sessions", tab.ID, "work")
	r.d.sessions.Upsert(tab)
	child := feedRig{d: r.d, s: tab, path: filepath.Join(usage.SlugDir(usage.ProjectsRoot(), tab.AgentCWD), feedSeg)}
	if err := os.MkdirAll(filepath.Dir(child.path), 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.write(t, feedText("one", "primary only", now))
	child.write(t, feedText("two", "second only", now))
	for _, test := range []struct {
		rig  *feedRig
		text string
	}{{r, "primary only"}, {&child, "second only"}} {
		items := test.rig.feed(t).Items
		if len(items) != 1 || items[0].Text != test.text {
			t.Fatalf("wrong transcript for %s: %+v", test.rig.s.ID, items)
		}
	}
}

func TestProjectShellCanHostAnAgentTab(t *testing.T) {
	nat := &fakeNative{}
	cfg := nativeTestConfig(nativePoll("p1"))
	p := cfg.ProjectByName("p1")
	cfg.Defaults.Agent = "codex"
	p.Agent = ""
	d := newTestDaemon(t, cfg, &linear.Fake{}, nat)
	owner := session.Session{ID: "shell", Source: "native", Project: "p1", Agentless: true,
		Kind: session.KindLocal, Location: "main", Worktree: t.TempDir()}
	d.sessions.Upsert(owner)
	result, err := d.handleOpenManual(t.Context(), protocol.OpenManualArgs{
		ParentSession: owner.ID, Location: runtime.LocationAgentTab,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := d.sessions.Get(owner.ID); !ok || !s.IsAgentless() {
		t.Fatal("shell was replaced")
	}
	if tab, ok := d.sessions.Get(result.SessionID); !ok || tab.Agent != "codex" || tab.AgentTabParent != owner.ID {
		t.Fatalf("wrong agent tab: %+v", tab)
	}
	if r, err := d.handleCloseExitedTemporary(t.Context(), owner.ID); err != nil || r.Removed {
		t.Fatalf("shell with an agent tab was retired: %+v, %v", r, err)
	}
	owner.Location = "checkout"
	if kind := agentTabKind(owner, cfg); kind != "codex" {
		t.Fatalf("checkout agent = %q", kind)
	}
	owner.Kind, owner.Location = session.KindPR, ""
	if kind := agentTabKind(owner, cfg); kind != "codex" {
		t.Fatalf("worktree agent = %q", kind)
	}
	p.Agent = "opencode"
	if agentTabKind(owner, cfg) != "" {
		t.Fatal("offered an unsupported conversation")
	}
	p.Agent, p.Sandbox = "claude", config.SandboxDocker
	if agentTabKind(owner, cfg) != "" {
		t.Fatal("sandboxed project offered a host agent on a shell")
	}
	p.Sandbox = ""
	owner.Kind, owner.Location = session.KindLocal, "temporary"
	if agentTabKind(owner, cfg) != "" {
		t.Fatal("temporary shell offered an agent tab")
	}
}
