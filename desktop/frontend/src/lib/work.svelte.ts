import { DaemonService } from "@bindings/desktop";
import { waitingQueue } from "./queue";
import { store } from "./store.svelte";
import { nav } from "./nav.svelte";
import type { WorkChange, WorkEvent, WorkManager, WorkSnapshot, WorkTicket } from "./work";

type Page = "automations" | "overview" | "chat" | "tickets" | "inbox" | "ticket" | "settings" | "edit";
type Action = Omit<WorkChange, "request">;
type Seed = Pick<Partial<WorkTicket>, "title" | "brief" | "criteria" | "projects" | "link" | "parent" | "manager">;
const empty = (): WorkSnapshot => ({ managers: [], tickets: [], events: [], version: 0 });

export function phase(state: string) {
  switch (state) {
    case "ready": return "Queued";
    case "running": return "In progress";
    case "review": return "In review";
    default: return state.charAt(0).toUpperCase() + state.slice(1);
  }
}

export function projectNames(names: string[]) {
  return names.map(n => store.displayNameFor(n) || n).join(", ");
}

export function scopeOf(m: WorkManager) {
  const included = m.all ? "All projects" : projectNames(m.projects) || "No projects";
  return m.exclude.length ? (m.all ? "All" : included) + " except " + projectNames(m.exclude) : included;
}

// Match work.Manager.Allows for both explicit projects and stack membership.
export function managerAllows(m: Pick<WorkManager,"projects"|"all"|"exclude">, p: { name: string; stack?: string }) {
  if (m.exclude.includes(p.name) || (p.stack && m.exclude.includes(p.stack))) return false;
  return m.all || m.projects.includes(p.name) || (!!p.stack && m.projects.includes(p.stack));
}

export function parseWork(raw: string): WorkSnapshot {
  const snapshot = JSON.parse(raw) as WorkSnapshot;
  if (!snapshot || typeof snapshot.version !== "number") throw new Error("Unrecognized Work data. Check your daemon version.");
  return {
    version: snapshot.version,
    managers: (snapshot.managers ?? []).map(m => ({ ...m, projects: m.projects ?? [], exclude: m.exclude ?? [] })),
    tickets: (snapshot.tickets ?? []).map(t => ({ ...t, projects: t.projects ?? [], sessions: t.sessions ?? [], labels: t.labels ?? [], after: t.after ?? [] })),
    events: snapshot.events ?? [],
  };
}

export class WorkStore {
  data = $state.raw<WorkSnapshot>(empty());
  loaded = $state(false);
  readError = $state("");
  error = $state("");
  saving = $state("");
  private serial = 0;
  private reading = false;
  private retry?: { payload: string; key: string };
  page = $state<Page>("chat");
  managerID = $state("");
  previewOutfit = $state<{ variant:string; id:string; avatar:number; name:string; instructions:string }>();
  ticketID = $state("");
  automation = $state<"schedule"|"ci"|"linear"|"security"|"edit">();
  setupForTicket = $state(false);
  seed = $state<Seed>({});
  draft = $state<Record<string, { text: string; rev: number; ticketRev?: number; recipient?: string; recipientRev?: number }>>({});
  scroll = new Map<string, number>();
  panel = $state(false);
  query = $state("");
  manager = $derived(this.data.managers.find(m => m.id === this.managerID) ?? (!this.managerID ? this.data.managers.find(m => m.id === "lola" && !m.paused) ?? this.data.managers[0] : undefined));
  byID = $derived(new Map(this.data.tickets.map(t => [t.id, t])));
  byParent = $derived.by(() => {
    const groups = new Map<string, WorkTicket[]>();
    for (const ticket of this.data.tickets) {
      if (!ticket.parent) continue;
      const group = groups.get(ticket.parent);
      if (group) group.push(ticket);
      else groups.set(ticket.parent, [ticket]);
    }
    return groups;
  });
  ticket = $derived(this.byID.get(this.ticketID));
  children = $derived(this.byParent.get(this.ticketID) ?? []);
  roots = $derived(this.data.tickets.filter(t => !t.parent).sort((a,b) => b.priority - a.priority || b.updated.localeCompare(a.updated)));
  needs = $derived(this.data.tickets.filter(t => ["review", "failed", "blocked"].includes(t.state)));
  questions = $derived.by(() => {
    const latest = new Map<string, WorkEvent>();
    for (const e of this.data.events) {
      if (["user", "question", "reply", "error", "decision"].includes(e.kind)) latest.set(JSON.stringify([e.manager, e.ticket || ""]), e);
    }
    return [...latest.values()].filter(e => e.kind === "question" || e.kind === "error");
  });
  waiting = $derived(waitingQueue(store.rosterSessions));
  inboxTickets = $derived(this.needs.filter(t => !this.questions.some(q => q.ticket === t.id)));
  inboxWaiting = $derived(this.waiting.filter(w => !this.needs.some(t => t.sessions.at(-1) === w.id)));
  count = $derived(this.inboxTickets.length + this.questions.length + this.inboxWaiting.length);
  events = $derived(this.data.events.filter(e => this.ticketID ? e.ticket === this.ticketID || this.byID.get(e.ticket)?.parent === this.ticketID : e.manager === this.manager?.id));
  key = $derived([this.page, this.manager?.id, this.ticketID].join("/"));

