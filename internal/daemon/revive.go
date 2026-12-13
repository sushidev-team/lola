package daemon

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
)

// reviveExecTimeout bounds the tmux execs a revive drives (new-session +
// chrome), matching handleKill's discipline: a wedged tmux can never hang the
// socket handler goroutine that called handleRevive.
const reviveExecTimeout = 30 * time.Second

// handleRevive brings a dead session back on explicit request (cmd=revive):
// relaunch its coding agent on the worktree that was kept for inspection, so a
// pane that died — an instant launch failure, a crashed agent, a machine that
// slept — can be resumed instead of only re-dispatched from scratch. Claude
// resumes its prior conversation via --continue when a transcript exists
// (runtime.Revive decides); otherwise the agent restarts fresh on the same
// worktree.
//
// Guards: the session must be known and NOT already alive (reviving a live pane
// would spawn a second agent into the same worktree — the send-keys corruption
// class). On success the session is re-counted in the store (StatusWorking) and
// its issue's in-flight claim is re-established, mirroring Spawn's "mark
// in-flight first" so a still-matching issue is not dispatched a SECOND time
// alongside the revived session.
//
// Concurrency mirrors handleKill: no d.mu is held across the tmux execs; the
// store's atomic Upsert/Save and the in-flight set are the serialization point.
func (d *Daemon) handleRevive(ctx context.Context, sessionID string) (protocol.ReviveData, error) {
	if sessionID == "" {
		return protocol.ReviveData{}, errors.New("session id required")
	}
	lock := d.ckptLock(sessionID)
	lock.Lock()
	defer lock.Unlock()
	s, ok := d.sessions.Get(sessionID)
	if !ok {
		return protocol.ReviveData{}, fmt.Errorf("unknown session %s", sessionID)
	}
	if d.agentTabsBlockRelaunch(s) {
		return protocol.ReviveData{}, errAgentTabsOpen
	}
	d.mu.Lock()
	nat := d.native
	cfg := d.cfg
	p := cfg.ProjectByName(s.Project)
	d.mu.Unlock()
	if s.AgentTabParent != "" {
		owner, ok := d.sessions.Get(s.AgentTabParent)
		if !ok || owner.Stack && agentTabKind(owner, cfg) == "" ||
			gitCanonical(sessionWorktree(d.home, owner)) != gitCanonical(s.Worktree) || owner.Sandbox != s.Sandbox ||
			(s.Sandbox == "" && (d.projectGitBlocked(s.Worktree) || p == nil || p.Sandboxed() && !confirmedHostAgent(ctx, nat, owner))) {
			return protocol.ReviveData{}, errors.New("the original checkout is no longer available for this agent tab")
		}
	}
	if s.GoalManaged() {
		return protocol.ReviveData{}, errors.New("goal workers resume through goal controls")
	}

	if nat == nil {
		return protocol.ReviveData{}, errors.New("native runtime unavailable")
	}

	ctx, cancel := context.WithTimeout(ctx, reviveExecTimeout)
	defer cancel()

	if nat.Alive(ctx, s) {
		return protocol.ReviveData{}, fmt.Errorf("session %s is already running — nothing to revive", sessionID)
	}

	// Revive uses the session's persisted worker, which may differ from the
	// project's current default. Reject unavailable/unsupported agents before
	// launching or re-establishing any session and dispatch state.
	bin := d.launchBin(s.Project, agent.Parse(s.Agent).Binary())
	if s.AgentTabParent != "" {
		bin = d.tabBinary(s)
	}
	if s.IsAgentless() {
		bin = "tmux"
	}
	if err := d.runtimeHealth(bin); err != nil {
		return protocol.ReviveData{}, fmt.Errorf("runtime unavailable: %w", err)
	}

	d.goalMu.Lock()
	defer d.goalMu.Unlock()
	if reason := d.goalHold(s.IssueUUID, ""); reason != "" {
		return protocol.ReviveData{}, errors.New(reason)
	}
	revived, err := nat.Revive(ctx, s)
	if err != nil {
		return protocol.ReviveData{}, err
	}

	// Re-establish the dispatch guard BEFORE the store is observed for pickup, so
	// the revived issue cannot be spawned a second time. Apply (atomic
	// insert-or-update, replacing the racy Get→mutate→Upsert) makes the session
	// count toward liveCounted again without erasing a hook transition the
	// freshly relaunched agent may have landed in the meantime: the revived
	// record wins only the axis/tmux fields it actually re-derived.
	if revived.IssueUUID != "" {
		d.inflight.Add(revived.IssueUUID, revived.Issue)
	}
	revived.PrimaryShellClosed = false
	d.sessions.Apply(revived.ID, func(cur *session.Session, exists bool) bool {
		if !exists || cur.AgentState == state.AgentDead || cur.AgentState == "" {
			*cur = revived
			return true
		}
		// A hook from the relaunched agent already moved the axis (it beat this
		// write): keep the fresher axis, take only the relaunch bookkeeping.
		cur.PrimaryShellClosed = false
		cur.TmuxName = revived.TmuxName
		cur.Sandbox = revived.Sandbox
		return true
	})
	if err := d.sessions.Save(); err != nil {
		d.logf("", "revive: persist sessions: %v", err)
	}
	// The agent moved between host and container, so ssh's production rule answers
	// differently for it from now on.
	if revived.Sandbox != s.Sandbox {
		d.sshOnReload()
	}

	msg := fmt.Sprintf("session %s revived (%s)", sessionID, revived.TmuxName)
	d.logf("", "revive: %s", msg)
	return protocol.ReviveData{Revived: true, TmuxName: revived.TmuxName, Message: msg}, nil
}
