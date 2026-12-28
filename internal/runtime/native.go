// Package runtime is Lola's native session launcher and lifecycle (PLAN
// P2.12/P2.15): it spawns Claude Code in a fresh tmux session inside a
// per-issue git worktree, adopts surviving sessions after a daemon restart,
// and kills sessions on request. It composes the P2 foundation packages —
// worktree (create/prepare/remove), tmux (session control), hook (per-session
// Claude Code settings) — and never talks to git, tmux, or claude except
// through those exec seams.
//
// Destructive-op discipline: worktrees are only ever removed via
// worktree.Manager.Remove with force=false, so a dirty worktree (uncommitted
// changes) always refuses with worktree.ErrDirty and is left in place for
// inspection; the project's main checkout is guarded inside the manager.
// Adopt is pure observation: it reports zombie candidates but never kills or
// removes anything itself — the daemon decides.
package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"os/exec"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/devtab"
	"github.com/sushidev-team/lola/internal/gitguard"
	"github.com/sushidev-team/lola/internal/hook"
	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/lolaenv"
	"github.com/sushidev-team/lola/internal/portlease"
	"github.com/sushidev-team/lola/internal/reviewpack"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/sshtab"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/taskboard"
	"github.com/sushidev-team/lola/internal/tmux"
	"github.com/sushidev-team/lola/internal/worktree"
)

// withAgentState stamps the agent axis (and thereby the rolled-up Status) on
// a freshly constructed session record. Every constructor goes through it so
// a runtime-born record is always axis-bearing:
//
//	state.AgentStarting — spawned agent, no first heartbeat yet (rolls up
//	  "working" so the dispatch budget counts the slot immediately)
//	state.AgentWorking  — adopted live agent pane
//	state.AgentShell    — agent-less shell (`lola open`)
//	state.AgentDead     — worktree without a tmux session (cleanup candidate)
//	state.AgentOrphaned — lola-* tmux session without a worktree; Adopt only
//	  reports it, never auto-kills
func withAgentState(s session.Session, a state.AgentState) session.Session {
	s.SetAgentState(a, "", time.Now())
	return s
}

// sessionPrefix namespaces everything the native runtime owns: tmux session
// names and worktree directory basenames. Adopt scans by this prefix.
const sessionPrefix = "lola-"

// manualInfix tags a manually-opened (`lola open`) session's ID right after the
// project segment: "lola-<project>-open-<slug>". It keeps hand-opened shell
// sessions distinguishable from issue-driven ones (whose segment is a lowercased
// Linear identifier, which can never start with "open-" followed by a Linear
// key), so both SessionID-shape parsing (issueFromSessionID) and restart
// adoption can recognize a manual session from its ID alone.
const manualInfix = "open-"

// shellTabRe matches the auxiliary shell-TAB tmux sessions the TUI's and the
// desktop app's embedded terminals open beside an agent pane
// ("<sessionID>-shell-N" — see internal/tui/agentembed.go nextShellName and
// desktop/termsvc.go shellMarker). They belong to a parent session; Adopt
// must never report them as sessions of their own.
var shellTabRe = regexp.MustCompile(`-shell-\d+$`)

// reviewPaneRe matches the tmux session a VISIBLE review pass runs in
// ("<sessionID>-review", see internal/daemon/reviewvisible.go). Like a shell
// tab it belongs to a parent session — it is a window onto that session's
// review, never a session of its own — and it deliberately OUTLIVES the pass so
// its output stays readable, which is exactly when adoption would otherwise
// report it as an orphan.
var reviewPaneRe = regexp.MustCompile(`-review$`)

// IsShellTabSession reports whether a tmux session name is an embedded
// shell TAB of a parent session rather than a session of its own. The daemon
// uses it to purge phantom records an older daemon's Adopt created.
func IsShellTabSession(name string) bool { return shellTabRe.MatchString(name) }

// IsAuxSession reports whether a tmux session name is an AUXILIARY session of
// some parent lola session — an embedded shell tab, a review pane, a dev tab
// (internal/devtab) or an ssh terminal (internal/sshtab) — rather than a session of its own. Adoption drops these
// from its scan (a review pane only when its parent is live beside it, see
// Adopt) and the daemon purges any record an older daemon persisted for one.
func IsAuxSession(name string) bool {
	return shellTabRe.MatchString(name) || reviewPaneRe.MatchString(name) || devtab.Is(name) || sshtab.Is(name)
}

// isSSHTab decides whether a live tmux name is an ssh terminal rather than a session
// that merely looks like one: issue SSH-42 becomes "lola-infra-ssh-42", and dropping
// that would orphan a running agent. A name with its own record is a session. Anything
// else is a tab only if the session it names is live beside it or on record.
func (n *Native) isSSHTab(name string, live map[string]bool) bool {
	parent, ok := sshtab.Parent(name)
	if !ok {
		return false
	}
	if n.SessionRecorded != nil && n.SessionRecorded(name) {
		return false
	}
	return live[parent] || (n.SessionRecorded != nil && n.SessionRecorded(parent))
}

// reviewPaneParent returns the session a review pane belongs to.
// A stack session runs one review pane PER APP, named after the app's lane
// ("<sessionID>~<app>-review"), so the parent is the part before the lane.
func reviewPaneParent(name string) (string, bool) {
	if !reviewPaneRe.MatchString(name) {
		return "", false
	}
	return session.BaseID(strings.TrimSuffix(name, "-review")), true
}

// lolaDir is the runtime scratch directory inside each worktree, holding
// prompt.md, env, and the per-agent callback artifact(s) (Claude's
// settings.json). It is excluded via the worktree's
// git info/exclude, never via the repository's .gitignore.
const lolaDir = ".lola"

// openCodeDir is the directory OpenCode auto-loads plugins from
// (.opencode/plugins/); the lola hook plugin lands there for opencode
// sessions. Like lolaDir it is kept out of git via the worktree's
// info/exclude, so a rollback that removes a clean worktree takes it too.
const openCodeDir = ".opencode"

// Native spawns and manages Lola's own runner sessions (runtime = "native"):
// one git worktree + one tmux session running Claude Code per Linear issue.
type Native struct {
	// SessionUsed recognizes pre-reservation session history, even after cleanup.
	SessionUsed func(id string) (bool, error)
	// PreviousWork supplies prior outcomes for a fresh issue launch (not a resume).
	PreviousWork func(project, issue string) string
	// SessionRecorded reports whether the session store holds a record of this id.
	// Adoption asks it about names shaped like an ssh tab. Nil means no record.
	SessionRecorded func(id string) bool
	// KnowledgeBrief supplies a bounded, recorded knowledge snapshot at launch.
	// Nil preserves launches without a knowledge store.
	KnowledgeBrief func(project, sessionID string, prompt []byte) []byte
	Cfg            *config.Config
	WT             *worktree.Manager
	Tmux           *tmux.Client
	// LolaBin is the absolute path to the lola binary; the generated Claude
	// Code settings wire lifecycle hooks to `<LolaBin> hook <event>`.
	LolaBin string
	// ResolveLolaBin, when set, re-resolves the binary at every launch (see
	// ResolveLolaBin in lolabin.go): LolaBin is what the daemon started from,
	// and that file may be gone by the time a session spawns. Nil = LolaBin.
	ResolveLolaBin func() string
	// Home is the lola runtime directory (config.Home()), recorded for
	// diagnostics/state paths; session state itself lives in the caller's
	// session.Store.
	Home string
	// ClaudeBin overrides the claude binary launched inside tmux; empty means
	// "claude" resolved via the pane's PATH. It applies ONLY when the resolved
	// agent kind is Claude — codex/opencode sessions always use their own
	// PATH-resolved binary (agent.Kind.Binary()).
	ClaudeBin string
	// LinearKey is an optional provider for the current Linear API key,
	// forwarded into the session via the 0600 <dir>/.lola/env file (never on
	// argv). It is called once per Spawn so a rotated key is picked up on the
	// next spawn; it may be nil or return "" when no key is available, in which
	// case the session simply has no LINEAR_API_KEY and the agent falls back to
	// whatever Linear tooling it can otherwise authenticate. It MUST never be a
	// key captured once as a plain string on this struct.
	LinearKey func() string
	// Only set on a per-launch copy for a worker handling local work.
	omitLinear []string
	// Logf, when non-nil, records best-effort advisories that must not fail an
	// operation — currently the tmux status-bar styling applied after a session
	// launches. A styling failure only logs; the spawn always succeeds. nil
	// silences these advisories (tests, or callers that don't care).
	Logf func(format string, args ...any)
	// Checkpoints is the turn-checkpoint store (internal/checkpoint): ForkAgent
	// lays a checkpoint into the fork's worktree through it, and a session's
	// refs are pruned through it when its ID gets a fresh worktree and on
	// teardown. nil disables both (ForkAgent then refuses) — tests that never
	// fork leave it unset so no git runs outside the WT seam.
	Checkpoints Checkpointer
	// Ports is the per-session port-lease registry (internal/portlease): a
	// project with a port_range gets its block leased at launch (sessionProject)
	// and released when its worktree is removed. nil disables leasing — the
	// sessions then simply carry no LOLA_PORT.
	Ports *portlease.Registry
	// HookToken mints the sandbox hook-bridge token for a session ID
	// (hook.TokenFor under the daemon's secret). It is written into a
	// SANDBOXED session's 0600 env file only; nil = no token, and the bridge
	// then rejects that session's hooks.
	HookToken func(session string) string
	// RemoveContainer removes a sandboxed session's container (`docker rm -f`)
	// on teardown. nil = exec the configured docker CLI. A test seam.
	RemoveContainer func(ctx context.Context, name string) error
	// Docker runs the docker CLI for the derived project images
	// (sandboximage.go): stdin is the Dockerfile of a build. nil = exec it. A
	// test seam.
	Docker func(ctx context.Context, docker, stdin string, args ...string) ([]byte, error)
	// SandboxLola provides the linux lola a sandboxed agent's hooks run when
	// [sandbox].lola_bin is empty (sandboxlola.go). nil = only lola_bin.
	SandboxLola *SandboxLola
	// SandboxCredential is the fallback for a credential named in the
	// effective pass_env that the daemon's environment lacks (the keychain for
	// claude's token, `gh auth token` for GitHub). The value lands only in the
	// 0600 env file. nil = no fallback; tests leave it unset.
	SandboxCredential func(name string) (string, bool)
	// GitIdentity answers the host's commit identity for a checkout (its
	// user.name / user.email), handed to a sandboxed agent, whose container
	// sees neither ~/.gitconfig nor the host's identity. nil = none.
	GitIdentity func(dir string) (name, email string)
	// TrustWorkspace pre-accepts Claude Code's workspace-trust dialog for a
	// worktree before a claude agent launches in it, and UntrustWorkspace drops
	// that entry when the worktree is removed (internal/claudetrust; see
	// trustAgentDir). nil disables each — tests leave them unset so no run
	// ever touches the real ~/.claude.json.
	TrustWorkspace   func(dir string) error
	UntrustWorkspace func(dir string) error
}

type withoutLinearKey struct{}

// WithoutLinear marks a local work launch. A shared daemon may also run
// Linear jobs, so this must never mutate its runtime or project defaults.
func WithoutLinear(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutLinearKey{}, true)
}

func (n *Native) withoutLinear() *Native {
	local := *n
	local.LinearKey = nil
	local.omitLinear = n.Cfg.LinearCredentialNames()
	return &local
}

// Scrub inherited values as well as avoiding new assignments. The tmux
// server can predate the current daemon and still carry a Linear credential.
func (n *Native) unsetLinear() string {
	var b strings.Builder
	for _, name := range n.omitLinear {
		if envNameRe.MatchString(name) {
			fmt.Fprintf(&b, "unset %s\n", name)
		}
	}
	return b.String()
}

// SessionID returns the BASE native session identifier for an issue:
// "lola-<project>-<identifier-lowercased>", e.g. "lola-nori-eng-42". It is
// both the tmux session name and the worktree directory basename. When a
// previous attempt's worktree or branch still exists (kept for inspection
// after a dead session — PLAN P2.9's `lola/<issue>-<n>`), Spawn appends a
// "-r<attempt>" suffix so the re-queued issue never collides with it.
func SessionID(project, identifier string) string {
	return sessionPrefix + project + "-" + strings.ToLower(identifier)
}

// ManualSessionID returns the native session identifier for a manually-opened
// branch/PR: "lola-<project>-open-<slug>", where slug is label lowercased with
// every run of non [a-z0-9._-] characters collapsed to a single "-" (so a branch
// like "feat/foo bar" becomes a single valid path segment). It is both the tmux
// session name and the worktree directory basename, distinct from an
// issue-driven SessionID via the manualInfix.
func ManualSessionID(project, label string) string {
	return sessionPrefix + project + "-" + manualInfix + slugify(label)
}

