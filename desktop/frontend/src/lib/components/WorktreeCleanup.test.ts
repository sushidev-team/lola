import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import { confirm } from "$lib/confirm.svelte";
import { store } from "$lib/store.svelte";
import { DaemonService } from "@bindings/desktop";
import WorktreeCleanup from "./WorktreeCleanup.svelte";

afterEach(() => { cleanup(); confirm.cancel(); vi.restoreAllMocks(); });

it("removes only the reviewed selection and keeps per-row failures visible", async () => {
  const items = ["Merged", "Changes", "Unverified"].map((reason, i) => ({
    title: `Work ${i}`, project: "Widgets", path: `/worktrees/${i}`, token: String(i), reason, bytes: 1024,
  }));
  vi.spyOn(DaemonService, "WorktreeCleanup").mockResolvedValue({ items, running: false });
  const remove = vi.spyOn(DaemonService, "RemoveCleanupWorktree").mockResolvedValue(undefined)
    .mockRejectedValueOnce(new Error("Worktree changed"));
  vi.spyOn(store, "refresh").mockResolvedValue(undefined);
  vi.spyOn(store, "setFlash").mockImplementation(() => {});
  render(WorktreeCleanup);
  await screen.findByText("Unverified");
  const action = screen.getByRole("button", { name: "Remove selected" });
  expect(action).toBeDisabled();
  await fireEvent.click(screen.getByRole("button", { name: "Select all" }));
  expect(screen.getAllByRole("checkbox", { checked: true })).toHaveLength(3);
  await fireEvent.click(screen.getByRole("button", { name: "Clear" }));
  expect(action).toBeDisabled();
  await fireEvent.click(screen.getByRole("checkbox", { name: "/worktrees/0" }));
  await fireEvent.click(screen.getByRole("checkbox", { name: "/worktrees/1" }));
  await fireEvent.click(action);
  expect(remove).not.toHaveBeenCalled();
  expect(confirm.request?.confirmLabel).toBe("Discard and remove");
  confirm.accept();
  await waitFor(() => expect(remove.mock.calls).toEqual([["0", false], ["1", true]]));
  expect(await screen.findByRole("alert")).toHaveTextContent("Worktree changed");
});

it("starts a background scan from the empty state and reads its result", async () => {
  const scan = vi.spyOn(DaemonService, "WorktreeCleanup").mockResolvedValue({ running: false, items: [] });
  render(WorktreeCleanup);
  await screen.findByText("No worktrees to review.");
  scan.mockResolvedValueOnce({ running: true, items: [] });
  await fireEvent.click(screen.getByRole("button", { name: "Scan now" }));
  expect(scan).toHaveBeenCalledWith(true);
  expect(await screen.findByRole("button", { name: "Scanning…" })).toBeDisabled();
  await screen.findByText("No worktrees to review.", {}, { timeout: 2500 });
});

it("keeps a confirmed removal visible in the sidebar after the dialog closes", async () => {
  const { default: SidebarVersion } = await import("./SidebarVersion.svelte");
  const items = [{ title: "Finished", project: "Widgets", path: "/worktrees/done", token: "done", reason: "Merged" }];
  vi.spyOn(DaemonService, "WorktreeCleanup").mockResolvedValue({ running: false, items });
  let finish!: () => void;
  vi.spyOn(DaemonService, "RemoveCleanupWorktree").mockImplementation(() =>
    new Promise<void>(resolve => { finish = resolve; }) as ReturnType<typeof DaemonService.RemoveCleanupWorktree>);
  vi.spyOn(store, "refresh").mockResolvedValue(undefined);
  vi.spyOn(store, "setFlash").mockImplementation(() => {});
  store.alive = true;
  store.status = { runtimeOk: true, linearOk: true, polls: [], worktreeCleanup: { running: false, count: 1 } };
  try {
    render(SidebarVersion);
    const dialog = render(WorktreeCleanup);
    await fireEvent.click(await screen.findByRole("checkbox", { name: items[0].path }));
    await fireEvent.click(screen.getByRole("button", { name: "Remove selected" }));
    confirm.accept();
    await dialog.unmount();
    expect(await screen.findByRole("button", { name: "Removing…" })).toBeVisible();
    finish();
    await screen.findByRole("button", { name: "1 worktree" });
  } finally {
    finish?.();
    store.alive = false;
    store.status = null;
  }
});
