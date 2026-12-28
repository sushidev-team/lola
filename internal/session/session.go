// Package session holds the session model and its JSON snapshot store
// (PLAN P1.5): read-only observability over agent sessions while AO still
// owns spawning. Pure data package — no exec, no ao/tmux imports; state is
// persisted as JSON with the same atomic temp+rename discipline as
// internal/config.
package session

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/board"
	"github.com/sushidev-team/lola/internal/gitguard"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/scm"
	"github.com/sushidev-team/lola/internal/state"
)

// Kind is a session's launch provenance. It governs Linear coupling and
// teardown branch ownership, and is ONE of two independent discriminator axes —
// the other is Agentless (whether a coding agent drives the pane). The two are
// orthogonal: a pr session can run an agent (push-to-PR) OR be a plain shell
// (`lola open`), so agent-ness must never be inferred from Kind.
type Kind string

const (
	// KindLinear is a poll- or ticket-dispatched session bound to a Linear
	// issue: it owns a lola-created branch and is the ONLY kind that writes back
	// to Linear (state transitions, labels, comments).
	KindLinear Kind = "linear"
	// KindPR is a session opened on an EXISTING upstream branch/PR (`lola open`,
	// the PR picker): the branch is upstream/detached, never lola's to delete,
	// and it never touches Linear.
	KindPR Kind = "pr"
	// KindManual is a session on a NEW branch lola created off a base without a
	// Linear issue (the manual-worktree flow): lola owns the branch and deletes
	// it on teardown, but it never touches Linear.
	KindManual Kind = "manual"
	// KindLocal runs in a borrowed directory. Lola never owns or removes it.
	KindLocal Kind = "local"
	// KindGoal is owned by the goal controller. Ordinary PR reactions,
	// write-back, default-branch merging and worktree cleanup must skip it.
	KindGoal Kind = "goal"
)

// PlanGate is a session's plan-approval state; see Session.PlanGate.
type PlanGate string

const (
	PlanNone      PlanGate = ""
	PlanPlanning  PlanGate = "planning"
	PlanSubmitted PlanGate = "submitted"
	PlanApproved  PlanGate = "approved"
)

// Blocks reports whether the gate still forbids the agent from editing files.
func (g PlanGate) Blocks() bool { return g == PlanPlanning || g == PlanSubmitted }

// AgentMirror records what has been streamed into a Linear Agent Session.
type AgentMirror struct {
	// PromptCursor is the createdAt of the newest human prompt already handled.
	PromptCursor string `json:"prompt_cursor,omitempty"`
	// Started marks the acknowledgement activity sent after spawn/bind.
	Started bool `json:"started,omitempty"`
	// PlanHash fingerprints the board's todo list last sent as the Linear plan.
	PlanHash string `json:"plan_hash,omitempty"`
	// Phase / Blocked / Note are the board fields last sent as thoughts.
	Phase   string `json:"phase,omitempty"`
	Blocked string `json:"blocked,omitempty"`
	Note    string `json:"note,omitempty"`
	// PRURL is the PR link last set as the session's external URL.
	PRURL string `json:"pr_url,omitempty"`
	// Delivery is the delivery state last reported (CI / review / merge).
	Delivery string `json:"delivery,omitempty"`
	// NeedsYou is whether the "the agent is waiting on you" elicitation is out.
	NeedsYou bool `json:"needs_you,omitempty"`
	// PlanRound is the plan submission last posted for approval, and
	// PlanPostedAt when it was posted: only a human prompt written AFTER that
	// moment can be the verdict on it.
	PlanRound    int       `json:"plan_round,omitempty"`
	PlanPostedAt time.Time `json:"plan_posted_at,omitzero"`
	// Done marks the final response (merged/closed/gone) as sent.
	Done bool `json:"done,omitempty"`
}

// DevForward is one dev server republished on the local network: the address a
// phone opens, and the loopback address it publishes. Both, because the
// forward's port is kernel-allocated and identifies nothing — 8000 is the app
// and 5175 is the bundler, and only the original says which is which.
type DevForward struct {
	URL  string
	From string
}

