import { getContext, setContext } from "svelte";
import { firstSentenceEnd } from "$lib/answerblocks";
import { isAgentless } from "$lib/sessionview";
import { store } from "$lib/store.svelte";
import { work } from "$lib/work.svelte";
import type { WorkEvent, WorkTicket } from "$lib/work";

export type TicketAction = "done" | "review" | "fail" | "start" | "cancel" | "retry" | "reopen" | "edit" | "link";
type RequestAction = (ticket:WorkTicket, action:TicketAction) => void;
const context = Symbol("ticket actions");
export function provideTicketActions(request:RequestAction) {
  setContext(context,request);
}
export function ticketActions():RequestAction {
  return getContext<RequestAction | undefined>(context) ?? (ticket => work.open(ticket));
}

// The header, status menus and launch confirmation share the same draft
// leaves and plan-wide launch budget.
export function ticketPlan(t: WorkTicket) {
  const parent = work.byID.get(t.parent);
  const root = parent ?? t;
  const children = work.byParent.get(t.id) ?? [];
  const batch = (children.length ? children : [t]).filter(c => c.state === "draft");
  const unsavedChildren = batch.filter(c => c.id!==t.id && work.ticketEdits[c.id]);
  const linear = root.link?.startsWith("linear:") || t.link?.startsWith("linear:") || batch.some(c => c.link?.startsWith("linear:"));
  const incomplete = batch.filter(c => c.projects.length !== 1 || !c.brief?.trim() || !c.criteria?.trim() || store.projectByName(c.projects[0])?.kind === "stack");
  const complete = t.comparison ? children.some(c => c.state === "review") && children.every(c => ["review","failed","cancelled"].includes(c.state))
    : children.length > 0 && children.every(c => c.state === "done");
  const used = [root,...(work.byParent.get(root.id) ?? [])].reduce((n,c) => n + (c.attempts || 0),0);
  const handedOff = t.link?.startsWith("goal:");
  const canEdit = !handedOff && !root.link?.startsWith("goal:") && t.state === "draft" && root.state === "draft";
  const active = !["done","cancelled"].includes(t.state);
  const canAccept = !handedOff && active && !parent?.comparison && (complete || (!children.length && ["review","draft"].includes(t.state)));
  const running = !handedOff && !children.length && ["running","blocked"].includes(t.state);
  const canReopen = !handedOff && !root.winner && ["done","cancelled","failed","review"].includes(t.state);
  const retryable = !handedOff && t.state === "failed" && !children.length;
  return {parent,root,children,batch,unsavedChildren,linear,incomplete,complete,used,handedOff,canEdit,active,canAccept,running,canReopen,retryable};
}

// A board drop and the status menu offer the same transitions. The action
// dialog revalidates the ticket revision and owns confirmation and evidence.
export function ticketTransitions(t:WorkTicket, plan=ticketPlan(t)) {
  const options:{run:TicketAction; state:WorkTicket["state"]; name:string; disabled:string}[]=[];
  if (plan.handedOff) return options;
  const owner=work.data.managers.find(m=>m.id===t.manager);
  const option=(run:TicketAction,state:WorkTicket["state"],name:string,disabled="")=>options.push({run,state,name,disabled});
  if (plan.canEdit && !plan.parent && plan.batch.length) option("start","running","Start work…",
    plan.linear ? "Linked issue" : owner?.paused ? "Paused" : plan.unsavedChildren.length ? "Save first" : plan.incomplete.length ? "Edit first" : "");
  if (plan.running) {
    option("review","review","Move to review…");
    option("fail","failed","Mark failed…");
  }
  if (plan.canAccept) option("done","done","Mark done…");
  if (plan.retryable && !plan.linear && !owner?.paused) option("retry","running","Retry worker…");
  if (plan.canReopen) option("reopen","draft","Reopen to do…");
  if (plan.active) option("cancel","cancelled","Cancel ticket…");
  return options;
}

export function ticketSessions(t:WorkTicket) {
  return store.rosterSessions.filter(s => t.projects.includes(s.project) && !isAgentless(s) && !s.ssh && !work.data.tickets.some(v => v.sessions.includes(s.id)));
}

// Only reflow unstructured prose for display. Keep existing lists, headings,
// tables and code blocks intact, including their indentation and blank lines.
export function ticketText(text:string, criteria=false) {
  if (!text || /^\s*(?:#{1,6}\s|[-*+>]\s|\d+[.)]\s|~~~|\x60{3}|\|)|^ {4}/m.test(text)) return text;
  return text.split(/\r?\n\s*\r?\n/).map(paragraph => {
    if (!criteria && paragraph.length < 220) return paragraph;
    let rest = paragraph.trim();
    const parts:string[] = [];
    while (rest) {
      const end = firstSentenceEnd(rest);
      if (end < 1) { parts.push(rest); break; }
      const sentence = rest.slice(0,end).trim();
      const last = parts.length - 1;
      if (!criteria && last >= 0 && parts[last].length + sentence.length < 200) parts[last] += " "+sentence;
      else parts.push(sentence);
      rest = rest.slice(end).trimStart();
    }
    return criteria ? parts.map(line=>"- "+line).join("\n") : parts.join("\n\n");
  }).join(criteria ? "\n" : "\n\n");
}

export function ticketActivity(events:WorkEvent[], ticket:WorkTicket) {
  return events.filter((e,i) => {
    if (e.ticket !== ticket.id || e.session || e.findings?.length) return true;
    if (e.kind === "plan") {
      const next = events[i+1];
      if (e.text === ticket.title || (next?.proposalId && next.ticket===e.ticket && next.at===e.at &&
          next.kind==="decision" && next.text==="Created Lola draft · "+e.text)) return false;
    }
    return !(e.kind === "decision" && e.proposalId && e.text.startsWith("Created Lola draft · "));
  });
}

// Older receipts include the command and ticket title followed by the user's
// note. Strip only an exact prefix. Unrecognized or renamed tickets keep the
// original event, and nothing in a generated reply is interpreted as an action.
const decisions = new Map([
  ["review","Sent to review"], ["done","Marked done"], ["fail","Marked failed"],
  ["reopen","Moved back to To do"], ["cancel","Ticket canceled"],
  ["link","Linked session"], ["revokeRetry","Retry revoked"],
]);

export function ticketDecision(e:WorkEvent, ticket:WorkTicket | undefined) {
  if (e.kind!=="decision" || !ticket || ticket.id!==e.ticket || ticket.manager!==e.manager || e.proposalId || e.peer) return;
  const command=e.text.split(" · ",1)[0];
  const label=decisions.get(command);
  const prefix=command+" · "+ticket.title;
  if (!label || (e.text!==prefix && !e.text.startsWith(prefix+" "))) return;
  return {label, note:e.text.slice(prefix.length).trim()};
}
