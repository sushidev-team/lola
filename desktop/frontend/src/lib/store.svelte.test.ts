import { describe, it, expect, vi, beforeEach } from "vitest";

// The bindings are the process boundary; stub them so the store's own logic —
// specifically that destructive actions ASK before they act — is what's tested.
const { Kill, StopDaemon, CloseSessionShells, Dev, SwitchAgent, OpenManual, OpenTicket, Sessions, Ended, RemoveEndedWorktree, WorktreeCleanup, RemoveCleanupWorktree } = vi.hoisted(() => ({
  Kill: vi.fn(),
  StopDaemon: vi.fn(),
  CloseSessionShells: vi.fn(),
  Dev: vi.fn(),
  SwitchAgent: vi.fn(),
  OpenManual: vi.fn(),
  OpenTicket: vi.fn(),
  Sessions: vi.fn(),
  Ended: vi.fn(),
  RemoveEndedWorktree: vi.fn(),
  WorktreeCleanup: vi.fn(),
  RemoveCleanupWorktree: vi.fn(),
}));

vi.mock("@bindings/desktop", () => ({
  DaemonService: {
    Open: vi.fn(),
    OpenPR: vi.fn(),
    Kill: (...a: unknown[]) => Kill(...a),
    StopDaemon: () => StopDaemon(),
    Dev: (...a: unknown[]) => Dev(...a),
    SwitchAgent: (...a: unknown[]) => SwitchAgent(...a),
    OpenManual: (...a: unknown[]) => OpenManual(...a),
    OpenTicket: (...a: unknown[]) => OpenTicket(...a),
    Alive: vi.fn().mockResolvedValue(false),
    Sessions: (...a: unknown[]) => Sessions(...a),
    RemoveEndedWorktree: (...a: unknown[]) => RemoveEndedWorktree(...a),
    WorktreeCleanup, RemoveCleanupWorktree, OpenFolder: vi.fn(),
    Projects: vi.fn(),
    Status: vi.fn(),
  },
  ConfigService: { UseHomebrewPHP: vi.fn(), ConfigExists: vi.fn(), SandboxLoginNeeded: vi.fn(), SandboxTabLoginNeeded: vi.fn() },
  TalkService: { Ended: () => Ended() },
  TermService: { CloseSessionShells: (...a: unknown[]) => CloseSessionShells(...a) },
}));

const { store, dirtyCheckoutFlash, dirtyWorktreeRefusal } = await import("./store.svelte");
const { confirm } = await import("./confirm.svelte");
const { ConfigService, DaemonService } = await import("@bindings/desktop");