// manualSlugRe matches runs of characters not allowed in a session-ID slug; each
// run collapses to one "-".
var manualSlugRe = regexp.MustCompile(`[^a-z0-9._-]+`)

// slugify lowercases label and reduces it to a single safe path segment. A label
// that slugs to empty yields "ref" so ManualSessionID always produces a valid
// segment.
func slugify(label string) string {
	s := manualSlugRe.ReplaceAllString(strings.ToLower(label), "-")
	s = strings.Trim(s, "-.")
	if s == "" || s == "." || s == ".." {
		return "ref"
	}
	return s
}

// maxSpawnAttempts bounds collision probes per launch, not the lifetime number
// of attempts for an issue. Durable reservations advance the starting point.
const maxSpawnAttempts = 20

// adoptChromeTimeout bounds Adopt's whole status-bar reconciliation pass. It is
// generous because the work is a handful of tmux set-options per live session,
// and it exists only so a wedged tmux server cannot block daemon startup
// forever — the chrome is cosmetic, and giving up on it is always better than
// not coming up.
const adoptChromeTimeout = 15 * time.Second

// attemptSuffixRe matches the retry suffix Spawn appends to session IDs
// ("-r2", "-r3", …). Linear identifiers are <TEAMKEY>-<number>, so a
// lowercased identifier can never end in "-r<digits>" itself.
var attemptSuffixRe = regexp.MustCompile(`-r\d+$`)

// bestOfSuffixRe matches the best-of attempt suffix ("-b1", "-b2", …) that
// SpawnWith puts on each sibling's base ID and branch, BEFORE any retry
// suffix: "lola-web-eng-42-b2-r2". Like "-r<n>" it cannot end a lowercased
// Linear identifier.
var bestOfSuffixRe = regexp.MustCompile(`-b\d+$`)

// freeSessionSlot reserves a fresh identity before creating anything. Reservations
// survive cleanup and failed launches: reusing a branch can attach an old merged
// PR, and reusing an ID overwrites the previous conversation.
func (n *Native) freeSessionSlot(ctx context.Context, p config.Project, baseID, baseBranch string) (id, branch string, err error) {
	claims, first, err := n.attemptClaims(baseID)
	if err != nil {
		return "", "", err
	}
	for attempt := first; attempt < first+maxSpawnAttempts; attempt++ {
		if err := os.Mkdir(filepath.Join(claims, strconv.Itoa(attempt)), 0o700); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue // another launch reserved it
			}
			return "", "", fmt.Errorf("reserve attempt: %w", err)
		}
		id, branch = baseID, baseBranch
		if attempt > 1 {
			suffix := "-r" + strconv.Itoa(attempt)
			id, branch = baseID+suffix, baseBranch+suffix
		}
		if n.SessionUsed != nil {
			used, err := n.SessionUsed(id)
			if err != nil {
				return "", "", err
			}
			if used {
				continue
			}
		}
		taken, err := n.SlotTaken(ctx, p, id, branch)
		if err != nil {
			return "", "", err
		}
		if !taken {
			return id, branch, nil
		}
	}
	return "", "", fmt.Errorf("no free session slot after %d collision checks for %s", maxSpawnAttempts, baseID)
}

// SlotTaken reports whether (id, branch) collides with something on disk: a
// worktree directory for id (a dead session's is kept for inspection) or a
// local branch (it survives a manual `git worktree remove`). A session record
// under id is the caller's to check — the runtime keeps no session store.
func (n *Native) SlotTaken(ctx context.Context, p config.Project, id, branch string) (bool, error) {
	if _, err := os.Stat(filepath.Join(n.WT.Root, p.Name, id)); err == nil {
		return true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if p.IsStack() {
		return n.stackBranchTaken(ctx, p, branch)
	}
	return n.WT.BranchExists(ctx, p, branch)
}

// resolveKind picks the agent kind for a launch: an explicit per-spawn
// override when it names a valid kind (the ticket/manual pickers offer the
// choice), else the project → [defaults] → claude chain.
func (n *Native) resolveKind(project, override string) agent.Kind {
	if agent.Valid(override) {
		return agent.Parse(override)
	}
	return agent.Parse(n.Cfg.AgentForProject(project))
}

// Spawn creates the full native session for issue in project p:
//
//	worktree Create → Prepare → write <dir>/.lola/{prompt.md,settings.json}
//	(+ ignore .lola/ via the worktree's git info/exclude) → tmux new-session
//	running claude.
//
// The branch is issue.BranchName when Linear provides one, else
// "lola/<identifier-lowercased>"; later attempts append "-r<attempt>" to both
// the session ID and branch even after previous worktrees and branches were
// removed. Reservations outlive cleanup (see freeSessionSlot). On any step
// failure the already-created
// pieces are rolled back best-effort — the tmux session is killed if it came
// up, the worktree is removed only when clean (force=false; a dirty worktree
// is kept for inspection) — and the returned error says what was left behind.
func (n *Native) Spawn(ctx context.Context, p config.Project, issue linear.Issue, agentOverride string) (session.Session, error) {
	return n.SpawnWith(ctx, p, issue, SpawnOpts{Agent: agentOverride})
}

// SpawnOpts are the per-spawn choices beyond the issue itself.
//
//   - Agent overrides the coding agent ("" = project → [defaults] → claude).
//   - Model pins the worker model (agent.LaunchModelArgs; "" = the agent's own
//     default). Recorded on the session so a revive relaunches it.
//   - Group/Attempt/Of make the spawn ONE ATTEMPT of a best-of-N group: the
//     session ID and branch get a "-b<attempt>" suffix (so the N siblings
//     never collide with each other or with a plain dispatch of the issue),
//     the briefing tells the agent it is attempt k of N and to open its PR as
//     a DRAFT, and the record carries the group. Group "" is a plain spawn.
type SpawnOpts struct {
	Agent   string
	Model   string
	Group   string
	Attempt int
	Of      int
	// Apps names further members of a STACK to check out beside the ones the
	// issue's labels select (a human's choice in the ticket picker).
	Apps []string
}

// SpawnWith is Spawn with explicit SpawnOpts.
func (n *Native) SpawnWith(ctx context.Context, p config.Project, issue linear.Issue, o SpawnOpts) (session.Session, error) {
	started := time.Now()
	agentOverride := o.Agent
	if issue.Identifier == "" {
		return session.Session{}, errors.New("runtime: spawn: issue has no identifier")
	}
	// Before any worktree exists: a sandbox that cannot start (no docker, no
	// image) refuses the spawn outright rather than leaving a rollback behind.
	if err := n.prepareProjectSandbox(ctx, p.Name); err != nil {
		return session.Session{}, fmt.Errorf("runtime: spawn %s: %w", issue.Identifier, err)
	}
	if p.IsStack() {
		return n.spawnStack(ctx, p, issue, o)
	}
	// Resolve which coding agent drives this session's pane: the per-spawn
	// override (the ticket picker's choice) when it names a valid kind, else
	// the project's override, else [defaults].agent, else "claude"
	// (resolveKind). Parse is total — an unknown/empty value falls back to
	// Claude — so the launch line, the callback artifact(s), the launch env,
	// and the recorded Session.Agent are all derived from this one Kind.
	kind := n.resolveKind(p.Name, agentOverride)
	baseID := SessionID(p.Name, issue.Identifier)
	baseBranch := issue.BranchName
	if baseBranch == "" {
		baseBranch = n.Cfg.BranchPrefixForProject(p.Name) + strings.ToLower(issue.Identifier)
	}
	bestOf := o.Group != "" && o.Attempt > 0
	if bestOf {
		suffix := "-b" + strconv.Itoa(o.Attempt)
		baseID, baseBranch = baseID+suffix, baseBranch+suffix
	}
	id, branch, err := n.freeSessionSlot(ctx, p, baseID, baseBranch)
	if err != nil {
		return session.Session{}, fmt.Errorf("runtime: spawn %s: %w", baseID, err)
	}

	dir, err := n.WT.Create(ctx, p, id, branch)
	if err != nil {
		return session.Session{}, fmt.Errorf("runtime: spawn %s: %w", id, err)
	}
	// A sandboxed worktree's git layout is pinned NOW, while lola alone has
	// touched it — before post_create, the checkpoint baseline or the agent
	// (internal/gitguard).
	pin, pinErr := n.pinSandbox(p.Name, dir)
	n.pruneCheckpoints(ctx, dir, id) // a fresh session starts with no history
	// Render [[project]].env against this session BEFORE anything reads it —
	// Prepare hands it to post_create, envFile writes it into the pane.
	p = n.sessionProject(p, EnvVars{Session: id, Issue: issue.Identifier, Branch: branch, Project: p.Name, Worktree: dir})
	fail := func(step string, cause error) (session.Session, error) {
		return session.Session{}, n.rollback(ctx, p, id, dir, branch, step, cause)
	}
	if pinErr != nil {
		return fail("pin sandbox git layout", pinErr)
	}

	if err := n.WT.Prepare(ctx, p, dir); err != nil {
		return fail("prepare worktree", err)
	}
	if err := excludeLolaDir(dir); err != nil {
		return fail("git info/exclude", err)
	}
	// OpenCode's plugin lives under .opencode/, not .lola/; exclude it the same
	// way so a rollback that removes a clean worktree isn't fooled into seeing
	// the plugin as a dirty untracked file (excluded paths never show in
	// `git status --porcelain`). Exclude BEFORE writing the plugin below.
	if kind == agent.OpenCode {
		if err := excludeGitPattern(dir, openCodeDir+"/"); err != nil {
			return fail("git info/exclude "+openCodeDir, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		return fail("create "+lolaDir, err)
	}
	ctxKey := contextKeyFor(issue.Identifier, id)
	ctxDir := n.setupContext(dir, p.Name, ctxKey)
	brief := n.issuePrompt(p, issue, branch)
	if bestOf {
		brief = withBestOfBriefing(brief, o.Attempt, o.Of)
	}
	prompt := n.withReportBriefing(p.Name, n.withKnowledge(p.Name, id, withContextBriefing(brief, ctxDir)))
	if p.RequirePlan {
		prompt = n.withPlanBriefing(prompt)
	}
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "prompt.md"), prompt, 0o600); err != nil {
		return fail("write prompt.md", err)
	}
	// Per-agent lifecycle-callback artifact(s): claude's .lola/settings.json,
	// or opencode's .opencode/plugins/lola-hook.js. All land under .lola/ or the
	// just-excluded .opencode/, so they share the other .lola files' rollback
	// disposition (a clean worktree is removed wholesale, a dirty one is kept).
	if err := n.writeAgentArtifacts(dir, kind, ctxDir); err != nil {
		return fail("write agent artifacts", err)
	}
	// The env file carries the Linear API key, project env, and (for codex) the
	// user CODEX_HOME; it is 0600 and must be in place BEFORE the launch
	// sources it. Written last of the .lola files so a rollback that keeps a
	// dirty worktree keeps it too (0600, in the kept dir — same disposition as
	// the other .lola artifacts).
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "env"), n.envFile(p, id, dir, kind), 0o600); err != nil {
		return fail("write env", err)
	}

	model := ""
	if agent.ValidModel(o.Model) {
		model = o.Model
	}
	n.recordBaseline(ctx, dir, id)
	n.trustAgentDir(p.Name, id, dir, kind)
	if err := n.Tmux.NewSession(ctx, id, dir, n.launchLine(p.Name, id, kind, defaultLaunchPrompt(id), model, false)); err != nil {
		// tmux may have created the session although the call failed: down it
		// goes first, then the same rollback as every other step.
		if killErr := n.stopFailedLaunch(ctx, id); killErr != nil {
			return session.Session{}, fmt.Errorf("runtime: spawn %s: start tmux session: %w (rollback failed: %v; tmux session and worktree %s kept)", id, err, killErr, dir)
		}
		return fail("start tmux session", err)
	}

	// Brand the agent pane's status bar (LOLA · issue · detach hint) and bind the
	// optional custom detach key, both PER-SESSION on the isolated lola server.
	// Strictly cosmetic and best-effort: a styling failure is logged and the
	// spawn still succeeds, so a session is never lost to a chrome hiccup.
	if err := n.Tmux.ConfigureSession(ctx, id, n.Cfg.SessionChrome(issue.Identifier)); err != nil && n.Logf != nil {
		n.Logf("session %s: status-bar styling failed (cosmetic, session is up): %v", id, err)
	}

	gate := session.PlanNone
	if p.RequirePlan {
		gate = session.PlanPlanning
	}
	return withAgentState(session.Session{
		PlanGate:   gate,
		ID:         id,
		FirstSeen:  started,
		Source:     "native",
		Kind:       session.KindLinear,
		Project:    p.Name,
		Issue:      issue.Identifier,
		Title:      issue.Title,
		IssueUUID:  issue.ID,
		Branch:     branch,
		Repo:       p.Repo,
		Worktree:   dir,
		TmuxName:   id,
		Agent:      string(kind),
		ContextKey: ctxKey,
		Model:      model,
		BestOf:     groupIf(bestOf, o.Group),
		Attempt:    intIf(bestOf, o.Attempt),
		Attempts:   intIf(bestOf, o.Of),
		Sandbox:    n.SandboxFor(p.Name),
		GitPin:     pin,
	}, state.AgentStarting), nil
}

