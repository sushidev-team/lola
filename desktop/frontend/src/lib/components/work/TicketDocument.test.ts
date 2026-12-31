import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { confirm } from "$lib/confirm.svelte";
import { work, parseWork } from "$lib/work.svelte";
import { tick } from "svelte";
import { TextSelection } from "prosemirror-state";
import { activeFormats, documentState, formatting, pasteText, serializeDocument } from "./ticketMarkdown";
import { ticketActivity } from "./ticketDetail";
import ConfirmDialog from "../ConfirmDialog.svelte";
import WorkWorkspace from "./WorkWorkspace.svelte";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService:{Work:vi.fn(),WorkChange:vi.fn()},
}));

const original = {id:"LOL-7",title:"Refresh dependencies",brief:"Use **version 2.8** with `npm`.",
  criteria:"Update the lockfile. Run tests.",state:"draft",manager:"m1",projects:["web"],labels:["Maintenance"],rev:3,
  priority:1,attempts:0,limit:4,agent:"codex",created:"2026-03-04T13:00:00Z",updated:"2026-03-04T13:00:00Z"};
const payload = (changes:object={}, version=1) => JSON.stringify({
  version,managers:[{id:"m1",name:"Security",all:true,rev:1}],tickets:[{...original,...changes}],events:[],
});
const write = vi.mocked<(payload:string)=>Promise<string>>(DaemonService.WorkChange);
const read = vi.mocked(DaemonService.Work);
const title = ()=>screen.getByRole("textbox",{name:"Ticket title"});
const description = ()=>screen.findByRole("textbox",{name:"Description"},{timeout:5000});
const send = (i=0)=>JSON.parse(write.mock.calls[i][0]);
async function rename(text:string) {
  title().focus();
  title().textContent=text;
  await fireEvent.input(title());
}
async function mount(initial:object={}) {
  read.mockResolvedValue(payload(initial));
  work.go("ticket",original.manager,original.id);
  render(WorkWorkspace);
  render(ConfirmDialog);
  await screen.findByRole("heading",{level:1});
}

beforeEach(()=>{
  work.reset();
  write.mockImplementation(json=>{
    const change=JSON.parse(json);
    return Promise.resolve(payload({...change.ticket,rev:change.rev+1},change.rev));
  });
});
afterEach(()=>{
  cleanup();
  confirm.cancel();
  work.reset();
  vi.resetAllMocks();
});

it("renders editable formatted text in place and leaves the original prose untouched on focus",async()=>{
  await mount();
  const box=await description();
  expect(box.isContentEditable || box.getAttribute("contenteditable")==="true").toBe(true);
  expect(box.querySelector("strong")).toHaveTextContent("version 2.8");
  expect(box.querySelector("code")).toHaveTextContent("npm");
  expect(screen.getByRole("textbox",{name:"Acceptance criteria"}).querySelectorAll("li")).toHaveLength(2);
  expect(screen.queryByRole("button",{name:"Edit ticket"})).toBeNull();
  title().focus();
  title().blur();
  await tick();
  expect(write).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByRole("button",{name:"More ticket actions"}));
  expect(await screen.findByRole("menuitem",{name:"Ticket settings"})).toBeVisible();
});

it("commits just the three text fields on Enter, keeping read-only fields and the original criteria",async()=>{
  await mount();
  await description();
  await rename("Refresh the web dependencies");
  expect(screen.queryByRole("button",{name:/^Start /})).toBeNull();
  await fireEvent.keyDown(title(),{key:"Enter"});
  await waitFor(()=>expect(work.ticket?.rev).toBe(4));
  expect(write).toHaveBeenCalledTimes(1);
  expect(send()).toMatchObject({op:"setContent",ticketId:"LOL-7",rev:3});
  expect(send().ticket).toEqual({title:"Refresh the web dependencies",brief:original.brief,criteria:original.criteria});
  expect(work.ticketEdits[original.id]).toBeUndefined();
  expect(screen.getByRole("button",{name:/^Start /})).toBeVisible();
});

