import type { WorkEvent, WorkTicket } from "$lib/work";
import { agentName } from "$lib/homerows";
import { deliveryChipWord } from "$lib/theme";

export type WorkerStep = {event:WorkEvent; label:string; failed?:boolean};
export type WorkerActivity = {
  ticket:WorkTicket;
  session:string;
  agent:string;
  branch:string;
  retry:boolean;
  steps:WorkerStep[];
  state?:string;
  delivery?:string;
  failure?:string;
};

// Legacy and current daemons record the two independent axes together.
// Only recognize machine-produced pairs, never interpret a note or question.
export function workerState(text:string) {
  const match=/^(starting|working|waiting_input|idle|exited|dead|shell|orphaned) ·\s*(none|draft|ci_pending|ci_failed|merge_conflict|changes_requested|review_pending|approved|merged|closed)?$/.exec(text);
  return match && {agent:match[1],delivery:match[2] ?? ""};
}

export function workerLabel(state:string) {
  switch(state) {
    case "starting": return "Starting";
    case "working": return "Working";
    case "waiting_input": return "Needs input";
    case "idle": return "Idle";
    case "exited": case "dead": return "Stopped";
    case "shell": return "Shell";
    case "orphaned": return "Disconnected";
    default: return "Started";
  }
}

export function workerStateText(state:string, delivery:string) {
  return [workerLabel(state),deliveryChipWord(delivery)].filter(Boolean).join(" · ");
}

// Show the request for this launch, separately from the observed PR state.
// An empty ticket delivery can also mean revoked access or a linked session.
export function workerDeliveryLabel(worker:WorkerActivity) {
  const {ticket,session,steps}=worker;
  if (ticket.sessions.length===1 && ticket.sessions[0]===session) {
    if (ticket.delivery==="merge") return "Merge after checks";
    if (ticket.delivery==="pr") return "PR for review";
    if (ticket.delivery==="worker") return "Local only";
  }
  const launch=steps.find(s=>s.event.launchMode)?.event.launchMode;
  if (launch==="worker") return "Local only";
  return launch==="merge" || launch==="pr" ? "PR requested" : "";
}

export function ticketNote(t:WorkTicket) {
  const state=t.reason && workerState(t.reason);
  return state ? workerStateText(state.agent,state.delivery) : t.reason || (t.after.length ? "After "+t.after.join(", ") : "");
}

// A launch writes a decision, the attempt, its result and an initial status.
// Keep the original events for inspection and navigation. Never group by a
// time window, branch prefix or consecutive position: batches interleave.
export function workerActivities(events: WorkEvent[], tickets:ReadonlyMap<string,WorkTicket>, targets:Map<number,number>) {
  const entries = new Map<number,WorkerActivity>();
  const pending = new Map<string,WorkerActivity>();
  const sessions = new Map<string,WorkerActivity>();
  for (const e of events) {
    const t = e.ticket && tickets.get(e.ticket);
    if (!t || e.manager!==t.manager || e.findings?.length || e.proposalId || e.peer) continue;
    if (e.kind==="decision") {
      pending.delete(t.id);
      if (e.session) continue;
      const retry=e.text==="retry · "+t.title;
      const rule=e.run==="Ticket rule · "+t.id && e.outcome==="Queued";
      if (!retry && !rule && e.text!=="start · "+t.title) continue;
      const group:WorkerActivity={ticket:t,session:"",agent:"",branch:"",retry,steps:[
        {event:e,label:rule ? e.text : retry ? "Retry approved" : "Start approved"},
      ]};
      pending.set(t.id,group);
      entries.set(e.id,group);
      continue;
    }
    if (e.kind!=="status" || !e.session || !t.sessions.includes(e.session)) continue;
    const start=/^Starting (claude|codex|opencode) on (\S+)$/.exec(e.text);
    const status=workerState(e.text);
    const failed=e.text.startsWith("Worker launch failed.") || e.text.startsWith("Launch interrupted.") || e.text.startsWith("Worker missing.");
    const started=e.text==="Worker started" || e.text==="Reconnected to worker";
    if (!start && !status && !failed && !started) continue;

    let group=sessions.get(e.session);
    if (group && group.ticket.id!==t.id) continue;
    if (!group) {
      // Only a new launch marker may claim a queued approval. A late
      // observation of a previous session must never consume a retry.
      group=start ? pending.get(t.id) : undefined;
      if (group) pending.delete(t.id);
      else {
        group={ticket:t,session:e.session,agent:"",branch:"",retry:!!start && t.sessions.indexOf(e.session)>0,steps:[]};
        entries.set(e.id,group);
      }
      group.session=e.session;
      sessions.set(e.session,group);
    }
    let label=e.text;
    if (start) {
      group.agent=agentName(start[1]);
      group.branch=start[2];
      group.state="starting";
      label="Preparing "+group.agent+" on "+group.branch;
    } else if (status) {
      group.state=status.agent;
      group.delivery=status.delivery;
      label=status.agent==="starting" && !deliveryChipWord(status.delivery) ? "Agent starting" : workerStateText(status.agent,status.delivery);
    } else if (failed) group.failure=e.text;
    else if (started) {
      group.state="started";
      label=e.text==="Worker started" ? "Session created" : "Session reconnected";
    }
    if (group.steps.length) targets.set(e.id,group.steps[0].event.id);
    group.steps.push({event:e,label,failed});
  }
  return {entries,sessions};
}