func groupIf(ok bool, g string) string {
	if ok {
		return g
	}
	return ""
}

func intIf(ok bool, v int) int {
	if ok {
		return v
	}
	return 0
}

// withBestOfBriefing appends the best-of section to a prompt.md body: the
// agent is one of several working the same issue independently, and a human
// compares the results and keeps ONE. The draft PR is what makes that
// comparison possible without N PRs asking for review at once — CI and the
// review providers still run on a draft — and the title tag keeps the
// siblings apart on GitHub. The pick marks the kept one ready.
func withBestOfBriefing(prompt []byte, attempt, of int) []byte {
	var b strings.Builder
	b.Write(prompt)
	fmt.Fprintf(&b, "\n## Best-of-%d attempt\n\n", of)
	fmt.Fprintf(&b, "You are attempt %d of %d: other agents are working on this same issue independently, each on its own branch, and a human will compare the results and keep one. Do not look for, coordinate with, or copy from the other attempts — solve it your own way.\n\n", attempt, of)
	fmt.Fprintf(&b, "- Open your pull request as a **draft** (`gh pr create --draft`) and prefix its title with `[best-of %d/%d]`. lola marks the chosen one ready for review.\n", attempt, of)
	b.WriteString("- Keep the change focused: the comparison weighs CI, review findings and diff size.\n")
	return []byte(b.String())
}

// Open checks out an EXISTING branch or PR of project p into a throwaway
// DETACHED worktree and drops a plain interactive shell into it — no coding
// agent — so a human can run and test it. fetchRef is what to fetch from origin
// ("pull/<n>/head" for a PR, a branch name otherwise, resolved by
// worktree.CheckoutRef); branch is the human-readable label recorded on the
// session (and shown in the TUI). sessionID must be a ManualSessionID.
//
// The pipeline mirrors Spawn's but is deliberately agent-free: CheckoutRef
// (detached) → Prepare (symlinks + post_create, so the checkout is runnable) →
// exclude .lola/ → write a minimal 0600 .lola/env (project env only, NO Linear
// key — the human drives this shell) → tmux new-session running the user's login
// shell. Detached HEAD means teardown never deletes the upstream branch. On any
// step failure the worktree is rolled back best-effort (force=false, so a dirty
// checkout is kept for inspection) and the error says what was left behind.
func (n *Native) Open(ctx context.Context, p config.Project, sessionID, fetchRef, branch string) (session.Session, error) {
	if err := needsCheckout(p, "Open"); err != nil {
		return session.Session{}, err
	}
	if sessionID == "" || fetchRef == "" {
		return session.Session{}, errors.New("runtime: open: session id and ref required")
	}
	dir, err := n.WT.CheckoutRef(ctx, p, sessionID, fetchRef)
	if err != nil {
		return session.Session{}, fmt.Errorf("runtime: open %s: %w", sessionID, err)
	}
	p = n.sessionProject(p, EnvVars{Session: sessionID, Branch: branch, Project: p.Name, Worktree: dir})
	fail := func(step string, cause error) (session.Session, error) {
		// The worktree is DETACHED — there is no lola-owned branch to delete, so
		// pass "" (Remove's deleteBranch no-ops) and never risk the upstream branch.
		n.releasePorts(sessionID)
		if rmErr := n.rollbackWorktree(ctx, p, dir, ""); rmErr != nil {
			return session.Session{}, fmt.Errorf("runtime: open %s: %s: %w (rollback failed: %v; worktree kept at %s)", sessionID, step, cause, rmErr, dir)
		}
		return session.Session{}, fmt.Errorf("runtime: open %s: %s: %w (worktree rolled back)", sessionID, step, cause)
	}

	if err := n.WT.Prepare(ctx, p, dir); err != nil {
		return fail("prepare worktree", err)
	}
	if err := excludeLolaDir(dir); err != nil {
		return fail("git info/exclude", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		return fail("create "+lolaDir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "env"), manualEnvFile(p), 0o600); err != nil {
		return fail("write env", err)
	}

	if err := n.Tmux.NewSession(ctx, sessionID, dir, n.shellCommand()); err != nil {
		if killErr := n.stopFailedLaunch(ctx, sessionID); killErr != nil {
			return session.Session{}, fmt.Errorf("start tmux session: %w (rollback failed: %v; worktree kept at %s)", err, killErr, dir)
		}
		return fail("start tmux session", err)
	}

	// Best-effort status-bar chrome, exactly like Spawn — a styling hiccup never
	// loses the session.
	if err := n.Tmux.ConfigureSession(ctx, sessionID, n.Cfg.SessionChrome(branch)); err != nil && n.Logf != nil {
		n.Logf("session %s: status-bar styling failed (cosmetic, shell is up): %v", sessionID, err)
	}

	return withAgentState(session.Session{
		ID:        sessionID,
		Source:    "native",
		Kind:      session.KindPR, // detached checkout of an existing upstream ref: non-owning
		Agentless: true,           // plain shell, no coding agent
		Manual:    true,           // back-compat alias for old readers
		Project:   p.Name,
		Title:     "manual: " + branch,
		Branch:    branch,
		Repo:      p.Repo,
		Worktree:  dir,
		TmuxName:  sessionID,
	}, state.AgentShell), nil
}

// OpenManual creates a NEW branch off base (empty → the project's default
// branch) in a fresh worktree and drops a plain interactive shell into it — no
// coding agent — so a human can start work by hand. Unlike Open (which detaches
// on an existing ref), the branch is lola-owned, so teardown deletes it
// (session Kind=manual). The pipeline mirrors Open's otherwise: CreateFrom →
// Prepare → exclude .lola/ → minimal 0600 .lola/env (project env only, no Linear
// key) → tmux shell. On any step failure the worktree AND its new branch are
// rolled back best-effort (force=false keeps a dirty checkout for inspection).
func (n *Native) OpenManual(ctx context.Context, p config.Project, sessionID, branch, base string) (session.Session, error) {
	if err := needsCheckout(p, "OpenManual"); err != nil {
		return session.Session{}, err
	}
	if sessionID == "" || branch == "" {
		return session.Session{}, errors.New("runtime: open manual: session id and branch required")
	}
	dir, err := n.WT.CreateFrom(ctx, p, sessionID, branch, base)
	if err != nil {
		return session.Session{}, fmt.Errorf("runtime: open manual %s: %w", sessionID, err)
	}
	return n.finishShellLaunch(ctx, p, sessionID, dir, branch, session.KindManual)
}

func (n *Native) finishShellLaunch(ctx context.Context, p config.Project, sessionID, dir, branch string, sessionKind session.Kind) (session.Session, error) {
	p = n.sessionProject(p, EnvVars{Session: sessionID, Branch: branch, Project: p.Name, Worktree: dir})
	fail := func(step string, cause error) (session.Session, error) {
		delBranch := ""
		if sessionKind == session.KindManual {
			delBranch = branch
		}
		n.releasePorts(sessionID)
		if rmErr := n.rollbackWorktree(ctx, p, dir, delBranch); rmErr != nil {
			return session.Session{}, fmt.Errorf("runtime: open manual %s: %s: %w (rollback failed: %v; worktree kept at %s)", sessionID, step, cause, rmErr, dir)
		}
		return session.Session{}, fmt.Errorf("runtime: open manual %s: %s: %w (worktree rolled back)", sessionID, step, cause)
	}

	if err := n.WT.Prepare(ctx, p, dir); err != nil {
		return fail("prepare worktree", err)
	}
	if err := excludeLolaDir(dir); err != nil {
		return fail("git info/exclude", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		return fail("create "+lolaDir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "env"), manualEnvFile(p), 0o600); err != nil {
		return fail("write env", err)
	}

	if err := n.Tmux.NewSession(ctx, sessionID, dir, n.shellCommand()); err != nil {
		if killErr := n.stopFailedLaunch(ctx, sessionID); killErr != nil {
			return session.Session{}, fmt.Errorf("start tmux session: %w (rollback failed: %v; worktree kept at %s)", err, killErr, dir)
		}
		return fail("start tmux session", err)
	}
	if err := n.Tmux.ConfigureSession(ctx, sessionID, n.Cfg.SessionChrome(branch)); err != nil && n.Logf != nil {
		n.Logf("session %s: status-bar styling failed (cosmetic, shell is up): %v", sessionID, err)
	}

	return withAgentState(session.Session{
		ID:        sessionID,
		Source:    "native",
		Kind:      sessionKind,
		Agentless: true, // plain shell, no coding agent
		Project:   p.Name,
		Title:     "manual: " + branch,
		Branch:    branch,
		Repo:      p.Repo,
		Worktree:  dir,
		TmuxName:  sessionID,
	}, state.AgentShell), nil
}

// finishAgentLaunch performs the shared post-worktree steps for an AGENT
// session (as opposed to a shell): prepare the worktree, write the .lola
// artifacts (the given prompt, the per-agent lifecycle callbacks, and the 0600
// env with the Linear key + project env), start the agent in tmux, and brand
// the pane. dir must be a freshly created worktree. ctxKey names the shared
// context folder linked in as .lola/context (see setupContext). On any step
// failure it rolls the worktree back (force=false, so a dirty checkout is kept
// for inspection) — deleting the branch only when ownsBranch — and returns the
// wrapped error.
func (n *Native) finishAgentLaunch(ctx context.Context, p config.Project, id, dir, branch string, kind agent.Kind, ownsBranch bool, ctxKey, prompt string) (*gitguard.Pin, error) {
	p = n.sessionProject(p, EnvVars{Session: id, Branch: branch, Project: p.Name, Worktree: dir})
	rb := func(step string, cause error) error {
		delBranch := ""
		if ownsBranch {
			delBranch = branch
		}
		n.releasePorts(id)
		if rmErr := n.rollbackWorktree(ctx, p, dir, delBranch); rmErr != nil {
			return fmt.Errorf("runtime: launch %s: %s: %w (rollback failed: %v; worktree kept at %s)", id, step, cause, rmErr, dir)
		}
		n.untrustAgentDir(id, dir)
		return fmt.Errorf("runtime: launch %s: %s: %w (worktree rolled back)", id, step, cause)
	}
	// Pinned before anything runs in the worktree (internal/gitguard).
	pin, err := n.pinSandbox(p.Name, dir)
	if err != nil {
		return nil, rb("pin sandbox git layout", err)
	}
	if err := n.WT.Prepare(ctx, p, dir, n.omitLinear...); err != nil {
		return nil, rb("prepare worktree", err)
	}
	if err := excludeLolaDir(dir); err != nil {
		return nil, rb("git info/exclude", err)
	}
	if kind == agent.OpenCode {
		if err := excludeGitPattern(dir, openCodeDir+"/"); err != nil {
			return nil, rb("git info/exclude "+openCodeDir, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, lolaDir), 0o700); err != nil {
		return nil, rb("create "+lolaDir, err)
	}
	n.pruneCheckpoints(ctx, dir, id) // a fresh session starts with no history
	ctxDir := n.setupContext(dir, p.Name, ctxKey)
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "prompt.md"), n.withReportBriefing(p.Name, n.withKnowledge(p.Name, id, withContextBriefing([]byte(prompt), ctxDir))), 0o600); err != nil {
		return nil, rb("write prompt.md", err)
	}
	if err := n.writeAgentArtifacts(dir, kind, ctxDir); err != nil {
		return nil, rb("write agent artifacts", err)
	}
	if err := os.WriteFile(filepath.Join(dir, lolaDir, "env"), n.envFile(p, id, dir, kind), 0o600); err != nil {
		return nil, rb("write env", err)
	}
	n.recordBaseline(ctx, dir, id)
	n.trustAgentDir(p.Name, id, dir, kind)
	if err := n.Tmux.NewSession(ctx, id, dir, n.launchCommand(p.Name, id, kind, false)); err != nil {
		if killErr := n.stopFailedLaunch(ctx, id); killErr != nil {
			return nil, fmt.Errorf("start tmux session: %w (rollback failed: %v; worktree kept at %s)", err, killErr, dir)
		}
		return nil, rb("start tmux session", err)
	}
	if err := n.Tmux.ConfigureSession(ctx, id, n.Cfg.SessionChrome(branch)); err != nil && n.Logf != nil {
		n.Logf("session %s: status-bar styling failed (cosmetic, session is up): %v", id, err)
	}
	return pin, nil
}

// OpenPRAgent opens a PR's branch as a TRACKING worktree and launches the coding
// agent on it (so it can address review feedback and PUSH BACK) — the "agent on
// PR" upgrade. The branch must be same-owner (the daemon refuses fork PRs before
// calling this). Session Kind=pr: the branch is upstream and NEVER deleted on
// teardown. prompt seeds .lola/prompt.md (the caller passes a PR briefing).
func (n *Native) OpenPRAgent(ctx context.Context, p config.Project, sessionID, branch, prompt, agentOverride string) (session.Session, error) {
	if err := needsCheckout(p, "OpenPRAgent"); err != nil {
		return session.Session{}, err
	}
	if sessionID == "" || branch == "" {
		return session.Session{}, errors.New("runtime: open pr agent: session id and branch required")
	}
	if err := n.prepareProjectSandbox(ctx, p.Name); err != nil {
		return session.Session{}, fmt.Errorf("runtime: open pr agent %s: %w", sessionID, err)
	}
	dir, err := n.WT.CheckoutTracking(ctx, p, sessionID, branch)
	if err != nil {
		return session.Session{}, fmt.Errorf("runtime: open pr agent %s: %w", sessionID, err)
	}
	kind := n.resolveKind(p.Name, agentOverride)
	pin, err := n.finishAgentLaunch(ctx, p, sessionID, dir, branch, kind, false /* pr: upstream branch, not owned */, sessionID, prompt)
	if err != nil {
		return session.Session{}, err
	}
	return withAgentState(session.Session{
		ID:         sessionID,
		Source:     "native",
		Kind:       session.KindPR,
		Project:    p.Name,
		Title:      "PR: " + branch,
		Branch:     branch,
		Repo:       p.Repo,
		Worktree:   dir,
		TmuxName:   sessionID,
		Agent:      string(kind),
		ContextKey: sessionID,
		Sandbox:    n.SandboxFor(p.Name),
		GitPin:     pin,
	}, state.AgentStarting), nil
}

// OpenManualAgent creates a NEW branch off base and launches the coding agent on
// it — the manual-worktree "with agent" variant. Session Kind=manual: lola owns
// the branch and deletes it on teardown. prompt seeds .lola/prompt.md.
func (n *Native) OpenManualAgent(ctx context.Context, p config.Project, sessionID, branch, base, prompt, agentOverride string) (session.Session, error) {
	if ctx.Value(withoutLinearKey{}) == true {
		n = n.withoutLinear()
	}
	if err := needsCheckout(p, "OpenManualAgent"); err != nil {
		return session.Session{}, err
	}
	if sessionID == "" || branch == "" {
		return session.Session{}, errors.New("runtime: open manual agent: session id and branch required")
	}
	if err := n.prepareProjectSandbox(ctx, p.Name); err != nil {
		return session.Session{}, fmt.Errorf("runtime: open manual agent %s: %w", sessionID, err)
	}
	create := n.WT.CreateFrom
	if ctx.Value(withoutLinearKey{}) == true && strings.HasPrefix(branch, "lola-work/") {
		create = n.WT.CreateAt
	}
	dir, err := create(ctx, p, sessionID, branch, base)
	if err != nil {
		return session.Session{}, fmt.Errorf("runtime: open manual agent %s: %w", sessionID, err)
	}
	kind := n.resolveKind(p.Name, agentOverride)
	pin, err := n.finishAgentLaunch(ctx, p, sessionID, dir, branch, kind, true /* manual: lola-owned branch */, sessionID, prompt)
	if err != nil {
		return session.Session{}, err
	}
	return withAgentState(session.Session{
		ID:            sessionID,
		WithoutLinear: len(n.omitLinear) > 0,
		Source:        "native",
		Kind:          session.KindManual,
		Project:       p.Name,
		Title:         "manual: " + branch,
		Branch:        branch,
		Repo:          p.Repo,
		Worktree:      dir,
		TmuxName:      sessionID,
		Agent:         string(kind),
		ContextKey:    sessionID,
		Sandbox:       n.SandboxFor(p.Name),
		GitPin:        pin,
	}, state.AgentStarting), nil
}

// shellCommand builds the tmux command for a manual (`lola open`) session: a
// plain interactive login shell, with the worktree's 0600 .lola/env sourced
// first so [[project]].env is available for running/testing (same POSIX wrapper
// as launchCommand — the login shell only has to exec `sh`; see that comment).
// The env file is sourced conditionally so a missing/empty one is not an error,
// and NO secret is ever placed on argv. "${SHELL:-/bin/sh}" is the human's login
// shell, exec'd so the pane's process IS the interactive shell.
func (n *Native) shellCommand() string {
	return lolaenv.ShellCommand
}

// manualEnvFile renders a manual session's 0600 .lola/env: ONLY the project's
// [[project]].env pairs (sorted, each shQuote'd), so the interactive shell can
// run project commands. It deliberately carries NO Linear API key and NO
// LOLA_SESSION — a manual shell has no lifecycle hooks and the human drives it,
// so no secret is exported into a shell they may screenshot or share.
func manualEnvFile(p config.Project) []byte {
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(p.Env)) {
		if !envNameRe.MatchString(k) { // defense-in-depth, mirrors envFile
			continue
		}
		fmt.Fprintf(&b, "%s=%s\n", k, shQuote(p.Env[k]))
	}
	return []byte(b.String())
}

