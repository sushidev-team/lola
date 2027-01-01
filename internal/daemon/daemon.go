// Package daemon is the heart of lola: it polls Linear on per-poll tickers,
// dispatches matching issues into native runner sessions (git worktree +
// tmux + Claude Code), reconciles orphans, and serves the unix-socket
// protocol for the TUI/CLI.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"github.com/sushidev-team/lola/internal/checkpoint"
	"github.com/sushidev-team/lola/internal/claudetrust"
	"github.com/sushidev-team/lola/internal/gitdiff"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/attention"
	"github.com/sushidev-team/lola/internal/brain"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/devices"
	"github.com/sushidev-team/lola/internal/gitrepo"
	"github.com/sushidev-team/lola/internal/goal"
	"github.com/sushidev-team/lola/internal/goalplan"
	"github.com/sushidev-team/lola/internal/goalreview"
	"github.com/sushidev-team/lola/internal/knowledge"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/mdns"
	"github.com/sushidev-team/lola/internal/notify"
	"github.com/sushidev-team/lola/internal/panebus"
	"github.com/sushidev-team/lola/internal/portlease"
	"github.com/sushidev-team/lola/internal/portproc"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/quota"
	"github.com/sushidev-team/lola/internal/remote"
	"github.com/sushidev-team/lola/internal/research"
	"github.com/sushidev-team/lola/internal/reviewcapture"
	"github.com/sushidev-team/lola/internal/reviewprofile"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/scm"
	"github.com/sushidev-team/lola/internal/secrets"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/sshstore"
	"github.com/sushidev-team/lola/internal/sshtab"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/statusagent"
	"github.com/sushidev-team/lola/internal/tmux"
	"github.com/sushidev-team/lola/internal/usage"
	"github.com/sushidev-team/lola/internal/webui"
	"github.com/sushidev-team/lola/internal/work"
	"github.com/sushidev-team/lola/internal/worktree"
)

// NativeAPI is the daemon's seam over the native runtime (runtime.Native) so
// dispatch, observation, adoption, and kills are testable with fakes. It
// mirrors runtime.Native's exported lifecycle surface. The agentOverride
// parameters carry a per-spawn agent-kind choice ("" = resolve from config).
type NativeAPI interface {
	Spawn(ctx context.Context, p config.Project, issue linear.Issue, agentOverride string) (session.Session, error)
	SpawnWith(ctx context.Context, p config.Project, issue linear.Issue, o runtime.SpawnOpts) (session.Session, error)
	Open(ctx context.Context, p config.Project, sessionID, ref, branch string) (session.Session, error)
	OpenManual(ctx context.Context, p config.Project, sessionID, branch, base string) (session.Session, error)
	OpenExisting(ctx context.Context, p config.Project, sessionID, branch, prompt, agentOverride string, useAgent bool) (session.Session, error)
	OpenDirectory(ctx context.Context, p config.Project, id, dir, location, kind string, useAgent bool) (session.Session, error)
	HostAgentRunning(ctx context.Context, s session.Session) bool
	OpenAgentTab(ctx context.Context, p config.Project, id string, owner session.Session) (session.Session, error)
	OpenPRAgent(ctx context.Context, p config.Project, sessionID, branch, prompt, agentOverride string) (session.Session, error)
	OpenManualAgent(ctx context.Context, p config.Project, sessionID, branch, base, prompt, agentOverride string) (session.Session, error)
	SwitchAgent(ctx context.Context, s session.Session, kind agent.Kind, reason, paneTail string) (session.Session, error)
	AddApps(ctx context.Context, s session.Session, names []string) (runtime.AddAppsResult, error)
	Adopt(ctx context.Context) ([]session.Session, error)
	Kill(ctx context.Context, s session.Session, removeWorktree, force bool) error
	Alive(ctx context.Context, s session.Session) bool
	Revive(ctx context.Context, s session.Session) (session.Session, error)
	ForkAgent(ctx context.Context, p config.Project, f runtime.ForkSpec) (session.Session, error)
	SlotTaken(ctx context.Context, p config.Project, id, branch string) (bool, error)
}

var _ NativeAPI = (*runtime.Native)(nil)

// worker is one running poll goroutine. poll/interval are snapshots taken at
// start time and used only for reload diffing; ticks always read the live
// config.
type worker struct {
	poll     config.Project // the polling project this worker ticks
	interval time.Duration
	stop     chan struct{}
	done     chan struct{}
}

