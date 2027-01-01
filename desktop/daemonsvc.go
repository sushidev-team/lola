package desktop

import (
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/sushidev-team/lola/internal/protocol"
)

// DaemonService is the Wails-bound bridge between the Svelte frontend and the
// lola daemon. Every method is one socket round-trip (internal/protocol) and
// returns the daemon's typed payload, which Wails emits as a TS model. It holds
// no state beyond the resolved lola binary path used for lifecycle control.
//
// Read commands (Sessions/Projects/Status) hit the daemon's in-memory caches and
// are safe to poll frequently; the open* / pollOnce family do real work and use
// the long timeout.
//
// lifecycleMu serializes the check-then-act Start/Stop/Restart sequences so two
// UI-driven lifecycle calls can't race into a double spawn or a spawn-vs-stop.
type DaemonService struct {
	lifecycleMu         sync.Mutex
	notificationMu      sync.Mutex
	notificationSession string
}

// TakeNotificationSession consumes the most recent click. The frontend reads
// this both on mount and on a click event, so a cold launch cannot lose it.
func (s *DaemonService) TakeNotificationSession() string {
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	id := s.notificationSession
	s.notificationSession = ""
	return id
}

// --- health / lifecycle -----------------------------------------------------

// Alive reports whether the daemon socket accepts a connection right now.
func (s *DaemonService) Alive() bool { return daemonAlive() }

// Status returns runtime + Linear health and per-poll state.
func (s *DaemonService) Status() (protocol.StatusData, error) {
	var d protocol.StatusData
	err := call(protocol.Request{Cmd: "status"}, shortTimeout, &d)
	return d, err
}

// --- reads ------------------------------------------------------------------

// Sessions returns the observer's session snapshot plus the activity feed.
func (s *DaemonService) Sessions() (protocol.SessionsData, error) {
	var d protocol.SessionsData
	err := call(protocol.Request{Cmd: "sessions"}, shortTimeout, &d)
	return d, err
}

// Projects returns the configured projects with live rollups.
func (s *DaemonService) Projects() (protocol.ProjectsData, error) {
	var d protocol.ProjectsData
	err := call(protocol.Request{Cmd: "projects"}, shortTimeout, &d)
	return d, err
}

// PRs lists a project's open pull requests (short-TTL cache; refresh bypasses it).
func (s *DaemonService) PRs(project string, refresh bool) (protocol.PrsData, error) {
	args, _ := json.Marshal(protocol.PrsArgs{Project: project, Refresh: refresh})
	var d protocol.PrsData
	err := call(protocol.Request{Cmd: "prs", Args: args}, longTimeout, &d)
	return d, err
}

// Tickets browses a project's Linear issues. scope is "mine" (default) or "team".
func (s *DaemonService) Tickets(project, scope string) (protocol.TicketsData, error) {
	args, _ := json.Marshal(protocol.TicketsArgs{Project: project, Scope: scope})
	var d protocol.TicketsData
	err := call(protocol.Request{Cmd: "tickets", Args: args}, longTimeout, &d)
	return d, err
}

// Pane captures a session's tmux pane and runs the attention parser over it.
// lines bounds the trailing rows captured (0 → the daemon default).
func (s *DaemonService) Pane(session string, lines int) (protocol.PaneData, error) {
	var d protocol.PaneData
	err := call(protocol.Request{Cmd: "pane", Session: session, Lines: lines}, shortTimeout, &d)
	return d, err
}

// --- session actions --------------------------------------------------------

// Answer types a human reply into a session parked at needs_input. The daemon
// refuses it (returned as an error) unless the session is provably idle.
func (s *DaemonService) Answer(session, text string) error {
	return call(protocol.Request{Cmd: "answer", Session: session, Text: text}, shortTimeout, nil)
}

