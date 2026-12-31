// The single reactive store. It mirrors the daemon's world into runes state fed
// by the backend's push events (daemon:alive/sessions/projects/status), and wraps
// every daemon command as an action. Components read `store.sessions` etc. and
// call `store.kill(id)` — they never touch the bindings directly.

import { Events } from "@wailsio/runtime";
import { browserUI, followLink } from "./browser";
import { SvelteMap } from "svelte/reactivity";
import { removeListedProjects } from "./projectlists.svelte";
import { needsDiscard, type GitWorktree } from "./projectgit";
import { sandboxLogin } from "$lib/sandboxlogin.svelte";
import { DaemonService, ConfigService, TermService, TalkService, type ProjectLayoutDTO, type StackFolderAppDTO } from "@bindings/desktop";
import type {
  SessionInfo as ProtocolSessionInfo,
  ProjectInfo as ProtocolProjectInfo,
  GroupInfo,
  StatusData,
  Event as ActivityEvent,
  EndedSession,
  PaneData,
  PrsData,
  TicketsData,
  OpenManualArgs as ProtocolOpenManualArgs,
  OpenPrArgs,
  OpenTicketArgs as ProtocolOpenTicketArgs,
} from "@bindings/internal/protocol";
import { legacySortRank, sortRank } from "./theme";
import { displayName } from "./slug";
import { confirm } from "./confirm.svelte";
import { nav } from "./nav.svelte";
import { SSH_REMOTE_OUTLIVES, agentName } from "./ssh";

type AgentKind = "claude" | "codex" | "opencode";

type SessionInfo = ProtocolSessionInfo;

type ProjectInfo = ProtocolProjectInfo;

type OpenManualArgs = ProtocolOpenManualArgs;

type OpenTicketArgs = ProtocolOpenTicketArgs;
/** A ticket whose openTicket call has not answered yet; see Store.starting. */
export type StartingTicket = { project: string; issue: string; title: string };

type RemovalFollowup = { branch?: string; onRemoved: () => void | Promise<void> };

export type FlashOptions = {
  description?: string;
  action?: { label: string; run: () => void | Promise<void> };
  // Only reference display names. Never copy a prompt or private issue text.
  manager?: { id: string; name: string; automation?: string; pose: "done" | "thinking"; preview?: boolean };
};
type Flash = ({ text: string; kind: "good" | "warn" | "bad" } & FlashOptions) | null;

/**
 * The session's sort tier, over BOTH axes (state.SortRank).
 *
 * Falls back to the collapsed status word when the record carries no agent axis
 * — a daemon predating the split, or a snapshot written by one. Both axes are
 * optional on the wire, and `sortRank("", "")` answers 4 for every one of them,
 * which would flatten a whole push into one indistinguishable tier.
 */
function rankOf(s: SessionInfo): number {
  return s.agentState ? sortRank(s.agentState, s.delivery ?? "") : legacySortRank(s.status ?? "");
}

/** Stable session sort: attention first (sortRank), then project, then issue. */
export function sortSessions(list: SessionInfo[]): SessionInfo[] {
  // Coalesce every field the comparator touches: an older daemon can omit a
  // field (→ undefined over the bridge), and a thrown comparator would leave the
  // whole list unsorted/blank.
  return [...list].sort((a, b) => {
    const r = rankOf(a) - rankOf(b);
    if (r !== 0) return r;
    const p = (a.project ?? "").localeCompare(b.project ?? "");
    if (p !== 0) return p;
    return (a.issue ?? "").localeCompare(b.issue ?? "");
  });
}

/**
 * The cockpit's visible session rows: sorted (attention-first) and, when the
 * cockpit is scoped to a project, filtered to it. Shared by Cockpit.svelte and
 * the global keyboard handler so arrow-key movement walks the SAME order the
 * table renders — a second copy of the sort/filter would drift.
 */
export function scopedSessions(list: SessionInfo[], scoped: boolean, project: string, match?: ((s: SessionInfo) => boolean) | null): SessionInfo[] {
  const sorted = sortSessions(list);
  if (match) return sorted.filter(match);
  return scoped ? sorted.filter((s) => s.project === project) : sorted;
}

/**
 * Recognise the daemon's dirty-worktree refusal in a failed kill.
 *
 * A kill without force keeps a worktree that has uncommitted changes and reports
 * it as an ERROR (internal/daemon/kill.go), so the KillData carrying the path is
 * dropped on the way over the bridge and its message string is all the frontend
 * gets. Matching it is what lets the store re-ask instead of flashing a CLI hint
 * ("rerun with --force") at someone who never typed a command.
 * `internal/daemon/kill_test.go` pins the wording matched here.
 *
 * Returns the kept worktree path (or "" when the message names none), and null
 * when the failure is anything else — those must stay plain errors.
 */
export function dirtyWorktreeRefusal(msg: string): string | null {
  if (!msg.includes("worktree kept (uncommitted changes)") || !msg.includes("--force")) return null;
  // Prefer the delimited capture: a home dir with a space would defeat \S+.
  const m =
    /uncommitted changes\) at (.+?) — rerun with --force/.exec(msg) ??
    /uncommitted changes\) at (\S+)/.exec(msg);
  return m ? m[1] : "";
}

/**
 * The refusal of a dirty checkout, said with the session it is about: several run at once, and "the
 * worktree" names none of them. Null for every other failure, which stays verbatim.
 */
export function dirtyCheckoutFlash(msg: string, name: string): { text: string; description: string } | null {
  if (!/worktree has uncommitted changes|worktree kept \(uncommitted changes\)/.test(msg)) return null;
  return { text: `${name} has uncommitted changes`, description: "Commit or discard them, then try again." };
}