type Daemon struct {
	cleanup        worktreeInventory
	workReadOnly   bool
	workDeliveryMu sync.Mutex // final automated merge decision vs local Work changes
	workStore      *work.Store
	workErr        error
	workWake       chan struct{}
	workActive     sync.Map
	workTurns      sync.Map
	workPublishing sync.Map
	workAlertGh    func(context.Context, ...string) ([]byte, error)
	workBaseCommit func(context.Context, string, string) (string, error)
	workResearch   func(context.Context, research.Request) ([]research.Finding, error)
	avatarCache    avatarCache
	log            *log.Logger
	home           string

	// spend is the usage ledger, per-session spend cache and [load] sample
	// (usage.go). Its own lock; never held while taking mu.
	spend *spendState

	// relogin remembers when each sandboxed session was last relaunched for a
	// missing login (sandboxlogin.go). Its own lock.
	relogin reloginState

	// projectGitMu serializes a phone's repository actions (projectgit.go);
	// projectGitFetchMu keeps a network fetch from holding the edit lock.
	projectGitMu, projectGitFetchMu sync.Mutex

	mu     sync.Mutex
	cfg    *config.Config
	cfgErr string // non-empty = cfg failed validation; polls are held
	// teamPolicy is what the team policy overlay enforced on cfg (hubpolicy.go).
	teamPolicy teamPolicyState
	// labelMemo is the last good label-name resolution (labelrefs.go).
	labelMemo labelMemo
	lin       linear.API // nil until the Linear API key resolves
	linOK     bool
	viewerID  string
	// teamIDs caches team UUID -> Team so the pickers can show a team's NAME
	// without a Linear round trip per open. Display only; nothing keys by it.
	teamIDs map[string]linear.Team
	// Native runtime (PLAN P2): lola's own worktree+tmux+claude spawner.
	// nil until Run wires the real one; tests inject fakes directly.
	native     NativeAPI
	realNative bool   // native is a *runtime.Native we own (recreate on reload when projects change)
	lolaBin    string // this executable; Claude Code hooks call back via `<lolaBin> hook <event>`
	workers    map[string]*worker

	tickMuMu sync.Mutex
	tickMus  map[string]*sync.Mutex // per-poll tick mutual exclusion

	inflight *inflightSet
	// slots holds the cap slots of spawns still in flight (slots.go).
	slots slotLedger
	// hub is the lola-hub loop's state and seams (hubwire.go). Off unless
	// [hub].enabled and an identity exists.
	hub    *hubWire
	seen   *seenStore
	status *statusTracker

	// Session observability (PLAN P1): the observer loop's snapshot store.
	sessions         *session.Store
	goals            *goal.Store
	goalsErr         error
	goalPlans        *goalplan.Store
	goalPlansErr     error
	goalPlanMu       sync.Mutex // one bounded coordinator proposal at a time
	goalPlanRun      goalplan.RunFunc
	goalSpawn        func(context.Context, goal.Goal, string) (session.Session, error) // test override; production uses Native.SpawnGoal
	goalProgressMu   sync.Mutex                                                        // serializes the progress outbox independently of execution
	goalRunMu        sync.Mutex
	goalJobsMu       sync.Mutex
	goalJobs         map[string]context.CancelFunc
	goalVerify       func(context.Context, string, string) error
	goalReviewRun    goalreview.RunFunc
	goalUsageScan    func(context.Context, string, string, time.Time) usage.Observation
	goalCheckRun     func(context.Context, string, []string) (string, error)
	goalPublishRun   func(context.Context, string, string, []string, []byte) ([]byte, error)
	knowledge        *knowledge.Store
	knowledgeErr     error
	learningCaptures reportLimiter
	disputeCaptures  reportLimiter
	profileReviews   *reviewprofile.Store
	profileErr       error
	profileRun       profileRun
	profilePaths     func(context.Context, string, string, string) ([]string, error)
	goalMu           sync.Mutex // serializes goal provisioning, separate from poll and session locks

	// knowledgeCodeRead replaces local committed-metadata reads in tests.
	knowledgeCodeRead  func(context.Context, string, string, string) (gitrepo.CodeIdentity, error)
	knowledgeProofRead func(context.Context, string, string, string) (gitrepo.CodeIdentity, error)

	// events is the in-memory activity feed (recent notable status
	// transitions) served to the TUI. Fed via sessions.OnTransition + the
	// spawn site; see events.go.
	events *eventLog

	ghWarn sync.Once // "gh not on PATH" is logged once per daemon lifetime

	// hookWarned dedupes "unknown session" hookEvent log lines: hooks fire
	// after every agent turn/tool call, so an untracked session would
	// otherwise flood the daemon log.
	hookWarnMu sync.Mutex
	hookWarned map[string]bool

	// reports rate-limits `lola report` per session (see report.go).
	reports          reportLimiter
	reviewPackageMu  sync.Mutex      // serializes immutable publication and retained-size limits
	reviewJobs       map[string]bool // guarded by reviewPackageMu; retained receipts survive restart
	reviewCheckRun   func(context.Context, string, []string) (string, error)
	reviewCaptureRun reviewcapture.Run // injected browser process for explicit human capture
	reviewCapturing  map[string]bool   // guarded by reviewPackageMu; one capture per session
	// ssh is agent-assisted ssh's state and seams (ssh.go). Never nil.
	ssh *sshState

	// refs caches each poll's stale-filter-reference verdict (filterrefs.go).
	refs refCache

	cancel context.CancelFunc
	wg     sync.WaitGroup

	// openPR reports whether branch has an open PR in repo ("owner/name",
	// the poll's `repo` config); the error means "could not determine" and
	// callers must fail CLOSED (skip the revert). Overridable in tests;
	// defaults to the gh-based check.
	openPR func(ctx context.Context, repo, branch string) (bool, error)

	// prForBranch returns full PR state for branch in repo ("owner/name") or
	// (nil, nil) when the branch has no PR; the observer's seam over
	// scm.Client. Overridable in tests.
	dependabot  func(context.Context, string) string
	prForBranch func(ctx context.Context, repo, branch string) (*scm.PR, error)

	// requiredChecks returns the status-check names the active rulesets require
	// on a branch (requiredchecks.go); nil in tests = judge every check.
	// failingChecksAmong is the matching narrowed CI summary for the ci_failed
	// prompt; nil falls back to failingChecks.
	requiredChecks     func(ctx context.Context, repo, branch string) ([]string, error)
	failingChecksAmong func(ctx context.Context, repo string, pr int, required []string) (string, error)
	required           requiredCache

	// setCommitStatus posts a lola/… commit status (the review gate,
	// reviewgate.go); nil in tests that never gate.
	setCommitStatus func(ctx context.Context, repo, sha, state, statusContext, description, targetURL string) error
	// verifyReviewHead checks the local checkout before and after a gated pass.
	verifyReviewHead func(ctx context.Context, dir, sha string) error

	// listOpenPRs returns every open PR in repo for the cmd=prs picker; the seam
	// over scm.Client.ListOpenPRs. Overridable in tests. A gh failure is an
	// error (never conflated with "no open PRs").
	listOpenPRs func(ctx context.Context, repo string) ([]scm.OpenPR, error)
	prReadiness func(ctx context.Context, repo string, number int) (scm.PRReadiness, error)
	// prModifiedFiles verifies the complete remote diff for a Work merge.
	prModifiedFiles func(ctx context.Context, repo string, number int, base, head string) ([]string, error)

	// prsCache memoizes cmd=prs results per repo behind a short TTL and a
	// per-repo lock, so rapid picker opens / two clients don't each exec gh.
	prsCache *prCache

	// Reaction-engine seams (PLAN P3.16–19). notifier is rebuilt from cfg in
	// Run and on reload (under d.mu); the rest default to the real tmux/gh
	// clients in newDaemon and are overridden by tests. sendKeys is the ONE way
	// the engine types into a live agent (asserts AtPrompt at the call site);
	// failingChecks / reviewComments fetch the size-bounded reaction content the
	// engine hands the agent.
	notifier notify.Notifier
	// keyAgentNoted: sessions whose pane showed a refusing SSH key agent and
	// were announced; cleared once the pane stops showing it. Guarded by mu.
	keyAgentNoted map[string]bool
	sendKeys      func(ctx context.Context, tmuxName, text string) error
	// sendKeysTyped is sendKeys without its paste, for an agent whose paste has not been
	// measured (agent.Caps). nil means sendKeys for every agent.
	sendKeysTyped func(ctx context.Context, tmuxName, text string) error
	// sendKeysPasted is sendKeys with a paste at every size, for an agent that takes the
	// Enter after fast keystrokes as a line break (agent.Caps PasteOnly).
	sendKeysPasted func(ctx context.Context, tmuxName, text string) error
	// sendEscape interrupts an agent's turn, for a human's Stop only.
	sendEscape func(ctx context.Context, tmuxName string) error
	// sendKey presses one key with no Enter, for a human's choice on a card. Never
	// reach for it from an automatic path: see agentChoose.
	sendKey func(ctx context.Context, tmuxName, key string) error
	// sendBackground sends Claude its foreground-task shortcut, after fresh pane proof.
	sendBackground func(ctx context.Context, tmuxName string) error
	// paneCursor and paneVisible are the two reads the cursor proof needs. Read the
	// visible pane BEFORE the cursor. A nil seam (a test that injects only paneTail)
	// makes the automation gate fall back to attention.EmptyComposer.
	paneCursor  func(ctx context.Context, tmuxName string) (attention.Cursor, error)
	paneVisible func(ctx context.Context, tmuxName string) (string, error)
	// humanLock takes the send gate for a send a person pressed this instant. It
	// defaults to lockHumanPrompt, and exists so the talk commands can be tested
	// without the gate behind them.
	humanLock func(ctx context.Context, s session.Session) (unlock func(), why string)
	// readPrompt reads a question out of a visible pane. Defaults to attention.ReadPrompt.
	readPrompt func(visible string, c attention.Cursor, k agent.Kind) (attention.Prompt, bool)
	// feedAdvance moves a session's transcript scanner by at most budget bytes and
	// answers its newest feed sequence and health. Defaults to advanceFeed.
	feedAdvance func(ctx context.Context, s session.Session, budget int64) (feedSeq int64, health string)
	// hookCounts tallies lifecycle hooks per session since the feed scanner started,
	// in memory only. Comparing them with what the log yielded is how a feed that
	// silently lost its shape reads as partial.
	hookCountsMu sync.Mutex
	hookCounts   map[string]*hookTally
	// timeline carries system events to the one timeline worker. A caller only ever
	// enqueues (emitSystem), which is what makes it safe inside a store callback.
	timeline     chan timelineEvent
	timelineStop chan struct{}
	timelineDone chan struct{}
	// talk is the conversation's memory-only state (talksay.go). Nothing in it persists.
	talk talkMem
	// Fresh ownership check for automatic delivery; never use observer cache.
	promptAttached func(ctx context.Context, tmuxName string) (bool, error)
	failingChecks  func(ctx context.Context, repo string, pr int) (string, error)
	reviewComments func(ctx context.Context, repo string, pr int) (string, error)

	// coderabbitComments is the coderabbit-watch PR-comment fetch seam: it returns
	// the reviewer-bot feedback on a PR newer than `since` plus the new watermark
	// (see scm.CodeRabbitCommentsExcluding). The trailing selfLogin drops lola's
	// OWN github-transport comments so the watch never re-ingests them (§4.4);
	// callers pass "" when no self-filter is needed. Set once in newDaemon (like
	// prForBranch); overridden by tests. Always non-nil — the watch itself is
	// gated by the coderabbit-watch provider being enabled, not by this seam.
	coderabbitComments func(ctx context.Context, repo string, pr int, since time.Time, author, selfLogin string) (string, time.Time, error)

	// Orchestrator brain (PLAN P5.25): the OPT-IN, bounded, headless-claude
	// SUMMARIZER wired into the EXISTING escalation notify/comment and approved
	// notify paths — it adds no transitions and never enters the control loop.
	// brain is nil when [brain].enabled is false or claude is unavailable;
	// brainSummarize is its exec seam and is nil in exactly the same case, so
	// every call site treats "nil seam" as "use the generic template" — zero
	// behavior change when the brain is off. Rebuilt on reload (setBrainLocked).
	// Tests install a fake brainSummarize directly. paneTail / prDiff are the
	// read-only context-gathering seams whose (attacker-influenceable) output is
	// fed to claude and then shown to a human only — never to send-keys.
	brain          *brain.Client
	brainSummarize func(ctx context.Context, instruction, contextText string) (string, error)
	// PR comment summaries use Haiku when the brain is enabled (display only).
	commentSummarize func(ctx context.Context, instruction, contextText string) (string, error)
	commentSummaries commentSummaryCache
	stackDevPane     func(context.Context, string, int) (dir, pane string, err error)
	paneTail         func(ctx context.Context, tmuxName string, lines int) (string, error)
	// planSummarize overrides the `lola plan` planner's claude exec in tests;
	// nil builds a bounded claude per call (see planSummarizer in plan.go).
	planSummarize func(ctx context.Context, instruction, contextText string) (string, error)
	prDiff        func(ctx context.Context, repo string, pr int) (string, error)

	// worktreeDiff reads a session's local changes for the diff viewer
	// (cmd=diff, feedback.go): the worktree against its merge-base with the
	// project's default branch. Local git only; tests install a fake.
	worktreeDiff func(ctx context.Context, dir, base string) (gitdiff.Result, error)

	// checkpoints records, lists and restores a session's per-turn worktree
	// snapshots (checkpoints.go); commitDiff diffs two of them. Local git only;
	// tests install fakes. ckptLocks serializes checkpoint work PER SESSION so a
	// Stop-hook record never interleaves with a restore of the same worktree.
	checkpoints checkpointStore
	commitDiff  func(ctx context.Context, dir, from, to string) (gitdiff.Result, error)
	ckptMu      sync.Mutex
	ckptLocks   map[string]*sync.Mutex
	// sendGates serializes daemon sends and checkpoint restores per session.
	// Automatic sends hold it from fresh composer proof through submit, so a
	// proof cannot age while waiting behind another send or a restore.
	sendGates map[string]*sync.RWMutex

	// changedFiles lists the paths a worktree changed against its merge-base
	// with the default branch — the observer's per-cycle input to cross-session
	// overlap detection (overlap.go). Local git only; tests install a fake.
	// overlapWarned holds the last error logged per session so a broken
	// worktree logs once, not every 30s; touched by the observe loop only.
	changedFiles  func(ctx context.Context, dir, base string) ([]string, error)
	overlapWarned map[string]string

	// Merge-queue seams (mergequeue.go): how far a PR head is behind its base,
	// and the merge itself, pinned to the head the queue judged. Both default
	// to scm.Client; tests install fakes.
	behindBy func(ctx context.Context, repo, base, headSHA string) (int, error)
	mergePR  func(ctx context.Context, repo string, pr int, method, headSHA string) error
	// Merged cleanup deletes only owned remote branches at the merged head.
	deleteMergedRemoteBranch func(ctx context.Context, p config.Project, branch, headSHA string) error

	// Best-of seams (bestof.go): a worktree's change size for the compare view
	// (local git), and the pick's two gh writes — the kept PR out of draft, a
	// discarded attempt's PR closed (branch kept). Default to gitdiff /
	// scm.Client; tests install fakes.
	worktreeStat func(ctx context.Context, dir, base string) (gitdiff.Stat, error)
	markPRReady  func(ctx context.Context, repo string, pr int) error
	closePR      func(ctx context.Context, repo string, pr int, comment string) error
	// bestOfPickMu serializes cmd=bestOfPick so one group can never get two
	// winners (a pick is rare and human-driven; one lock for all groups is
	// enough).
	bestOfPickMu sync.Mutex

	// listTmuxSessions lists every session on lola's tmux server in ONE exec —
	// the observer's per-cycle liveness + #{session_activity} source (replacing
	// N per-session has-session probes). nil (tests without the seam) makes the
	// observer fall back to per-session NativeAPI.Alive with no activity signal.
	listTmuxSessions func(ctx context.Context) ([]tmux.Session, error)

	// devTmux is the tmux adapter the dev-tab toggle drives (dev.go). nil uses
	// the real lola-server client; tests inject a fake so the whole take-over →
	// start → derive path runs without a tmux server.
	devTmux func() devTmux

	// deadPanes reports which tmux sessions have no live pane left. Only the
	// DEV TABS need it (they are created with remain-on-exit, so a session
	// whose command died still exists), and it is called only in a cycle that
	// actually saw one, so a lola with no dev_commands execs exactly as much
	// tmux as before. nil (tests without the seam) leaves the last known
	// dev-tab state alone.
	deadPanes func(ctx context.Context) (map[string]bool, error)

	// portListeners lists every listening TCP socket with its owning process
	// and that process's cwd (lsof). ONLY the dev take-over uses it, to reclaim
	// a port from a server that is running inside one of the project's
	// worktrees but belongs to no tmux pane — typically one the coding agent
	// started through its Bash tool, which Claude Code puts in its own process
	// group and which therefore survives every tmux-side teardown. nil (no
	// lsof, or a test that did not inject one) skips the sweep entirely, which
	// is the pre-sweep behavior.
	portListeners func(ctx context.Context) ([]portproc.Listener, error)

	// ports is the per-session port-lease registry (internal/portlease,
	// ~/.lola/state/ports.json). The native runtime leases and releases through
	// it; the daemon reads it for the wire, gates a multi-active dev start on
	// it (dev.go), and prunes the leases of sessions that left the store
	// without a teardown (reconcile). Never nil after newDaemon.
	ports *portlease.Registry

	// devURLTries bounds the pane reads spent hunting for a dev tab's local
	// address, per session (dev.go). In memory only: it is a cost guard, not
	// state — a daemon restart re-reading a pane once costs nothing, and a
	// persisted counter would permanently blind a tab whose budget ran out.
	devURLTries map[string]int

	// devURLWatching holds the sessions whose STARTUP address watch is running
	// (dev.go's startDevURLWatch), so a second toggle cannot start a second
	// watch over the same tabs.
	devURLWatching map[string]bool

	// devClashChecked holds the dev TABS whose death has already been examined
	// for a port clash (devclash.go), keyed by tmux session name. A dead tab
	// stays dead until someone restarts it, so without this the pane read and
	// the lsof pass would repeat every observe cycle forever. Cleared the moment
	// the tab lives again or disappears, so a restart is examined afresh. In
	// memory only: it is a cost guard, and re-examining a dead tab once after a
	// daemon restart is cheap.
	devClashChecked map[string]bool

	// Status interpreter ([statusagent], statusagentwire.go): the OPT-IN
	// display-only LLM pass. statusAgent/interpretSeam are nil when disabled or
	// the binary is missing (mirrored into interpretOn, the atomic the store's
	// OnTransition callback gates on WITHOUT taking d.mu — lock order there is
	// store → nothing). interpretCh feeds the single worker; interpretBusy is
	// its per-session in-flight guard (interpretMu is never taken under the
	// store lock). Tests install a fake interpretSeam directly.
	statusAgent     *statusagent.Client
	interpretSeam   func(ctx context.Context, contextText string) (string, error)
	interpretOn     atomic.Bool
	interpretCh     chan string
	interpretMu     sync.Mutex
	interpretBusy   map[string]bool
	statusAgentWarn sync.Once // "enabled but binary missing" logged once

	// Flexible review system (PLAN flexible-review §2–5): the daemon-wide provider
	// CATALOG plus the per-kind exec CLIENTS behind late-bound seams. reviewProviders
	// is the resolved descriptor set (built from the [[review.provider]] catalog, or
	// synthesized from the legacy [review]/[coderabbit] tables) and drives which
	// kinds run per session, their transports, and their fallback chains. Rebuilt
	// under d.mu by setReviewProvidersLocked on Run and reload. Guarded by d.mu.
	//
	// passRuns holds one sync "pass" exec seam PER KIND — the cli family's
	// review.Client and the agent family's reviewagent.Client, both adapted to
	// the same passRun signature. A kind is ABSENT from the map when it is
	// disabled or its binary is unavailable, which every call site (and the
	// fallback chain) treats as "that provider can't answer".
	//
	// It is a map, not a field per kind, precisely because the kind set is the
	// pluggable part: adding a review agent must not mean adding a daemon field,
	// a nil-reset, a seam switch case and a test hook. The seams are looked up
	// under d.mu AT CALL TIME (late binding), so a fake installed after
	// setReviewProvidersLocked still wins; tests install one with setPassRun.
	reviewProviders []reviewProvider
	passRuns        map[provKind]passRun
	// passCommands records the executable each enabled pass kind will actually
	// try to run, so the startup "unavailable" warning can NAME it — a custom-cli
	// otherwise reports only that "its configured command" is missing, which is
	// exactly the thing the operator needs told back to them.
	passCommands map[provKind]string

	// postPRComment is the `github` transport WRITE seam (Locked decision 1):
	// `gh pr comment <pr> --repo <repo> --body-file -` with the untrusted findings
	// on stdin (scm.PostPRComment). Set once in newDaemon; tests install a counting
	// fake. Looked up under d.mu at call time like the pass seams.
	postPRComment func(ctx context.Context, repo string, pr int, body string) error

	// postPRReview / prReviewTarget are the INLINE half of the same transport
	// (see postGithubInline): one COMMENT review carrying a summary body plus an
	// anchored, RESOLVABLE thread per finding — the only shape GitHub gives a
	// "Resolve conversation" button. prReviewTarget fetches the two facts the
	// anchoring needs first (the head sha the review pins to and the PR's unified
	// diff); postPRReview posts the result. Both are set once in newDaemon and
	// looked up under d.mu at call time; a nil seam, a fetch failure, or a
	// permanent rejection all fall back to postPRComment, so the plain comment is
	// still the floor this feature stands on.
	postPRReview   func(ctx context.Context, repo string, pr int, commitID, body string, comments []scm.InlineComment) error
	prReviewTarget func(ctx context.Context, repo string, pr int) (headSHA, diff string, err error)

	// authedLogin resolves lola's OWN gh login (scm.AuthedLogin), consulted at most
	// ONCE per daemon lifetime via resolveSelfLogin (selfLoginOnce) so the watch's
	// self-feedback filter costs no per-cycle exec. selfLogin caches the result.
	authedLogin   func(ctx context.Context) (string, error)
	selfLoginOnce sync.Once
	selfLogin     string

	// Review pass queue (reviewworker.go). A pass provider's exec is the one
	// review-side call that runs for MINUTES (a claude-session review reads the
	// PR's files), so it never runs on the observe loop: the observer enqueues a
	// job and a single worker drains them one at a time. reviewBusy dedups a
	// session/kind already queued or running; reviewFails counts consecutive
	// could-not-answer outcomes per session/kind/PR so a retried pass gives up
	// after reviewMaxAttempts instead of re-running forever. Both guarded by
	// reviewMu.
	reviewMu    sync.Mutex
	reviewCh    chan reviewJob
	reviewBusy  map[string]bool
	reviewFails map[string]int
	// reviewActive includes manual passes, which do not enter reviewBusy's queue.
	// Counts allow concurrent manual requests without prematurely clearing activity.
	reviewActive map[string]int // guarded by reviewMu, keyed by session/lane ID
	// reviewDetached marks a session whose phone-forced review runs detached
	// (reviewremote.go); a second one is refused until it ends. Guarded by
	// reviewMu.
	reviewDetached map[string]bool
	// runDetachedReview is the test seam for the detached pass; nil runs
	// handleReviewProvider.
	runDetachedReview func(ctx context.Context, sessionID, kind string) (protocol.ReviewData, error)

	// escSummaries carries a brain escalation summary from react's Urgent notify
	// (reactCIFailed) to the P4 blocked Linear comment (writeBackEscalation) in
	// the SAME observe cycle, so one claude call feeds both. Guarded by brainMu;
	// each entry is consumed (deleted) by writeBackEscalation.
	//
	// brainCycleCtx is the CURRENT observe cycle's shared brain budget: one
	// brainTimeout for the WHOLE cycle (not per session), derived from
	// shutdownCtx so a hung `claude -p` is capped for the cycle and abortable at
	// shutdown. observeNative sets it at cycle start and clears it at the end;
	// the summary helpers read it (falling back to their own ctx when nil, e.g.
	// react called directly in tests). Also guarded by brainMu.
	brainMu       sync.Mutex
	escSummaries  map[string]string
	brainCycleCtx context.Context

	// shutdownCtx is the daemon's root context, cancelled on signal/stop. The
	// observe/tick cycles run on WithoutCancel derivatives so their read/write
	// execs FINISH rather than abort; the OPT-IN brain summaries are the one
	// exception — they are read-only and safe to abort, so they derive their
	// bounded context from THIS one (via brainCycleCtx) so a hung claude is
	// killed at shutdown instead of delaying it up to the brain timeout. nil
	// until Run sets it (and in tests) → brain calls fall back to their own ctx.
	shutdownCtx context.Context

	// runtimeHealth is the tick precheck seam (SPEC step 1 successor): it
	// reports whether the native runtime's external tools — tmux, git, and
	// the dispatching context's coding-agent binary (claude|codex|opencode,
	// resolved by the caller and passed in) — are all resolvable, returning
	// an error naming the first missing one. Checked once per tick and by
	// cmd=status; a failing check skips the tick WITHOUT mutating seen/labels
	// (the same discipline as the old AO-down rule). Overridable in tests.
	runtimeHealth func(binary string) error
	// validateLocalCheckout verifies an existing project checkout before borrowing it.
	validateLocalCheckout func(context.Context, string, string, string) error

	web webui.Listener

	// Remote phone listener ([remote], remotewire.go). remote is the TLS
	// listener a paired mobile client speaks the protocol.Frame envelope to,
	// and panes is the pane-attach registry it subscribes through. Both are nil
	// until startRemote builds one, which only happens when the [remote] table
	// asks for a listener or a relay-only server (RemoteConfig.Serves).
	//
	// They have their OWN mutex rather than living under d.mu, for two reasons.
	// Binding a socket and loading the device identity are I/O, and d.mu is the
	// lock every tick, every observe cycle and every socket command takes; and
	// handleReload holds d.mu while it swaps the config, so a rebind driven
	// from there has to happen after that unlock or the daemon stalls for the
	// length of a TLS listener's teardown.
	//
	// LOCK ORDER is remoteMu -> d.mu and never the reverse: startRemote reads
	// the config under d.mu, RELEASES it, and only then takes remoteMu, under
	// which it may take d.mu again to build a tmux client.
	//
	// paneRegistry is the construction seam: it returns a Registry with its
	// tmux/vtterm seams already filled. startRemote installs Resolve on the
	// result itself and never lets the seam supply it, because identity is the
	// one question only the daemon can answer (see resolvePaneName) and a test
	// that provided its own gate would be proving nothing about the wiring.
	// remoteErr is the last reason a listener did not come up, kept so
	// cmd=pairBegin can REPORT it instead of the caller guessing (a bind
	// failure, or an unsaved device registry). It is cleared whenever a
	// listener starts.
	remoteMu sync.Mutex
	// bridge is the sandbox HOOK BRIDGE listener + secret (hookbridge.go): a
	// loopback TCP port open only while some project is sandboxed.
	bridge    hookBridge
	remote    *remote.Server
	remoteErr string
	// remoteUnsaved: the server is held off because the registry holds a
	// revocation only in memory. Under remoteMu.
	remoteUnsaved bool
	panes         *panebus.Registry
	paneRegistry  func() *panebus.Registry
	// advertiser publishes the listener on the local network (internal/mdns),
	// so a phone finds this Mac by name instead of by an address that changes
	// with every network. Held under remoteMu with the listener because its
	// lifetime is exactly the listener's: a rebind replaces both. nil until the
	// first listener comes up, and nil forever on a build with no listener.
	advertiser *mdns.Advertiser

	// devices is the paired-phone registry and pairer the pairing window. Both
	// are created ONCE in newDaemon and outlive every listener rebuild, so a
	// reload or a rebind keeps paired devices and an open pairing window. They
	// carry their own mutexes and are never held across remoteMu or d.mu;
	// registry subscribers run outside the registry's lock.
	devices *devices.Registry
	pairer  *remote.Pairer
	// members are the teammates pinned to attach to our shared sessions, owners
	// the ones whose shared sessions we will attach to (docs/team-sessions.md).
	// Separate files: a pin in one direction grants nothing in the other.
	members *devices.Registry
	owners  *devices.Registry
	shares  *shareState
	// remoteServes is the last answer of RemoteConfig.Serves, so a reload can
	// tell that a hub join or leave changed whether a server should exist even
	// though [remote] itself did not.
	remoteServes atomic.Bool
	// adopting is true while adoptNativeSessions re-inserts survivors: those are not
	// new sessions, so [hub].share_new_sessions must not share them.
	adopting atomic.Bool
	// newShares counts in-flight shareNewSession goroutines (tests wait on it).
	newShares sync.WaitGroup
	// watch is the event push hub (docs/mobile/02-events.md); hubRelay is the
	// relay leg to lola-hub (docs/mobile/03-hub-relay.md).
	watch    *watchHub
	hubRelay *hubRelay
	// Lazily built per-daemon state of the phone surface; each getter builds
	// its value once, so a Daemon assembled without newDaemon (tests) works
	// too. attach holds the open image uploads (attachimage.go), tickets the
	// per-(project, scope) Linear ticket cache (tickets.go), talkErrs which
	// sessions' last pane read failed (talkstate.go).
	attachOnce  sync.Once
	attach      *attachRegistry
	ticketsOnce sync.Once
	tickets     *ticketsCache
	talkErrOnce sync.Once
	talkErrs    *talkReadErrs
	// mdnsStart is internal/mdns's exec seam, for tests that must not spawn
	// dns-sd. nil uses the real one.
	mdnsStart mdns.Starter

	// forwards are the live dev-server forwards, keyed by session and target
	// (internal/daemon/devforwardwire.go). They exist only while a session is
	// the ACTIVE one and only when [remote].dev_forward is set. forwardOpen and
	// forwardHosts are the seams tests use so no listener is opened and no
	// interface is enumerated.
	forwardMu    sync.Mutex
	forwards     map[devForwardKey]liveForward
	forwardOpen  func(host, target string) (string, io.Closer, error)
	forwardHosts func() []string

	// Socket-initiated tick work (pollOnce) is tracked separately from the
	// worker/reconcile goroutines so graceful shutdown can drain it too.
	shutMu   sync.Mutex
	draining bool
	connWg   sync.WaitGroup

	// agent is the native Linear agent's loop state ([linear_agent],
	// linearagent.go); always non-nil, idle while the table is disabled.
	agent *linearAgentRuntime
	// agentWebhookSecret overrides the webhook signing-secret lookup (tests).
	agentWebhookSecret func(config.LinearAgentConfig) (string, error)
}