// Session is one observed agent session, regardless of who spawned it.
type Session struct {
	// PRCommentGuards records delivered thread revisions, so unresolved or disputed
	// findings do not wake the agent repeatedly. Replaced, never mutated in place.
	PRCommentGuards map[string]string `json:"pr_comment_guards,omitempty"`

	// PrimaryShellClosed records an explicitly closed original shell. The checkout
	// can still own agent tabs, SSH connections and auxiliary terminals.
	PrimaryShellClosed bool   `json:"primary_shell_closed,omitempty"`
	AgentTabParent     string `json:"agent_tab_parent,omitempty"`
	AgentCWD           string `json:"agent_cwd,omitempty"` // private launch directory when the checkout is shared

	Name      string `json:"name,omitempty"`
	Location  string `json:"location,omitempty"` // main | checkout | temporary | ssh | agent-tab; empty for owned worktrees
	ID        string `json:"id"`
	Source    string `json:"source"`          // "ao" | "native"
	Agent     string `json:"agent,omitempty"` // coding-agent kind: claude|codex|opencode; "" = legacy claude
	Project   string `json:"project"`
	GoalID    string `json:"goal_id,omitempty"`
	TaskID    string `json:"task_id,omitempty"`
	AttemptID string `json:"attempt_id,omitempty"`
	// Manual marks a session opened by hand via `lola open` (a branch/PR checked
	// out in a throwaway DETACHED worktree with a plain shell — no coding agent,
	// no Linear issue) rather than dispatched from a Linear match. It is the
	// control-loop opt-out: the observer derives such a session's status from tmux
	// liveness alone ("shell"/"dead") and the reaction / write-back / review /
	// coderabbit engines all skip it, so lola never send-keys into the human's
	// interactive shell. Persisted so the flag survives a daemon restart (adoption
	// re-detects it from the session-ID shape as a backstop).
	//
	// Legacy alias, superseded by Kind + Agentless: kept for reading pre-Kind
	// snapshots and as the observer/teardown fallback signal (see EffectiveKind /
	// IsAgentless). New sessions set Kind + Agentless instead. A legacy Manual
	// session is a detached, non-owning shell — pr semantics, agent-less.
	Manual bool `json:"manual,omitempty"`
	// WithoutLinear keeps a local worker isolated through restarts, agent switches and tabs.
	WithoutLinear bool `json:"withoutLinear,omitempty"`
	// Kind is the launch provenance (linear|pr|manual); "" for pre-Kind snapshots
	// and resolved via EffectiveKind (fail-closed). See the Kind type. Set once,
	// at launch, by the runtime; never post-stamped by a daemon handler.
	Kind Kind `json:"kind,omitempty"`
	// Agentless marks a session with NO coding agent — a plain interactive shell
	// (`lola open`, the manual-shell flow). Its status is pure tmux liveness and
	// it is kept out of the reaction / write-back / review / coderabbit engines,
	// so lola never send-keys into a human's shell. Orthogonal to Kind.
	Agentless bool   `json:"agentless,omitempty"`
	Issue     string `json:"issue"`           // Linear identifier, e.g. ENG-123 ("" for a pr/manual session)
	Title     string `json:"title,omitempty"` // Linear issue title, so a session is identifiable by what it's about
	IssueUUID string `json:"issue_uuid"`
	Branch    string `json:"branch"`
	Repo      string `json:"repo,omitempty"` // "owner/name" the PR lookup runs against
	// Worktree is the absolute worktree directory for this session. Persisted so
	// teardown can find it even after the session's [[project]] is removed from
	// config (when the path can no longer be derived from Root/<project>/<id>).
	Worktree  string    `json:"worktree,omitempty"`
	TmuxName  string    `json:"tmux_name"`
	AOStatus  string    `json:"ao_status"`
	PR        *scm.PR   `json:"pr,omitempty"`
	Status    string    `json:"status"` // derived
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	// LastActivityAt is the last time we had POSITIVE evidence of work on this
	// session: a tool_use / user_prompt hook heartbeat, or an observed pane the
	// activity classifier read as ActivityWorking. It is the anchor for the
	// observer's anti-false-working guard — a session whose stored status is
	// "working" but whose LastActivityAt has gone stale (and whose pane cannot
	// confirm work) is no longer trusted as working. Distinct from LastSeen,
	// which is stamped on EVERY store write (including a mere liveness touch)
	// and therefore is NOT evidence of activity. Persisted so the guard survives
	// a daemon restart.
	LastActivityAt time.Time `json:"last_activity_at,omitempty"`

	// ---- Two-axis state (internal/state). Status above is the DERIVED rollup
	// of these two axes — state.Rollup is its only producer, and the
	// SetAgentState / SetDelivery mutators below are the only write path.
	// Writing Status directly is a bug (the axes and the rollup would drift).

	// AgentState is the agent axis: what the coding agent itself is doing,
	// owned by lifecycle hooks + pane classification + tmux liveness, and
	// NEVER masked by PR facts (that masking is what the old one-string
	// status did, and it made a post-PR agent invisible).
	AgentState      state.AgentState `json:"agent_state,omitempty"`
	AgentStateSince time.Time        `json:"agent_state_since,omitempty"`
	// Delivery is the PR axis, owned solely by observed gh facts.
	Delivery      state.DeliveryState `json:"delivery_state,omitempty"`
	DeliverySince time.Time           `json:"delivery_since,omitempty"`
	// StatusSince is when the rolled-up Status last changed.
	StatusSince time.Time `json:"status_since,omitempty"`
	// PRObservedAt is the last SUCCESSFUL gh PR fetch for this session;
	// PRFetchFailures counts consecutive failures since. Together they make
	// stale PR facts visible instead of silently pinning an hours-old state.
	PRObservedAt    time.Time `json:"pr_observed_at,omitempty"`
	PRFetchFailures int       `json:"pr_fetch_failures,omitempty"`
	// ActivitySource says which signal last stamped LastActivityAt.
	ActivitySource state.ActivitySource `json:"activity_source,omitempty"`
	// InputReason says WHY the agent is waiting_input (permission prompt,
	// visible question, or a bare idle notification).
	InputReason state.InputReason `json:"input_reason,omitempty"`
	// CurrentTool is the tool name from the last PostToolUse hook of the
	// in-flight turn ("" once the turn stops). Display only.
	CurrentTool string `json:"current_tool,omitempty"`
	// LastNotification is the (truncated) message of the last Notification
	// hook — rendered agent output: display only, never executed, never fed
	// back to any agent.
	LastNotification string `json:"last_notification,omitempty"`
	// InputNotified deduplicates one waiting episode; cleared when the agent resumes.
	InputNotified state.InputReason `json:"input_notified,omitempty"`
	// ReadyNotified identifies the repo/PR/head last announced as ready.
	// Like the PR, this field belongs to a lane in stack sessions.
	ReadyNotified string `json:"ready_notified,omitempty"`

	// Nudged records that the agent's own "waiting for your input"
	// notification fired while the session sat idle. It is a DISPLAY-ONLY
	// breadcrumb: the axis stays AgentIdle (see internal/daemon/server.go),
	// because that nudge means "the turn ended and nobody looked", not "the
	// agent asked a question".
	//
	// It exists because that one signal minted 90% of the old needs_input
	// population — 412 of 458 transitions in the measured history, on a 60s
	// period, which is also where about half of all status churn came from
	// (see the numbers at the top of internal/state/display.go). Keeping the
	// breadcrumb without moving the axis is what lets a UI say "idle, and it
	// has been asking for you" while the control loop correctly reads idle.
	// Cleared by SetAgentState the moment the axis leaves AgentIdle.
	// DevForwards are the local-network addresses this session's dev servers are
	// currently published at (internal/daemon/devforwardwire.go). DERIVED, like
	// DevActive and DevURLs: written by the sync pass from live listeners, and
	// meaningless across a restart because the listeners do not survive one.
	DevForwards []DevForward `json:"-"`

	Nudged bool `json:"nudged,omitempty"`

	// TranscriptPath is the agent's own transcript file as reported by its
	// hooks (Claude Code hands the JSONL path on every event).
	TranscriptPath string `json:"transcript_path,omitempty"`

	// TranscriptSegments are the base names of the transcript files this session's
	// agent has written, oldest first and capped at 32. A resume or /clear starts a
	// new file, and the conversation view reads across them. Only a base name is kept:
	// internal/agentfeed never opens a path a hook handed over.
	TranscriptSegments []string `json:"transcript_segments,omitempty"`
	// StopHoldUntil holds every automated send after a human's Stop, so a CI reaction
	// or a queued message cannot type the moment the pane rests.
	StopHoldUntil time.Time `json:"stop_hold_until,omitzero"`
	// QueueHeld keeps the human's queued text back after a Stop, until the human
	// speaks again.
	QueueHeld bool `json:"queue_held,omitempty"`

	// AgentsTried records the coding-agent kinds this session has already run
	// BEFORE the current one (oldest first) — the fallback loop guard: the
	// chain never hands the session back to a kind that already ran (and, for
	// a quota switch, already exhausted its quota). Stamped by the daemon's
	// switch path (internal/daemon/fallback.go).
	AgentsTried []string `json:"agents_tried,omitempty"`

	// FallbackNotified is the agent kind the "usage limit reached"
	// notification last fired for, so the observer notifies ONCE per quota
	// episode rather than on every 30s cycle. Cleared when the session leaves
	// the quota-limited state and on a successful switch.
	FallbackNotified string `json:"fallback_notified,omitempty"`
	// AtPromptVerified qualifies AtPrompt: false when the gate was carried
	// across a daemon restart (adoption) and no live signal has confirmed it
	// since. The send-keys paths re-verify an unverified gate against the
	// pane before typing, so a restart can never cause a send into a
	// mid-turn agent.
	AtPromptVerified bool `json:"at_prompt_verified,omitempty"`

	// DevTabs is how many of the project's dev_commands this session currently
	// holds RUNNING (its "<id>-dev-N" tmux tabs whose pane is still alive), and
	// DevActive is the toggle the UIs render — true iff at least one is. Both
	// are DERIVED from tmux facts by the observer, never persisted intent: a
	// closed tab, a crashed `npm run dev` or a daemon restart therefore all read
	// straight off the multiplexer rather than off a stale flag. Only one
	// session per project may hold them (see internal/daemon/dev.go).
	DevActive bool `json:"dev_active,omitempty"`
	DevTabs   int  `json:"dev_tabs,omitempty"`

	// PortSetupAsk is the agent's one-line reason (`lola report ports "why"`) for
	// asking the human to set up dynamic dev ports for its project. A REQUEST, never
	// an action: the human reviews and applies the change in the project form.
	// Shown only while the project still has no port_range, so applying it clears
	// it without any state of its own.
	PortSetupAsk string `json:"port_setup_ask,omitempty"`

	// DevStartAsk is a sandboxed agent's one-line reason (`lola dev start` /
	// `lola report devstart "why"`) for wanting its dev server running. A REQUEST,
	// never an action: dev tabs run on the host, in a tree the agent can write, so
	// only a human's click starts them. Shown only while the dev server is not
	// running, so starting it clears it without any state of its own.
	DevStartAsk string `json:"dev_start_ask,omitempty"`

	// DevURLs are the local testing addresses this session's dev tabs printed
	// into their panes ("http://127.0.0.1:8001"), best first — scraped by
	// internal/devurl, because lola cannot know what port `composer dev` picked
	// (it moves the moment 8000 is taken) and reading it out of a scrolling log
	// is the manual step this removes. DERIVED like the two fields above, and
	// dropped the moment the tabs stop: an address for a server that is gone is
	// worse than none.
	DevURLs []string `json:"dev_urls,omitempty"`
	// DevAppURLs keeps each stack member’s ranked addresses from its own dev panes.
	DevAppURLs map[string][]string `json:"dev_app_urls,omitempty"`

	// DevClash is why a dev tab died, in the ONE case lola can both explain and
	// offer to fix: another process already holds the port the command wanted.
	// Derived (see internal/daemon/dev.go), nil whenever the tabs are healthy.
	DevClash *DevClash `json:"dev_clash,omitempty"`

	// Overlaps are the OTHER live sessions of the same project whose changes
	// touch the same files as this one (internal/daemon/overlap.go), so two
	// agents editing one file are flagged before either PR conflicts. DERIVED
	// every observe cycle from local git and never persisted: after a restart
	// the first cycle recomputes it. Display-only — nothing in the control loop
	// reads it.
	Overlaps []Overlap `json:"-"`

	// MergeQueue is the [merge_queue] posture (internal/daemon/mergequeue.go).
	// MergeQueueGuard is the PERSISTED one-shot: which action the queue already
	// took for which head commit, so a 30s cycle never re-sends the sync prompt
	// or re-issues a merge for the same commit (a new push re-arms it).
	// MergeQueuePos / MergeQueueStep are DERIVED for display each cycle.
	MergeQueueGuard *MergeQueueGuard `json:"merge_queue_guard,omitempty"`
	MergeQueuePos   int              `json:"-"`
	MergeQueueStep  string           `json:"-"`

	// ---- [statusagent] interpreter overlay (DISPLAY ONLY). These fields are
	// untrusted LLM output derived from attacker-influenceable pane text:
	// they overlay the DISPLAYED agent axis in sessionsData and nothing else.
	// react / dispatch / writeback / answer / reconcile must never read them.
	InterpretedState         string    `json:"interpreted_state,omitempty"`
	Summary                  string    `json:"summary,omitempty"`
	WaitingOn                string    `json:"waiting_on,omitempty"`
	InterpretedConfidence    float64   `json:"interpreted_confidence,omitempty"`
	SummaryAt                time.Time `json:"summary_at,omitempty"`
	InterpretedForAgentState string    `json:"interpreted_for_agent_state,omitempty"`
	// LastInterpretedAt / LastInterpretedHash are the interpreter's cost
	// controls: the per-session debounce anchor (stamped on every ATTEMPT,
	// including skips and errors) and the input-bundle hash that lets an
	// unchanged session skip the LLM call entirely.
	LastInterpretedAt   time.Time `json:"last_interpreted_at,omitempty"`
	LastInterpretedHash string    `json:"last_interpreted_hash,omitempty"`

	// Board is the agent's OWN progress report (`lola report …`): plan, phase,
	// progress, blocker, note, self-run checks. DISPLAY ONLY, like the overlay
	// above — it is the agent's claim about itself, steerable by whatever it
	// read, so sessionsData is its one reader. Nothing in the control loop
	// (axes, slots, reactions, write-back, send-keys gates) may consult it.
	Board board.Board `json:"board,omitzero"`

	// AgentSessionID binds this session to a Linear Agent Session (the native
	// agent integration, internal/daemon/linearagent.go): set when the session
	// was dispatched by a delegation/@mention, or when one arrived for an issue
	// already running here. "" = no Linear agent session; nothing is mirrored.
	AgentSessionID string `json:"agent_session_id,omitempty"`
	// AgentMirror is what has already been streamed into that Agent Session, so
	// a 15s loop emits an activity per CHANGE rather than per cycle, across
	// daemon restarts. Bookkeeping only — never read by the control loop.
	AgentMirror AgentMirror `json:"agent_mirror,omitzero"`

	// PlanGate is the plan-approval gate ([[project]].require_plan): "" (no
	// gate), planning (the agent must submit a plan), submitted (a plan waits
	// for a human), approved (coding allowed). It is CONTROL state, set only by
	// the runtime at spawn and by the plan handlers (internal/daemon/plangate.go)
	// — never by anything the agent's own report claims.
	PlanGate PlanGate `json:"plan_gate,omitempty"`
	// Plan is the last submitted plan text (UNTRUSTED agent output, shown to a
	// human, never fed back as control). PlanRound counts submissions;
	// PlanFeedback is the human's last rejection comment.
	Plan            string    `json:"plan,omitempty"`
	PlanRound       int       `json:"plan_round,omitempty"`
	PlanFeedback    string    `json:"plan_feedback,omitempty"`
	PlanSubmittedAt time.Time `json:"plan_submitted_at,omitzero"`
	// PendingNotices are messages waiting to be TYPED into the agent once it
	// rests at its prompt: lola's own plan-gate verdicts and humans' replies
	// relayed from the Linear agent session. Delivered oldest first, one per
	// flush, through the hand-off gate + pane proof (flushAgentNotices).
	PendingNotices []string `json:"pending_notices,omitempty"`
	// Tasks are durable shared requirements, independent of the agent report.
	Tasks []protocol.SessionTask `json:"tasks,omitempty"`

	// RemovedLabels are the match-label UUIDs the post-spawn label flip
	// actually stripped from this issue (the trigger labels it carried at
	// flip time — a strict subset of match_labels under match_mode=any). An
	// orphan revert restores EXACTLY these, never the whole match_labels set,
	// so it never re-adds a label the issue never had.
	RemovedLabels []string `json:"removed_labels,omitempty"`

	// PollName is the poll that spawned this session; it selects that poll's
	// P4 Linear write-back configuration (state transitions + comments) as the
	// session progresses through its lifecycle. Empty for sessions adopted
	// without a prior record — write-back is then resolved by project or
	// skipped (see Daemon.pollForSession).
	PollName string `json:"poll_name,omitempty"`

	// Write-back one-shot guards (PLAN P4): each lifecycle write-back fires at
	// most once per session and the guard PERSISTS across restarts, so a
	// state-change/comment is never repeated on the 30s observer cadence. A
	// guard is set optimistically once its transition posts (or would post) a
	// comment, so a retry never double-comments. All-empty write-back config
	// leaves them untouched. See internal/daemon/writeback.go.
	WBSpawnDone   bool `json:"wb_spawn_done,omitempty"`
	WBPRDone      bool `json:"wb_pr_done,omitempty"`
	WBMergedDone  bool `json:"wb_merged_done,omitempty"`
	WBBlockedDone bool `json:"wb_blocked_done,omitempty"`

	// HubItem is set only on a session spawned for a lola-hub chore
	// (internal/daemon/hubwire.go). It names the hub's item id, never anything
	// the hub can use to reach this machine, and carries the one-shot outcome
	// guard. The zero value means "not hub work".
	HubItem HubWork `json:"hub_item,omitzero"`
	// HubBatch are the further items of a BATCHED hub session: dependency
	// advisories of the same repository, fixed together in one pull request.
	// Each keeps its own lease and outcome. HubItem is the first item; the
	// batch is empty for a single-item session.
	HubBatch []HubWork `json:"hub_batch,omitempty"`

	// Reaction-state fields (PLAN P3): the persisted memory the reaction
	// engine keeps per session so a reaction fires once per state transition
	// (not on every 30s observer cycle) and gives up after a bounded number of
	// automatic retries. All persist in sessions.json.

	// CIRetries counts how many times the ci_failed reaction has already
	// re-prompted this agent for the CURRENT failing streak. It increments
	// each time a recovery prompt is sent and resets to 0 once checks pass
	// again; when it reaches the project's escalate_after it flips Escalated.
	CIRetries int `json:"ci_retries,omitempty"`

	// LastReactedStatus is the derived Status the engine last actually ACTED
	// on. The engine reacts only when the current Status differs from this,
	// then stamps it — so a persistent ci_failed / changes_requested state
	// re-prompts the agent once per transition into that state, never every
	// observer tick. Cleared/overwritten as the session moves between states.
	LastReactedStatus string `json:"last_reacted_status,omitempty"`

	// Escalated is set once the ci_failed retries are exhausted
	// (CIRetries ≥ escalate_after): the engine stops auto-retrying and hands
	// off to the notifier/human. Stays true until checks pass and reset it, so
	// an escalated session is never re-prompted in a loop.
	Escalated bool `json:"escalated,omitempty"`

	// CleanupFailures counts CONSECUTIVE failed merged-cleanup attempts (the
	// react path's runtime.Kill after a PR merges; see
	// internal/daemon/reactions.go, which keeps the store entry so the next
	// cycle retries). The retry is otherwise unbounded and silent: a worktree
	// that can never be removed — a dirty checkout, a wedged tmux, a missing
	// binary — is re-attempted every 30s forever, logging the same line and
	// telling nobody. The counter is what lets the retry back off and become
	// visible instead. Reset on a successful cleanup.
	CleanupFailures int       `json:"cleanup_failures,omitempty"`
	CleanupRetryAt  time.Time `json:"cleanup_retry_at,omitzero"`

	// AtPrompt is the send-keys SAFETY GATE: true only when the agent is idle
	// at its input prompt (set by the Claude Code Stop hook), cleared the
	// moment we send it a message or it resumes work (tool_use / notification).
	// The engine must never type into a pane while the agent is mid-turn, so a
	// reaction is dispatched only when AtPrompt is true; otherwise it parks in
	// PendingReaction for the next cycle.
	AtPrompt bool `json:"at_prompt,omitempty"`

	// PendingReaction holds a reaction (the target Status that triggered it,
	// e.g. "ci_failed") that was computed while the agent was mid-turn
	// (AtPrompt false) and therefore deferred. The engine retries delivering
	// it on the next observer cycle once AtPrompt becomes true, then clears it.
	PendingReaction string `json:"pending_reaction,omitempty"`

	// ReviewedPR is the PR number the P9 CodeRabbit "QA buddy" review pass last
	// ran for (0 = never reviewed). It is the per-PR one-shot guard: the pass
	// runs once when a session first opens a PR, and the daemon skips it while
	// ReviewedPR already equals the current PR number. A session that opens a
	// NEW PR (or a reopened PR that comes back under a different number) gets a
	// different PR number, so the guard no longer matches and the review
	// re-triggers exactly once for that PR. Persists across restarts so a review
	// is never repeated on the 30s observer cadence.
	ReviewedPR int `json:"reviewed_pr,omitempty"`

	// LastCodeRabbitAt is the watermark for the [coderabbit] PR-comment WATCH: the
	// timestamp of the newest CodeRabbit (or configured bot) comment/review the
	// observer has already routed for this session. The poll fires only on items
	// STRICTLY newer than this, so a comment is surfaced once and the watch
	// survives any daemon downtime (the next cycle reconciles current PR state
	// rather than replaying a missed webhook). Zero means "never polled" — the
	// first poll then surfaces the newest existing CodeRabbit comment once.
	// Persists across restarts so a comment is never re-fired on the 30s cadence.
	LastCodeRabbitAt time.Time `json:"last_coderabbit_at,omitempty"`

	// PendingCodeRabbit holds the short, single-line CodeRabbit hand-off POINTER
	// (see config.CodeRabbitAgentPointerFmt — our own text referencing the PR, not
	// the raw comment) that was ready to hand to the worker agent but could not be
	// sent because the agent was mid-turn (AtPrompt false) at route time. A later
	// observer cycle delivers it once the agent returns to its prompt, then clears
	// it. It is the [coderabbit] equivalent of PendingReviewFindings — kept a
	// SEPARATE field so a watch hand-off and a [review] hand-off never clobber each
	// other. Persists across restarts.
	PendingCodeRabbit string `json:"pending_coderabbit,omitempty"`

	// PendingReviewFindings holds the (raw, untrusted) CodeRabbit review findings
	// that were ready to hand to the worker agent but could not be sent because
	// the agent was mid-turn (AtPrompt false) at route time. A later observer
	// cycle delivers it once the agent returns to its prompt (the P3 send-keys
	// idle-gate), sanitizing it immediately before the send, then clears it. It
	// is the P9 equivalent of PendingReaction — a one-shot-per-PR deferral — so a
	// review hand-off is deferred rather than dropped when the agent is busy, and
	// never sent unsanitized or into a mid-turn pane. Persists across restarts.
	//
	// Legacy scalar, superseded by the kind-keyed PendingHandoffs map. Kept
	// PARSEABLE only so migrateReviewState can fold it forward; no live code path
	// reads it after migration.
	PendingReviewFindings string `json:"pending_review_findings,omitempty"`

	// Flexible-review fire-once guards (PLAN §3.2): the four legacy review
	// scalars above (ReviewedPR, LastCodeRabbitAt, PendingCodeRabbit,
	// PendingReviewFindings) generalize to these kind-keyed maps so any subset of
	// provider kinds (coderabbit-cli | coderabbit-watch | claude-session | …) can
	// run per session, each with its own independent one-shot guard. migrateReviewState
	// folds the scalars in on the first load, after which the maps are AUTHORITATIVE
	// and no code reads the scalars again. All persist in sessions.json.

	// ReviewedPRs maps a pass-shape provider kind -> the PR number that provider
	// last reviewed (0/absent = never). Per-PR one-shot guard: the pass runs once
	// per PR per kind and a NEW PR number re-triggers it exactly once.
	ReviewedPRs map[string]int `json:"reviewed_prs,omitempty"`

	// ReviewWatermarks maps a watch-shape provider kind -> the timestamp of the
	// newest bot comment/review already routed for this session. The poll fires
	// only on items STRICTLY newer, so a comment is surfaced once and the watch
	// survives daemon downtime.
	ReviewWatermarks map[string]time.Time `json:"review_watermarks,omitempty"`

	// PendingHandoffs maps a provider kind -> the deferred worker hand-off text
	// (full findings for a pass shape, single-line pointer for a watch) that was
	// ready but could not be sent because the agent was mid-turn (AtPrompt false).
	// A later cycle delivers it through the send-keys idle-gate, sanitizing it
	// immediately before the send, then clears the entry. Keyed by kind so two
	// providers' hand-offs never clobber each other.
	PendingHandoffs map[string]string `json:"pending_handoffs,omitempty"`

	// PendingFeedback is a HUMAN's diff-viewer feedback (cmd=feedback), already
	// rendered into the message the agent will read, that could not be typed yet
	// because the pane was not verifiably resting at its prompt. A second batch
	// sent before delivery is APPENDED, never replaces the first. Delivered (and
	// cleared) through the same sanitize + idle gate + pane proof as
	// PendingHandoffs; kept apart from that map because it has no review
	// provider behind it and must survive one being reconfigured.
	PendingFeedback string `json:"pending_feedback,omitempty"`
	// PendingFeedbackItems identifies the Conversation rows for the preview
	// comments in PendingFeedback. Older queues contain only the rendered text.
	PendingFeedbackItems []string `json:"pending_feedback_items,omitempty"`

	// AutomationDeferredReason explains why lola left the input untouched.
	// Cleared on the next successful prompt proof; also deduplicates notices.
	AutomationDeferredReason string `json:"automation_deferred_reason,omitempty"`

	// PendingBroadcast is a HUMAN's project-wide message (cmd=broadcast) that
	// could not be typed yet because the pane was not verifiably resting at its
	// prompt. Later broadcasts are APPENDED. Delivered (and cleared) through the
	// same sanitize + idle gate + pane proof as PendingFeedback, and kept apart
	// from it because the agent is told something different about where each
	// came from.
	PendingBroadcast string `json:"pending_broadcast,omitempty"`

	// PendingSSH is what a human said about an ssh session (internal/sshstore
	// holds the source of truth, item by item) and lola's own one-line nudges, not
	// delivered yet. It is rewritten from the store whenever a piece is added,
	// recalled, or delivered through a command's reply. Same sanitize + idle gate +
	// pane proof as PendingFeedback.
	PendingSSH string `json:"pending_ssh,omitempty"`

	// ContextKey names the session's SHARED CONTEXT FOLDER,
	// ~/.lola/context/<project>/<key>/, linked into the worktree as
	// .lola/context (runtime.ContextKey). Recorded rather than re-derived because
	// a fork inherits its parent's key: a re-spawn of the same issue derives the
	// same key on its own, a fork could not. Empty on records written before the
	// folder existed; runtime.ContextKey then falls back to the derivation.
	ContextKey string `json:"context_key,omitempty"`

	// Sandbox records how the agent was isolated at spawn: "" (on the host) or
	// "docker" (in a container named after the session — internal/runtime's
	// sandbox.go). Recorded rather than re-read from config because teardown
	// must remove the container even after the project stopped being sandboxed.
	Sandbox string `json:"sandbox,omitempty"`

	// Share is the session's team sharing state (docs/team-sessions.md); the
	// zero value means not shared. Written only by the daemon's share commands
	// and read by the member gate on every frame, so un-sharing is immediate.
	Share Share `json:"share,omitzero"`

	// Stack marks a session of a STACK project (config kind = "stack"): its
	// Worktree is a plain FOLDER, not a checkout, and its repositories are
	// Apps — one worktree and one PR lane each. See stack.go.
	Stack bool `json:"stack,omitempty"`
	// Apps are a stack session's repositories, in the stack's member order.
	Apps []App `json:"apps,omitempty"`
	// Lane names the app a LANE VIEW is about ("" on a real record). It is
	// never persisted: Store.Get/Update hand a view out for a lane ID
	// (LaneID) and fold its writes back into the record.
	Lane string `json:"-"`

	// GitPin is a SANDBOXED worktree's trusted git layout, captured before the
	// agent first ran (internal/gitguard): host-side git on the worktree uses
	// it instead of the `.git` pointer the agent can rewrite. nil for a host
	// session.
	GitPin *gitguard.Pin `json:"git_pin,omitempty"`

	// PostedGitHubPRs maps a provider kind -> the PR number the github transport
	// has SETTLED (a successful post OR a permanent gh failure). Per-PR settle
	// guard so the github sink no-ops for a kind/PR it has already settled and a
	// transient failure retries next cycle.
	PostedGitHubPRs map[string]int `json:"posted_github_prs,omitempty"`

	// InlineReviewPRs maps a provider kind -> the PR number for which that kind's
	// findings were posted as ANCHORED, resolvable review threads (not as one flat
	// comment). It is the fact the worker hand-off needs and cannot re-derive: the
	// agent is told to work the threads and resolve them only when they actually
	// exist, and the hand-off is usually delivered minutes later — often after a
	// daemon restart — so the fact has to persist. A github post that fell back to
	// a plain comment leaves no entry, which is what keeps the instruction honest.
	InlineReviewPRs map[string]int `json:"inline_review_prs,omitempty"`

	// Model is the worker model override the agent was launched with ("" = the
	// agent's own default). Persisted because a revive must relaunch the SAME
	// model: a best-of attempt on opus that comes back on the default would no
	// longer be the attempt it is compared as.
	Model       string `json:"model,omitempty"`
	ModelEffort string `json:"modelEffort,omitempty"`

	// BestOf is the best-of-N GROUP this session is one attempt of ("" = an
	// ordinary session). Attempt is its 1-based place in the group, Attempts the
	// group's size at spawn. BestOfWinner is set on the one attempt a human
	// kept (cmd=bestOfPick); until then every attempt is IN THE RACE, which
	// holds back its PR-open Linear write-back so N draft PRs do not each move
	// the issue and comment on it. See internal/daemon/bestof.go.
	BestOf       string `json:"best_of,omitempty"`
	Attempt      int    `json:"attempt,omitempty"`
	Attempts     int    `json:"attempts,omitempty"`
	BestOfWinner bool   `json:"best_of_winner,omitempty"`

	// ReviewTallies maps a review provider kind -> the severity tally of its
	// last ANSWERED pass, for the PR it reviewed. DISPLAY-ONLY: the best-of
	// compare view reads it, nothing in the control loop does.
	ReviewTallies map[string]ReviewTally `json:"review_tallies,omitempty"`

	// ReviewGates maps a review provider kind -> the state of its commit-status
	// gate (`github_status`) for the current PR. Unlike ReviewTallies it IS
	// read by the control loop: it decides when a new head is re-reviewed and
	// whether the merge queue may land the PR.
	ReviewGates map[string]ReviewGate `json:"review_gates,omitempty"`
}

