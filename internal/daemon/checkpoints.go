package daemon

// checkpoints.go is the daemon half of turn checkpoints (SUSHI-624): every time
// a coding agent's turn ends (the Stop hook) the session's whole worktree is
// snapshotted by internal/checkpoint onto a ref beside — never on — its branch,
// and a human can then read what any one turn changed (cmd=checkpointDiff), put
// the worktree back to a checkpoint (cmd=restoreCheckpoint) or start a second
// agent from one (cmd=forkCheckpoint). The point is that a bad turn costs a
// click, not a git session.
//
// Rules that hold it together:
//
//   - Recording runs OFF the hook's critical path. A hook is bounded at 2s and
//     always succeeds; a snapshot hashes every changed file, so it runs async on
//     the conn drain group (graceful shutdown waits for it, a draining daemon
//     skips it — the next turn records the state anyway).
//   - Recording never touches the real index or any branch (see the checkpoint
//     package), so it is safe while the agent keeps going. RESTORING does write
//     both the index and the files, so it is refused while the agent is
//     mid-turn — reverting files under an agent that is editing them leaves
//     neither state.
//   - All checkpoint work on one session is serialized (ckptLock), so a record
//     fired by a Stop hook can never interleave with a restore.
//   - A restore records the CURRENT state first and says which checkpoint holds
//     it: restoring is itself one click to undo.
//   - The client names a checkpoint by its per-session sequence number only.
//     The daemon builds the ref from the session it already knows, so no
//     request can reach another session's refs or an arbitrary object.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/agent"
	"github.com/sushidev-team/lola/internal/checkpoint"
	"github.com/sushidev-team/lola/internal/gitguard"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
)

// checkpointStore is the daemon's seam over internal/checkpoint.
type checkpointStore interface {
	Record(ctx context.Context, dir, session, label string) (checkpoint.Checkpoint, bool, error)
	RecordAlways(ctx context.Context, dir, session, label string) (checkpoint.Checkpoint, error)
	List(ctx context.Context, dir, session string) ([]checkpoint.Checkpoint, error)
	Description(ctx context.Context, dir string, cp, prev checkpoint.Checkpoint) string
	Get(ctx context.Context, dir, session string, seq int) (cp, prev checkpoint.Checkpoint, err error)
	Restore(ctx context.Context, dir, session string, seq int) (checkpoint.Checkpoint, error)
}

var _ checkpointStore = checkpoint.Git{}

// checkpointTimeout bounds one checkpoint operation. Generous: a first snapshot
// of a large worktree hashes every untracked file.
const checkpointTimeout = 90 * time.Second

// Labels. "start" is the state before the first turn, so even turn 1 can be
// rolled back — the runtime records it before a new session's first launch
// (any agent kind), and a user_prompt records it when none exists yet;
// "turn N" is the state a turn ended in.
const (
	ckptLabelStart = runtime.BaselineLabel
	ckptLabelTurn  = "turn "
)

func (d *Daemon) ckptLock(id string) *sync.Mutex {
	id = session.BaseID(id) // a stack's lanes share their session's worktrees
	d.ckptMu.Lock()
	defer d.ckptMu.Unlock()
	if d.ckptLocks == nil {
		d.ckptLocks = map[string]*sync.Mutex{}
	}
	mu, ok := d.ckptLocks[id]
	if !ok {
		mu = &sync.Mutex{}
		d.ckptLocks[id] = mu
	}
	return mu
}

// sendGate is session id's send gate (see Daemon.sendGates). A stack app's
// lane ID resolves to its session's gate: the lanes share one agent pane.
func (d *Daemon) sendGate(id string) *sync.RWMutex {
	id = session.BaseID(id)
	d.ckptMu.Lock()
	defer d.ckptMu.Unlock()
	if d.sendGates == nil {
		d.sendGates = map[string]*sync.RWMutex{}
	}
	g, ok := d.sendGates[id]
	if !ok {
		g = &sync.RWMutex{}
		d.sendGates[id] = g
	}
	return g
}

