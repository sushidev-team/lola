import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { createRawSnippet } from "svelte";
import { parseWork, work } from "$lib/work.svelte";
import Automations from "./Automations.svelte";
import ProposalReview from "./ProposalReview.svelte";
import Proposals from "./Proposals.svelte";
import WorkList from "./WorkList.svelte";

const managers = Array.from({length:6}, (_, i) => ({
  id: "m"+i, name: "Team "+i, avatar:i+1, busy:i===0, rev:1, all:true,
}));
const at="2026-01-03T08:00:00Z";
const proposal = {id:1, manager:"m0", title:"Verify update", project:"web", brief:"Check the upgrade", criteria:"Tests pass", source:"Morning", evidence:"Advisory", at};

function load(data:object) {
  work.data = parseWork(JSON.stringify({version:1, managers, ...data}));
}
function portraitArt(portrait:Element) {
  const href=portrait.querySelector("use")?.getAttribute("href");
  return href ? document.getElementById(href.slice(1)) : portrait.querySelector("svg");
}
afterEach(()=>{
  cleanup();
  work.reset();
});

it("shows a live manager once across the inbox and preserves the proposal author on review", async()=>{
  work.go("inbox");
  load({proposals:[proposal], events:[
    {id:2, manager:"m0", kind:"question", text:"Which version?", at},
    {id:3, manager:"m1", kind:"error", text:"Missing access", at},
  ]});
  const list = render(WorkList, { phone:false, openSession:vi.fn() });
  expect(list.container.querySelectorAll("[data-portrait]")).toHaveLength(3);
  expect(list.container.querySelectorAll('[data-pose="thinking"]')).toHaveLength(1);
  expect(screen.getByRole("button",{name:/Team 0.*Which version/}).querySelector('[data-portrait="m0"] svg')).toBeTruthy();
  const group = screen.getByRole("region",{name:"Suggestions from Team 0"});
  const review = within(group).getByRole("button",{name:"Review task · Verify update"});
  expect(group.querySelector('[data-pose="thinking"]')).toBeTruthy();
  expect(screen.getByRole("button",{name:/Team 1.*Missing access/}).querySelector('[data-outfit="Triage"]')).toBeTruthy();
  await fireEvent.click(review);
  expect(work.page).toBe("proposal");
  list.unmount();
  const view=render(ProposalReview, {proposal:work.proposal!, manager:work.manager!});
  expect(view.container.querySelector('[data-pose="thinking"]')).toBeTruthy();
  expect(screen.getByText("Team 0")).toBeTruthy();
});

it("keeps the manager overview and phone lists free of extra sprites",()=>{
  load({proposals:[proposal], events:[{id:2,manager:"m0",kind:"question",text:"Which version?",at}]});
  const overview=render(Proposals,{manager:"m0"});
  expect(overview.container.querySelector("[data-pose]")).toBeNull();
  overview.unmount();
  work.go("inbox");
  const {container}=render(WorkList,{phone:true,openSession:vi.fn()});
  expect(screen.getByRole("button",{name:/Team 0.*Which version/})).toBeInTheDocument();
  expect(container.querySelector("[data-pose]")).toBeNull();
});