// ReviewGate is one kind's review gate on one PR. Head is the commit the latest
// round reviewed (a retry of the same head is not a new round); State and
// Posted are the last commit status lola posted and the commit it went on.
type ReviewGate struct {
	PR     int       `json:"pr"`
	Head   string    `json:"head,omitempty"`
	Rounds int       `json:"rounds,omitempty"`
	State  string    `json:"state,omitempty"` // pending | success | failure | error
	Posted string    `json:"posted,omitempty"`
	At     time.Time `json:"at"`
}

// ReviewTally is one review pass's findings counted by severity
// (reviewmd.Count). A clean pass is a tally of zeros for its PR.
type ReviewTally struct {
	PR      int       `json:"pr"`
	Blocker int       `json:"blocker,omitempty"`
	Major   int       `json:"major,omitempty"`
	Minor   int       `json:"minor,omitempty"`
	Other   int       `json:"other,omitempty"`
	At      time.Time `json:"at"`
}

// InBestOfRace reports whether s is a best-of attempt nobody has picked yet.
func (s Session) InBestOfRace() bool { return s.BestOf != "" && !s.BestOfWinner }

// DevClash is a dev tab that died because its port was already taken, together
// with the process holding it.
//
// It is the one dev-tab failure lola can both name and offer to undo, and it is
// deliberately the only one modelled: everything else a command can die of is
// its own output to read, while this one is invisible (the pane usually clears
// itself) and its cause is a process somewhere else on the machine.
//
// Every field is DERIVED and re-derived: the port comes from the pane via
// internal/portclash, the process from lsof via internal/portproc, and the whole
// record is dropped the moment the tabs change (internal/daemon/dev.go). PID is
// therefore evidence, never a licence — the kill path re-checks that this pid
// still holds this port before signalling anything, because pids are reused.
// Overlap is one other session touching the same files (Session.Overlaps).
// Files is sorted and capped by the daemon; More counts what the cap left out.
type Overlap struct {
	Session string
	Issue   string
	Files   []string
	More    int
}