// DecidePlan records a human's verdict on a session's submitted plan (the
// require_plan gate): approve unlocks coding (or waives the gate before a plan
// arrives); approve=false with a comment sends the agent back to re-plan.
func (s *DaemonService) DecidePlan(session string, approve bool, comment string) error {
	args, _ := json.Marshal(protocol.PlanDecideArgs{Approve: approve, Comment: comment})
	return call(protocol.Request{Cmd: "planDecide", Session: session, Args: args}, shortTimeout, nil)
}

// WorktreeCleanup reads the current inventory. A scan request wakes the background worker.
func (s *DaemonService) WorktreeCleanup(scan bool) (protocol.WorktreeCleanupData, error) {
	var data protocol.WorktreeCleanupData
	req := protocol.Request{Cmd: "worktreeCleanup"}
	if scan {
		req.Text = "scan"
	}
	err := call(req, shortTimeout, &data)
	return data, err
}

func (s *DaemonService) RemoveCleanupWorktree(token string, discard bool) error {
	return call(protocol.Request{Cmd: "removeCleanupWorktree", Text: token, Force: discard}, longTimeout, nil)
}

// RemoveEndedWorktree removes a retained checkout through its ended history.
// force explicitly consents to discarding dirty or unverifiable files.
func (s *DaemonService) RemoveEndedWorktree(session, path string, force bool) (protocol.KillData, error) {
	var d protocol.KillData
	err := call(protocol.Request{Cmd: "removeEndedWorktree", Session: session, Text: path, Force: force}, longTimeout, &d)
	return d, err
}

// Kill tears a session down. A dirty worktree is kept unless force is set;
// keepWorktree stops the agent only and leaves the worktree for a later revive.
func (s *DaemonService) Kill(session string, force, keepWorktree bool) (protocol.KillData, error) {
	var d protocol.KillData
	err := call(protocol.Request{Cmd: "kill", Session: session, Force: force, KeepWorktree: keepWorktree}, longTimeout, &d)
	return d, err
}

// Revive relaunches a dead-pane session on its surviving worktree.
func (s *DaemonService) Revive(session string) (protocol.ReviveData, error) {
	var d protocol.ReviveData
	err := call(protocol.Request{Cmd: "revive", Session: session}, longTimeout, &d)
	return d, err
}

// Review forces a QA review PASS for one session now. provider optionally
// selects which pass provider kind to force (any pass kind — see
// config.ReviewProviderPassKinds);
// "" forces the daemon's primary pass provider.
func (s *DaemonService) Review(session, provider string) (protocol.ReviewData, error) {
	var d protocol.ReviewData
	err := call(protocol.Request{Cmd: "review", Session: session, Provider: provider}, longTimeout, &d)
	return d, err
}

// CodeRabbit forces the PR-comment watch for one session now (the coderabbit-watch alias).
func (s *DaemonService) CodeRabbit(session string) (protocol.CodeRabbitData, error) {
	var d protocol.CodeRabbitData
	err := call(protocol.Request{Cmd: "coderabbit", Session: session}, longTimeout, &d)
	return d, err
}

// ResolveConflict asks a conflicting session's coding agent to merge the
// project's default_branch into its branch and resolve the conflicts — the
// manual trigger for what [reactions].merge_conflict does on its own. The daemon
// refuses it (as an error) unless the PR really conflicts and the agent is
// provably resting at its prompt, so a mid-turn worker is never typed into.
func (s *DaemonService) ResolveConflict(session string) (protocol.ResolveConflictData, error) {
	var d protocol.ResolveConflictData
	err := call(protocol.Request{Cmd: "resolveConflict", Session: session}, shortTimeout, &d)
	return d, err
}

// AskMerge asks a session's coding agent to merge branch into the session's
// own branch. It is what the branch graph offers for a checkout the app must
// not merge itself (a sandboxed session's worktree). The daemon refuses it (as
// an error) unless the agent is provably resting at its prompt.
func (s *DaemonService) AskMerge(session, branch string) (protocol.AskMergeData, error) {
	var d protocol.AskMergeData
	err := call(protocol.Request{Cmd: "askMerge", Session: session, Ref: branch}, shortTimeout, &d)
	return d, err
}