describe("PR setup recovery", () => {
  const failed = 'worktree: post_create "composer install": exit status 2: ';
  const legacy = 'Root composer.json requires php ~8.5.13 but your php version (8.5.12) does not satisfy that requirement.';
  const current = 'This checkout requires PHP ~8.5.13. The setup hook ran on the host with PHP 8.5.12.';
  const rolledBack = ' (worktree rolled back)';

  it.each([legacy, current])("repairs the project on click and retries the same agent checkout", async (reason) => {
    const args = { project: "nori", branch: "deps", number: 42, isFork: false };
    const open = vi.mocked(DaemonService.OpenPR);
    open.mockRejectedValueOnce(new Error(failed + reason + rolledBack)).mockResolvedValueOnce({ sessionId: "ok" } as never);
    await store.openPr(args);
    expect(store.flash?.action?.label).toBe("Set up PHP 8.5 and retry");
    expect(ConfigService.UseHomebrewPHP).not.toHaveBeenCalled();
    await store.flash!.action!.run();
    expect(ConfigService.UseHomebrewPHP).toHaveBeenCalledWith("nori", "8.5", "");
    expect(open.mock.calls).toEqual([[args], [args]]);
    expect(store.flash?.kind).toBe("good");
  });

  it("keeps a config failure visible without retrying the shell", async () => {
    vi.mocked(DaemonService.Open).mockRejectedValueOnce(new Error(failed + current + rolledBack));
    vi.mocked(ConfigService.UseHomebrewPHP).mockRejectedValueOnce(new Error("hook changed"));
    await store.open("nori", "42");
    await store.flash!.action!.run();
    expect(DaemonService.Open).toHaveBeenCalledTimes(1);
    expect(store.flash?.text).toContain("hook changed");
  });

  it.each(["/opt/homebrew/opt/php@8.4", "$(brew --prefix shivammathur/php/php@8.4)"])("updates a previous versioned hook in place", async (prefix) => {
    const hook = JSON.stringify(`PATH="${prefix}/bin:$PATH" composer install`);
    vi.mocked(DaemonService.Open).mockRejectedValueOnce(new Error(`worktree: post_create ${hook}: exit status 2: ` + legacy + rolledBack));
    await store.open("nori", "42");
    await store.flash!.action!.run();
    expect(ConfigService.UseHomebrewPHP).toHaveBeenCalledWith("nori", "8.5", "8.4");
    expect(DaemonService.Open).toHaveBeenCalledTimes(2);
  });

  it.each([failed + legacy + " (worktree kept)", failed + legacy.replace("~", "^") + rolledBack, "failed to fetch"])("keeps other errors as plain toasts", async (reason) => {
    vi.mocked(DaemonService.Open).mockRejectedValueOnce(new Error(reason));
    await store.open("nori", "42");
    expect(store.flash?.kind).toBe("bad");
    expect(store.flash?.action).toBeUndefined();
  });
});

beforeEach(() => {
  vi.clearAllMocks();
  Kill.mockResolvedValue(undefined);
  StopDaemon.mockResolvedValue(undefined);
  CloseSessionShells.mockResolvedValue(undefined);
  Dev.mockResolvedValue(undefined);
  SwitchAgent.mockResolvedValue({ agent: "codex", message: "switched to codex" });
  OpenManual.mockResolvedValue({ sessionID: "sess-new", branch: "feat/test" });
  OpenTicket.mockResolvedValue({ sessionID: "sess-ticket", identifier: "ENG-10" });
  Sessions.mockResolvedValue({ sessions: [] });
  Ended.mockResolvedValue({ sessions: [] });
  WorktreeCleanup.mockResolvedValue({ running: false, items: [] });
  RemoveEndedWorktree.mockResolvedValue({ removed: true });
  confirm.cancel();
  store.sessions = [];
  store.pushErrors = {};
});

