import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/svelte";

const h = vi.hoisted(() => ({
  open: vi.fn(),
  start: vi.fn(),
  store: { connected: true, alive: true, hasCurrentSessionList: true, projects: [] as unknown[], startDaemon: () => h.start() },
  nav: { overlay: "", goCockpit: vi.fn(), openOverlay: vi.fn() },
}));
vi.mock("$lib/store.svelte", () => ({ store: h.store }));
vi.mock("$lib/nav.svelte", () => ({ nav: h.nav }));
vi.mock("$lib/workspacenav", () => ({ openProject: h.open }));

import Home from "./Home.svelte";

const project = (name: string, over = {}) => ({ name, label: "", path: `/Users/me/${name}`, pathOk: true, agentOk: true, agent: "claude", needsYou: 0, ciRed: 0, liveCounted: 0, openPrs: 0, pollCount: 1, pollsEnabled: true, lastError: "", ...over });

describe("Home", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    Object.assign(h.store, { connected: true, alive: true, hasCurrentSessionList: true, projects: [project("web"), project("api", { liveCounted: 3, openPrs: 4 })], rosterSessions: [{ id: "s1", project: "api", agentState: "waiting_input" }, { id: "s2", project: "web", agentState: "working" }] });
  });

  it("puts the project that waits on you first, under headers that name their numbers", () => {
    render(Home);
    const rows = [...document.querySelectorAll("[data-pick-row]")];
    expect(rows.map((r) => r.getAttribute("data-pick-row"))).toEqual(["api", "web"]);
    expect(rows[0]).toHaveTextContent("1 session waiting on you");
    const heads = screen.getAllByRole("columnheader").map((e) => e.textContent?.trim());
    const cells = [...rows[0].querySelectorAll('[role="gridcell"]')].map((e) => e.textContent?.trim());
    expect(cells[heads.indexOf("Open PRs")]).toBe("4");
    expect(cells[heads.indexOf("Running")]).toBe("3");
  });

  it("puts a red mark before failing checks and leaves the words neutral", () => {
    h.store.projects = [project("api", { ciRed: 1 }), project("web", { ciRed: 2 })];
    render(Home);
    for (const text of ["Checks failing in 1 session", "Checks failing in 2 sessions"]) {
      const words = screen.getByText(text);
      expect(words.closest(".text-bad, .text-orange")).toBeNull();
      expect(words.parentElement!.querySelector("svg.text-bad")).not.toBeNull();
    }
  });

  it("moves by arrow and opens with Enter or a click, but not from a row's own button", async () => {
    render(Home);
    await fireEvent.keyDown(document.body, { key: "ArrowDown" });
    expect(document.activeElement).toHaveAttribute("data-pick-row", "api");
    await fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    await fireEvent.keyDown(document.activeElement!, { key: "Enter" });
    expect(h.open).toHaveBeenLastCalledWith("web");
    await fireEvent.click(screen.getByText("api"));
    expect(h.open).toHaveBeenLastCalledWith("api");
    h.open.mockClear();
    await fireEvent.click(screen.getByRole("button", { name: "Edit api" }));
    expect(h.nav.openOverlay).toHaveBeenCalledWith("project", "api");
    expect(h.open).not.toHaveBeenCalled();
  });

  it("filters, and offers a way back when nothing matches", async () => {
    render(Home);
    await fireEvent.input(screen.getByLabelText("Filter projects"), { target: { value: "zzz" } });
    expect(screen.getByRole("status")).toHaveTextContent("No project matches");
    await fireEvent.click(screen.getAllByRole("button", { name: "Clear filter" }).at(-1)!);
    expect(document.querySelectorAll("[data-pick-row]")).toHaveLength(2);
  });

  it("keeps the filter in place while the projects load", () => {
    Object.assign(h.store, { projects: [], connected: false, hasCurrentSessionList: false });
    render(Home);
    expect(screen.getByLabelText("Filter projects")).toBeInTheDocument();
  });

  it("offers to add the first project, and to start a daemon that is down", async () => {
    h.store.projects = [];
    const view = render(Home);
    expect(screen.queryByLabelText("Filter projects")).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Add project" }));
    expect(h.nav.openOverlay).toHaveBeenCalledWith("project");
    view.unmount();
    Object.assign(h.store, { alive: false, hasCurrentSessionList: false });
    render(Home);
    await fireEvent.click(screen.getByRole("button", { name: "Start daemon" }));
    expect(h.start).toHaveBeenCalled();
  });
});