func newDaemon(cfg *config.Config, lin linear.API, logger *log.Logger, home string) *Daemon {
	d := &Daemon{
		cleanup:  worktreeInventory{request: make(chan struct{}, 1)},
		log:      logger,
		home:     home,
		cfg:      cfg,
		lin:      lin,
		linOK:    lin != nil,
		workers:  map[string]*worker{},
		tickMus:  map[string]*sync.Mutex{},
		inflight: newInflightSet(),
		seen:     newSeenStore(filepath.Join(home, "state")),
		status:   newStatusTracker(),
		sessions: session.NewStore(filepath.Join(home, "state")),
		ssh:      newSSHState(),
		events:   newEventLog(eventLogCap),

		hookWarned: map[string]bool{},
		ckptLocks:  map[string]*sync.Mutex{},
		agent:      newLinearAgentRuntime(),
	}
	d.workReadOnly = os.Getenv("LOLA_WORK_READ_ONLY") == "1"
	d.workWake = make(chan struct{}, 1)
	d.workStore, d.workErr = work.Open(filepath.Join(home, "state", "work.json"))
	if d.workErr != nil {
		logger.Printf("Work disabled: %v", d.workErr)
	}
	d.goals, d.goalsErr = goal.Open(filepath.Join(home, "state", "goals.json"))
	if d.goalsErr != nil {
		logger.Printf("goal store: %v (issue dispatch held)", d.goalsErr)
	}
	d.goalPlans, d.goalPlansErr = goalplan.Open(filepath.Join(home, "state", "goal-plans.json"))
	if d.goalPlansErr != nil {
		logger.Printf("goal proposals: %v (new proposals held)", d.goalPlansErr)
	}
	d.knowledge, d.knowledgeErr = knowledge.Open(filepath.Join(home, "state", "knowledge.json"))
	if d.knowledgeErr != nil {
		logger.Printf("knowledge: %v (lessons omitted)", d.knowledgeErr)
	}
	d.profileReviews, d.profileErr = reviewprofile.Open(filepath.Join(home, "state", "profile-reviews.json"))
	if d.profileErr != nil {
		logger.Printf("specialist reviews: %v (required reviews held)", d.profileErr)
	}
	d.profilePaths = (&worktree.Manager{}).ProfilePaths
	ports, perr := portlease.Open(filepath.Join(home, "state", "ports.json"))
	if perr != nil {
		logger.Printf("port leases: %v (starting with none)", perr)
	}
	d.ports = ports
	d.spend = newSpendState(home, func(f string, a ...any) { d.logf("", f, a...) })
	d.devices = devices.Open(home, time.Now, d.remoteLogf)
	d.pairer = remote.NewPairer(d.devices, time.Now, d.remoteLogf)
	d.devices.Subscribe(d.devicesChanged)
	d.members = devices.OpenMembers(home, time.Now, d.remoteLogf)
	d.owners = devices.OpenOwners(home, time.Now, d.remoteLogf)
	d.members.Subscribe(d.membersChanged)
	d.watch = newWatchHub(d)
	d.hubRelay = &hubRelay{}
	d.pokeStatusOnChange()
	// Every committed session change reaches the watch hub as a poke; the hub
	// decides what to publish and does nothing when no phone is watching.
	d.sessions.OnChange(func(c session.Change) {
		if c.Prev == nil && c.Next != nil && !d.adopting.Load() {
			// A new session: [hub].share_new_sessions may share it. Off this
			// callback (it runs under the store lock and must not call back in).
			d.newShares.Add(1)
			go func() {
				defer d.newShares.Done()
				d.shareNewSession(c.ID)
			}()
		}
		bits := pokeRow
		if talkFieldsChanged(c.Prev, c.Next) {
			bits |= pokeTalk
		}
		d.watch.PokeSession(c.ID, bits)
		if headChanged(c.Prev, c.Next) {
			d.watch.PokeDiff(c.ID, protocol.DiffCauseHead)
		}
	})
	// Feed the activity ring from every status transition the store commits
	// (the spawn birth is recorded separately at the dispatch site).
	d.sessions.OnTransition(func(from string, s session.Session) {
		d.recordSessionEvent(from, s)
		// A notable transition is also the status interpreter's trigger. Runs
		// under the store lock: interpretOnTransition does nothing but cheap
		// field checks and a non-blocking channel send.
		d.interpretOnTransition(from, s)
	})
	d.interpretCh = make(chan string, interpretQueueCap)
	d.interpretBusy = map[string]bool{}
	d.reviewCh = make(chan reviewJob, reviewQueueCap)
	d.reviewBusy = map[string]bool{}
	d.reviewFails = map[string]int{}
	d.openPR = d.ghOpenPR
	scmc := &scm.Client{}
	d.prForBranch = scmc.PRForBranch
	d.dependabot = scmc.Dependabot
	d.listOpenPRs = scmc.ListOpenPRs
	d.prReadiness = scmc.Readiness
	d.prModifiedFiles = scmc.PRModifiedFiles
	d.prsCache = newPRCache()
	d.failingChecks = scmc.FailingChecks
	d.requiredChecks = scmc.RequiredChecks
	d.failingChecksAmong = scmc.FailingChecksAmong
	d.setCommitStatus = scmc.SetCommitStatus
	d.verifyReviewHead = (&worktree.Manager{}).VerifyReviewHead
	d.deleteMergedRemoteBranch = (&worktree.Manager{}).DeleteMergedRemoteBranch
	d.reviewComments = scmc.ReviewComments
	// Flexible-review raw seams (the exec CLIENTS are built later by
	// setReviewProvidersLocked from the catalog / legacy synthesis). The watch
	// fetch is the self-filtering variant (selfLogin "" ⇒ no filter); the github
	// WRITE and the self-login resolver are the two new gh seams. All overridden
	// by tests after construction.
	d.coderabbitComments = scmc.CodeRabbitCommentsExcluding
	d.postPRComment = scmc.PostPRComment
	d.postPRReview = scmc.PostPRReview
	d.prReviewTarget = scmc.PRReviewTarget
	d.authedLogin = scmc.AuthedLogin
	d.sendKeys = func(ctx context.Context, tmuxName, text string) error {
		return d.tmuxClient().SendKeys(ctx, tmuxName, text)
	}
	d.sendKeysTyped = func(ctx context.Context, tmuxName, text string) error {
		return d.tmuxClient().SendKeysTyped(ctx, tmuxName, text)
	}
	d.sendKeysPasted = func(ctx context.Context, tmuxName, text string) error {
		return d.tmuxClient().SendKeysPasted(ctx, tmuxName, text)
	}
	d.sendEscape = func(ctx context.Context, tmuxName string) error {
		return d.tmuxClient().SendEscape(ctx, tmuxName)
	}
	d.sendBackground = func(ctx context.Context, tmuxName string) error {
		return d.tmuxClient().SendBackground(ctx, tmuxName)
	}
	d.sendKey = func(ctx context.Context, tmuxName, key string) error {
		return d.tmuxClient().SendKey(ctx, tmuxName, key)
	}
	d.paneCursor = func(ctx context.Context, tmuxName string) (attention.Cursor, error) {
		c, err := d.tmuxClient().PaneCursor(ctx, tmuxName)
		return attention.Cursor(c), err
	}
	d.paneVisible = func(ctx context.Context, tmuxName string) (string, error) {
		return d.tmuxClient().CaptureVisible(ctx, tmuxName)
	}
	d.humanLock = d.lockHumanPrompt
	d.readPrompt = attention.ReadPrompt
	d.feedAdvance = d.advanceFeed
	d.hookCounts = map[string]*hookTally{}
	d.timeline = make(chan timelineEvent, timelineBuffer)
	d.promptAttached = func(ctx context.Context, tmuxName string) (bool, error) {
		return d.tmuxClient().HasAttachedClient(ctx, tmuxName)
	}
	// Brain context-gathering seams (P5.25). brain / brainSummarize stay nil
	// here: the brain is built by Run/handleReload from [brain] and left off in
	// tests unless they install a fake seam — so newDaemon alone is a no-brain,
	// generic-template daemon.
	d.paneTail = func(ctx context.Context, tmuxName string, lines int) (string, error) {
		return d.tmuxClient().CapturePane(ctx, tmuxName, lines)
	}
	d.stackDevPane = func(ctx context.Context, name string, lines int) (string, string, error) {
		return d.tmuxClient().CapturePaneInDir(ctx, name, lines)
	}
	d.prDiff = scmc.PRDiff
	d.worktreeDiff = gitdiff.Diff
	d.checkpoints = checkpoint.Git{}
	d.commitDiff = gitdiff.Between
	d.changedFiles = gitdiff.Differ{}.ChangedFiles
	d.overlapWarned = map[string]string{}
	d.behindBy = scmc.BehindBy
	d.mergePR = scmc.MergePR
	d.worktreeStat = gitdiff.Differ{}.Stat
	d.markPRReady = scmc.MarkPRReady
	d.closePR = scmc.ClosePR
	// A no-op notifier until Run/reload resolves the [notify] config; keeps the
	// engine free of nil checks. notify.New always returns a non-nil Notifier.
	d.notifier = notify.New(notify.NotifyConfig{})
	d.runtimeHealth = checkRuntimeHealth
	d.hub = newHubWire()
	return d
}

