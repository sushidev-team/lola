import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { store, type ProjectInfo } from "$lib/store.svelte";
import { nav } from "$lib/nav.svelte";
import { work } from "$lib/work.svelte";
import { confirm } from "$lib/confirm.svelte";
import type { WorkerPreview } from "$lib/work";
import WorkWorkspace from "./WorkWorkspace.svelte";
import ConfirmDialog from "../ConfirmDialog.svelte";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService: { Work: vi.fn(), WorkChange: vi.fn() },
}));

const read=vi.mocked(DaemonService.Work);
const write=vi.mocked(DaemonService.WorkChange);
const actions=()=>write.mock.calls.map(([json])=>JSON.parse(json));
const original=store.projects;
const project={name:"api",label:"API server",repo:"shop/api",defaultBranch:"stable",agent:"codex",sandboxed:true} as ProjectInfo;
const preview:WorkerPreview={
  destination:{repository:"api",agent:"codex",branch:"stable",team:"",project:"",token:"verified"},
  repo:"shop/api",sandboxed:true,
};
beforeEach(()=>{
  work.reset();
  store.projects=[project,
    {...project,name:"stack",label:"Stack",kind:"stack"},
    {...project,name:"backend",label:"Backend",stack:"stack"}];
});
afterEach(()=>{
  cleanup();
  nav.backFromWork();
  store.projects=original;
  work.reset();
  confirm.cancel();
  vi.resetAllMocks();
});


const sample={
  id:"LOL-42",rev:5,manager:"m1",state:"draft",projects:["api"],priority:1,labels:["Security","Dependencies"],
  title:"Update the lockfile",brief:"Refresh direct dependencies.",criteria:"Package tests pass.",limit:4,attempts:0,
  created:"2026-10-10T12:31:00Z",updated:"2026-10-10T12:31:00Z",
};
const saved={
  id:"r1",enabled:true,destination:preview.destination,labels:["Security"],match:"all",mode:"merge",files:["package-lock.json"],
};
const button=(name:string)=>screen.getByRole("button",{name});
const save=()=>button("Save manager");
async function openRules(changes:object={},target:{project?:string;rule?:string}={},tickets:object[]=[sample]) {
  const manager={id:"m1",name:"Security",all:true,rev:1,dailyRuns:0,capabilities:{web:false,dependabot:false},...changes};
  const data=JSON.stringify({version:1,managers:[manager],tickets});
  read.mockResolvedValue(data);
  write.mockResolvedValue(data);
  work.go("settings",manager.id);
  work.ruleTarget=target;
  render(WorkWorkspace);
  render(ConfirmDialog);
  if(target.rule) await screen.findByText("Enable rule");
  else await screen.findByText("Add rule");
}

it("saves a disabled rule without requesting permission or starting a worker",async()=>{
  await openRules({}, {project:"api"});
  expect(screen.getByText("Rules for API server")).toBeInTheDocument();
  await fireEvent.click(button("Add rule"));
  expect(screen.getByLabelText("Enable rule")).not.toBeChecked();
  const projectField=screen.getByLabelText("Project");
  expect(projectField).toHaveValue("api");
  expect(within(projectField).queryByText("Stack")).toBeNull();
  expect(within(projectField).getByText("Backend")).toBeInTheDocument();
  await fireEvent.click(button("Add label Dependencies"));
  expect(screen.getByText(sample.title)).toBeInTheDocument();
  await fireEvent.click(save());
  expect(actions()).toMatchObject([{op:"saveManagerRules",tickets:[],manager:{
    ticketRules:[{enabled:false,labels:["Dependencies"],mode:"worker",destination:{repository:"api",token:""}}]
  }}]);
});

it("previews the exact merge scope, checked worker and eligible ticket revisions before saving",async()=>{
  await openRules({},{project:"api",rule:"new"},[sample,{...sample,id:"LOL-43",title:"Manual",manualOnly:true},
    {...sample,id:"LOL-44",title:"Wrong case",labels:["security"]},{...sample,id:"LOL-45",title:"Other project",projects:["backend"]}]);
  await fireEvent.click(screen.getByLabelText("Enable rule"));
  expect(screen.getByLabelText("Runs per day")).toHaveValue(1);
  expect(screen.getByLabelText("Max workers")).toHaveDisplayValue("1");
  const input=screen.getByLabelText("Ticket labels");
  await fireEvent.input(input,{target:{value:"Security"}});
  await fireEvent.keyDown(input,{key:"Enter"});
  expect(screen.getByText(sample.title)).toBeInTheDocument();
  for (const title of ["Manual","Wrong case","Other project"]) expect(screen.queryByText(title)).toBeNull();
  await fireEvent.click(button("Merge after checks"));
  const files=screen.getByLabelText("Files Lola may merge");
  await fireEvent.input(files,{target:{value:"./*.json"}});
  await fireEvent.click(save());
  expect(write).not.toHaveBeenCalled();
  expect(screen.getByText(/without hidden files/)).toBeInTheDocument();
  await fireEvent.input(files,{target:{value:"package.json\npackage-lock.json"}});
  write.mockResolvedValueOnce(JSON.stringify(preview));
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  expect(actions()).toEqual([{op:"previewWorker",task:{project:"api"}}]);
  for (const term of ["Allow automatic merges","API server","shop/api","stable","Codex","Docker","Security","package.json","package-lock.json","LOL-42",sample.title]) expect(dialog).toHaveTextContent(term);
  expect(dialog).not.toHaveTextContent("verified");
  await fireEvent.click(within(dialog).getByText("Allow merges and save"));
  expect(actions()[1]).toMatchObject({op:"saveManagerRules",tickets:[{id:"LOL-42",rev:5}],manager:{dailyRuns:1,workerCap:1,
    ticketRules:[{enabled:true,mode:"merge",match:"all",labels:["Security"],files:["package.json","package-lock.json"],destination:preview.destination}],
  }});
});