class Store {
  alive = $state(false);
  connected = $state(false); // have we received a first push yet
  hasConfig = $state(true); // assume yes until checked, so no setup-screen flash
  configChecked = $state(false);
  sessions = $state<SessionInfo[]>([]);
  // The sessions as last pushed, kept while the daemon is down. A restart is a daily event,
  // a story must stay readable through one, and a terminal keeps working because that is
  // tmux. Without retainAll only the ssh sessions are kept, which is what the phone expects;
  // the desktop's main.ts turns it on. sessionById and rosterSessions read this, only while
  // the daemon is down.
  retainAll = false;
  // Set by a client whose daemon never honours a forced kill (the phone). A dirty-worktree
  // refusal then flashes this sentence instead of offering a force that cannot succeed.
  noForceKill: string | null = null;
  private retained: SessionInfo[] = [];
  // Set from the daemon going down until its first list after coming back. `daemon:alive` and
  // `daemon:sessions` are separate events with a flush between them, and an open session must not
  // read as gone across that gap: its terminal would detach and its widgets reload.
  private awaitingList = $state(false);
  activity = $state<ActivityEvent[]>([]);
  projects = $state<ProjectInfo[]>([]);
  // The [[group]] folders projects are filed under, in config order. They ride
  // the same push as the projects (and are pushed even when empty of members),
  // because an empty group is renderable and must not need a second read to
  // appear.
  groups = $state<GroupInfo[]>([]);
  private savedDisclosures = $derived(new Map(this.groups.map(g => [g.name, !!g.collapsed])));
  private pendingDisclosures = new SvelteMap<string, { collapsed: boolean }>();
  private sidebarSave = Promise.resolve();
  status = $state<StatusData | null>(null);
  flash = $state<Flash>(null);

  // Push-loop command failures keyed by command name. The 2s push path (main.go
  // pushLoop) swallowed per-command errors, so a daemon predating a command
  // (answering `unknown cmd`) silently blanked that read — e.g. Projects → an
  // empty sidebar with no reason. The backend now emits `daemon:pusherr` on a
  // change (a non-empty msg on failure, "" when it recovers), and this holds the
  // current set so a dismissible banner can explain it. Dismissing clears it;
  // a persistent failure is not re-emitted, so it stays dismissed.
  pushErrors = $state<Record<string, string>>({});

  // Sessions whose dev toggle is in flight, so the control can show it. This
  // lives in the STORE rather than in the button because the toggle has three
  // triggers (the session row's button, the context menu, the `D` shortcut) and
  // only one of them is the button — a local flag would leave the other two
  // looking like nothing happened. The call is genuinely slow: the daemon stops
  // the previous holder's tabs and reclaims any port still held in the
  // project's worktrees, each with its own SIGTERM grace, before it answers.
  devPending = $state<Record<string, boolean>>({});

  // Sessions whose conflict-resolution request is in flight. In the STORE for
  // the same reason devPending is: the action has two triggers (the status
  // pill's hover-morph and the context menu), and a flag living in one of them
  // would leave the other looking inert while the daemon captures the pane and
  // types.
  resolvePending = $state<Record<string, boolean>>({});
  reviewPending = $state<Record<string, boolean>>({});
  // Tickets whose start is in flight: the daemon answers openTicket only after
  // the worktree, post_create and the agent launch, and lists no session until
  // then. The roster draws these as placeholder rows so a start shows at once.
  starting = $state<StartingTicket[]>([]);

  private flashTimer: ReturnType<typeof setTimeout> | undefined;
  private started = false;

  /** The first live push error, if any — drives the out-of-date banner. */
  pushError = $derived.by(() => {
    for (const cmd of Object.keys(this.pushErrors)) {
      const msg = this.pushErrors[cmd];
      if (msg) return { cmd, msg };
    }
    return null;
  });

  // WKWEBVIEW: `sessions` and `activity` both arrive on the SAME daemon push, but
  // writing them in the SAME synchronous flush corrupts the sessions signal for
  // sibling components in the production WKWebView — verified live: the sessions
  // list stayed empty on startup and the lower terminal never followed the
  // selection WHENEVER any component also read store.activity (the sidebar's
  // Activity feed). Deferring the activity write to its own task puts it in a
  // separate flush and the corruption disappears. A MACROTASK (setTimeout) is required — a
  // microtask still batches with Svelte's flush and does not fix it. The ~1-frame
  // lag on the activity feed is imperceptible. Route EVERY activity write through
  // here; never assign this.activity in the same statement block as this.sessions.
  private setActivity(events: ActivityEvent[]) {
    setTimeout(() => (this.activity = events), 0);
  }

  /** Subscribe to backend push events. Idempotent. */
  start() {
    if (this.started) return;
    this.started = true;
    // Param types are inferred from the registered Wails events; slice fields
    // arrive as T[] | null (Go nil slices), so every read coalesces to [].
    Events.On("daemon:alive", (e) => {
      this.alive = e.data;
      this.connected = true;
      if (!e.data) {
        const keep = this.retainAll ? this.sessions : this.sessions.filter((s) => s.ssh);
        if (keep.length) this.retained = keep;
        this.awaitingList = true;
        this.sessions = [];
        this.setActivity([]);
        // A down daemon isn't "out of date"; the offline state covers it, so drop
        // any stale push-error banner. The backend resets its own dedup while
        // down, so a still-out-of-date daemon re-announces on the way back up.
        this.pushErrors = {};
      }
    });
    Events.On("daemon:pusherr", (e) => {
      const cmd = e.data?.cmd ?? "";
      if (!cmd) return;
      const next = { ...this.pushErrors };
      if (e.data?.msg) next[cmd] = e.data.msg;
      else delete next[cmd];
      this.pushErrors = next;
    });
    Events.On("daemon:sessions", (e) => {
      this.awaitingList = false;
      this.sessions = e.data?.sessions ?? [];
      this.connected = true;
      this.setActivity(e.data?.events ?? []);
    });
    Events.On("daemon:projects", (e) => {
      this.projects = e.data?.projects ?? [];
      this.groups = e.data?.groups ?? [];
    });
    Events.On("daemon:status", (e) => {
      this.status = e.data;
    });
    // Kick an immediate fetch so the first paint isn't empty for 2s.
    void this.checkConfig();
    void this.refresh();
  }

  async checkConfig() {
    try {
      this.hasConfig = await ConfigService.ConfigExists();
    } catch {
      this.hasConfig = true; // on doubt, don't force the setup screen
    } finally {
      this.configChecked = true;
    }
  }

  projectByName(name: string): ProjectInfo | undefined {
    return this.projects.find((p) => p.name === name);
  }

  /**
   * The human-facing string for a project id: its label when set, else the id.
   *
   * Falls back to the id for an unknown project too, so a session whose
   * [[project]] was removed from config — or a view rendered before the first
   * Projects() response lands — still shows something meaningful.
   */
  displayNameFor(name: string): string {
    const p = this.projectByName(name);
    return p ? displayName(p) : name;
  }

