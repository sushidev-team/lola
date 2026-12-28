import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { connection } from "@mobile/lib/connection.svelte";
import { router } from "@mobile/lib/router.svelte";
import { tiers } from "@mobile/lib/tiers.svelte";
import { work } from "$lib/work.svelte";
import { bridge } from "../wailsshim/bridge";
import Work from "./Work.svelte";

vi.mock("@mobile/native", () => ({ transport: { haptic: async () => {}, addListener: async () => ({ remove() {} }) } }));

afterEach(() => {
  cleanup();
  work.reset();
  tiers.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it("opens a linked conversation and restores Work on Back, clearing it when switching Macs", async () => {
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  const request = vi.spyOn(bridge, "request").mockResolvedValue({
    version:1,
    managers:[{ id:"manager", name:"Delivery", all:true }],
    tickets:[{ id:"LOL-7", manager:"manager", title:"New login", state:"running", sessions:["worker"] }],
  });
  tiers.set(["read"]);
  connection.phase = "ready";
  connection.daemonId = "mac-1";
  router.stack = [{name:"tab", tab:"inbox"}, {name:"work"}];
  const screen1 = render(Work);
  await screen.findByRole("heading", {name:"Delivery"});
  await fireEvent.click(screen.getByRole("button", {name:"Managers and tickets"}));
  await fireEvent.click(screen.getByRole("button", {name:/New login/}));
  await fireEvent.click(screen.getByRole("button", {name:/worker/}));
  expect(router.top).toEqual({name:"session", id:"worker", seg:"conversation"});
  screen1.unmount();
  router.back();
  render(Work);
  expect(router.top.name).toBe("work");
  await screen.findByRole("heading", {name:"New login"});
  connection.phase = "connecting";
  connection.daemonId = "mac-2";
  await waitFor(() => expect(work.loaded).toBe(false));
  expect(screen.queryByText("New login")).toBeNull();
  expect(request.mock.calls.map(call => call[1])).toEqual(["work", "work"]);
});