it("shows all six owners on every row, sharing one still per owner and limiting live rigs",async()=>{
  work.go("tickets");
  load({tickets:Array.from({length:30},(_,i)=>({id:"T"+i,title:"Ticket "+i,manager:"m"+i%6,state:"draft",priority:0,updated:at}))});
  const {container}=render(WorkList,{phone:false,openSession:vi.fn()});
  const portraits=container.querySelectorAll("[data-portrait]");
  expect(portraits).toHaveLength(30);
  expect(container.querySelectorAll("[data-portrait] [data-pose] svg:not([id])")).toHaveLength(4);
  expect(container.querySelectorAll("[data-portrait] [data-pose] svg[id]")).toHaveLength(6);
  expect(container.querySelectorAll("[data-portrait] use")).toHaveLength(20);
  for (const portrait of portraits) {
    const art = portraitArt(portrait);
    expect(portrait.closest("[title]")).toBeNull();
    expect(portrait.parentElement?.querySelector("[title], title")).toBeNull();
    expect(art?.querySelector('[data-joint="pelvis"]')).toBeTruthy();
    expect(art?.closest("[data-portrait]")?.getAttribute("data-portrait")).toBe(portrait.getAttribute("data-portrait"));
  }
  await fireEvent.change(screen.getByLabelText("Filter by assignee"),{target:{value:"m5"}});
  expect(container.querySelectorAll('[data-portrait="m5"]')).toHaveLength(5);
  expect(container.querySelectorAll("[data-portrait] [data-pose] svg:not([id])")).toHaveLength(1);
  expect(container.querySelectorAll("[data-portrait] [data-pose] svg[id]")).toHaveLength(1);
  expect(container.querySelectorAll("[data-portrait] use")).toHaveLength(3);
  expect(container.querySelector('[data-outfit="Architecture"]')).toBeTruthy();
  expect(screen.getByText("Ticket 5")).toBeVisible();
  expect(screen.queryByText("Ticket 0")).toBeNull();
});

it("reassigns the shared SVG when searching, including child tickets and missing owners",async()=>{
  work.go("tickets");
  const tickets=Array.from({length:12},(_,i)=>({id:"T"+i,title:(i<6?"Earlier ":"Later ")+i,manager:"m0",state:"draft",priority:0,updated:at}));
  load({tickets:[...tickets,{...tickets[6],id:"Child",parent:"T6",title:"Nested ticket"},{...tickets[0],id:"Gone",manager:"removed"}]});
  const {container}=render(WorkList,{phone:false,openSession:vi.fn()});
  expect(screen.getByText("Former assignee")).toBeVisible();
  expect(container.querySelectorAll("[data-portrait]")).toHaveLength(13);
  const source=container.querySelector("[data-portrait] svg[id]")!;
  await fireEvent.input(screen.getByLabelText("Search tickets"),{target:{value:"Later"}});
  expect(source).not.toBeInTheDocument();
  expect(container.querySelectorAll("[data-portrait]")).toHaveLength(7);
  expect(container.querySelectorAll("[data-portrait] [data-pose]")).toHaveLength(2);
  for(const portrait of container.querySelectorAll("[data-portrait]")) {
    expect(portraitArt(portrait)?.querySelector('[data-joint="pelvis"]')).toBeTruthy();
  }
});

it("uses the custom scene on reports, including when a former manager is in the history", async()=>{
  const custom={...managers[0],name:"Archivist",avatar:0,avatarVariant:"a",
    scene:{layers:[{part:"hat",fill:"#aabbcc",points:[-30,30,0,-30,30,30]}],
      frames:[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]]}};
  load({managers:[custom],events:[
    {id:1,manager:"m0",kind:"routine",run:"Daily",at,text:"Check"},
    {id:2,manager:"m0",kind:"reply",reportId:1,at,text:"Done"},
    {id:3,manager:"gone",kind:"routine",run:"Weekly",at,text:"Old report"},
    {id:4,manager:"m0",kind:"routine",run:"Daily",at,text:"Check"},
    {id:5,manager:"m0",kind:"routine",run:"Daily",at,text:"Check"},
  ]});
  const menuButton=createRawSnippet(()=>({render:()=>"<span></span>"}));
  const {container}=render(Automations,{menuButton});
  await fireEvent.click(screen.getByRole("button",{name:"Results"}));
  await waitFor(()=>expect(container.querySelector('[data-outfit="Custom"]')).toBeTruthy());
  await fireEvent.click(screen.getByRole("button",{name:"History"}));
  expect(screen.getByRole("button",{name:/Former manager.*Weekly/})).toBeDisabled();
  expect(container.querySelectorAll('[data-portrait="m0"]')).toHaveLength(3);
  expect(container.querySelectorAll('[data-outfit="Custom"]')).toHaveLength(2);
  expect(portraitArt(container.querySelector("use")!.closest("[data-portrait]")!)?.querySelector('[data-costume="hat"]')).toBeTruthy();
});
