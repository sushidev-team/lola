import type { WorkTicket } from "$lib/work";

export type TicketContent = Pick<WorkTicket,"title"|"brief"|"criteria">;
export type TicketEdit = { rev:number; content:TicketContent };

export function ticketContent(ticket:TicketContent):TicketContent {
  return {title:ticket.title, brief:ticket.brief ?? "", criteria:ticket.criteria ?? ""};
}

export function sameContent(a:TicketContent,b:TicketContent) {
  return a.title === b.title && a.brief === (b.brief ?? "") && a.criteria === (b.criteria ?? "");
}

export function contentError(content:TicketContent) {
  if (!content.title.trim()) return "Give this ticket a title.";
  if (/[\n\r\t]/.test(content.title) || Array.from(content.title).length > 240) return "Use a single line of up to 240 characters for the title.";
  if (Array.from(content.brief).length > 8000) return "Shorten the description to 8,000 characters.";
  if (Array.from(content.criteria).length > 4000) return "Shorten the acceptance criteria to 4,000 characters.";
  return "";
}