// typeToAgent is the ONE way the daemon types into a session's agent pane: it
// waits out a restore of that session's worktree (sendGate), then sends with
// its own timeout — taken AFTER the wait, so a send queued behind a restore is
// delayed, never timed out and lost.
func (d *Daemon) typeToAgent(ctx context.Context, n typedNote, id, target, text string, timeout time.Duration) error {
	g := d.sendGate(id)
	g.Lock()
	defer g.Unlock()
	return d.typeToAgentLocked(ctx, n, target, text, timeout)
}

// typeToAgentLocked requires sendGate held through proof, claim and delivery. The
// note is required so the compiler enforces the rule that every path that types
// records what it typed: an agent must never visibly respond to something nobody
// can see. See typedNote.
func (d *Daemon) typeToAgentLocked(ctx context.Context, n typedNote, target, text string, timeout time.Duration) error {
	d.talk.waitAfterEsc(n.Session) // right after an Esc the first character is eaten
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d.talk.markOwnPrompt(n.Session, time.Now())
	if err := d.sendFor(n.Session)(sctx, target, text); err != nil {
		d.talk.unmarkOwnPrompt(n.Session)
		return err
	}
	d.clearDeferred(n.Session)
	d.noteTyped(n, text)
	return nil
}

// sendFor picks the transport for a session's agent, and puts the text the way that
// agent's composer needs it (agent.ComposerText). Only a kind whose paste timing was
// measured gets a paste, and one that mistakes typing for a paste gets nothing else. A
// test that wires one seam gets that seam.
func (d *Daemon) sendFor(id string) func(ctx context.Context, target, text string) error {
	s, ok := d.sessions.Get(id)
	if !ok {
		return d.sendKeys
	}
	k := agent.Parse(s.Agent)
	caps := agent.Caps(k)
	send := d.sendKeys
	switch {
	case caps.PasteOnly && d.sendKeysPasted != nil:
		send = d.sendKeysPasted
	case !caps.Paste && d.sendKeysTyped != nil:
		send = d.sendKeysTyped
	}
	return func(ctx context.Context, target, text string) error {
		return send(ctx, target, agent.ComposerText(k, text))
	}
}

// clearDeferred drops the note that a send is waiting: one just went.
func (d *Daemon) clearDeferred(id string) {
	d.sessions.Update(id, func(cur *session.Session) bool {
		if cur.AutomationDeferredReason == "" {
			return false
		}
		cur.AutomationDeferredReason = ""
		return true
	})
}

// recordCheckpointAsync records a checkpoint for a hook event without holding
// up the hook's reply. event is "stop" (a turn ended) or "user_prompt" (a turn
// starts — recorded only as the session's very first checkpoint: a FALLBACK
// baseline for a session launched before the runtime recorded one itself).
func (d *Daemon) recordCheckpointAsync(id, event string) {
	if id == "" || d.checkpoints == nil || !d.beginConnWork() {
		return
	}
	at := time.Now()
	go func() {
		defer d.connWg.Done()
		defer func() {
			if r := recover(); r != nil {
				d.logf("", "checkpoint: record panicked for %s: %v", id, r)
			}
		}()
		d.recordCheckpointAt(context.Background(), id, event, at)
	}()
}

// recordCheckpoint is the synchronous body of recordCheckpointAsync, stamped now.
func (d *Daemon) recordCheckpoint(ctx context.Context, id, event string) {
	d.recordCheckpointAt(ctx, id, event, time.Now())
}

// pokeDiff ticks diff:<id> for watchers. A poke is non-blocking and free when nothing is
// watched.
func (d *Daemon) pokeDiff(id, cause string) {
	if d.watch != nil {
		d.watch.PokeDiff(id, cause)
	}
}

