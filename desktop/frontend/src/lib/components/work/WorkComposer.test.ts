import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { store, type ProjectInfo } from "$lib/store.svelte";
import { parseWork, work } from "$lib/work.svelte";
import WorkThread from "./WorkThread.svelte";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService: { WorkChange: vi.fn() },
}));

const manager = {id:"m1",name:"Delivery",projects:["suite","api"],exclude:["private"],rev:3};
const peer = {id:"m2",name:"Release watch",projects:["private"],rev:8};
const ticket = {id:"LOL-42",manager:"m1",projects:["api"],state:"draft",title:"A ticket",rev:5};
const raw = JSON.stringify({version:1,managers:[manager,peer,{...peer,id:"m3",name:"Paused",paused:true}],tickets:[ticket]});
const write = vi.mocked(DaemonService.WorkChange);
const payload = (index=0) => JSON.parse(write.mock.calls[index][0]);
const button = (name:string) => screen.getByRole("button",{name});
const message = () => screen.getByRole("textbox",{name:"Message Delivery"}) as HTMLTextAreaElement;
const thread = (phone=false) => render(WorkThread,{phone,openSession:vi.fn()});
const initialProjects = store.projects;

describe("Work conversation shortcuts", () => {
  beforeEach(() => {
    work.reset();
    work.data = parseWork(raw);
    work.go("chat",manager.id);
    store.projects = [
      {name:"suite",kind:"stack"}, {name:"web",label:"Storefront",stack:"suite"},
      {name:"api",label:"Orders API"},{name:"private",stack:"suite"},{name:"unrelated"},
    ] as ProjectInfo[];
    write.mockResolvedValue(raw);
  });
  afterEach(() => {
    cleanup();
    work.reset();
    store.projects=initialProjects;
    vi.resetAllMocks();
  });

  it("searches only in-scope repositories by display name or ID, then sends one comparison for review", async () => {
    thread();
    await fireEvent.input(message(),{target:{value:"Compare these two"}});
    await fireEvent.click(button("Attach project context"));
    const search=screen.getByRole("combobox",{name:"Search projects"});
    expect(search).toHaveFocus();
    const list=within(screen.getByRole("listbox",{name:"Projects"}));
    expect(list.getAllByRole("option")).toHaveLength(2);
    await fireEvent.input(search,{target:{value:"orders"}});
    expect(list.getAllByRole("option")).toHaveLength(1);
    expect(list.getByRole("option",{selected:true})).toHaveTextContent("Orders API");
    await fireEvent.keyDown(search,{key:"Enter"});
    expect(write).not.toHaveBeenCalled();
    expect(message()).toHaveValue("Compare these two");
    expect(message()).toHaveFocus();
    expect(screen.queryByRole("button",{name:"Ask another manager"})).toBeNull();
    expect(screen.getByText(/approved lessons/)).toBeVisible();
    await fireEvent.click(button("Edit paths for Orders API"));
    await fireEvent.input(screen.getByLabelText("Committed paths in Orders API"),{target:{value:"README.md\nsrc/"}});
    await fireEvent.click(button("Compare with another project"));
    await fireEvent.input(screen.getByRole("combobox"),{target:{value:"web"}});
    const second=screen.getByRole("option");
    expect(second).toHaveTextContent("Storefront");
    await fireEvent.click(second);
    expect(screen.queryByRole("button",{name:"Compare with another project"})).toBeNull();
    await fireEvent.click(button("Edit paths for Storefront"));
    await fireEvent.input(screen.getByLabelText("Committed paths in Storefront"),{target:{value:"."}});
    await fireEvent.click(button("Propose"));
    expect(payload()).toMatchObject({op:"propose",text:"Compare these two",managerId:"m1",rev:3,
      contextProject:"api",files:"README.md\nsrc/",compareProject:"web",compareFiles:"."});
    expect(payload()).not.toHaveProperty("recipient");
    await waitFor(()=>expect(message()).toHaveValue(""));
    expect(screen.queryByRole("group",{name:"Attached project context"})).toBeNull();
    expect(button("Ask another manager")).toBeEnabled();
  });

  it("removes just the token at the caret and keeps the remaining project's paths after removing the first", async () => {
    thread();
    await fireEvent.input(message(),{target:{value:"Check #api today",selectionStart:10,selectionEnd:10}});
    expect(screen.getByRole("option")).toHaveTextContent("Orders API");
    await fireEvent.keyDown(message(),{key:"Tab"});
    expect(message()).toHaveValue("Check today");
    expect(message().selectionStart).toBe(6);
    await fireEvent.input(message(),{target:{value:"Check today #sto"}});
    await fireEvent.keyDown(message(),{key:"Enter"});
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(button("Edit paths for Storefront"));
    const paths=screen.getByLabelText("Committed paths in Storefront");
    await fireEvent.input(paths,{target:{value:"a\nb\nc\nd\ne"}});
    expect(screen.getByRole("alert")).toHaveTextContent("four lines");
    expect(button("Send")).toBeDisabled();
    await fireEvent.input(paths,{target:{value:"src/"}});
    await fireEvent.click(button("Remove Orders API"));
    await fireEvent.click(button("Plan"));
    expect(payload()).toMatchObject({op:"plan",contextProject:"web",files:"src/"});
    expect(payload()).not.toHaveProperty("compareProject");
    expect(payload()).not.toHaveProperty("compareFiles");
  });

  it("keeps literal Markdown, issue references and dismissed shortcuts intact", async () => {
    thread();
    for (const value of ["# Heading","##","Check #123","https://example.test/#api","name@example.com"]) {
      await fireEvent.input(message(),{target:{value}});
      expect(screen.queryByRole("listbox")).toBeNull();
    }
    await fireEvent.input(message(),{target:{value:"Review #"}});
    await fireEvent.keyDown(message(),{key:"ArrowDown"});
    const selected=screen.getByRole("option",{selected:true});
    expect(selected).toHaveTextContent("Orders API");
    expect(message()).toHaveAttribute("aria-activedescendant",selected.id);
    await fireEvent.keyDown(message(),{key:"Enter",isComposing:true});
    expect(screen.getByRole("listbox")).toBeVisible();
    await fireEvent.keyDown(message(),{key:"Escape"});
    expect(message()).toHaveValue("Review #");
    expect(screen.queryByRole("listbox")).toBeNull();
    await fireEvent.keyDown(message(),{key:"Enter",shiftKey:true});
    expect(write).not.toHaveBeenCalled();
    await fireEvent.keyDown(message(),{key:"Enter"});
    expect(payload()).toMatchObject({op:"chat",text:"Review #"});
    expect(payload()).not.toHaveProperty("contextProject");
  });

  it("distinguishes equally named projects and never attaches one by leaving the toolbar search",async()=>{
    store.projects=[{name:"web",label:"API",stack:"suite"},{name:"api",label:"API"}] as ProjectInfo[];
    thread();
    await fireEvent.click(button("Attach project context"));
    await fireEvent.keyDown(screen.getByRole("combobox"),{key:"Tab"});
    expect(message()).toHaveFocus();
    expect(screen.queryByRole("group",{name:"Attached project context"})).toBeNull();
    await fireEvent.input(message(),{target:{value:"Look at #web"}});
    await fireEvent.keyDown(message(),{key:"Enter"});
    expect(button("Remove API (web)")).toBeVisible();
    await fireEvent.click(button("Send"));
    expect(payload()).toMatchObject({contextProject:"web",text:"Look at "});
  });

  it("keeps toolbar handoffs separate from the prompt and refuses a peer whose access changed",async()=>{
    thread();
    await fireEvent.input(message(),{target:{value:"Check this release"}});
    await fireEvent.click(button("Ask another manager"));
    const search=screen.getByRole("combobox",{name:"Search managers"});
    expect(screen.getAllByRole("option")).toHaveLength(1);
    await fireEvent.input(search,{target:{value:"watch"}});
    await fireEvent.keyDown(search,{key:"Enter"});
    expect(message()).toHaveValue("Check this release");
    work.data=parseWork(JSON.stringify({version:2,managers:[manager,{...peer,paused:true}]}));
    await waitFor(()=>expect(screen.getByRole("alert")).toHaveTextContent("unavailable manager"));
    await fireEvent.keyDown(message(),{key:"Enter"});
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(button("Remove manager"));
    expect(button("Attach project context")).toBeEnabled();
    expect(message()).toHaveValue("Check this release");
  });

  it("preserves context per thread, blocks lost access, and pins ticket settings from the first attachment", async () => {
    work.open(work.data.tickets[0]);
    const view=thread();
    expect(screen.queryByRole("button",{name:"Ask another manager"})).toBeNull();
    await fireEvent.click(button("Attach project context"));
    await fireEvent.click(screen.getByText("Storefront"));
    await fireEvent.input(message(),{target:{value:"Check the ticket"}});
    view.unmount();
    work.go("chat",manager.id);
    const chat=thread();
    expect(message()).toHaveValue("");
    expect(screen.queryByRole("button",{name:"Remove Storefront"})).toBeNull();
    chat.unmount();
    work.open(work.data.tickets[0]);
    thread();
    expect(message()).toHaveValue("Check the ticket");
    expect(button("Remove Storefront")).toBeVisible();
    work.data=parseWork(JSON.stringify({version:2,managers:[{...manager,projects:["api"],rev:4}],tickets:[ticket]}));
    await waitFor(()=>expect(button("Revise ticket")).toBeDisabled());
    await fireEvent.keyDown(message(),{key:"Enter"});
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(button("Remove Storefront"));
    await fireEvent.click(button("Use current revision"));
    await fireEvent.click(button("Revise ticket"));
    expect(payload()).toMatchObject({op:"plan",ticketId:"LOL-42",ticketRev:5,rev:4});
    expect(payload()).not.toHaveProperty("contextProject");
  });

  it("requires a separate send after picking a peer and shares only text", async () => {
    thread();
    await fireEvent.input(message(),{target:{value:"@Release watch Check CI"}});
    expect(screen.getAllByRole("option")).toHaveLength(1);
    await fireEvent.keyDown(message(),{key:"Enter"});
    expect(message()).toHaveValue("Check CI");
    expect(write).not.toHaveBeenCalled();
    expect(screen.queryByRole("button",{name:"Attach project context"})).toBeNull();
    await fireEvent.keyDown(message(),{key:"Enter",repeat:true});
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(button("Ask Release watch"));
    expect(payload()).toMatchObject({op:"handoff",managerId:"m1",recipient:"m2",recipientRev:8,text:"Check CI"});
    expect(payload()).not.toHaveProperty("contextProject");
    await waitFor(()=>expect(work.managerID).toBe("m2"));
  });

  it("retains a failed draft and keeps new typing when the retry succeeds",async()=>{
    thread();
    await fireEvent.input(message(),{target:{value:"Check #api"}});
    await fireEvent.keyDown(message(),{key:"Enter"});
    write.mockRejectedValueOnce(new Error("offline"));
    await fireEvent.click(button("Send"));
    await waitFor(()=>expect(work.error).toContain("offline"));
    expect(button("Remove Orders API")).toBeVisible();
    let done!:(raw:string)=>void;
    write.mockReturnValueOnce(new Promise(resolve=>done=resolve) as ReturnType<typeof DaemonService.WorkChange>);
    await fireEvent.click(button("Send"));
    await fireEvent.input(message(),{target:{value:"Next message"}});
    done(raw);
    await waitFor(()=>expect(work.saving).toBe(""));
    expect(message()).toHaveValue("Next message");
    expect(screen.queryByRole("button",{name:"Remove Orders API"})).toBeNull();
    expect(payload(1).request).toBe(payload().request);
  });

  it("shows a working manager on desktop while the phone remains read-only",()=>{
    work.data=parseWork(JSON.stringify({version:2,managers:[{...manager,busy:true}]}));
    const desktop=thread();
    const status=screen.getByRole("status");
    expect(status).toHaveTextContent("Delivery is working");
    expect(status.querySelector('[data-pose="working"]')).toBeTruthy();
    desktop.unmount();
    thread(true);
    expect(screen.getByRole("status")).toHaveTextContent("Delivery is working");
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("button",{name:"Attach project context"})).toBeNull();
  });
});