// MergeQueueGuard records the merge queue's last action on this session's PR.
// Action is "sync" (asked the agent to merge the default branch in), "merge"
// (the merge was issued) or "failed" (GitHub refused the merge); HeadSHA is the
// PR head it was taken for.
type MergeQueueGuard struct {
	Action  string    `json:"action"`
	HeadSHA string    `json:"head_sha"`
	At      time.Time `json:"at"`
	Note    string    `json:"note,omitempty"`
}

type DevClash struct {
	// Tab is the tmux session of the dev tab that died ("<id>-dev-2"), and
	// Command the [[project]].dev_commands entry it was running (config text,
	// not pane output).
	Tab     string `json:"tab"`
	Command string `json:"command,omitempty"`
	// Port is the only thing taken from the pane: an integer in 1..65535, so no
	// untrusted text is carried out of the terminal (see internal/portclash).
	Port int `json:"port"`
	// The holder, as lsof reports it: pid, short command name and working
	// directory ("" when it could not be resolved).
	PID  int    `json:"pid"`
	Proc string `json:"proc,omitempty"`
	Dir  string `json:"dir,omitempty"`
	// Ours is true when the holder is listening from inside lola's worktrees for
	// this project — a stray server of an earlier session, which the activation
	// sweep would normally have reclaimed. False means it belongs to the user
	// (their own checkout, another app entirely), which is exactly the case lola
	// refuses to act on by itself and asks about instead.
	Ours bool `json:"ours,omitempty"`
	// At is when the clash was detected.
	At time.Time `json:"at,omitempty"`
}

