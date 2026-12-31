import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { confirm } from "$lib/confirm.svelte";
import { store, type ProjectInfo } from "$lib/store.svelte";
import { work, parseWork } from "$lib/work.svelte";
import WorkWorkspace from "./WorkWorkspace.svelte";
import ConfirmDialog from "../ConfirmDialog.svelte";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService:{Work:vi.fn(),WorkChange:vi.fn()},
}));

const managers=[
  {id:"m1",name:"Delivery",projects:["suite"],exclude:["private"],rev:2},
  {id:"m2",name:"Quality",all:true,rev:8},
  {id:"m3",name:"Mobile",projects:["ios"],rev:9},
  {id:"m4",name:"Offline",all:true,paused:true,rev:10},
];
const ticket={
  id:"LOL-42",manager:"m1",projects:["web"],title:"Test checkout",brief:"Check the cart",criteria:"Totals match",
  state:"draft",priority:0,labels:["Release"],rev:7,attempts:0,limit:2,created:"2026-03-04T10:00:00Z",updated:"2026-03-04T12:00:00Z",
};
const snapshot=(patch:object={},version=1)=>JSON.stringify({version,managers,tickets:[{...ticket,...patch}]});
const previousProjects=store.projects;
const read=vi.mocked(DaemonService.Work);
const write=vi.mocked(DaemonService.WorkChange);
const trigger=(field:string)=>screen.getByRole("button",{name:"Change "+field+" for "+ticket.id});

async function show(from:"list"|"details"="list",patch:object={}) {
  const raw=snapshot(patch);
  read.mockResolvedValue(raw);
  write.mockResolvedValue(raw);
  work.go("tickets");
  if (from==="details") work.open(parseWork(raw).tickets[0]);
  render(WorkWorkspace);
  render(ConfirmDialog);
  if (from==="details") {
    const toggle=await screen.findByRole("button",{name:"Ticket properties"});
    if (!screen.queryByRole("complementary",{name:"Ticket properties"})) await fireEvent.click(toggle);
  }
  await screen.findByRole("button",{name:"Change status for "+ticket.id});
}

async function open(field:string) {
  await fireEvent.click(trigger(field));
  return within(screen.getByRole(field==="labels" ? "dialog" : "menu",{name:"Change "+field+" for "+ticket.id}));
}

function expectChange(patch:object) {
  expect(write).toHaveBeenCalledTimes(1);
  expect(JSON.parse(write.mock.calls[0][0])).toEqual({
    request:expect.any(String),op:"setProperty",ticketId:ticket.id,rev:ticket.rev,...patch,
  });
}

beforeEach(()=>{
  work.reset();
  store.projects=[
    {name:"suite",label:"Whole suite",kind:"stack"},
    {name:"web",label:"Storefront",stack:"suite"},
    {name:"api",label:"Backend",stack:"suite"},
    {name:"private",label:"Excluded",stack:"suite"},
    {name:"ios",label:"iOS"},
  ] as ProjectInfo[];
});
afterEach(()=>{
  cleanup();
  confirm.cancel();
  work.reset();
  store.projects=previousProjects;
  vi.resetAllMocks();
});

it("opens from the keyboard, returns focus on Escape and patches only priority",async()=>{
  await show();
  const priority=trigger("priority");
  priority.focus();
  await fireEvent.keyDown(priority,{key:"ArrowDown"});
  const normal=screen.getByRole("menuitem",{name:/Normal/});
  expect(normal).toHaveFocus();
  await fireEvent.keyDown(normal,{key:"ArrowUp"});
  const high=screen.getByRole("menuitem",{name:/High/});
  expect(high).toHaveFocus();
  await fireEvent.keyDown(high,{key:"Escape"});
  expect(priority).toHaveFocus();
  expect(priority).toHaveAttribute("aria-expanded","false");
  expect(write).not.toHaveBeenCalled();
  const menu=await open("priority");
  await fireEvent.click(menu.getByRole("menuitem",{name:/Urgent/}));
  expectChange({property:"priority",ticket:{priority:2}});
  expect(work.page).toBe("tickets");
});