// Diff returns the session's changes for the diff tab: its worktree against
// the merge-base with the project's default_branch, uncommitted and untracked
// work included. Read-only.
func (s *DaemonService) Diff(session string) (protocol.DiffData, error) {
	var d protocol.DiffData
	err := call(protocol.Request{Cmd: "diff", Session: session}, shortTimeout*3, &d)
	return d, err
}

// SendFeedback delivers a batch of line comments (plus an optional note) to the
// session's coding agent as one message. The daemon types it only into a pane
// verifiably resting at its prompt; otherwise it is queued and delivered later
// (FeedbackData.Queued) — never typed mid-turn.
func (s *DaemonService) SendFeedback(args protocol.FeedbackArgs) (protocol.FeedbackData, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return protocol.FeedbackData{}, err
	}
	var d protocol.FeedbackData
	err = call(protocol.Request{Cmd: "feedback", Args: raw}, shortTimeout, &d)
	return d, err
}

// Broadcast sends one message to every live coding agent of a project. Agents
// resting at their prompt get it now; busy ones get it queued and delivered
// when idle. The reply names both groups so the UI can show the split. Long
// timeout: the daemon reads (and may type into) one pane per live session.
func (s *DaemonService) Broadcast(args protocol.BroadcastArgs) (protocol.BroadcastData, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return protocol.BroadcastData{}, err
	}
	var d protocol.BroadcastData
	err = call(protocol.Request{Cmd: "broadcast", Args: raw}, longTimeout, &d)
	return d, err
}

// Checkpoints lists the session's turn checkpoints, oldest first: the worktree
// snapshot the daemon records each time the agent ends a turn.
func (s *DaemonService) Checkpoints(session string) (protocol.CheckpointsData, error) {
	var d protocol.CheckpointsData
	err := call(protocol.Request{Cmd: "checkpoints", Session: session}, shortTimeout*3, &d)
	return d, err
}

// CheckpointDiff returns what the turn ending in checkpoint seq changed: the
// previous checkpoint against this one. Read-only.
func (s *DaemonService) CheckpointDiff(session string, seq int) (protocol.DiffData, error) {
	args, _ := json.Marshal(protocol.CheckpointArgs{Session: session, Seq: seq})
	var d protocol.DiffData
	err := call(protocol.Request{Cmd: "checkpointDiff", Args: args}, shortTimeout*3, &d)
	return d, err
}

// RestoreCheckpoint puts the session's worktree files back to checkpoint seq.
// The daemon records the current state as a new checkpoint first (the reply's
// Safety), so the restore is undoable; it refuses while the agent is mid-turn.
func (s *DaemonService) RestoreCheckpoint(session string, seq int) (protocol.RestoreCheckpointData, error) {
	args, _ := json.Marshal(protocol.CheckpointArgs{Session: session, Seq: seq})
	var d protocol.RestoreCheckpointData
	err := call(protocol.Request{Cmd: "restoreCheckpoint", Args: args}, longTimeout, &d)
	return d, err
}

// ForkCheckpoint starts a NEW agent session from checkpoint seq on its own
// branch; agentKind "" keeps the parent's coding agent.
func (s *DaemonService) ForkCheckpoint(session string, seq int, agentKind string) (protocol.OpenData, error) {
	args, _ := json.Marshal(protocol.CheckpointArgs{Session: session, Seq: seq, Agent: agentKind})
	var d protocol.OpenData
	err := call(protocol.Request{Cmd: "forkCheckpoint", Args: args}, longTimeout, &d)
	return d, err
}

