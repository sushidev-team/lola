import { recentProjects } from "./projectlists.svelte";
import { SIDEBAR_DEFAULT, SIDEBAR_MIN, SIDEBAR_MAX, PROJECTS_DEFAULT, clampProjectsWidth } from "./sidebarwidth";
// Navigation state: which top-level view is showing, the project scope, the
// active modal overlay, and the active session in the full-height workspace.

export type View = "work" | "cockpit" | "home" | "detail" | "prpicker" | "ticketpicker" | "team";
// There is no separate "poll" overlay any more: a project IS the poll unit, so
// the project overlay covers repo setup, filter, labels and write-back in tabs.
export type Overlay = null | "worktree-cleanup" | "doctor" | "settings" | "project" | "setup" | "update" | "help" | "bestof" | "newsession" | "quick-agent" | "dev-preview" | "commands" | "rename-session" | "activity" | "sshsession" | "sshconnect" | "pr-review" | "goals" | "knowledge" | "broadcast";

/** Webview-local sidebar preference. Deliberately NOT in config.toml. */
const SIDEBAR_KEY = "lola.sidebar";
/** The right-hand Git inspector. */
const ASIDE_KEY = "lola.aside";
const LAST_GIT_PROJECT_KEY = "lola.git.last-project";
/** When each session was last on screen, so a finished turn can read as not yet seen. */
const SEEN_KEY = "lola.seen";
const SEEN_KEEP = 200;

function readLastGitProject(): string {
  try { return localStorage.getItem(LAST_GIT_PROJECT_KEY) ?? ""; }
  catch { return ""; }
}

const PROJECTS_WIDTH_KEY = "lola.sidebar.projects";
function readProjectsWidth(): number {
  try { return clampProjectsWidth(Number(localStorage.getItem(PROJECTS_WIDTH_KEY) ?? PROJECTS_DEFAULT)); } catch { return PROJECTS_DEFAULT; }
}

function readSidebarWidth(): number {
  try {
    const value = Number(localStorage.getItem("lola.sidebar.width") ?? SIDEBAR_DEFAULT);
    return Number.isFinite(value) ? Math.max(SIDEBAR_MIN, Math.min(SIDEBAR_MAX, value)) : SIDEBAR_DEFAULT;
  } catch { return SIDEBAR_DEFAULT; }
}

function readSeen(): Record<string, number> {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(SEEN_KEY) ?? "{}");
    return raw && typeof raw === "object" && !Array.isArray(raw) ? (raw as Record<string, number>) : {};
  } catch {
    return {};
  }
}

function readSidebar(): boolean {
  try {
    return localStorage.getItem(SIDEBAR_KEY) !== "0";
  } catch {
    return true; // storage unavailable → the sidebar is the default state
  }
}

function readAside(): boolean {
  try {
    return localStorage.getItem(ASIDE_KEY) !== "0";
  } catch {
    return true;
  }
}

type SessionLocation = "worktree" | "main" | "temporary" | { checkout: string };

class Nav {
  sessionLocation = $state<SessionLocation>("worktree");
  sessionAgent = $state(true);
  newSession(project = "", location: SessionLocation = "worktree", agent = true) {
    this.sessionLocation = project ? location : "temporary";
    this.sessionAgent = project ? agent : false;
    this.openOverlay("newsession", project);
  }