it("offers only repositories in scope, respecting stack membership and exclusions",async()=>{
  await show();
  const menu=await open("project");
  expect(menu.getAllByRole("menuitem").map(b=>b.textContent?.trim())).toEqual(["Storefront","Backend"]);
  await fireEvent.click(menu.getByRole("menuitem",{name:"Backend"}));
  expectChange({property:"project",text:"api"});
});

it("searches long project menus and commits only a matching in-scope result on Enter",async()=>{
  store.projects=[...store.projects,...Array.from({length:7},(_,i)=>({
    name:"app-"+i,label:"Store "+i,stack:"suite",
  } as ProjectInfo))];
  await show();
  const menu=await open("project");
  const search=menu.getByLabelText("Find project");
  expect(search).toHaveFocus();
  await fireEvent.input(search,{target:{value:"Excluded"}});
  await fireEvent.keyDown(search,{key:"Enter"});
  expect(write).not.toHaveBeenCalled();
  expect(menu.getByText("No matches")).toBeVisible();
  await fireEvent.input(search,{target:{value:"store 5"}});
  await fireEvent.keyDown(search,{key:"Enter"});
  expectChange({property:"project",text:"app-5"});
});

it("checks access and pins the destination assignee revision when editing details",async()=>{
  await show("details");
  const menu=await open("assignee");
  const current=menu.getByRole("menuitem",{name:"Delivery",current:true});
  expect(current.firstElementChild).toHaveClass("assignee");
  expect(current.lastElementChild?.querySelector("svg")).toBeTruthy();
  expect(menu.getByRole("menuitem",{name:"Quality"}).lastElementChild).toHaveTextContent("Quality");
  expect(menu.getByRole("menuitem",{name:/Mobile.*No access/})).toBeDisabled();
  expect(menu.getByRole("menuitem",{name:/Offline.*Paused/})).toBeDisabled();
  write.mockResolvedValueOnce(snapshot({manager:"m2",rev:8},2));
  await fireEvent.click(menu.getByRole("menuitem",{name:"Quality"}));
  expectChange({property:"assignee",text:"m2",recipientRev:8});
  await waitFor(()=>expect(work.managerID).toBe("m2"));
  expect(work.page).toBe("ticket");
  expect(trigger("assignee")).toHaveTextContent("Quality");
});

it("changes the worker next to Start without launching a session",async()=>{
  await show("details");
  expect(screen.getByRole("complementary",{name:"Ticket properties"}).querySelector('[data-property="agent"]')).toBeNull();
  await fireEvent.click(screen.getByRole("button",{name:"Ticket properties"}));
  const agent=trigger("agent");
  expect(agent.parentElement).toHaveTextContent("Start 1 session");
  const menu=await open("agent");
  await fireEvent.keyDown(menu.getByRole("menuitem",{name:"Project default"}),{key:"Escape"});
  expect(agent).toHaveFocus();
  expect(write).not.toHaveBeenCalled();
  const reopened=await open("agent");
  await fireEvent.click(reopened.getByRole("menuitem",{name:"Codex"}));
  expectChange({property:"agent",text:"codex"});
});

it("stages label changes until Save and discards cancelled edits",async()=>{
  await show();
  const first=await open("labels");
  await fireEvent.click(first.getByRole("button",{name:"Remove Release"}));
  await fireEvent.click(first.getByRole("button",{name:"Cancel"}));
  expect(write).not.toHaveBeenCalled();
  const second=await open("labels");
  expect(second.getByRole("button",{name:"Remove Release"})).toBeVisible();
  const input=second.getByLabelText("Find or create label");
  await fireEvent.input(input,{target:{value:"  UX  "}});
  await fireEvent.keyDown(input,{key:"Enter"});
  expect(write).not.toHaveBeenCalled();
  await fireEvent.click(second.getByRole("button",{name:"Save labels"}));
  expectChange({property:"labels",ticket:{labels:["Release","UX"]}});
});