// BestOfCompare returns every attempt of the best-of group the session belongs
// to, side by side (read-only; one bounded local git diff per attempt).
func (s *DaemonService) BestOfCompare(session string) (protocol.BestOfCompareData, error) {
	args, _ := json.Marshal(protocol.BestOfCompareArgs{Session: session})
	var d protocol.BestOfCompareData
	err := call(protocol.Request{Cmd: "bestOfCompare", Args: args}, shortTimeout*3, &d)
	return d, err
}

// BestOfPick keeps one best-of attempt: its draft PR is marked ready, every
// other attempt's PR is closed and its session torn down (a dirty worktree is
// kept).
func (s *DaemonService) BestOfPick(session string) (protocol.BestOfPickData, error) {
	args, _ := json.Marshal(protocol.BestOfPickArgs{Session: session})
	var d protocol.BestOfPickData
	err := call(protocol.Request{Cmd: "bestOfPick", Args: args}, longTimeout, &d)
	return d, err
}

// BestOf starts an issue as a best-of group; agents "" uses [best_of].agents.
func (s *DaemonService) BestOf(a protocol.BestOfArgs) (protocol.BestOfData, error) {
	args, _ := json.Marshal(a)
	var d protocol.BestOfData
	err := call(protocol.Request{Cmd: "bestOf", Args: args}, longTimeout, &d)
	return d, err
}

// Dev moves the project's dev processes ([[project]].dev_commands) onto one
// session, or stops them. Activating is a MOVE: the daemon first kills the tabs
// of whichever session of that project held them, so the ports are free before
// the new tabs start.
func (s *DaemonService) Dev(session string, on bool) (protocol.DevData, error) {
	args, _ := json.Marshal(protocol.DevArgs{Session: session, On: on})
	var d protocol.DevData
	err := call(protocol.Request{Cmd: "dev", Args: args}, longTimeout, &d)
	return d, err
}

// DevFreePort kills the process holding the port a session's dev tab died on and
// restarts that session's dev tabs. port/pid must match the clash the daemon
// currently reports (SessionInfo.devClash) — this is the one path that signals a
// process lola did not start, so a stale dialog is refused rather than applied to
// whatever holds the port now.
func (s *DaemonService) DevFreePort(session string, port, pid int) (protocol.DevFreePortData, error) {
	args, _ := json.Marshal(protocol.DevFreePortArgs{Session: session, Port: port, PID: pid})
	var d protocol.DevFreePortData
	err := call(protocol.Request{Cmd: "devFreePort", Args: args}, longTimeout, &d)
	return d, err
}

// --- launches ---------------------------------------------------------------

// Open checks out a branch or PR of a project into a throwaway shell worktree.
func (s *DaemonService) Open(project, ref string) (protocol.OpenData, error) {
	var d protocol.OpenData
	err := call(protocol.Request{Cmd: "open", Project: project, Ref: ref}, longTimeout, &d)
	return d, err
}

// ClosePrimaryShell ends the original terminal of a shell-only session.
func (s *DaemonService) ClosePrimaryShell(id string) (protocol.KillData, error) {
	var data protocol.KillData
	err := call(protocol.Request{Cmd: "closePrimaryShell", Session: id}, longTimeout, &data)
	return data, err
}

// CloseExitedTemporary retires a local shell only once all its panes are gone.
// The original binding name is retained for existing clients.
func (s *DaemonService) CloseExitedTemporary(id string) (protocol.KillData, error) {
	var data protocol.KillData
	err := call(protocol.Request{Cmd: "closeExitedTemporary", Session: id}, shortTimeout, &data)
	return data, err
}

// RenameSession changes a display name without changing the branch or session ID.
func (s *DaemonService) RenameSession(id, name string) error {
	return call(protocol.Request{Cmd: "renameSession", Session: id, Text: name}, shortTimeout, nil)
}