  gitSearchRequest = $state(0);
  gitActivation = $state(0);
  lastGitProject = $state(readLastGitProject());
  rememberGitProject(name: string) {
    if (!name || name === this.lastGitProject) return;
    this.lastGitProject = name;
    try { localStorage.setItem(LAST_GIT_PROJECT_KEY, name); } catch { /* keep the in-memory choice */ }
  }
  view = $state<View>("cockpit");
  private gitReturn: { entryRepo: string; view: View; project: string; scoped: boolean; scope: string[]; selectedId: string; focusedTerm: string; sidebarBrowsing: boolean; recents: boolean } | null = null;
  // Work covers the live session. Drop keyboard focus while it is covered and
  // remember the visible session independently of Git's existing return target.
  private coveredSession = "";
  fromWork = $state("");
  private workOrigin = $state<{view: View; project: string}>({view: "cockpit", project: ""});
  get workOriginName() {
    const labels: Record<View,string> = {
      cockpit: "Code", detail: "Git", home: "Projects", team: "Team",
      prpicker: "Pull requests", ticketpicker: "Start a ticket", work: "Work",
    };
    return labels[this.workOrigin.view];
  }
  goWork() {
    this.pendingMode = null;
    const origin = { view: this.view, project: this.project };
    if (this.inGit) this.returnFromGit();
    if (this.view === "work") return;
    this.workOrigin = origin;
    this.coveredSession = this.view === "cockpit" ? this.focusedTerm : "";
    this.view = "work";
    this.dropFocus();
  }
  // Back restores the workspace that opened Work. The explicit Code switch
  // always returns to Code, regardless of where Work was opened.
  backFromWork() {
    if (this.view !== "work") return;
    const {view, project} = this.workOrigin;
    this.returnToCode();
    if (view === "detail") this.goGit(project);
    else if (view !== "cockpit") {
      this.view = view;
      this.project = project;
    }
  }
  returnToCode() {
    if (this.inGit) this.returnFromGit();
    if (this.view === "work") {
      this.view = "cockpit";
      this.focusedTerm = this.coveredSession;
      this.coveredSession = "";
    }
  }
  get inGit() { return this.view === "detail"; }
  private rememberGitReturn(entryRepo: string) {
    this.gitReturn = {
      entryRepo, recents: this.recents, view: this.view, project: this.project, scoped: this.scoped, scope: this.scope,
      selectedId: this.selectedId, focusedTerm: this.focusedTerm, sidebarBrowsing: this.sidebarBrowsing,
    };
  }
  returnFromGit() {
    if (!this.inGit) return;
    const previous = this.gitReturn;
    this.gitReturn = null;
    if (previous?.entryRepo !== this.project) {
      this.selectedId = "";
      this.goCockpit(this.project);
      return;
    }
    this.recents = previous.recents;
    this.view = previous.view;
    this.project = previous.project;
    this.scoped = previous.scoped;
    this.scope = previous.scope;
    this.selectedId = previous.selectedId;
    this.focusedTerm = previous.focusedTerm;
    this.sidebarBrowsing = previous.sidebarBrowsing;
  }
  /** Project name backing detail/pickers and the cockpit's project scope. */
  project = $state<string>("");
  /** Order sessions across projects by last visit, then last activity. */
  recents = $state(false);
  /** Cockpit is scoped to `project` (vs global) when true. */
  scoped = $state(false);
  /** The projects the sessions are filtered to (any of them); empty with `scoped` false means all. */
  scope = $state<string[]>([]);
  /** The filter as a list, also for a caller that only set `scoped` and `project`. */
  get scopeNames(): string[] { return this.scoped ? (this.scope.length ? this.scope : [this.project]) : []; }
  overlay = $state<Overlay>(null);
  /** The project whose form overlay is open. */
  overlayProject = $state<string>("");
  newProjectGroup = $state("");
  /** Tab the overlay should open on ("" = the overlay's own default). */
  overlayTab = $state<string>("");
  /** Selected session id (reorder-proof selection). */
  selectedId = $state<string>("");
  /** The active session; independent of keyboard focus and never a layout mode. */
  focusedTerm = $state<string>("");
  sidebarBrowsing = $state(false);
  sidebarQuery = $state("");
  sidebarFocus = $state(0);
  /** Bumped by the menu's ⌘L while the palette is open to toggle the selected result's actions. */
  commandOptions = $state(0);
  sidebarWidth = $state(readSidebarWidth());
  /** The projects column's width: beside the sessions in Code, the whole sidebar in Git. */
  projectsWidth = $state(readProjectsWidth());
  setProjectsWidth(width: number) {
    this.projectsWidth = clampProjectsWidth(width);
    try { localStorage.setItem(PROJECTS_WIDTH_KEY, String(this.projectsWidth)); } catch { /* best effort */ }
  }
  setSidebarWidth(width: number) {
    this.sidebarWidth = Number.isFinite(width) ? Math.max(SIDEBAR_MIN, Math.min(SIDEBAR_MAX, width)) : SIDEBAR_DEFAULT;
    try { localStorage.setItem("lola.sidebar.width", String(this.sidebarWidth)); } catch { /* best effort */ }
  }
  focusSessions() {
    // The sessions column is hidden and inert in Git mode, so leave it first (and settle any switch).
    this.returnToCode();
    this.pendingMode = null;
    this.sidebarBrowsing = true;
    this.sidebarOpen = true;
    this.sidebarTab = "sessions";
    try { localStorage.setItem(SIDEBAR_KEY, "1"); } catch { /* best effort */ }
    this.sidebarFocus++;
  }
  /**
   * Sidebar visible. Webview-local UI state — NOT a config.toml key; the daemon
   * and the TUI never learn about it. Mirrored to localStorage so the choice
   * survives a relaunch, best-effort: a webview preference is never worth
   * throwing over.
   */
  sidebarOpen = $state(readSidebar());
  /**
   * The workspace the Code/Git switch has just been told to show, before the (heavier) navigation
   * behind it has run. The interface reads `gitMode` so the sidebar, the switch and a loading shell
   * all change in the same frame as the click.
   */
  pendingMode = $state<"code" | "git" | null>(null);
  get gitMode(): boolean { return (this.pendingMode ?? (this.inGit ? "git" : "code")) === "git"; }
  /** Narrow sidebar only: which of Projects and Sessions is on show (both show side by side when wide). */
  sidebarTab = $state<"sessions" | "projects">("sessions");
  /**
   * The sidebar has room for Projects and Sessions side by side (not tabs, not Git). Sidebar.svelte
   * owns the measurement and mirrors it here; false until it has.
   */
  sidebarSplit = $state(false);
  /** The projects column is on screen right beside the sessions, so a project is one click away. */
  get projectsBeside(): boolean { return this.sidebarOpen && this.sidebarSplit; }
  /** Sidebar attention filter. Empty means all sessions. */
  triage = $state<string>("");

