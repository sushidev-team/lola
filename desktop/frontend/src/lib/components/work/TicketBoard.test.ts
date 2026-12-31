import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { confirm } from "$lib/confirm.svelte";
import { store, type ProjectInfo } from "$lib/store.svelte";
import { parseWork, work } from "$lib/work.svelte";
import { columnSize } from "$lib/workTickets";
import WorkWorkspace from "./WorkWorkspace.svelte";
import WorkList from "./WorkList.svelte";

vi.mock("@bindings/desktop",async original=>({
  ...await original<typeof import("@bindings/desktop")>(),
  DaemonService:{Work:vi.fn(),WorkChange:vi.fn()},
}));

const read=vi.mocked(DaemonService.Work);
const write=vi.mocked(DaemonService.WorkChange);
const projects=store.projects;
const managers=[{id:"security",name:"Security",projects:["web"],rev:3},{id:"lola",name:"Lola",all:true,rev:1}];
const draft={
  id:"LOL-1",title:"Audit dependency alerts",manager:"security",projects:["web"],rev:5,priority:1,
  brief:"Check sign-in",criteria:"Login works",limit:2,state:"draft",labels:["Login","Release"],
  created:"2026-03-01T10:00:00Z",updated:"2026-03-02T10:00:00Z",
};
const tickets=[
  draft,
  {...draft,id:"LOL-2",title:"Ship updates",state:"running",manager:"lola",projects:["api"]},
  {...draft,id:"LOL-3",title:"Verify latest release",state:"review"},
  {...draft,id:"LOL-4",title:"Review plans",state:"done"},
  {...draft,id:"LOL-5",title:"Account for subprojects",parent:"LOL-2",manager:"lola",projects:["api"]},
];
const snapshot=(items:object[],version=1)=>JSON.stringify({version,managers,tickets:items});
const button=(name:string)=>screen.getByRole("button",{name});
const lane=(state:string)=>document.querySelector<HTMLElement>('[data-lane="'+state+'"]')!;
const cards=()=>[...document.querySelectorAll<HTMLElement>("[data-column] > [data-ticket-id]")].map(card=>card.dataset.ticketId);
const choose=(name:string,value:string)=>fireEvent.change(screen.getByLabelText(name),{target:{value}});
const board=()=>screen.getByRole("region",{name:"Ticket board"});
const pointer=(target:Element|Window,type:string,x:number)=>{
  const event=Object.assign(new MouseEvent(type,{bubbles:true,button:0,clientX:x,clientY:100}),{pointerId:1});
  return fireEvent(target,event);
};
let hit:Element|null;
async function show(items:object[]=tickets) {
  read.mockResolvedValue(snapshot(items));
  write.mockResolvedValue(snapshot(items,2));
  work.go("tickets");
  render(WorkWorkspace);
  await fireEvent.click(await screen.findByRole("button",{name:"Kanban view"}));
  expect(board()).toBeVisible();
}
async function drag(state:string,card=button("LOL-1 Audit dependency alerts")) {
  hit=lane(state);
  await pointer(card,"pointerdown",60);
  await pointer(window,"pointermove",450);
  hit=lane(state);
}

beforeEach(()=>{
  localStorage.removeItem("lola.work.ticketLayout");
  work.reset();
  store.projects=[{name:"web",label:"Storefront"},{name:"api",label:"Backend"}] as ProjectInfo[];
  Object.defineProperty(document,"elementFromPoint",{configurable:true,value:()=>hit});
});
afterEach(()=>{
  cleanup();
  Reflect.deleteProperty(document,"elementFromPoint");
  hit=null;
  confirm.cancel();
  localStorage.removeItem("lola.work.ticketLayout");
  work.reset();
  store.projects=projects;
  vi.resetAllMocks();
});