// OpenManual starts an agent or shell in a worktree or borrowed directory.
func (s *DaemonService) OpenManual(a protocol.OpenManualArgs) (protocol.OpenData, error) {
	args, _ := json.Marshal(a)
	var d protocol.OpenData
	cmd := "openManual"
	if a.Existing {
		// A daemon predating branch reuse must reject this request, not ignore
		// the new field and create an owned branch from the wrong base.
		cmd = "openExisting"
	}
	err := call(protocol.Request{Cmd: cmd, Args: args}, longTimeout, &d)
	return d, err
}

// OpenPR opens a PR head branch as a tracking worktree + agent (forks refused).
func (s *DaemonService) OpenPR(a protocol.OpenPrArgs) (protocol.OpenData, error) {
	args, _ := json.Marshal(a)
	var d protocol.OpenData
	err := call(protocol.Request{Cmd: "openPr", Args: args}, longTimeout, &d)
	return d, err
}

// OpenTicket starts a Linear issue on demand (deduped like a poll dispatch).
func (s *DaemonService) OpenTicket(a protocol.OpenTicketArgs) (protocol.OpenData, error) {
	args, _ := json.Marshal(a)
	var d protocol.OpenData
	err := call(protocol.Request{Cmd: "openTicket", Args: args}, longTimeout, &d)
	return d, err
}

// AddApps checks further members of its stack out into a running stack
// session. A sandboxed session's agent is restarted to mount them.
func (s *DaemonService) AddApps(a protocol.AddAppsArgs) (protocol.AddAppsData, error) {
	args, _ := json.Marshal(a)
	var d protocol.AddAppsData
	err := call(protocol.Request{Cmd: "addApps", Args: args}, longTimeout, &d)
	return d, err
}

// SwitchAgent replaces a session's coding agent with a different kind on the
// same worktree and branch (the manual half of the agent fallback).
func (s *DaemonService) SwitchAgent(a protocol.SwitchAgentArgs) (protocol.SwitchAgentData, error) {
	args, _ := json.Marshal(a)
	var d protocol.SwitchAgentData
	err := call(protocol.Request{Cmd: "switchAgent", Args: args}, longTimeout, &d)
	return d, err
}

// OpenURL asks the daemon to open a URL in the default browser.
func (s *DaemonService) OpenURL(url string) error {
	args, _ := json.Marshal(protocol.OpenURLArgs{URL: url})
	return call(protocol.Request{Cmd: "openURL", Args: args}, shortTimeout, nil)
}

// --- config / polling -------------------------------------------------------

// Reload asks the daemon to re-read config.toml and apply it live.
func (s *DaemonService) Reload() error {
	return call(protocol.Request{Cmd: "reload"}, shortTimeout, nil)
}

// RenameProject changes a project's ID (not its display label — that is a plain
// ConfigService.SaveProject field). The daemon owns this because the name keys
// worktree dirs, the seen file and every tmux session name; it refuses while any
// session still carries the old one.
//
// It bypasses `call` deliberately: a refusal's payload carries the BLOCKING
// session ids, and `call` drops Data on a non-OK response. Returning them lets
// the form tell the human exactly what to finish rather than just "refused".
func (s *DaemonService) RenameProject(from, to string) (protocol.RenameProjectData, error) {
	args, _ := json.Marshal(protocol.RenameProjectArgs{From: from, To: to})
	resp, err := roundTrip(protocol.Request{Cmd: "renameProject", Args: args}, shortTimeout)
	if err != nil {
		return protocol.RenameProjectData{}, err
	}
	var d protocol.RenameProjectData
	if len(resp.Data) > 0 {
		_ = json.Unmarshal(resp.Data, &d)
	}
	if !resp.OK {
		msg := resp.Error
		if msg == "" {
			msg = "daemon refused the rename"
		}
		return d, errors.New(msg)
	}
	return d, nil
}

// Enable turns a poll on. Disable turns it off.
func (s *DaemonService) Enable(poll string) error {
	return call(protocol.Request{Cmd: "enable", Poll: poll}, shortTimeout, nil)
}