// launchCommand builds the single shell-command argument for `tmux
// new-session`. tmux passes one trailing argument through the user's LOGIN
// shell (`$SHELL -c`), which may be fish/csh/tcsh — not necessarily a POSIX
// sh. The actual launch logic is POSIX-only (`set -a`, `.`/source, `set +a`),
// so it is wrapped in an explicit `sh -c '<posix line>'`: the login shell only
// has to exec `sh` (a plain external command, portable across every shell),
// and `sh` alone interprets the POSIX builtins. Without this wrapper a fish or
// csh login shell errors on `set -a`/`.` and no session ever starts.
//
// Nothing secret ever appears here: the environment (LOLA_SESSION, the Linear
// API key, the project env, and codex's CODEX_HOME) is carried by the 0600
// <dir>/.lola/env file, which the line sources instead of putting it on argv
// (ps-visible / tmux-server-visible). The inner POSIX line is:
//
//	set -a; . ./.lola/env; set +a; exec <bin> <agent args...>
//
// `set -a` auto-exports everything the sourced file defines (so LOLA_SESSION
// is still exported for hooks, and LINEAR_API_KEY / project env / CODEX_HOME
// reach the agent); `. ./.lola/env` sources it relative to the session's -c dir
// (the worktree); `set +a` restores default behavior; `exec` replaces the shell
// with the agent binary. The binary and every launch arg are shQuote'd
// individually, then the whole POSIX line is shQuote'd again for the outer
// `sh -c`.
//
// The binary is the resolved agent's own (agent.Kind.Binary()), except that a
// Claude session honors a non-empty n.ClaudeBin override for back-compat. The
// args come from agent.LaunchArgs(kind, prompt): claude gets
// `--settings .lola/settings.json <prompt>`, codex gets its unattended
// approval/sandbox flags plus the positional prompt, opencode gets
// `--prompt <prompt> --auto`. The prompt argv string is identical for all three
// and deliberately short — it only points the agent at .lola/prompt.md, which
// carries the real briefing, so huge issue titles never bloat the command line
// or the tmux server's argv.
// resume=true builds the REVIVE launch (agent.LaunchArgsResume): Claude adds
// --continue to pick up its prior conversation instead of the fresh positional
// prompt. Spawn always passes false; only Revive passes true, and only after
// confirming there is a transcript to continue.
func (n *Native) launchCommand(project, id string, kind agent.Kind, resume bool) string {
	return n.launchLine(project, id, kind, defaultLaunchPrompt(id), "", resume)
}

// defaultLaunchPrompt is the fresh-spawn first-turn prompt: point the agent at
// the briefing file.
func defaultLaunchPrompt(id string) string {
	return "You are lola session " + id + ". Read " + lolaDir + "/prompt.md in the current directory first; it contains your task briefing."
}

// IsLaunchPrompt reports whether text is lola's own first turn for this session, fresh
// or a takeover from any agent. The conversation view hides such a record, because it
// would otherwise open every story with a line nobody typed. It is an exact match on the
// session's own id, so a forged one can only hide itself.
func IsLaunchPrompt(id, text string) bool {
	text = strings.TrimSpace(text)
	if text == defaultLaunchPrompt(id) || strings.HasPrefix(text, localLaunchLead(id)) {
		return true
	}
	for _, from := range agent.Kinds {
		if text == handoffLaunchPrompt(id, from) {
			return true
		}
	}
	return false
}

// launchCommandPrompt is launchCommand with the first-turn prompt supplied by
// the caller — a takeover spawn (SwitchAgent) points the new agent at
// .lola/handoff.md first, then .lola/prompt.md.
func (n *Native) launchCommandPrompt(project, id string, kind agent.Kind, prompt string, resume bool) string {
	return n.launchLine(project, id, kind, prompt, "", resume)
}

// launchLine is the one builder behind every agent launch: launchCommandPrompt
// plus an optional worker MODEL override (agent.LaunchModelArgs; "" = the
// agent's default), which a best-of attempt carries and a revive repeats.
//
// project is the session's project NAME, passed explicitly: recovering it
// from the session ID is ambiguous ("lola-web-eng-42" is both project "web",
// issue ENG-42 and project "web-eng", issue 42), and guessing wrong here would
// launch a sandboxed project's agent on the host.
func (n *Native) launchLine(project, id string, kind agent.Kind, prompt, model string, resume bool) string {
	bin := kind.Binary()
	if kind == agent.Claude && n.ClaudeBin != "" {
		bin = n.ClaudeBin
	}
	args := agent.LaunchArgs(kind, prompt)
	if resume {
		args = agent.LaunchArgsResume(kind, prompt)
	}
	// Prepended, so it never follows a positional prompt and precedes codex's
	// `resume` subcommand.
	args = append(agent.LaunchModelArgs(kind, model), args...)
	if kind == agent.Codex {
		notify, _ := json.Marshal([]string{n.lolaBin(), "hook", "codex-notify"})
		// Started without a prompt (a revive), codex opens on "Update available" and waits
		// for a key whenever a newer release exists. Nobody is there to press it.
		args = append([]string{"-c", "check_for_update_on_startup=false", "-c", "notify=" + string(notify)}, args...)
	}
	// A revived checkout may predate a credential alias change. Scrub the
	// current names after sourcing the saved launch environment as well.
	posix := "set -a; . ./" + lolaDir + "/env; set +a; " + n.unsetLinear()
	if kind == agent.Codex {
		// tmux starts this shell in the session worktree. Ask git there so
		// linked worktrees, separate git dirs and moved checkouts all resolve
		// correctly. Quote the result as one argv value, never shell code.
		// The shared metadata holds objects/refs AND the worktree's index;
		// workspace-write alone cannot fetch, commit or merge without it.
		posix += `lola_git_common_dir=$(git rev-parse --path-format=absolute --git-common-dir) && test -n "$lola_git_common_dir" && test -d "$lola_git_common_dir" || exit 1; `
		posix += codexTrustPrelude
	}
	posix += "exec " + shQuote(bin)
	if kind == agent.Codex {
		posix += ` --add-dir "$lola_git_common_dir" "$@"`
	}
	for _, arg := range args {
		posix += " " + shQuote(arg)
	}
	// A sandboxed project's agent runs the SAME line inside a container; the
	// pane runs docker instead (sandbox.go). Every launch path — spawn,
	// revive, switch-agent, fork — comes through here.
	if p := n.sandboxProject(project); p != nil {
		posix = n.sandboxLine(p, id, kind, posix)
	}
	return "exec sh -c " + shQuote(posix)
}

