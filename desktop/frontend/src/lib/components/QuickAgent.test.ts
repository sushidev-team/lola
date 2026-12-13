import { beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { nav } from "$lib/nav.svelte";
import { store } from "$lib/store.svelte";
import QuickAgent from "./QuickAgent.svelte";

beforeEach(() => {
  cleanup();
  vi.restoreAllMocks();
  store.sessions = [
    { id: "parent", project: "web", status: "shell", canOpenAgentTab: true },
    { id: "child", project: "web", agentTabParent: "parent", agent: "claude" },
  ] as never;
  store.projects = [{ name: "web", label: "Website", agent: "codex" }] as never;
  nav.openSession("child");
  nav.openOverlay("quick-agent", "web", "child");
});

it("starts a sibling from another tab using the shell project's default", async () => {
  const open = vi.spyOn(store, "openManual").mockResolvedValue({ sessionId: "created" } as never);
  render(QuickAgent);
  const start = screen.getByRole("button", { name: "Start agent" });
  await waitFor(() => expect(start).toHaveFocus());
  expect(screen.getAllByRole("combobox")).toHaveLength(1);
  expect(screen.getByLabelText("Coding agent")).toHaveDisplayValue("Codex");
  expect(screen.queryByRole("option", { name: "OpenCode" })).toBeNull();
  expect(screen.queryByRole("textbox")).toBeNull();
  await fireEvent.click(start);
  await waitFor(() => expect(nav.focusedTerm).toBe("created"));
  expect(nav.overlay).toBeNull();
  expect(open).toHaveBeenCalledWith({
    project: "web", agent: true, agentKind: "codex", location: "agent-tab", parentSession: "parent", branch: "",
  });
});

it("retains the selection on refresh and failure without creating a separate session", async () => {
  const open = vi.spyOn(store, "openManual").mockResolvedValue(undefined);
  render(QuickAgent);
  const agent = screen.getByLabelText("Coding agent");
  await fireEvent.change(agent, { target: { value: "claude" } });
  store.sessions = store.sessions.map(s => ({ ...s }));
  await fireEvent.click(screen.getByRole("button", { name: "Start agent" }));
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(open).toHaveBeenCalledTimes(1);
  expect(open).toHaveBeenCalledWith(expect.objectContaining({ location: "agent-tab", agentKind: "claude" }));
  expect(agent).toHaveValue("claude");
  expect(nav.overlay).toBe("quick-agent");
  await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(nav.overlay).toBeNull();
  expect(nav.focusedTerm).toBe("child");
});