  /**
   * A project's configured default_branch — the branch a conflict resolution
   * merges. Empty for an unknown project (or before the first Projects()
   * response), so a caller renders a generic phrase rather than naming a branch
   * lola never resolved.
   */
  defaultBranchFor(name: string): string {
    return this.projectByName(name)?.defaultBranch ?? "";
  }

  // Sort straight off `this.sessions` ($state), NOT via a chained class-$derived:
  // reading a derived-of-a-derived across the module boundary went stale in the
  // production WebView (the list stayed empty until a manual re-render forced a
  // flush), while a direct read of the $state field stays live. Sorting is cheap.
  sessionsForProject(name: string): SessionInfo[] {
    return sortSessions(this.sessions).filter((s) => s.project === name);
  }

  get hasCurrentSessionList(): boolean {
    return this.alive && !this.awaitingList;
  }

  sessionById(id: string): SessionInfo | undefined {
    const live = this.sessions.find((s) => s.id === id);
    if (live || this.hasCurrentSessionList) return live;
    return this.retained.find((s) => s.id === id);
  }

  /** Only an unambiguous, exact checkout match can authorize session teardown. */
  sessionForWorktree(path: string): SessionInfo | undefined {
    if (!path) return;
    const owners = this.sessions.filter(s => !s.agentTabParent && (s.worktree === path || s.apps?.some(app => app.worktree === path)));
    return owners.length === 1 ? owners[0] : undefined;
  }

  canStartInWorktree(tree: GitWorktree): boolean {
    if (tree.blocked || tree.locked || tree.prunable) return false;
    const owner = this.sessionForWorktree(tree.path);
    return !owner || !!owner.location;
  }

  /** What the sidebar lists: the live sessions, or the last ones known while the daemon is down. */
  get rosterSessions(): SessionInfo[] {
    if (this.hasCurrentSessionList || this.sessions.length) return this.sessions;
    return this.retained;
  }

  setFlash(text: string, kind: "good" | "warn" | "bad" = "good", options: FlashOptions = {}) {
    // Sentence case at the one place every flash passes: call sites write
    // "daemon restarted", the toast shows "Daemon restarted". Only a first word
    // of plain letters is touched: a message that opens with an identifier
    // ("lola-p1-eng-1: switched …", "eng-123 …") keeps it verbatim.
    this.flash = { text: /^[a-z]+(?![\w-])/.test(text) ? text.charAt(0).toUpperCase() + text.slice(1) : text, kind, ...options };
    this.armFlashTimer();
  }

  /** How long a flash stays: an error is read, not glanced at. */
  private flashMs() {
    return this.flash?.action ? 10000 : this.flash?.kind === "bad" ? 8000 : 4000;
  }

  private armFlashTimer() {
    clearTimeout(this.flashTimer);
    this.flashTimer = setTimeout(() => (this.flash = null), this.flashMs());
  }

  /** Hovering the toast holds it; leaving restarts the full timeout. */
  holdFlash(hold: boolean) {
    if (!this.flash) return;
    if (hold) clearTimeout(this.flashTimer);
    else this.armFlashTimer();
  }

  dismissFlash() {
    clearTimeout(this.flashTimer);
    this.flash = null;
  }

  /** Dismiss the out-of-date banner. A persistent failure is not re-emitted (the
   *  backend dedups), so it stays dismissed until a new/different command fails. */
  dismissPushError() {
    this.pushErrors = {};
  }

  // --- reads ----------------------------------------------------------------

  async refresh() {
    let alive: boolean;
    try {
      alive = await DaemonService.Alive();
    } catch {
      this.alive = false;
      this.connected = true;
      return;
    }
    this.alive = alive;
    this.connected = true;
    if (!alive) return;

    // Settle independently: a daemon that lacks a newer command (e.g. an older
    // build without `projects`) must not blank the reads that DID succeed.
    const [sd, pd, st] = await Promise.allSettled([
      DaemonService.Sessions(),
      DaemonService.Projects(),
      DaemonService.Status(),
    ]);
    if (sd.status === "fulfilled") {
      this.awaitingList = false;
      this.sessions = sd.value.sessions ?? [];
      this.setActivity(sd.value.events ?? []); // separate flush — see setActivity
    }
    if (pd.status === "fulfilled") {
      this.projects = pd.value.projects ?? [];
      this.groups = pd.value.groups ?? [];
    }
    if (st.status === "fulfilled") this.status = st.value;
    const rejected = [sd, pd, st].find((r) => r.status === "rejected");
    if (rejected) this.setFlash(String((rejected as PromiseRejectedResult).reason), "warn");
  }

  pane(session: string, lines = 0): Promise<PaneData> {
    return DaemonService.Pane(session, lines);
  }
  prs(project: string, refresh = false): Promise<PrsData> {
    return DaemonService.PRs(project, refresh);
  }
  tickets(project: string, scope = "mine"): Promise<TicketsData> {
    return DaemonService.Tickets(project, scope);
  }

  // --- actions (each flashes its outcome) -----------------------------------

  private async act<T>(fn: () => Promise<T>, ok: string | ((r: T) => string), recovery?: (error: string) => FlashOptions | undefined): Promise<T | undefined> {
    try {
      const r = await fn();
      const msg = typeof ok === "function" ? ok(r) : ok;
      this.setFlash(msg, "good");
      void this.refresh();
      return r;
    } catch (err) {
      const message = String(err);
      this.setFlash(message, "bad", recovery?.(message));
      return undefined;
    }
  }

  /**
   * A config write whose SUCCESS needs no announcement — a drag that landed is
   * already visible, a folder that collapsed is already collapsed — but whose
   * FAILURE must still be said out loud, because the UI has by then optimistically
   * drawn the new arrangement and would otherwise silently disagree with the file.
   */
  private async quiet<T>(fn: () => Promise<T>): Promise<T | undefined> {
    try {
      const r = await fn();
      // AWAITED, unlike act()'s: the caller holds an optimistic view on screen
      // until this resolves, so returning before the reload landed would show
      // the pre-write arrangement for a frame — exactly the snap-back the
      // optimistic view exists to prevent.
      await this.refresh();
      return r;
    } catch (err) {
      this.setFlash(String(err), "bad");
      await this.refresh(); // snap the UI back to what is actually configured
      return undefined;
    }
  }

  // --- project groups & arrangement -----------------------------------------