// codexTrustPrelude answers Codex's "Trust this folder?" for a worktree lola made, so a
// spawned agent never parks on it: the same decision claudetrust records for Claude Code.
// Codex asks about the repository root, which for a worktree is the main checkout (the
// parent of the shared .git), and a sandboxed codex asks every time because its private
// CODEX_HOME has never seen the folder.
//
// The answer is a per-process config override, left in "$@" for the exec that follows.
// Nothing is written: the user's config.toml keeps only the decisions they made. It is the
// whole projects table as one TOML value (-c projects={"<root>"={trust_level="trusted"}}),
// because codex splits a -c key on its dots and ignores quotes there: the dotted form
// projects."<root>".trust_level names a key that holds the quote marks and matches nothing.
// (Measured on codex-cli 0.167.2, where the trust screen shows a few seconds after start.) The root lands inside a TOML string, so it is used only when
// every character is on a plain list (the "#" is a sentinel that keeps a newline from
// vanishing with the command substitution). Any other path, or a shared directory that is
// not a checkout's .git, gets no override and codex asks as before.
const codexTrustPrelude = `set --; case "$lola_git_common_dir" in */.git) lola_trust_root=${lola_git_common_dir%/.git}; ` +
	`if test "$(printf '%s#' "$lola_trust_root" | LC_ALL=C tr -d '[:alnum:]/._ @+,:=~-')" = '#'; then ` +
	`set -- -c "projects={\"$lola_trust_root\"={trust_level=\"trusted\"}}"; fi ;; esac; `

// writeAgentArtifacts writes the per-agent lifecycle-callback artifact(s) into
// the worktree at dir, before launch, for the resolved kind:
//
//   - Claude:   .lola/settings.json = hook.SettingsJSON(LolaBin) — the hook
//     wiring Claude Code reads via `--settings`.
//   - Codex: no config artifact; launchCommand supplies a per-process notify
//     override while retaining the user's normal CODEX_HOME configuration.
//   - OpenCode: .opencode/plugins/lola-hook.js = agent.OpenCodePluginJS(LolaBin),
//     the in-process plugin opencode auto-loads that shells `lola hook` on its
//     lifecycle events.
//
// The caller has already created <dir>/.lola (0700) and, for opencode, excluded
// .opencode/ from git. Files are 0600; directories 0700 — same discipline as
// the other .lola artifacts.
func (n *Native) writeAgentArtifacts(dir string, kind agent.Kind, ctxDir string) error {
	switch kind {
	case agent.Codex:
		return nil // notify is overridden on argv; never rewrite the user's config
	case agent.OpenCode:
		return os.WriteFile(openCodePluginPath(dir), agent.OpenCodePluginJS(n.lolaBin()), 0o600)
	default: // Claude
		var additionalDirs []string
		if ctxDir != "" {
			// Claude checks symlink destinations against its workspace scope.
			// Grant only this task's notes, never the whole lola home. Resolve
			// parent symlinks as well (e.g. /var -> /private/var on macOS).
			realDir, err := filepath.EvalSymlinks(ctxDir)
			if err != nil {
				return err
			}
			realDir, err = filepath.Abs(realDir)
			if err != nil {
				return err
			}
			additionalDirs = append(additionalDirs, realDir)
		}
		return os.WriteFile(filepath.Join(dir, lolaDir, "settings.json"), hook.SettingsJSON(n.lolaBin(), additionalDirs...), 0o600)
	}
}

// openCodePluginPath returns the plugin file path for an opencode session's
// worktree and ensures its .opencode/plugins parent exists (best-effort: a
// mkdir failure surfaces when the subsequent WriteFile fails).
func openCodePluginPath(dir string) string {
	pluginsDir := filepath.Join(dir, openCodeDir, "plugins")
	_ = os.MkdirAll(pluginsDir, 0o700)
	return filepath.Join(pluginsDir, "lola-hook.js")
}