func (s *DaemonService) Disable(poll string) error {
	return call(protocol.Request{Cmd: "disable", Poll: poll}, shortTimeout, nil)
}

// PollOnce runs one tick synchronously; dryRun performs zero side effects.
func (s *DaemonService) PollOnce(poll string, dryRun bool) (protocol.PollOnceData, error) {
	var d protocol.PollOnceData
	err := call(protocol.Request{Cmd: "pollOnce", Poll: poll, DryRun: dryRun}, longTimeout, &d)
	return d, err
}

// --- daemon process control -------------------------------------------------

// CLIInfoDTO describes the `lola` CLI this app would run, so the UI can say
// which binary the daemon comes from instead of leaving it invisible. Bundled
// reports whether this .app ships a copy at all (a `wails3 dev` build does not),
// which is what decides whether InstallCLI can do anything.
type CLIInfoDTO struct {
	Path           string `json:"path"`           // resolved binary, "" when none
	Source         string `json:"source"`         // LOLA_BIN | PATH | bundled | ""
	Version        string `json:"version"`        // first line of `lola --version`
	Found          bool   `json:"found"`          //
	Error          string `json:"error"`          // why nothing resolved
	Bundled        bool   `json:"bundled"`        // this .app ships a CLI
	BundledVersion string `json:"bundledVersion"` // version of the shipped copy
	// Skewed reports that a PATH/LOLA_BIN binary was chosen whose version differs
	// from the bundled one. Not an error — a developer's own build is the
	// documented dev loop — but the cause of "the app has a feature the daemon
	// has never heard of", so it must be visible rather than diagnosed.
	Skewed bool `json:"skewed"`
	// AppVersion is this app's compiled main.version, for the same comparison
	// from the other side.
	AppVersion string `json:"appVersion"`
}

// CLIInfo resolves the CLI and probes versions. Never errors: a machine with no
// CLI at all is a state the UI has to render, not an exception.
func (s *DaemonService) CLIInfo() CLIInfoDTO {
	out := CLIInfoDTO{AppVersion: version}
	if bp := bundledLolaPath(); bp != "" {
		out.Bundled = true
		out.BundledVersion = binVersion(bp)
	}
	b, err := resolveLola()
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.Found = true
	out.Path = b.Path
	out.Source = string(b.Source)
	out.Version = binVersion(b.Path)
	out.Skewed = out.Bundled && b.Source != srcBundled &&
		out.Version != "" && out.BundledVersion != "" && out.Version != out.BundledVersion
	return out
}

// InstallCLI symlinks the bundled CLI into the first writable directory on the
// usual PATH, so `lola` / `lola tui` work in a terminal after a DMG-only
// install. Returns the created path plus whether the shell will actually see it.
func (s *DaemonService) InstallCLI() (CLIInstallDTO, error) {
	path, err := installCLI()
	if err != nil {
		return CLIInstallDTO{}, err
	}
	return CLIInstallDTO{Path: path, OnPATH: onPATH(filepath.Dir(path))}, nil
}

// CLIInstallDTO is InstallCLI's result. OnPATH=false means the symlink exists
// but the user's shell will not find it without a profile edit — worth saying,
// since the action would otherwise look like it silently did nothing.
type CLIInstallDTO struct {
	Path   string `json:"path"`
	OnPATH bool   `json:"onPath"`
}

// StartDaemon spawns a detached `lola run` if the socket is dead, mirroring
// daemonctl.spawnDaemon (own session, released, nil stdio). It waits up to 10s
// for the socket to accept. A live daemon is left untouched.
func (s *DaemonService) StartDaemon() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.startLocked()
}

// startLocked is StartDaemon's body; the caller must hold lifecycleMu.
func (s *DaemonService) startLocked() error {
	if daemonAlive() {
		return nil
	}
	bin, err := lolaBinary()
	if err != nil {
		// Surfaced verbatim in the UI, so it must name the FIX. The old text
		// ("lola binary not found on PATH (set LOLA_BIN)") described the lookup
		// that failed and left a fresh DMG install with nothing to act on.
		return err
	}
	cmd := exec.Command(bin, "run")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return waitDaemon(true, 10*time.Second)
}