describe("destructive actions ask first", () => {
  it("explains that closing the parent closes its Conversation tabs", () => {
    store.sessions = [{ id: "parent" }, { id: "tab", agentTabParent: "parent", location: "agent-tab" }] as never;
    store.askKill("parent");
    expect(confirm.request?.detail).toContain("closes all its Conversation tabs");
    confirm.cancel();
    expect(Kill).not.toHaveBeenCalled();
    store.askKill("tab");
    expect(confirm.request?.detail).not.toContain("closes all its Conversation tabs");
    confirm.accept();
    expect(Kill).toHaveBeenCalledExactlyOnceWith("tab", false, false);
  });

  it("runs explicit borrowed-branch cleanup only after confirmed successful removal", async () => {
    store.sessions = [{id:"managed",worktree:"/managed"} as never];
    const onRemoved = vi.fn();
    const followup = {branch:"dependabot/postcss", onRemoved};
    store.askRemoveManagedWorktree("/managed", followup);
    expect(confirm.request?.detail).toContain("dependabot/postcss");
    confirm.cancel();
    expect(onRemoved).not.toHaveBeenCalled();
    Kill.mockResolvedValue({removed:false});
    store.askRemoveManagedWorktree("/managed", followup);
    confirm.accept();
    await vi.waitFor(() => expect(Kill).toHaveBeenCalledOnce());
    expect(onRemoved).not.toHaveBeenCalled();
    Kill.mockResolvedValue({removed:true});
    store.askRemoveManagedWorktree("/managed", followup);
    confirm.accept();
    await vi.waitFor(() => expect(onRemoved).toHaveBeenCalledOnce());
  });

  it("carries explicit branch cleanup through the separate dirty-worktree confirmation", async () => {
    const onRemoved = vi.fn();
    Kill.mockRejectedValueOnce(new Error("session managed terminated; worktree kept (uncommitted changes) at /managed — rerun with --force to remove it"));
    await store.kill("managed", false, false, onRemoved);
    expect(confirm.request?.title).toBe("Delete worktree with uncommitted changes?");
    expect(onRemoved).not.toHaveBeenCalled();
    Kill.mockResolvedValue({removed:true});
    confirm.accept();
    await vi.waitFor(() => expect(onRemoved).toHaveBeenCalledOnce());
    expect(Kill).toHaveBeenLastCalledWith("managed", true, false);
  });
  it("explains managed checkout removal and uses session cleanup only after confirmation", () => {
    store.sessions = [{id:"managed",issue:"ENG-42",title:"Update dependency",worktree:"/managed",branch:"deps"} as never];
    store.askRemoveManagedWorktree("/managed");
    expect(confirm.request?.subject).toContain("ENG-42 · Update dependency");
    expect(confirm.request?.subject).not.toContain("/managed");
    expect(confirm.request?.alternative).toBeUndefined();
    expect(confirm.request?.lost).toContain("commits that exist only in it");
    expect(Kill).not.toHaveBeenCalled();
    confirm.accept();
    expect(Kill).toHaveBeenCalledWith("managed", false, false);
  });

  it("keeps the managed checkout when cancelled or when ownership changes", () => {
    store.sessions = [{id:"managed",worktree:"/managed"} as never];
    store.askRemoveManagedWorktree("/managed");
    confirm.cancel();
    expect(Kill).not.toHaveBeenCalled();
    store.askRemoveManagedWorktree("/managed");
    store.sessions = [{id:"replacement",worktree:"/managed"} as never];
    confirm.accept();
    expect(Kill).not.toHaveBeenCalled();
    expect(store.flash?.text).toContain("owning session changed");
  });

  it("names the entire stack and refuses a changed removal scope", () => {
    store.sessions = [{id:"stack",worktree:"/stack",stack:true,apps:[{name:"api",worktree:"/stack/api"},{name:"web",worktree:"/stack/web"}]} as never];
    store.askRemoveManagedWorktree("/stack/api");
    expect(confirm.request?.detail).toContain("entire stack");
    expect(confirm.request?.detail).toContain("/stack/web");
    store.sessions[0].apps!.push({name:"extra",worktree:"/stack/extra"} as never);
    confirm.accept();
    expect(Kill).not.toHaveBeenCalled();
  });

  it.each([
    {sessions: []},
    {sessions: [{id:"local",location:"local",worktree:"/protected"}]},
    {sessions: [{id:"goal",goalId:"goal-1",worktree:"/protected"}]},
    {sessions: [{id:"a",worktree:"/protected"},{id:"b",worktree:"/protected"}]},
  ])("explains protection without deleting an unknown, borrowed, goal or ambiguous checkout", ({sessions}) => {
    store.sessions = sessions as never;
    store.askRemoveManagedWorktree("/protected");
    expect(confirm.request?.title).toBe("Protected worktree");
    expect(confirm.request?.confirmLabel).toBe(sessions.length === 1 ? "Got it" : "Refresh sessions");
    confirm.cancel();
    expect(Kill).not.toHaveBeenCalled();
  });

  it("automatically refreshes a missing owner and then asks for session removal", async () => {
    Sessions.mockResolvedValue({ sessions: [{ id: "managed", worktree: "/managed" }] });
    Ended.mockRejectedValueOnce(new Error("old daemon has no history command"));
    store.askRemoveManagedWorktree("/managed");
    await vi.waitFor(() => expect(confirm.request?.title).toBe("Remove worktree?"));
    expect(Kill).not.toHaveBeenCalled();
    confirm.accept();
    expect(Kill).toHaveBeenCalledWith("managed", false, false);
  });

  it("offers ended-worktree removal and carries branch cleanup through explicit discard confirmation", async () => {
    Ended.mockResolvedValue({ sessions: [{ id: "ended", issue: "ENG-42", title: "Finished", keptWorktree: "/managed", reason: "PR #32 merged" }] });
    RemoveEndedWorktree.mockRejectedValueOnce(new Error("retained worktree changes cannot be verified safely; explicit discard confirmation is required"));
    const onRemoved = vi.fn();
    store.askRemoveManagedWorktree("/managed", { branch: "topic", onRemoved });
    await vi.waitFor(() => expect(confirm.request?.title).toBe("Remove leftover worktree?"));
    expect(confirm.request?.detail).toContain("PR #32 merged");
    expect(RemoveEndedWorktree).not.toHaveBeenCalled();
    confirm.accept();
    await vi.waitFor(() => expect(confirm.request?.title).toBe("Discard retained worktree files?"));
    expect(RemoveEndedWorktree).toHaveBeenCalledWith("ended", "/managed", false);
    expect(onRemoved).not.toHaveBeenCalled();
    confirm.accept();
    await vi.waitFor(() => expect(onRemoved).toHaveBeenCalledOnce());
    expect(RemoveEndedWorktree).toHaveBeenLastCalledWith("ended", "/managed", true);
    expect(Kill).not.toHaveBeenCalled();
  });

  it("uses the reviewed inventory token for a retained stack member", async () => {
    const path = "/stack/lola-stack-ended/app";
    Ended.mockResolvedValue({ sessions: [{ id: "lola-stack-ended", keptWorktree: "/stack/lola-stack-ended" }] });
    WorktreeCleanup.mockResolvedValue({ running: false, items: [{ path, title: "topic", token: "member", reason: "Unverified" }] });
    const onRemoved = vi.fn();
    store.askRemoveManagedWorktree(path, { branch: "topic", onRemoved });
    await vi.waitFor(() => expect(confirm.request?.confirmLabel).toBe("Discard files and remove"));
    expect(confirm.request?.body).toBe(path);
    expect(confirm.request?.detail).toContain("local branch topic");
    expect(RemoveCleanupWorktree).not.toHaveBeenCalled();
    RemoveCleanupWorktree.mockRejectedValueOnce(new Error("Worktree changed"));
    confirm.accept();
    await vi.waitFor(() => expect(store.flash?.text).toContain("Worktree changed"));
    expect(onRemoved).not.toHaveBeenCalled();
    store.askRemoveManagedWorktree(path, { branch: "topic", onRemoved });
    await vi.waitFor(() => expect(confirm.request?.confirmLabel).toBe("Discard files and remove"));
    confirm.accept();
    await vi.waitFor(() => expect(onRemoved).toHaveBeenCalledOnce());
    expect(RemoveCleanupWorktree).toHaveBeenLastCalledWith("member", true);
    expect(RemoveEndedWorktree).not.toHaveBeenCalled();
    expect(Kill).not.toHaveBeenCalled();
  });

  it("offers to inspect an unmatched checkout after a completed lookup", async () => {
    store.askRemoveManagedWorktree("/protected");
    await vi.waitFor(() => expect(confirm.request?.confirmLabel).toBe("Open folder"));
    confirm.accept();
    expect(DaemonService.OpenFolder).toHaveBeenCalledWith("/protected");
    expect(RemoveCleanupWorktree).not.toHaveBeenCalled();
  });

  it.each(["cancel", "replace"])("does not reopen an ownership lookup after %s", async action => {
    let resolve!: (value: unknown) => void;
    Sessions.mockReturnValueOnce(new Promise(r => { resolve = r; }));
    store.askRemoveManagedWorktree("/managed");
    if (action === "cancel") confirm.cancel();
    else store.askKill("other");
    const expected = confirm.request;
    resolve({ sessions: [{ id: "managed", worktree: "/managed" }] });
    await new Promise(r => setTimeout(r, 0));
    expect(confirm.request).toBe(expected);
    expect(Kill).not.toHaveBeenCalled();
  });

  it("offers a working refresh action after a failed lookup", async () => {
    Sessions.mockRejectedValueOnce(new Error("daemon unavailable"));
    store.askRemoveManagedWorktree("/managed");
    await vi.waitFor(() => expect(confirm.request?.detail).toContain("daemon unavailable"));
    expect(confirm.request?.confirmLabel).toBe("Refresh sessions");
    Sessions.mockResolvedValue({ sessions: [{ id: "managed", worktree: "/managed" }] });
    confirm.accept();
    await vi.waitFor(() => expect(confirm.request?.title).toBe("Remove worktree?"));
    expect(Kill).not.toHaveBeenCalled();
  });

  it("does not use ended history to bypass ambiguous current ownership", async () => {
    Sessions.mockResolvedValue({ sessions: [{id:"a",worktree:"/managed"},{id:"b",worktree:"/managed"}] });
    Ended.mockResolvedValue({ sessions: [{id:"ended",keptWorktree:"/managed"}] });
    store.askRemoveManagedWorktree("/managed");
    await vi.waitFor(() => expect(confirm.request?.detail).toContain("More than one"));
    expect(RemoveEndedWorktree).not.toHaveBeenCalled();
  });

  it("askKill opens a confirmation and does NOT kill yet", () => {
    store.askKill("sess-1");
    expect(Kill).not.toHaveBeenCalled();
    expect(confirm.request?.confirmLabel).toBe("Kill session");
  });

  it("says what is lost and what stays, per kind of session", () => {
    store.sessions = [{ id: "own" }, { id: "main", location: "main" }, { id: "goal", goalId: "g1" }] as never;
    store.askKill("own");
    expect(confirm.request?.lost).toContain("commits that exist only in it");
    expect(confirm.request?.kept).toContain("keeps the worktree and its branch");
    store.askKill("main");
    expect(confirm.request?.lost).toBeUndefined();
    expect(confirm.request?.kept).toBe("The directory and all its files.");
    store.askKill("goal");
    expect(confirm.request?.lost).toBeUndefined();
    expect(confirm.request?.kept).toContain("goal attempt");
  });

  it("accepting the confirmation kills the session", () => {
    store.askKill("sess-1");
    confirm.accept();
    expect(Kill).toHaveBeenCalledWith("sess-1", false, false);
  });

  it("the alternative stops the agent but keeps the worktree", () => {
    store.askKill("sess-1");
    expect(confirm.request?.alternative?.label).toBe("Stop, keep worktree");
    confirm.acceptAlternative();
    expect(Kill).toHaveBeenCalledWith("sess-1", false, true);
  });

  it("cancelling the confirmation kills nothing", () => {
    store.askKill("sess-1");
    confirm.cancel();
    expect(Kill).not.toHaveBeenCalled();
  });

  it("askSwitchAgent opens a confirmation and does NOT switch yet", () => {
    store.sessions = [{ id: "sess-1", issue: "ENG-42", agent: "claude" } as never];
    store.askSwitchAgent("sess-1", "codex");
    expect(SwitchAgent).not.toHaveBeenCalled();
    expect(confirm.request?.title).toBe("Switch ENG-42 to Codex?");
    expect(confirm.request?.body).toContain("works in the same worktree");
    expect(confirm.request?.confirmLabel).toBe("Switch to Codex");
  });

  it("accepting the switch agent confirmation calls switchAgent", () => {
    store.sessions = [{ id: "sess-1", issue: "ENG-42", agent: "claude" } as never];
    store.askSwitchAgent("sess-1", "codex");
    confirm.accept();
    expect(SwitchAgent).toHaveBeenCalledWith({ session: "sess-1", agent: "codex" });
  });

  it("cancelling the switch agent confirmation does nothing", () => {
    store.sessions = [{ id: "sess-1", issue: "ENG-42", agent: "claude" } as never];
    store.askSwitchAgent("sess-1", "codex");
    confirm.cancel();
    expect(SwitchAgent).not.toHaveBeenCalled();
  });

  // The daemon-stop button lives in the footer next to "restart"; a misclick used
  // to halt every poll outright.
  it("askStopDaemon confirms before stopping", () => {
    store.askStopDaemon();
    expect(StopDaemon).not.toHaveBeenCalled();
    confirm.accept();
    expect(StopDaemon).toHaveBeenCalledOnce();
  });

  it("names the session in the prompt when it is known", () => {
    store.sessions = [{ id: "sess-1", issue: "ENG-42", title: "fix login" } as never];
    store.askKill("sess-1");
    expect(confirm.request?.subject).toContain("ENG-42");
    expect(confirm.request?.subject).toContain("fix login");
  });

  // An id with no matching session (removed from the snapshot between the
  // keypress and the dialog) still has to render something the user can read.
  it("falls back to the id when the session is unknown", () => {
    store.askKill("abcdef1234567890");
    expect(confirm.request?.subject).toContain("abcdef12");
  });
});