it("starts from the ticket ID column only after confirming the selected worker",async()=>{
  await show();
  const start=screen.getByRole("button",{name:"Start LOL-42"});
  const title=screen.getByRole("button",{name:"LOL-42 Test checkout"});
  expect(start).toHaveAttribute("aria-haspopup","dialog");
  expect(start.compareDocumentPosition(trigger("priority")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(title).not.toContainElement(start);
  start.focus();
  await fireEvent.click(start);
  const dialog=await screen.findByRole("dialog",{name:"Start work?"});
  expect(within(dialog).getByRole("list",{name:"Approved scope"})).toHaveTextContent("LOL-42 · Test checkout");
  await fireEvent.keyDown(dialog,{key:"Escape"});
  expect(start).toHaveFocus();
  expect(write).not.toHaveBeenCalled();
  await fireEvent.click(start);
  write.mockResolvedValueOnce(snapshot({state:"ready",rev:8},2));
  await fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button",{name:"Start work"}));
  expectChange({op:"start"});
  await waitFor(()=>expect(start).not.toBeInTheDocument());
  expect(work.page).toBe("tickets");
  await fireEvent.click(screen.getByRole("button",{name:"LOL-42 Test checkout"}));
  expect(work.ticketID).toBe("LOL-42");
});

it("keeps the ID on rows that cannot start from the list",async()=>{
  const items=[
    {state:"running"}, {manager:"m4"}, {brief:""}, {link:"linear:assigned"}, {link:"goal:one"},
    {projects:["suite"]}, {parent:"LOL-42"}, {manager:"former"}, {state:"failed"}, {},
  ].map((patch,i)=>({...ticket,id:"LOL-"+(42+i),...patch}));
  read.mockResolvedValue(JSON.stringify({version:1,managers,tickets:items}));
  work.go("tickets");
  render(WorkWorkspace);
  const only=await screen.findByRole("button",{name:"Start LOL-51"});
  expect(screen.getAllByRole("button",{name:/^Start LOL-/})).toEqual([only]);
  work.editText(work.byID.get("LOL-51")!,"brief","Uncommitted instructions");
  await waitFor(()=>expect(only).not.toBeInTheDocument());
  expect(write).not.toHaveBeenCalled();
});

it.each(["list","details"] as const)("routes status changes from %s through the same start confirmation",async from=>{
  await show(from);
  const page=work.page;
  const id=work.ticketID;
  const status=trigger("status");
  const menu=await open("status");
  await fireEvent.click(menu.getByRole("menuitem",{name:/Start work/}));
  const first=await screen.findByRole("dialog");
  expect(work.page).toBe(page);
  expect(work.ticketID).toBe(id);
  await fireEvent.keyDown(first,{key:"Escape"});
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(work.page).toBe(page);
  expect(status).toHaveFocus();
  const reopened=await open("status");
  await fireEvent.click(reopened.getByRole("menuitem",{name:/Start work/}));
  const dialog=within(await screen.findByRole("dialog"));
  expect(dialog.getByRole("list",{name:"Approved scope"})).toHaveTextContent("Storefront");
  expect(dialog.getByRole("checkbox",{name:/Retry once/})).not.toBeChecked();
  expect(write).not.toHaveBeenCalled();
  await fireEvent.click(dialog.getByRole("button",{name:"Start work"}));
  expectChange({op:"start"});
  expect(work.page).toBe(page);
  expect(work.ticketID).toBe(id);
});

it("requires manual evidence instead of allowing an arbitrary status write",async()=>{
  await show();
  const menu=await open("status");
  await fireEvent.click(menu.getByRole("menuitem",{name:/Mark done/}));
  const dialog=within(await screen.findByRole("dialog"));
  expect(work.page).toBe("tickets");
  const mark=dialog.getByRole("button",{name:"Mark done"});
  expect(mark).toBeDisabled();
  expect(write).not.toHaveBeenCalled();
  await fireEvent.input(dialog.getByLabelText("What did you check?"),{target:{value:"Verified cart totals"}});
  await fireEvent.click(mark);
  expectChange({op:"done",text:"Verified cart totals",session:""});
  await waitFor(()=>expect(screen.queryByRole("dialog")).toBeNull());
  expect(work.page).toBe("tickets");
});

it("keeps the filtered list mounted when dismissing and accepting cancellation",async()=>{
  await show();
  const search=screen.getByLabelText("Search tickets");
  await fireEvent.input(search,{target:{value:"checkout"}});
  for (const accept of [false,true]) {
    const menu=await open("status");
    await fireEvent.click(menu.getByRole("menuitem",{name:/Cancel ticket/}));
    const dialog=await screen.findByRole("dialog",{name:"Cancel ticket?"});
    expect(dialog).toHaveTextContent(ticket.id+" · "+ticket.title);
    expect(work.page).toBe("tickets");
    if (accept) write.mockResolvedValueOnce(snapshot({state:"cancelled",rev:8},2));
    await fireEvent.click(within(dialog).getByRole("button",{name:accept ? "Cancel ticket" : "Cancel"}));
    expect(screen.getByLabelText("Search tickets")).toBe(search);
    expect(search).toHaveValue("checkout");
    expect(work.page).toBe("tickets");
    if (!accept) expect(write).not.toHaveBeenCalled();
  }
  expectChange({op:"cancel"});
});

it.each([{rev:8},{id:"LOL-91"}])("rejects stale evidence after a refresh changes %j",async patch=>{
  await show("list",{state:"running"});
  const status=trigger("status");
  const menu=await open("status");
  await fireEvent.click(menu.getByRole("menuitem",{name:/Move to review/}));
  const dialog=within(await screen.findByRole("dialog"));
  const evidence=dialog.getByLabelText("What did you check?");
  await fireEvent.input(evidence,{target:{value:"Verified cart totals"}});
  const send=dialog.getByRole("button",{name:"Record for review"});
  expect(send).toBeEnabled();
  work.data=parseWork(snapshot({state:"running",...patch},2));
  await dialog.findByText(/The ticket changed/);
  expect(send).toBeDisabled();
  await fireEvent.keyDown(evidence,{key:"Escape"});
  expect(screen.queryByRole("dialog")).toBeNull();
  if ("rev" in patch) expect(status).toHaveFocus();
  expect(work.page).toBe("tickets");
  expect(write).not.toHaveBeenCalled();
});

it("keeps status decisions with the goal when a ticket is handed off",async()=>{
  await show("list",{link:"goal:123",state:"review"});
  const menu=await open("status");
  expect(menu.getByText(/Manage this ticket from its goal/)).toBeVisible();
  expect(menu.queryByRole("menuitem",{name:/Mark done/})).toBeNull();
  expect(write).not.toHaveBeenCalled();
});

it("blocks an open menu when a refresh replaces the displayed revision",async()=>{
  await show();
  const menu=await open("status");
  expect(menu.getByRole("menuitem",{name:/Start work/})).toBeEnabled();
  work.data=parseWork(snapshot({rev:8},2));
  await screen.findByText(/This ticket changed/);
  expect(menu.queryByRole("menuitem")).toBeNull();
  expect(confirm.request).toBeNull();
  expect(write).not.toHaveBeenCalled();
});

it("does not offer worker changes after a launch",async()=>{
  await show("list",{state:"running",sessions:["web-1"]});
  const menu=await open("project");
  expect(menu.getByText(/fixed after launch/)).toBeVisible();
  expect(menu.queryByRole("menuitem")).toBeNull();
  expect(write).not.toHaveBeenCalled();
});