// StopDaemon asks a live daemon to shut down via {"cmd":"stop"} and waits for
// the socket to go quiet. A down daemon is not an error.
func (s *DaemonService) StopDaemon() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	return s.stopLocked()
}

// stopLocked is StopDaemon's body; the caller must hold lifecycleMu.
func (s *DaemonService) stopLocked() error {
	if !daemonAlive() {
		return nil
	}
	if err := call(protocol.Request{Cmd: "stop"}, shortTimeout, nil); err != nil {
		return err
	}
	// A graceful stop finishes the observer cycle and any spawn in flight.
	return waitDaemon(false, 30*time.Second)
}

// RestartDaemon stops (if up), waits for the socket to clear, then respawns. It
// holds lifecycleMu across the whole sequence and reuses the locked helpers, so
// it never re-locks recursively.
func (s *DaemonService) RestartDaemon() error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err := s.stopLocked(); err != nil {
		return err
	}
	return s.startLocked()
}

// waitDaemon busy-polls until the socket reaches the wanted liveness or timeout.
func waitDaemon(wantAlive bool, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if daemonAlive() == wantAlive {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	if wantAlive {
		return errors.New("timed out waiting for daemon to start")
	}
	return errors.New("timed out waiting for daemon to stop")
}

// SessionTask updates the shared task board. User additions also enter the conversation.
func (s *DaemonService) SessionTask(session string, argv []string) ([]protocol.SessionTask, error) {
	args, _ := json.Marshal(protocol.ReportArgs{Argv: argv})
	var tasks []protocol.SessionTask
	err := call(protocol.Request{Cmd: "sessionTask", Session: session, Args: args}, longTimeout, &tasks)
	return tasks, err
}

// PRReadiness reads current GitHub facts and unresolved review conversations.
func (s *DaemonService) PRReadiness(session string, number int) (protocol.PRReadinessData, error) {
	args, _ := json.Marshal(protocol.PRReadinessArgs{Number: number})
	var d protocol.PRReadinessData
	err := call(protocol.Request{Cmd: "prReadiness", Session: session, Args: args}, longTimeout, &d)
	return d, err
}

// AddressPRFeedback asks the coding agent to validate, fix, and resolve feedback.
func (s *DaemonService) AddressPRFeedback(session string, number int) (protocol.AgentSayData, error) {
	args, _ := json.Marshal(protocol.PRReadinessArgs{Number: number})
	var d protocol.AgentSayData
	err := call(protocol.Request{Cmd: "addressPRFeedback", Session: session, Args: args}, longTimeout, &d)
	return d, err
}

// MergePR rechecks GitHub and merges only the PR head the user confirmed.
func (s *DaemonService) MergePR(session string, number int, repo, head, method string, confirmUnready bool) error {
	args, _ := json.Marshal(protocol.PRReadinessArgs{Number: number, Repo: repo, Head: head, Method: method, ConfirmUnready: confirmUnready})
	return call(protocol.Request{Cmd: "mergePR", Session: session, Args: args}, longTimeout, nil)
}

// BulkProjects changes pickup settings (labels, match mode, agent) on several
// projects in one atomic config save. DryRun previews without writing. Label
// references are checked against each project's own team; KeepNames stores them
// as written instead of as ids. The daemon refuses the whole change when any
// project cannot be resolved.
func (s *DaemonService) BulkProjects(args protocol.BulkProjectsArgs) (protocol.BulkProjectsData, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return protocol.BulkProjectsData{}, err
	}
	var d protocol.BulkProjectsData
	err = call(protocol.Request{Cmd: "bulkProjects", Args: raw}, longTimeout, &d)
	return d, err
}