// userCodexHome preserves the same configuration/auth/skills home that a normal
// Codex terminal uses. Export it explicitly because the tmux server may have
// started with a different environment from the daemon.
func userCodexHome() string {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// codexHasSession matches a rollout's first session_meta record against this
// worktree before enabling resume --last. Another worktree's history must never
// make an empty session take over an unrelated conversation. Malformed or
// unreadable records fail closed to a fresh launch.
func codexHasSession(ctx context.Context, home, dir string) bool {
	if home == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	found := false
	_ = filepath.WalkDir(filepath.Join(home, "sessions"), func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 4096), 1024*1024) // first line may include lengthy base instructions
		var meta struct {
			Type    string `json:"type"`
			Payload struct {
				Cwd    string `json:"cwd"`
				Source string `json:"source"`
			} `json:"payload"`
		}
		if scanner.Scan() && json.Unmarshal(scanner.Bytes(), &meta) == nil &&
			meta.Type == "session_meta" && meta.Payload.Source == "cli" && filepath.Clean(meta.Payload.Cwd) == filepath.Clean(dir) {
			found = true
		}
		_ = f.Close()
		if found {
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// reviveCodexHome retains old isolated homes when they carry this worktree's
// conversation. Otherwise move the session to the normal user home, preserving
// every other assignment in the generated env file.
func reviveCodexHome(ctx context.Context, dir, home string) (string, error) {
	legacy := filepath.Join(dir, lolaDir, "codex")
	if codexHasSession(ctx, legacy, dir) {
		home = legacy
	}
	path := filepath.Join(dir, lolaDir, "env")
	body, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if home == "" {
		return "", errors.New("cannot determine Codex home")
	}
	// Append a final assignment instead of parsing shell source: project env
	// values may contain quoted newlines that resemble another assignment.
	override := "CODEX_HOME=" + shQuote(home) + "\n"
	if strings.HasSuffix(string(body), "\n"+override) || string(body) == override {
		return home, nil
	}
	if len(body) > 0 && body[len(body)-1] != '\n' {
		body = append(body, '\n')
	}
	body = append(body, override...)
	return home, os.WriteFile(path, body, 0o600)
}

// envFile renders <dir>/.lola/env: shell-sourceable NAME=value assignments the
// launch command sources under `set -a`. Each value is single-quoted via
// shQuote so nothing needs a shell-safe shape, and the file is written 0600 and
// MUST never be logged — it may hold the Linear API key. It carries, in this
// order: LOLA_SESSION (not secret); for a codex session, the user's CODEX_HOME
// (notify is overridden per process, leaving user configuration untouched);
// LINEAR_API_KEY, only when a LinearKey provider is set and returns a non-empty key (a rotated key is picked
// up on the next spawn because the provider is called here, each spawn); and
// every [[project]].env pair in sorted order (the same variables Prepare gives
// post_create commands — the agent session sees them too). dir is the absolute
// worktree path.
func (n *Native) envFile(p config.Project, id, dir string, kind agent.Kind) []byte {
	var b strings.Builder
	b.WriteString(n.unsetLinear())
	fmt.Fprintf(&b, "LOLA_SESSION=%s\n", shQuote(id))
	sandboxed := n.sandboxProject(p.Name) != nil
	if kind == agent.Codex && !sandboxed { // a container cannot see the user's ~/.codex
		if home := userCodexHome(); home != "" {
			fmt.Fprintf(&b, "CODEX_HOME=%s\n", shQuote(home))
		}
	}
	if sandboxed {
		b.WriteString(n.sandboxEnv(p, id, dir, kind))
	}
	if n.LinearKey != nil {
		if key := n.LinearKey(); key != "" {
			fmt.Fprintf(&b, "LINEAR_API_KEY=%s\n", shQuote(key))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(p.Env)) { // deterministic order
		// The NAME is the left-hand side of a shell assignment in a sourced
		// file, so it is shell-parsed: a name with metacharacters could run a
		// command with LINEAR_API_KEY already exported. config.Validate rejects
		// such names, but skip them here too as defense-in-depth so a leaking
		// name can never reach the launcher even if validation is bypassed.
		if !envNameRe.MatchString(k) || slices.Contains(n.omitLinear, k) {
			continue
		}
		fmt.Fprintf(&b, "%s=%s\n", k, shQuote(p.Env[k]))
	}
	return []byte(b.String())
}

// promptMD renders <dir>/.lola/prompt.md: the full standing briefing for the
// agent. The issue description and comments are deliberately not inlined —
// the agent fetches them live from Linear so it always sees current state.
func promptMD(p config.Project, issue linear.Issue, branch string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: %s\n\n", issue.Identifier, issue.Title)
	fmt.Fprintf(&b, "You are working on Linear issue **%s** (%q) in project %s.\n\n", issue.Identifier, issue.Title, p.Name)
	b.WriteString("## First step\n\n")
	fmt.Fprintf(&b, "Fetch the full issue — description and all comments — from Linear via the tooling available to you (Linear MCP tools or CLI), using the identifier %s. This file intentionally contains only the summary above.\n\n", issue.Identifier)
	b.WriteString("Your Linear API key is available in the environment as `LINEAR_API_KEY` (if present) — use it to authenticate Linear tooling (linearis, a Linear MCP, or `curl` against the Linear GraphQL API). Never print the key or copy it into files, logs, or commits.\n\n")
	b.WriteString("## Git and PR expectations\n\n")
	fmt.Fprintf(&b, "- You are in a dedicated git worktree on branch `%s`; commit your work here and never switch branches.\n", branch)
	fmt.Fprintf(&b, "- When the work is done, push the branch and open a pull request against `%s`.\n", p.DefaultBranch)
	b.WriteString("- Never merge the pull request yourself; a human reviews and merges.\n")
	return []byte(b.String())
}

// withReportBriefing appends the progress-reporting section to a prompt.md
// body. Every AGENT launch gets it (Spawn and finishAgentLaunch; Revive and
// SwitchAgent reuse the file), so a session's board works whichever agent kind
// and whichever entry point started it — `lola report` is a plain shell
// command, which is what gives claude, codex and opencode parity for free.
//
// Kept short on purpose: it is read on every launch, and the cadence advice is
// what keeps the agent from spending a tool call per keystroke on it.
func (n *Native) withReportBriefing(project string, prompt []byte) []byte {
	bin := "lola"
	if lb := n.lolaBin(); lb != "" && lb != "lola" {
		bin = shQuote(lb)
	}
	var b strings.Builder
	b.Write(prompt)
	if len(prompt) > 0 && prompt[len(prompt)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString("\n## Progress reporting\n\n")
	b.WriteString("Humans watch this session in lola's dashboard. Keep its board current with `" + bin + " report` (a shell command; it never fails your turn):\n\n")
	b.WriteString("```sh\n")
	b.WriteString(bin + " report todo set \"Read the issue\" \"Implement X\" \"Add tests\" \"Open the PR\"   # your plan, once you have one\n")
	b.WriteString(bin + " report todo done 2           # finishing an item advances to the next one\n")
	b.WriteString(bin + " report phase implementing    # planning|investigating|implementing|testing|reviewing|polishing|done\n")
	b.WriteString(bin + " report check tests pass \"142/142\"   # a check you ran locally (pass|fail|running)\n")
	b.WriteString(bin + " report blocked \"need the staging API key\"   # then: " + bin + " report unblocked\n")
	b.WriteString(bin + " report note \"waiting on the migration to finish\"\n")
	b.WriteString("```\n\n")
	b.WriteString(taskboard.Briefing(bin) + "\n")
	b.WriteString("\n## PR review material\n\n" + reviewpack.VisualBriefing + "\n\nBuild review material DURING implementation and testing, not as a separate final research pass. Before visual edits, retain baseline screenshots and their commit/viewport. Save useful captures and test results as you work, preferably under .lola/review/ in the checkout; keep a manifest there. Reuse those files and recorded results when they still describe the reviewed revision. Do not rerun checks or recreate screenshots solely to format a review package; refresh only missing or stale evidence. Never relabel an old capture as a new revision.\n\nPublish at the end of a meaningful verification pass, before handing the PR to a human: `" + bin + " review-package publish <manifest.json>` (use `--app <member>` for stacks). Run `" + bin + " review-package publish --help` for the JSON schema and limits. Use a short human-readable title and Markdown sections: ## Summary (one sentence), ## Changes (at most three bullets, each beginning with a bold 3-8 word user-visible outcome and an indented New: sentence of at most 16 words describing the new capability; add an indented Includes: list with 2-4 nested user-facing sub-feature bullets; technical detail belongs under Details:), ## Verification (commands and observed results), ## Risks (unresolved or unverified items only; each bullet begins with a bold concrete failure consequence rather than a topic label (New users cannot finish registration, not Mail delivery), followed by Likelihood: low|medium|high|unknown; Impact: low|medium|high|unknown; Outcome: one short plain-language sentence; Assess: one concrete next step to check the risk, not a claim it was performed; Basis: brief evidence for the estimate. Rate likelihood and severity separately; use unknown when unsupported, never invent probabilities). Include ## Agent confidence with two separate lines: Score: N/100 (an integer from 0 to 100 expressing your confidence that this revision meets the requested behavior) and Basis: a brief rationale naming verification performed and remaining uncertainty. Use 0-39 for substantial doubts, 40-69 for meaningful unverified behavior, 70-89 for strong evidence with bounded uncertainty, and 90-100 only for thorough relevant verification with no known gaps. This is your self-assessment, not a measured probability. Do not lower it solely because human approval is pending. Put any extended implementation notes under ## Details. Avoid repeating screenshot captions in the write-up. Give each screenshot a short caption, screen name and viewport. Paths are relative to the session checkout or selected stack member. Omit unavailable baseline images honestly. Publish a new package after fixes, reusing unaffected evidence only when still accurate and identifying its provenance. This retains material in Lola; it does not post to GitHub or prove checks passed. Report publication errors, not success.\n")
	b.WriteString("Browser capture: `" + bin + " review-package capture <http-url> --output .lola/review/new-capture.png --title <screen> --width 1440 --height 900` uses an already installed local Playwright/Chromium in a fresh browser context. Add --selector for one element; the JSON output is a manifest screen entry. It never overwrites evidence and does not attest to a commit. At completion, `" + bin + " review-package complete <manifest.json>` publishes final material and reports phase done for an ordinary session; --app member publishes only that stack member without marking the shared task done. Neither claims approval, successful verification, or merge authority.\n")
	b.WriteString("Live pages: when the project has dev_commands, run the dev server through lola (`" + bin + " dev start` prints its addresses; `dev status` / `dev stop` manage it) and check your work there, not in a private process. In a sandboxed session ($LOLA_SANDBOX is set) `dev start` does not start anything: it asks the human, who starts it from the dashboard on the host. Review pages are ALWAYS host pages started that way; never point a page at a server you run inside the container (it will not open). `dev status` and `dev stop` do not work in a sandbox: ask the human for the dev address (and to stop or restart the server), then use that address in the manifest. If its fixed ports keep it from running beside another server, ask the human with `" + bin + " report ports \"<why>\"` and do not edit port settings yourself.\n")
	b.WriteString("For local tests that need an account on a Mac host, use `" + bin + " dev login list`, then `" + bin + " dev login run NAME -- your-test-command`. For stacks add --app MEMBER before the profile name (or after list). The test process reads LOLA_TEST_USERNAME and LOLA_TEST_PASSWORD from its environment. Keep their values out of commands, output and review material.\n")
	b.WriteString("Prepared tabs: the reviewer should land on the exact spot to judge, already scrolled and outlined, not hunt for it. List up to 6 `pages` in the manifest, one per area (the same url twice is fine for two areas of one page): `{\"title\":\"Checkout total\",\"url\":\"http://localhost:PORT/cart\",\"caption\":\"what to judge here\",\"device\":\"mobile\",\"waitFor\":\".cart-total\",\"marks\":[{\"selector\":\".cart-total\",\"label\":\"Total wrong before\"},{\"text\":\"Place order\"}]}`. `marks` (up to 4; a CSS `selector` or visible `text`, plus a `label`) are outlined with their label and the first one found is scrolled to the middle; `waitFor` is a selector to wait for first; `scrollY` is only a fallback; `device` is mobile|tablet|desktop. `steps` (up to 12, run in order BEFORE the marks) get the page into a state: `{\"do\":\"fill\",\"selector\":\"#email\",\"value\":\"dev@shop.test\"}` (or \"text\": the field's label or placeholder), `{\"do\":\"click\",\"text\":\"Sign in\"}`, `{\"do\":\"press\",\"key\":\"Enter\"}`, `{\"do\":\"wait\",\"selector\":\".dashboard\"}` (or \"ms\":500) and `{\"do\":\"goto\",\"path\":\"/cart\"}` (a path on the same origin). Converting a capture into a live page: copy ALL of its preparation (`device`, `waitFor`, `scrollY`, `marks` AND `steps`) so the tab does what the screenshot did. A login that redirects is fine: the flow resumes on the next page. Steps run ONLY on a local address (localhost, *.test, loopback or private-network IPs), and the manifest is retained and shown, so use a throwaway seeded dev login, never a real credential. All of it is declarative data, never code. Only a path on this session's own dev servers opens, in lola's embedded preview.\n")
	b.WriteString("Screenshots of the same view: `" + bin + " review-package capture <url> --output .lola/review/x.png --title <t> --device mobile --wait-for .cart-total --mark 'Total wrong before => .cart-total' --mark 'text:Place order'` (plus `--step 'fill #email = dev@shop.test' --step 'click text:Sign in' --step 'goto /cart'` under the same local-address rule; the printed entry keeps the URL the steps START on) runs the SAME preparation, so the picture is what the reviewer will see. A mark it cannot find fails the capture (nothing saved): fix the selector rather than shipping a shot that does not show what you claim. Its printed JSON is a manifest screen entry; keep the entire printed screen entry and copy its full preparation, including login steps, into the matching `pages` entry. For gated pages, verify from a signed-out browser using a throwaway dev account and mark the exact element to review. Screenshots and live pages appear in the review carousel. Screenshots stay the evidence; pages let the reviewer look for themselves.\n")
	b.WriteString("Report on meaningful changes only — a new plan, a finished item, a phase change, a check result, a blocker. Not every step. `" + bin + " report --help` lists every verb. Being blocked on a decision only a human can make is worth reporting even mid-turn.\n")
	// The claim audit (internal/claimaudit) reads the transcript for the run
	// behind a `check … pass`; saying so up front is what makes an honest agent
	// run the suite in a shape whose exit status is its own.
	b.WriteString("\nA `check … pass` is compared with the commands you actually ran: report one only after running that check, and run it unpiped (`go test ./...`, not `go test ./... | tail`) so its exit status is visible. A claim with no matching run is flagged to the humans.\n")
	return n.withSSHBriefing(project, n.withTalkBriefing([]byte(b.String())))
}

// withPlanBriefing appends the plan-approval section for a project with
// require_plan: plan first, submit, stop, wait. For claude the PreToolUse hook
// enforces it (file edits are denied until approval); for codex/opencode this
// section IS the gate, which is why it is explicit about what not to do.
func (n *Native) withPlanBriefing(prompt []byte) []byte {
	bin := "lola"
	if n.LolaBin != "" {
		bin = shQuote(n.LolaBin)
	}
	var b strings.Builder
	b.Write(prompt)
	if len(prompt) > 0 && prompt[len(prompt)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString("\n## Plan approval (required before coding)\n\n")
	b.WriteString("This project requires a human to approve your plan BEFORE you change anything. Until you are told it is approved:\n\n")
	b.WriteString("- Work read-only: read the issue, explore the code, run read-only commands. Do not edit, create or delete files, and do not commit.\n")
	b.WriteString("- Write a concise implementation plan in Markdown: the approach, the files you expect to touch, risks, and how you will test it.\n")
	b.WriteString("- Submit it, then END YOUR TURN and wait:\n\n")
	b.WriteString("```sh\n")
	b.WriteString(bin + " plan-gate submit <<'EOF'\n## Approach\n...\nEOF\n")
	b.WriteString("```\n\n")
	b.WriteString("You will receive a message when the plan is approved (then implement it) or with the reviewer's feedback (then revise and submit again). File-edit tools are blocked while the plan is pending.\n")
	return []byte(b.String())
}

// A launch can fail because its deadline elapsed. Give rollback its own bounded
// budget so the dirty check and removal can still finish.
func rollbackContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
}

func (n *Native) rollbackWorktree(ctx context.Context, p config.Project, dir, branch string) error {
	ctx, cancel := rollbackContext(ctx)
	defer cancel()
	return n.WT.Remove(ctx, p, dir, branch, false)
}

// A failed new-session may have created a pane. Verify that it is gone before
// giving rollback a fresh budget to remove the checkout beneath it.
func (n *Native) stopFailedLaunch(ctx context.Context, id string) error {
	ctx, cancel := rollbackContext(ctx)
	defer cancel()
	if n.Tmux.Has(ctx, id) {
		return n.Tmux.KillSession(ctx, id)
	}
	names, err := n.Tmux.ListSessions(ctx)
	if err != nil {
		return err
	}
	for _, pane := range names {
		if pane.Name == id {
			return n.Tmux.KillSession(ctx, id)
		}
	}
	return nil
}

// rollback undoes a partially spawned session after step failed with cause:
// remove the worktree and its freshly created branch with force=false, so
// uncommitted artifacts refuse with worktree.ErrDirty and stay on disk for
// inspection. The returned error always wraps cause and states what, if
// anything, was left behind.
func (n *Native) rollback(ctx context.Context, p config.Project, id, dir, branch, step string, cause error) error {
	n.releasePorts(id) // nothing runs in this worktree any more
	if rmErr := n.rollbackWorktree(ctx, p, dir, branch); rmErr != nil {
		return fmt.Errorf("runtime: spawn %s: %s: %w (rollback failed: %v; worktree kept at %s)", id, step, cause, rmErr, dir)
	}
	n.untrustAgentDir(id, dir)
	return fmt.Errorf("runtime: spawn %s: %s: %w (worktree rolled back)", id, step, cause)
}

// Adopt is the restart-recovery scan (PLAN P2.15): it pairs live "lola-*"
// tmux sessions with worktree directories under WT.Root across all configured
// projects and reports one session.Session per finding:
//
//	tmux alive + worktree present  → AgentWorking (re-adopt)
//	worktree without tmux          → AgentDead (cleanup candidate)
//	tmux without worktree          → AgentOrphaned (kill candidate)
//
// Adopt observes and reports only — it never kills sessions or removes
// worktrees; acting on dead/orphaned candidates is the daemon's decision.
// Branch is not recoverable from observation and is left empty; the caller's
// store merge preserves any previously persisted value. Issue identifiers are
// recovered from the session name (upper-cased, since SessionID lower-cases
// them and Linear identifiers are upper-case).
func (n *Native) Adopt(ctx context.Context) ([]session.Session, error) {
	tmuxSessions, err := n.Tmux.ListSessions(ctx)
	if err != nil {
		return nil, fmt.Errorf("runtime: adopt: %w", err)
	}
	live := map[string]bool{}
	for _, ts := range tmuxSessions {
		if session.IsGoalSessionID(ts.Name) || strings.HasPrefix(ts.Name, "lola-local-") {
			continue
		} // goals and borrowed directories are adopted from their persisted records
		if strings.HasPrefix(ts.Name, sessionPrefix) {
			live[ts.Name] = true
		}
	}

	// Shell TABS ("<sessionID>-shell-N", opened by the TUI's / the app's
	// embedded terminal next to an agent pane) are auxiliary tmux sessions of a
	// PARENT session, not sessions of their own — adopting an unpaired one
	// would report a phantom "orphaned" row per open tab after every daemon
	// restart. They never pair (no worktree carries the -shell-N suffix), so
	// dropping them from the orphan scan loses nothing.
	for name := range live {
		// Dev tabs ("<sessionID>-dev-N", a project's dev_commands running beside
		// the agent) are auxiliary for the same reason, and they outlive their
		// command (remain-on-exit keeps a crashed `npm run dev` readable), so an
		// unpaired one is exactly what adoption would otherwise call an orphan.
		// An ssh terminal ("<sessionID>-ssh-N") too, and the human's terminal
		// deliberately outlives a dead agent, so its parent need only be RECORDED.
		if shellTabRe.MatchString(name) || devtab.Is(name) || n.isSSHTab(name, live) {
			delete(live, name)
			continue
		}
		// A review pane is dropped only when its PARENT session is live beside
		// it. The suffix alone is not proof: a manual `lola open` session on a
		// branch that happens to end in "-review" would otherwise vanish from
		// adoption entirely.
		if parent, ok := reviewPaneParent(name); ok && live[parent] {
			delete(live, name)
		}
	}

	out := []session.Session{}
	paired := map[string]bool{}
	for _, p := range n.Cfg.Projects {
		if p.IsStack() {
			for _, s := range n.adoptStack(p, live) {
				if live[s.ID] {
					paired[s.ID] = true
				}
				out = append(out, s)
			}
			continue
		}
		// A member can still have standalone worktrees from before it joined
		// a stack. Scan its old root too; stack worktrees live elsewhere.
		dirs, err := n.WT.List(ctx, p)
		if err != nil {
			return nil, fmt.Errorf("runtime: adopt: project %s: %w", p.Name, err)
		}
		for _, dir := range dirs {
			id := filepath.Base(dir)
			if !strings.HasPrefix(id, sessionPrefix) {
				continue // not ours; leave foreign dirs alone
			}
			a := state.AgentDead
			if live[id] {
				a = state.AgentWorking
				paired[id] = true
			}
			// A manually-opened shell has no coding agent: recover it as such from
			// its ID shape (backstop for a lost store record) so a live one comes
			// back as "shell" and the daemon keeps it out of the control loop.
			manual := isManualSessionID(id, p.Name)
			if manual && a == state.AgentWorking {
				a = state.AgentShell
			}
			out = append(out, withAgentState(session.Session{
				ID:        id,
				Source:    "native",
				Manual:    manual,
				Agentless: manual, // a manual (`lola open`) shell has no coding agent
				Project:   p.Name,
				Issue:     issueFromSessionID(id, p.Name),
				Repo:      p.Repo,
				TmuxName:  id,
			}, a))
		}
	}

	for name := range live {
		if paired[name] {
			continue
		}
		project := n.projectForSessionName(name)
		manual := isManualSessionID(name, project)
		out = append(out, withAgentState(session.Session{
			ID:        name,
			Source:    "native",
			Manual:    manual,
			Agentless: manual, // a manual (`lola open`) shell has no coding agent
			Project:   project,
			Issue:     issueFromSessionID(name, project),
			TmuxName:  name,
		}, state.AgentOrphaned))
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	// Re-apply the chrome to every session that survived the restart. Spawn and
	// Revive were the only places that configured it, so a [tmux] change — say
	// turning status_bar off — reached NEW sessions only, and a long-running one
	// kept whatever it was born with until it was killed and respawned. Adoption
	// is the one moment the daemon has the fresh config and the live session list
	// side by side, so it is where the two get reconciled.
	//
	// Best-effort and non-fatal, exactly as in Spawn: this is cosmetics, and a
	// tmux hiccup must never turn a successful adoption into a lost session. Only
	// sessions with a LIVE pane are touched — a dead row has no tmux session to
	// configure and would just log a failure per restart. An ORPHANED row does
	// have one (it is a live pane with no worktree, see the pairing loop above),
	// so it is configured like any other.
	//
	// The whole loop shares ONE deadline. Adoption previously ran a single
	// list-sessions; this adds up to three execs per live session (and up to five
	// with status_bar on), and internal/tmux's run() inherits its caller's context
	// with no deadline of its own. Adopt runs before the daemon's waitgroup exists
	// so it cannot hang graceful shutdown — but a wedged tmux would block STARTUP
	// indefinitely, which is the same failure wearing a different hat.
	cctx, cancel := context.WithTimeout(ctx, adoptChromeTimeout)
	defer cancel()
	for _, s := range out {
		if !live[s.TmuxName] {
			continue
		}
		// Label with the same value the spawning path used: the issue for an agent
		// session, the branch for an agentless (`lola open`) shell — whose Issue is
		// empty, so passing it unconditionally silently downgraded those bars to a
		// bare "LOLA" on every restart.
		label := s.Issue
		if label == "" {
			label = s.Branch
		}
		if err := n.Tmux.ConfigureSession(cctx, s.TmuxName, n.Cfg.SessionChrome(label)); err != nil && n.Logf != nil {
			n.Logf("session %s: status-bar styling failed on adopt (cosmetic, session is up): %v", s.TmuxName, err)
		}
	}
	return out, nil
}

// Kill terminates the session. Ordering is deliberate: the tmux sessions are
// killed FIRST (a session that is already gone is not an error), so the agent
// is always stopped even if the subsequent worktree removal refuses — a dirty
// worktree then survives with its agent already down. Only when removeWorktree
// is set does worktree removal follow, with the given force: force=false
// refuses a dirty worktree with worktree.ErrDirty (which propagates for the
// caller to surface as "worktree dirty, kept at <dir>"), force=true removes it
// regardless. Callers invoke Kill for merged or explicitly killed sessions.
//
// "The tmux sessions" is plural on purpose: a session's embedded shell tabs
// (`<id>-shell-N`) and its visible review pane (`<id>-review`) are SEPARATE
// tmux sessions on lola's server, so killing only the agent left them running
// against a worktree that was about to be deleted — a merged session's tabs
// lingered until the next daemon restart dropped them.
//
// A missing worktree directory no longer ends the teardown early: the branch
// deletion still runs, because a session whose checkout is already gone (the
// operator removed it, or an earlier cleanup got half-way) otherwise left its
// local branch behind forever.
func (n *Native) Kill(ctx context.Context, s session.Session, removeWorktree, force bool) error {
	if s.GoalManaged() {
		return n.StopGoal(ctx, s)
	}
	name := s.TmuxName
	if name == "" {
		name = s.ID
	}
	if n.Tmux.Has(ctx, name) {
		// The agent session goes down with its whole TREE, for the same reason
		// the aux sessions below do — and one more. A coding agent starts
		// servers of its own while it works (`php artisan serve` to look at the
		// page it just changed), and Claude Code puts every command its Bash
		// tool runs in its OWN process group, so those children survive both a
		// kill-session and a kill of the pane's group. They then hold their port
		// forever, pointed at a worktree this call is about to delete.
		if err := n.Tmux.KillSessionTree(ctx, name); err != nil {
			return fmt.Errorf("runtime: kill %s: %w", s.ID, err)
		}
	}
	n.killAuxSessions(ctx, s.ID)
	if name != s.ID {
		n.killAuxSessions(ctx, name)
	}
	// A sandboxed agent's container does not stop with its pane: the pane ran
	// the docker CLI, and a TTY container ignores its client going away.
	// Best-effort like the aux sweep — the container is --rm and named after
	// the session, so the next launch's `docker rm -f` clears a straggler.
	if s.Sandbox != "" || s.AgentTabParent == "" && n.sandboxProject(s.Project) != nil {
		if err := n.removeContainer(ctx, s.ID); err != nil {
			if s.AgentTabParent != "" && s.Sandbox != "" {
				return fmt.Errorf("stop agent tab container before releasing its checkout: %w", err)
			}
			n.logf("session %s: removing its sandbox container failed: %v", s.ID, err)
		}
	}
	if removeWorktree {
		// After the worktree is gone (deferred): a kept, dirty one keeps it.
		defer n.pruneSandboxState(s)
	}
	if s.Kind == session.KindLocal {
		if removeWorktree {
			if s.Location == LocationSSH {
				n.untrustAgentDir(s.ID, s.Worktree)
			}
			if s.Location == LocationAgentTab {
				n.untrustAgentDir(s.ID, s.AgentCWD)
			}
			if err := RemoveLocalArtifacts(s.ID); err != nil {
				return err
			}
			n.releasePorts(s.ID)
		}
		return nil
	}
	if !removeWorktree {
		return nil
	}
	if s.Stack {
		return n.killStack(ctx, s, force)
	}
	p := n.Cfg.ProjectByName(s.Project)
	if p == nil {
		return fmt.Errorf("runtime: kill %s: unknown project %q, cannot remove worktree", s.ID, s.Project)
	}
	// Only lola-owned branches are deleted on teardown (see Session.OwnsBranch): a
	// linear dispatch's branch and a manual new-branch worktree's branch. A pr
	// session (`lola open` / the PR picker) is a DETACHED checkout whose recorded
	// Branch is the UPSTREAM branch/PR label — pass "" so nothing deletes it
	// (both Remove and DeleteBranch no-op on "").
	branch := s.Branch
	if !s.OwnsBranch() {
		branch = ""
	}
	dir := filepath.Join(n.WT.Root, p.Name, s.ID)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		n.releasePorts(s.ID)
		n.untrustAgentDir(s.ID, dir)
		// Directory already gone: there is no checkout left to dirty-check or to
		// hand to `git worktree remove`, but the branch it was checked out on may
		// still exist. Prune the stale worktree registration and delete the branch
		// so teardown is complete either way.
		if err := n.WT.DeleteBranch(ctx, *p, branch); err != nil {
			return fmt.Errorf("runtime: kill %s: %w", s.ID, err)
		}
		if branch != "" && n.Logf != nil {
			n.Logf("session %s: worktree already gone; deleted local branch %s", s.ID, branch)
		}
		n.pruneCheckpoints(ctx, p.Path, s.ID)
		return nil
	}
	// pre_remove runs only for a worktree that is about to GO: a dirty one is
	// kept (Remove refuses it below), and whatever post_create set up for it —
	// its database above all — is part of the work being kept. An unanswerable
	// dirty check skips the hook too; Remove then decides on its own.
	//
	// Once the hook has run on a worktree verified CLEAN, removal is forced: the
	// agent and every tab are already down, so anything dirty now is the hook's
	// own output (a dump, a log). Refusing it there would keep a worktree whose
	// database the hook just dropped — a half-cleaned session retried forever.
	//
	// A SANDBOXED session skips it: the hook is a HOST shell in a worktree the
	// agent could write, so whatever it runs (artisan, npm scripts, a Makefile)
	// may be the agent's code — a sandbox escape on every merged cleanup.
	removeForce := force
	sandboxed := s.Sandbox != "" || n.sandboxProject(s.Project) != nil
	if len(p.PreRemove) > 0 && sandboxed {
		n.logf("session %s: pre_remove skipped: sandboxed worktree (host commands there would run agent-writable code)", s.ID)
	} else if len(p.PreRemove) > 0 {
		if force {
			n.runPreRemove(ctx, *p, s, dir)
		} else if dirty, derr := n.WT.Dirty(ctx, dir); derr == nil && !dirty {
			n.runPreRemove(ctx, *p, s, dir)
			removeForce = true
		}
	}
	if err := n.WT.Remove(ctx, *p, dir, branch, removeForce); err != nil {
		return fmt.Errorf("runtime: kill %s: %w", s.ID, err)
	}
	n.releasePorts(s.ID)
	n.untrustAgentDir(s.ID, dir)
	gitguard.Clear(dir)
	// The checkpoints go with the worktree they snapshot. A DIRTY worktree that
	// Remove kept returned above, and keeps them: the work is still there to
	// roll back. The shared context folder is deliberately NOT removed — it
	// exists to outlive this session.
	n.pruneCheckpoints(ctx, p.Path, s.ID)
	return nil
}

// killAuxSessions kills every auxiliary tmux session belonging to parent — its
// `-shell-N` tabs, its `-review` pane and its `-dev-N` tabs (a killed session
// must not leave a dev server bound to a port). It is BEST-EFFORT by design: these are
// display surfaces, so a tmux hiccup here must never fail a teardown that has
// already stopped the agent (the caller would otherwise retry the whole cleanup
// forever over a stuck shell tab). A missing tmux, or no aux sessions at all,
// is silently nothing to do.
func (n *Native) killAuxSessions(ctx context.Context, parent string) {
	if parent == "" {
		return
	}
	sessions, err := n.Tmux.ListSessions(ctx)
	if err != nil {
		if n.Logf != nil {
			n.Logf("session %s: could not list tmux sessions to drop its shell/review tabs: %v", parent, err)
		}
		return
	}
	for _, sess := range sessions {
		if !isAuxOf(parent, sess.Name) {
			continue
		}
		// Every aux session goes down with its whole process GROUP, not just its
		// pane process. A plain kill-session only hangs the pane up (SIGHUP),
		// and anything that ignores it — a dev tab's `php artisan serve`, a
		// server someone started by hand in a shell tab — survives as an orphan
		// of pid 1, still holding its port and still pointed at a worktree that
		// is about to be deleted. These sessions are being destroyed anyway, so
		// there is nothing here worth preserving from the signal.
		if err := n.Tmux.KillSessionTree(ctx, sess.Name); err != nil && n.Logf != nil {
			n.Logf("session %s: could not kill auxiliary tmux session %s: %v", parent, sess.Name, err)
		}
	}
}

// auxSuffixRe matches what a session name may carry BEYOND its parent's name to
// still be that parent's auxiliary session. It is anchored at both ends
// deliberately: "lola-fe-42" is a prefix of "lola-fe-420-shell-1", whose
// remainder ("0-shell-1") ends in a shell-tab suffix and would otherwise make
// one session's teardown kill an unrelated live session's tab. Keep it in step
// with internal/devtab (dev tabs), internal/sshtab (ssh terminals) and
// reviewPaneSuffix.
// A stack app's review pane carries its lane first ("~<app>-review").
var auxSuffixRe = regexp.MustCompile(`^(?:-shell-\d+|-review|-dev-\d+|-ssh-\d+|~[A-Za-z0-9][A-Za-z0-9._-]*-review)$`)

// isAuxOf reports whether name is an auxiliary session of parent.
func isAuxOf(parent, name string) bool {
	rest, ok := strings.CutPrefix(name, parent)
	return ok && auxSuffixRe.MatchString(rest)
}

// Alive reports whether the session's tmux session still exists.
func (n *Native) Alive(ctx context.Context, s session.Session) bool {
	name := s.TmuxName
	if name == "" {
		name = s.ID
	}
	return n.Tmux.Has(ctx, name)
}

// Revive re-creates the tmux agent session for a session whose pane died but
// whose worktree survives (dead sessions keep their worktree for inspection).
// It reuses the existing worktree, prompt and env, refreshes Claude's managed
// settings and context link, and relaunches the agent in
// place: when the agent is Claude and it wrote a transcript before dying, or
// opencode/Codex and it saved a session, the pane comes back in resume mode and
// resumes the prior conversation (launchCommand resume=true); otherwise it
// launches fresh on the same worktree — the case for a session that died so
// fast it never recorded anything (an empty --continue would just error and
// re-kill the pane).
//
// The caller (daemon.handleRevive) is responsible for the checks Revive does
// not do: that the session is not already alive, and re-establishing the
// dispatch guards so the revived session is not duplicated. Revive itself only
// needs the worktree to still be there.
func (n *Native) Revive(ctx context.Context, s session.Session) (session.Session, error) {
	return n.revive(ctx, s, false)
}

// revive is Revive; fresh launches the agent anew with the standard first
// prompt instead of resuming (Relogin). A sandboxed session's credentials are
// refreshed either way, so a login made after the spawn reaches the agent.
func (n *Native) revive(ctx context.Context, s session.Session, fresh bool) (session.Session, error) {
	if s.WithoutLinear {
		n = n.withoutLinear()
	}
	if s.GoalManaged() {
		return s, errors.New("goal workers resume through a newly reserved attempt")
	}
	if s.Kind == session.KindLocal {
		return n.reviveLocal(ctx, s)
	}
	id := s.ID
	dir := filepath.Join(n.WT.Root, s.Project, id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return session.Session{}, fmt.Errorf("runtime: revive %s: worktree %s is gone — let the issue re-dispatch instead", id, dir)
	}
	if s.IsAgentless() {
		if err := n.Tmux.NewSession(ctx, id, dir, n.shellCommand()); err != nil {
			return session.Session{}, err
		}
		s.SetAgentState(state.AgentShell, "", time.Now())
		s.TmuxName = id
		return s, nil
	}
	kind := agent.Parse(s.Agent)
	if kind == agent.Claude {
		ctxDir := n.setupContext(dir, s.Project, ContextKey(s))
		if err := n.writeAgentArtifacts(dir, kind, ctxDir); err != nil {
			return session.Session{}, fmt.Errorf("runtime: revive %s: write agent artifacts: %w", id, err)
		}
	}
	resume := (kind == agent.Claude && claudeHasTranscript(dir)) ||
		(kind == agent.OpenCode && opencodeHasSession(ctx, dir))
	if kind == agent.Codex && n.sandboxProject(s.Project) != nil {
		// The container's CODEX_HOME lives in the worktree (sandboxEnv); the
		// env file already says so and must not be pointed at the host's.
		resume = codexHasSession(ctx, n.agentStateDir(id, dir, agent.Codex), dir)
	} else if kind == agent.Codex {
		home := userCodexHome()
		if p := n.Cfg.ProjectByName(s.Project); p != nil && p.Env["CODEX_HOME"] != "" {
			home = p.Env["CODEX_HOME"]
		}
		home, err := reviveCodexHome(ctx, dir, home)
		if err != nil {
			return session.Session{}, fmt.Errorf("runtime: revive %s: codex environment: %w", id, err)
		}
		resume = codexHasSession(ctx, home, dir)
	}
	if fresh {
		resume = false
	}
	if n.sandboxProject(s.Project) != nil {
		if err := n.refreshSandboxCredentials(id, dir, kind); err != nil {
			return session.Session{}, fmt.Errorf("runtime: revive %s: refresh credentials: %w", id, err)
		}
	}
	if err := n.prepareSandbox(ctx, s.Project, n.sandboxProject(s.Project) != nil); err != nil {
		return session.Session{}, fmt.Errorf("runtime: revive %s: %w", id, err)
	}
	n.trustAgentDir(s.Project, id, dir, kind)
	if err := n.Tmux.NewSession(ctx, id, dir, n.launchLine(s.Project, id, kind, defaultLaunchPrompt(id), s.Model, resume)); err != nil {
		return session.Session{}, fmt.Errorf("runtime: revive %s: %w", id, err)
	}
	// Best-effort chrome, exactly as Spawn: a styling hiccup never loses the
	// revived session.
	if err := n.Tmux.ConfigureSession(ctx, id, n.Cfg.SessionChrome(s.Issue)); err != nil && n.Logf != nil {
		n.Logf("session %s: status-bar styling failed (cosmetic, session is up): %v", id, err)
	}
	revived := s
	n.syncSandboxRecord(ctx, &revived)
	// SetAgentState stamps LastActivityAt on the working entry, so the freshly
	// relaunched pane gets the full anti-false-working grace window instead of
	// inheriting the pre-death activity anchor (which was already stale and
	// used to downgrade a just-revived session to idle on the next cycle).
	revived.SetAgentState(state.AgentWorking, "", time.Now())
	revived.TmuxName = id
	return revived, nil
}

// claudeHasTranscript reports whether Claude Code has a saved conversation for
// the worktree at dir — i.e. whether `claude --continue` has anything to resume.
// Claude stores transcripts under ~/.claude/projects/<escaped-cwd>/<uuid>.jsonl,
// escaping the worktree path into the project-dir name; rather than reproduce
// that escaping exactly, we match on the worktree's basename (the session ID),
// which contains no path separator and so survives escaping verbatim as a
// stable, near-unique substring of the project-dir name. Best-effort: any error
// resolving home means "no transcript", so Revive launches fresh.
func claudeHasTranscript(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*"+filepath.Base(dir)+"*", "*.jsonl"))
	return len(matches) > 0
}

// opencodeHasSession reports whether opencode has a saved session for the
// worktree at dir — i.e. whether `opencode --continue` has anything to resume.
// The gate exists because `--continue` with no prior session is not graceful
// (it hung the TUI upstream, anomalyco/opencode#23437, later made a clean
// error-exit), so Revive must know a session exists before passing it.
// opencode has used TWO storage generations, and either may hold the session:
//
//   - Legacy (pre-SQLite): sessions live under
//     <data-root>/opencode/project/<encoded-dir>/storage/session/info/ses_*.json,
//     where <encoded-dir> is the worktree's absolute path with the leading "/"
//     stripped and the remaining "/" replaced by "-".
//   - Current (SQLite): sessions live in <data-root>/opencode/opencode.db,
//     table `session`, column `directory` holding the worktree path verbatim.
//     Only ROOT sessions count (`parent_id IS NULL`) — that mirrors what
//     `--continue` actually picks (the most recent root session; child/subagent
//     sessions don't).
//
// `--continue` resumes the last session of the CURRENT directory, and each lola
// session owns its worktree, so that resolves to the right conversation. The
// data root is $XDG_DATA_HOME (read at call time) or ~/.local/share. Best-effort
// and fail-closed: an unresolvable data root, a glob error, a missing sqlite3,
// a locked db or any query failure means "no session", so Revive launches fresh.
func opencodeHasSession(ctx context.Context, dir string) bool {
	root := opencodeDataRoot()
	if root == "" {
		return false
	}
	// Legacy generation.
	encoded := strings.ReplaceAll(strings.TrimPrefix(dir, "/"), "/", "-")
	matches, _ := filepath.Glob(filepath.Join(root, "opencode", "project", encoded, "storage", "session", "info", "ses_*.json"))
	if len(matches) > 0 {
		return true
	}
	// Current generation: the SQLite store, when it exists.
	db := filepath.Join(root, "opencode", "opencode.db")
	if fi, err := os.Stat(db); err != nil || fi.IsDir() {
		return false
	}
	return opencodeSessionInDB(ctx, db, dir)
}

// opencodeDataRoot resolves opencode's data directory: $XDG_DATA_HOME when set
// (read at call time so tests can override it), else ~/.local/share. Returns ""
// when neither resolves, which callers treat as "no session".
func opencodeDataRoot() string {
	if root := os.Getenv("XDG_DATA_HOME"); root != "" {
		return root
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share")
}

// opencodeSessionInDB reports whether opencode's SQLite session store at db
// holds a root session for dir. Seam: overridden in tests; the default shells
// the sqlite3 CLI (ships with macOS), bounded and fail-closed — a missing
// binary, a locked db, a timeout or a schema mismatch all answer false.
var opencodeSessionInDB = func(ctx context.Context, db, dir string) bool {
	qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// SQLite string-literal escaping: double the single quotes.
	esc := strings.ReplaceAll(dir, "'", "''")
	query := "SELECT 1 FROM session WHERE directory = '" + esc + "' AND parent_id IS NULL LIMIT 1;"
	out, err := exec.CommandContext(qctx, "sqlite3", db, query).Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "1"
}

// issueFromSessionID recovers the Linear identifier from a session ID built
// by SessionID for the given project (retry suffixes like "-r2" are
// stripped), or "" when the ID has another shape.
func issueFromSessionID(id, project string) string {
	rest, ok := strings.CutPrefix(id, sessionPrefix+project+"-")
	if !ok || project == "" || rest == "" {
		return ""
	}
	if strings.HasPrefix(rest, manualInfix) {
		return "" // a manual (`lola open`) session has no Linear issue
	}
	rest = attemptSuffixRe.ReplaceAllString(rest, "")
	rest = bestOfSuffixRe.ReplaceAllString(rest, "")
	if rest == "" {
		return ""
	}
	return strings.ToUpper(rest)
}

// isManualSessionID reports whether id is a manual (`lola open`) session ID for
// the given project — i.e. "lola-<project>-open-…". project may be "" (a
// tmux-only session whose project could not be resolved), in which case no ID
// matches and the session is treated as non-manual.
func isManualSessionID(id, project string) bool {
	if project == "" {
		return false
	}
	rest, ok := strings.CutPrefix(id, sessionPrefix+project+"-")
	return ok && strings.HasPrefix(rest, manualInfix)
}

// projectForSessionName finds the configured project a tmux-only session name
// belongs to by prefix match; the longest matching project name wins (project
// names may themselves contain '-'). Returns "" when nothing matches.
func (n *Native) projectForSessionName(name string) string {
	best := ""
	for _, p := range n.Cfg.Projects {
		if strings.HasPrefix(name, sessionPrefix+p.Name+"-") && len(p.Name) > len(best) {
			best = p.Name
		}
	}
	return best
}

// excludeLolaDir appends ".lola/" to the git info/exclude that governs the
// worktree at dir (see excludeGitPattern). Kept as a named helper because the
// .lola/ exclusion is unconditional for every session, whereas .opencode/ is
// added only for opencode sessions.
func excludeLolaDir(dir string) error {
	return excludeGitPattern(dir, lolaDir+"/")
}

// excludeGitPattern appends pattern to the git info/exclude that governs the
// worktree at dir, keeping runtime files out of git status without touching
// the repository's tracked .gitignore. In a linked worktree, <dir>/.git is a
// file ("gitdir: <path>") and info/ is shared, so the pattern lands in the
// common git dir's info/exclude (resolved via the gitdir's commondir file) —
// exactly the file git reads. Idempotent: an existing identical line is left
// alone.
func excludeGitPattern(dir, pattern string) error {
	gitPath := filepath.Join(dir, ".git")
	fi, err := os.Stat(gitPath)
	if err != nil {
		return fmt.Errorf("locate git dir for %s: %w", dir, err)
	}

	gitDir := gitPath
	if !fi.IsDir() {
		data, err := os.ReadFile(gitPath)
		if err != nil {
			return err
		}
		target := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(data)), "gitdir:"))
		if target == "" {
			return fmt.Errorf("%s: not a gitdir pointer", gitPath)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(dir, target)
		}
		gitDir = filepath.Clean(target)
		// info/ is shared between worktrees: resolve the common dir.
		if b, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
			common := strings.TrimSpace(string(b))
			if !filepath.IsAbs(common) {
				common = filepath.Join(gitDir, common)
			}
			gitDir = filepath.Clean(common)
		}
	}

	infoDir := filepath.Join(gitDir, "info")
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		return err
	}
	exclude := filepath.Join(infoDir, "exclude")
	existing, err := os.ReadFile(exclude)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == pattern {
			return nil // already excluded
		}
	}
	out := string(existing)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	out += pattern + "\n"
	return os.WriteFile(exclude, []byte(out), 0o644)
}

// safeWord matches strings that need no shell quoting.
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_%+=:,./@-]+$`)

// envNameRe matches a POSIX shell identifier — the only shape a project env
// key may take, since envFile emits each as the NAME on the left of a
// shell-sourced NAME=value assignment. config.Validate enforces this at load
// time; envFile re-checks as defense-in-depth (see envFile).
var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// shQuote single-quotes s for the shell that runs the tmux command line,
// unless it is already shell-safe (mirrors internal/hook's quoting so the
// generated command stays readable in `tmux ls`/ps output).
func shQuote(s string) string {
	if s != "" && safeWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (n *Native) withKnowledge(project, id string, prompt []byte) []byte {
	if n.KnowledgeBrief == nil {
		return prompt
	}
	return n.KnowledgeBrief(project, id, prompt)
}