// recordCheckpointAt takes at, the moment the hook arrived, for the receipt's place in the
// story. The snapshot and the diff can outlast the send a Stop hook flushes, and a receipt
// stamped when it was written would sort after the next message and close the wrong turn.
func (d *Daemon) recordCheckpointAt(ctx context.Context, id, event string, at time.Time) {
	s, ok := d.sessions.Get(id)
	if !ok || s.IsAgentless() || s.GoalManaged() {
		return
	}
	// A turn's end leaves a receipt whatever becomes of its checkpoint: with one it names
	// the number and the size, without one it is only the time. A human's Stop has its own
	// row, so it leaves none.
	receipt := protocol.SSHSystemEvent{Kind: protocol.SSHEventCheckpoint, Text: "Done"}
	if event == "stop" && !d.talk.takeSkipReceipt(id) {
		receipt.DurationMs = d.talk.turnSpan(id, at).Milliseconds()
		defer func() { d.emitSystem(timelineEvent{Session: id, At: at, Event: receipt}) }()
	}
	if s.Worktree == "" || s.Kind == session.KindLocal {
		return
	}
	if _, err := os.Stat(s.Worktree); err != nil {
		return
	}
	mu := d.ckptLock(id)
	mu.Lock()
	defer mu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()
	// The turn's snapshot is committed once this returns, whichever way it went.
	defer d.pokeDiff(id, protocol.DiffCauseCheckpoint)
	if s.Stack {
		d.stackRecordCheckpoint(cctx, s, event)
		if event == "stop" {
			d.stackReceipt(cctx, s, &receipt)
		}
		return
	}
	list, err := d.checkpoints.List(cctx, s.Worktree, id)
	if err != nil {
		d.logf("", "checkpoint: %s: %v", id, err)
		return
	}
	label := ckptLabelStart
	if event == "user_prompt" {
		if len(list) > 0 {
			return // only the baseline is taken at turn start
		}
	} else {
		turns := 0
		for _, c := range list {
			if strings.HasPrefix(c.Label, ckptLabelTurn) {
				turns++
			}
		}
		label = fmt.Sprintf("%s%d", ckptLabelTurn, turns+1)
	}
	cp, recorded, err := d.checkpoints.Record(cctx, s.Worktree, id, label)
	if err != nil {
		d.logf("", "checkpoint: %s: %v", id, err)
		return
	}
	if recorded {
		d.logf("", "checkpoint: %s #%d (%s)", id, cp.Seq, cp.Label)
		if event == "stop" {
			receipt.Seq = cp.Seq
			from := cp.Head
			if len(list) > 0 {
				from = newestCheckpoint(list).SHA
			}
			addStat(cctx, s.Worktree, from, cp.SHA, &receipt)
		}
	}
}

// stackReceipt sums a turn's changes over a stack's apps. Each records the same turn under
// the same number, so the number comes from any of them.
func (d *Daemon) stackReceipt(ctx context.Context, s session.Session, r *protocol.SSHSystemEvent) {
	for _, a := range presentApps(s) {
		list, err := d.checkpoints.List(ctx, a.Worktree, s.ID)
		if err != nil || len(list) == 0 {
			continue
		}
		cp := newestCheckpoint(list)
		r.Seq = cp.Seq
		rest := slices.DeleteFunc(slices.Clone(list), func(c checkpoint.Checkpoint) bool { return c.Seq == cp.Seq })
		from := cp.Head
		if len(rest) > 0 {
			from = newestCheckpoint(rest).SHA
		}
		addStat(ctx, a.Worktree, from, cp.SHA, r)
	}
}

func newestCheckpoint(list []checkpoint.Checkpoint) checkpoint.Checkpoint {
	return slices.MaxFunc(list, func(a, b checkpoint.Checkpoint) int { return a.Seq - b.Seq })
}