// checkRuntimeHealth is the production runtimeHealth: the native runtime is
// healthy when tmux is available, git resolves, and the dispatching context's
// coding-agent binary is on PATH. The caller resolves that binary from the
// agent kind (claude|codex|opencode); an empty binary falls back to "claude"
// so a probe with no resolved agent behaves exactly as before. Codex also
// requires verified auto-approval support, cached until the binary changes.
func checkRuntimeHealth(binary string) error {
	if binary == "" {
		binary = "claude"
	}
	if !(&tmux.Client{Bin: "tmux"}).Available() {
		return errors.New("missing tmux")
	}
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("missing git")
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return fmt.Errorf("missing %s", binary)
	}
	if binary == "codex" {
		return checkCodexCapability(path)
	}
	return nil
}

// Run starts the daemon: loads config, starts per-poll goroutines and the
// unix socket server, and blocks until SIGTERM/SIGINT or a stop command.
func Run(ctx context.Context) error {
	home, err := config.Home()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}

	logFile, err := os.OpenFile(filepath.Join(home, "daemon.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	logger := log.New(io.MultiWriter(os.Stderr, logFile), "", log.LstdFlags)
	// Before anything resolves an agent home: see dropSessionEnv.
	if dropped := dropSessionEnv(home); len(dropped) > 0 {
		logger.Printf("daemon: started from a session's environment; ignoring its %s", strings.Join(dropped, ", "))
	}

	cfgPath, err := config.DefaultPath()
	if err != nil {
		return err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		logger.Printf("config load failed: %v", err)
		return err
	}
	// Validate the FILE's config, then overlay the team policy (hubpolicy.go):
	// the overlay is runtime-only and is never validated as if it were a file.
	cfgInvalid := cfg.Validate()
	teamPolicy := overlayTeamPolicy(cfg, filepath.Join(home, "state"))
	labelNotes, labelMemoNow := resolveLabelRefs(ctx, cfg, nil, nil)
	for _, n := range labelNotes {
		logger.Printf("labels: %s", n)
	}
	d := newDaemon(cfg, nil, logger, home)
	d.teamPolicy = teamPolicy
	d.labelMemo = labelMemoNow
	if teamPolicy.applied {
		logger.Printf("hub: team policy v%d applied (%d locked key(s))", teamPolicy.version, len(teamPolicy.keys))
	}
	d.spend.claude = quota.NewClaudePoller(filepath.Join(home, "state", "quota-claude-api.json"), nil)

	// Native runtime (PLAN P2): lola's own worktree+tmux+claude spawner. The
	// generated per-session Claude Code settings wire the lifecycle hooks to
	// `<lolaBin> hook <event>`, so LolaBin must be THIS executable.
	lolaBin, err := os.Executable()
	if err != nil {
		logger.Printf("resolve lola binary (session hooks fall back to PATH lookup): %v", err)
		lolaBin = "lola"
	}
	// os.Executable names a path, not the running image: a daemon started from
	// a session worktree's build keeps running after that worktree (and its
	// binary) is deleted. Never hand such a path to sessions or review panes.
	if stable := runtime.ResolveLolaBin(lolaBin, filepath.Join(home, "worktrees"), exec.LookPath, nil); stable != lolaBin {
		logger.Printf("lola binary %q is gone or inside a worktree; sessions use %q (restart the daemon from it to run that build)", lolaBin, stable)
		lolaBin = stable
	}
	d.lolaBin = lolaBin
	nat := newNativeRuntime(cfg, home, lolaBin, d.linearKey, d.nativeLogf, d.ports, d.hookToken, d.knowledgeBrief)
	nat.SessionRecorded = d.sessionRecorded
	d.native = nat
	// One `tmux ls` per observe cycle answers liveness for EVERY session (and
	// carries #{session_activity}, the zero-cost output-freshness stamp) —
	// replacing N per-session `has-session` execs. Wired HERE (production
	// Run), not in newDaemon: a bare test daemon must never exec the real
	// tmux, and nil makes the observer fall back to per-session Alive.
	d.listTmuxSessions = func(ctx context.Context) ([]tmux.Session, error) {
		return d.tmuxClient().ListSessions(ctx)
	}
	d.deadPanes = func(ctx context.Context) (map[string]bool, error) {
		return d.tmuxClient().DeadPanes(ctx)
	}
	// Stray-dev-server sweep (dev.go): wired only when lsof is actually there,
	// so a host without it takes the nil path once instead of failing an exec
	// on every activation. Like the seams above, production Run only — a bare
	// test daemon must never exec the real lsof.
	if finder := (&portproc.Finder{}); finder.Available() {
		d.portListeners = finder.Listeners
	} else {
		logger.Printf("lsof not found: a dev take-over cannot reclaim a port from a stray dev server in a worktree")
	}
	d.realNative = true
	// Reaction notifier (PLAN P3.20): resolve the [notify] table into a live
	// desktop/Slack fan-out. Rebuilt on reload (handleReload). The Slack webhook
	// URL is resolved from its env-var name here and never logged.
	d.notifier = notify.New(cfg.ResolveNotify())
	// Orchestrator brain (PLAN P5.25): build the OPT-IN summarizer from [brain].
	// Disabled by default (nil ⇒ generic templates). Check availability ONCE at
	// startup: an operator who enabled the brain but has no claude on PATH gets a
	// single log line and the generic behavior, never a per-cycle error.
	d.mu.Lock()
	d.setBrainLocked(cfg.Brain)
	d.setStatusAgentLocked(cfg.StatusAgent)
	brainEnabledButMissing := cfg.Brain.Enabled && d.brain == nil
	// Flexible review system: build the provider catalog (or synthesize it from
	// the legacy [review]/[coderabbit] tables) and its per-kind exec clients.
	// Disabled by default (empty catalog ⇒ every pass/watch off). Availability is
	// resolved ONCE here: an operator who enabled a pass provider whose binary is
	// missing gets a single log line and that provider simply never answers (or is
	// skipped in a fallback chain), never a per-cycle error.
	d.setReviewProvidersLocked(cfg)
	reviewWarn := d.reviewUnavailableWarnLocked()
	d.mu.Unlock()
	if brainEnabledButMissing {
		logger.Printf("brain: [brain].enabled is true but claude is not available on PATH — using generic notify/comment templates")
	}
	if reviewWarn != "" {
		logger.Printf("%s", reviewWarn)
	}
	if err := cfgInvalid; err != nil {
		// Not fatal: the daemon stays up so status/reload can surface and
		// fix it — but polls are HELD (never ticked). Reload rejects the
		// same config, and running e.g. a label-mode poll whose flip labels
		// were hand-deleted would re-spawn issues hourly.
		logger.Printf("config invalid, polls held until a valid config is reloaded: %v", err)
		d.cfgErr = "config invalid: " + err.Error()
	}

	if !cfg.LinearDisabled() {
		if _, err := d.ensureLinear(); err != nil {
			// Keep the daemon alive; status reports linearOk=false. Never log
			// the key itself — secrets errors only name the sources tried.
			logger.Printf("linear API key unavailable: %v", err)
		}
	}

	sock := filepath.Join(home, "lola.sock")
	ln, err := claimSocket(sock)
	if err != nil {
		logger.Printf("%v", err)
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	d.cancel = cancel
	// Root context for the OPT-IN brain summaries: unlike the shielded
	// observe/tick execs, a hung `claude -p` is read-only and safe to abort, so
	// it hangs off this shutdown-cancellable ctx (see brainCycleCtx). Set before
	// the observe loop starts so it is always visible to a brain call.
	d.shutdownCtx = ctx
	defer cancel()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sig)
	go func() {
		select {
		case s := <-sig:
			logger.Printf("signal %v: shutting down", s)
			cancel()
		case <-ctx.Done():
		}
	}()

	// Migration guard (one-time): warn about lola sessions still running on the
	// user's DEFAULT tmux server from before the "-L lola" isolation change —
	// they are orphaned, invisible to this daemon, and `lola kill` cannot reach
	// them.
	d.warnPreMigrationSessions(ctx)

	// Session adoption (PLAN P2.15): re-pair surviving tmux sessions and
	// worktrees from a previous daemon into the store BEFORE the first tick,
	// so adopted sessions count against the cap right away.
	d.adoptNativeSessions(ctx)

	d.syncWorkers(ctx)

	d.wg.Add(1)
	go d.reconcileLoop(ctx)

	d.wg.Add(1)
	go d.worktreeScanLoop(ctx)

	d.wg.Add(1)
	go d.observeLoop(ctx)

	// Spend scan (usage.go): local file reads only, so it shares the observer's
	// shielding needs with none of its exec deadlines; the CANCELLABLE context
	// is enough, since an aborted pass loses nothing the next one won't redo.
	d.wg.Add(1)
	go d.usageLoop(ctx)

	// Status interpreter worker ([statusagent], statusagentwire.go). On the
	// CANCELLABLE run context, deliberately not shutdown-shielded: an
	// interpretation is read-only and safe to abort.
	d.wg.Add(1)
	go d.interpretLoop(ctx)

	// Review pass worker ([review] pass providers, reviewworker.go). Same
	// posture as the interpreter: the CANCELLABLE run context, because a review
	// is a read-only exec that may run for many minutes and must not hold up
	// graceful shutdown.
	d.wg.Add(1)
	go d.reviewLoop(ctx)

	// The phone listener ([remote], remotewire.go). Same posture as the two
	// workers above: the CANCELLABLE run context, because everything it does is
	// read-only fan-out or a request already in flight. It binds nothing unless
	// the table asks for one AND this build carries an authenticator, and a
	// failure to bind is logged rather than fatal — a daemon that will not
	// start because a port is taken is strictly worse than one that polls
	// without a phone attached.
	d.startRemote(ctx)

	// The sandbox hook bridge (hookbridge.go): open only while a project is
	// sandboxed, and a bind failure is logged rather than fatal, like [remote].
	d.syncHookBridge(ctx)
	// The native Linear agent ([linear_agent], linearagent.go). The loop always
	// runs and idles while the table is disabled, so a reload can turn it on;
	// the optional webhook doorbell binds at startup only.
	d.wg.Add(1)
	go d.linearAgentLoop(ctx)
	d.startLinearAgentWebhook(ctx)
	// Agent-assisted ssh (ssh.go): read what a previous daemon left and start the
	// monitors. Masters survive a restart by design, running commands do not.
	d.startSSH(ctx)
	d.startTimeline()
	d.wg.Add(1)
	go d.goalLoop(ctx)
	if d.workStore != nil && !d.workReadOnly {
		d.wg.Add(1)
		go d.workLoop(ctx)
	}

	// The lola-hub loop (hubwire.go): idle unless [hub].enabled and joined.
	// Its cycles are shutdown-shielded like the observer's (a claim must not be
	// cut from its spawn); the loop itself stops on ctx.
	d.wg.Add(1)
	go d.hubLoop(ctx)
	d.wg.Add(1)
	go d.hubDoorbellLoop(ctx)

	// The relay leg to the hub (hubrelay.go) and the event push hub
	// (watchhub.go). Both end on ctx and are waited for by d.wg.
	d.wg.Add(1)
	go d.hubRelayLoop(ctx)
	go d.shareLoop(ctx)
	d.wg.Add(1)
	go d.watch.run(ctx)

	go d.serve(ctx, ln)

	// The browser is an optional desktop client of this same socket. A bad
	// certificate or busy LAN address must not prevent local operation.
	_ = d.syncWeb()

	logger.Printf("daemon started (socket %s)", sock)
	<-ctx.Done()

	// Graceful shutdown: stop tickers, wait for in-flight ticks (worker,
	// reconcile AND socket-initiated pollOnce) to finish, close the socket,
	// remove the socket file, exit nil. Ticks run on a context shielded from
	// this cancellation (see safeTick), so they finish rather than abort.
	// Native tmux sessions are deliberately NOT killed here: the tmux server
	// owns them and they survive lola restarts by design — the next daemon
	// re-adopts them (adoptNativeSessions).
	// The remote listener goes FIRST and finishes its own work: it closes its
	// listeners, then every live connection and pane stream, and only then
	// waits for its own goroutines. That ordering is the invariant — drainConnWork
	// below is an UNBOUNDED Wait built for bounded socket work, and a phone
	// holding a pane stream open for hours is the opposite of that, so anything
	// still streaming when the drain starts hangs shutdown until the phone
	// happens to disconnect.
	// Each step is timed: a slow stop names its cause in the log.
	step := func(name string, f func()) {
		start := time.Now()
		f()
		if took := time.Since(start); took > time.Second {
			logger.Printf("shutdown: %s took %s", name, took.Round(100*time.Millisecond))
		}
	}
	step("web listener", d.web.Close)
	step("remote listener", d.stopRemote)
	// No phone can reach an upload now; end the open ones so their temp
	// files go now rather than at the next daemon's first upload.
	step("attachments", d.abortAttachments)
	step("hook bridge", d.stopHookBridge)
	step("ssh", d.stopSSH)
	defer d.stopTimeline() // last, so what the shutdown itself emits is still written
	// Before the worker drain: a forward holds accepted connections open for as
	// long as a browser keeps them, which is exactly the unbounded wait the
	// drain below is not built for.
	step("dev forwards", d.stopDevForwards)
	step("poll workers", d.stopAllWorkers)
	step("background loops (observer, hub, goals, reviews)", d.wg.Wait)
	step("socket work in flight", d.drainConnWork)
	ln.Close()
	os.Remove(sock)
	logger.Printf("daemon stopped")
	return nil
}

// claimSocket binds the daemon's unix socket. If another live daemon is
// already serving it, starting a second instance is refused — silently
// stealing the socket would leave two daemons polling (and double-spawning)
// concurrently. Only a stale socket file (nothing accepting) is removed.
func claimSocket(sock string) (net.Listener, error) {
	if conn, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		conn.Close()
		return nil, fmt.Errorf("another lola daemon is already serving %s (stop it first)", sock)
	}
	_ = os.Remove(sock) // stale socket from a previous run
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		ln.Close()
		os.Remove(sock)
		return nil, err
	}
	return ln, nil
}