// migrateReviewState folds the four legacy review scalars into the kind-keyed
// maps (PLAN §3.2). It is IDEMPOTENT: it only folds when the maps are nil, so a
// record already carrying maps (a post-migration snapshot) is left untouched and
// a second call is a no-op. After the fold the maps are authoritative and no code
// path reads the scalars again. Run on Store load AND in Adopt so both an
// upgraded on-disk snapshot and a live-adopted survivor migrate the same way,
// carrying the guard keys over with no re-review. The synthesized-provider kinds
// (coderabbit-cli / coderabbit-watch) match the legacy tables so the keys line up.
func (s *Session) migrateReviewState() {
	if s.ReviewedPRs != nil || s.ReviewWatermarks != nil ||
		s.PendingHandoffs != nil || s.PostedGitHubPRs != nil {
		return // already migrated (maps are authoritative)
	}
	if s.ReviewedPR != 0 {
		s.ReviewedPRs = map[string]int{"coderabbit-cli": s.ReviewedPR}
	}
	if !s.LastCodeRabbitAt.IsZero() {
		s.ReviewWatermarks = map[string]time.Time{"coderabbit-watch": s.LastCodeRabbitAt}
	}
	if s.PendingReviewFindings != "" || s.PendingCodeRabbit != "" {
		s.PendingHandoffs = map[string]string{}
		if s.PendingReviewFindings != "" {
			s.PendingHandoffs["coderabbit-cli"] = s.PendingReviewFindings
		}
		if s.PendingCodeRabbit != "" {
			s.PendingHandoffs["coderabbit-watch"] = s.PendingCodeRabbit
		}
	}
}

// SetAgentState moves the agent axis and recomputes the rollup. Entering
// working/starting stamps LastActivityAt (+ ActivitySource): every path that
// asserts work thereby restarts the anti-false-working clock, which is what
// structurally fixes the old revive/answer bug (they set "working" without
// activity evidence and were downgraded 45s later). Leaving waiting_input
// clears InputReason; a stopped turn clears CurrentTool; leaving idle clears
// the Nudged breadcrumb. Returns whether the axis changed.
func (s *Session) SetAgentState(a state.AgentState, src state.ActivitySource, now time.Time) bool {
	changed := s.AgentState != a
	if changed {
		s.AgentState = a
		s.AgentStateSince = now
		if a != state.AgentWaitingInput {
			s.InputReason = ""
			s.InputNotified = ""
			// LastNotification DESCRIBES the waiting_input condition ("Claude is
			// waiting for your input", a permission prompt, …). It used to outlive
			// it: only InputReason was cleared here, so once the human answered and
			// the agent went back to work the UI kept showing the answered prompt —
			// and statusagentwire fed that same stale line to the interpreter as
			// current context, biasing its judgement toward "waiting". The message
			// is history the moment the axis moves off waiting_input.
			s.LastNotification = ""
		}
		if a != state.AgentWorking && a != state.AgentStarting {
			s.CurrentTool = ""
		}
		if a != state.AgentIdle {
			// Nudged describes an IDLE session the agent has been nagging
			// about ("waiting for your input" with nobody looking). The
			// moment the axis moves — the human answered, the agent resumed,
			// the pane died — the breadcrumb is history, exactly as
			// LastNotification is above. Leaving it set would make a working
			// session keep claiming it is being waited on.
			s.Nudged = false
		}
	}
	if a == state.AgentWorking || a == state.AgentStarting {
		s.TouchActivity(src, now)
	}
	s.recomputeStatus(now)
	return changed
}