it("allows clearing the brief and entering new criteria, saves on blur, and drops edits with Escape",async()=>{
  await mount();
  await description();
  await rename("Temporary title");
  await fireEvent.keyDown(title(),{key:"Escape"});
  expect(work.ticketID).toBe(original.id);
  expect(title()).toHaveTextContent(original.title);
  expect(write).not.toHaveBeenCalled();
  await rename(" ");
  expect(screen.getByRole("button",{name:"Save changes"})).toBeDisabled();
  title().blur();
  await tick();
  expect(write).not.toHaveBeenCalled();
  await rename("New name");
  work.editText(work.ticket!,"brief","");
  work.editText(work.ticket!,"criteria","- Coverage");
  title().blur();
  await waitFor(()=>expect(write).toHaveBeenCalledTimes(1));
  expect(send().ticket).toEqual({title:"New name",brief:"",criteria:"- Coverage"});
});

it("keeps local edits through a remote change and needs a fresh review to replace it",async()=>{
  await mount();
  await description();
  await rename("Local");
  read.mockResolvedValue(payload({rev:4,title:"Remote"},2));
  await work.refresh();
  await tick();
  expect(title()).toHaveTextContent("Local");
  const saved=screen.getByRole("button",{name:"View saved text",expanded:false});
  await fireEvent.click(saved);
  expect(saved).toHaveAttribute("aria-expanded","true");
  expect(screen.getByText("Remote")).toBeVisible();
  expect(await work.saveText(original.id)).toBe(false);
  await fireEvent.click(screen.getByRole("button",{name:"Keep my edits…"}));
  expect(write).not.toHaveBeenCalled();
  expect(screen.getByRole("dialog")).toHaveTextContent("Remote");
  await fireEvent.click(screen.getByRole("button",{name:"Replace ticket text"}));
  await waitFor(()=>expect(work.ticket?.title).toBe("Local"));
  expect(send().rev).toBe(4);
});

it("retains a failed save, including across ticket navigation, and reuses the request on retry",async()=>{
  await mount();
  await description();
  write.mockRejectedValueOnce(new Error("Daemon offline"));
  await rename("Keep my work");
  await fireEvent.click(screen.getByRole("button",{name:"Save changes"}));
  await screen.findByText(/Daemon offline/);
  work.go("tickets");
  await tick();
  work.open(work.byID.get(original.id)!);
  await tick();
  expect(title()).toHaveTextContent("Keep my work");
  await fireEvent.click(screen.getByRole("button",{name:"Save changes"}));
  await waitFor(()=>expect(work.ticket?.rev).toBe(4));
  expect(send(1).request).toBe(send().request);
});

it("keeps typing during a pending save and rebases onto its own acknowledged revision",async()=>{
  work.data=parseWork(payload());
  work.loaded=true;
  const t=work.byID.get(original.id)!;
  let finish!:(s:string)=>void;
  write.mockImplementationOnce(()=>new Promise<string>(resolve=>{finish=resolve;}));
  work.editText(t,"brief","A");
  const save=work.saveText(t.id);
  work.editText(t,"brief","A longer sentence");
  finish(payload({brief:"A",rev:4},2));
  expect(await save).toBe(false);
  expect(work.ticketEdits[t.id]).toMatchObject({rev:4,content:{brief:"A longer sentence"}});
  expect(await work.saveText(t.id)).toBe(true);
  expect(send(1)).toMatchObject({rev:4,ticket:{brief:"A longer sentence"}});
});

it.each([{state:"running"},{state:"ready"},{state:"done"},{link:"goal:123"}])("keeps execution-owned text read-only %s",async changes=>{
  await mount(changes);
  expect(screen.queryByRole("textbox",{name:"Ticket title"})).toBeNull();
  expect(screen.queryByRole("textbox",{name:"Description"})).toBeNull();
});

