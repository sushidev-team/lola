import { beforeEach, it, expect } from "vitest";
import { render, cleanup } from "@testing-library/svelte";
import { tick } from "svelte";
import AutoSelect from "./AutoSelect.svelte";
import { openSession } from "$lib/projectActions";
import { nav } from "$lib/nav.svelte";
import { store, type SessionInfo } from "$lib/store.svelte";

beforeEach(() => {
  cleanup(); nav.goCockpit(); nav.setTriage(""); nav.select("old");
  store.sessions = [{id:"old",project:"acme",status:"shell"} as SessionInfo];
});

it("keeps the newly opened session selected while snapshots are still stale", async () => {
  render(AutoSelect);
  openSession("new");
  await tick();
  expect(nav.selectedId).toBe("new");
  expect(nav.focusedTerm).toBe("new");
  store.sessions = [...store.sessions];
  await tick();
  expect(nav.selectedId).toBe("new");
  store.sessions = [...store.sessions, {id:"new",project:"",status:"shell"} as SessionInfo];
  await tick();
  expect(nav.selectedId).toBe("new");
});

it("still selects a visible row when no terminal is focused", async () => {
  nav.select("missing");
  render(AutoSelect); await tick();
  expect(nav.selectedId).toBe("old");
});

const at = (minute: number) => new Date(Date.UTC(2026, 0, 1, 12, minute)).toISOString();
async function picked(sessions: Record<string, unknown>[]) {
  nav.select("");
  store.sessions = sessions.map(s => ({ project: "acme", firstSeen: at(0), ...s })) as never;
  render(AutoSelect); await tick();
  return nav.selectedId;
}

it("opens a session waiting on the person before anything else", async () => {
  expect(await picked([
    { id: "merged", agentState: "exited", delivery: "merged" },
    { id: "busy", agentState: "working" },
    { id: "asks", agentState: "waiting_input", firstSeen: at(5) },
  ])).toBe("asks");
});

it("then a working session, then the most recent live one", async () => {
  expect(await picked([
    { id: "merged", agentState: "exited", delivery: "merged" },
    { id: "resting", agentState: "idle", agentStateSince: at(9) },
    { id: "busy", agentState: "working", agentStateSince: at(1) },
  ])).toBe("busy");
  cleanup(); nav.goCockpit(); nav.focusedTerm = "";
  expect(await picked([
    { id: "merged", agentState: "idle", delivery: "merged", agentStateSince: at(30) },
    { id: "older", agentState: "idle", agentStateSince: at(2) },
    { id: "newer", agentState: "idle", agentStateSince: at(8) },
  ])).toBe("newer");
});

it("keeps a chosen session that a filter hides", async () => {
  nav.select("old");
  store.sessions = [{ id: "old", project: "acme", agentState: "idle" }, { id: "asks", project: "acme", agentState: "waiting_input" }] as never;
  nav.setTriage("Needs You");
  render(AutoSelect); await tick();
  expect(nav.selectedId).toBe("old");
});
