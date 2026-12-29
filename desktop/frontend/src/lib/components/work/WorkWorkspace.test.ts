import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { nav } from "$lib/nav.svelte";
import { confirm } from "$lib/confirm.svelte";
import { managerAllows, parseWork, scopeOf, work } from "$lib/work.svelte";
import { outfit, outfits } from "./lola";
import { profiles } from "./profiles";
import { customKey, generateCharacter } from "./character";
import LolaRig from "./LolaRig.svelte";
import WorkSidebar from "./WorkSidebar.svelte";
import WorkWorkspace from "./WorkWorkspace.svelte";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService: { Work: vi.fn(), WorkChange: vi.fn() },
}));

const manager = { id:"m1", name:"Delivery", rev:13, projects:["web","api"] };
const root = { id:"LOL-1", title:"Roll out sign-in", projects:["web","api"], state:"draft", manager:"m1", limit:4, attempts:0, rev:7 };
const child = { ...root, id:"LOL-2", title:"Add endpoint", brief:"Add the API", criteria:"Test passes", parent:"LOL-1", projects:["api"] };
const raw = JSON.stringify({ version:1, managers:[manager], tickets:[root,child], events: null });
const read = vi.mocked(DaemonService.Work);
const write = vi.mocked(DaemonService.WorkChange);
const payload = () => JSON.parse(write.mock.calls[0][0]);