it("holds an ambiguous match and restricts project-wide rules to local work",async()=>{
  await openRules({ticketRules:[saved],workerCap:1,dailyRuns:4},{project:"api",rule:"new"});
  await fireEvent.click(screen.getByLabelText("Enable rule"));
  await fireEvent.change(screen.getByLabelText("Match"),{target:{value:"project"}});
  expect(button("Merge after checks")).toBeDisabled();
  expect(button("Open a pull request")).toBeDisabled();
  expect(screen.getByText(/Another enabled rule/)).toBeInTheDocument();
  await fireEvent.change(screen.getByLabelText("Match"),{target:{value:"any"}});
  await fireEvent.click(button("Add label Dependencies"));
  await fireEvent.click(button("Open a pull request"));
  expect(screen.getByText("Multiple rules")).toBeInTheDocument();
  write.mockResolvedValue(JSON.stringify(preview));
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  expect(dialog).not.toHaveTextContent(sample.title);
  expect(dialog).toHaveTextContent("0 matching tickets");
  await fireEvent.click(within(dialog).getByText("Allow merges and save"));
  expect(actions().at(-1)).toMatchObject({op:"saveManagerRules",tickets:[],manager:{ticketRules:[saved,{mode:"pr",enabled:true,match:"any",labels:["Dependencies"]}]}});
});

it("never silently replaces a saved approval after a repository change",async()=>{
  await openRules({ticketRules:[saved],workerCap:1,dailyRuns:4});
  const moved={...preview,destination:{...preview.destination,token:"new",branch:"release"}};
  write.mockResolvedValue(JSON.stringify(moved));
  await fireEvent.click(save());
  expect(await screen.findByText(/Worker settings changed/)).toBeInTheDocument();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(actions().every(a=>a.op==="previewWorker")).toBe(true);
  await fireEvent.click(button("Check worker again"));
  await waitFor(()=>expect(screen.queryByText("Check worker again")).toBeNull());
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("release");
  await fireEvent.click(within(dialog).getByText("Cancel"));
  expect(actions().every(a=>a.op==="previewWorker")).toBe(true);
});

it.each(["api","backend"])("opens an inactive rule with the ticket’s project and labels for %s",async project=>{
  const data=JSON.stringify({version:1,managers:[{id:"m1",name:"Security",all:true,rev:1}],tickets:[{...sample,projects:[project]}]});
  read.mockResolvedValue(data);
  write.mockResolvedValue(data);
  nav.goWork();
  work.go("tickets");
  work.go("ticket","m1",sample.id);
  render(WorkWorkspace);
  render(ConfirmDialog);
  await fireEvent.click(await screen.findByRole("button",{name:"More ticket actions"}));
  await fireEvent.click(screen.getByText("Automate similar tickets"));
  expect(await screen.findByLabelText("Project")).toHaveValue(project);
  expect(button("Remove Dependencies")).toBeInTheDocument();
  expect(button("Remove Security")).toBeInTheDocument();
  expect(screen.getByLabelText("Enable rule")).not.toBeChecked();
  expect(screen.getByText(sample.title)).toBeInTheDocument();
  await fireEvent.click(button("Cancel"));
  expect(work.page).toBe("ticket");
  expect(work.ticketID).toBe(sample.id);
  expect(write).not.toHaveBeenCalled();
});

it("warns before a label matches a merge rule and keeps the property change scoped",async()=>{
  const data=JSON.stringify({version:1,managers:[{id:"m1",name:"Security",all:true,rev:1,ticketRules:[saved]}],tickets:[{...sample,labels:[]}]});
  read.mockResolvedValue(data);
  write.mockResolvedValue(data);
  work.go("tickets");
  render(WorkWorkspace);
  render(ConfirmDialog);
  await fireEvent.click(await screen.findByRole("button",{name:"Change labels for LOL-42"}));
  const menu=within(screen.getByRole("dialog"));
  await fireEvent.click(menu.getByText("Security"));
  expect(menu.getByText(/merge after checks automatically/)).toBeInTheDocument();
  await fireEvent.click(menu.getByText("Save labels"));
  expect(actions()).toMatchObject([{op:"setProperty",ticketId:"LOL-42",rev:5,property:"labels",ticket:{labels:["Security"]}}]);
});