// beginConnWork registers socket-initiated tick work so shutdown waits for
// it; returns false once draining has begun (the work must be refused).
func (d *Daemon) beginConnWork() bool {
	d.shutMu.Lock()
	defer d.shutMu.Unlock()
	if d.draining {
		return false
	}
	d.connWg.Add(1)
	return true
}

func (d *Daemon) drainConnWork() {
	d.shutMu.Lock()
	d.draining = true
	d.shutMu.Unlock()
	d.connWg.Wait()
}

// ensureLinear returns the Linear client, resolving the API key on demand so
// the daemon recovers once a missing key is provisioned.
func (d *Daemon) ensureLinear() (linear.API, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lin != nil {
		return d.lin, nil
	}
	if !d.cfg.Linear.Configured() {
		return nil, errors.New("connect Linear in Settings to use this feature")
	}
	key, err := secrets.LinearAPIKey(d.cfg.Linear.APIKeyKeychain, d.cfg.Linear.APIKeyEnv)
	if err != nil {
		d.setLinOK(false)
		return nil, err
	}
	d.lin = linear.New(d.cfg.Linear.Endpoint, key)
	d.setLinOK(true)
	return d.lin, nil
}

// linearKey resolves the current Linear API key for forwarding into a native
// session's 0600 .lola/env file. It re-reads the configured source (Keychain >
// env) on every call so a rotated key is picked up on the next spawn, and
// returns "" on any error so spawning is NEVER blocked on secret resolution —
// the session then simply gets no LINEAR_API_KEY. The key is only ever a return
// value here; it is never cached on the native runtime as a plain string.
func (d *Daemon) linearKey() string {
	d.mu.Lock()
	kc, env := d.cfg.Linear.APIKeyKeychain, d.cfg.Linear.APIKeyEnv
	d.mu.Unlock()
	if kc == "" && env == "" {
		return ""
	}
	key, err := secrets.LinearAPIKey(kc, env)
	if err != nil {
		return ""
	}
	return key
}

