import { workerActivities, type WorkerActivity } from "./workerActivity";
import type { WorkEvent, WorkTicket } from "$lib/work";

type Message = {
  event: WorkEvent;
  worker?: WorkerActivity;
  tasks?: { id: number; title: string; at: string }[];
};

// This is only a display hint for the row. A linked ticket always comes from
// the stored decision's ticket ID, never a title or a model response.
export function outcome(title: string, decision?: WorkEvent) {
  if (!decision) return;
  if (decision.ticket) return "draft";
  if (decision.text === "Dismissed proposal · " + title) return "dismissed";
  const issue = /^Created Linear issue ([\w-]+) · /.exec(decision.text);
  if (issue && decision.text.slice(issue[0].length) === title) return issue[1];
}

// An approval appends both a plan and a decision. Show them on the original
// suggestion if it's in the loaded history, keeping every activity link valid.
// Phone, ticket-only views and older pages may have no proposal to link to.
export function threadMessages(events: WorkEvent[], tickets: ReadonlyMap<string, WorkTicket>, phone: boolean) {
  const messages: Message[] = [];
  const targets = new Map<number, number>();
  const suggestions = new Map<number, WorkEvent>();
  const workers = phone ? undefined : workerActivities(events,tickets,targets);
  for (const event of events) {
    if (targets.has(event.id)) continue;
    const worker=workers?.entries.get(event.id);
    if (worker) {
      messages.push({event,worker});
      continue;
    }
    if (!phone && event.kind === "proposal") {
      suggestions.set(event.id, event);
      const prev = messages.at(-1);
      const item = {id:event.id, title:event.text, at:event.at};
      if (prev?.tasks && prev.event.at === event.at && prev.event.manager === event.manager && prev.event.ticket === event.ticket) {
        prev.tasks.push(item);
      } else {
        messages.push({event, tasks:[item]});
      }
      continue;
    }
    if (event.kind === "decision" && event.proposalId) {
      const prev = messages.at(-1)?.event;
      const proposal = suggestions.get(event.proposalId);
      const result = proposal?.manager === event.manager && outcome(proposal.text, event);
      // Preserve a separate receipt for edits, unknown outcomes and warnings
      // (for example an unconfirmed Linear submission).
      const onRow = result && (result !== "draft" || (tickets.has(event.ticket) && event.text === "Created Lola draft · " + proposal?.text));
      if (event.ticket && prev?.kind === "plan" && prev.ticket === event.ticket &&
          prev.manager === event.manager && prev.at === event.at && event.text === "Created Lola draft · " + prev.text) {
        targets.set(prev.id, onRow ? event.proposalId : event.id);
        messages.pop();
      }
      if (onRow) {
        targets.set(event.id, event.proposalId);
        continue;
      }
    }
    messages.push({event});
  }
  return {messages, targets, workers};
}
