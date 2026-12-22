import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";

vi.mock("@bindings/desktop", () => ({ SSHService: {}, DaemonService: {}, ConfigService: {}, TermService: {}, DoctorService: { Run: vi.fn(async () => ({ results: [{ name: "gh", ok: true, detail: "" }, { name: "gh auth", ok: false, detail: "", fix: "gh_auth_login" }] })) } }));

const { default: SessionsEmpty } = await import("./SessionsEmpty.svelte");
const { store } = await import("$lib/store.svelte");
const { nav } = await import("$lib/nav.svelte");

beforeEach(() => {
  cleanup();
  Object.assign(store, { connected: true, alive: true, sessions: [], starting: [], projects: [{ name: "web" }] });
  Object.assign(nav, { focusedTerm: "", selectedId: "" });
});

describe("SessionsEmpty", () => {
  it("says the daemon is not running and starts it", async () => {
    store.alive = false;
    const start = vi.spyOn(store, "startDaemon").mockResolvedValue(undefined as never);
    render(SessionsEmpty);
    expect(screen.getByRole("heading", { name: "Lola's daemon isn't running" })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Start daemon" }));
    expect(start).toHaveBeenCalledOnce();
    start.mockRestore();
  });
  it("never claims the daemon is down before the first push", () => {
    Object.assign(store, { connected: false, alive: false });
    render(SessionsEmpty);
    expect(screen.getByRole("heading")).toHaveTextContent("Connecting…");
    expect(screen.queryByRole("button")).toBeNull();
  });
  it("shows what is missing on this Mac only until there is a project", async () => {
    store.projects = [];
    render(SessionsEmpty);
    expect(await screen.findByText("gh is installed but not signed in.")).toBeInTheDocument();
    cleanup();
    store.projects = [{ name: "web" }] as never;
    render(SessionsEmpty);
    expect(screen.queryByRole("region", { name: "Setup checklist" })).toBeNull();
  });
  it("offers a project first, then a session", () => {
    store.projects = [];
    render(SessionsEmpty);
    expect(screen.getByRole("button", { name: "Add project" })).toBeInTheDocument();
    cleanup();
    store.projects = [{ name: "web" }] as never;
    render(SessionsEmpty);
    expect(screen.getByRole("button", { name: "New session" })).toBeInTheDocument();
  });
  it("stays out of the way of an open session", () => {
    nav.focusedTerm = "a";
    render(SessionsEmpty);
    expect(document.querySelector("[data-sessions-empty]")).toBeNull();
  });
});
