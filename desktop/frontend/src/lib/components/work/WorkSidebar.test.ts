import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";
import { tick } from "svelte";
import { prefersReducedMotion } from "svelte/motion";
import { parseWork, work } from "$lib/work.svelte";
import WorkSidebar from "./WorkSidebar.svelte";

const security = {id:"security", name:"Security", all:true, rev:1};
const row = (name:RegExp) => screen.getByRole("button",{name});
const pose = (button:HTMLElement) => button.querySelector("[data-pose]")?.getAttribute("data-pose");

function load(manager:object, extra:object = {}) {
  work.data = parseWork(JSON.stringify({version:1, managers:[manager], ...extra}));
}

beforeEach(() => {
  vi.useFakeTimers({toFake:["setTimeout","clearTimeout","Date"]});
  load(security);
  work.go("chat",security.id);
});
afterEach(() => {
  cleanup();
  work.reset();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

it("previews the busy manager’s work on the whole row and restores its latest real state", async() => {
  load({...security,busy:true});
  render(WorkSidebar);
  const manager = row(/Security/);
  expect(manager).toHaveAttribute("aria-pressed","true");
  expect(pose(manager)).toBe("thinking");
  await fireEvent.pointerEnter(manager);
  await vi.advanceTimersByTimeAsync(200);
  expect(pose(manager)).toBe("working");
  expect(manager.querySelector(".animate-loading-ring")).toBeTruthy();
  await fireEvent.pointerLeave(manager);
  expect(pose(manager)).toBe("thinking");

  await fireEvent.pointerEnter(manager);
  await vi.advanceTimersByTimeAsync(200);
  load(security);
  await tick();
  expect(pose(manager)).toBe("working");
  await fireEvent.pointerLeave(manager);
  expect(pose(manager)).toBe("idle");
});

it("keeps the setup preview working during keyboard focus without simulating a completion", async() => {
  work.go("settings","lola");
  render(WorkSidebar);
  const setup = row(/Set up workspace manager/);
  expect(setup).toHaveAttribute("aria-pressed","true");
  expect(row(/Security/)).not.toHaveAttribute("aria-pressed");
  setup.focus();
  await vi.advanceTimersByTimeAsync(3000);
  expect(pose(setup)).toBe("working");
  setup.blur();
  await tick();
  expect(pose(setup)).toBe("idle");
  await fireEvent.pointerEnter(setup);
  await fireEvent.pointerLeave(setup);
  await vi.advanceTimersByTimeAsync(200);
  expect(pose(setup)).toBe("idle");
});

it("keeps a real worker active on blur and stops immediately if paused during a preview", async() => {
  load(security,{tickets:[{id:"T1",manager:security.id,title:"Check update",state:"running"}]});
  render(WorkSidebar);
  const manager = row(/Security/);
  expect(pose(manager)).toBe("working");
  manager.focus();
  await vi.advanceTimersByTimeAsync(200);
  manager.blur();
  await tick();
  expect(pose(manager)).toBe("working");
  await fireEvent.pointerEnter(manager);
  await vi.advanceTimersByTimeAsync(200);
  load({...security,paused:true});
  await tick();
  expect(pose(manager)).toBe("idle");
  load(security);
  await tick();
  expect(pose(manager)).toBe("idle");
});

it("animates the saved custom scene and gives a real completion priority", async() => {
  const manager = {...security, avatarVariant:"custom", scene:{
    layers:[{part:"hat",fill:"#aabbcc",points:[-30,30,0,-30,30,30]}],
    frames:[[60,-25,0,0,0,0],[65,-30,10,5,2,4],[70,-32,0,0,0,0]],
  }};
  render(WorkSidebar);
  load(manager);
  await tick();
  const button = row(/Security/);
  await fireEvent.pointerEnter(button);
  await vi.advanceTimersByTimeAsync(200);
  expect(button.querySelector('[data-outfit="Custom"][data-pose="working"] [data-costume="hat"]')).toBeTruthy();
  load(manager,{events:[{id:1,manager:security.id,kind:"reply",text:"Ready",at:new Date().toISOString()}]});
  await tick();
  expect(pose(button)).toBe("done");
  await vi.advanceTimersByTimeAsync(2500);
  expect(pose(button)).toBe("working");
  await fireEvent.pointerCancel(button);
  expect(pose(button)).toBe("idle");
});

it.each(["paused","phone","reduced motion"])("skips the preview for %s", async(mode) => {
  if (mode === "reduced motion") vi.spyOn(prefersReducedMotion,"current","get").mockReturnValue(true);
  load({...security,paused:mode==="paused"});
  render(WorkSidebar,{phone:mode==="phone"});
  const manager = row(/Security/);
  await fireEvent.pointerEnter(manager);
  await vi.advanceTimersByTimeAsync(200);
  expect(pose(manager)).toBe("idle");
});