func (d *Daemon) setLinearOK(ok bool) {
	d.mu.Lock()
	d.setLinOK(ok)
	d.mu.Unlock()
}

// invalidateLinear drops the cached client on an auth failure so the next
// ensureLinear re-resolves the API key (Keychain > env). Without this a
// rotated/revoked key would be reused until a full daemon restart.
func (d *Daemon) invalidateLinear() {
	d.mu.Lock()
	d.lin = nil
	d.setLinOK(false)
	d.mu.Unlock()
}

// viewer resolves and caches viewer.id (needed for assignee_mode=me).
func (d *Daemon) viewer(ctx context.Context, api linear.API) (string, error) {
	d.mu.Lock()
	v := d.viewerID
	d.mu.Unlock()
	if v != "" {
		return v, nil
	}
	u, err := api.Viewer(ctx)
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	d.viewerID = u.ID
	d.mu.Unlock()
	return u.ID, nil
}

// intervalLocked returns the effective poll interval; caller holds d.mu.
// config.Load already clamps, but reload/enable paths re-enforce the 30s floor.
func (d *Daemon) intervalLocked() time.Duration {
	iv := d.cfg.Defaults.PollInterval
	if iv == 0 {
		iv = config.DefaultPollInterval
	}
	if iv < config.MinPollInterval {
		iv = config.MinPollInterval
	}
	return iv
}

// syncWorkers reconciles running poll goroutines with the current config:
// starts new/newly-enabled polls, stops removed/disabled ones, restarts
// changed ones (or all, when the interval changed), leaves the rest alone.
func (d *Daemon) syncWorkers(ctx context.Context) {
	d.mu.Lock()
	iv := d.intervalLocked()
	desired := map[string]config.Project{}
	if d.cfgErr == "" { // invalid config: hold ALL polls (status surfaces why)
		for _, p := range d.cfg.PollingProjects() {
			if p.Enabled {
				desired[p.Name] = p
			}
		}
	}
	var toStop []*worker
	for name, w := range d.workers {
		p, ok := desired[name]
		if ok && w.interval == iv && reflect.DeepEqual(w.poll, p) {
			delete(desired, name) // unchanged: leave running
			continue
		}
		toStop = append(toStop, w)
		delete(d.workers, name)
	}
	d.mu.Unlock()

	// Wait for stopped workers outside d.mu: a mid-tick worker briefly
	// takes d.mu for its config snapshot.
	for _, w := range toStop {
		close(w.stop)
		<-w.done
	}

	d.mu.Lock()
	for name, p := range desired {
		if _, exists := d.workers[name]; exists {
			continue
		}
		d.startWorkerLocked(ctx, name, p, iv)
	}
	d.mu.Unlock()
}

func (d *Daemon) startWorkerLocked(ctx context.Context, name string, p config.Project, iv time.Duration) {
	w := &worker{poll: p, interval: iv, stop: make(chan struct{}), done: make(chan struct{})}
	d.workers[name] = w
	d.wg.Add(1)
	go d.pollLoop(ctx, name, w)
}

func (d *Daemon) stopAllWorkers() {
	d.mu.Lock()
	ws := d.workers
	d.workers = map[string]*worker{}
	d.mu.Unlock()
	for _, w := range ws {
		close(w.stop)
		<-w.done
	}
}

func (d *Daemon) pollLoop(ctx context.Context, name string, w *worker) {
	defer d.wg.Done()
	defer close(w.done)
	t := time.NewTicker(w.interval)
	defer t.Stop()
	d.safeTick(ctx, name) // immediate first tick
	for {
		select {
		case <-w.stop:
			return
		case <-ctx.Done():
			return
		case <-t.C:
			d.safeTick(ctx, name)
		}
	}
}

// safeTick runs one real tick under the poll's mutex; a poll error or panic
// never crashes the daemon — it surfaces via status and the log.
func (d *Daemon) safeTick(ctx context.Context, name string) {
	defer func() {
		if r := recover(); r != nil {
			d.logf(name, "tick panic (daemon keeps running): %v", r)
			d.status.setError(name, fmt.Sprintf("tick panic: %v", r))
		}
	}()
	mu := d.tickMutex(name)
	mu.Lock()
	defer mu.Unlock()
	// Shutdown cancels ctx to stop the poll loops, but an in-flight tick
	// must FINISH, not abort (agent-rules "Daemon"): a cancelled context
	// would SIGKILL a running native spawn and abort the post-spawn label
	// flip, corrupting dedup state. Run waits for us via d.wg.
	_, _ = d.tick(context.WithoutCancel(ctx), name, false) // tick logs and records its own errors
}

