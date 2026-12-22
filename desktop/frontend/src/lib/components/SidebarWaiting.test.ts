import { describe, it, expect, vi, beforeEach } from "vitest";
import { tick } from "svelte";
import { render, screen, cleanup, fireEvent } from "@testing-library/svelte";

vi.mock("@bindings/desktop", () => ({ SSHService: {}, DaemonService: {}, ConfigService: {}, TermService: {} }));

const { default: SidebarWaiting } = await import("./SidebarWaiting.svelte");
const { store } = await import("$lib/store.svelte");

const { ssh } = await import("$lib/ssh.svelte");

const box = () => document.querySelector("[data-sidebar-waiting]");

beforeEach(() => {
  cleanup();
  store.alive = true;
  store.sessions = [];
});

describe("SidebarWaiting", () => {
  it("claims nothing while the daemon is down", () => {
    store.sessions = [{ id: "a", agentState: "waiting_input" }] as never;
    store.alive = false;
    render(SidebarWaiting);
    expect(box()).toBeNull();
  });
  it("goes away with the last wait", async () => {
    store.sessions = [{ id: "a", agentState: "waiting_input" }] as never;
    render(SidebarWaiting);
    expect(box()).toHaveTextContent("1 waiting");
    store.sessions = [{ id: "a", agentState: "idle" }] as never;
    await tick();
    expect(box()).toBeNull();
  });
  it("counts what waits, names the chord and opens the next one", async () => {
    store.sessions = [{ id: "a", agentState: "waiting_input" }, { id: "b", agentState: "idle", delivery: "ci_failed" }] as never;
    const next = vi.spyOn(ssh, "nextWaiting").mockImplementation(() => {});
    render(SidebarWaiting);
    const button = screen.getByRole("button", { name: "2 waiting" });
    expect(button).toHaveTextContent("⌘J");
    await fireEvent.click(button);
    expect(next).toHaveBeenCalledOnce();
    next.mockRestore();
  });
});