it("remembers Kanban and shares list filters, without applying collapsed list groups to columns",async()=>{
  work.filters.collapsed=["draft"];
  await show();
  expect(button("Kanban view")).toHaveAttribute("aria-pressed","true");
  expect(cards()).toEqual(["LOL-1","LOL-2","LOL-3"]);
  expect(screen.getByLabelText("Sort tickets")).toHaveValue("priority");
  expect(work.filters.sort).toBe("status");
  await choose("Filter by assignee","security");
  await choose("Filter by project","web");
  expect(cards()).toEqual(["LOL-1","LOL-3"]);
  expect(lane("running")).toHaveTextContent("No tickets");
  await fireEvent.click(button("List view"));
  expect(screen.getByLabelText("Sort tickets")).toHaveValue("status");
  expect(button("To do 1")).toHaveAttribute("aria-expanded","false");
  expect(screen.getByLabelText("Filter by assignee")).toHaveValue("security");
  await fireEvent.click(button("Kanban view"));
  expect(screen.getByLabelText("Filter by project")).toHaveValue("web");
  await fireEvent.click(button("New ticket in To do"));
  expect(work.seed).toEqual({manager:"security",projects:["web"]});
  cleanup();
  work.reset();
  expect(work.ticketLayout).toBe("kanban");
});

it("steps across columns, restores focus and opens a matching subtask in its plan",async()=>{
  await show();
  await fireEvent.click(button("LOL-1 Audit dependency alerts"));
  await fireEvent.click(button("Next ticket"));
  expect(work.ticketID).toBe("LOL-2");
  work.back();
  await waitFor(()=>expect(button("LOL-2 Ship updates")).toHaveFocus());
  const query=screen.getByLabelText("Search tickets");
  await fireEvent.input(query,{target:{value:"subprojects"}});
  expect(cards()).toEqual(["LOL-2"]);
  await fireEvent.click(button("LOL-5 Account for subprojects"));
  work.back();
  await waitFor(()=>expect(button("LOL-5 Account for subprojects")).toHaveFocus());
  await fireEvent.input(screen.getByLabelText("Search tickets"),{target:{value:"not found"}});
  expect(screen.getByText("No matching tickets.")).toBeVisible();
  await fireEvent.click(button("Clear filters"));
  expect(cards()).toHaveLength(3);
  expect(write).not.toHaveBeenCalled();
});

it("sorts and paginates each column independently, including less common and closed states",async()=>{
  const drafts=Array.from({length:columnSize+1},(_,i)=>({...draft,id:"D-"+i,priority:0}));
  drafts.at(-1)!.updated="2026-03-05T10:00:00Z";
  const states=["ready","blocked","failed","cancelled"];
  await show([...drafts,...tickets,...states.map(state=>({...draft,state,id:state}))]);
  expect(cards()[0]).toBe("LOL-1");
  expect(within(lane("review")).getByText("Verify latest release")).toBeVisible();
  expect(work.listing.sequence).toHaveLength(columnSize+7);
  await choose("Sort tickets","recent");
  expect(cards()[0]).toBe("D-"+columnSize);
  await fireEvent.click(button("Show more (2 remaining)"));
  expect(cards()).toEqual(work.listing.sequence.map(t=>t.id));
  await fireEvent.click(button("Closed 2"));
  expect(cards()).toEqual(["LOL-4","cancelled"]);
  await fireEvent.click(button("All "+(columnSize+9)));
  expect([...board().querySelectorAll<HTMLElement>("[data-column]")].map(c=>c.dataset.column))
    .toEqual(["draft","ready","running","blocked","failed","review","done","cancelled"]);
});

it("edits properties without opening the ticket and keeps the status menu accessible from the keyboard",async()=>{
  await show();
  const card=within(lane("draft"));
  for (const field of ["priority","status","labels","project","agent","assignee"]) {
    expect(card.getByRole("button",{name:"Change "+field+" for LOL-1"})).toBeEnabled();
  }
  await fireEvent.keyDown(button("Change status for LOL-1"),{key:"ArrowDown"});
  expect(screen.getByRole("menuitem",{name:"Start work…"})).toHaveFocus();
  await fireEvent.keyDown(window,{key:"Escape"});
  await fireEvent.click(button("Change priority for LOL-1"));
  await fireEvent.click(screen.getByRole("menuitem",{name:"Urgent"}));
  expect(JSON.parse(write.mock.calls[0][0])).toMatchObject({ticketId:"LOL-1",op:"setProperty",property:"priority",rev:5});
  expect(work.page).toBe("tickets");
});