// A kill the daemon refuses because the worktree is dirty is a QUESTION, not a
// failure: the agent is already dead and only force can clear the worktree, so
// the store re-asks instead of flashing "rerun with --force" at a GUI user.
describe("dirty-worktree kill re-asks with force", () => {
  const dirty = (dir = "/Users/martin/.lola/worktrees/nori-app/lola-nori-app-nor-332") =>
    new Error(
      `RuntimeError: session lola-nori-app-nor-332 terminated; worktree kept (uncommitted changes) at ${dir} — rerun with --force to remove it`,
    );

  it("recognises the refusal and pulls out the worktree path", () => {
    expect(dirtyWorktreeRefusal(String(dirty()))).toBe(
      "/Users/martin/.lola/worktrees/nori-app/lola-nori-app-nor-332",
    );
    expect(dirtyWorktreeRefusal("/Volumes/My Disk/wt")).toBeNull();
    expect(dirtyWorktreeRefusal("RuntimeError: unknown session x")).toBeNull();
  });

  it("survives a path containing spaces", () => {
    expect(dirtyWorktreeRefusal(String(dirty("/Users/a b/.lola/worktrees/p/s")))).toBe(
      "/Users/a b/.lola/worktrees/p/s",
    );
  });

  it("opens a second dialog naming the worktree instead of flashing the error", async () => {
    Kill.mockRejectedValueOnce(dirty());
    await store.kill("lola-nori-app-nor-332");
    expect(confirm.request?.confirmLabel).toBe("Delete worktree");
    expect(confirm.request?.subject).toContain("/Users/martin/.lola/worktrees/nori-app");
    expect(store.flash?.kind).not.toBe("bad");
  });

  it("accepting it retries with force", async () => {
    Kill.mockRejectedValueOnce(dirty());
    await store.kill("sess-1");
    confirm.accept();
    expect(Kill).toHaveBeenLastCalledWith("sess-1", true, false);
  });

  it("declining leaves the worktree alone", async () => {
    Kill.mockRejectedValueOnce(dirty());
    await store.kill("sess-1");
    confirm.cancel();
    expect(Kill).toHaveBeenCalledTimes(1);
  });

  // Any other failure — and a forced kill that still failed — stays a plain
  // error; re-asking there would loop on something force cannot fix.
  it("flashes other failures and asks nothing", async () => {
    Kill.mockRejectedValueOnce(new Error("RuntimeError: unknown session sess-9"));
    await store.kill("sess-9");
    expect(confirm.request).toBeNull();
    expect(store.flash?.kind).toBe("bad");
  });

  it("flashes the client's sentence and offers no force when the client cannot force a kill", async () => {
    store.noForceKill = "Uncommitted changes. Remove it on your Mac.";
    try {
      Kill.mockRejectedValueOnce(dirty());
      await store.kill("sess-1");
      expect(confirm.request).toBeNull();
      expect(store.flash).toMatchObject({ text: "Uncommitted changes. Remove it on your Mac.", kind: "warn" });
      expect(Kill).toHaveBeenCalledTimes(1);
    } finally {
      store.noForceKill = null;
    }
  });

  it("does not re-ask when force was already set", async () => {
    Kill.mockRejectedValueOnce(dirty());
    await store.kill("sess-1", true);
    expect(confirm.request).toBeNull();
    expect(store.flash?.kind).toBe("bad");
    expect(store.flash).toMatchObject({ text: "sess-1 has uncommitted changes", description: "Commit or discard them, then try again." });
  });

  it("names the issue of the session with uncommitted changes, and leaves other errors verbatim", () => {
    expect(dirtyCheckoutFlash("RuntimeError: worktree has uncommitted changes", "NOR-402")?.text).toBe("NOR-402 has uncommitted changes");
    expect(dirtyCheckoutFlash("RuntimeError: unknown session x", "NOR-402")).toBeNull();
  });
});

