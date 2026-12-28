import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { DaemonService } from "@bindings/desktop";
import { nav } from "$lib/nav.svelte";
import { confirm } from "$lib/confirm.svelte";
import { parseWork, work } from "$lib/work.svelte";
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