// addStat adds one diff to a receipt. A diff that cannot be read leaves the numbers alone,
// so a receipt says less rather than something wrong.
func addStat(ctx context.Context, dir, from, to string, r *protocol.SSHSystemEvent) {
	files, added, removed, err := gitShortStat(ctx, dir, from, to)
	if err != nil {
		return
	}
	r.Files += files
	r.Added += added
	r.Removed += removed
}

var (
	statFilesRe   = regexp.MustCompile(`(\d+) files? changed`)
	statAddedRe   = regexp.MustCompile(`(\d+) insertions?\(`)
	statRemovedRe = regexp.MustCompile(`(\d+) deletions?\(`)
)

// gitShortStat is one local diff between two snapshots. It goes through gitguard.Apply like
// every host git on a session worktree, because a sandboxed agent can rewrite that
// worktree's git metadata, and plain git would honour what it wrote.
func gitShortStat(ctx context.Context, dir, from, to string) (files, added, removed int, err error) {
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--shortstat", "--no-ext-diff", "--no-textconv", from, to, "--")
	cmd.Dir = dir
	gitguard.Apply(cmd)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, 0, err
	}
	num := func(re *regexp.Regexp) int {
		if m := re.FindSubmatch(out); m != nil {
			n, _ := strconv.Atoi(string(m[1]))
			return n
		}
		return 0
	}
	return num(statFilesRe), num(statAddedRe), num(statRemovedRe), nil
}

// checkpointSession resolves a request's session to one whose worktree is on
// disk — the precondition of every checkpoint command.
func (d *Daemon) checkpointSession(id string) (session.Session, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return session.Session{}, errors.New("session id required")
	}
	s, ok := d.sessions.Get(id)
	if !ok {
		return session.Session{}, fmt.Errorf("unknown session %s", id)
	}
	if s.Kind == session.KindLocal {
		return session.Session{}, errors.New("checkpoints require an isolated worktree")
	}
	if s.GoalManaged() {
		return session.Session{}, errors.New("goal workers use preserved attempts and verified integration receipts")
	}
	if s.Worktree == "" {
		return session.Session{}, fmt.Errorf("session %s has no worktree", id)
	}
	if _, err := os.Stat(s.Worktree); err != nil {
		return session.Session{}, fmt.Errorf("session %s: worktree is gone", id)
	}
	if d.checkpoints == nil {
		return session.Session{}, errors.New("checkpoints unavailable")
	}
	return s, nil
}

// midTurn reports whether s's agent is (or may be) editing its worktree right
// now — the state a restore must not run in.
func midTurn(s session.Session) bool {
	return s.AgentState == state.AgentWorking || s.AgentState == state.AgentStarting
}

// liveAgent reports whether s has an agent process that could still act on
// its worktree: anything but gone (dead / exited), a shell, or orphaned.
func liveAgent(s session.Session) bool {
	if s.IsAgentless() {
		return false
	}
	switch state.DisplayFor(s.AgentState) {
	case state.DisplayGone, state.DisplayShell, state.DisplayOrphaned:
		return false
	}
	return true
}