// The push loop swallowed per-command errors; the store now holds them so an
// out-of-date daemon can be explained instead of silently blanking a read.
describe("push errors", () => {
  it("pushError surfaces the first non-empty entry and ignores recovered ones", () => {
    store.pushErrors = { sessions: "", projects: 'unknown cmd "projects"' };
    expect(store.pushError).toEqual({ cmd: "projects", msg: 'unknown cmd "projects"' });
  });

  it("pushError is null when every entry is empty", () => {
    store.pushErrors = { sessions: "", projects: "" };
    expect(store.pushError).toBeNull();
  });

  it("dismissPushError clears the set", () => {
    store.pushErrors = { projects: "boom" };
    store.dismissPushError();
    expect(store.pushErrors).toEqual({});
    expect(store.pushError).toBeNull();
  });
});

// The dev toggle is the app's slowest control: the daemon stops the previous
// holder's tabs and reclaims any port still held in the project's worktrees,
// each with its own SIGTERM grace, before it answers. The store owns the
// in-flight flag because the toggle has three triggers (the row's button, the
// context menu, the `D` shortcut) and only one of them is the button.
describe("the dev toggle reports that it is in flight", () => {
  beforeEach(() => {
    store.devPending = {};
  });

  it("marks the session pending while the call travels, and clears it after", async () => {
    let release!: () => void;
    Dev.mockReturnValue(new Promise<void>((r) => (release = r)));

    const call = store.dev("sess-1", true);
    expect(store.devPending["sess-1"]).toBe(true);
    // Only that session: another row's button must not spin.
    expect(store.devPending["sess-2"]).toBeUndefined();

    release();
    await call;
    expect(store.devPending["sess-1"]).toBeUndefined();
  });

  it("clears the flag when the daemon refuses", async () => {
    Dev.mockRejectedValue(new Error("project configures no dev_commands"));
    await store.dev("sess-1", true);
    expect(store.devPending["sess-1"]).toBeUndefined();
    expect(store.flash?.kind).toBe("bad");
  });

  // Activating is a MOVE — it stops another session's dev servers — so a second
  // click while the first is still travelling is never what was meant.
  it("ignores a second toggle while the first is still in flight", async () => {
    let release!: () => void;
    Dev.mockReturnValue(new Promise<void>((r) => (release = r)));

    const first = store.dev("sess-1", true);
    await store.dev("sess-1", false);
    expect(Dev).toHaveBeenCalledTimes(1);

    release();
    await first;
  });
});