  removeProject(name: string) {
    const project = this.projectByName(name);
    return this.act(async () => {
      await ConfigService.RemoveProject(name);
      removeListedProjects([name]);
    }, `removed ${project ? displayName(project) : name}`);
  }

  addGroup(label: string) {
    return this.act(() => ConfigService.AddGroup(label), "group added");
  }
  renameGroup(name: string, label: string) {
    return this.act(() => ConfigService.RenameGroup(name, label), "group renamed");
  }
  /** Deletes the folder only: its projects move to the top level, untouched. */
  removeGroup(name: string) {
    return this.act(() => ConfigService.RemoveGroup(name), "group removed");
  }
  groupCollapsed(name: string) {
    return this.pendingDisclosures.get(name)?.collapsed ?? this.savedDisclosures.get(name) ?? false;
  }

  // Both bindings read and rewrite the same config. Keep sidebar writes in click order.
  private saveSidebar(write: () => Promise<void>) {
    const saved = this.sidebarSave.then(write);
    this.sidebarSave = saved.catch(() => {});
    return saved;
  }

  setGroupsCollapsed(names: string[], collapsed: boolean) {
    if (!names.length) return;
    const choice = { collapsed };
    for (const name of names) this.pendingDisclosures.set(name, choice);
    return this.saveSidebar(async () => {
      const pending = names.filter(name => this.pendingDisclosures.get(name) === choice);
      if (!pending.length) return;
      try {
        await ConfigService.SetGroupsCollapsed(pending, collapsed);
        this.groups = this.groups.map(g => pending.includes(g.name) ? { ...g, collapsed } : g);
      } catch (err) {
        this.setFlash(String(err), "bad");
        await this.refresh();
      } finally {
        for (const name of pending) {
          if (this.pendingDisclosures.get(name) === choice) this.pendingDisclosures.delete(name);
        }
      }
    });
  }
  /** Creates an empty stack; resolves to its id (undefined on failure). */
  createStack(label: string) {
    return this.act(() => ConfigService.CreateStack(label), "stack created");
  }
  /**
   * Creates a stack AND its members from a parent folder's checkouts in one
   * write: a new project per app, or the project already configured at that
   * path joining. Resolves to the stack's id (undefined on failure).
   */
  createStackFromFolder(label: string, apps: StackFolderAppDTO[]) {
    return this.act(
      () => ConfigService.CreateStackFromFolder(label, apps),
      `stack created with ${apps.length} app${apps.length === 1 ? "" : "s"}`,
    );
  }
  /** Removes a stack and every member not in keep; kept members stand alone. */
  removeStack(stack: string, keep: string[]) {
    const removed = this.projects.filter(p => p.stack === stack && !keep.includes(p.name)).map(p => p.name);
    return this.act(
      async () => {
        await ConfigService.RemoveStack(stack, keep);
        removeListedProjects([stack, ...removed]);
      },
      keep.length ? `stack removed, kept ${keep.length} project${keep.length === 1 ? "" : "s"}` : "stack removed",
    );
  }
  /**
   * Moves a project into a stack ("" = out of it). Unlike a folder this is NOT
   * display-only — a member stops polling and is checked out for the stack's
   * issues — so callers confirm first.
   */
  setProjectStack(project: string, stack: string) {
    // Resolves true on success: the binding itself resolves to nothing.
    return this.act(
      async () => {
        await ConfigService.SetProjectStack(project, stack);
        return true;
      },
      stack ? "added to stack" : "removed from stack",
    );
  }
  /** Applies a whole arrangement (group order + every project's group and place). */
  setProjectLayout(layout: ProjectLayoutDTO) {
    return this.saveSidebar(async () => {
      // A drag may have started before a disclosure save finished.
      const groups = (layout.groups ?? []).map(g => ({
        ...g, collapsed: this.savedDisclosures.get(g.name) ?? g.collapsed,
      }));
      await this.quiet(() => ConfigService.SetProjectLayout({ ...layout, groups }));
    });
  }