// SetDelivery moves the PR axis and recomputes the rollup. Returns whether
// the axis changed.
func (s *Session) SetDelivery(d state.DeliveryState, now time.Time) bool {
	changed := s.Delivery != d
	if changed {
		s.Delivery = d
		s.DeliverySince = now
	}
	s.recomputeStatus(now)
	return changed
}

// TouchActivity records POSITIVE evidence of work (a hook heartbeat, a
// working pane cue, fresh tmux output) without moving the agent axis.
func (s *Session) TouchActivity(src state.ActivitySource, now time.Time) {
	s.LastActivityAt = now
	s.ActivitySource = src
}

// Reroll re-derives the rollup after axis fields were assigned DIRECTLY (the
// adoption merge copies a prior record's delivery axis wholesale, Since
// stamps included). Every other writer must go through SetAgentState /
// SetDelivery, which reroll implicitly.
func (s *Session) Reroll(now time.Time) { s.recomputeStatus(now) }

// EnsureAxes backfills the two-axis state on a record that predates it (axes
// absent, legacy Status string only). Idempotent — an axis-bearing record is
// untouched. Store.Update/Apply run it on every record they hand out, so a
// mutator can rely on the axes being present no matter how the record was
// inserted.
func (s *Session) EnsureAxes() { s.migrateAxes() }

// recomputeStatus re-derives the rollup from the two axes and stamps
// StatusSince on change. It is the ONLY place Status is written once a record
// carries axes.
func (s *Session) recomputeStatus(now time.Time) {
	next := state.Rollup(s.AgentState, s.Delivery)
	if s.Status != next {
		s.Status = next
		s.StatusSince = now
	}
}

// migrateAxes backfills the two axes for a pre-axis snapshot record (axes
// absent). The delivery axis is re-derived from the persisted PR facts —
// exact — falling back to the status string itself when the record carries a
// delivery-owned status but no PR facts. The agent axis is exact for
// agent-owned statuses and seeded Idle otherwise (the first hook or pane
// classification corrects it; the rollup reproduces the stored status either
// way — asserted by TestFromLegacyRoundTrips). Since fields seed from
// LastSeen. AtPromptVerified seeds true: the record was written by a live
// pre-upgrade daemon, the same trust the old code extended; only adoption
// after a restart marks a gate unverified.
func (s *Session) migrateAxes() {
	if s.AgentState != "" {
		return // already axis-bearing
	}
	d := state.DeriveDelivery(s.PR, state.DeliveryNone)
	if d == state.DeliveryNone {
		if dd, ok := state.DeliveryFromStatus(s.Status); ok {
			d = dd
		}
	}
	a, d := state.FromLegacy(s.Status, d)
	s.AgentState = a
	s.Delivery = d
	s.AgentStateSince = s.LastSeen
	s.DeliverySince = s.LastSeen
	s.StatusSince = s.LastSeen
	s.AtPromptVerified = true
	// Deliberately NOT recomputing Status here: a legacy record whose stored
	// status disagrees with the rollup (possible only for "no_pr", the P1-era
	// word for a dead pane with no PR — see FromLegacy) keeps what it
	// displayed; the first live cycle re-derives everything.
}

// EffectiveKind resolves the session's Kind, failing CLOSED so an unstamped,
// keyless record can never be mistaken for a Linear writer. Precedence:
//   - an explicit Kind wins;
//   - a legacy Manual session is a detached, non-owning shell ⇒ pr;
//   - no Linear issue UUID ⇒ pr (fail closed — never a Linear writer);
//   - otherwise linear.
func (s Session) EffectiveKind() Kind {
	if s.Kind != "" {
		return s.Kind
	}
	if s.Manual {
		return KindPR
	}
	if s.IssueUUID == "" {
		return KindPR
	}
	return KindLinear
}

// LinearBound reports whether Linear write-back may act on this session: it must
// be a linear-kind session AND carry an issue UUID. The whole write-back path
// gates on this so a pr/manual session sharing a project with a poll (whose
// pollForSession would otherwise resolve) can never fire an API call against an
// empty issue UUID.
func (s Session) LinearBound() bool {
	return !s.GoalManaged() && s.EffectiveKind() == KindLinear && s.IssueUUID != ""
}

// GoalManaged fails closed even if a recovery record lost one discriminator.
func (s Session) GoalManaged() bool {
	return s.Kind == KindGoal || s.GoalID != "" || IsGoalSessionID(s.ID)
}

