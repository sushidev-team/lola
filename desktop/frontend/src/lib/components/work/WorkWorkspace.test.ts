import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { nav } from "$lib/nav.svelte";
import { store, type ProjectInfo } from "$lib/store.svelte";
import { confirm } from "$lib/confirm.svelte";
import { managerAllows, parseWork, scopeOf, work } from "$lib/work.svelte";
import { outfit, outfits } from "./lola";
import { profiles } from "./profiles";
import { customKey, generateCharacter } from "./character";
import LolaRig from "./LolaRig.svelte";
import WorkSidebar from "./WorkSidebar.svelte";
import WorkWorkspace from "./WorkWorkspace.svelte";
import ConfirmDialog from "../ConfirmDialog.svelte";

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
    expect(confirm.request?.title).toBe("Discard manager changes?");
    confirm.accept();
    await waitFor(()=>expect(sprite()?.getAttribute("data-outfit")).toBe("Delivery"));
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

  it("keeps one manager header and separates local watch from paid triggers", async () => {
    work.go("settings",manager.id);
    const {container}=render(WorkWorkspace);
    const watch=await screen.findByLabelText("Show session alerts in chat");
    const header=screen.getByRole("banner");
    expect(within(header).getByRole("heading",{level:1})).toHaveTextContent(manager.name);
    expect(within(header).getByRole("button",{name:"Refresh work"})).toBeVisible();
    expect(container.querySelectorAll("header")).toHaveLength(1);
    expect(screen.getByRole("group",{name:"Capabilities"})).not.toContainElement(watch);
    await fireEvent.click(watch);
    expect(screen.queryByLabelText("Prompt")).toBeNull();
    await fireEvent.click(within(header).getByRole("button",{name:"Automations"}));
    expect(screen.getByRole("banner")).toBe(header);
    expect(screen.queryByRole("group",{name:"Capabilities"})).toBeNull();
    expect(screen.getByText("Start with a template")).toBeVisible();
    expect(screen.queryByText("Default automation")).toBeNull();
    expect(screen.queryByLabelText("Prompt")).toBeNull();
    await fireEvent.click(within(header).getByRole("button",{name:"Manager settings"}));
    expect(screen.getByLabelText("Show session alerts in chat")).toBeChecked();
    await fireEvent.click(screen.getByText("Save manager"));
    expect(confirm.request).toBeFalsy();
    expect(payload().manager).toMatchObject({watch:true,routine:"",automations:[],onAttention:false,onCI:false});
  });

  it("explains the saved workspace manager without suggesting a recurring run",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{...manager,id:"lola",name:"Lola",all:true,projects:[]}]}));
    work.go("settings","lola");
    render(WorkWorkspace);
    expect(await screen.findByText("Workspace manager · On demand · All projects")).toBeVisible();
    expect(screen.queryByLabelText("Runs per day")).toBeNull();
    await fireEvent.click(screen.getByRole("button",{name:"More about workspace manager"}));
    expect(screen.getByRole("note",{name:"workspace manager"})).toHaveTextContent("Your default chat");
    await fireEvent.click(screen.getByRole("button",{name:"More about workspace manager"}));
    await fireEvent.click(screen.getByRole("button",{name:"Automations"}));
    await fireEvent.click(screen.getByText("On a schedule"));
    expect(screen.getByLabelText("Runs per day")).toHaveValue(4);
    expect(screen.getByText("Workspace manager · 1 automation on save · All projects")).toBeVisible();
    expect(write).not.toHaveBeenCalled();
  });

  it("shows which agent the daemon will use and leaves inheritance intact", async () => {
    const previous=store.status;
    try {
      store.status={workDefaultAgent:"claude"} as NonNullable<typeof store.status>;
      work.go("settings",manager.id);
      render(WorkWorkspace);
      const provider=await screen.findByLabelText("Manager agent");
      expect(provider).toHaveDisplayValue("Workspace default (Claude)");
      store.status={workDefaultAgent:"codex"} as NonNullable<typeof store.status>;
      await waitFor(()=>expect(provider).toHaveDisplayValue("Workspace default (Codex)"));
      await fireEvent.click(screen.getByText("Save manager"));
      expect(payload().manager.agent).toBe("");
    } finally {store.status=previous;}
  });

  it("points OpenCode workspaces to the manager agent without changing their workers", async () => {
    const previous=store.status;
    try {
      store.status={workDefaultAgent:"opencode"} as NonNullable<typeof store.status>;
      work.go("settings",manager.id);
      render(WorkWorkspace);
      const provider=await screen.findByLabelText("Manager agent");
      expect(provider).toHaveAccessibleDescription(/Workers can still use OpenCode/);
      expect(screen.getByRole("button",{name:"Save manager"})).toBeDisabled();
      await fireEvent.click(screen.getByRole("button",{name:"Automations"}));
      await fireEvent.click(screen.getByRole("button",{name:"Choose agent"}));
      await waitFor(()=>expect(provider).toHaveFocus());
      await fireEvent.change(provider,{target:{value:"codex"}});
      await fireEvent.click(screen.getByRole("button",{name:"Save manager"}));
      expect(payload().manager.agent).toBe("codex");
    } finally {store.status=previous;}
  });

  it("keeps plan windows separate from optional worker cost estimates",async()=>{
    const previous=store.status;
    try {
      const now=new Date().toISOString();
      const resetsAt=new Date(Date.now()+3600000).toISOString();
      store.status={usage:{quotas:[
        {agent:"claude",plan:"Pro",at:now,windows:[{label:"5h",usedPercent:41,resetsAt}]},
        {agent:"codex",plan:"Plus",stale:true,at:now,windows:[{label:"7d",usedPercent:13,resetsAt}]},
      ]}} as NonNullable<typeof store.status>;
      work.go("settings",manager.id);
      render(WorkWorkspace);
      const cost=await screen.findByLabelText("Daily threshold (USD)");
      expect(cost).not.toBeVisible();
      expect(screen.getByLabelText("Max workers")).toHaveDisplayValue("Default");
      await fireEvent.change(screen.getByLabelText("Max workers"),{target:{value:"3"}});
      await fireEvent.click(screen.getByText("Plan usage"));
      expect(screen.getByText("41%")).toBeVisible();
      expect(screen.getByText("13%")).toBeVisible();
      expect(screen.getByText("Plus")).toBeVisible();
      expect(screen.getByText(/stale ·/)).toBeVisible();
      expect(screen.getAllByText(/resets in/)).toHaveLength(2);
      await fireEvent.click(screen.getByText("Estimated cost limit"));
      expect(cost).toBeVisible();
      expect(screen.getByText(/Codex and manager calls are excluded/)).toBeVisible();
      await fireEvent.input(cost,{target:{value:"1.25"}});
      await fireEvent.click(screen.getByText("Save manager"));
      expect(payload().manager).toMatchObject({workerUSD:1.25,workerCap:3});
    } finally {store.status=previous;}
  });

  it("keeps an existing dollar threshold visible and does not infer a subscription",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{...manager,workerUSD:3.75}]}));
    work.go("settings",manager.id);
    render(WorkWorkspace);
    const cost=await screen.findByLabelText("Daily threshold (USD)");
    expect(cost).toBeVisible();
    expect(cost).toHaveValue(3.75);
    await fireEvent.click(screen.getByText("Plan usage"));
    expect(screen.getByText(/No plan data available/)).toBeVisible();
    await fireEvent.click(screen.getByText("Save manager"));
    expect(payload().manager.workerUSD).toBe(3.75);
  });

  it("preserves source requests when disabling a manager capability and omits held runs from confirmation",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{
      ...manager,routine:"Private project summary",routineName:"Local",reportTimes:["07:00"],dailyRuns:4,
      automations:[{name:"Market",trigger:"daily",at:"08:00",prompt:"Public market",web:true,output:"lola"}],
    }]}));
    work.go("settings",manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    const web=await screen.findByRole("checkbox",{name:"Search the web"});
    expect(web).toBeChecked();
    await fireEvent.click(web);
    expect(screen.getByText("Waiting for access · Market")).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:"Automations"}));
    expect(screen.getByRole("button",{name:"Edit Market"})).toHaveTextContent("Needs access");
    expect(screen.getByRole("button",{name:"Edit Local"})).toHaveTextContent("Active");
    await fireEvent.click(screen.getByText("Save manager"));
    const approval=await screen.findByRole("dialog",{name:"Review automation · Local"});
    expect(approval).toHaveTextContent("Waiting for access · Market");
    expect(approval).toHaveTextContent("Daily at 07:00");
    expect(approval).not.toHaveTextContent("08:00");
    expect(approval).not.toHaveTextContent("without review");
    expect(approval).not.toHaveTextContent("separate agent call");
    confirm.accept();
    expect(payload()).toMatchObject({op:"saveManager",manager:{
      capabilities:{web:false,dependabot:false},web:false,routineName:"Local",reportTimes:["07:00"],
      automations:[{name:"Market",web:true,output:"lola",trigger:"daily"}],
    }});
  });

  it("reviews Security once with schedule, agent, disclosures and no write on cancel",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{
      ...manager,name:"Security",agent:"claude",routineName:"Security",routine:"Check reported advisories",
      projects:["api"],reportTimes:["09:30"],dailyRuns:4,output:"review",web:true,dependabot:true,
    }]}));
    work.editAutomation(manager.id,"");
    render(WorkWorkspace);
    render(ConfirmDialog);
    const save=await screen.findByRole("button",{name:"Save manager"});
    await fireEvent.click(save);
    const dialog=await screen.findByRole("dialog",{name:"Review automation · Security"});
    expect(within(dialog).getByRole("heading",{name:"Security"})).toBeVisible();
    expect(dialog.textContent?.match(/Security/g)).toHaveLength(1);
    expect(dialog).toHaveTextContent("Claude");
    expect(dialog).toHaveTextContent("Daily at 09:30 local time");
    expect(dialog).toHaveTextContent("4 automatic runs");
    expect(dialog).toHaveTextContent("Review in Needs you");
    expect(dialog).toHaveTextContent("separate agent call");
    expect(dialog).toHaveTextContent("GitHub Dependabot");
    expect(dialog).not.toHaveTextContent("without review");
    await fireEvent.click(within(dialog).getByRole("button",{name:"Cancel"}));
    expect(write).not.toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByLabelText("Prompt")).toHaveValue("Check reported advisories");
  });

  it("pairs each trigger and destination in the confirmation and skips manual and paused runs",async()=>{
    const old=store.projects;
    try {
      store.projects=[{name:"api",label:"API"} as ProjectInfo];
      read.mockResolvedValue(JSON.stringify({version:1,managers:[{
        ...manager,dailyRuns:4,autoPlan:true,
        automations:[
          {name:"Check versions",trigger:"weekly",reportDays:[3],at:"08:00",prompt:"Find upgrades",web:true,output:"review"},
          {name:"Report failures",trigger:"ci",prompt:"Review CI",output:"linear",
            destination:{repository:"api",team:"Engineering",project:"Storefront",token:"target"}},
          {name:"Private check",trigger:"manual",prompt:"Read status",output:"lola"},
          {name:"Paused report",trigger:"daily",at:"09:00",prompt:"Review alerts",dependabot:true,disabled:true},
        ],
      }]}));
      work.go("settings",manager.id);
      render(WorkWorkspace);
      render(ConfirmDialog);
      await fireEvent.click(await screen.findByText("Save manager"));
      const list=within(await screen.findByRole("list",{name:"Automatic runs"}));
      const rows=list.getAllByRole("listitem");
      expect(rows).toHaveLength(3);
      expect(rows[0]).toHaveTextContent("Check versions");
      expect(rows[0]).toHaveTextContent("08:00");
      expect(rows[0]).toHaveTextContent("Web search");
      expect(rows[0]).toHaveTextContent("Review in Needs you");
      expect(rows[0]).not.toHaveTextContent("Storefront");
      expect(rows[1]).toHaveTextContent("CI failures");
      expect(rows[1]).toHaveTextContent("Automatic Linear issues");
      expect(rows[1]).toHaveTextContent("Engineering · Storefront");
      expect(rows[2]).toHaveTextContent("Draft subtasks");
      expect(screen.getByRole("dialog")).toHaveTextContent("without review");
      expect(screen.getByRole("dialog")).not.toHaveTextContent("Dependency alerts");
      expect(write).not.toHaveBeenCalled();
    } finally {store.projects=old;}
  });

  it("lets a human select a granted input for just one prompt",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{
      ...manager,routine:"Read private local notes",capabilities:{web:true,dependabot:true},
      automations:[{name:"Market",trigger:"daily",at:"08:00",prompt:"Public market"}],
    }]}));
    work.editAutomation(manager.id,"Market");
    render(WorkWorkspace);
    render(ConfirmDialog);
    expect(await screen.findByRole("textbox",{name:"Automation name"})).toHaveValue("Market");
    expect(screen.getByRole("group",{name:"Inputs"})).toHaveTextContent("Project activity included");
    await fireEvent.click(screen.getByLabelText("Web search"));
    expect(screen.getByLabelText("Dependency alerts")).not.toBeChecked();
    await fireEvent.click(screen.getByText("Add event trigger"));
    await fireEvent.change(screen.getByLabelText("Also run on"),{target:{value:"attention"}});
    expect(screen.getByLabelText("Runs per day")).toHaveValue(0);
    expect(screen.getByRole("alert")).toHaveTextContent("1–96 runs per day");
    await fireEvent.input(screen.getByLabelText("Runs per day"),{target:{value:"3"}});
    await fireEvent.click(screen.getByText("Save manager"));
    expect(await screen.findByRole("dialog")).toHaveTextContent("Session needs attention");
    confirm.accept();
    expect(payload().manager).toMatchObject({
      capabilities:{web:true,dependabot:true},web:false,dependabot:false,routine:"Read private local notes",
      automations:[{name:"Market",web:true,dependabot:false,alsoOn:"attention",trigger:"daily"}],
    });
  });

  it("changes the primary name and pause state without changing the other automation",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{
      ...manager,routine:"Morning",reportTimes:["07:00"],dailyRuns:3,
      automations:[{name:"Market",trigger:"manual",prompt:"Compare products"}],
    }]}));
    work.go("automations");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Edit Manager report"}));
    await fireEvent.input(screen.getByLabelText("Automation name"),{target:{value:"Market"}});
    expect(screen.getByRole("alert")).toHaveTextContent("unique");
    await fireEvent.click(screen.getByText("Save manager"));
    expect(write).not.toHaveBeenCalled();
    await fireEvent.input(screen.getByLabelText("Automation name"),{target:{value:"Morning review"}});
    await fireEvent.click(screen.getByRole("button",{name:"Pause"}));
    await fireEvent.click(screen.getByRole("button",{name:"All automations"}));
    expect(screen.getByRole("button",{name:"Edit Morning review"})).toHaveTextContent("Paused");
    expect(screen.getByRole("button",{name:"Edit Market"})).toHaveTextContent("On demand");
    await fireEvent.click(screen.getByText("Save manager"));
    expect(payload().manager).toMatchObject({routineDisabled:true,routineName:"Morning review",reportTimes:["07:00"],
      automations:[{name:"Market",trigger:"manual",disabled:false,at:"",reportTimes:[]}]});
  });

  it("adds a template from the manager, keeps edits across tabs and confirms removal",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{...manager,routine:"Original",routineName:"Notes"}]}));
    work.go("settings",manager.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Automations"}));
    await fireEvent.click(screen.getByRole("button",{name:"Add automation"}));
    await fireEvent.click(screen.getByText("When CI fails"));
    expect(screen.getByLabelText("Trigger")).toHaveValue("ci");
    await fireEvent.input(screen.getByLabelText("Prompt"),{target:{value:"Report failed checks"}});
    await fireEvent.click(screen.getByRole("button",{name:"Manager settings"}));
    await fireEvent.input(screen.getByLabelText("Memory"),{target:{value:"Use local times"}});
    await fireEvent.click(screen.getByRole("button",{name:"Automations"}));
    expect(screen.getByLabelText("Prompt")).toHaveValue("Report failed checks");
    await fireEvent.click(screen.getByRole("button",{name:"Remove automation"}));
    expect(confirm.request?.subject).toBe("CI failures");
    confirm.cancel();
    expect(screen.getByLabelText("Prompt")).toHaveValue("Report failed checks");
    await fireEvent.click(screen.getByRole("button",{name:"Remove automation"}));
    confirm.accept();
    await screen.findByRole("button",{name:"Edit Notes"});
    expect(screen.queryByRole("button",{name:"Edit CI failures"})).toBeNull();
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByText("Save manager"));
    expect(payload().manager).toMatchObject({routine:"Original",routineName:"Notes",automations:[],memory:"Use local times"});
  });

  it("keeps denied reports out of run controls and opens the selected automation directly",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{
      ...manager,routineName:"Paused",routine:"Morning",routineDisabled:true,reportTimes:["06:00"],capabilities:{web:false,dependabot:false},
      automations:[{name:"Market",trigger:"daily",at:"08:00",prompt:"Compare products",web:true},
        {name:"Check status",trigger:"manual",prompt:"Local status"}],
    }]}));
    work.go("automations");
    render(WorkWorkspace);
    expect(await screen.findByRole("button",{name:"Edit Market"})).toHaveTextContent("Needs access");
    expect(screen.queryByText(/Next check/)).toBeNull();
    const runs=screen.getAllByRole("button",{name:/^Run once/});
    expect(runs).toHaveLength(1);
    expect(runs[0]).toHaveAccessibleName("Run once · Check status");
    await fireEvent.click(screen.getByRole("button",{name:"Edit Check status"}));
    expect(screen.getByLabelText("Prompt")).toHaveValue("Local status");
    expect(screen.getByLabelText("Trigger")).toHaveValue("manual");
    expect(screen.queryByLabelText("Local time")).toBeNull();
    await fireEvent.click(screen.getByText("Cancel"));
    expect(work.page).toBe("automations");
    expect(write).not.toHaveBeenCalled();
  });

  it("keeps the draft on an old daemon and never retries a permission change with the old action",async()=>{
    work.go("settings",manager.id);
    write.mockRejectedValueOnce(new Error("unknown Work action"));
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("checkbox",{name:"Search the web"}));
    await fireEvent.click(screen.getByText("Save manager"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Update and restart the Lola daemon");
    expect(screen.getByRole("checkbox",{name:"Search the web"})).toBeChecked();
    expect(write).toHaveBeenCalledTimes(1);
    expect(payload().op).toBe("saveManager");
  });

  it("retains unlimited named schedules and validates a cleared limit even in the picker",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[{
      ...manager,automations:[{name:"Status",trigger:"daily",at:"08:00",prompt:"Show changes"}],
    }]}));
    work.editAutomation(manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    const runs=await screen.findByLabelText("Runs per day");
    expect(runs).toHaveValue(0);
    await fireEvent.input(runs,{target:{value:""}});
    await fireEvent.click(screen.getByRole("button",{name:"Add automation"}));
    expect(screen.queryByLabelText("Runs per day")).toBeNull();
    await fireEvent.click(screen.getByText("Save manager"));
    expect(write).not.toHaveBeenCalled();
    expect(confirm.request).toBeFalsy();
    const revealed=screen.getByLabelText("Runs per day");
    expect(revealed).toBeVisible();
    expect(revealed).toBeInvalid();
    await fireEvent.input(revealed,{target:{value:"0"}});
    await fireEvent.click(screen.getByText("Save manager"));
    expect(await screen.findByRole("dialog")).toHaveTextContent("No daily limit");
    confirm.accept();
    expect(payload().manager.dailyRuns).toBe(0);
  });

  it("keeps a custom prompt private until its new input is selected",async()=>{
    work.go("settings",manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    await fireEvent.click(await screen.findByRole("button",{name:"Automations"}));
    await fireEvent.click(screen.getByText("On a schedule"));
    expect(screen.getByRole("group",{name:"Inputs"})).toHaveTextContent("Project activity included");
    await fireEvent.click(screen.getByRole("button",{name:"Manage access for Web search"}));
    await fireEvent.click(screen.getByRole("checkbox",{name:"Search the web"}));
    await fireEvent.click(screen.getByText("Back to automation"));
    const input=screen.getByRole("checkbox",{name:"Web search"});
    expect(input).toBeVisible();
    expect(input).toHaveFocus();
    expect(input).not.toBeChecked();
    await fireEvent.click(screen.getByText("Save manager"));
    expect(await screen.findByRole("dialog")).not.toHaveTextContent("separate agent call");
    confirm.accept();
    expect(payload().manager).toMatchObject({capabilities:{web:true},web:false});
  });

  it("can remove a single unavailable input and leave the other permission request intact",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1, managers:[{
      ...manager,routine:"Check dependencies",web:true,dependabot:true,capabilities:{web:false,dependabot:false},
    }]}));
    work.editAutomation(manager.id,"");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Remove Web search"}));
    expect(screen.getByRole("button",{name:"Manage access for Web search"})).toHaveAccessibleDescription("Set up");
    expect(screen.getByRole("button",{name:"Manage access for Dependency alerts"})).toHaveAccessibleDescription("Needs access");
    await fireEvent.click(screen.getByText("Save manager"));
    expect(payload().manager).toMatchObject({web:false,dependabot:true,capabilities:{web:false,dependabot:false}});
  });

  it("takes a locked source to the right permission, then returns focus without enabling that input", async () => {
    work.go("chat",manager.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Manager settings"}));
    await fireEvent.click(screen.getByRole("button",{name:"Automations"}));
    await fireEvent.click(screen.getByText("On a schedule"));
    const prompt=screen.getByLabelText("Prompt");
    await fireEvent.input(prompt,{target:{value:"Keep this draft"}});
    expect(screen.getByRole("group",{name:"Inputs"}).closest("details")).toBeNull();
    await fireEvent.click(screen.getByRole("button",{name:"Manage access for Dependency alerts"}));
    const permission=screen.getByLabelText("Read dependency alerts");
    expect(permission).toHaveFocus();
    expect(permission).not.toBeChecked();
    await fireEvent.click(permission);
    expect(work.backName).toBe("Delivery check");
    work.back();
    await waitFor(()=>expect(screen.getByRole("checkbox",{name:"Dependency alerts"})).toHaveFocus());
    expect(screen.getByLabelText("Dependency alerts")).not.toBeChecked();
    expect(screen.getByLabelText("Prompt")).toHaveValue("Keep this draft");
    work.back();
    await waitFor(()=>expect(screen.getByRole("button",{name:"Edit Delivery check"})).toBeVisible());
    expect(write).not.toHaveBeenCalled();
  });

  it("protects the manager draft on sidebar navigation and ignores repeated setup clicks",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1, managers:[],tickets:[]}));
    work.go("settings","lola");
    const sidebar=within(render(WorkSidebar).container);
    render(WorkWorkspace);
    const memory=await screen.findByLabelText("Memory");
    await fireEvent.input(memory,{target:{value:"Show release blockers first"}});
    await fireEvent.click(sidebar.getByText("Set up workspace manager"));
    expect(screen.getByLabelText("Memory")).toBe(memory);
    expect(confirm.request).toBeNull();
    await fireEvent.click(sidebar.getByText("Automations"));
    expect(confirm.request?.title).toBe("Discard manager changes?");
    confirm.cancel();
    expect(screen.getByLabelText("Memory")).toHaveValue("Show release blockers first");
    await fireEvent.click(sidebar.getByText("Automations"));
    confirm.accept();
    await fireEvent.click(await screen.findByRole("button",{name:"Results"}));
    await fireEvent.click(sidebar.getByText("Automations"));
    expect(work.backName).toBe("automations list");
    work.back();
    expect(work.automationTab).toBe("List");
    expect(write).not.toHaveBeenCalled();
  });

  it("returns an externally promoted ticket to the picker that opened it",()=>{
    try {
      work.go("automations");
      nav.goPRPicker("web");
      work.promote({title:"Review sign-in"});
      expect(work.page).toBe("edit");
      expect(work.seed.title).toBe("Review sign-in");
      expect(work.backName).toBe("Pull requests");
      work.back();
      expect(nav.view).toBe("prpicker");
      expect(nav.project).toBe("web");
      nav.goWork();
      expect(work.page).toBe("tickets");
    } finally {nav.goCockpit("");}
  });

  it("keeps the previous page when replacing an editor, without reopening it on Back", () => {
    work.data=parseWork(raw);
    work.go("tickets");
    work.open(work.data.tickets[0]);
    work.go("edit",manager.id,root.id);
    expect(work.backName).toBe(root.id);
    work.open(work.data.tickets[0]);
    expect(work.backName).toBe("Tickets");
    work.go("settings",manager.id);
    work.go("settings");
    work.back();
    expect(work.page).toBe("ticket");
    expect(work.ticketID).toBe(root.id);
    work.back();
    expect(work.page).toBe("tickets");
  });

  it("confirms a changed ticket before going back to its list", async () => {
    work.go("tickets");
    work.create();
    render(WorkWorkspace);
    await fireEvent.input(await screen.findByLabelText("Title"),{target:{value:"A draft"}});
    work.back();
    expect(confirm.request?.title).toBe("Discard ticket changes?");
    confirm.cancel();
    expect(screen.getByLabelText("Title")).toHaveValue("A draft");
    work.back();
    confirm.accept();
    expect(work.page).toBe("tickets");
    expect(write).not.toHaveBeenCalled();
  });

  it("returns to the originating automation view after reviewing a proposal", async () => {
    read.mockResolvedValue(JSON.stringify({version:1,managers:[manager],events:[
      {id:1,manager:"m1",kind:"routine",run:"Summary",text:"Query"},
      {id:2,manager:"m1",kind:"reply",reportId:1,text:"One suggested task"},
    ],proposals:[{id:3,manager:"m1",replyId:2,title:"Review",brief:"Example",criteria:"Check",project:"web"}]}));
    work.go("automations");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Results"}));
    await fireEvent.click(screen.getByRole("button",{name:/^Review task ·/}));
    expect(work.backName).toBe("Results");
    work.back();
    await waitFor(()=>expect(screen.getByRole("button",{name:"Results"})).toHaveAttribute("aria-pressed","true"));
    expect(screen.getByText("One suggested task")).toBeVisible();
  });

  it("keeps a new template's missing permission visible after returning to the list",async()=>{
    work.editAutomation(manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    await fireEvent.click(await screen.findByText("Review dependency alerts"));
    await fireEvent.click(screen.getByText("All automations"));
    expect(screen.getByText("Needs access")).toBeVisible();
    await fireEvent.click(screen.getByText("Review access"));
    expect(screen.getByRole("checkbox",{name:"Read dependency alerts"})).toHaveFocus();
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole("checkbox",{name:"Read dependency alerts"}));
    await fireEvent.click(screen.getByText("Back to automation"));
    expect(screen.getByLabelText("Trigger")).toHaveValue("weekdays");
    await fireEvent.click(screen.getByText("Save manager"));
    expect(await screen.findByRole("dialog")).toHaveTextContent("Dependabot");
  });

  it("does not leave a newer editor when a previous manager's save completes",async()=>{
    let finish!:(response:string)=>void;
    write.mockReturnValueOnce(new Promise<string>(resolve=>finish=resolve) as ReturnType<typeof DaemonService.WorkChange>);
    work.go("settings",manager.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByText("Save manager"));
    expect(work.saving).toBe("saveManager");
    expect(screen.getByRole("button",{name:"Cancel"})).toBeDisabled();
    work.go("settings","lola");
    await waitFor(()=>expect(screen.getByLabelText("Name")).toHaveValue("Lola"));
    finish(raw);
    await waitFor(()=>expect(work.saving).toBe(""));
    expect(work.page).toBe("settings");
    expect(screen.getByLabelText("Name")).toHaveValue("Lola");
  });

  it("releases the Work store on reset without clearing a newer operation",async()=>{
    let finish!:(response:string)=>void, finishNew!:(response:string)=>void;
    write.mockReturnValueOnce(new Promise<string>(resolve=>finish=resolve) as ReturnType<typeof DaemonService.WorkChange>);
    const first=work.change({op:"pause",managerId:manager.id,rev:1});
    work.reset();
    expect(work.saving).toBe("");
    write.mockReturnValueOnce(new Promise<string>(resolve=>finishNew=resolve) as ReturnType<typeof DaemonService.WorkChange>);
    const preview=work.previewLinear(4,manager.id,1,{project:"api",title:"Preview",brief:"Review",criteria:"Check"});
    finish(raw);
    expect(await first).toBe(false);
    expect(work.saving).toBe("previewProposal");
    work.reset();
    expect(work.saving).toBe("");
    finishNew("{}");
    expect(await preview).toBeUndefined();
    expect(work.error).toBe("");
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
    render(ConfirmDialog);
    await fireEvent.click(await screen.findByRole("button",{name:"Automations"}));
    await fireEvent.click(screen.getByText("Start from scratch"));
    await fireEvent.input(screen.getByLabelText("Automation name"), {target:{value:"Release blockers"}});
    expect(screen.getByLabelText("Runs per day")).toHaveAttribute("min","0");
    await fireEvent.click(screen.getByText("Add event trigger"));
    expect(screen.getByLabelText("Also run on")).toHaveValue("ci");
    expect(screen.getByLabelText("Runs per day")).toHaveAttribute("min","1");
    expect(screen.getByLabelText("Local time")).toHaveValue("06:00");
    await fireEvent.change(screen.getByLabelText("Trigger"), {target:{value:"weekdays"}});
    await fireEvent.click(screen.getByText("Add time"));
    await fireEvent.input(screen.getByLabelText("Also at"), {target:{value:"06:00"}});
    expect(screen.getByRole("alert")).toBeTruthy();
    await fireEvent.input(screen.getByLabelText("Also at"), {target:{value:"16:00"}});
    await fireEvent.input(screen.getByLabelText("Prompt"), {target:{value:"Release blockers"}});
    await fireEvent.click(screen.getByText("Save manager"));
    expect(await screen.findByRole("dialog")).toHaveTextContent("06:00, 16:00");
    confirm.accept();
    expect(payload().manager).toMatchObject({routineName:"Release blockers",interval:0,weekdaysOnly:true,reportTimes:["06:00","16:00"],onCI:true,onAttention:false,watch:false});
  });

  it("only enables paid intake planning after confirmation", async () => {
    work.go("settings", manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    await fireEvent.click(await screen.findByRole("button",{name:"Automations"}));
    await fireEvent.click(screen.getByText("When an issue arrives"));
    const plan = screen.getByLabelText("Plan incoming Linear issues");
    expect(plan).toBeChecked();
    await fireEvent.click(plan);
    expect(screen.getByLabelText("Runs per day")).toHaveAttribute("min","0");
    await fireEvent.click(plan);
    await fireEvent.input(screen.getByLabelText("Runs per day"), {target:{value:"2"}});
    await fireEvent.click(screen.getByText("Save manager"));
    expect(write).not.toHaveBeenCalled();
    expect(await screen.findByRole("dialog")).toHaveTextContent("2 automatic runs");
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
    await fireEvent.click(await screen.findByText("Review dependency alerts"));
    expect(screen.getByLabelText("Name")).toHaveValue("Security");
    expect(screen.getByLabelText("Read dependency alerts")).toBeChecked();
    expect(screen.getByLabelText("Read dependency alerts")).not.toBeVisible();
    expect(screen.getByRole("checkbox",{name:"Dependency alerts"})).toBeChecked();
    expect(screen.getByLabelText("Trigger")).toHaveValue("weekdays");
    expect(screen.getByLabelText("Local time")).toHaveValue("06:00");
    await fireEvent.click(screen.getByText("Cancel"));
    expect(work.page).toBe("automations");
    expect(write).not.toHaveBeenCalled();
  });

  it("adds a separate CI report without replacing the existing schedule", async () => {
    read.mockResolvedValue(JSON.stringify({version:1, managers:[{...manager,routine:"Morning",reportTimes:["07:00"],dailyRuns:4}],tickets:[]}));
    work.go("settings",manager.id);
    work.automation="ci";
    render(WorkWorkspace);
    expect(await screen.findByLabelText("Trigger")).toHaveValue("ci");
    expect(screen.queryByText("Morning")).toBeNull();
    await fireEvent.click(screen.getByText("Create automation"));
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
    const revise = await screen.findByRole("button", {name:"Revise ticket"});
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
    expect(screen.getByLabelText("Show session alerts in chat")).not.toBeChecked();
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
    render(ConfirmDialog);
    await fireEvent.click(await screen.findByRole("button", {name:"Start 1 session"}));
    expect(write).not.toHaveBeenCalled();
    const scope = within(screen.getByRole("list",{name:"Approved scope"})).getAllByRole("listitem");
    expect(scope).toHaveLength(1);
    expect(scope[0]).toHaveTextContent("LOL-2 · Add endpoint");
    expect(scope[0]).toHaveTextContent("api");
    expect(screen.queryByRole("checkbox")).toBeNull();
    work.data = parseWork(raw.replace('"rev":7','"rev":8'));
    confirm.accept();
    expect(payload()).toMatchObject({ op:"start", ticketId:root.id, rev:7 });
  });

  it("duplicates the selected plan as a draft without starting a worker", async () => {
    const copy = { ...root, id:"LOL-3", title:"New plan", rev:1 };
    write.mockResolvedValueOnce(JSON.stringify({version:2, managers:[manager], tickets:[root,child,copy]}));
    work.go("ticket", manager.id, root.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"More ticket actions"}, { timeout:3000 }));
    await fireEvent.click(screen.getByRole("menuitem", {name:"Duplicate plan"}));
    expect(payload()).toMatchObject({op:"duplicate", ticketId:root.id, rev:7});
    await waitFor(() => expect(work.ticketID).toBe(copy.id), { timeout:3000 });
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("confirms a return from Goals against the displayed revision", async () => {
    const ticket = {...root, projects:["api"], state:"review", link:"goal:g1"};
    read.mockResolvedValueOnce(JSON.stringify({version:1, managers:[manager], tickets:[ticket]}));
    work.go("ticket", manager.id, ticket.id);
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button", {name:"Move to To do"}));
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

describe("Manager proposals", () => {
  const task = {project:"api",title:"Verify update",brief:"Check compatibility",criteria:"CI passes"};
  const proposal = {...task,id:5,manager:"m1",source:"Morning",at:"2026-01-03T08:00:00Z",evidence:"Advisory 123"};
  const snapshot = JSON.stringify({version:1, managers:[manager], proposals:[proposal], tickets:[],events:[
    {kind:"proposal",id:5,manager:"m1",text:proposal.title,at:proposal.at},
    {kind:"reply",id:6,manager:"m1",text:"A later reply",at:proposal.at},
  ]});
  beforeEach(()=>{
    work.reset();
    work.go("inbox");
    read.mockResolvedValue(snapshot);
    write.mockResolvedValue(JSON.stringify({version:2,managers:[manager],events:[],tickets:[]}));
  });
  afterEach(()=>{cleanup();work.reset();confirm.cancel();vi.resetAllMocks();});
  async function review(){
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByText(task.title));
    expect(screen.getByText("Advisory 123")).toBeTruthy();
    expect(write).not.toHaveBeenCalled();
  }
  function conversation() {
    const other={...proposal,id:6,title:"Review another package"};
    const items=[proposal,other];
    const events=items.map(p=>({kind:"proposal",id:p.id,manager:p.manager,text:p.title,at:p.at,ticket:""}));
    const data={version:1,managers:[manager],proposals:items,tickets:[],events};
    read.mockResolvedValue(JSON.stringify(data));
    work.go("chat",manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    return data;
  }

  it("groups a turn in chat, reveals evidence and accepts only the chosen draft in place",async()=>{
    const data=conversation();
    const group=within(await screen.findByRole("region",{name:"Proposed tasks"}));
    expect(group.getAllByRole("listitem")).toHaveLength(2);
    expect(group.getByText("2 to review")).toBeVisible();
    await fireEvent.click(group.getByRole("button",{name:"Show details for Verify update"}));
    expect(group.getByText(task.brief)).toBeVisible();
    expect(group.queryByText(task.criteria)).toBeNull();
    await fireEvent.click(group.getByRole("button",{name:"Criteria"}));
    expect(group.getByText(task.criteria)).toBeVisible();
    await fireEvent.click(group.getByRole("button",{name:"Evidence"}));
    expect(group.getByText(proposal.evidence)).toBeVisible();
    expect(write).not.toHaveBeenCalled();
    const decision={id:7,kind:"decision",manager:manager.id,proposalId:5,ticket:root.id,text:"Created Lola draft",at:proposal.at};
    write.mockResolvedValueOnce(JSON.stringify({...data,version:2,tickets:[root],proposals:[data.proposals[1]],events:[...data.events,decision]}));
    await fireEvent.click(group.getByRole("button",{name:"Add to Lola · Verify update"}));
    expect(payload()).toMatchObject({op:"acceptProposal",managerId:manager.id,rev:13,proposalId:5,task});
    expect(payload().task).toEqual(task);
    expect(await group.findByText("Open "+root.id)).toBeVisible();
    expect(group.getByText("1 to review")).toBeVisible();
    expect(group.getAllByRole("button",{name:/^Add to Lola ·/})).toHaveLength(1);
    expect(write).toHaveBeenCalledTimes(1);
    expect(work.page).toBe("chat");
  });

  it("adds only eligible drafts from the same reply in a single request",async()=>{
    const offers=[proposal,{...proposal,id:6,title:"Review the build"},{...proposal,id:7,title:"Needs a check",issueId:"reserved"}].map(p=>({...p,replyId:4}));
    const other={...proposal,id:11,replyId:10,title:"Another report"};
    const event={id:4,kind:"reply",manager:"m1",text:"A report",at:proposal.at};
    const data={version:1,managers:[manager],proposals:[...offers,other],tickets:[],events:[
      event,
      ...offers.map(p=>({kind:"proposal",id:p.id,manager:p.manager,text:p.title,at:p.at})),
      {...event,id:10,text:"A newer report"},
      {kind:"proposal",id:other.id,manager:other.manager,text:other.title,at:other.at},
    ]};
    read.mockResolvedValue(JSON.stringify(data));
    work.go("chat",manager.id);
    render(WorkWorkspace);
    const batch = await screen.findByRole("button",{name:"Add 2 to Lola"});
    expect(screen.queryByRole("button",{name:/^Add all/})).toBeNull();
    write.mockResolvedValueOnce(JSON.stringify({...data,version:2,proposals:[offers[2],other]}));
    await fireEvent.click(batch);
    expect(payload()).toEqual({op:"acceptProposals",proposalIds:[5,6],rev:13,managerId:"m1",replyId:4,request:expect.any(String)});
    await waitFor(()=>expect(work.proposals.map(p=>p.id)).toEqual([7,11]));
    expect(work.page).toBe("chat");
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("queues only selected unstarted tickets after confirmation, keeping the reviewed revisions",async()=>{
    const offers=Array.from({length:4},(_,i)=>({...proposal,id:5+i,title:"Review package "+i,replyId:4}));
    const tickets=offers.map((offer,i)=>({...root,...task,rev:7+i,title:offer.title,id:"LOL-"+(i+1),projects:["api"],state:i===3 ? "running" : "draft"}));
    const at=proposal.at;
    const events=[
      ...offers.map(p=>({kind:"proposal",id:p.id,manager:p.manager,text:p.title,at})),
      ...tickets.map((t,i)=>({id:9+i,kind:"decision",manager:t.manager,ticket:t.id,proposalId:offers[i].id,text:"Created Lola draft · "+t.title,at})),
    ];
    const data={version:2,managers:[manager],tickets,events};
    read.mockResolvedValue(JSON.stringify(data));
    write.mockResolvedValue(JSON.stringify({...data,version:3}));
    work.go("chat",manager.id);
    render(WorkWorkspace);
    render(ConfirmDialog);
    const start=await screen.findByRole("button",{name:"Start remaining (3)"});
    work.editText(work.byID.get("LOL-1")!,"brief","Still editing");
    await fireEvent.click(await screen.findByRole("button",{name:"Start remaining (2)"}));
    expect(within(await screen.findByRole("dialog")).queryByText(/^LOL-1 ·/)).toBeNull();
    await fireEvent.click(screen.getByRole("button",{name:"Cancel"}));
    delete work.ticketEdits["LOL-1"];
    await screen.findByRole("button",{name:"Start remaining (3)"});
    await fireEvent.click(start);
    let dialog=within(await screen.findByRole("dialog"));
    expect(dialog.getByText(/^LOL-2 ·/)).toBeVisible();
    expect(dialog.queryByText(/^LOL-4 ·/)).toBeNull();
    expect(dialog.getAllByText(/ · Host$/)).toHaveLength(1);
    expect(dialog.getByText("3 of 3 selected")).toBeVisible();
    expect(dialog.getByText("Local only · No PR")).toBeVisible();
    const boxes=dialog.getAllByRole("checkbox");
    for (const box of boxes) await fireEvent.click(box);
    expect(dialog.getByText("0 of 3 selected")).toBeVisible();
    expect(dialog.getByRole("button",{name:"Start work"})).toBeDisabled();
    confirm.accept();
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(dialog.getByRole("button",{name:"Cancel"}));
    await fireEvent.click(start);
    dialog=within(await screen.findByRole("dialog"));
    await fireEvent.click(dialog.getByRole("checkbox",{name:/LOL-2/}));
    expect(write).not.toHaveBeenCalled();
    await fireEvent.click(dialog.getByRole("button",{name:"Start work"}));
    expect(payload()).toEqual({op:"startTickets",managerId:manager.id,rev:13,tickets:[{id:"LOL-1",rev:7},{id:"LOL-3",rev:9}],request:expect.any(String)});
    expect(write).toHaveBeenCalledTimes(1);
    expect(work.page).toBe("chat");
  });

  it("turns Add all into one linked receipt, including after reload and activity jumps",async()=>{
    const offers=Array.from({length:4},(_,i)=>({...proposal,id:5+i,title:"Verify package "+(i+1),replyId:4}));
    const tickets=offers.map((offer,i)=>({...root,title:offer.title,id:"LOL-"+(i+1),projects:["api"]}));
    const events=offers.map(p=>({kind:"proposal",id:p.id,manager:p.manager,text:p.title,at:p.at}));
    const at="2026-01-03T08:03:00Z";
    const records=tickets.flatMap((t,i)=>[
      {id:9+i*2,kind:"plan",manager:t.manager,ticket:t.id,text:t.title,at},
      {id:10+i*2,kind:"decision",manager:t.manager,ticket:t.id,proposalId:offers[i].id,text:"Created Lola draft · "+t.title,at},
    ]);
    const result=JSON.stringify({version:2,managers:[manager],tickets,events:[...events,...records]});
    read.mockResolvedValueOnce(JSON.stringify({version:1,managers:[manager],proposals:offers,events})).mockResolvedValue(result);
    write.mockResolvedValueOnce(result);
    work.go("chat",manager.id);
    const {container}=render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Add all to Lola (4)"}));
    expect(await screen.findByRole("heading",{name:"4 tickets added"})).toBeVisible();
    expect(payload().proposalIds).toEqual([5,6,7,8]);
    expect(work.data.events).toHaveLength(12);
    await work.refresh();
    const chat=within(container.querySelector<HTMLElement>("[data-work-messages]")!);
    expect(chat.getAllByRole("listitem")).toHaveLength(4);
    expect(chat.queryByText(/Created Lola draft|Ticket|Decision/)).toBeNull();
    for (const ticket of tickets) expect(chat.getAllByText(ticket.title)).toHaveLength(1);
    await fireEvent.click(screen.getByRole("button",{name:/^Decision .*Verify package 3/}));
    expect(document.activeElement).toHaveAttribute("data-event","7");
    await fireEvent.click(chat.getByRole("button",{name:/Open LOL-3/}));
    expect(work.ticketID).toBe("LOL-3");
    expect(write).toHaveBeenCalledTimes(1);
  });

  it("keeps all suggestions visible on a stale batch and never retries a subset",async()=>{
    const offers=[{...proposal,replyId:4},{...proposal,id:6,title:"Second",replyId:4}];
    read.mockResolvedValue(JSON.stringify({version:1,managers:[manager],proposals:offers,tickets:[],events:[]}));
    write.mockRejectedValueOnce(new Error("Work changed. Refresh and retry."));
    render(WorkWorkspace);
    const batch=await screen.findByRole("button",{name:"Add all to Lola (2)"});
    await fireEvent.click(batch);
    expect(await screen.findByRole("alert")).toHaveTextContent("Work changed");
    expect(work.proposals).toHaveLength(2);
    expect(write).toHaveBeenCalledTimes(1);
    expect(payload().op).toBe("acceptProposals");
  });

  it("reveals the entire proposed brief on demand without shortening what is approved",async()=>{
    const brief="Check the coverage first. "+"Verify dependency versions and document each unknown. ".repeat(9).trim();
    read.mockResolvedValue(JSON.stringify({version:1,managers:[manager],proposals:[{...proposal,brief}],tickets:[],events:[]}));
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Show details for Verify update"}));
    expect(screen.getByText("Check the coverage first.")).toBeVisible();
    expect(screen.queryByText(/document each unknown/)).toBeNull();
    expect(screen.queryByText(proposal.evidence)).toBeNull();
    await fireEvent.click(screen.getByRole("button",{name:"Show full brief"}));
    expect(screen.getByText(/document each unknown/)).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:"Show less"}));
    await fireEvent.click(screen.getByRole("button",{name:"Add to Lola · Verify update"}));
    expect(payload().task.brief).toEqual(brief);
  });
  it("previews the precise issue and destination in chat and publishes only after approval",async()=>{
    conversation();
    const action=await screen.findByRole("button",{name:"Preview Linear issue · Verify update"});
    const view={team:"Web (WEB)",project:"Product",title:task.title,description:"Reviewed description",review:"checked"};
    write.mockResolvedValueOnce(JSON.stringify(view));
    await fireEvent.click(action);
    const dialog=await screen.findByRole("dialog",{name:"Create Linear issue?"});
    expect(dialog).toHaveTextContent("Web (WEB) · Product");
    expect(dialog).toHaveTextContent(task.title);
    expect(dialog).toHaveTextContent(view.description);
    expect(write).toHaveBeenCalledTimes(1);
    expect(payload()).toMatchObject({op:"previewProposal",managerId:"m1",rev:13,proposalId:5,task});
    await fireEvent.click(within(dialog).getByRole("button",{name:"Create Linear issue"}));
    expect(JSON.parse(write.mock.calls[1][0])).toMatchObject({op:"publishProposal",proposalId:5,rev:13,review:view.review,task});
    expect(work.page).toBe("chat");
  });

  it("allows declining in place, keeping siblings and the report when cancelled",async()=>{
    conversation();
    const action=await screen.findByRole("button",{name:"Dismiss proposal · Verify update"});
    await fireEvent.click(action);
    await fireEvent.click(within(screen.getByRole("dialog")).getByRole("button",{name:"Cancel"}));
    expect(write).not.toHaveBeenCalled();
    expect(work.proposals).toHaveLength(2);
    await fireEvent.click(action);
    await fireEvent.click(within(screen.getByRole("dialog")).getByRole("button",{name:"Dismiss proposal"}));
    expect(payload()).toMatchObject({op:"dismissProposal",proposalId:5,managerId:"m1",rev:13});
    expect(payload().task).toBeUndefined();
    expect(work.page).toBe("chat");
  });

  it("skips quick creation for pending and uncertain Linear submissions",async()=>{
    const data=JSON.parse(snapshot);
    data.proposals=[{...proposal,issueId:"prior"},{...proposal,id:9,publishing:true,title:"In flight"}];
    read.mockResolvedValue(JSON.stringify(data));
    render(WorkWorkspace);
    expect(await screen.findByText(/Linear creation unconfirmed/)).toBeVisible();
    expect(screen.queryByText("In flight")).toBeNull();
    expect(screen.queryByRole("button",{name:/^Approve as Lola/})).toBeNull();
    expect(screen.queryByRole("button",{name:/^Preview Linear issue/})).toBeNull();
    await fireEvent.click(screen.getByRole("button",{name:"Dismiss proposal · Verify update"}));
    expect(confirm.request?.body).toContain("Check Linear first");
    confirm.accept();
    expect(payload()).toMatchObject({op:"dismissProposal",proposalId:5,issue:"prior"});
  });
  it("keeps the task after a later reply and creates just the edited draft on request",async()=>{
    await review();
    await fireEvent.input(screen.getByLabelText("Title"),{target:{value:"Edited"}});
    await fireEvent.click(screen.getByRole("button",{name:"Add to Lola"}));
    expect(payload()).toMatchObject({op:"acceptProposal",managerId:"m1",rev:13,proposalId:5,task:{...task,title:"Edited"}});
    await waitFor(()=>expect(work.count).toBe(0));
    expect(write).toHaveBeenCalledTimes(1);
  });
  it("requires a second explicit action after showing the exact Linear target and issue",async()=>{
    await review();
    const response={team:"Web (WEB)",project:"Product",title:task.title,description:"Reviewed description",review:"checked"};
    write.mockResolvedValueOnce(JSON.stringify(response));
    await fireEvent.click(screen.getByRole("button",{name:"Preview Linear issue"}));
    expect(await screen.findByText(/Web \(WEB\) · Product/)).toBeTruthy();
    expect(screen.getByText("Reviewed description")).toBeTruthy();
    expect(payload()).toMatchObject({op:"previewProposal",proposalId:5,task});
    expect(write).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole("button",{name:"Create Linear issue"}));
    expect(JSON.parse(write.mock.calls[1][0])).toMatchObject({op:"publishProposal",proposalId:5,rev:13,review:"checked",task});
    await waitFor(()=>expect(work.page).toBe("inbox"));
  });
  it("allows dismissing without creating a ticket",async()=>{
    await review();
    await fireEvent.click(screen.getByText("Dismiss"));
    expect(write).not.toHaveBeenCalled();
    confirm.accept();
    expect(payload().op).toBe("dismissProposal");
    await waitFor(()=>expect(work.count).toBe(0));
  });
  it("can propose follow-ups from a selected report without re-running it",async()=>{
    read.mockResolvedValueOnce(JSON.stringify({version:1, managers:[manager], tickets:[],events:[
      {kind:"reply",id:9,manager:"m1",text:"No automation enabled",at:proposal.at,reportId:8,reportOnly:true},
    ]}));
    work.go("chat","m1");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Propose follow-ups"}));
    expect(payload()).toMatchObject({op:"propose",managerId:"m1",rev:13,replyId:9});
    expect(write).toHaveBeenCalledTimes(1);
  });
  it("offers a separate proposal request in chat",async()=>{
    work.go("chat","m1");
    render(WorkWorkspace);
    await fireEvent.input(await screen.findByLabelText("Message Delivery"),{target:{value:"Offer follow-ups"}});
    await fireEvent.click(screen.getByRole("button",{name:"Propose"}));
    expect(payload()).toMatchObject({op:"propose",text:"Offer follow-ups",managerId:"m1"});
  });
  it("requires a checked destination and explicit confirmation for unattended Linear creation", async()=>{
    const old=store.projects;
    try {
      store.projects=[{name:"api",label:"API"} as ProjectInfo];
      work.go("automations");
      render(WorkWorkspace);
      render(ConfirmDialog);
      await fireEvent.click(await screen.findByText("Track releases"));
      await fireEvent.click(screen.getByLabelText(/All projects/));
      await fireEvent.input(screen.getByLabelText("Prompt"),{target:{value:"Go 1.26"}});
      await fireEvent.change(screen.getByLabelText("Follow-up tasks"),{target:{value:"linear"}});
      const save=screen.getByText("Create manager");
      expect(save).toBeDisabled();
      await fireEvent.change(screen.getByLabelText("Linear destination"),{target:{value:"api"}});
      const destination={repository:"api",team:"Engineering (ENG)",project:"Shop",token:"target"};
      write.mockResolvedValueOnce(JSON.stringify(destination));
      await fireEvent.click(screen.getByText("Check destination"));
      expect(payload()).toMatchObject({op:"previewDestination",task:{project:"api"}});
      await waitFor(()=>expect(save).not.toBeDisabled());
      await fireEvent.click(save);
      expect(await screen.findByRole("dialog")).toHaveTextContent("Engineering (ENG) · Shop");
      expect(screen.getByRole("dialog")).toHaveTextContent("without review");
      expect(write).toHaveBeenCalledTimes(1);
      confirm.accept();
      expect(JSON.parse(write.mock.calls[1][0]).manager).toMatchObject({output:"linear",destination});
    } finally {store.projects=old;}
  });
  it("can set up the workspace manager directly from the automation picker",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1, managers:[],tickets:[]}));
    work.go("automations");
    render(WorkWorkspace);
    const picker=await screen.findByLabelText("Manager");
    await fireEvent.change(picker,{target:{value:"lola"}});
    await fireEvent.click(screen.getByText("Review dependency alerts"));
    await fireEvent.click(screen.getByText("Select projects"));
    expect(screen.getByLabelText("Name")).toHaveValue("Lola");
    await fireEvent.click(screen.getByLabelText(/All projects/));
    await fireEvent.click(screen.getByRole("button",{name:"Back to automation"}));
    await fireEvent.click(screen.getByText("Create automation"));
    confirm.accept();
    expect(payload().manager).toMatchObject({id:"lola",name:"Lola",routine:"",web:false,dependabot:false,automations:[{name:"Security",dependabot:true,trigger:"weekdays"}]});
  });
  it("keeps the existing manager settings separate from one new discovery schedule", async()=>{
    const lola={...manager,id:"lola",name:"Lola",all:true,dailyRuns:3,routine:"Private status",reportTimes:["07:00"]};
    read.mockResolvedValue(JSON.stringify({version:1, managers:[lola],tickets:[]}));
    work.go("settings","lola");
    work.automation="competitors";
    render(WorkWorkspace);
    render(ConfirmDialog);
    expect(await screen.findByLabelText("Automation name")).toHaveValue("Competitor watch");
    expect(screen.queryByText("New report")).toBeNull();
    const web=screen.getByLabelText("Search the web");
    expect(web).not.toBeChecked();
    expect(web).not.toBeVisible();
    expect(screen.getByText("Review access")).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:"Manage access for Web search"}));
    expect(screen.getByRole("group",{name:"Capabilities"})).toContainElement(web);
    expect(web).toHaveFocus();
    expect(screen.getByLabelText("Standing instructions")).toBeVisible();
    expect(screen.queryByRole("textbox",{name:"Prompt"})).toBeNull();
    await fireEvent.click(web);
    expect(web).toBeChecked();
    await fireEvent.click(screen.getByRole("button",{name:"Back to automation"}));
    const prompt=screen.getByLabelText("Prompt");
    expect(prompt).toBeInvalid();
    await fireEvent.click(screen.getByText("Fill in your product and audience"));
    const field=prompt as HTMLTextAreaElement;
    expect(field.value.slice(field.selectionStart,field.selectionEnd)).toBe("[your product and audience]");
    await fireEvent.input(prompt,{target:{value:"Invoices for small teams"}});
    expect(prompt).toBeValid();
    await fireEvent.click(screen.getByRole("button",{name:"Manager settings"}));
    await fireEvent.click(web);
    expect(web).not.toBeChecked();
    expect(screen.getByText(/Waiting for access/)).toBeVisible();
    await fireEvent.click(web);
    await fireEvent.click(screen.getByRole("button",{name:"Back to automation"}));
    expect(screen.getByLabelText("Prompt")).toHaveValue("Invoices for small teams");
    await fireEvent.click(screen.getByText("Create automation"));
    expect(await screen.findByRole("dialog")).toHaveTextContent("separate agent call");
    confirm.accept();
    expect(payload().manager).toMatchObject({id:"lola",dailyRuns:3,capabilities:{web:true,dependabot:false},web:false,routine:"Private status",reportTimes:["07:00"],automations:[{name:"Competitor watch",trigger:"daily",output:"review",web:true,prompt:"Invoices for small teams"}]});
  });
  it("separates reports and discoveries from run history and opens the corresponding proposal",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1,managers:[manager],tickets:[],proposals:[{...proposal,replyId:4}],events:[
      {id:3,kind:"routine",run:"Competitor watch",manager:"m1",text:"Look for changes",at:proposal.at},
      {id:4,kind:"reply",reportId:3,reportName:"Competitor watch",manager:"m1",text:"New billing tool",at:proposal.at,
        findings:[{name:"Billing app",url:"https://vendor.example/pricing",details:"Usage-based tier",new:true}]}
    ]}));
    work.go("automations");
    render(WorkWorkspace);
    await fireEvent.click(await screen.findByRole("button",{name:"Results"}));
    expect(screen.getByText("New billing tool")).toBeVisible();
    expect(screen.getByText("Usage-based tier")).toBeVisible();
    expect(screen.getByText("1 newly discovered")).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:/^Review task ·/}));
    expect(await screen.findByText("Advisory 123")).toBeVisible();
    expect(write).not.toHaveBeenCalled();
  });
  it("configures a competitor watch with a prefilled prompt and optional review",async()=>{
    work.go("automations");
    render(WorkWorkspace);
    render(ConfirmDialog);
    await fireEvent.click(await screen.findByText("Watch competitors"));
    await fireEvent.click(screen.getByLabelText(/All projects/));
    expect(screen.getByLabelText("Follow-up tasks")).toHaveValue("review");
    const brief=screen.getByLabelText("Prompt");
    expect(brief).toBeRequired();
    expect(screen.queryByText("Check public pages")).toBeNull();
    await fireEvent.input(brief,{target:{value:"Salon booking for small businesses"}});
    await fireEvent.change(screen.getByLabelText("Trigger"),{target:{value:"weekdays"}});
    await fireEvent.click(screen.getByText("Create manager"));
    expect(await screen.findByRole("dialog")).toHaveTextContent("Needs you");
    expect(write).not.toHaveBeenCalled();
    confirm.accept();
    expect(payload().manager).toMatchObject({web:true,routine:"Salon booking for small businesses",output:"review",reportTimes:["06:00"],weekdaysOnly:true});
  });
  it("previews and saves multiple weekdays and times without changing the existing prompt",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1, managers:[{...manager,routine:"Morning",dailyRuns:4}],tickets:[]}));
    work.go("settings",manager.id);
    work.automation="schedule";
    render(WorkWorkspace);
    const trigger=await screen.findByLabelText("Trigger");
    await fireEvent.change(trigger,{target:{value:"weekly"}});
    await fireEvent.click(screen.getByRole("button",{name:"Mon"}));
    expect(screen.getByText("Create automation")).toBeDisabled();
    await fireEvent.click(screen.getByRole("button",{name:"Fri"}));
    await fireEvent.click(screen.getByRole("button",{name:"Tue"}));
    await fireEvent.click(screen.getByText("Add time"));
    await fireEvent.input(screen.getByLabelText("Also at"),{target:{value:"13:30"}});
    expect(screen.getByText("Next runs")).toBeVisible();
    await fireEvent.click(screen.getByText("Create automation"));
    confirm.accept();
    expect(payload().manager).toMatchObject({routine:"Morning",automations:[{trigger:"weekly",reportDays:[2,5],reportTimes:["06:00","13:30"]}]});
  });
  it("edits one automation at a time and reveals a missing prompt on save",async()=>{
    read.mockResolvedValue(JSON.stringify({version:1, managers:[{...manager,dailyRuns:3,automations:[
      {name:"Market",trigger:"weekly",reportDays:[3],at:"08:00",prompt:"Find new entrants",web:true},
      {name:"Releases",trigger:"monthly",monthDay:31,at:"09:00",prompt:"Check releases"},
    ]}],tickets:[]}));
    work.go("settings",manager.id);
    work.automation="edit";
    render(WorkWorkspace);
    await screen.findByRole("list",{name:"Automations"});
    expect(screen.queryByLabelText("Choose automation")).toBeNull();
    expect(screen.getByText("Wed at 08:00 local time")).toBeVisible();
    expect(screen.getByText("Last day of the month at 09:00 local time")).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:"Edit Market"}));
    expect(work.backName).toBe("Delivery’s automations");
    const prompt=screen.getByRole("textbox",{name:"Prompt"});
    expect(prompt).toHaveValue("Find new entrants");
    expect(screen.getByRole("button",{name:"Wed"})).toHaveAttribute("aria-pressed","true");
    await fireEvent.input(prompt,{target:{value:""}});
    await fireEvent.click(screen.getByRole("button",{name:"All automations"}));
    expect(screen.getByText("Incomplete")).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:"Edit Releases"}));
    expect(screen.getByRole("textbox",{name:"Prompt"})).toHaveValue("Check releases");
    expect(screen.getByRole("combobox",{name:"Day of month"})).toHaveValue("31");
    await fireEvent.click(screen.getByText("Save manager"));
    expect(write).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Automation name")).toHaveValue("Market");
    const revealed=screen.getByRole("textbox",{name:"Prompt"});
    expect(revealed).toBeVisible();
    expect(revealed).toHaveValue("");
    await fireEvent.input(revealed,{target:{value:"Find products for salons"}});
    await fireEvent.click(screen.getByText("Save manager"));
    confirm.accept();
    expect(payload().manager.automations).toMatchObject([
      {prompt:"Find products for salons",web:true,trigger:"weekly",reportDays:[3],reportTimes:["08:00"]},
      {prompt:"Check releases",web:false,trigger:"monthly",monthDay:31,reportTimes:["09:00"]},
    ]);
  });
  it("switches from a monthly schedule to an interval without stale calendar fields",async()=>{
    work.go("settings",manager.id);
    work.automation="schedule";
    render(WorkWorkspace);
    const trigger=await screen.findByLabelText("Trigger");
    await fireEvent.change(trigger,{target:{value:"monthly"}});
    await fireEvent.change(screen.getByLabelText("Day of month"),{target:{value:"31"}});
    await fireEvent.change(trigger,{target:{value:"interval"}});
    await fireEvent.change(screen.getByLabelText("Unit"),{target:{value:"60"}});
    await fireEvent.input(screen.getByLabelText("Every"),{target:{value:"6"}});
    await fireEvent.click(screen.getByText("Create automation"));
    confirm.accept();
    const a=payload().manager.automations[0];
    expect(a).toMatchObject({trigger:"interval",interval:360,reportTimes:[]});
    expect(a.monthDay).toBeUndefined();
  });
});