it("confirms a launch after dropping on In progress and suppresses the follow-up click",async()=>{
  await show();
  const card=button("LOL-1 Audit dependency alerts");
  await drag("running",card);
  expect(lane("running")).toHaveClass("highlight");
  expect(lane("review")).not.toHaveClass("allowed");
  await pointer(window,"pointerup",450);
  await fireEvent.click(card,{detail:1});
  expect(confirm.request?.title).toBe("Start work?");
  expect(work.page).toBe("tickets");
  expect(write).not.toHaveBeenCalled();
  confirm.request?.onConfirm([]);
  expect(JSON.parse(write.mock.calls[0][0])).toMatchObject({ticketId:"LOL-1",op:"start",rev:5});
});

it("offers Done while viewing Active and still requires verification evidence",async()=>{
  await show();
  expect(lane("done")).toBeNull();
  await drag("done");
  expect(hit).toHaveTextContent("Mark done");
  await pointer(window,"pointerup",450);
  expect(button("Mark done")).toBeDisabled();
  await fireEvent.input(screen.getByLabelText("What did you check?"),{target:{value:"Reviewed tests"}});
  await fireEvent.click(button("Mark done"));
  expect(JSON.parse(write.mock.calls[0][0])).toMatchObject({ticketId:"LOL-1",op:"done",rev:5,text:"Reviewed tests"});
});

it("ignores cancelled, forbidden and stale drops",async()=>{
  await show();
  await drag("running");
  await fireEvent.keyDown(window,{key:"Escape"});
  await pointer(window,"pointerup",450);
  expect(confirm.request).toBeNull();
  await drag("review");
  await pointer(window,"pointerup",450);
  expect(screen.queryByRole("dialog")).toBeNull();
  await drag("running");
  work.data=parseWork(snapshot([{...draft,rev:6}],2));
  await pointer(window,"pointerup",450);
  expect(confirm.request).toBeNull();
  await drag("running");
  await pointer(window,"pointercancel",450);
  await pointer(window,"pointerup",450);
  expect(confirm.request).toBeNull();
  expect(write).not.toHaveBeenCalled();
});

it("leaves goal-owned, incomplete and unsaved work protected",async()=>{
  await show([{...draft,brief:""},{...tickets[1],link:"goal:one"}]);
  await drag("running");
  expect(lane("running")).not.toHaveClass("allowed");
  await pointer(window,"pointerup",450);
  await drag("review",button("LOL-2 Ship updates"));
  expect(lane("review")).not.toHaveClass("allowed");
  await pointer(window,"pointerup",450);
  work.editText(work.byID.get("LOL-1")!,"brief","Unsaved edit");
  await drag("cancelled");
  expect(hit).toBeNull();
  await pointer(window,"pointerup",450);
  expect(confirm.request).toBeNull();
  expect(write).not.toHaveBeenCalled();
});

it("keeps Kanban out of the phone list and Needs you",()=>{
  work.setTicketLayout("kanban");
  work.data=parseWork(snapshot(tickets));
  work.go("tickets");
  render(WorkList,{phone:true,openSession:vi.fn()});
  expect(screen.queryByLabelText("Ticket board")).toBeNull();
  expect(screen.queryByLabelText("Change status for LOL-1")).toBeNull();
  cleanup();
  work.go("inbox");
  render(WorkList,{phone:false,openSession:vi.fn()});
  expect(screen.queryByLabelText("Ticket board")).toBeNull();
  expect(button("Change status for LOL-3")).toBeVisible();
});
