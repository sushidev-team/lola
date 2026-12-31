import { agentName } from "./homerows";
import { DaemonService } from "@bindings/desktop";
import { ticketFilters, ticketListing, type TicketLayout } from "./workTickets";
import { waitingQueue } from "./queue";
import { needsReview, openQuestions, reviewable } from "./workUpdates";
import { store } from "./store.svelte";
import { nav } from "./nav.svelte";
import { confirm, type ConfirmRequest } from "./confirm.svelte";
import { contentError, sameContent, ticketContent, type TicketContent, type TicketEdit } from "./components/work/ticketContent";
import { isWorkerProject } from "./work";
import type { AutomationTemplate, LinearPreview, WorkProposal, ProposalTask, WorkChange, WorkEvent, WorkManager, WorkSnapshot, WorkTicket } from "./work";

type Page = "proposal" | "automations" | "overview" | "chat" | "tickets" | "inbox" | "ticket" | "settings" | "edit";
type Parent = {
  page: "chat" | "overview" | "ticket" | "inbox" | "tickets" | "automations";
  manager: string;
  ticket: string;
};
type BackStep = { name: string; run: () => void };
type EditGuard = () => Omit<ConfirmRequest, "onConfirm"> | undefined;
type Action = Omit<WorkChange, "request">;
type Seed = Pick<Partial<WorkTicket>, "title" | "brief" | "criteria" | "projects" | "link" | "parent" | "manager">;
const layoutKey = "lola.work.ticketLayout";
function readTicketLayout():TicketLayout {
  try { return localStorage.getItem(layoutKey)==="kanban" ? "kanban" : "list"; }
  catch { return "list"; }
}
const empty = (): WorkSnapshot => ({ managers: [], tickets: [], events: [], version: 0 });

export function phase(state: string) {
  switch (state) {
    case "draft": return "To do";
    case "ready": return "Queued";
    case "running": return "In progress";
    case "review": return "In review";
    default: return state.charAt(0).toUpperCase() + state.slice(1);
  }
}

export function projectNames(names: string[]) {
  return names.map(n => store.displayNameFor(n) || n).join(", ");
}

