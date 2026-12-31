import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/svelte";
import { store, type ProjectInfo } from "$lib/store.svelte";
import { parseWork, work } from "$lib/work.svelte";
import WorkList from "./WorkList.svelte";

const managers = [{id:"m1",name:"Delivery",avatar:1},{id:"m2",name:"Security",avatar:2}];
const date = (n:number) => "2026-03-0"+n+"T10:00:00Z";
const tickets = [
  {id:"LOL-1",title:"Audit sign-in",manager:"m1",projects:["web"],priority:2,state:"draft",created:date(3),updated:date(4),labels:["Launch","QA"]},
  {id:"LOL-2",title:"Test cookies",manager:"m1",projects:["api"],priority:0,state:"running",parent:"LOL-1",created:date(4),updated:date(4)},
  {id:"LOL-3",title:"Watch releases",manager:"m2",projects:["api"],priority:1,state:"blocked",created:date(1),updated:date(3)},
  {id:"LOL-4",title:"Review sign-in",manager:"m1",projects:["web"],priority:0,state:"review",created:date(2),updated:date(6)},
  {id:"LOL-5",title:"Close release",manager:"m2",projects:["web"],priority:0,state:"done",created:date(5),updated:date(5)},
];
const initialProjects = store.projects;
const show = (phone=false) => render(WorkList,{phone,openSession:vi.fn()});
const rows = () => [...document.querySelectorAll<HTMLElement>("[data-ticket-id]")];
const ids = () => rows().map(b=>b.dataset.ticketId);
const change = (name:string,value:string) => fireEvent.change(screen.getByLabelText(name),{target:{value}});

describe("Desktop ticket list",()=>{
  beforeEach(()=>{
    work.reset();
    work.data=parseWork(JSON.stringify({version:1,managers,tickets}));
    store.projects=[{name:"web",label:"Storefront"},{name:"api",label:"Backend"}] as ProjectInfo[];
    work.go("tickets");
  });
  afterEach(()=>{
    cleanup();
    work.reset();
    store.projects=initialProjects;
  });

  it("groups plans by status and collapses the same groups for previous/next navigation",async()=>{
    show();
    expect(screen.getByRole("button",{name:"Active 3"})).toHaveAttribute("aria-pressed","true");
    expect(screen.getByLabelText("Sort tickets")).toHaveValue("status");
    expect(ids()).toEqual(["LOL-3","LOL-4","LOL-1","LOL-2"]);
    const heading=screen.getByRole("button",{name:"In review 1"});
    await fireEvent.click(heading);
    expect(heading).toHaveAttribute("aria-expanded","false");
    expect(ids()).toEqual(["LOL-3","LOL-1","LOL-2"]);
    expect(work.listing.sequence.map(t=>t.id)).toEqual(["LOL-3","LOL-1"]);
    await fireEvent.click(screen.getByRole("button",{name:"All 4"}));
    expect(ids()).toEqual(["LOL-3","LOL-1","LOL-2","LOL-5"]);
    await fireEvent.click(screen.getByRole("button",{name:"Closed 1"}));
    expect(ids()).toEqual(["LOL-5"]);
  });

  it("keeps the property controls separate from the open-ticket action",()=>{
    show();
    const open=screen.getByText("Audit sign-in").closest("button")!;
    expect(open).toHaveTextContent("LOL-1");
    expect(open.querySelector("[data-property], button")).toBeNull();
    const row=within(open.closest<HTMLElement>("[data-ticket-id]")!);
    for (const field of ["priority","status","labels","project","agent","assignee"]) {
      const control=row.getByRole("button",{name:"Change "+field+" for LOL-1"});
      expect(control).toHaveAttribute("aria-haspopup",field==="labels" ? "dialog" : "menu");
    }
    expect(row.getByRole("button",{name:"Change labels for LOL-1"})).toHaveTextContent("Launch");
    expect(row.getByRole("button",{name:"Change assignee for LOL-1"})).toHaveTextContent("Delivery");
    expect(screen.getByRole("button",{name:"Change labels for LOL-4"})).toHaveTextContent("Add labels");
  });

  it("finds the parent of a matching child, using project labels, IDs and displayed status",async()=>{
    show();
    await change("Filter by project","api");
    await change("Filter by assignee","m1");
    expect(ids()).toEqual(["LOL-1","LOL-2"]);
    for (const q of ["cookies","Backend","api","In progress"]) {
      await fireEvent.input(screen.getByLabelText("Search tickets"),{target:{value:q}});
      expect(ids()).toEqual(["LOL-1","LOL-2"]);
    }
    expect(rows().every(b=>b.querySelector('[data-portrait="m1"]'))).toBe(true);
    await fireEvent.input(screen.getByLabelText("Search tickets"),{target:{value:"nothing"}});
    expect(screen.getByText("No matching tickets.")).toBeVisible();
    await fireEvent.click(screen.getByRole("button",{name:"Clear filters"}));
    expect(screen.getByLabelText("Search tickets")).toHaveValue("");
    expect(screen.getByLabelText("Filter by project")).toHaveValue("");
    expect(screen.getByLabelText("Filter by assignee")).toHaveValue("");
    await fireEvent.input(screen.getByLabelText("Search tickets"),{target:{value:"To do"}});
    expect(ids()).toEqual(["LOL-1","LOL-2"]);
  });

  it("sorts globally and restores the filtered place after stepping to a different ticket", async()=>{
    const list=show();
    await change("Sort tickets","recent");
    expect(ids()).toEqual(["LOL-4","LOL-1","LOL-2","LOL-3"]);
    await change("Sort tickets","created");
    expect(ids()).toEqual(["LOL-1","LOL-2","LOL-4","LOL-3"]);
    await change("Sort tickets","priority");
    expect(ids()).toEqual(["LOL-1","LOL-2","LOL-3","LOL-4"]);
    await change("Filter by assignee","m1");
    await fireEvent.input(screen.getByLabelText("Search tickets"),{target:{value:"sign-in"}});
    list.container.querySelector<HTMLElement>("[data-ticket-list]")!.scrollTop=72;
    await fireEvent.click(screen.getByText("Audit sign-in"));
    expect(work.ticketID).toBe("LOL-1");
    list.unmount();
    work.stepTicket(1);
    expect(work.ticketID).toBe("LOL-4");
    work.back();
    const restored=show();
    await waitFor(()=>expect(screen.getByText("Review sign-in").closest("button")).toHaveFocus());
    expect(restored.container.querySelector("[data-ticket-list]")?.scrollTop).toBe(72);
    expect(screen.getByLabelText("Search tickets")).toHaveValue("sign-in");
    expect(screen.getByLabelText("Filter by assignee")).toHaveValue("m1");
    expect(screen.getByLabelText("Sort tickets")).toHaveValue("priority");
  });

  it("shows filtered-out review tickets in the inbox and leaves the phone list read-only",async()=>{
    work.query="unrelated";
    work.filters.tab="Closed";
    work.go("inbox");
    const list=show();
    expect(ids()).toEqual(["LOL-3","LOL-4"]);
    expect(screen.queryByLabelText("Search tickets")).toBeNull();
    expect(rows().every(row=>row.querySelector("[data-portrait]"))).toBe(true);
    list.unmount();
    work.go("tickets");
    work.query="";
    const phone=show(true);
    expect(phone.container.querySelector("[data-portrait]")).toBeNull();
    expect(phone.container.querySelector("[data-property]")).toBeNull();
    expect(screen.getByText("Review sign-in")).toBeVisible();
    expect(screen.queryByLabelText("Filter by project")).toBeNull();
  });
});