// tickMutex returns the per-poll mutex ensuring a tick never runs twice
// concurrently for one poll (ticker vs pollOnce).
func (d *Daemon) tickMutex(name string) *sync.Mutex {
	d.tickMuMu.Lock()
	defer d.tickMuMu.Unlock()
	m, ok := d.tickMus[name]
	if !ok {
		m = &sync.Mutex{}
		d.tickMus[name] = m
	}
	return m
}

// tmuxClient builds a tmux client on the configured isolated server socket
// (default "lola"), so every daemon-side tmux op — SendKeys, CapturePane — targets
// the same server the sessions actually live on. The socket name is read under
// d.mu because handleReload swaps d.cfg under the same lock; an unlocked read
// races that write (caught by -race). Reading it live also keeps this client on
// the SAME server as the native runtime, which handleReload rebuilds whenever the
// socket name changes — otherwise a socket-only reload would split the observer
// (native runtime) and send-keys/capture (this client) onto two servers. Never
// called while d.mu is held (only via the sendKeys / paneTail seams), so the
// lock cannot deadlock.
func (d *Daemon) tmuxClient() *tmux.Client {
	d.mu.Lock()
	c := d.cfg.TmuxClient("tmux", d.home)
	d.mu.Unlock()
	return c
}

// newNativeRuntime assembles the production native runtime for cfg: worktrees
// under <home>/worktrees, tmux (on cfg's isolated socket) and claude resolved
// via PATH, and Claude Code lifecycle hooks calling back through lolaBin.
// linearKey is the provider forwarding the daemon's currently-resolved Linear
// API key into each spawned session's 0600 .lola/env file (never argv). It is
// re-read per spawn, so a rotated key is picked up next spawn; it returns ""
// when no key is available so spawning is never blocked on it. logf carries
// best-effort styling advisories (status-bar chrome) into the daemon log.
// hookToken mints a sandboxed session's hook-bridge token (hookbridge.go).
func newNativeRuntime(cfg *config.Config, home, lolaBin string, linearKey func() string, logf func(string, ...any), ports *portlease.Registry, hookToken func(string) string, knowledgeBrief func(string, string, []byte) []byte) *runtime.Native {
	return &runtime.Native{
		SessionUsed:  func(id string) (bool, error) { return sessionPreviouslyUsed(home, id) },
		PreviousWork: func(project, issue string) string { return previousIssueWork(home, project, issue) },
		Cfg:          cfg,
		WT:           &worktree.Manager{Root: filepath.Join(home, "worktrees")},
		Tmux:         cfg.TmuxClient("tmux", home),
		LolaBin:      lolaBin,
		ResolveLolaBin: func() string {
			return runtime.ResolveLolaBin(lolaBin, filepath.Join(home, "worktrees"), exec.LookPath, nil)
		},
		Home:           home,
		LinearKey:      linearKey,
		Logf:           logf,
		Checkpoints:    checkpoint.Git{},
		Ports:          ports,
		HookToken:      hookToken,
		KnowledgeBrief: knowledgeBrief,
		// The linux lola for sandboxed hooks comes out of the default image,
		// cached under <home>/cache/sandbox; credentials and the commit
		// identity come from the host (sandboxcreds.go).
		SandboxLola:       &runtime.SandboxLola{Home: home},
		SandboxCredential: runtime.HostSandboxCredential,
		GitIdentity:       runtime.HostGitIdentity,
		TrustWorkspace: func(dir string) error {
			return claudetrust.Trust(claudetrust.ConfigPath(), dir)
		},
		UntrustWorkspace: func(dir string) error {
			return claudetrust.Untrust(claudetrust.ConfigPath(), dir)
		},
	}
}

// purgeAuxRecords removes phantom session records for auxiliary tabs, and reports how
// many it removed. Store records only: the tmux sessions are live terminal tabs.
func (d *Daemon) purgeAuxRecords() int {
	purged := 0
	for _, s := range d.sessions.Snapshot() {
		// Not an ssh shape: no older daemon minted those phantoms, and a real session
		// can have the shape (issue SSH-42 is "lola-infra-ssh-42").
		if s.Source == "native" && runtime.IsAuxSession(s.ID) && !sshtab.Is(s.ID) {
			d.sessions.Delete(s.ID)
			purged++
			continue
		}
		// A daemon older than ssh sessions reads a live <id>-ssh-N tab as an orphaned
		// session of its own. Only a record in exactly that shape goes: orphaned, on
		// the tab of a session still on record. A real session named like a tab has no
		// such parent, and the tmux session is left alone either way.
		if parent, ok := sshtab.Parent(s.ID); ok && s.Source == "native" && s.AgentState == state.AgentOrphaned {
			if _, recorded := d.sessions.Get(parent); recorded {
				d.sessions.Delete(s.ID)
				purged++
			}
		}
	}
	return purged
}

// sessionRecorded is runtime.Native.SessionRecorded.
func (d *Daemon) sessionRecorded(id string) bool {
	_, ok := d.sessions.Get(id)
	return ok
}

// A pane-less scan observes no new activity. Preserve the retention clock
// and the first known exit, including an exit hook before tmux disappeared.
func restoreExitTime(s, previous *session.Session, exists bool, recorded time.Time) {
	s.LastSeen = time.Time{}
	if exists {
		if previous.AgentState != state.AgentDead && previous.AgentState != state.AgentExited {
			return // the pane disappeared since the last observation
		}
		s.LastSeen = previous.LastSeen
		if !previous.AgentStateSince.IsZero() {
			s.AgentStateSince = previous.AgentStateSince
		}
		// Older daemons reinserted bare worktree records long after the
		// agent exited. Only backdate those when no later agent ran.
		if !previous.FirstSeen.After(recorded) || !previous.LastActivityAt.IsZero() || previous.Agent != "" || previous.IssueUUID != "" {
			return
		}
	}
	if recorded.IsZero() {
		return
	}
	// A bare record first rediscovered after the retention window had
	// already elapsed got a new retention clock from the old scan too.
	if !exists || previous.FirstSeen.Sub(recorded) > sessionRetention {
		s.LastSeen = recorded
	}
	s.AgentStateSince = recorded
}