  answer(session: string, text: string) {
    return this.act(() => DaemonService.Answer(session, text), "answer sent");
  }
  /**
   * The plan-approval gate's verdict. Resolves true when the daemon recorded it,
   * so the caller can clear its comment box only on success.
   */
  async decidePlan(session: string, approve: boolean, comment = ""): Promise<boolean> {
    try {
      await DaemonService.DecidePlan(session, approve, comment);
      this.setFlash(approve ? "plan approved" : "changes requested", "good");
      void this.refresh();
      return true;
    } catch (err) {
      this.setFlash(String(err), "bad");
      return false;
    }
  }
  /**
   * Kill a session. A dirty worktree is refused unless force is set — and that
   * refusal is NOT a dead end: the agent is already terminated by then and the
   * worktree is all that survives, so the honest answer is a second question
   * (askForceKill), not a red flash telling a GUI user to rerun a CLI flag.
   */
  async kill(session: string, force = false, keepWorktree = false, onRemoved?: () => void | Promise<void>) {
    // Reap the session's worktree shells too, so they don't linger as orphan tabs
    // once the daemon removes the worktree (best-effort, fire-and-forget). The
    // daemon kills the shell tmux sessions on a stop as well.
    try {
      const r = await DaemonService.Kill(session, force, keepWorktree);
      void TermService.CloseSessionShells(session).catch(() => {});
      this.setFlash(keepWorktree ? `stopped ${session}; worktree kept` : `killed ${session}`, "good");
      void this.refresh();
      if (r?.removed && !keepWorktree) await onRemoved?.();
      return r;
    } catch (err) {
      const msg = String(err);
      const dir = force || keepWorktree ? null : dirtyWorktreeRefusal(msg);
      if (dir === null) {
        const s = this.sessionById(session);
        const dirty = dirtyCheckoutFlash(msg, s ? s.issue || s.title || s.id : session);
        this.setFlash(dirty?.text ?? msg, "bad", dirty ? { description: dirty.description } : {});
        return undefined;
      }
      if (this.noForceKill !== null) {
        void this.refresh();
        this.setFlash(this.noForceKill, "warn");
        return undefined;
      }
      // The agent IS gone and the daemon has flagged the session dead, so refresh
      // regardless of how the follow-up dialog is answered.
      void this.refresh();
      this.askForceKill(session, dir, onRemoved);
      return undefined;
    }
  }
  revive(session: string) {
    return this.act(() => DaemonService.Revive(session), `revived ${session}`);
  }
  // review forces a QA review PASS. provider optionally selects the pass
  // provider kind (any pass kind: a cli or agent one); "" forces the primary.
  async review(session: string, provider = "") {
    if (this.reviewPending[session]) return;
    this.reviewPending[session] = true;
    this.setFlash("Requesting agent review…");
    try {
      const result = await DaemonService.Review(session, provider);
      // Findings follow the outcome on separate lines and can be long.
      this.setFlash(result.message?.split("\n")[0] || "Review complete", result.skipped ? "warn" : "good");
      void this.refresh();
      return result;
    } catch (err) {
      this.setFlash(String(err), "bad");
    } finally {
      delete this.reviewPending[session];
    }
  }
  // coderabbit is kept as the back-compat alias forcing the watch kind.
  coderabbit(session: string) {
    return this.act(() => DaemonService.CodeRabbit(session), "CodeRabbit poll requested");
  }
  /**
   * Ask a CONFLICTING session's coding agent to merge the project's default
   * branch into its branch and resolve the conflicts — the manual trigger for
   * what [reactions].merge_conflict does on its own.
   *
   * The success flash is the DAEMON's sentence, not one composed here: it names
   * the branch that was actually asked for (the project's configured
   * default_branch), which is the one thing the click promised and the one thing
   * this side would have to guess. A refusal — the PR no longer conflicts, or the
   * agent is mid-turn and must not be typed into — arrives as an error and is
   * flashed verbatim for the same reason.
   */
  async resolveConflict(session: string) {
    if (this.resolvePending[session]) return undefined;
    this.resolvePending[session] = true;
    try {
      const r = await DaemonService.ResolveConflict(session);
      this.setFlash(r?.message || "asked the agent to resolve the conflicts", "good");
      void this.refresh();
      return r;
    } catch (err) {
      this.setFlash(String(err), "bad");
      return undefined;
    } finally {
      delete this.resolvePending[session];
    }
  }
  /**
   * Ask a session's agent to merge `branch` into the session's own branch: what
   * the branch graph offers where the app must not merge itself (a sandboxed
   * session's checkout). Both the success line and a refusal (the agent is
   * mid-turn and must not be typed into) are the daemon's sentences.
   */
  async askMerge(session: string, branch: string) {
    try {
      const r = await DaemonService.AskMerge(session, branch);
      this.setFlash(r?.message || `asked the agent to merge ${branch}`, "good");
      void this.refresh();
      return r;
    } catch (err) {
      this.setFlash(String(err), "bad");
      return undefined;
    }
  }
  /**
   * Run the project's dev_commands here (on = true), or stop them. Only one
   * session per project may hold them, so activating MOVES them: the daemon
   * kills the previous holder's tabs first. The dev TABS follow on their own:
   * SessionEmbed rediscovers a session's tmux tabs every few seconds, and this
   * module deliberately does not import terms (which imports this one).
   */
  async dev(session: string, on: boolean) {
    if (this.devPending[session]) return undefined; // already travelling
    this.devPending[session] = true;
    try {
      return await this.act(
        () => DaemonService.Dev(session, on),
        on ? "dev processes started here" : "dev processes stopped",
      );
    } finally {
      delete this.devPending[session];
    }
  }
  /**
   * Free the port a dev tab died on, then restart the tabs. Never called
   * directly by a button — askFreePort asks first, because this kills a process
   * lola did not start (see askFreePort).
   *
   * Port and pid are sent back exactly as they were shown: the daemon refuses
   * the request unless they still match what it has on record AND that pid still
   * holds that port, so a dialog left open while things moved on is rejected
   * rather than applied to whatever is there now.
   */
  async devFreePort(session: string, port: number, pid: number) {
    if (this.devPending[session]) return undefined;
    this.devPending[session] = true;
    try {
      return await this.act(() => DaemonService.DevFreePort(session, port, pid), `freed port ${port}`);
    } finally {
      delete this.devPending[session];
    }
  }
  async open(project: string, ref: string) {
    if (!(await sandboxLogin.ensure(project))) return undefined;
    return this.openCheckout(project, () => DaemonService.Open(project, ref), `opened ${ref}`);
  }