describe("Work", () => {
  beforeEach(() => {
    work.reset();
    read.mockResolvedValue(raw);
    write.mockResolvedValue(raw);
  });
  afterEach(() => {
    cleanup();
    work.reset();
    confirm.cancel();
    vi.resetAllMocks();
  });

  it("matches all six Lola outfits and honors manual choices", () => {
    expect(profiles.map(p => outfits[outfit(p.name,p.purpose)]).sort()).toEqual([...outfits].sort());
    expect(outfits[outfit("Security")]).toBe("Debugging");
    expect(outfit("Max","Investigate incidents")).toBe(4);
    expect(outfit("Delivery","",6)).toBe(5);
  });

  it("keeps the beard and hat on the neck and the long staff in the hand across poses", async () => {
    const design = generateCharacter(customKey("Hill guide","",0));
    const gear = {hat:"pointed",hatColor:"#697489",beard:"long",beardColor:"#faf9f2",
      outfit:"cloak",prop:"walkingStaff",cloth:"#999faf",trim:"#abede6"} as const;
    const scene = {gear,layers:[],frames:[[65,-23,0,0,0,0],[70,-40,70,25,5,8],[66,-35,-5,0,2,-3]]};
    const props = {row:6,design,scene,sample:.4};
    const {container,rerender} = render(LolaRig,{...props,pose:"idle"});
    for (const pose of ["idle","working","thinking","done"] as const) {
      await rerender({...props,pose});
      const neck = container.querySelector('[data-joint="neck"]')!;
      expect(neck.querySelector('[data-costume="hat"]')?.getAttribute("fill")).toBe(gear.hatColor);
      expect(neck.querySelector('[data-costume="beard"]')?.getAttribute("fill")).toBe(gear.beardColor);
      const hand = container.querySelector('[data-joint="farShoulder"] [data-costume="prop"]')!.parentElement!;
      expect(hand.getAttribute("transform")).toMatch(/^rotate\(/);
      expect(hand.getAttribute("opacity")).toBe(pose==="idle" || pose==="working" ? "1" : "0");
    }
    await rerender({...props,pose:"idle",scene:{...scene,gear:{...gear,head:"screen"}}});
    expect(container.querySelector('[data-costume="beard"],[data-costume="hat"]')).toBeNull();
  });

  it("shows a local avatar and coalesces rapid edits before requesting artwork", async () => {
    work.go("settings");
    const {container}=render(WorkWorkspace);
    const field=await screen.findByLabelText("Name");
    const look=()=>container.querySelector("[aria-label='Customize avatar'] [data-outfit]")?.getAttribute("data-outfit");
    await fireEvent.input(field,{target:{value:"Technical writer"}});
    expect(screen.getByText(/Creating avatar/)).toBeTruthy();
    await fireEvent.input(field,{target:{value:"Updater"}});
    await waitFor(()=>expect(look()).toBe("Mechanic"),{timeout:4000});
    expect(container.querySelector("[data-generated=true] image")).toBeNull();
    expect(screen.getByText(/1 model call/)).toBeTruthy();
    await fireEvent.input(field,{target:{value:"Maintenance bot"}});
    await fireEvent.click(screen.getByLabelText("Customize avatar"));
    expect(screen.queryByText("Automatic")).toBeNull();
    await fireEvent.click(screen.getByText("Regenerate"));
    await waitFor(()=>expect(look()).toBe("Custom"),{timeout:4000});
    expect(screen.getByText(/1 model call/)).toBeTruthy();
    expect(write).not.toHaveBeenCalled();
  });

  it("renders a provider design before save and sends only the design fields",async()=>{
    work.go("settings");
    write.mockResolvedValue(JSON.stringify({layers:[{part:"hat",fill:"#aabbcc",points:[-30,30,0,-30,30,30]}],
      frames:[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}));
    const {container}=render(WorkWorkspace);
    const field=await screen.findByLabelText("Name");
    await fireEvent.input(field,{target:{value:"Sketch"}});
    await fireEvent.input(field,{target:{value:"Sketch artist"}});
    await waitFor(()=>expect(container.querySelector('[data-costume="hat"]')).toBeTruthy(),{timeout:5000});
    expect(payload()).toEqual({op:"previewAvatar",manager:{name:"Sketch artist",instructions:"",avatarBrief:"",avatarVariant:"",agent:""}});
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("shows a readable preview error and renders a gear-only retry", async () => {
    work.go("settings");
    const message = "The provider returned no usable artwork.";
    write.mockRejectedValueOnce(Object.assign(new Error(message), {name:"RuntimeError"}))
      .mockResolvedValueOnce(JSON.stringify({gear:{hat:"tricorn", eyes:"patch", cloth:"#002233", trim:"#ffaa33"},
        layers:null, frames:[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}));
    const {container}=render(WorkWorkspace);
    const field=await screen.findByLabelText("Name");
    await fireEvent.input(field,{target:{value:"Pirate"}});
    await screen.findByText(message, {}, {timeout:4000});
    await fireEvent.click(screen.getByText("Retry preview"));
    expect(screen.queryByText(message)).toBeNull();
    await waitFor(()=>expect(container.querySelector('[aria-label="Customize avatar"] [data-costume="eyes"]')).toBeTruthy(),{timeout:4000});
    expect(write).toHaveBeenCalledTimes(2);
    expect(JSON.parse(write.mock.calls[1][0]).manager.name).toBe("Pirate");
  });

  it("shows a newer form while an obsolete preview is still running",async()=>{
    work.go("settings");
    const scene=(form:string)=>JSON.stringify({gear:{form,effect:"stars",cloth:"#aaccee",trim:"#ffeedd"},
      layers:[],frames:[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]});
    let finish!:(value:string)=>void;
    write.mockReturnValueOnce(new Promise<string>(resolve=>finish=resolve) as ReturnType<typeof DaemonService.WorkChange>).mockResolvedValueOnce(scene("spirit"));
    const {container}=render(WorkWorkspace);
    const field=await screen.findByLabelText("Name");
    await fireEvent.input(field,{target:{value:"Automaton"}});
    await waitFor(()=>expect(write).toHaveBeenCalledTimes(1),{timeout:4000});
    await fireEvent.input(field,{target:{value:"Apparition"}});
    const form=()=>container.querySelector('[data-form="spirit"]');
    await waitFor(()=>expect(form()).toBeTruthy(),{timeout:4000});
    finish(scene("android"));
    await new Promise(resolve=>setTimeout(resolve,0));
    expect(form()).toBeTruthy();
  });

  it("replaces a pending custom avatar with its saved prop at rest", async () => {
    const custom={...manager,name:"Orchard",instructions:"Harvest"};
    const snapshot=(extra:object)=>parseWork(JSON.stringify({version:2,managers:[{...custom,...extra}]}));
    work.data=snapshot({avatarStatus:"running"});
    read.mockResolvedValue(JSON.stringify(work.data));
    const {container}=render(WorkSidebar);
    await waitFor(()=>expect(container.querySelector(".loading")).toBeTruthy());
    work.data=snapshot({scene:{gear:{hat:"brim",eyes:"patch",outfit:"vest",cloth:"#002233",trim:"#ffaa33"},layers:["prop","hat","face","leftShin","torso"].map(part=>({part,fill:"#ffaa33",points:[0,-30,30,30,-30,30]})),
      frames:[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}});
    await waitFor(()=>expect(container.querySelector('[data-pose="idle"] polygon[fill="#ffaa33"]')).toBeTruthy());
    expect(container.querySelector(".loading")).toBeNull();
    expect(container.querySelectorAll("[data-costume]")).toHaveLength(5);
    expect(container.querySelector('[data-joint="neck"] [data-costume="eyes"]')).toBeTruthy();
    expect(container.querySelector('[data-joint="hip"] [data-costume="leftShin"]')).toBeTruthy();
  });

  it("animates work, manager turns and successful replies, then rests", async () => {
    const { container } = render(WorkWorkspace);
    await screen.findByLabelText("Message Delivery");
    const pose = () => container.querySelector("header [data-pose]")?.getAttribute("data-pose");
    expect(pose()).toBe("idle");
    function update(busy:boolean, paused=false, replied=false) {
      const events = replied ? [{id:1,manager:"m1",ticket:"",kind:"reply",text:"Ready",at:new Date().toISOString(),session:""}] : [];
      work.data = parseWork(JSON.stringify({version:work.data.version+1, managers:[{...manager,busy,paused}],tickets:[root,{...child,state:"running"}],events}));
    }
    update(false);
    await waitFor(() => expect(pose()).toBe("working"));
    update(true);
    await waitFor(() => expect(pose()).toBe("thinking"));
    update(false,false,true);
    await waitFor(() => expect(pose()).toBe("done"));
    update(false,true,true);
    await waitFor(() => expect(pose()).toBe("idle"));
  });

  it("asks the selected manager once with just the reviewed message", async () => {
    const data = JSON.stringify({version:1, managers:[manager,{...manager,id:"m2",name:"Release watch"}],tickets:[]});
    read.mockResolvedValue(data);
    write.mockResolvedValue(data);
    render(WorkWorkspace);
    const input = await screen.findByLabelText("Message Delivery");
    await fireEvent.input(input,{target:{value:"@Release watch Check CI"}});
    await fireEvent.click(screen.getByText("@Release watch"));
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByText("Ask Release watch"));
    await screen.findByLabelText("Message Release watch");
    expect(payload()).toMatchObject({op:"handoff",managerId:"m1",recipient:"m2",recipientRev:13,text:"Check CI"});
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("sets up the workspace manager without background activity", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[],tickets:[]}));
    write.mockResolvedValue(JSON.stringify({version:2, managers:[{...manager,id:"lola",name:"Lola"}],tickets:[]}));
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByText("Set up Lola"));
    await fireEvent.click(screen.getByLabelText(/All projects/));
    await fireEvent.click(screen.getByText("Create manager"));
    await screen.findByLabelText("Message Lola");
    expect(payload().manager).toMatchObject({id:"lola",watch:false,interval:0,autoPlan:false,onAttention:false});
  });

  it("previews the same Lola in the sidebar and settings until cancel", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[],tickets:[]}));
    work.go("settings","lola");
    const sidebar = render(WorkSidebar).container;
    const editor = render(WorkWorkspace).container;
    const sprite = () => sidebar.querySelector("[data-outfit]");
    await screen.findByLabelText("Customize avatar");
    expect(sprite()?.getAttribute("data-outfit")).toBe("Delivery");
    await fireEvent.click(screen.getByLabelText("Customize avatar"));
    await fireEvent.click(screen.getByText("Regenerate"));
    await waitFor(()=>expect(sprite()?.getAttribute("data-outfit")).toBe("Custom"));
    expect(editor.querySelector("[aria-label='Customize avatar'] [data-outfit]")?.getAttribute("data-outfit")).toBe("Custom");
    await fireEvent.click(screen.getByText("Cancel"));
    expect(sprite()?.getAttribute("data-outfit")).toBe("Delivery");
    expect(write).not.toHaveBeenCalled();
  });

  it("uses configured Lola by default and hides deletion", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[manager,{...manager,id:"lola",name:"Lola"}],tickets:[]}));
    render(WorkWorkspace);
    await screen.findByLabelText("Message Lola");
    await fireEvent.click(screen.getByLabelText("Manager settings"));
    expect(screen.queryByText("Remove manager")).toBeNull();
    expect(screen.getByText("Save manager")).toBeTruthy();
  });

  it("shows scoped work and returns to the manager conversation", async () => {
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"Overview"}));
    expect(screen.getByText(child.title)).toBeTruthy();
    await fireEvent.click(screen.getByText("Conversation"));
    expect(screen.getByLabelText("Message Delivery")).toBeTruthy();
  });

  it("keeps local watch independent from model triggers", async () => {
    work.go("settings", manager.id);
    render(WorkWorkspace);
    const watch = await screen.findByLabelText("Watch project sessions");
    const prompt = screen.getByLabelText("Read-only prompt");
    await fireEvent.click(watch);
    expect(prompt).not.toBeRequired();
    expect(screen.queryByLabelText("Automatic runs per UTC day")).toBeNull();
    await fireEvent.click(screen.getByLabelText(/when sessions need attention/));
    expect(prompt).toBeRequired();
    expect(screen.getByLabelText("Automatic runs per UTC day")).toHaveAttribute("min","1");
    await fireEvent.click(watch);
    expect(prompt).not.toBeRequired();
    await fireEvent.click(screen.getByLabelText(/on a schedule/));
    expect(prompt).toBeRequired();
    expect(screen.getByLabelText("Automatic runs per UTC day")).toHaveAttribute("min","0");
  });

  it("shows Linear-only triggers without offering an empty report", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[{...manager,autoPlan:true,dailyRuns:3}],tickets:[]}));
    render(WorkWorkspace);
    await screen.findByLabelText("Message Delivery");
    if (!screen.queryByRole("complementary")) await fireEvent.click(screen.getByRole("button",{name:"Work details"}));
    expect(screen.getByText("Plan routed Linear issues")).toBeTruthy();
    expect(screen.getByText(/0 of 3 automatic runs/)).toBeTruthy();
    expect(screen.queryByText("Run once")).toBeNull();
  });

  it("saves multiple local times with CI-only reports", async () => {
    work.go("settings", manager.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByLabelText("Watch project sessions"));
    await fireEvent.click(screen.getByLabelText(/when sessions need attention/));
    await fireEvent.change(screen.getByLabelText("Report on"), {target:{value:"ci"}});
    await fireEvent.click(screen.getByLabelText(/on a schedule/));
    expect(screen.getByLabelText("At")).toHaveValue("06:00");
    await fireEvent.change(screen.getByLabelText("Repeat"), {target:{value:"weekdays"}});
    await fireEvent.click(screen.getByText("+ Add time"));
    await fireEvent.input(screen.getByLabelText("Also at"), {target:{value:"06:00"}});
    expect(screen.getByRole("alert")).toBeTruthy();
    await fireEvent.input(screen.getByLabelText("Also at"), {target:{value:"16:00"}});
    await fireEvent.input(screen.getByLabelText("Read-only prompt"), {target:{value:"Release blockers"}});
    await fireEvent.click(screen.getByText("Save manager"));
    expect(confirm.request?.body).toContain("06:00, 16:00");
    confirm.accept();
    expect(payload().manager).toMatchObject({interval:0,weekdaysOnly:true,reportTimes:["06:00","16:00"],onCI:true,onAttention:false});
  });

  it("only enables paid intake planning after confirmation", async () => {
    work.go("settings", manager.id);
    render(WorkWorkspace);
    const plan = await screen.findByLabelText("Plan incoming Linear issues");
    expect(plan).not.toBeChecked();
    await fireEvent.click(plan);
    await fireEvent.input(screen.getByLabelText("Automatic runs per UTC day"), {target:{value:"2"}});
    await fireEvent.click(screen.getByText("Save manager"));
    expect(write).not.toHaveBeenCalled();
    expect(confirm.request?.detail).toContain("2 automatic runs");
    confirm.accept();
    expect(payload().manager).toMatchObject({autoPlan:true, dailyRuns:2, interval:0});
  });

  it("pins the parent revision for a requested split", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[manager], tickets:[root]}));
    work.go("ticket", manager.id, root.id);
    render(WorkWorkspace);
    await fireEvent.input(await screen.findByLabelText(/Message Delivery/), {target:{value:"Break this down"}});
    await fireEvent.click(screen.getByText("Split into tasks"));
    expect(payload()).toMatchObject({op:"split", ticketId:root.id, ticketRev:root.rev, rev:manager.rev});
  });

  it("links the empty inbox to tickets", async () => {
    work.go("inbox");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"View tickets"}));
    expect(await screen.findByLabelText("Search tickets")).toBeTruthy();
  });

  it("continues from first manager setup to a new ticket", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[], tickets:[]}));
    write.mockResolvedValue(JSON.stringify({version:2, managers:[manager], tickets:[]}));
    work.go("tickets");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"New ticket"}));
    await fireEvent.click(screen.getByText("Cancel"));
    await fireEvent.click(screen.getByText("Create your first ticket"));
    await fireEvent.click(screen.getByText("Delivery"));
    await fireEvent.click(screen.getByLabelText("Customize avatar"));
    await fireEvent.input(screen.getByLabelText("Appearance and motion"),{target:{value:"A feathered cap"}});
    await fireEvent.click(screen.getByLabelText(/All projects/));
    await fireEvent.click(screen.getByText("Create manager and continue"));
    await screen.findByText("Create ticket");
    expect(payload().manager.watch).toBe(false);
    expect(payload().manager.avatarBrief).toBe("A feathered cap");
    expect(payload().manager.avatarVariant).toBeTruthy();
    expect(payload().createAvatar).toBe(true);
    expect(payload().manager.interval).toBe(0);
    expect(work.managerID).toBe(manager.id);
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("previews a weekday Dependabot automation before enabling it", async () => {
    work.go("automations");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByText("Review Dependabot alerts"));
    expect(screen.getByLabelText("Name")).toHaveValue("Security");
    expect(screen.getByLabelText("Include open Dependabot alerts")).toBeChecked();
    expect(screen.getByLabelText("Repeat")).toHaveValue("weekdays");
    expect(screen.getByLabelText("At")).toHaveValue("06:00");
    await fireEvent.click(screen.getByText("Cancel"));
    expect(work.page).toBe("automations");
    expect(write).not.toHaveBeenCalled();
  });

  it("adds a separate CI report without replacing the existing schedule", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[{...manager,routine:"Morning",reportTimes:["07:00"],dailyRuns:4}],tickets:[]}));
    work.go("settings",manager.id);
    work.automation="ci";
    render(WorkWorkspace);
    expect(await screen.findByLabelText("Read-only prompt")).toHaveValue("Morning");
    expect(screen.getByLabelText("Trigger")).toHaveValue("ci");
    await fireEvent.click(screen.getByText("Save manager"));
    confirm.accept();
    expect(payload().manager).toMatchObject({routine:"Morning",reportTimes:["07:00"],automations:[{trigger:"ci",disabled:false}]});
  });

  it("respects the closed filter during search", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[manager], tickets:[{...root,state:"done"}]}));
    work.go("tickets");
    render(WorkWorkspace);
    await fireEvent.input(await screen.findByLabelText("Search tickets"), {target:{value:"sign-in"}});
    expect(screen.getByText("No matching tickets.")).toBeTruthy();
    await fireEvent.click(screen.getByRole("button",{name:/Closed 1/}));
    expect(screen.getByText(root.title)).toBeTruthy();
  });

  it("preserves the session between Code and Work", () => {
    nav.goCockpit("");
    nav.focusedTerm = "worker";
    nav.goWork();
    expect(nav.focusedTerm).toBe("");
    nav.returnToCode();
    expect(nav.view).toBe("cockpit");
    expect(nav.focusedTerm).toBe("worker");
    nav.focusedTerm = "";
  });

  it("keeps the last good snapshot on read failure and ignores a late read after a write", async () => {
    await work.refresh();
    read.mockRejectedValueOnce(new Error("offline"));
    await work.refresh();
    expect(work.readError).toContain("offline");
    expect(work.manager?.name).toBe("Delivery");
    const pending = Promise.withResolvers<string>();
    read.mockReturnValueOnce(pending.promise as ReturnType<typeof DaemonService.Work>);
    const stale = work.refresh();
    await work.change({ op:"chat", text:"Hello", managerId:"m1" });
    pending.resolve('{"version":0}');
    await stale;
    expect(work.manager?.name).toBe("Delivery");
    expect(work.readError).toBe("");
  });

  it("reuses a request id only on manual retry after an uncertain result", async () => {
    const action = { op:"chat", text:"Hello", managerId:"m1" } as const;
    write.mockRejectedValueOnce(new Error("socket closed"));
    expect(await work.change(action)).toBe(false);
    expect(work.error).toContain("socket closed");
    await work.change(action);
    await work.change(action);
    expect(payload().request).toBeTruthy();
    expect(write.mock.calls[0]).toEqual(write.mock.calls[1]);
    expect(write.mock.calls[1]).not.toEqual(write.mock.calls[2]);
  });

  it("keeps the original manager and ticket revisions while typing through refreshes", async () => {
    work.go("ticket", manager.id, child.id);
    render(WorkWorkspace);
    const input = await screen.findByRole("textbox", { name:"Message Delivery" });
    await fireEvent.input(input, { target:{value:"Require expiry checks"} });
    work.data = parseWork(JSON.stringify({version:2, managers:[{...manager,rev:14}], tickets:[root,{...child,rev:8}]}));
    const revise = await screen.findByRole("button", {name:"Revise draft"});
    expect(revise).toBeDisabled();
    await fireEvent.keyDown(input, {key:"Enter"});
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole("button", {name:"Use current revision"}));
    expect(input).toHaveValue("Require expiry checks");
    await fireEvent.click(revise);
    expect(payload()).toMatchObject({ op:"plan", managerId:manager.id, rev:14, ticketId:child.id, ticketRev:8, text:"Require expiry checks" });
  });

  it("preserves stack exclusions when editing a selected manager", async () => {
    const scoped = { ...manager, projects:["stack"], exclude:["private"] };
    read.mockResolvedValue(JSON.stringify({version:2, managers:[scoped]}));
    write.mockResolvedValue(JSON.stringify({version:3, managers:[{...scoped,name:"Release"}]}));
    work.go("settings", manager.id);
    render(WorkWorkspace);
    const name = await screen.findByLabelText("Name");
    await fireEvent.input(name, {target:{value:"Release"}});
    await fireEvent.click(screen.getByRole("button", {name:"Save manager"}));
    expect(payload().manager).toMatchObject({id:manager.id, name:"Release", projects:["stack"], exclude:["private"]});
    const m = work.data.managers[0];
    expect(scopeOf(m)).toContain("except private");
    expect(managerAllows(m, {name:"web",stack:"stack"})).toBe(true);
    expect(managerAllows(m, {name:"private",stack:"stack"})).toBe(false);
    expect(managerAllows({...m,all:true,exclude:["stack"]}, {name:"web",stack:"stack"})).toBe(false);
  });

  it("opens a blank new manager form even while editing the default manager", async () => {
    work.go("settings", manager.id);
    render(WorkWorkspace);
    expect(await screen.findByLabelText("Name")).toHaveValue(manager.name);
    expect(screen.getByLabelText("Watch project sessions")).not.toBeChecked();
    work.go("settings");
    await screen.findByRole("button", {name:"Create manager"});
    expect(screen.getByLabelText("Name")).toHaveValue("");
    expect(write).not.toHaveBeenCalled();
  });

  it("asks the manager for a plan without authorizing launches", async () => {
    render(WorkWorkspace);
    const input = await screen.findByRole("textbox", { name:"Message Delivery" });
    await fireEvent.input(input, { target:{value:"Coordinate sign-in"} });
    await fireEvent.click(screen.getByRole("button", {name:"Plan"}));
    expect(payload()).toMatchObject({ op:"plan", managerId:"m1", rev:13, text:"Coordinate sign-in" });
    await waitFor(() => expect(input).toHaveValue(""));
  });

  it("lists leaf scope before authorizing a plan and pins its reviewed revision", async () => {
    work.go("ticket", manager.id, root.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"Start 1 session"}));
    expect(write).not.toHaveBeenCalled();
    expect(confirm.request?.fileGroups?.[0].files).toEqual([expect.stringContaining("LOL-2 · Add endpoint · api")]);
    work.data = parseWork(raw.replace('"rev":7','"rev":8'));
    confirm.accept();
    expect(payload()).toMatchObject({ op:"start", ticketId:root.id, rev:7 });
  });

  it("duplicates the selected plan as a draft without starting a worker", async () => {
    const copy = { ...root, id:"LOL-3", title:"New plan", rev:1 };
    write.mockResolvedValueOnce(JSON.stringify({version:2, managers:[manager], tickets:[root,child,copy]}));
    work.go("ticket", manager.id, root.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"Duplicate plan as draft"}, { timeout:3000 }));
    expect(payload()).toMatchObject({op:"duplicate", ticketId:root.id, rev:7});
    await waitFor(() => expect(work.ticketID).toBe(copy.id), { timeout:3000 });
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("confirms a return from Goals against the displayed revision", async () => {
    const ticket = {...root, projects:["api"], state:"review", link:"goal:g1"};
    read.mockResolvedValueOnce(JSON.stringify({version:1, managers:[manager], tickets:[ticket]}));
    work.go("ticket", manager.id, ticket.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"Return to draft"}));
    expect(write).not.toHaveBeenCalled();
    expect(confirm.request?.body).toContain("cancels an unstarted Goal");
    confirm.accept();
    expect(payload()).toMatchObject({op:"releaseGoal", ticketId:ticket.id, rev:ticket.rev});
  });

  it("only opens a linked worker on mobile and hides edits and approvals", async () => {
    const openSession = vi.fn();
    read.mockResolvedValueOnce(JSON.stringify({version:1, managers:[manager], tickets:[{...root,sessions:["web-1"]}]}));
    await work.refresh();
    work.go("ticket", manager.id, root.id);
    render(WorkWorkspace, { phone:true, openSession });
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.queryByRole("button", {name:/Start|Edit ticket|Accept work|Cancel ticket/})).toBeNull();
    await fireEvent.click(screen.getByRole("button", {name:/web-1/}));
    expect(openSession).toHaveBeenCalledWith("web-1");
    expect(write).not.toHaveBeenCalled();
  });
});