// handleCheckpoints serves cmd=checkpoints. Read-only.
func (d *Daemon) handleCheckpoints(ctx context.Context, id string) (protocol.CheckpointsData, error) {
	s, err := d.checkpointSession(id)
	if err != nil {
		return protocol.CheckpointsData{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	timeline := s.Worktree
	if s.Stack {
		// Every app records the same numbered checkpoints; the first one is
		// the timeline (stackgit.go).
		apps := presentApps(s)
		if len(apps) == 0 {
			return protocol.CheckpointsData{Session: s.ID}, nil
		}
		timeline = apps[0].Worktree
	}
	list, err := d.checkpoints.List(cctx, timeline, s.ID)
	if err != nil {
		return protocol.CheckpointsData{}, err
	}
	out := protocol.CheckpointsData{
		Session:     s.ID,
		Checkpoints: make([]protocol.CheckpointInfo, 0, len(list)),
		Restorable:  !midTurn(s) && !d.hasAgentTabs(s.ID),
	}
	for i, c := range list {
		label := c.Label
		if strings.HasPrefix(label, ckptLabelTurn) {
			var prev checkpoint.Checkpoint
			if i > 0 {
				prev = list[i-1]
			}
			if description := d.checkpoints.Description(cctx, s.Worktree, c, prev); description != "" {
				label += " · " + description
			}
		}
		out.Checkpoints = append(out.Checkpoints, protocol.CheckpointInfo{
			Seq: c.Seq, SHA: c.SHA, Head: c.Head, Label: label, Created: c.Created,
		})
	}
	return out, nil
}

// handleCheckpointDiff serves cmd=checkpointDiff: what one turn changed — the
// previous checkpoint against this one, or for the oldest kept, the HEAD it was
// taken on against it. Read-only.
func (d *Daemon) handleCheckpointDiff(ctx context.Context, a protocol.CheckpointArgs) (protocol.DiffData, error) {
	s, err := d.checkpointSession(a.Session)
	if err != nil {
		return protocol.DiffData{}, err
	}
	if d.commitDiff == nil {
		return protocol.DiffData{}, errors.New("diff unavailable")
	}
	cctx, cancel := context.WithTimeout(ctx, diffTimeout)
	defer cancel()
	if s.Stack {
		return d.stackCheckpointDiff(cctx, s, a.Seq)
	}
	cp, prev, err := d.checkpoints.Get(cctx, s.Worktree, s.ID, a.Seq)
	if err != nil {
		return protocol.DiffData{}, err
	}
	from, base := cp.Head, "its HEAD"
	if prev.SHA != "" {
		from, base = prev.SHA, fmt.Sprintf("checkpoint #%d", prev.Seq)
	}
	res, err := d.commitDiff(cctx, s.Worktree, from, cp.SHA)
	if err != nil {
		return protocol.DiffData{}, fmt.Errorf("checkpoint #%d: %w", a.Seq, err)
	}
	return diffData(s.ID, base, from, res), nil
}

// handleRestoreCheckpoint serves cmd=restoreCheckpoint.
func (d *Daemon) handleRestoreCheckpoint(ctx context.Context, a protocol.CheckpointArgs) (protocol.RestoreCheckpointData, error) {
	s, err := d.checkpointSession(a.Session)
	if err != nil {
		return protocol.RestoreCheckpointData{}, err
	}
	mu := d.ckptLock(s.ID)
	mu.Lock()
	defer mu.Unlock()
	if d.hasAgentTabs(s.ID) {
		return protocol.RestoreCheckpointData{}, errAgentTabsOpen
	}
	// Hold the send gate EXCLUSIVELY for the whole restore: a review hand-off,
	// queued feedback, a reaction or an answer would otherwise start a turn
	// after the idle check below and let the agent edit files while they are
	// being replaced — edits no checkpoint would hold. Sends that arrive now
	// wait and go out after the restore.
	gate := d.sendGate(s.ID)
	gate.Lock()
	defer gate.Unlock()
	// Re-read under both locks: the agent may have started a turn while this
	// request waited (a send that was in flight has finished by now).
	cur, ok := d.sessions.Get(s.ID)
	if !ok {
		return protocol.RestoreCheckpointData{}, fmt.Errorf("unknown session %s", s.ID)
	}
	if midTurn(cur) {
		return protocol.RestoreCheckpointData{}, fmt.Errorf(
			"%s is mid-turn — wait for the agent to finish (or stop it) before restoring", s.ID)
	}
	cctx, cancel := context.WithTimeout(ctx, checkpointTimeout)
	defer cancel()
	// The axis is the agent's last REPORT; a live agent must also be visibly
	// resting in its pane right now (the same proof every send path demands).
	// A gone agent cannot edit anything and needs no proof.
	if liveAgent(cur) && !d.paneWaitingNow(cctx, cur) {
		return protocol.RestoreCheckpointData{}, fmt.Errorf(
			"%s's agent is not visibly resting at its prompt — wait for it to finish (or stop it) before restoring", s.ID)
	}
	var safety checkpoint.Checkpoint
	if s.Stack {
		seq, err := d.stackRestore(cctx, cur, a.Seq)
		if err != nil {
			return protocol.RestoreCheckpointData{}, err
		}
		safety.Seq = seq
	} else if safety, err = d.checkpoints.Restore(cctx, s.Worktree, s.ID, a.Seq); err != nil {
		return protocol.RestoreCheckpointData{}, err
	}
	d.logf("", "checkpoint: %s restored to #%d (previous state kept as #%d)", s.ID, a.Seq, safety.Seq)
	d.pokeDiff(s.ID, protocol.DiffCauseRestore)
	msg := fmt.Sprintf("restored checkpoint #%d — the state before it is checkpoint #%d", a.Seq, safety.Seq)
	if !s.IsAgentless() {
		msg += "; the agent still remembers the discarded changes, so tell it before its next turn"
	}
	return protocol.RestoreCheckpointData{Seq: a.Seq, Safety: safety.Seq, Message: msg}, nil
}

// forkSlotMax bounds the "-fork-N-<k>" search for a free branch/session name.
const forkSlotMax = 20

// handleForkCheckpoint serves cmd=forkCheckpoint: a NEW agent session that
// starts from one of s's checkpoints, on its own lola-owned branch.
func (d *Daemon) handleForkCheckpoint(ctx context.Context, a protocol.CheckpointArgs) (protocol.OpenData, error) {
	s, err := d.checkpointSession(a.Session)
	if err != nil {
		return protocol.OpenData{}, err
	}
	if s.Stack {
		// A fork is a new worktree on a new branch of ONE repository; a stack
		// session would need a new folder of every app. Restore instead.
		return protocol.OpenData{}, fmt.Errorf("%s is a stack session: forking is not supported — restore the checkpoint instead", s.ID)
	}
	cctx, cancel := context.WithTimeout(ctx, diffTimeout)
	cp, _, err := d.checkpoints.Get(cctx, s.Worktree, s.ID, a.Seq)
	cancel()
	if err != nil {
		return protocol.OpenData{}, err
	}

	kind := strings.TrimSpace(a.Agent)
	if kind != "" && !agent.Valid(kind) {
		return protocol.OpenData{}, fmt.Errorf("unknown agent %q", kind)
	}
	if kind == "" && agent.Valid(s.Agent) {
		kind = s.Agent
	}
	d.mu.Lock()
	nat := d.native
	p := d.cfg.ProjectByName(s.Project)
	health := d.runtimeHealth
	if kind == "" && p != nil {
		kind = d.cfg.AgentForProject(p.Name)
	}
	d.mu.Unlock()
	if p == nil {
		return protocol.OpenData{}, fmt.Errorf("unknown project %q", s.Project)
	}
	if nat == nil {
		return protocol.OpenData{}, errors.New("native runtime unavailable")
	}
	if err := health(d.launchBin(p.Name, agent.Parse(kind).Binary())); err != nil {
		return protocol.OpenData{}, fmt.Errorf("runtime not ready: %w", err)
	}

	stem := s.Branch
	if stem == "" {
		stem = "lola/" + s.ID
	}
	stem = fmt.Sprintf("%s-fork-%d", stem, cp.Seq)
	var id, branch string
	for k := 1; k <= forkSlotMax; k++ {
		branch = stem
		if k > 1 {
			branch = fmt.Sprintf("%s-%d", stem, k)
		}
		id = runtime.ManualSessionID(p.Name, branch)
		// A slot is free only when no session record, no leftover worktree and
		// no local branch claims it — an older fork killed with its worktree kept
		// leaves both behind, and reusing them would fail the fork or adopt
		// someone else's branch.
		if _, taken := d.sessions.Get(id); !taken {
			onDisk, err := nat.SlotTaken(ctx, *p, id, branch)
			if err != nil {
				return protocol.OpenData{}, fmt.Errorf("fork: check %s: %w", branch, err)
			}
			if !onDisk {
				break
			}
		}
		id = ""
	}
	if id == "" {
		return protocol.OpenData{}, fmt.Errorf("no free fork name after %d attempts — kill older forks of %s first", forkSlotMax, s.ID)
	}

	title := s.Title
	if s.Issue != "" {
		title = s.Issue + ": " + s.Title
	}
	spec := runtime.ForkSpec{
		WithoutLinear: s.WithoutLinear,
		SessionID:     id,
		Branch:        branch,
		Head:          cp.Head,
		Tree:          cp.Tree,
		ContextKey:    runtime.ContextKey(s),
		Title:         fmt.Sprintf("fork of %s @#%d", strings.TrimSpace(title), cp.Seq),
		Prompt:        forkPrompt(s, p.DefaultBranch, cp, branch),
		Agent:         kind,
	}
	sctx, scancel := context.WithTimeout(ctx, nativeSpawnTimeout)
	sess, err := nat.ForkAgent(sctx, *p, spec)
	scancel()
	if err != nil {
		return protocol.OpenData{}, err
	}
	sess.Repo = p.Repo
	d.sessions.Upsert(sess)
	d.recordSessionEvent("", sess)
	if serr := d.sessions.Save(); serr != nil {
		d.logf("", "forkCheckpoint: persist sessions after fork %s: %v", id, serr)
	}
	msg := fmt.Sprintf("forked %s at checkpoint #%d (%s) into %s on branch %s", s.ID, cp.Seq, cp.Label, id, branch)
	d.logf("", "forkCheckpoint: %s", msg)
	return protocol.OpenData{SessionID: id, Worktree: sess.Worktree, Branch: branch, Message: msg}, nil
}

// forkPrompt briefs a forked agent: what it was forked from and what state its
// worktree is in. For a Linear session it points at the issue exactly as the
// original briefing did (fetched live, never inlined).
func forkPrompt(s session.Session, defaultBranch string, cp checkpoint.Checkpoint, branch string) string {
	var b strings.Builder
	b.WriteString("# Fork of " + s.ID + "\n\n")
	fmt.Fprintf(&b, "You are a FORK of lola session `%s`, started from its checkpoint #%d (%q). ", s.ID, cp.Seq, cp.Label)
	fmt.Fprintf(&b, "Your worktree holds exactly the state that session had then: its committed history up to `%s`, plus the uncommitted and untracked changes it had at that moment (they show as uncommitted here). ", shortSHA(cp.Head))
	b.WriteString("The original session keeps running separately on its own branch — never touch that branch or its worktree.\n\n")
	if s.Issue != "" {
		fmt.Fprintf(&b, "## Task\n\nThe task is Linear issue **%s** (%q). Fetch its full description and all comments from Linear (Linear MCP tools or CLI; the API key, if present, is in `LINEAR_API_KEY` — never print it or copy it anywhere).\n\n", s.Issue, s.Title)
	} else if s.Title != "" {
		fmt.Fprintf(&b, "## Task\n\nThe original session was %q.\n\n", s.Title)
	}
	b.WriteString("Start by reviewing the current state (`git status`, `git diff`, the shared context folder below), then continue the work from here — a human forked at this point to try a different direction, so do not assume the original session's later turns happened.\n\n")
	b.WriteString("## Git and PR expectations\n\n")
	fmt.Fprintf(&b, "- You are on your own branch `%s`; commit your work here and never switch branches.\n", branch)
	if defaultBranch != "" {
		fmt.Fprintf(&b, "- When the work is done, push the branch and open a pull request against `%s`.\n", defaultBranch)
	}
	b.WriteString("- Never merge the pull request yourself; a human reviews and merges.\n")
	return b.String()
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