// IsGoalSessionID recognizes the reserved digest shape, not just the prefix:
// an ordinary project named "goal" still owns normal lola-goal-TEAM-123 IDs.
func IsGoalSessionID(id string) bool {
	tail, ok := strings.CutPrefix(id, "lola-goal-")
	if !ok || len(tail) != 32 {
		return false
	}
	for _, c := range tail {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// IsAgentless reports whether the session has NO coding agent (a plain shell).
// It reads the Agentless field but also treats a legacy Manual record (Kind
// unset) as agent-less, so the gate is correct even for an in-memory record
// that predates the Agentless field and has not been reloaded through load's
// backfill.
func (s Session) IsAgentless() bool {
	return s.Agentless || (s.Kind == "" && s.Manual)
}

// HasAgent is the inverse of IsAgentless: a coding agent drives the pane, so the
// reaction / write-back / review / coderabbit engines apply.
func (s Session) HasAgent() bool { return !s.IsAgentless() }

// OwnsBranch reports whether teardown may delete this session's Branch. Only
// lola-created branches are owned: a linear dispatch's branch and a manual
// new-branch worktree's branch. A pr session's branch is upstream/detached and
// must survive teardown, so its branch is never deleted.
//
// Unlike LinearBound this must NOT depend on the issue UUID: a linear session
// adopted after a store loss recovers its identifier from the ID shape but not
// its UUID, yet it still owns the lola-created branch. So the only non-owning
// cases are explicit pr and local kinds; for a legacy record (Kind unset) fall back to the
// pre-Kind rule — a non-Manual session owns its branch — which is exactly the
// prior teardown behavior.
func (s Session) OwnsBranch() bool {
	if s.GoalManaged() {
		return false
	}
	if s.Kind != "" {
		return s.Kind != KindPR && s.Kind != KindLocal
	}
	return !s.Manual
}

// Store is a mutex-guarded in-memory session map keyed by ID, persisted as
// JSON at <dir>/sessions.json. Loading is best-effort: a missing or corrupt
// file yields an empty store, never a fatal error — the poller repopulates
// on the next observation pass.
type Store struct {
	mu               sync.Mutex
	path             string
	sessions         map[string]Session
	retiredWorktrees map[string]bool

	// onTransition, when set, is invoked by Update AFTER it commits a mutation
	// that CHANGED Status: from is the prior Status, s is the stored (new)
	// session copy. It runs UNDER the store lock — the callback MUST NOT call
	// back into the store (same rule as Update's fn) or it deadlocks. The daemon
	// registers it to feed its activity-event ring; nil in tests / bare Stores,
	// where Update behaves exactly as before.
	onTransition func(from string, s Session)

	// onChange, when set, is invoked UNDER the store lock after every COMMITTED
	// change (see OnChange). Same no-reentry rule as onTransition.
	onChange func(Change)
}

// Change is one committed change. Prev is nil on insert, Next nil on delete.
// Both are copies owned by the callback for its duration only.
type Change struct {
	ID         string // the BASE id; a lane write reports its session
	Prev, Next *Session
}

// OnChange registers fn, invoked under the store lock after a change was
// COMMITTED: Upsert (always); Update / Apply only when fn returned true and
// the record was stored (Update's (sess, true) return also covers a no-op and
// must not be used as the signal); Delete when it removed a record; each id
// PruneOlderThan drops. Lane writes go through updateLane and are covered.
// fn must not call back into the store, must not block and must not retain
// Prev/Next. Pass nil to clear it.
func (s *Store) OnChange(fn func(Change)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChange = fn
}

// emitLocked reports one commit to onChange. The caller holds s.mu. prev and
// next are nil for an insert and a delete respectively; each is handed over as
// a private copy with its own PR so the callback cannot reach store state.
func (s *Store) emitLocked(id string, prev, next *Session) {
	if s.onChange == nil {
		return
	}
	c := Change{ID: id}
	if prev != nil {
		p := *prev
		if p.PR != nil {
			pr := *p.PR
			p.PR = &pr
		}
		c.Prev = &p
	}
	if next != nil {
		n := *next
		if n.PR != nil {
			pr := *n.PR
			n.PR = &pr
		}
		c.Next = &n
	}
	s.onChange(c)
}

// OnTransition registers a status-transition callback (see the field doc). Pass
// nil to clear it. Setting it takes the store lock, so never call this from
// inside an Update closure.
func (s *Store) OnTransition(fn func(from string, s Session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onTransition = fn
}

// NewStore returns a Store backed by <dir>/sessions.json and loads any
// existing snapshot. Corrupt or missing files are tolerated silently.
func NewStore(dir string) *Store {
	s := &Store{
		path:             filepath.Join(dir, "sessions.json"),
		sessions:         make(map[string]Session),
		retiredWorktrees: make(map[string]bool),
	}
	s.load()
	return s
}

// The optional ID-less entry keeps retention decisions atomic with removing
// the corresponding session rows. Older readers skip entries without an ID.
type snapshotEntry struct {
	*Session
	RetiredWorktrees []string `json:"retired_worktrees,omitempty"`
}

// load replaces the in-memory map with the on-disk snapshot. Any read or
// parse failure leaves the store empty.
func (s *Store) load() {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var sessions []snapshotEntry
	if err := json.Unmarshal(data, &sessions); err != nil {
		return
	}
	for _, entry := range sessions {
		if entry.Session == nil || entry.ID == "" {
			for _, id := range entry.RetiredWorktrees {
				s.retiredWorktrees[id] = true
			}
			continue
		}
		sess := *entry.Session
		// Backfill the discriminator for pre-Kind snapshots (fail-closed), so the
		// in-memory record is authoritative and downstream code reads the fields
		// directly. A legacy Manual record is a detached, agent-less shell.
		if sess.Kind == "" {
			if sess.Manual {
				sess.Agentless = true
			}
			sess.Kind = sess.EffectiveKind()
		}
		// Fold the legacy review scalars into the kind-keyed maps (PLAN §3.2) so
		// the in-memory record is authoritative and downstream review code reads
		// only the maps. Idempotent: a post-migration snapshot already carries maps.
		sess.migrateReviewState()
		// Backfill the two-axis state for pre-axis snapshots. Idempotent: an
		// axis-bearing record is left untouched.
		sess.migrateAxes()
		s.sessions[sess.ID] = sess
	}
}

// Snapshot returns all sessions sorted by Project, then Issue, then ID —
// a stable order for the TUI. PR snapshots are copied, so mutating the
// result never aliases store state.
func (s *Store) Snapshot() []Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *Store) snapshotLocked() []Session {
	out := make([]Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if sess.PR != nil {
			pr := *sess.PR
			sess.PR = &pr
		}
		out = append(out, sess)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		if out[i].Issue != out[j].Issue {
			return out[i].Issue < out[j].Issue
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns a copy of the session with the given ID (PR copied, so the
// result never aliases store state), or ok=false when unknown. The observer
// uses it to carry persisted Branch/Repo/PR facts into cycles that could not
// re-derive them (e.g. right after a daemon restart, when the tick-fed branch
// map is still empty).
func (s *Store) Get(id string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if base, app := SplitLaneID(id); app != "" {
		sess, ok := s.sessions[base]
		if !ok {
			return Session{}, false
		}
		return sess.LaneView(app) // a lane ID is a view of its session (stack.go)
	}
	sess, ok := s.sessions[id]
	if !ok {
		return Session{}, false
	}
	if sess.PR != nil {
		pr := *sess.PR
		sess.PR = &pr
	}
	return sess, true
}

// Upsert inserts or updates a session by ID. FirstSeen of an existing entry
// is preserved (stamped now for new entries without one); LastSeen is always
// stamped now.
func (s *Store) Upsert(sess Session) {
	if base, app := SplitLaneID(sess.ID); app != "" {
		// A lane view written back whole: fold it into its session.
		sess.Lane = app
		s.Update(base, func(cur *Session) bool {
			if cur.AppIndex(app) < 0 {
				return false
			}
			cur.putLane(sess, time.Now())
			return true
		})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if old, ok := s.sessions[sess.ID]; ok {
		sess.FirstSeen = old.FirstSeen
	}
	if sess.FirstSeen.IsZero() {
		sess.FirstSeen = now
	}
	sess.LastSeen = now
	if sess.PR != nil {
		pr := *sess.PR
		sess.PR = &pr // never share a pointer with the caller
	}
	sess.EnsureAxes() // a legacy axis-less record gets axes on the way in
	old, existed := s.sessions[sess.ID]
	delete(s.retiredWorktrees, sess.ID)
	s.sessions[sess.ID] = sess
	if existed {
		s.emitLocked(sess.ID, &old, &sess)
	} else {
		s.emitLocked(sess.ID, nil, &sess)
	}
}

// Update applies fn to the stored session with the given id as ONE atomic
// read-modify-write under the store lock, returning the resulting session (a
// copy) and whether the id was known. fn receives a copy of the current
// record (PR copied, never aliasing store state) and returns whether to keep
// the mutation: true stores it back (LastSeen stamped now, like Upsert),
// false discards it and leaves the record — including LastSeen — untouched.
// fn must not change the ID and must not call back into the store.
//
// Callers whose new state DERIVES from the current record (the observer's
// status merge, hook-event transitions) must use Update instead of
// Get→mutate→Upsert: the unlocked variant races concurrent writers and a
// stale snapshot would silently erase their transitions.
func (s *Store) Update(id string, fn func(sess *Session) bool) (Session, bool) {
	if base, app := SplitLaneID(id); app != "" {
		return s.updateLane(base, app, fn)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return Session{}, false
	}
	oldStatus := sess.Status // captured before fn mutates the copy
	prev := sess             // the committed record, for onChange
	if sess.PR != nil {
		pr := *sess.PR
		sess.PR = &pr
	}
	sess.EnsureAxes() // a legacy axis-less record gets axes before fn sees it
	if !fn(&sess) {
		return sess, true
	}
	sess.ID = id // the key is immutable
	sess.LastSeen = time.Now()
	if sess.FirstSeen.IsZero() {
		sess.FirstSeen = sess.LastSeen
	}
	stored := sess
	if stored.PR != nil {
		pr := *stored.PR
		stored.PR = &pr // never share a pointer with the caller
	}
	s.sessions[id] = stored
	// Fire the transition callback only when Status actually changed. It runs
	// under the store lock (see OnTransition) — the daemon's handler only
	// touches its own event ring, never the store.
	if s.onTransition != nil && stored.Status != oldStatus {
		s.onTransition(oldStatus, stored)
	}
	s.emitLocked(id, &prev, &stored)
	return sess, true
}

// updateLane is Update for a lane ID (stack.go): fn mutates the lane VIEW,
// which is then folded back into the session — the app's PR lane and the
// session's shared fields — in the same critical section, and the returned
// session is the new view.
func (s *Store) updateLane(base, app string, fn func(sess *Session) bool) (Session, bool) {
	var view Session
	found := false
	_, ok := s.Update(base, func(cur *Session) bool {
		v, ok := cur.LaneView(app)
		if !ok {
			return false
		}
		found = true
		if !fn(&v) {
			view = v
			return false
		}
		cur.putLane(v, time.Now())
		view, _ = cur.LaneView(app)
		return true
	})
	return view, ok && found
}

// Apply is Update that also handles the not-yet-present case atomically: fn
// receives a copy of the current record (zero Session when absent) plus
// whether it existed, and returns whether to commit. It exists for the
// insert-or-update paths (adoption after a restart, revive) that previously
// did Get→mutate→Upsert — an unlocked read-modify-write that raced the hook
// handler and could erase a transition landing mid-merge. Semantics match
// Update for existing records (LastSeen stamped, transition callback fired on
// a Status change) and Upsert for inserts (FirstSeen/LastSeen stamped, NO
// transition callback — a birth is recorded explicitly by its spawn/adopt
// site, exactly as Upsert behaved).
func (s *Store) Apply(id string, fn func(sess *Session, exists bool) bool) (Session, bool) {
	return s.apply(id, "", fn)
}

// Adopt merges a restart scan. A missing pane cannot resurrect a pruned
// worktree. A live pane can, even if the same ID was previously retired.
func (s *Store) Adopt(id string, scanned state.AgentState, fn func(*Session, bool) bool) (Session, bool) {
	return s.apply(id, scanned, fn)
}

func (s *Store) apply(id string, scanned state.AgentState, fn func(*Session, bool) bool) (Session, bool) {
	if id == "" {
		return Session{}, false
	}
	if base, app := SplitLaneID(id); app != "" {
		// A lane exists only inside its session: never inserted on its own.
		return s.updateLane(base, app, func(sess *Session) bool { return fn(sess, true) })
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, existed := s.sessions[id]
	if !existed && scanned == state.AgentDead && s.retiredWorktrees[id] {
		return Session{}, false
	}
	oldStatus := sess.Status
	prev := sess // the committed record, for onChange (unused on insert)
	if sess.PR != nil {
		pr := *sess.PR
		sess.PR = &pr
	}
	if existed {
		sess.EnsureAxes() // a legacy axis-less record gets axes before fn sees it
	}
	if !fn(&sess, existed) {
		return sess, false
	}
	sess.ID = id // the key is immutable
	if scanned != state.AgentDead || sess.LastSeen.IsZero() {
		sess.LastSeen = time.Now()
	}
	if sess.FirstSeen.IsZero() {
		sess.FirstSeen = sess.LastSeen
	}
	stored := sess
	if stored.PR != nil {
		pr := *stored.PR
		stored.PR = &pr
	}
	delete(s.retiredWorktrees, id)
	s.sessions[id] = stored
	if existed && s.onTransition != nil && stored.Status != oldStatus {
		s.onTransition(oldStatus, stored)
	}
	if existed {
		s.emitLocked(id, &prev, &stored)
	} else {
		s.emitLocked(id, nil, &stored)
	}
	return sess, true
}

// Delete removes the session with the given id under the store lock and
// reports whether it existed. Used by an explicit kill once the session's
// worktree has been removed; callers Save afterwards to persist the drop.
func (s *Store) Delete(id string) bool {
	if _, app := SplitLaneID(id); app != "" {
		return false // a lane goes with its session
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.sessions[id]
	if !ok {
		return false
	}
	delete(s.sessions, id)
	s.emitLocked(id, &old, nil)
	return true
}

// PruneOlderThan drops sessions whose LastSeen is older than d and returns
// how many were removed. Dead sessions age out of the snapshot this way.
func (s *Store) PruneOlderThan(d time.Duration) int {
	return s.PruneOlderThanAmong(d, nil)
}

// PruneOlderThanAmong restricts a retention pass to the supplied IDs. A
// startup scan can only expire records whose missing pane it actually saw.
// Children outside that set still protect their owner's checkout.
func (s *Store) PruneOlderThanAmong(d time.Duration, candidates map[string]bool) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := time.Now().Add(-d)
	owners := make(map[string]bool)
	for _, sess := range s.sessions {
		if sess.AgentTabParent != "" && !sess.LastSeen.Before(cutoff) {
			owners[sess.AgentTabParent] = true
		}
	}
	n := 0
	for id, sess := range s.sessions {
		if (candidates == nil || candidates[id]) && !owners[id] && sess.LastSeen.Before(cutoff) {
			if sess.Source == "native" && sess.AgentState == state.AgentDead && sess.Kind != KindLocal && !sess.GoalManaged() && sess.AgentTabParent == "" {
				s.retiredWorktrees[id] = true
			}
			delete(s.sessions, id)
			s.emitLocked(id, &sess, nil)
			n++
		}
	}
	return n
}

// Save writes the snapshot atomically: parents are created 0700, the JSON is
// written to a temp file in the destination directory (so the rename cannot
// cross filesystems), then renamed into place with final mode 0600.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows := s.snapshotLocked()
	entries := make([]snapshotEntry, 0, len(rows)+1)
	for i := range rows {
		entries = append(entries, snapshotEntry{Session: &rows[i]})
	}
	if len(s.retiredWorktrees) > 0 {
		entries = append(entries, snapshotEntry{RetiredWorktrees: slices.Sorted(maps.Keys(s.retiredWorktrees))})
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".sessions-*.json")
	if err != nil {
		return err
	}
	defer func() {
		if tmp != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	name := tmp.Name()
	tmp = nil // written and closed; disarm the cleanup deferral
	return os.Rename(name, s.path)
}

// DisplayTitle preserves a custom name independently of task and branch identity.
func (s Session) DisplayTitle() string {
	if s.Name != "" {
		return s.Name
	}
	return s.Title
}

// HubWork is a session's claim on a lola-hub work item. Every field is lola's
// own record: the item id and kind come from an item that passed
// hubproto.Validate before it was claimed.
type HubWork struct {
	// ItemID is the hub's item id ("" = not hub work).
	ItemID string `json:"item_id,omitempty"`
	// Kind is the hubproto kind (dep_advisory | red_bump_pr).
	Kind string `json:"kind,omitempty"`
	// ClaimedAt is when the claim succeeded.
	ClaimedAt time.Time `json:"claimed_at,omitzero"`
	// LeaseExpires is the hub's last word on the lease (claim or renewal).
	LeaseExpires time.Time `json:"lease_expires,omitzero"`
	// LeaseLost is set when a heartbeat reported the lease gone. The session
	// keeps running; lola only stops renewing and reporting for it.
	LeaseLost bool `json:"lease_lost,omitempty"`
	// StartHead is the PR head first observed (red_bump_pr): the agent's work
	// counts only once the head moved past it.
	StartHead string `json:"start_head,omitempty"`
	// Reported is the one-shot outcome guard: "complete" or "fail:<reason>"
	// once the outcome was queued for the hub. Stamped BEFORE the request, so a
	// crash never reports twice.
	Reported string `json:"reported,omitempty"`
	// Label is lola's own short name for the item, built at claim time from
	// validated fields ("GHSA-xxxx · lodash", "PR #12 · lodash").
	Label string `json:"label,omitempty"`
	// NoFix is set when the agent reported (`lola report nofix`) that the
	// advisory has no published fix: the item goes back to the hub, which
	// holds it for hubproto.NoFixRecheck. A claim that can only return work
	// needs no proof.
	NoFix bool `json:"no_fix,omitempty"`
	// Released is set when a person gave the lease back (cmd=hubRelease)
	// while the session lived on: the session keeps running, lola stops
	// renewing and reporting for it, exactly as for a lost lease.
	Released bool `json:"released,omitempty"`
	// LeaseTaken is set with LeaseLost when re-claiming the lost lease was
	// refused because another device holds the item now.
	LeaseTaken bool `json:"lease_taken,omitempty"`
	// Progress is the PR delivery last queued as progress for the hub
	// (dep_advisory): a new one is sent when the delivery changes, and again
	// periodically while in review (the hub reopens an in-review item that
	// goes silent for hubproto.InReviewIdleReopen).
	Progress string `json:"progress,omitempty"`
	// ProgressAt is when the last progress was queued (zero = before this
	// field existed): the in-review refresh is timed from it.
	ProgressAt time.Time `json:"progress_at,omitzero"`
	// InReview is set once the hub acknowledged the progress: the item is in
	// review, owned by this device without a lease, so it is no longer
	// renewed and its complete / fail goes out as the owner's.
	InReview bool `json:"in_review,omitempty"`
	// Group ties the items of one grouped session together: a failure of
	// them is reported with this id so the hub escalates them as one issue.
	// Random lowercase hex, never derived from a session id or path.
	Group string `json:"group,omitempty"`
}

// HubWorks returns every hub item the session works, HubItem first, as
// pointers into s so a caller can update them in place. Empty when the session
// is not hub work.
func (s *Session) HubWorks() []*HubWork {
	if s.HubItem.ItemID == "" {
		return nil
	}
	out := []*HubWork{&s.HubItem}
	for i := range s.HubBatch {
		out = append(out, &s.HubBatch[i])
	}
	return out
}

// HubWork returns the session's work on item id, or nil.
func (s *Session) HubWork(id string) *HubWork {
	for _, w := range s.HubWorks() {
		if w.ItemID == id {
			return w
		}
	}
	return nil
}

// HubOpen reports whether any of the session's hub items still wants renewal
// and an outcome.
func (s Session) HubOpen() bool {
	for _, w := range s.HubWorks() {
		if w.Open() {
			return true
		}
	}
	return false
}

// Open reports whether the claim still wants renewal and an outcome.
func (h HubWork) Open() bool {
	return h.ItemID != "" && !h.LeaseLost && !h.Released && h.Reported == ""
}

// Share is a session's team sharing state. A shared session's agent pane may
// be attached by the team members named in With (empty = every member the
// owner pinned), at Level.
type Share struct {
	// ID is the random share id the hub lists. It is unrelated to the session
	// id, which embeds Linear identifiers.
	ID string `json:"id,omitempty"`
	// RV is the rendezvous the daemon dials for when a member connects.
	RV string `json:"rv,omitempty"`
	// Title is the owner's own words; the hub and teammates see it.
	Title string `json:"title,omitempty"`
	// Level is "view" or "type". "type" lets the member send keystrokes.
	Level string `json:"level,omitempty"`
	// With are the members (hub device ids) this share is for; empty = all
	// pinned members.
	With []string `json:"with,omitempty"`
}

// On reports whether the session is shared.
func (s Share) On() bool { return s.ID != "" }