describe("agent launch and switch actions", () => {
  it("uses the parent session for the agent tab login check", async () => {
    const { ConfigService } = await import("@bindings/desktop");
    const args = { project: "web", branch: "", location: "agent-tab", parentSession: "old", agent: true, agentKind: "claude" };
    store.sessions = [{ id: "old", sandbox: "" }] as never;
    await store.openManual(args);
    expect(ConfigService.SandboxLoginNeeded).not.toHaveBeenCalled();
    expect(ConfigService.SandboxTabLoginNeeded).not.toHaveBeenCalled();
    expect(OpenManual).toHaveBeenCalledWith(args);
    store.sessions = [{ id: "old", sandbox: "docker" }] as never;
    await store.openManual(args);
    expect(ConfigService.SandboxTabLoginNeeded).toHaveBeenCalledWith("web", "claude");
  });

  it("openManual carries agentKind into the daemon request", async () => {
    await store.openManual({
      project: "acme",
      branch: "feat/login",
      agent: true,
      agentKind: "codex",
    });
    expect(OpenManual).toHaveBeenCalledWith({
      project: "acme",
      branch: "feat/login",
      agent: true,
      agentKind: "codex",
    });
  });

  it("openTicket carries agentKind into the daemon request", async () => {
    await store.openTicket({
      project: "acme",
      identifier: "ENG-10",
      uuid: "uuid-10",
      agentKind: "opencode",
    });
    expect(OpenTicket).toHaveBeenCalledWith({
      project: "acme",
      identifier: "ENG-10",
      uuid: "uuid-10",
      agentKind: "opencode",
    });
  });

  it("openTicket lists the ticket as starting until the daemon answers, and never twice", async () => {
    let answer!: (v: unknown) => void;
    OpenTicket.mockReturnValueOnce(new Promise((r) => (answer = r)));
    const a = { project: "acme", identifier: "ENG-11", uuid: "uuid-11", title: "Ship it" };
    const first = store.openTicket(a);
    expect(store.starting).toEqual([{ project: "acme", issue: "ENG-11", title: "Ship it" }]);
    expect(await store.openTicket(a)).toBeUndefined();
    answer({ sessionID: "sess-11" });
    expect(await first).toEqual({ sessionID: "sess-11" });
    expect(store.starting).toEqual([]);

    OpenTicket.mockRejectedValueOnce(new Error("runtime not ready"));
    expect(await store.openTicket(a)).toBeUndefined();
    expect(store.starting).toEqual([]);
    expect(store.flash?.kind).toBe("bad");
  });

  it("switchAgent invokes DaemonService.SwitchAgent and flashes the returned daemon message", async () => {
    SwitchAgent.mockResolvedValueOnce({
      agent: "codex",
      message: "lola-p1-eng-1: switched claude → codex — worktree and branch kept, briefing at .lola/handoff.md",
    });
    await store.switchAgent("sess-1", "codex");
    expect(SwitchAgent).toHaveBeenCalledWith({ session: "sess-1", agent: "codex" });
    expect(store.flash?.text).toBe(
      "lola-p1-eng-1: switched claude → codex — worktree and branch kept, briefing at .lola/handoff.md",
    );
  });

  it("switchAgent falls back to generated text when the returned message is empty", async () => {
    SwitchAgent.mockResolvedValueOnce({ agent: "codex", message: "" });
    await store.switchAgent("sess-1", "codex");
    expect(SwitchAgent).toHaveBeenCalledWith({ session: "sess-1", agent: "codex" });
    expect(store.flash?.text).toBe("Switched sess-1 to codex");
  });
});

describe("retention while the daemon is down", () => {
  it("is off by default for the phone, and the roster reads what was kept only while down", () => {
    const s = store as unknown as { retained: unknown[]; retainAll: boolean };
    const plain = { id: "p" };
    const withSSH = { id: "s", ssh: { connections: [] } };
    expect(s.retainAll).toBe(false);
    store.alive = false;
    store.sessions = [];
    s.retained = [plain, withSSH];
    expect(store.rosterSessions.map((x) => x.id)).toEqual(["p", "s"]);
    expect(store.sessionById("p")?.id).toBe("p");
    store.alive = true;
    expect(store.rosterSessions).toEqual([]);
    expect(store.sessionById("p")).toBeUndefined();
    s.retained = [];
  });
});
