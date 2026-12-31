import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { tick } from "svelte";
import { DaemonService } from "@bindings/desktop";
import { store } from "$lib/store.svelte";
import { nav } from "$lib/nav.svelte";
import { work, parseWork } from "$lib/work.svelte";
import ManagerUpdates from "./ManagerUpdates.svelte";
import ManagerNotificationSettings from "./ManagerNotificationSettings.svelte";
import WorkModeIcon from "./WorkModeIcon.svelte";
import WorkThread from "./WorkThread.svelte";
import Toast from "../Toast.svelte";
import { managerNotices } from "./noticeSettings.svelte";

vi.mock("@bindings/desktop", async importOriginal => ({
  ...await importOriginal<typeof import("@bindings/desktop")>(),
  DaemonService: { Work: vi.fn(), WorkChange: vi.fn() },
}));

const read = vi.mocked(DaemonService.Work);
const managers = [{ id:"m", name:"Scout", avatar:3, rev:1 }, { id:"m2", name:"Shore", avatar:6, rev:1 }];
const raw = (version: number, extra: object = {}) => JSON.stringify({ version, managers, ...extra });
const event = (id: number, kind: string, extra: object = {}) =>
  ({ id, kind, manager:"m", text:"Private conversation text", at:"2026-01-03T08:00:00Z", ...extra });
const proposal = { id:3, manager:"m", title:"Private task title", replyId:2 };
const report = [event(1,"routine",{run:"Morning"}), event(2,"reply",{reportId:1})];
function hint(version?: number) {
  store.status = { workVersion:version } as NonNullable<typeof store.status>;
}
async function load(version: number, extra: object = {}) {
  work.data = parseWork(raw(version,extra));
  work.loaded = true;
  await tick();
}
async function start(extra: object = {}) {
  await load(1,extra);
  render(ManagerUpdates);
  render(Toast);
  await tick();
}

beforeEach(() => {
  nav.view = "cockpit";
  nav.overlay = null;
  managerNotices.set("all");
  store.alive = true;
  store.status = null;
  work.reset();
});
afterEach(() => {
  cleanup();
  store.dismissFlash();
  work.reset();
  nav.view = "cockpit";
  nav.overlay = null;
  store.alive = false;
  store.status = null;
  managerNotices.set("all");
  vi.resetAllMocks();
});

it("loads one baseline and only refetches on a changed local daemon revision outside Work", async () => {
  read.mockResolvedValueOnce(raw(4,{ events:report })).mockResolvedValueOnce(raw(5,{ events:[...report,event(3,"reply")] }));
  render(ManagerUpdates);
  hint();
  await tick();
  expect(read).not.toHaveBeenCalled();
  hint(4);
  await waitFor(() => expect(work.data.version).toBe(4));
  hint(4);
  await tick();
  expect(read).toHaveBeenCalledTimes(1);
  expect(store.flash).toBeNull();
  hint(5);
  await waitFor(() => expect(store.flash?.text).toBe("New reply"));
  nav.goWork();
  hint(6);
  await tick();
  expect(read).toHaveBeenCalledTimes(2);
  expect(DaemonService.WorkChange).not.toHaveBeenCalled();
});

it("groups the report with a single task, shows only the manager identity and opens the review", async () => {
  await start();
  const mode = render(WorkModeIcon);
  await load(2,{events:[...report,event(3,"proposal")],proposals:[proposal]});
  expect(screen.getByText("New task to review")).toBeVisible();
  expect(screen.getByText("Scout")).toBeVisible();
  expect(screen.getByText(/Morning/)).toBeVisible();
  expect(screen.queryByText(/Private/)).toBeNull();
  expect(document.querySelector('[role=status] [data-outfit="Release watch"][data-pose=thinking]')).toBeTruthy();
  expect(mode.container.querySelector("[data-work-attention]")).toBeTruthy();
  await fireEvent.click(screen.getByRole("button",{name:"Review"}));
  expect(nav.view).toBe("work");
  expect(work.page).toBe("proposal");
  expect(work.proposal?.id).toBe(3);
  expect(work.backName).toBe("Needs you");
  expect(store.flash).toBeNull();
  expect(DaemonService.WorkChange).not.toHaveBeenCalled();
  await load(3,{ events:report });
  expect(mode.container.querySelector("[data-work-attention]")).toBeNull();
});

it("keeps automatic Linear creation out of review and offers one review if it later failed", async () => {
  managerNotices.set("attention");
  await start();
  const events = [...report,event(3,"proposal")];
  await load(2,{events,proposals:[{...proposal,publishing:true}]});
  expect(work.count).toBe(0);
  expect(store.flash).toBeNull();
  await load(3,{events:[...events,event(4,"error",{proposalId:3})],proposals:[proposal]});
  expect(work.count).toBe(1);
  expect(store.flash?.text).toBe("New task to review");
  await load(4,{events:[...events,event(4,"error",{proposalId:3}),event(5,"decision",{proposalId:3})]});
  expect(store.flash).toBeNull();
});

it("takes batches to Needs you and ignores new requests already on screen", async () => {
  await start();
  const proposals = [proposal,{...proposal,id:4}];
  await load(2,{ events:[...report,event(3,"proposal"),event(4,"proposal")], proposals });
  expect(store.flash?.text).toBe("2 tasks to review");
  await fireEvent.click(screen.getByRole("button",{name:"Review"}));
  expect(work.page).toBe("inbox");
  await load(3,{ events:[...report,event(5,"question")], proposals });
  expect(store.flash).toBeNull();
});

