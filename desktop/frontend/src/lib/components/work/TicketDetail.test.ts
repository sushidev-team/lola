import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/svelte";
import { createRawSnippet } from "svelte";
import { work, parseWork } from "$lib/work.svelte";
import { confirm } from "$lib/confirm.svelte";
import { DaemonService } from "@bindings/desktop";
import ConfirmDialog from "../ConfirmDialog.svelte";
import WorkWorkspace from "./WorkWorkspace.svelte";
import TicketHeader from "./TicketHeader.svelte";
import TicketDetail from "./TicketDetail.svelte";
import { ticketActivity, ticketText } from "./ticketDetail";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService: { Work:vi.fn(), WorkChange: vi.fn() },
}));

const manager = {id:"m1",name:"Security",all:true,rev:1,instructions:"Manager instructions",routine:"Daily review"};
const at="2026-03-04T13:00:00Z";
const first = {
  id:"LOL-7",title:"Refresh dependencies",brief:"Use 2.8.1.",criteria:"Update the lockfile. Run tests. Verify the application still starts.",
  priority:1, state:"draft", projects:["api"],manager:manager.id, attempts:0,limit:2,rev:3,created:at,updated:at,
  labels:["Dependencies","Maintenance"],agent:"codex",delivery:"pr",
};
const events=[
  {id:1,at,manager:manager.id,ticket:"",kind:"proposal",text:first.title},
  {id:2,at,manager:manager.id,ticket:first.id,kind:"plan",text:first.title},
  {id:3,at,manager:manager.id,ticket:first.id,kind:"decision",proposalId:1,text:"Created Lola draft · "+first.title},
  {id:4,at,manager:manager.id,ticket:first.id,kind:"decision",text:"A later decision"},
];
const snapshot=JSON.stringify({version:1,managers:[manager],tickets:[first,
  {...first,id:"LOL-8",projects:["web"]},{...first,id:"LOL-9"}],events});
const write=vi.mocked(DaemonService.WorkChange);
const menuButton=createRawSnippet(()=>({render:()=>"<span></span>"}));

function header() {
  render(TicketHeader,{ticket:work.ticket!,manager:work.manager!,menuButton,inert:false,details:false,toggle:vi.fn()});
}

beforeEach(()=>{
  work.reset();
  work.data=parseWork(snapshot);
  work.go("tickets");
  work.filters.project="api";
  work.open(work.data.tickets[0]);
  vi.mocked(DaemonService.Work).mockResolvedValue(snapshot);
  write.mockResolvedValue(snapshot);
});
afterEach(()=>{
  cleanup();
  confirm.cancel();
  work.reset();
  vi.resetAllMocks();
});

it("shows one title, lists sentences individually, and links the originating proposal",async()=>{
  render(TicketDetail,{ticket:work.ticket!,phone:false,openSession:vi.fn()});
  expect(screen.getByRole("heading",{level:1})).toHaveTextContent(first.title);
  expect(screen.getAllByRole("listitem").map(li=>li.textContent)).toEqual([
    "Update the lockfile.", "Run tests.", "Verify the application still starts.",
  ]);
  expect(ticketActivity(work.events,work.ticket!).map(e=>e.id)).toEqual([4]);
  expect(work.ticket?.criteria).toBe(first.criteria);
  await fireEvent.click(screen.getByRole("button",{name:"View original suggestion"}));
  expect(work.page).toBe("chat");
  expect(work.focusEvent).toBe(1);
});

it("keeps supplied Markdown intact and separates long prose at sentence boundaries",()=>{
  const text="## Tasks\n\n- Release 2.8.1.\n- Verify the result.";
  expect(ticketText(text,true)).toBe(text);
  const prose="Keep version 2.8.1 in the lockfile. "+"Use the same path for each dependency. ".repeat(8);
  expect(ticketText(prose)).toContain(".\n\nUse");
  expect(ticketText(prose).replace(/\s+/g," ")).toBe(prose.trim());
});

it("keeps ticket-specific properties and useful activity without repeating the title or manager settings", async()=>{
  render(WorkWorkspace);
  await fireEvent.click(await screen.findByRole("button",{name:"Ticket properties"}));
  const sidebar=within(screen.getByRole("complementary",{name:"Ticket properties"}));
  for (const value of ["Properties","Assignee","Security","High","Dependencies","Maintenance","Delivery","Open pull request","Created"]) {
    expect(sidebar.getByText(value)).toBeInTheDocument();
  }
  for (const field of ["Worker","Agent","Base branch","Environment","Launches","Codex"]) {
    expect(sidebar.queryByText(field)).toBeNull();
  }
  expect(sidebar.queryByText("Manager instructions")).toBeNull();
  expect(sidebar.queryByText("Automations")).toBeNull();
  expect(screen.queryByText(/Created Lola draft/)).toBeNull();
  expect(screen.getAllByText(first.title)).toHaveLength(1);
  expect(screen.getByText("A later decision")).toBeInTheDocument();
});