it("retains a per-ticket hold until explicit permission is restored",async()=>{
  const data=JSON.stringify({version:1,managers:[{id:"m1",name:"Security",all:true,rev:1,ticketRules:[saved]}],tickets:[{...sample,manualOnly:true}]});
  read.mockResolvedValue(data);
  write.mockResolvedValue(data);
  work.go("ticket","m1",sample.id);
  render(WorkWorkspace);
  render(ConfirmDialog);
  const props=await screen.findByRole("button",{name:"Ticket properties"});
  if(!screen.queryByRole("complementary",{name:"Ticket properties"})) await fireEvent.click(props);
  await fireEvent.click(button("Apply ticket rules"));
  expect(write).not.toHaveBeenCalled();
  const dialog=await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("package-lock.json");
  await fireEvent.click(within(dialog).getByText("Allow ticket rules"));
  expect(actions()).toMatchObject([{op:"setProperty",ticketId:"LOL-42",rev:5,property:"automation",ticket:{manualOnly:false}}]);
});

it("adds only the selected labels to automated To do tickets and previews the relevant rule",async()=>{
  const manager={id:"m1",name:"Security",all:true,rev:1,dailyRuns:4,workerCap:1,ticketRules:[saved],
    routine:"Check the repository",routineName:"Delivery",reportTimes:["06:00"]};
  const data=JSON.stringify({version:1,managers:[manager]});
  read.mockResolvedValue(data);
  write.mockResolvedValueOnce(JSON.stringify(preview)).mockResolvedValue(data);
  work.editAutomation("m1","");
  render(WorkWorkspace);
  render(ConfirmDialog);
  await fireEvent.change(await screen.findByLabelText("Follow-up tasks"),{target:{value:"lola"}});
  await fireEvent.click(button("Add label Security"));
  expect(screen.getByText(/API server · Merge after checks automatically/)).toBeInTheDocument();
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("Matching ticket rules can start work automatically");
  expect(dialog).toHaveTextContent("Delivery");
  expect(dialog).toHaveTextContent("4 runs per day");
  expect(dialog).not.toHaveTextContent("Daily limit");
  await fireEvent.click(within(dialog).getByText("Allow merges and save"));
  expect(actions()[1]).toMatchObject({op:"saveManagerRules",manager:{output:"lola",ticketLabels:["Security"],ticketRules:[saved]}});
});

it("rejects a stale ticket list between the preview and confirmation",async()=>{
  await openRules({ticketRules:[saved],workerCap:1,dailyRuns:4});
  write.mockResolvedValueOnce(JSON.stringify(preview));
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  work.data={...work.data,tickets:work.data.tickets.map(t=>({...t,rev:t.rev+1}))};
  await fireEvent.click(within(dialog).getByText("Allow merges and save"));
  expect(work.error).toContain("changed");
  expect(actions()).toEqual([{op:"previewWorker",task:{project:"api"}}]);
});

it("lets a new ticket keep its matching labels while opting out of automatic start",async()=>{
  const data=JSON.stringify({version:1,managers:[{id:"m1",name:"Security",all:true,rev:1,ticketRules:[saved]}]});
  read.mockResolvedValue(data);
  write.mockResolvedValue(data);
  work.go("tickets");
  work.create({manager:"m1",projects:["api"],title:sample.title,brief:sample.brief,criteria:sample.criteria});
  render(WorkWorkspace);
  await fireEvent.click(await screen.findByRole("button",{name:"Add label Security"}));
  expect(screen.getByText(/merge after checks automatically/)).toBeVisible();
  await fireEvent.click(screen.getByLabelText("Start manually only"));
  expect(screen.queryByText(/merge after checks automatically/)).toBeNull();
  await fireEvent.click(button("Create ticket"));
  expect(actions()).toMatchObject([{op:"ticket",ticket:{labels:["Security"],manualOnly:true,manager:"m1",projects:["api"]}}]);
});

it("explains how to finish a disabled rule and will not save a blank filter",async()=>{
  await openRules({},{project:"api",rule:"new"});
  await fireEvent.click(save());
  expect(screen.getByText("Choose 1–20 ticket labels.")).toBeVisible();
  expect(write).not.toHaveBeenCalled();
});

it("explains what disabling the last rule will do to active workers",async()=>{
  await openRules({ticketRules:[saved],workerCap:1,dailyRuns:4},{project:"api",rule:"r1"},
    [{...sample,state:"running",sessions:["session-1"],delivery:"merge"}]);
  await fireEvent.click(screen.getByLabelText("Enable rule"));
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("Stop automatic work?");
  expect(dialog).toHaveTextContent("Running workers continue");
  await fireEvent.click(within(dialog).getByText("Cancel"));
  expect(write).not.toHaveBeenCalled();
});