it("jumps to the report even when newer activity and an old scroll position exist", async () => {
  await start();
  const events = [...report,...Array.from({length:121},(_,i) => event(i+3,"status"))];
  await load(2,{events});
  expect(document.querySelector('[role=status] [data-pose="done"]')).toBeTruthy();
  await fireEvent.click(screen.getByRole("button",{name:"Read report"}));
  expect(work.page).toBe("chat");
  expect(work.managerID).toBe("m");
  expect(work.focusEvent).toBe(2);
  work.scroll.set(work.key, 380);
  render(WorkThread,{ phone:false, openSession:vi.fn() });
  await waitFor(() => expect(document.activeElement?.getAttribute("data-event")).toBe("2"));
  expect(work.focusEvent).toBe(0);
  expect(screen.getByText("Scout · Morning")).toBeVisible();
});

it("prioritizes decisions, waits for existing action messages and never takes over a form", async () => {
  await start();
  store.setFlash("Save failed","bad");
  await load(2,{ events:[event(1,"question"),event(2,"reply",{manager:"m2"})] });
  expect(store.flash?.text).toBe("Save failed");
  nav.overlay = "settings";
  store.dismissFlash();
  await tick();
  expect(store.flash).toBeNull();
  nav.overlay = null;
  await tick();
  expect(store.flash?.text).toBe("Needs your input");
  await fireEvent.click(screen.getByRole("button",{name:"Dismiss"}));
  expect(store.flash?.manager?.id).toBe("m2");
  expect(store.flash?.text).toBe("New reply");
  work.go("settings","m");
  nav.goWork();
  await tick();
  expect(store.flash).toBeNull();
  await load(3,{events:[event(3,"reply")]});
  expect(store.flash).toBeNull();
  work.go("chat","m");
  await tick();
  expect(store.flash).toBeNull();
});

it("keeps a ticket question and ticket state change to a single prompt, then opens the ticket", async () => {
  await start();
  const ticket = {id:"LOL-2",manager:"m",state:"blocked"};
  await load(2,{ tickets:[ticket], events:[event(1,"question",{ticket:ticket.id})] });
  expect(work.count).toBe(1);
  await fireEvent.click(screen.getByRole("button",{name:"Respond"}));
  expect(work.page).toBe("ticket");
  expect(work.ticketID).toBe("LOL-2");
  expect(work.focusEvent).toBe(1);
});

it("offers human PR review once while the worker is still running", async () => {
  const running = {id:"LOL-42",manager:"m",state:"running",delivery:"pr",reason:"Waiting for a pull request."};
  await start({tickets:[running]});
  expect(work.count).toBe(0);
  const review = {...running,reason:"Ready for human review."};
  await load(2,{tickets:[review]});
  expect(work.count).toBe(1);
  expect(screen.getByText("LOL-42 has a pull request to review")).toBeVisible();
  store.flash=null;
  await load(3,{tickets:[review]});
  expect(store.flash).toBeNull();
  await load(4,{tickets:[{...review,state:"done"}]});
  expect(work.count).toBe(0);
});

it("silences muted, passive, replayed and already visible activity", async () => {
  managerNotices.set("attention");
  await start({ events:report });
  const events = [...report,event(3,"status"),event(4,"brain"),event(5,"reply")];
  await load(2,{ events });
  expect(store.flash).toBeNull();
  await load(3,{ events:[...events,event(6,"question"),event(7,"user")] });
  expect(store.flash).toBeNull();
  managerNotices.set("off");
  await load(4,{ events:[...events,event(8,"error")] });
  expect(store.flash).toBeNull();
  hint(5);
  await tick();
  expect(read).not.toHaveBeenCalled();
  read.mockResolvedValueOnce(raw(5,{events:[...events,event(9,"error")]}));
  managerNotices.set("all");
  await waitFor(() => expect(work.data.version).toBe(5));
  expect(store.flash).toBeNull();
  nav.goWork();
  work.go("chat","m");
  await load(6,{events:[...events,event(10,"reply")]});
  expect(store.flash).toBeNull();
  nav.returnToCode();
  await load(4,{events:[event(11,"question")]});
  expect(store.flash).toBeNull();
});

it("saves the chosen level locally and previews a manager animation without requesting any work", async () => {
  const setItem = vi.spyOn(Storage.prototype, "setItem");
  try {
    await start();
    render(ManagerNotificationSettings);
    await fireEvent.change(screen.getByLabelText("In-app notifications"),{target:{value:"off"}});
    expect(setItem).toHaveBeenCalledWith("lola.managerUpdates","off");
    expect(managerNotices.level).toBe("off");
    await fireEvent.click(screen.getByRole("button",{name:"Preview notification"}));
    expect(screen.getByText("Preview · New report ready")).toBeVisible();
    expect(store.flash?.manager?.id).toBe("m");
    expect(document.querySelector('[role=status] [data-outfit="Release watch"][data-pose="done"]')).toBeTruthy();
    expect(read).not.toHaveBeenCalled();
    expect(DaemonService.WorkChange).not.toHaveBeenCalled();
  } finally { setItem.mockRestore(); }
});
