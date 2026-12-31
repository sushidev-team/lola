import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";
import Sidebar from "./Sidebar.svelte";
import { nav } from "$lib/nav.svelte";
import { store } from "$lib/store.svelte";
import { updates } from "$lib/update.svelte";

const project = { name: "lola", label: "Lola", path: "/r/lola", repo: "o/lola", kind: "repo" };

describe("Sidebar build identity", () => {
  afterEach(() => {
    cleanup();
    updates.version = "";
    updates.info = null;
  });

  it.each([
    { version: "dev", dev: true },
    { version: "0.2.7", dev: false },
  ])("shows the appropriate controls for $version", ({ version, dev }) => {
    updates.version = version;
    updates.info = { currentVersion: version, latestVersion: "0.2.8", available: true } as typeof updates.info;
    render(Sidebar);
    expect(!!screen.queryByText("Dev")).toBe(dev);
    expect(!!screen.queryByRole("button", { name: "Update" })).toBe(!dev);
    expect(screen.queryByText("vdev")).toBeNull();
  });
});

describe("Sidebar workspace switch", () => {
  beforeEach(() => {
    store.projects = [project] as never;
    nav.goCockpit("");
  });
  afterEach(cleanup);

  it("shows projects beside sessions at once", () => {
    render(Sidebar);
    expect(screen.getByRole("navigation", { name: "Projects" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Filter sessions" })).toBeInTheDocument();
  });

  it("opens Recents across projects in the narrow Sessions panel and keeps the workspace open", async () => {
    const now = Date.now();
    store.sessions = [
      { id: "older", project: "lola", lastActivityAt: new Date(now - 60_000).toISOString() },
      { id: "newer", project: "web" },
      { id: "unknown", project: "lola", lastActivityAt: "0001-01-01T00:00:00Z" },
      { id: "just-started", project: "web", firstSeen: new Date(now - 8 * 86_400_000).toISOString() },
      { id: "busy", project: "lola", lastActivityAt: new Date(now - 5_000).toISOString() },
    ] as never;
    const yesterday = new Date(now);
    yesterday.setDate(yesterday.getDate() - 1);
    nav.markSeen("older", yesterday.getTime());
    nav.markSeen("newer", now - 10_000);
    nav.goCockpit("lola");
    nav.openSession("older");
    nav.sidebarTab = "projects";
    render(Sidebar, { width: 320 });
    await fireEvent.click(screen.getByRole("button", { name: "Recents" }));
    const rows = () => Array.from(document.querySelectorAll<HTMLElement>("[data-roster-row]"), el => el.dataset.rosterRow);
    expect(screen.getByRole("heading", { name: "Recent sessions" })).toBeVisible();
    expect(nav.sidebarTab).toBe("sessions");
    expect(nav.focusedTerm).toBe("older");
    expect(rows()).toEqual(["busy", "newer", "older", "just-started", "unknown"]);
    expect(screen.getByRole("region", { name: "Last hour" }).querySelectorAll("[data-roster-row]")).toHaveLength(2);
    expect(screen.getByRole("heading", { name: "Yesterday" })).toBeVisible();
    expect(screen.getByRole("region", { name: "Date unknown" }).querySelector("[data-roster-row]")).toHaveAttribute("data-roster-row", "unknown");
    nav.markSeen("older", now - 10_000); // Same visit time: activity breaks the tie.
    await vi.waitFor(() => expect(rows()).toEqual(["busy", "older", "newer", "just-started", "unknown"]));
    expect(screen.queryByRole("heading", { name: "Yesterday" })).toBeNull();
    nav.markSeen("just-started", now);
    await vi.waitFor(() => expect(rows()[0]).toBe("just-started"));
    await fireEvent.click(screen.getByRole("button", { name: "Show all sessions" }));
    expect(screen.getByRole("heading", { name: "Sessions" })).toBeVisible();
  });

  it("switches between Runs and Git beside the logo and returns to the same scope", async () => {
    nav.goCockpit("lola");
    render(Sidebar);
    const code = screen.getByRole("button", { name: "Runs" });
    const git = screen.getByRole("button", { name: "Git" });
    expect(code).toHaveAttribute("aria-pressed", "true");
    await fireEvent.click(git);
    await vi.waitFor(() => expect(nav.inGit).toBe(true));
    expect(git).toHaveAttribute("aria-pressed", "true");
    await fireEvent.click(code);
    await vi.waitFor(() => expect(nav.inGit).toBe(false));
    expect(nav.view).toBe("cockpit");
    expect(nav.scoped).toBe(true);
    expect(nav.project).toBe("lola");
  });
});

describe("Sidebar narrow layout", () => {
  afterEach(cleanup);
  it("offers Projects and Sessions as tabs below the split width", async () => {
    render(Sidebar, { width: 320 });
    const tab = screen.getByRole("tab", { name: "Projects" });
    await fireEvent.click(tab);
    expect(nav.sidebarTab).toBe("projects");
    await fireEvent.click(screen.getByRole("tab", { name: "Sessions" }));
    expect(nav.sidebarTab).toBe("sessions");
  });
  it("shows no tabs when wide", () => {
    render(Sidebar, { width: 600 });
    expect(screen.queryByRole("tab", { name: "Projects" })).toBeNull();
  });
});

describe("Sidebar in Git mode", () => {
  afterEach(cleanup);
  it("hides the sessions column", async () => {
    store.projects = [{ name: "lola", label: "Lola", path: "/r/lola", repo: "o/lola", kind: "repo" }] as never;
    nav.goCockpit("");
    render(Sidebar, { width: 540 });
    const col = () => document.querySelector("[data-sidebar-sessions]")!;
    expect(col()).not.toHaveClass("hidden");
    await fireEvent.click(screen.getByRole("button", { name: "Git" }));
    expect(col()).toHaveClass("hidden");
    await fireEvent.click(screen.getByRole("button", { name: "Runs" }));
    expect(col()).not.toHaveClass("hidden");
  });
});

describe("Sidebar instant switch", () => {
  afterEach(cleanup);
  it("opens Git in the same frame as the click", async () => {
    store.projects = [{ name: "lola", label: "Lola", path: "/r/lola", repo: "o/lola", kind: "repo" }] as never;
    nav.goCockpit("");
    render(Sidebar, { width: 540 });
    await fireEvent.click(screen.getByRole("button", { name: "Git" }));
    expect(nav.gitMode).toBe(true);
    expect(nav.inGit).toBe(true);
    expect(document.querySelector("[data-sidebar-sessions]")).toHaveClass("hidden");
  });
});