// adoptNativeSessions is the restart-recovery scan (PLAN P2.15): findings from
// runtime.Adopt are upserted into the session store — live pairs as
// "working", worktrees without a pane as "dead", panes without a worktree as
// "orphaned" — except already-ended worktrees without a pane. Anomalies are
// reported to the log. Facts observation cannot
// recover (branch, repo, issue UUID, PR state) are preserved from a previously
// persisted record. Adoption never kills sessions or removes worktrees; acting
// on dead/orphaned candidates is the reconcile pass's decision.
func (d *Daemon) adoptNativeSessions(ctx context.Context) {
	d.mu.Lock()
	nat := d.native
	d.mu.Unlock()
	if nat == nil {
		return
	}
	d.adopting.Store(true)
	defer d.adopting.Store(false)
	found, err := nat.Adopt(ctx)
	if err != nil {
		d.logf("", "adopt: native session scan failed: %v", err)
		return
	}
	// Local sessions have no owned worktree to scan. Their persisted paths win.
	for _, local := range d.sessions.Snapshot() {
		if local.Kind != session.KindLocal {
			continue
		}
		if nat.Alive(ctx, local) {
			if local.IsAgentless() {
				local.SetAgentState(state.AgentShell, "", time.Now())
			} else {
				local.SetAgentState(state.AgentWorking, "", time.Now())
			}
		} else {
			local.SetAgentState(state.AgentDead, "", time.Now())
		}
		found = append(found, local)
	}
	missing := make(map[string]bool)
	for _, scanned := range found {
		s := scanned
		// runtime.Adopt reports axis-bearing records; any other NativeAPI
		// implementation (tests, future runtimes) may still hand back a bare
		// legacy Status — give it axes before the merge below rerolls.
		s.EnsureAxes()
		// A kept worktree is not a new session. Respect the durable end record
		// when no pane survived, including ghosts persisted by older daemons.
		// Live panes and unknown leftovers still recover normally; a genuine
		// new launch clears Ended through recordSessionEvent.
		var recordedExit time.Time
		if s.AgentState == state.AgentDead {
			ended, exit := sshstore.RecoveryHistory(d.home, session.BaseID(s.ID))
			if ended {
				d.sessions.Delete(s.ID)
				d.logf("", "adopt: %s remains ended (kept worktree, no tmux session)", s.ID)
				continue
			}
			recordedExit = exit
		}
		adopted, committed := d.sessions.Adopt(s.ID, s.AgentState, func(cur *session.Session, exists bool) bool {
			if s.AgentState == state.AgentDead {
				restoreExitTime(&s, cur, exists, recordedExit)
			}
			if exists {
				prev := *cur
				s.FirstSeen = prev.FirstSeen // PR attribution uses the launch time across restarts.
				s.Name = prev.Name
				s.AgentTabParent = prev.AgentTabParent
				s.AgentCWD = prev.AgentCWD
				s.Location = prev.Location
				// A tmux scan cannot recover the shared tasks or reported plan.
				s.Tasks = prev.Tasks
				s.Board = prev.Board
				// The persisted record is authoritative for the launch discriminator
				// (Kind/Agentless) — Adopt only re-derives it from the ID shape as a
				// store-loss backstop. Carry it forward. An agent-less session
				// (`lola open`, the manual-shell flow) must additionally stay out of the
				// control loop across a restart: keep its "no Linear issue" identity and
				// coerce a scanned "working" back to "shell".
				if prev.Kind != "" {
					s.Kind = prev.Kind
					s.WithoutLinear = prev.WithoutLinear
				}
				// Local shells carry the preferred Agent too, so their explicit
				// launch discriminator must survive a restart unchanged.
				// For owned worktrees, only agent launches record an Agent.
				// A record carrying one runs an agent whatever its ID shape says
				// (hub chores are named like `lola open` shells), and this also
				// repairs records an earlier adoption wrongly marked agent-less.
				if prev.Kind == session.KindLocal {
					s.Agentless, s.Manual = prev.Agentless, prev.Manual
				} else if prev.Agent != "" {
					s.Agentless, s.Manual = false, false
					if s.AgentState == state.AgentShell {
						s.SetAgentState(state.AgentWorking, "", time.Now())
					}
				} else if prev.Agentless || prev.Manual {
					s.Agentless = true
					s.Manual = prev.Manual
					s.Issue = ""
					if s.AgentState == state.AgentWorking {
						s.SetAgentState(state.AgentShell, "", time.Now())
					}
				}
				if s.Branch == "" {
					s.Branch = prev.Branch
				}
				if s.Worktree == "" {
					s.Worktree = prev.Worktree
				}
				if s.Repo == "" {
					s.Repo = prev.Repo
				}
				if s.Issue == "" {
					s.Issue = prev.Issue
				}
				if s.Title == "" {
					s.Title = prev.Title // adopt scans tmux only; the title lives in the persisted record
				}
				if s.IssueUUID == "" {
					s.IssueUUID = prev.IssueUUID
				}
				if s.PollName == "" {
					s.PollName = prev.PollName // preserve the P4 write-back owner
				}
				if s.Agent == "" {
					s.Agent = prev.Agent // the scan cannot see which coding agent runs inside
				}
				// Nor whether it runs in a container, or — for a stack — which
				// apps (worktrees, branches, PR lanes) it has; teardown needs both.
				// The record, not the config the scan read: a survivor launched on the
				// host stays on the host when its project gains a sandbox, and ssh's
				// production rule reads this field.
				s.Sandbox = prev.Sandbox
				// The persisted app records win (they carry branch, pin, PR facts
				// and every per-PR guard); the scan's disk-rebuilt ones are only
				// the store-loss backstop.
				s.Stack = s.Stack || prev.Stack
				if len(prev.Apps) > 0 {
					s.Apps = prev.Apps
				}
				if s.GitPin == nil {
					s.GitPin = prev.GitPin
				}
				// Carry forward the P4 write-back one-shot guards so a restart never
				// re-comments a transition already narrated to Linear.
				s.WBSpawnDone = s.WBSpawnDone || prev.WBSpawnDone
				s.WBPRDone = s.WBPRDone || prev.WBPRDone
				s.WBMergedDone = s.WBMergedDone || prev.WBMergedDone
				s.WBBlockedDone = s.WBBlockedDone || prev.WBBlockedDone
				// The hub claim lives only in the record: without it a restart
				// stops renewing the lease (the hub then re-offers the item to
				// another device) and never reports the outcome.
				if s.HubItem.ItemID == "" {
					s.HubItem = prev.HubItem
					s.HubBatch = prev.HubBatch
				}
				s.PR = prev.PR
				// Carry the whole DELIVERY axis: it is derived from persisted gh
				// facts the tmux scan knows nothing about. With it, a dead pane
				// whose PR merged rolls back up to "merged" (Rollup rule 1) — the
				// old special-case for exactly that is gone.
				s.Delivery = prev.Delivery
				s.DeliverySince = prev.DeliverySince
				s.PRObservedAt = prev.PRObservedAt
				s.PRFetchFailures = prev.PRFetchFailures
				// Carry forward the hook-driven / one-shot state a tmux scan cannot
				// recover. Without this a restart resets AtPrompt to false — and since
				// only a fresh Stop hook re-opens the send-keys gate (which an
				// already-idle adopted agent never fires), every DEFERRED hand-off
				// (reaction / review / coderabbit) would wedge un-delivered — and
				// re-fires the reaction/review/coderabbit one-shots. Preserve the gate,
				// the reaction guards, the review + coderabbit guards, and any stashed
				// (deferred) hand-off + watermark.
				s.AtPrompt = prev.AtPrompt
				s.LastActivityAt = prev.LastActivityAt
				s.ActivitySource = prev.ActivitySource
				s.CurrentTool = prev.CurrentTool
				// InputReason and LastNotification DESCRIBE a waiting_input agent, so
				// they may only be carried onto one. This assignment bypasses
				// SetAgentState — the mutator that clears them on a transition off
				// waiting_input — and s.Reroll below only recomputes the rollup, so
				// carrying them unconditionally reinstated an answered prompt onto a
				// session that Adopt had just scanned as WORKING. That is precisely the
				// staleness the mutator's clear exists to prevent, leaking back in
				// across every daemon restart and self-healing only on the next real
				// axis transition.
				if s.AgentState == state.AgentWaitingInput {
					s.InputReason = prev.InputReason
					s.LastNotification = prev.LastNotification
					s.InputNotified = prev.InputNotified
				}
				s.ReadyNotified = prev.ReadyNotified
				s.TranscriptPath = prev.TranscriptPath
				s.TranscriptSegments = prev.TranscriptSegments
				s.StopHoldUntil = prev.StopHoldUntil
				s.QueueHeld = prev.QueueHeld
				s.LastReactedStatus = prev.LastReactedStatus
				s.CIRetries = prev.CIRetries
				s.CleanupFailures, s.CleanupRetryAt = prev.CleanupFailures, prev.CleanupRetryAt
				s.Escalated = prev.Escalated
				s.PendingReaction = prev.PendingReaction
				// Interpreter overlay + cost fields ride along; the overlay's own
				// freshness gates (expiry, axis supersession) decide whether any of
				// it is still shown.
				s.InterpretedState = prev.InterpretedState
				s.Summary = prev.Summary
				s.WaitingOn = prev.WaitingOn
				s.InterpretedConfidence = prev.InterpretedConfidence
				s.SummaryAt = prev.SummaryAt
				s.InterpretedForAgentState = prev.InterpretedForAgentState
				s.LastInterpretedAt = prev.LastInterpretedAt
				s.LastInterpretedHash = prev.LastInterpretedHash
				// The plan gate is CONTROL state the scan cannot see: dropping it
				// would unlock edits on an unapproved plan. The Linear agent binding,
				// its mirror watermark and queued notices ride along for the same
				// reason (an unbound session is never mirrored or relayed again).
				s.PlanGate = prev.PlanGate
				s.Plan = prev.Plan
				s.PlanRound = prev.PlanRound
				s.PlanFeedback = prev.PlanFeedback
				s.PlanSubmittedAt = prev.PlanSubmittedAt
				s.AgentSessionID = prev.AgentSessionID
				s.AgentMirror = prev.AgentMirror
				s.PendingNotices = slices.Clone(prev.PendingNotices)
				// Flexible-review fire-once guards (PLAN §3.2): carry the four kind-keyed
				// maps forward, NOT the legacy scalars. prev came through Store.load, which
				// runs migrateReviewState, so its maps are already authoritative (any old
				// on-disk scalars are folded in). Copying them means an adopted survivor is
				// never re-reviewed / re-watched / re-posted for a PR it already settled.
				s.ReviewedPRs = prev.ReviewedPRs
				s.ReviewWatermarks = prev.ReviewWatermarks
				s.PendingHandoffs = prev.PendingHandoffs
				s.PendingFeedback = prev.PendingFeedback
				s.PendingFeedbackItems = prev.PendingFeedbackItems
				s.PendingBroadcast = prev.PendingBroadcast
				s.PendingSSH = prev.PendingSSH
				if s.ContextKey == "" {
					s.ContextKey = prev.ContextKey
				}
				s.PostedGitHubPRs = prev.PostedGitHubPRs
				if len(s.RemovedLabels) == 0 {
					s.RemovedLabels = prev.RemovedLabels
				}
			}
			// The carried AtPrompt gate is UNVERIFIED after a restart: the agent
			// may have resumed while the daemon was down. Every send-keys path
			// re-verifies against the live pane (ensurePromptVerified) or a fresh
			// hook re-verifies first — either way, nothing types on a stale gate.
			s.AtPromptVerified = false
			if s.TmuxName == "" {
				s.TmuxName = s.ID // native sessions ARE tmux sessions
			}
			s.Reroll(time.Now())
			if exists && s.AgentState == state.AgentDead && s.Status == cur.Status && !cur.StatusSince.IsZero() {
				s.StatusSince = cur.StatusSince
			}
			*cur = s
			return true
		})
		if !committed {
			continue
		}
		// Both anomalies live on the AGENT axis; reading them off the rolled-up
		// status hid an orphan behind any PR state its record still carried.
		switch adopted.AgentState {
		case state.AgentDead:
			// A pending merged cleanup and shells with auxiliary terminals
			// need the observer's own checks before they can age out.
			if !adopted.IsAgentless() && adopted.Kind != session.KindLocal && !adopted.GoalManaged() &&
				adopted.CleanupFailures == 0 && adopted.Delivery != state.DeliveryMerged {
				missing[s.ID] = true
			}
			d.logf("", "adopt: %s has a worktree but no tmux session (dead; reconcile may revert its issue)", adopted.ID)
		case state.AgentOrphaned:
			d.logf("", "adopt: %s is a lola tmux session without a worktree (orphaned; kill candidate)", adopted.ID)
		}
	}
	// Run after all live panes and their children have been recovered, and
	// before rebuilding display caches can refresh an expired row's LastSeen.
	d.sessions.PruneOlderThanAmong(sessionRetention, missing)
	// Purge phantom shell-TAB records an OLDER daemon's Adopt created (it
	// reported "<id>-shell-N" panes as orphaned sessions). The current Adopt
	// filters them, but a persisted phantom would otherwise sit in the store
	// forever: its pane is alive, so the observer keeps re-stamping LastSeen
	// and the retention prune never fires. Store-record removal only — the
	// tmux session itself is a live terminal tab and is left alone.
	purged := d.purgeAuxRecords()
	if purged > 0 {
		d.logf("", "adopt: purged %d phantom shell-tab record(s)", purged)
	}
	if len(found) == 0 && purged == 0 {
		return
	}
	d.logf("", "adopt: %d native session(s) recorded", len(found))
	if err := d.sessions.Save(); err != nil {
		d.logf("", "adopt: persist sessions: %v", err)
	}
	// Re-register every sandboxed worktree's trusted git layout (or deny host
	// git on one that lost it) before anything — checkpoint, diff, overlap —
	// runs host git on it again (internal/gitguard).
	d.syncGitPins()
}

// defaultServerSessions is the seam over tmux.DefaultServerSessions so the
// migration warning is testable without a real default tmux server.
var defaultServerSessions = tmux.DefaultServerSessions

// warnPreMigrationSessions logs ONE startup warning naming any "lola-*"
// sessions still running on the user's DEFAULT tmux server (from before the
// "-L lola" isolation change): they are orphaned, invisible to this daemon, and
// `lola kill` cannot reach them. Best-effort — a tmux error (no default server,
// tmux missing) just skips.
func (d *Daemon) warnPreMigrationSessions(ctx context.Context) {
	names, err := defaultServerSessions(ctx, "tmux", tmux.OrphanSessionPrefix)
	if err != nil || len(names) == 0 {
		return
	}
	d.logf("", "migration: %d lola session(s) still running on the DEFAULT tmux server (%s) — these predate the isolated tmux server and are invisible to lola; stop them with: tmux kill-session -t <name>", len(names), strings.Join(names, ", "))
}

// logf prefixes log lines with the poll name when applicable.
func (d *Daemon) logf(poll, format string, args ...any) {
	if poll != "" {
		format = "[" + poll + "] " + format
	}
	d.log.Printf(format, args...)
}

// nativeLogf adapts logf to the runtime.Native.Logf signature (no poll prefix)
// so best-effort spawn advisories — tmux status-bar styling failures — land in
// the daemon log without failing the spawn.
func (d *Daemon) nativeLogf(format string, args ...any) {
	d.logf("", format, args...)
}
