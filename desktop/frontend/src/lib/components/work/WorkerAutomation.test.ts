import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { store, type ProjectInfo } from "$lib/store.svelte";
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
    {...project,name:"backend",label:"Backend",stack:"stack",repo:"shop/backend"}];
});
afterEach(()=>{
  cleanup();
  store.projects=original;
  work.reset();
  confirm.cancel();
  vi.resetAllMocks();
});

async function openAutomation(changes:object={}) {
  const manager={id:"m1",name:"Security",all:true,rev:1,routineName:"Daily checks",routine:"Watch for updates",
    reportTimes:["06:00"],dailyRuns:0,capabilities:{web:false,dependabot:false},...changes};
  const data=JSON.stringify({version:1,managers:[manager]});
  read.mockResolvedValue(data);
  write.mockResolvedValue(data);
  work.go("settings",manager.id);
  work.automation="edit";
  work.report="";
  render(WorkWorkspace);
  render(ConfirmDialog);
  return screen.findByLabelText("Follow-up tasks");
}
const save=()=>screen.getByRole("button",{name:"Save manager"});
async function check(p=preview) {
  write.mockResolvedValueOnce(JSON.stringify(p));
  await fireEvent.click(screen.getByText("Check worker"));
  await waitFor(()=>expect(screen.getByText("Check worker")).toBeEnabled());
}

it("checks a standalone project and pins the local worker before saving",async()=>{
  const results=await openAutomation();
  await fireEvent.change(results,{target:{value:"worker"}});
  expect(screen.getByLabelText("Runs per day")).toHaveValue(1);
  expect(screen.getByLabelText("Max workers")).toHaveDisplayValue("1");
  const projectField=screen.getByLabelText("Worker project");
  expect(projectField).toHaveValue("");
  expect(within(projectField).queryByText("Stack")).toBeNull();
  expect(within(projectField).getByText("Backend")).toBeInTheDocument();
  await fireEvent.change(projectField,{target:{value:"api"}});
  expect(save()).toBeDisabled();
  await check();
  expect(actions()).toEqual([{op:"previewWorker",task:{project:"api"}}]);
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  for (const copy of ["Daily checks","API server","shop/api","stable","Codex","Docker","Local changes only","without review","four tasks","Preview run"]) {
    expect(dialog).toHaveTextContent(copy);
  }
  expect(dialog).not.toHaveTextContent("verified");
  expect(dialog).not.toHaveTextContent("merge");
  expect(write).toHaveBeenCalledTimes(1);
  await fireEvent.click(within(dialog).getByText("Allow workers and save"));
  expect(actions()[1]).toMatchObject({op:"saveManager",manager:{output:"worker",dailyRuns:1,workerCap:1,destination:preview.destination}});
  expect(actions()[1].manager.destination.severity).toBeUndefined();
});

it.each(["pr","merge"])("requires access and explicit approval for %s on one verified repository",async output=>{
  const results=await openAutomation({all:false,projects:["api"],dailyRuns:3,workerCap:2});
  await fireEvent.change(results,{target:{value:output}});
  expect(screen.getByLabelText("Minimum severity")).toHaveDisplayValue("High and critical");
  expect(screen.getByLabelText("Read dependency alerts")).not.toBeChecked();
  await fireEvent.click(screen.getByText("Review access"));
  await fireEvent.click(screen.getByLabelText("Read dependency alerts"));
  await fireEvent.click(screen.getByText("Back to automation"));
  expect(screen.getByLabelText("Dependency alerts")).toBeChecked();
  expect(screen.getByLabelText("Dependency alerts")).toBeDisabled();
  await fireEvent.change(screen.getByLabelText("Minimum severity"),{target:{value:"critical"}});
  await check({...preview,repo:""});
  expect(await screen.findByRole("alert")).toHaveTextContent("GitHub repository");
  expect(save()).toBeDisabled();
  await check();
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  for (const copy of ["Daily checks","shop/api","stable","Critical only","manifests and lockfiles only","2 at a time","3 automatic runs"]) {
    expect(dialog).toHaveTextContent(copy);
  }
  expect(dialog).toHaveTextContent(output==="merge" ? "merge it after checks pass" : "You decide when to merge");
  await fireEvent.click(within(dialog).getByText("Cancel"));
  expect(actions().map(a=>a.op)).toEqual(["previewWorker","previewWorker"]);
  await fireEvent.click(save());
  await fireEvent.click(await screen.findByText(output==="merge" ? "Allow merges and save" : "Allow PRs and save"));
  expect(actions()[2]).toMatchObject({op:"saveManager",manager:{output,workerCap:2,dailyRuns:3,dependabot:true,capabilities:{dependabot:true},
    destination:{...preview.destination,severity:"critical"}}});
});