  go(page: Page, manager = "", ticket = "") {
    this.automation = undefined;
    this.page = page;
    this.ticketID = ticket;
    this.managerID = manager;
    this.panel = false;
    this.error = "";
    this.setupForTicket = false;
    this.seed = {};
  }
  newTicket() {
    if (this.data.managers.length) this.create();
    else this.setup(true);
  }
  setup(forTicket = this.page === "edit") {
    // When promoting an issue before a manager exists, preserve the draft
    // through the first-run manager form.
    const seed = this.page === "edit" ? this.seed : {};
    this.go("settings");
    this.setupForTicket = forTicket;
    this.seed = seed;
  }
  open(t: WorkTicket) { this.go("ticket", t.manager, t.id); }
  create(seed: Seed = {}) {
    this.go("edit", seed.manager);
    this.seed = seed;
  }
  promote(seed: Seed) {
    nav.goWork();
    const title = seed.title?.trim() || "";
    const brief = seed.brief || (title.length > 240 ? title : "");
    this.create({ ...seed, title:title.slice(0,240), brief:brief.slice(0,8000) });
  }
  private apply(raw: string) {
    const next = parseWork(raw);
    if (!this.loaded || next.version !== this.data.version) this.data = next;
    this.loaded = true;
    this.readError = "";
  }
  // An old in-flight read must never overwrite a local write or another paired host.
  async refresh() {
    if (this.reading || this.saving) return;
    this.reading = true;
    const token = ++this.serial;
    try {
      const raw = await DaemonService.Work();
      if (token === this.serial) this.apply(raw);
    } catch (e) {
      if (token === this.serial) this.readError = String(e);
    } finally {
      if (token === this.serial) this.reading = false;
    }
  }
  // On the phone this read-only index has no watch topic. Poll only while it
  // is frontmost. Live session questions already arrive on the sessions watch.
  watch() {
    const read = () => { if (!document.hidden) void this.refresh(); };
    read();
    const timer = setInterval(read, 5000);
    document.addEventListener("visibilitychange", read);
    window.addEventListener("focus", read);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", read);
      window.removeEventListener("focus", read);
    };
  }
  reset() {
    this.serial++;
    this.data = empty();
    this.reading = this.loaded = false;
    this.error = this.readError = this.query = "";
    this.draft = {};
    this.scroll.clear();
    this.retry = undefined;
    this.go("chat");
  }
  async change(action: Action) {
    if (this.saving) return false;
    this.saving = action.op;
    this.error = "";
    this.reading = false;
    const token = ++this.serial;
    try {
      const key = JSON.stringify(action);
      // Replaying the same action after an uncertain transport result carries
      // the same request ID. Never auto-replay a mutation on reconnect.
      if (this.retry?.key !== key) this.retry = { key, payload: JSON.stringify({ ...action, request: crypto.randomUUID() }) };
      const raw = await DaemonService.WorkChange(this.retry.payload);
      if (token !== this.serial) return false;
      this.apply(raw);
      this.retry = undefined;
      return true;
    } catch (e) {
      if (token === this.serial) this.error = String(e);
      return false;
    } finally {
      this.saving = "";
    }
  }
}

export const work = new WorkStore();