it("keeps agent choice on unstarted subtasks and starts the plan from its parent",async()=>{
  const child={...first,id:"LOL-42",parent:first.id,delivery:""};
  work.data=parseWork(JSON.stringify({version:2,managers:[manager],tickets:[first,child]}));
  work.open(work.data.tickets[1]);
  header();
  expect(screen.queryByRole("button",{name:/^Start /})).toBeNull();
  await fireEvent.click(screen.getByRole("button",{name:"Change agent for LOL-42"}));
  expect(screen.getByRole("menuitem",{name:"Codex",current:true})).toBeVisible();
  expect(write).not.toHaveBeenCalled();
});

it("steps only through the filtered ticket list and keeps its return path",async()=>{
  header();
  expect(screen.getByRole("button",{name:"Previous ticket"})).toBeDisabled();
  await fireEvent.click(screen.getByRole("button",{name:"Next ticket"}));
  expect(work.ticketID).toBe("LOL-9");
  expect(screen.getByRole("button",{name:"Next ticket"})).toBeDisabled();
  await fireEvent.click(screen.getByRole("button",{name:"Previous ticket"}));
  expect(work.ticketID).toBe(first.id);
  work.back();
  expect(work.page).toBe("tickets");
  expect(work.filters.project).toBe("api");
});

it("offers retry only inside Start, unchecked each time, and pins the reviewed revision",async()=>{
  header();
  render(ConfirmDialog);
  expect(screen.queryByRole("checkbox")).toBeNull();
  const start = screen.getByRole("button",{name:"Start 1 session"});
  await fireEvent.click(start);
  const retry=screen.getByRole("checkbox",{name:/Retry once/});
  expect(retry).not.toBeChecked();
  await fireEvent.click(retry);
  await fireEvent.click(screen.getByRole("button",{name:"Cancel"}));
  expect(write).not.toHaveBeenCalled();
  await fireEvent.click(start);
  const dialog=within(screen.getByRole("dialog"));
  const scope=dialog.getByRole("list",{name:"Approved scope"});
  expect(scope).toHaveTextContent(first.title);
  expect(scope).toHaveTextContent("Codex");
  expect(dialog.getByRole("checkbox")).not.toBeChecked();
  await fireEvent.click(dialog.getByRole("checkbox"));
  work.data=parseWork(snapshot.replace('"rev":3','"rev":4').replace(first.title,"Changed title"));
  expect(scope).toHaveTextContent(first.title);
  await fireEvent.click(dialog.getByRole("button",{name:"Start work"}));
  expect(JSON.parse(write.mock.calls[0][0])).toMatchObject({op:"start",ticketId:first.id,rev:3,retryOnce:true});
});

it("keeps manual verification available without starting a worker",async()=>{
  header();
  await fireEvent.click(screen.getByRole("button",{name:"More ticket actions"}));
  await fireEvent.click(screen.getByRole("menuitem",{name:"Verify manually"}));
  const dialog=within(screen.getByRole("dialog"));
  const button=dialog.getByRole("button",{name:"Mark done"});
  expect(button).toBeDisabled();
  await fireEvent.input(dialog.getByLabelText("What did you check?"),{target:{value:"Manual checks passed"}});
  await fireEvent.click(button);
  expect(JSON.parse(write.mock.calls[0][0])).toMatchObject({op:"done",ticketId:first.id,rev:3,text:"Manual checks passed"});
});

it("waits for edits to a subtask before starting its parent plan",()=>{
  work.data=parseWork(JSON.stringify({version:2,managers:[manager],tickets:[
    first,{...first,id:"LOL-8",parent:first.id,title:"Change dependency"}
  ]}));
  const child=work.byID.get("LOL-8")!;
  work.editText(child,"brief","Do this part first");
  header();
  render(TicketDetail,{ticket:work.ticket!,phone:false,openSession:vi.fn()});
  expect(screen.getByRole("button",{name:"Start 1 session"})).toBeDisabled();
  expect(screen.getByText("Save or discard changes to LOL-8 before starting.")).toBeVisible();
});
