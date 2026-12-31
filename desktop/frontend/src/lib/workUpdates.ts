import type { WorkEvent, WorkSnapshot, WorkTicket } from "$lib/work";

export type NoticeLevel = "all" | "attention" | "off";
export type ManagerUpdate = {
  manager: string;
  ticket: string;
  kind: "proposal" | "question" | "error" | "ticket" | "report" | "reply";
  event: number;
  at: number;
};

export function reviewable(data: WorkSnapshot) {
  return data.proposals?.filter(p => !p.publishing) ?? [];
}

// A PR awaiting human approval still has a live worker. Show it in the
// inbox without implying the worker has been stopped or the work accepted.
export function awaitingPullRequestReview(t: WorkTicket) {
  return t.state === "running" && t.delivery === "pr" && t.reason === "Ready for human review.";
}
export function needsReview(t: WorkTicket) {
  return t.state === "review" || t.state === "failed" || t.state === "blocked" || awaitingPullRequestReview(t);
}

// Work's inbox and its notifications must agree about unanswered questions.
export function openQuestions(events: WorkEvent[]) {
  const latest = new Map<string, WorkEvent>();
  for (const e of events) {
    // A failed automatic publication already has a proposal to review.
    if (e.kind === "error" && e.proposalId) continue;
    if (["user", "question", "reply", "error", "decision"].includes(e.kind)) latest.set(JSON.stringify([e.manager, e.ticket || ""]), e);
  }
  return [...latest.values()].filter(e => e.kind === "question" || e.kind === "error");
}

// Work is an ordered, versioned snapshot. Announce newly arrived results, never
// replay the initial history, an older snapshot, or the user's own edits.
// Keep identifiers only. No prompts, issue text or provider errors in toasts.
export function updatesSince(before: WorkSnapshot, next: WorkSnapshot, level: NoticeLevel, now: number): ManagerUpdate[] {
  if (level === "off" || next.version <= before.version) return [];
  const cursor = before.events.at(-1)?.id ?? 0;
  const fresh: ManagerUpdate[] = [];
  // A proposal can become reviewable later than its original event, e.g.
  // when automatic Linear creation failed after reserving an issue ID.
  const offered = new Set(reviewable(before).map(p => p.id));
  for (const p of reviewable(next)) {
    if (!offered.has(p.id)) {
      fresh.push({ manager: p.manager, ticket: "", kind: "proposal", event: p.id, at: now });
    }
  }
  const questions = openQuestions(next.events);
  const unanswered = new Set(questions.map(e => e.id));
  for (let i = next.events.length - 1; i >= 0; i--) {
    const e = next.events[i];
    if (e.id <= cursor) break;
    const common = { manager: e.manager, ticket: e.ticket || "", event: e.id, at: now };
    if ((e.kind === "error" || e.kind === "question") && unanswered.has(e.id)) {
      fresh.push({ ...common, kind: e.kind });
    } else if (e.kind === "reply" && level === "all") {
      fresh.push({ ...common, kind: e.reportId ? "report" : "reply" });
    }
  }
  const oldStates = new Map(before.tickets.filter(needsReview).map(t => [t.id, t.state]));
  const covered = new Set(questions.map(e => e.ticket));
  for (const t of next.tickets) {
    if (needsReview(t) && oldStates.get(t.id) !== t.state && !covered.has(t.id)) {
      fresh.push({ manager: t.manager, ticket: t.id, event: 0, kind: "ticket", at: now });
    }
  }
  return fresh;
}

export function needsAction(update: ManagerUpdate) {
  return update.kind!=="reply" && update.kind!=="report";
}

export function stillRelevant(update: ManagerUpdate, data: WorkSnapshot, questions: WorkEvent[]) {
  if (!data.managers.some(m=>m.id===update.manager && !m.paused)) return false;
  switch (update.kind) {
    case "ticket": return data.tickets.some(t=>t.id===update.ticket && t.manager===update.manager && needsReview(t));
    case "proposal": return reviewable(data).some(p => p.id === update.event && p.manager === update.manager);
    case "question": case "error": return questions.some(q=>q.id===update.event && q.manager===update.manager);
    default: return true;
  }
}

// A report and its four proposals arrive together. Toast once, leading with
// the decision the user can make. Keep separate managers independently useful.
export function groupUpdates(items: ManagerUpdate[]) {
  const byManager = new Map<string, ManagerUpdate[]>();
  for (const item of items) {
    const group = byManager.get(item.manager) ?? [];
    group.push(item);
    byManager.set(item.manager,group);
  }
  const groups = Array.from(byManager.values(), group=>{
    const decisions=group.filter(needsAction);
    return decisions.length ? decisions : [group[0]];
  });
  return groups.sort((a,b)=>Number(needsAction(b[0]))-Number(needsAction(a[0])));
}

// Include the automation's name at run time, even if it has since been
// renamed. A mixed batch and a chat-only proposal have no single run.
export function updateAutomation(group: ManagerUpdate[], data: WorkSnapshot) {
  const events = new Map(data.events.map(e => [e.id, e]));
  let run: number | undefined;
  for (const item of group) {
    const reply = item.kind === "proposal"
      ? data.proposals?.find(p => p.id === item.event)?.replyId
      : item.kind === "report" ? item.event : undefined;
    const id = reply && events.get(reply)?.reportId;
    if (!id || (run && id !== run)) return;
    run = id;
  }
  const name = run && events.get(run)?.run;
  return name && name !== "Report" ? name : undefined;
}

export function updateLabel(group: ManagerUpdate[], data: WorkSnapshot) {
  const u = group[0];
  if (group.length > 1) return {
    text: group.every(item=>item.kind==="proposal") ? group.length+" tasks to review" : group.length+" items need you",
    action:"Review",
  };
  switch (u.kind) {
    case "proposal": return {text:"New task to review",action:"Review"};
    case "error": return {text:"Couldn’t finish a request",action:"View details"};
    case "question": return {text:"Needs your input", action:"Respond"};
    case "ticket": {
      const t=data.tickets.find(t=>t.id===u.ticket);
      if (t && awaitingPullRequestReview(t)) return {text:u.ticket+" has a pull request to review",action:"Open ticket"};
      const what=t?.state==="review" ? " is ready for review" : t?.state==="failed" ? " failed" : " is blocked";
      return {text:u.ticket+what,action:"Open ticket"};
    }
    case "report": return {text:"New report ready",action:"Read report"};
    case "reply": return {text:"New reply",action:"Read"};
  }
}