it("does not reactivate old ticket receipts when renaming the ticket",()=>{
  const ticket=parseWork(payload({title:"Renamed"})).tickets[0];
  const base={ticket:ticket.id,manager:ticket.manager,session:"",at:ticket.created};
  const activity=ticketActivity([{...base,id:1,kind:"plan",text:original.title},
    {...base,id:2,kind:"decision",text:"Created Lola draft · "+original.title,proposalId:5},
    {...base,id:3,kind:"decision",text:"Later note"}],ticket);
  expect(activity.map(e=>e.id)).toEqual([3]);
});

it("applies formatting, undo-friendly lists and code to the selection, with no executable HTML",async()=>{
  const text="Welcome back";
  for (const action of formatting) {
    let state=documentState(text);
    state=state.apply(state.tr.setSelection(TextSelection.create(state.doc,1,text.length+1)));
    expect(action.command(state,tr=>{state=state.apply(tr)})).toBe(true);
    expect(activeFormats(state)).toContain(action.type);
    const saved=serializeDocument(state.doc);
    expect(saved).not.toBe(text);
    expect(documentState(saved).doc.textContent).toBe(text);
  }
  await mount({brief:'<img src="https://invalid.test/image"> ![photo](https://invalid.test/pixel) [Open](javascript:alert(1)) [Docs](https://example.org)'});
  const box=await description();
  expect(box.querySelector("img, a, script, iframe, svg")).toBeNull();
  expect(box.querySelector('[data-url="https://example.org"]')).toHaveTextContent("Docs");
  expect(box.querySelector('[data-url^="javascript:"]')).toBeNull();
});

it("pastes Markdown descriptions as a safe editable document and keeps code literal",()=>{
  let state=documentState("");
  state=state.apply(pasteText("**Title**\n\n- One\n- Two",state));
  expect(state.doc.firstChild?.firstChild?.marks[0].type.name).toBe("strong");
  expect(state.doc.lastChild?.type.name).toBe("bullet_list");
  state=documentState("```\ncode\n```");
  state=state.apply(pasteText("**literal**",state));
  expect(state.doc.textContent).toContain("**literal**");
});

it("saves the next submitted edit after an in-flight save, without replaying duplicate blurs",async()=>{
  work.data=parseWork(payload());
  work.loaded=true;
  const t=work.byID.get(original.id)!;
  let finish!:(s:string)=>void;
  write.mockImplementationOnce(()=>new Promise<string>(resolve=>{finish=resolve;}));
  work.editText(t,"brief","First change");
  const save=work.saveText(t.id);
  work.editText(t,"title","Second change");
  const next=work.saveText(t.id);
  void work.saveText(t.id);
  expect(write).toHaveBeenCalledTimes(1);
  finish(payload({brief:"First change",rev:4},2));
  expect(await next).toBe(true);
  expect(await save).toBe(true);
  expect(write).toHaveBeenCalledTimes(2);
  expect(send(1)).toMatchObject({rev:4,ticket:{brief:"First change",title:"Second change"}});
  expect(work.ticketEdits[t.id]).toBeUndefined();
});

it("leaves a failed follow-up in the editor and never starts a stale copy",async()=>{
  work.data=parseWork(payload());
  work.loaded=true;
  const t=work.byID.get(original.id)!;
  write.mockRejectedValueOnce(new Error("Disconnected"));
  work.editText(t,"brief","Updated scope");
  const save=work.saveText(t.id);
  work.editText(t,"title","Second change");
  void work.saveText(t.id);
  expect(await save).toBe(false);
  work.startTickets([t]);
  expect(confirm.request).toBeFalsy();
  expect(write).toHaveBeenCalledTimes(1);
  expect(work.ticketEdits[t.id]).toMatchObject({rev:3,content:{brief:"Updated scope",title:"Second change"}});
});