  toggleSidebar() {
    this.sidebarOpen = !this.sidebarOpen;
    try {
      localStorage.setItem(SIDEBAR_KEY, this.sidebarOpen ? "1" : "0");
    } catch {
      /* private mode / disabled storage — the preference just doesn't persist */
    }
  }
  /**
   * ⌘N outside a session: the project views' right column. Webview-local like
   * sidebarOpen. A session's right column is its dock, with its own state.
   */
  asideOpen = $state(readAside());
  toggleAside() {
    this.asideOpen = !this.asideOpen;
    try { localStorage.setItem(ASIDE_KEY, this.asideOpen ? "1" : "0"); } catch { /* best effort */ }
  }
  private seen = $state<Record<string, number>>(readSeen());
  /** When the human last had this session open, 0 for never. */
  seenAt(id: string): number {
    return this.seen[id] ?? 0;
  }
  /** Most recent last, so what gets dropped is what nobody has opened in a while. */
  markSeen(id: string, at = Date.now()) {
    const next = { ...this.seen };
    delete next[id];
    next[id] = at;
    for (const old of Object.keys(next).slice(0, -SEEN_KEEP)) delete next[old];
    this.seen = next;
    try {
      localStorage.setItem(SEEN_KEY, JSON.stringify(next));
    } catch {
      /* a mark that does not survive a relaunch costs one dot */
    }
  }
  setTriage(t: string) {
    this.triage = t;
  }

  /**
   * Deliberately does NOT reset `triage`: the project scope and the triage
   * filter compose, so switching projects keeps "show me only what needs me".
   * Escape unwinds them one at a time (App.svelte's key handler).
   */
  goCockpit(scopeProject = "") {
    this.recents = false;
    this.view = "cockpit";
    this.scoped = scopeProject !== "";
    this.project = scopeProject;
    this.scope = scopeProject ? [scopeProject] : [];
    this.dropFocus();
  }
  goHome() {
    this.view = "home";
    this.dropFocus();
  }
  /** The Team view: the team hub's chores and devices. */
  goTeam() {
    this.view = "team";
    this.dropFocus();
  }
  goGit(name: string) {
    // Selecting the current repo again leaves both view and project unchanged.
    this.gitActivation++;
    recentProjects.visit(name);
    if (!this.inGit) this.rememberGitReturn(name);
    this.recents = false;
    this.rememberGitProject(name);
    this.project = name;
    // Project navigation is a workspace destination, not a session filter.
    this.scoped = false;
    this.scope = [];
    this.view = "detail";
    this.dropFocus();
  }
  /**
   * Filter the sessions column to one project ("" = all). Inside the cockpit the open session
   * stays on screen; from any other view this returns to the cockpit.
   */
  scopeTo(name: string) {
    this.recents = false;
    recentProjects.visit(name);
    if (this.view !== "cockpit") { this.goCockpit(name); return; }
    this.scoped = name !== "";
    this.project = name;
    this.scope = name ? [name] : [];
  }
  showRecents() {
    this.scopeTo("");
    this.recents = true;
    this.focusSessions();
  }
  /** Add or drop one project from the filter, keeping the rest (⌘-click). */
  toggleScope(name: string) {
    this.recents = false;
    if (this.view !== "cockpit") { this.goCockpit(name); return; }
    const next = this.scopeNames.includes(name) ? this.scopeNames.filter(n => n !== name) : [...this.scopeNames, name];
    this.scope = next;
    this.scoped = next.length > 0;
    this.project = next[0] ?? "";
  }
  goPRPicker(name: string) {
    this.project = name;
    this.view = "prpicker";
    this.dropFocus();
  }
  goTicketPicker(name: string) {
    this.project = name;
    this.view = "ticketpicker";
    this.dropFocus();
  }

  openOverlay(o: Overlay, project = "", tab = "") {
    this.newProjectGroup = "";
    this.overlay = o;
    this.overlayProject = project;
    this.overlayTab = tab;
  }
  newProjectInGroup(group: string) {
    this.openOverlay("project");
    this.newProjectGroup = group;
  }
  closeOverlay() {
    this.newProjectGroup = "";
    this.overlay = null;
    this.overlayProject = "";
    this.overlayTab = "";
  }

  select(id: string) { this.selectedId = id; }

  /** Open without changing filters or recreating the session workspace. */
  openSession(id: string, keepSidebarFocus = false) {
    this.sidebarBrowsing = keepSidebarFocus;
    this.selectedId = id;
    this.focusedTerm = id;
    this.view = "cockpit";
  }

  /** Release the active session while another top-level view covers it. */
  private dropFocus() {
    this.focusedTerm = "";
  }
}

export const nav = new Nav();