  private openCheckout<T>(project: string, open: () => Promise<T>, success: string) {
    return this.act(open, success, (error) => {
      // A clean rollback can be retried. A retained worktree needs its owner's attention.
      if (!error.endsWith("(worktree rolled back)")) return;
      const quoted = /worktree: post_create "([^\n]*?)": exit status 2:/.exec(error)?.[1];
      if (!quoted) return;
      const hook = quoted.replaceAll('\\"', '"');
      const previous = /^PATH="(?:\$\(brew --prefix shivammathur\/php\/php@(\d+\.\d+)\)|\/(?:opt\/homebrew|usr\/local)\/opt\/php@(\d+\.\d+))\/bin:\$PATH" composer install$/.exec(hook);
      const previousMinor = previous?.[1] ?? previous?.[2] ?? "";
      if (hook !== "composer install" && !previousMinor) return;
      // Older daemons relay Composer's original wording. Only a tilde with a
      // patch specifies the minor series a versioned Homebrew formula tracks.
      const minor = /(?:This checkout requires PHP|Root composer\.json requires php) ~(\d{1,2}\.\d{1,2})\.\d+(?:\. The setup hook ran on the host with PHP| but your php version \()/.exec(error)?.[1];
      if (!minor || minor === previousMinor) return;
      return {
        description: `Use Homebrew’s shivammathur/php formula for ${project}’s Composer hook. Homebrew may update shared dependencies.`,
        action: {
          label: `Set up PHP ${minor} and retry`,
          run: async () => {
            this.setFlash(`Setting up PHP ${minor} for ${project}…`);
            try {
              await ConfigService.UseHomebrewPHP(project, minor, previousMinor);
            } catch (err) {
              this.setFlash(String(err), "bad");
              return;
            }
            const opened = await this.act(open, success);
            if (opened && nav.view === "prpicker" && nav.project === project) nav.goCockpit(project);
          },
        },
      };
    });
  }
  /**
   * Send one message to every live agent of a project. The daemon types it into
   * the agents resting at their prompt and queues it for the busy ones, which get
   * it when idle; the flash is its delivered/deferred split. Resolves to
   * undefined on failure (the error is flashed).
   */
  broadcast(project: string, message: string) {
    return this.act(
      () => DaemonService.Broadcast({ project, message }),
      (r) => `broadcast: ${r?.message || "sent"}`,
    );
  }
  async openManual(a: OpenManualArgs) {
    const parent = a.location === "agent-tab" && a.parentSession ? this.sessionById(a.parentSession) : undefined;
    if (a.agent && (!parent || parent.sandbox === "docker")) {
      if (!(await sandboxLogin.ensure(a.project, a.agentKind ?? "", !!parent))) return undefined;
    }
    return this.act(() => DaemonService.OpenManual(a), `started ${a.name || a.branch || "session"}`);
  }
  renameSession(id: string, name: string) {
    return this.act(() => DaemonService.RenameSession(id, name).then(() => true), "Session renamed");
  }
  async closeExitedTemporary(id: string): Promise<boolean> {
    try {
      const result = await DaemonService.CloseExitedTemporary(id);
      if (result.removed) this.sessions = this.sessions.filter(s => s.id !== id);
      void this.refresh();
      return result.removed;
    } catch (err) {
      this.setFlash(String(err), "bad");
      return false;
    }
  }
  async openPr(a: OpenPrArgs) {
    if (!(await sandboxLogin.ensure(a.project))) return undefined;
    return this.openCheckout(a.project, () => DaemonService.OpenPR(a), `opened PR #${a.number}`);
  }
  async openTicket(a: OpenTicketArgs) {
    if (this.starting.some((t) => t.issue === a.identifier)) return undefined; // already travelling
    this.starting = [...this.starting, { project: a.project, issue: a.identifier, title: a.title ?? "" }];
    try {
      if (!(await sandboxLogin.ensure(a.project, a.agentKind ?? ""))) return undefined;
      const r = await DaemonService.OpenTicket(a);
      this.setFlash(`started ${a.identifier}`, "good");
      // AWAITED, unlike act()'s: the placeholder must not leave before the real row is listed.
      await this.refresh();
      return r;
    } catch (err) {
      this.setFlash(String(err), "bad");
      return undefined;
    } finally {
      this.starting = this.starting.filter((t) => t.issue !== a.identifier);
    }
  }
  // Turn checkpoints. Both flash the daemon's own sentence: it names the
  // checkpoint that now holds the pre-restore state, which is the undo.
  restoreCheckpoint(id: string, seq: number) {
    return this.act(
      () => DaemonService.RestoreCheckpoint(id, seq),
      (r) => r?.message || `restored checkpoint #${seq}`,
    );
  }
  forkCheckpoint(id: string, seq: number, agentKind = "") {
    return this.act(
      () => DaemonService.ForkCheckpoint(id, seq, agentKind),
      (r) => r?.message || `forked ${id} at checkpoint #${seq}`,
    );
  }
  // Best-of: keep one attempt. The daemon's sentence names what happened to the
  // others (removed, or kept because of uncommitted work). A pick that stands
  // with failed steps (a PR left draft or open) is a WARNING, not a success —
  // the overlay lists the steps (bestOf.problems) so it outlives the flash.
  async bestOfPick(id: string) {
    try {
      const r = await DaemonService.BestOfPick(id);
      const n = r?.problems?.length ?? 0;
      this.setFlash(
        n > 0 ? `${r?.message || `kept ${id}`} — ${n} step(s) need you` : r?.message || `kept ${id}`,
        n > 0 ? "warn" : "good",
      );
      void this.refresh();
      return r;
    } catch (err) {
      this.setFlash(String(err), "bad");
      return undefined;
    }
  }
  // Check further members of its stack out into a running stack session. The
  // daemon's sentence is flashed: it says when a sandboxed agent was restarted.
  addApps(id: string, apps: string[]) {
    return this.act(
      () => DaemonService.AddApps({ session: id, apps }),
      (r) => r?.message || `added ${apps.join(", ")}`,
    );
  }
  switchAgent(id: string, kind: string) {
    return this.act(
      () => DaemonService.SwitchAgent({ session: id, agent: kind }),
      (r) => r?.message || `switched ${id} to ${kind}`,
    );
  }
  // openURL hands a URL to the daemon's opener (which refuses anything that is
  // not http(s)). A failure is FLASHED rather than thrown: the loudest caller is
  // a click on a link inside a terminal, where a rejected promise would be an
  // unhandled rejection and the click would look like it did nothing.
  async openURL(url: string) {
    try {
      if (browserUI) return followLink(url);
      await DaemonService.OpenURL(url);
    } catch (err) {
      this.setFlash(String(err), "bad");
    }
  }
  async openFolder(path: string) {
    try {
      if (browserUI) {
        await navigator.clipboard.writeText(path);
        this.setFlash("Copied host folder path", "good");
        return;
      }
      await DaemonService.OpenFolder(path);
    } catch (err) {
      this.setFlash(String(err), "bad");
    }
  }
  reload() {
    return this.act(() => DaemonService.Reload(), "config reloaded");
  }
  enablePoll(name: string) {
    return this.act(() => DaemonService.Enable(name), `enabled ${name}`);
  }
  disablePoll(name: string) {
    return this.act(() => DaemonService.Disable(name), `disabled ${name}`);
  }

  // --- daemon lifecycle -----------------------------------------------------

  startDaemon() {
    return this.act(() => DaemonService.StartDaemon(), "daemon started");
  }
  stopDaemon() {
    return this.act(() => DaemonService.StopDaemon(), "daemon stopped");
  }

  // --- confirmed (destructive) actions --------------------------------------
  //
  // Every irreversible action routes through `confirm` so it asks the same way,
  // whether it was triggered by a shortcut or a button.

  /** Explain protected Git actions and route owned checkouts through session cleanup. */
  askRemoveManagedWorktree(path: string, followup?: RemovalFollowup) {
    const owner = this.sessionForWorktree(path);
    if (!owner) {
      confirm.ask({
        title: "Protected worktree",
        body: path,
        detail: "Checking current sessions and retained worktrees…",
        confirmLabel: "Refresh sessions",
        confirmVariant: "primary",
        onConfirm: () => this.askRemoveManagedWorktree(path, followup),
      });
      void this.resolveManagedWorktree(path, followup, confirm.request);
      return;
    }
    if (owner.location || owner.goalId) {
      confirm.ask({
        title: "Protected worktree",
        body: path,
        detail: owner.goalId
          ? `This checkout belongs to goal ${owner.goalId}. Manage it through the goal's actions; stopping its session keeps the worktree and branch.`
          : "This session uses an existing directory. Closing the session preserves the checkout and its branch.",
        confirmLabel: "Got it",
        confirmVariant: "primary",
        onConfirm: () => {},
      });
      return;
    }
    this.askKill(owner.id, path, followup);
  }

  private async resolveManagedWorktree(path: string, followup: RemovalFollowup | undefined, request: typeof confirm.request) {
    try {
      const [current, history] = await Promise.allSettled([DaemonService.Sessions(), TalkService.Ended()]);
      // A cancelled or replaced dialog must never reopen when the lookup returns.
      if (confirm.request !== request) return;
      if (current.status === "rejected") throw current.reason;
      this.sessions = current.value.sessions ?? [];
      const owner = this.sessionForWorktree(path);
      if (owner) {
        this.askRemoveManagedWorktree(path, followup);
        return;
      }
      if (history.status === "rejected") throw history.reason;
      const matches = (history.value.sessions ?? []).filter(s => s.keptWorktree === path);
      const claimed = this.sessions.some(s => !s.agentTabParent && (s.worktree === path || s.apps?.some(app => app.worktree === path)));
      if (!claimed && matches.length === 1) {
        this.askRemoveEndedWorktree(matches[0], path, followup);
        return;
      }
      if (!request) return;
      if (claimed || matches.length > 1) {
        request.detail = "More than one session claims this checkout. Refresh the sessions before removing it.";
        return;
      }
      const inventory = await DaemonService.WorktreeCleanup(false);
      if (confirm.request !== request) return;
      const row = inventory.items?.find(item => item.path === path);
      if (inventory.running || (!row && inventory.error)) {
        request.detail = inventory.running ? "Lola is checking retained worktrees." : inventory.error;
        request.confirmLabel = "View worktree scan";
        request.onConfirm = () => nav.openOverlay("worktree-cleanup");
      } else if (row) {
        const discard = needsDiscard(row);
        confirm.ask({
          title: discard ? "Discard retained worktree files?" : "Remove leftover worktree?",
          subject: row.title,
          body: path,
          detail: [
            discard ? "Removing this checkout permanently discards local files and can leave detached commits unreachable." : "Remove this retained checkout.",
            followup?.branch ? `Also deletes local branch ${followup.branch} if Git allows it.` : "Local branches are kept.",
          ].join(" "),
          confirmLabel: discard ? "Discard files and remove" : "Remove worktree",
          alternative: { label: "Open folder", onConfirm: () => void this.openFolder(path) },
          onConfirm: async () => {
            try {
              await DaemonService.RemoveCleanupWorktree(row.token, discard);
              await followup?.onRemoved();
              this.setFlash("Retained worktree removed", "good");
              void this.refresh();
            } catch (err) {
              this.setFlash(String(err), "bad");
            }
          },
        });
      } else {
        request.detail = "Lola could not verify this checkout for removal. Open the folder to inspect the files.";
        request.confirmLabel = "Open folder";
        request.onConfirm = () => void this.openFolder(path);
      }
    } catch (err) {
      if (confirm.request === request && request) request.detail = `Could not check worktree ownership: ${String(err)}. Refresh sessions to try again.`;
    }
  }

  private askRemoveEndedWorktree(ended: EndedSession, path: string, followup?: RemovalFollowup, discard = false) {
    confirm.ask({
      title: discard ? "Discard retained worktree files?" : "Remove leftover worktree?",
      subject: ended.issue ? `${ended.issue}${ended.title ? ` — ${ended.title}` : ""}` : ended.title || ended.id,
      body: path,
      detail: discard
        ? `This checkout has uncommitted changes or its changes cannot be verified safely. Removing it permanently discards every file in this folder.${followup?.branch ? ` Local branch ${followup.branch} is deleted only if Git allows it.` : " Local branches are kept."} Remote branches are kept.`
        : `${ended.reason || "The owning session has ended"}. Remove its retained checkout.${followup?.branch ? ` Also deletes local branch ${followup.branch} if Git allows it.` : " Local branches are kept."} Changes that cannot be safely removed require a separate confirmation.`,
      confirmLabel: discard ? "Discard files and remove" : "Remove worktree",
      onConfirm: () => void this.removeEndedWorktree(ended, path, followup, discard),
    });
  }

  private async removeEndedWorktree(ended: EndedSession, path: string, followup: RemovalFollowup | undefined, force: boolean) {
    try {
      const result = await DaemonService.RemoveEndedWorktree(ended.id, path, force);
      if (!result.removed) return;
      await followup?.onRemoved();
      this.setFlash(result.message || "Retained worktree removed", "good");
      void this.refresh();
    } catch (err) {
      const message = String(err);
      if (!force && (message.includes("retained worktree changes cannot be verified safely") || message.includes("worktree has uncommitted changes"))) {
        this.askRemoveEndedWorktree(ended, path, followup, true);
      } else {
        const dirty = dirtyCheckoutFlash(message, ended.issue || ended.title || ended.id);
        this.setFlash(dirty?.text ?? message, "bad", dirty ? { description: dirty.description, action: { label: "Open folder", run: () => this.openFolder(path) } } : {});
      }
    }
  }

  /** Ask, then kill. Git actions additionally pin the owning checkout and scope. */
  askKill(id: string, worktreePath?: string, followup?: RemovalFollowup) {
    const s = this.sessionById(id);
    const label = s ? s.issue || s.id.slice(0, 8) : id;
    const direct = s?.location === "ssh";
    const tabsNote = this.sessions.some(tab => tab.agentTabParent === id)
      ? "Closing this session also closes all its Conversation tabs. " : "";
    // Tearing a session down closes its ssh connections too, and what they started
    // may outlive them. Say so on the one dialog that does it.
    const sshRan = s?.ssh?.connections?.some((c) => c.state !== "closed" && (c.commandsRun ?? 0) > 0);
    const sshNote = sshRan ? ` ${SSH_REMOTE_OUTLIVES}` : "";
    // A Git-menu confirmation is tied to the session and checkout shown in it.
    // Re-check the full scope so a refreshed stack cannot gain extra members.
    const scope = (session: SessionInfo | undefined) => JSON.stringify([session?.worktree, session?.branch, session?.location, session?.goalId, session?.stack, session?.apps?.map(app => [app.worktree, app.branch])]);
    const originalScope = scope(s);
    const remove = (keepWorktree = false) => {
      if (worktreePath) {
        const owner = this.sessionForWorktree(worktreePath);
        if (owner?.id !== id || scope(owner) !== originalScope) {
          this.setFlash("The owning session changed. Reopen the removal dialog.", "warn");
          return;
        }
      }
      void this.kill(id, false, keepWorktree, followup?.onRemoved);
    };
    const goal = !!s?.goalId;
    const closes = tabsNote.trim();
    confirm.ask({
      title: worktreePath ? (followup?.branch ? "Remove worktree and branch?" : "Remove worktree?") : direct ? "End session?" : s?.location ? "Close session?" : goal ? "Stop goal worker?" : "Kill session?",
      subject: s?.title ? (worktreePath && !s.issue ? s.title : `${label} · ${s.title}`) : worktreePath ? s?.issue || id : label,
      body: "",
      // Worded after killLocked (internal/daemon/kill.go): a dirty worktree is
      // refused there with its branch, and only a branch lola created is deleted.
      ...(direct
        ? { kept: "The command record, for 14 days in ~/.lola/state/ssh/.", detail: `${tabsNote}This closes its connections and its agent.${sshNote}` }
        : s?.location
          ? { kept: "The directory and all its files.", detail: `${tabsNote}This stops the session and its terminals.${sshNote}` }
          : goal
            ? { kept: "The goal attempt and its files.", detail: `${tabsNote}This stops the worker.${sshNote}` }
            : {
                lost: s?.stack
                  ? "The worktree of every app, and each local branch Lola created for this session."
                  : "The worktree, and any commits that exist only in it. The local branch goes too if Lola created it for this session.",
                kept: s?.stack
                  ? "Remote branches. An app with uncommitted changes, or with commits in no pull request, stays and Lola asks again."
                  : "Remote branches. If there are uncommitted changes, Lola keeps the worktree and its branch and asks again.",
                detail: [
                  closes,
                  worktreePath && followup?.branch ? `Also deletes local branch ${followup.branch} if Git allows it.` : "",
                  worktreePath && s?.stack ? `This removes the entire stack, including: ${(s.apps ?? []).map(app => app.worktree || app.name).join(", ")}.` : "",
                  worktreePath ? "" : "To continue later, stop it instead: the worktree stays and the session can be revived.",
                  sshNote.trim(),
                ].filter(Boolean).join(" "),
              }),
      confirmLabel: worktreePath ? "Remove worktree" : direct ? "End session" : s?.location ? "Close session" : goal ? "Stop worker" : "Kill session",
      onConfirm: () => remove(),
      alternative: worktreePath ? undefined : { label: s?.location ? "Stop, keep session" : "Stop, keep worktree", onConfirm: () => remove(true) },
    });
  }

  /**
   * Second stage of a kill the daemon refused: the agent is stopped but its
   * worktree still holds uncommitted changes. Asking again is the whole point —
   * force is the only way past it, and it destroys work, so it gets its own
   * question with the path spelled out rather than riding on the first "Kill?".
   */
  askForceKill(id: string, dir: string, onRemoved?: () => void | Promise<void>) {
    const s = this.sessionById(id);
    const label = s ? s.issue || s.id.slice(0, 8) : id;
    confirm.ask({
      title: "Delete worktree with uncommitted changes?",
      subject: dir || label,
      body: "",
      lost: "Every uncommitted change, and any commits that exist only in this worktree. This cannot be undone.",
      detail: `The agent of ${label} is already stopped. Cancel to keep the files.`,
      confirmLabel: "Delete worktree",
      onConfirm: () => void this.kill(id, true, false, onRemoved),
    });
  }

  /**
   * A dev tab died because another process holds its port: ask before killing
   * that process.
   *
   * This is the one action that reaches OUTSIDE lola's own worktrees, which is
   * exactly why it is a question and not an automatic sweep — the holder may be
   * a `npm run dev` the user started in their own checkout an hour ago. So the
   * dialog names the process, its pid and where it runs, and words the two cases
   * differently: reclaiming lola's own leftover server is routine, killing the
   * user's own process is not.
   */
  askFreePort(id: string) {
    const s = this.sessionById(id);
    const clash = s?.devClash;
    if (!clash) return;
    const where = clash.dir ? ` in ${clash.dir}` : "";
    confirm.ask({
      title: `Port ${clash.port} is taken`,
      body: `${clash.proc || "A process"} (pid ${clash.pid})${where} is holding port ${clash.port}. Stop it and start the dev processes here?`,
      detail: clash.ours
        ? `It is a leftover dev server inside lola's worktrees — ${clash.command || "the dev command"} could not bind.`
        : `It was not started by lola — anything unsaved in it is lost.`,
      confirmLabel: "Stop it and retry",
      onConfirm: () => void this.devFreePort(id, clash.port, clash.pid),
    });
  }

  askSwitchAgent(id: string, targetAgent: string) {
    const s = this.sessionById(id);
    const label = s ? s.issue || s.id.slice(0, 8) : id;
    const current = s?.agent || "claude";
    confirm.ask({
      title: `Switch ${label} to ${agentName(targetAgent)}?`,
      body: `${agentName(targetAgent)} replaces ${agentName(current)} in this session and works in the same worktree.`,
      confirmLabel: `Switch to ${agentName(targetAgent)}`,
      onConfirm: () => void this.switchAgent(id, targetAgent),
    });
  }

  /** Ask, then stop the daemon — it halts every poll, so it is not a one-click. */
  askStopDaemon() {
    const live = this.sessions.length;
    confirm.ask({
      title: "Stop the daemon?",
      body: "",
      detail:
        `Polling stops and no new issues are picked up until it is started again.` +
        (live > 0 ? ` ${live} observed session${live === 1 ? "" : "s"} keep running in tmux.` : ""),
      confirmLabel: "Stop",
      onConfirm: () => void this.stopDaemon(),
    });
  }
  restartDaemon() {
    return this.act(() => DaemonService.RestartDaemon(), "daemon restarted");
  }
}

export const store = new Store();
export type { SessionInfo, ProjectInfo, StatusData, ActivityEvent, OpenManualArgs, OpenTicketArgs, AgentKind };