it("supports a single stack app for dependency fixes without offering it as a Linear destination",async()=>{
  const results=await openAutomation({all:false,projects:["backend"],capabilities:{dependabot:true}});
  await fireEvent.change(results,{target:{value:"merge"}});
  expect(screen.getByLabelText("Worker project")).toHaveValue("backend");
  expect(screen.getByText(/Preview run starts no worker/)).toBeVisible();
  write.mockRejectedValueOnce(new Error("Choose a standalone repository with a default branch"));
  await fireEvent.click(screen.getByText("Check worker"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Restart the updated Lola daemon");
  expect(save()).toBeDisabled();
  await fireEvent.change(results,{target:{value:"linear"}});
  const field=screen.getByLabelText("Linear destination");
  expect(field).toHaveValue("");
  expect(within(field).queryByText("Backend")).toBeNull();
  expect(screen.getByText("Check destination")).toBeDisabled();
  await fireEvent.change(results,{target:{value:"merge"}});
  const app={...preview,repo:"shop/backend",destination:{...preview.destination,repository:"backend"}};
  await check(app);
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("shop/backend");
  expect(dialog).not.toHaveTextContent("shop/api");
  await fireEvent.click(within(dialog).getByText("Allow merges and save"));
  expect(actions().at(-1)).toMatchObject({op:"saveManager",manager:{output:"merge",workerCap:1,
    destination:{...app.destination,severity:"high"}}});
});

it("invalidates a checked worker after a scope change and drops the target when returning to review",async()=>{
  const results=await openAutomation({all:false,projects:["api"]});
  await fireEvent.change(results,{target:{value:"worker"}});
  await check();
  expect(save()).toBeEnabled();
  store.projects=[{...project,defaultBranch:"main"}];
  await waitFor(()=>expect(save()).toBeDisabled());
  expect(screen.queryByText("Codex · Docker")).toBeNull();
  store.projects=[];
  expect(await screen.findByText(/Give this manager access/)).toBeVisible();
  expect(screen.getByText("Check worker")).toBeDisabled();
  await fireEvent.change(results,{target:{value:"review"}});
  await fireEvent.click(save());
  expect(await screen.findByRole("dialog")).toHaveTextContent("Needs you");
  confirm.accept();
  expect(actions()[1].manager.destination).toBeUndefined();
});

it("does not grant automatic creation from a manual run or use an unchecked saved token",async()=>{
  const results=await openAutomation({output:"worker",destination:preview.destination,dailyRuns:3,workerCap:1});
  await fireEvent.change(screen.getByLabelText("Trigger"),{target:{value:"manual"}});
  expect(screen.getByText(/Manual runs only send suggestions/)).toBeVisible();
  expect(within(results).getByText("Queue Lola workers")).toBeDisabled();
  await fireEvent.change(screen.getByLabelText("Trigger"),{target:{value:"daily"}});
  write.mockResolvedValueOnce(JSON.stringify({...preview,destination:{...preview.destination,token:"changed"}}));
  await fireEvent.click(save());
  expect(await screen.findByRole("alert")).toHaveTextContent("Worker settings changed");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(save()).toBeDisabled();
  expect(actions().map(a=>a.op)).toEqual(["previewWorker"]);
});

it("keeps local work and automatic merges tied to their own named projects in a shared review",async()=>{
  const second={...project,name:"docs",label:"Documentation",sandboxed:false,repo:"",defaultBranch:"main",agent:"claude"};
  const local={destination:{...preview.destination,repository:"docs",agent:"claude",branch:"main",token:"local"},repo:"",sandboxed:false};
  store.projects=[project,second];
  await openAutomation({
    dailyRuns:3,workerCap:1,capabilities:{dependabot:true},output:"worker",destination:local.destination,
    automations:[{name:"Fix alerts",trigger:"daily",at:"08:00",prompt:"Fix dependencies",dependabot:true,
      output:"merge",destination:{...preview.destination,severity:"moderate"}}],
  });
  write.mockResolvedValueOnce(JSON.stringify(local)).mockResolvedValueOnce(JSON.stringify(preview));
  await fireEvent.click(save());
  const dialog=await screen.findByRole("dialog");
  const [first,secondRun]=within(dialog).getAllByRole("listitem");
  expect(first).toHaveTextContent("Daily checks");
  expect(first).toHaveTextContent("Documentation · Claude · Host");
  expect(first).toHaveTextContent("Local changes only");
  expect(first).not.toHaveTextContent("merge");
  expect(secondRun).toHaveTextContent("Fix alerts");
  expect(secondRun).toHaveTextContent("shop/api · stable");
  expect(secondRun).toHaveTextContent("Moderate and above");
  expect(secondRun).toHaveTextContent("merge it after checks pass");
  expect(actions().map(a=>a.task.project)).toEqual(["docs","api"]);
  await fireEvent.click(within(dialog).getByText("Allow merges and save"));
  expect(actions()[2].manager).toMatchObject({output:"worker",destination:local.destination,automations:[
    {output:"merge",destination:{...preview.destination,severity:"moderate"}},
  ]});
});
