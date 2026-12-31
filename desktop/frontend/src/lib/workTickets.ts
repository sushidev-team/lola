import type { WorkManager, WorkTicket } from "./work";

type State = WorkTicket["state"];
const statuses: State[] = ["blocked", "failed", "review", "running", "ready", "draft", "done", "cancelled"];
const boardOrder: State[] = ["draft","ready","running","blocked","failed","review","done","cancelled"];
export const columnSize = 40;
export type TicketLayout = "list" | "kanban";
export const ticketTabs = ["Active", "Closed", "All"] as const;

export function ticketFilters() {
  return {
    tab:"Active" as typeof ticketTabs[number], owner:"", project:"", sort:"status",
    collapsed:[] as State[], limit:100, columns:{} as Partial<Record<State,number>>,
  };
}

// The list and the detail view's previous/next actions share the exact same
// order. Search a plan and its subtasks together, retaining their hierarchy.
export function ticketListing(roots: WorkTicket[], byParent: Map<string, WorkTicket[]>, managers: WorkManager[],
  query: string, filters: ReturnType<typeof ticketFilters>, names: (projects:string[])=>string,
  stateName: (state:State)=>string = state => state, layout:TicketLayout = "list") {
  const people = new Map(managers.map(m=>[m.id,m.name]));
  const q = query.trim().toLowerCase();
  const matches = (t:WorkTicket) => (!filters.project || t.projects.includes(filters.project)) &&
    (!q || [t.title,t.id,names(t.projects),t.projects.join(" "),t.labels.join(" "),t.state,stateName(t.state),t.link,people.get(t.manager)].join(" ").toLowerCase().includes(q));
  const all = roots.filter(t=>(!filters.owner || t.manager===filters.owner) && (matches(t) || byParent.get(t.id)?.some(matches)));
  const closed = (t:WorkTicket)=>t.state==="done" || t.state==="cancelled";
  const tabs = {Active:all.filter(t=>!closed(t)), Closed:all.filter(closed), All:all};
  const rows = tabs[filters.tab];
  // Roots are already in priority order, newest update first on ties.
  if (filters.sort==="created") rows.sort((a,b)=>(b.created || "").localeCompare(a.created || ""));
  if (filters.sort==="recent") rows.sort((a,b)=>b.updated.localeCompare(a.updated));
  const board = layout==="kanban";
  // Keep the main workflow visible even before the first ticket moves.
  // Queues, exceptions and cancellations join it when there's work in them.
  const emptyColumn = (state:State) => board && (
    (filters.tab!=="Closed" && ["draft","running","review"].includes(state)) ||
    (filters.tab!=="Active" && state==="done") ||
    (filters.tab==="Closed" && state==="cancelled")
  );
  const groups = board || filters.sort==="status"
    ? (board ? boardOrder : statuses).map(state=>({state,tickets:rows.filter(t=>t.state===state)}))
        .filter(g=>g.tickets.length || emptyColumn(g.state))
    : [{state:undefined,tickets:rows}];
  let remaining = filters.limit;
  const sections = groups.map(({state,tickets})=>{
    const collapsed = !board && !!state && filters.collapsed.includes(state);
    const limit = board && state ? filters.columns[state] ?? columnSize : remaining;
    const visible = collapsed ? [] : tickets.slice(0,limit);
    if (!board) remaining-=visible.length;
    return {state,collapsed,count:tickets.length,visible};
  });
  const sequence = groups.flatMap((group,i)=>sections[i].collapsed ? [] : group.tickets);
  return {tabs,sections,sequence,total:rows.length,more:board ? 0 : Math.max(0,sequence.length-filters.limit)};
}