export function scopeOf(m: Pick<WorkManager,"all"|"projects"|"exclude">) {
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
    proposals: snapshot.proposals ?? [],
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
  savingProposal = $state<number>();
  private serial = 0;
  private reading = false;
  private retry?: { payload: string; key: string };
  page = $state<Page>("chat");
  managerID = $state("");
  previewOutfit = $state<{ variant:string; id:string; avatar:number; name:string; instructions:string }>();
  ticketID = $state("");
  proposalID = $state(0);
  focusEvent = $state(0);
  receipt = $state<Pick<WorkEvent,"text"|"manager"|"ticket">>();
  proposals = $derived(reviewable(this.data));
  proposalsByID = $derived(new Map(this.data.proposals?.map(p=>[p.id,p])));
  decisions = $derived(new Map(this.data.events.filter(e=>e.kind==="decision" && e.proposalId).map(e=>[e.proposalId!,e])));
  proposal = $derived(this.proposals.find(p => p.id === this.proposalID));
  automation = $state<AutomationTemplate|"edit">();
  // A named automation, the empty string for the primary routine, or the full list.
  report = $state<string>();
  ruleTarget = $state<{project?:string; rule?:string; labels?:string[]}>();
  setupForTicket = $state(false);
  seed = $state<Seed>({});
  draft = $state<Record<string, {
    text: string; rev: number; ticketRev?: number;
    recipient?: string; recipientRev?: number;
    attachments?: { project: string; files: string }[];
  }>>({});
  // Keep the user's text across navigation and polling, including if a
  // request failed or the ticket changed while they were writing.
  ticketEdits = $state<Record<string, TicketEdit>>({});
  // AppKit consumes ⌘B before the webview's keymap sees it. Only a
  // currently focused ticket description/criteria editor may handle it.
  readonly boldInEditor = new WeakMap<Element, () => void>();
  private contentWrite?: { id:string; result:Promise<boolean>; followUp?:TicketEdit };
  scroll = new Map<string, number>();
  panel = $state(false);
  query = $state("");
  filters = $state(ticketFilters());
  ticketLayout = $state<TicketLayout>(readTicketLayout());
  setTicketLayout(layout:TicketLayout) {
    if (layout===this.ticketLayout) return;
    this.listFocus="";
    this.ticketLayout=layout;
    try { localStorage.setItem(layoutKey,layout); } catch { /* Keep the in-memory preference. */ }
  }
  listFocus = "";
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
  needs = $derived(this.data.tickets.filter(needsReview));
  questions = $derived(openQuestions(this.data.events));
  waiting = $derived(waitingQueue(store.rosterSessions));
  inboxTickets = $derived(this.needs.filter(t => !this.questions.some(q => q.ticket === t.id)));
  inboxWaiting = $derived(this.waiting.filter(w => !this.needs.some(t => t.sessions.at(-1) === w.id)));
  count = $derived(this.proposals.length + this.inboxTickets.length + this.questions.length + this.inboxWaiting.length);
  events = $derived(this.data.events.filter(e => this.ticketID ? e.ticket === this.ticketID || this.byID.get(e.ticket)?.parent === this.ticketID : e.manager === this.manager?.id));
  key = $derived([this.page, this.manager?.id, this.ticketID].join("/"));

  // Only nested destinations remember an origin. Sidebar roots start fresh.
  // Never bring a submitted form back to life on the next press of Escape.
  private parents = $state.raw<Parent[]>([]);
  listing = $derived(ticketListing(this.roots,this.byParent,this.data.managers,this.query,this.filters,projectNames,phase,this.ticketLayout));
  listIndex = $derived(this.parents.at(-1)?.page==="tickets" ? this.listing.sequence.findIndex(t=>t.id===this.ticketID) : -1);
  private localBack = $state.raw<BackStep>();
  automationTab = $state("List");
  calendarOffset = $state(0);
  get parentName() {
    const parent = this.parents.at(-1);
    switch (parent?.page) {
      case "chat": return this.data.managers.find(m => m.id === parent.manager)?.name || "manager chat";
      case "overview": return "manager overview";
      case "ticket": return parent.ticket;
      case "inbox": return "Needs you";
      case "tickets": return "Tickets";
      case "automations": return this.automationTab === "List" ? "Automations" : this.automationTab;
      default: return nav.workOriginName;
    }
  }
  get backName() { return this.localBack?.name ?? this.parentName; }
  // An editor can own a local step without unmounting and losing its draft.
  onBack(name: string, run: () => void) {
    const step = { name, run };
    this.localBack = step;
    return () => { if (this.localBack === step) this.localBack = undefined; };
  }
  // A local step keeps the editor mounted. Only check for unsaved changes
  // when leaving the editor, including through the sidebar or a mode switch.
  private checkEdits?: EditGuard;
  onEdit(check: EditGuard) {
    this.checkEdits = check;
    return () => { if (this.checkEdits === check) this.checkEdits = undefined; };
  }
  leave(next: () => void) {
    if (this.checkEdits && (this.saving || confirm.request)) return;
    const warning = this.checkEdits?.();
    if (warning) confirm.ask({ ...warning, onConfirm: next });
    else next();
  }
  visit(page: Page, manager = "", ticket = "") {
    if (page === this.page && manager === this.managerID && ticket === this.ticketID) return;
    this.leave(() => this.go(page,manager,ticket));
  }
  closeEditor() {
    this.leave(() => this.backToParent());
  }
  back() {
    if (this.saving) return;
    if (this.localBack) this.localBack.run();
    else this.closeEditor();
  }
  backToParent() {
    const parents = this.parents.slice();
    const previous = parents.pop();
    if (!previous) {
      // A promotion opened from another workspace must not reopen an
      // abandoned editor when Work is visited again.
      if (this.page === "edit" || this.setupForTicket) this.go("tickets");
      else if (this.page === "settings") this.go("chat",this.managerID,"",false);
      return nav.backFromWork();
    }
    this.go(previous.page, previous.manager, previous.ticket, false);
    this.parents = parents;
  }
  go(page: Page, manager = "", ticket = "", nested = ["settings","overview","ticket","edit","proposal"].includes(page)) {
    const current = this.page;
    if (!nested) {
      this.parents = [];
    } else if (current !== "settings" && current !== "edit" && current !== "proposal") {
      const prior: Parent = { page: current, manager: this.managerID || (current === "chat" ? this.manager?.id ?? "" : ""), ticket: this.ticketID };
      if (page !== current || manager !== prior.manager || ticket !== prior.ticket) {
        this.parents = [...this.parents.slice(-11), prior];
      }
    } else {
      // Replacing an editor keeps its origin. When saving a ticket returns
      // directly to that ticket, consume the return step as well.
      const parent = this.parents.at(-1);
      if (parent?.page === page && parent.manager === manager && parent.ticket === ticket) {
        this.parents = this.parents.slice(0, -1);
      }
    }
    this.localBack = undefined;
    this.automation = undefined;
    this.report = undefined;
    this.ruleTarget = undefined;
    this.proposalID = 0;
    this.focusEvent = 0;
    this.receipt = undefined;
    this.page = page;
    this.ticketID = ticket;
    this.managerID = manager;
    this.panel = false;
    this.error = "";
    this.setupForTicket = false;
    this.seed = {};
  }
  openConversation(manager: string, event = 0) {
    this.go("chat", manager, "", true);
    this.focusEvent = event;
  }
  reviewProposal(p: WorkProposal) {
    this.go("proposal", p.manager);
    this.proposalID = p.id;
  }
  // Settings overlays can open from any workspace, including over a live
  // ticket or manager draft. Keep the same edit guard as the sidebar.
  openRules(manager: string, project?: string, rule?: string, labels?:string[]) {
    this.leave(() => {
      const inWork = nav.view === "work";
      nav.goWork();
      this.go("settings",manager || "lola","",inWork);
      const p=project && store.projects.find(p=>p.name===project);
      if (!manager) {
        if (project) this.seed={projects:[project]};
        return;
      }
      if (!p || (isWorkerProject(p) && this.manager && managerAllows(this.manager,p))) this.ruleTarget = {project,rule,labels};
    });
  }
  editAutomation(manager: string, report?: string) {
    this.go("settings", manager);
    this.automation = "edit";
    this.report = report;
  }
  proposalStatus(proposal:WorkProposal) {
    const manager=this.data.managers.find(m=>m.id===proposal.manager);
    const project=store.projects.find(p=>p.name===proposal.project);
    const allowed=!!manager && !manager.paused && project?.kind!=="stack" && managerAllows(manager,project ?? {name:proposal.project});
    const similar=this.data.tickets.find(t=>t.projects.includes(proposal.project) && t.title.trim().toLowerCase()===proposal.title.trim().toLowerCase());
    return {manager,allowed,similar,quick:allowed && !similar && !proposal.issueId && !proposal.publishing};
  }
  startTickets(tickets: WorkTicket[], reviewFor?:(shared:string)=>ConfirmRequest["review"]) {
    const m=this.data.managers.find(m=>m.id===tickets[0]?.manager);
    if (!m || m.paused || tickets.length>4 || this.saving || this.readError || confirm.request) return;
    if (tickets.some(t=>t.manager!==m.id || this.byID.get(t.id)?.rev!==t.rev || t.state!=="draft" || this.ticketEdits[t.id])) return;
    const items=tickets.map(t=>{
      const project=store.projectByName(t.projects[0]);
      const name=agentName(t.agent || project?.agent || "") || "Project agent";
      const description=[projectNames(t.projects),project?.defaultBranch,name,project?.sandboxed ? "Docker" : "Host"].filter(Boolean).join(" · ");
      return {id:t.id,label:t.id+" · "+t.title,description,checked:true};
    });
    const shared=items.every((item,i)=>tickets[i].projects[0]===tickets[0].projects[0] && item.description===items[0].description)
      ? items[0].description : "";
    const review=reviewFor?.(shared);
    if (shared && review) for (const item of items) item.description="";
    confirm.ask({
      title:tickets.length===1 ? "Start work?" : "Start selected tickets?",
      review, body:review ? "" : "One session per ticket. Project permissions apply and usage may incur charges.",
      choices:{label:"Tickets",required:true,items},
      confirmLabel:"Start work",confirmVariant:"primary",
      onConfirm: checked=>{
        const refs=tickets.filter(t=>checked.includes(t.id)).map(({id,rev})=>({id,rev}));
        if (refs.length && refs.every(t=>!this.ticketEdits[t.id])) void this.change({op:"startTickets",managerId:m.id,rev:m.rev,tickets:refs});
      },
    });
  }
  async addDrafts(items:WorkProposal[]) {
    const first=items[0];
    if (items.length<2 || items.length>4 || !first.replyId || this.saving || this.readError) return;
    const manager=this.data.managers.find(m=>m.id===first.manager);
    if (!manager || !items.every(p=>p.manager===first.manager && p.replyId===first.replyId && this.proposalStatus(p).quick)) return;
    const origin=this.key;
    const ok=await this.change({op:"acceptProposals",proposalIds:items.map(p=>p.id),replyId:first.replyId,managerId:first.manager,rev:manager.rev});
    if (ok && this.key===origin && this.page!=="chat" && this.page!=="ticket") {
      this.receipt={text:"Added "+items.length+" tickets to Lola",manager:first.manager,ticket:""};
    }
  }
  // The editor and in-place controls send the same reviewed fields. Pin
  // the proposal and manager revision before opening any confirmation.
  async decideProposal(proposal:WorkProposal, rev:number, decision:
    | {op:"acceptProposal"; task:ProposalTask}
    | {op:"publishProposal"; task:ProposalTask; review:string}
    | {op:"dismissProposal"; issue?:string}) {
    if (this.saving || this.readError) return false;
    const origin=this.key;
    const ok=await this.change({...decision, proposalId:proposal.id, managerId:proposal.manager, rev});
    if (ok && this.key===origin) {
      if (this.page==="proposal" && this.proposalID===proposal.id) this.backToParent();
      // Chat records the decision on the original row and in its timeline.
      if (this.page!=="chat" && this.page!=="ticket") this.receipt=this.decisions.get(proposal.id);
    } else if (!ok && decision.op==="publishProposal") {
      // The daemon may already have reserved a Linear ID, even on a lost reply.
      await this.refresh();
    }
    return ok;
  }
  dismissProposal(proposal:WorkProposal, rev:number) {
    confirm.ask({
      title:"Dismiss proposal?", subject:proposal.title,
      body:proposal.issueId ? "Linear may already contain this issue. Dismissing stops local retries and leaves any remote issue intact. Check Linear first." : "Remove this suggestion from Needs you. The report stays in the conversation.",
      confirmLabel:"Dismiss proposal",
      onConfirm:()=>void this.decideProposal(proposal,rev,{op:"dismissProposal",issue:proposal.issueId}),
    });
  }
  async previewLinear(proposalId:number, managerId:string, rev:number, task:ProposalTask) {
    if (this.saving) return;
    this.saving = "previewProposal";
    this.savingProposal = proposalId;
    this.error = "";
    this.reading = false;
    const token = ++this.serial;
    try {
      const raw = await DaemonService.WorkChange(JSON.stringify({op:"previewProposal", proposalId, managerId, rev, task}));
      const view:LinearPreview = JSON.parse(raw);
      if (!view.review || !view.team || !view.title || !view.description) throw new Error("Linear preview unavailable. Refresh Work.");
      if (token === this.serial) return view;
    } catch (e) {
      if (token === this.serial) this.error = String(e);
    } finally {
      if (token === this.serial) { this.saving = ""; this.savingProposal = undefined; }
    }
  }
  newTicket() {
    if (!this.data.managers.length) return this.setup(true);
    if (this.page!=="tickets" || !(this.filters.owner || this.filters.project)) return this.create();
    // A ticket added under a filter should be visible there after saving.
    // Never preselect a project outside the assignee's scope.
    const project=store.projectByName(this.filters.project);
    const available=this.data.managers.filter(m=>!m.paused && (!this.filters.owner || this.filters.owner===m.id));
    const owner=available.find(m=>m.id===this.manager?.id && (!project || managerAllows(m,project)))
      ?? available.find(m=>project && managerAllows(m,project)) ?? available[0];
    this.create({manager:owner?.id,projects:project && owner && managerAllows(owner,project) ? [project.name] : []});
  }
  setup(forTicket = this.page === "edit") {
    // When promoting an issue before a manager exists, preserve the draft
    // through the first-run manager form.
    const seed = this.page === "edit" ? this.seed : {};
    this.go("settings");
    this.setupForTicket = forTicket;
    this.seed = seed;
  }
  open(t: WorkTicket) {
    if (this.page==="tickets") this.listFocus=t.id;
    this.go("ticket", t.manager, t.id);
  }
  stepTicket(delta: -1 | 1) {
    if (this.listIndex < 0 || this.saving) return;
    const index=this.listIndex+delta;
    const ticket=this.listing.sequence[index];
    if (!ticket) return;
    const origin=this.parents;
    if (this.ticketLayout==="list") this.filters.limit=Math.max(this.filters.limit,index+1);
    this.listFocus=ticket.id;
    this.go("ticket",ticket.manager,ticket.id,false);
    this.parents=origin;
  }
  create(seed: Seed = {}, nested = true) {
    this.go("edit", seed.manager, "", nested);
    this.seed = seed;
  }
  promote(seed: Seed) {
    this.leave(() => {
      const inWork = nav.view === "work";
      nav.goWork();
      const title = seed.title?.trim() || "";
      const brief = seed.brief || (title.length > 240 ? title : "");
      this.create({ ...seed, title:title.slice(0,240), brief:brief.slice(0,8000) }, inWork);
    });
  }
  private apply(raw: string) {
    const next = parseWork(raw);
    if (!this.loaded || next.version !== this.data.version) {
      this.data = next;
      // A response may be lost after the daemon committed the document.
      // Let a matching refresh resolve that draft without resending it.
      for (const id of Object.keys(this.ticketEdits)) {
        const saved = this.byID.get(id);
        if (saved && sameContent(this.ticketEdits[id].content,saved)) delete this.ticketEdits[id];
      }
    }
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
    this.saving = this.error = this.readError = this.query = "";
    this.savingProposal = undefined;
    this.draft = {};
    this.ticketEdits = {};
    this.contentWrite = undefined;
    this.scroll.clear();
    this.filters=ticketFilters();
    this.ticketLayout=readTicketLayout();
    this.listFocus="";
    this.retry = undefined;
    this.checkEdits = undefined;
    this.automationTab = "List";
    this.calendarOffset = 0;
    this.go("chat");
  }
  editText(ticket:WorkTicket, field:keyof TicketContent, value:string) {
    const current = this.ticketEdits[ticket.id];
    const content = { ...(current?.content ?? ticketContent(ticket)), [field]:value };
    if (sameContent(content,ticket) && this.contentWrite?.id !== ticket.id) delete this.ticketEdits[ticket.id];
    else this.ticketEdits[ticket.id] = {rev:current?.rev ?? ticket.rev,content};
  }
  saveText(id:string):Promise<boolean> {
    const draft = this.ticketEdits[id];
    if (this.contentWrite?.id === id) {
      // A second blur or save shortcut may arrive before the first reply.
      // Remember exactly which edit was submitted, without saving later typing.
      this.contentWrite.followUp = draft;
      return this.contentWrite.result;
    }
    if (!draft) return Promise.resolve(true);
    const ticket = this.byID.get(id);
    if (!ticket || this.saving || this.readError || ticket.rev !== draft.rev || contentError(draft.content)) return Promise.resolve(false);
    const {title,brief,criteria} = draft.content;
    const text = {title:title.trim(), brief:brief.trim(), criteria:criteria.trim()};
    if (sameContent(text,ticket)) {
      delete this.ticketEdits[id];
      return Promise.resolve(true);
    }
    const result: Promise<boolean> = this.change({op:"setContent",ticketId:id,rev:draft.rev,ticket:text}).then(ok=>{
      const pending = this.contentWrite;
      if (pending?.result !== result) return false;
      this.contentWrite = undefined;
      const saved = this.byID.get(id);
      if (!ok || !saved || !sameContent(text,saved)) return false;
      // Preserve keystrokes that arrived after the save started. Only rebase
      // onto the exact content we just sent, never onto an unrelated edit.
      const current = this.ticketEdits[id];
      if (current === draft || (current && sameContent(current.content,saved))) delete this.ticketEdits[id];
      else if (current) {
        current.rev = saved.rev;
        if (pending.followUp === current) return this.saveText(id);
      }
      return !this.ticketEdits[id];
    });
    this.contentWrite = {id,result};
    return result;
  }
  async setProperty(ticket: WorkTicket, field: NonNullable<WorkChange["property"]>, value: string | string[], recipientRev?: number) {
    if (this.saving || this.readError) return false;
    if (this.byID.get(ticket.id)?.rev !== ticket.rev) {
      this.error = "This ticket changed. Open the property again.";
      return false;
    }
    const patch = field === "priority" ? {ticket:{priority:Number(value)}} :
      field === "labels" ? {ticket:{labels:value as string[]}} : {text:String(value),recipientRev};
    const ok = await this.change({op:"setProperty",ticketId:ticket.id,rev:ticket.rev,property:field,...patch});
    if (ok && field === "assignee" && this.page === "ticket" && this.ticketID === ticket.id && this.ticket) {
      this.managerID = this.ticket.manager;
    }
    return ok;
  }
  async change(action: Action) {
    if (this.saving) return false;
    this.saving = action.op;
    this.savingProposal = action.proposalId ?? action.proposalIds?.[0];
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
      if (token === this.serial) {
        this.error = String(e);
        if (/unknown Work action/i.test(this.error)) {
          if (action.op==="saveManagerRules") this.error="Update and restart the Lola daemon to save ticket rules.";
          else if (action.op==="saveManager") this.error="Update and restart the Lola daemon to save manager capabilities and triggers.";
          if (action.op==="setContent" || action.op==="setProperty" || action.op==="startTickets") this.error="Update and restart the Lola daemon to make this change.";
          if (action.op==="acceptProposals") this.error="Update and restart the Lola daemon to add several tickets at once. You can still add each one individually.";
        }
      }
      return false;
    } finally {
      if (token === this.serial) { this.saving = ""; this.savingProposal = undefined; }
    }
  }
}

export const work = new WorkStore();
