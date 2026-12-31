import { render, screen, fireEvent, waitFor, within, cleanup } from "@testing-library/svelte";
import { tick } from "svelte";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";

// Mock the bindings (never a live daemon/Linear). vi.hoisted so the fns exist
// when the hoisted vi.mock factories run.
const { suggestPorts, applyPorts, getProject, saveProject, setMemberLabels, scanStackMembers, addStackMembers, removeProject, getSettings, inspectPath, pickFolder, teamsFn, teamMetaFn, renameProject, getWork } = vi.hoisted(
  () => ({
    suggestPorts: vi.fn(),
    applyPorts: vi.fn(),
    getProject: vi.fn(),
    getWork: vi.fn(),
    saveProject: vi.fn(),
    setMemberLabels: vi.fn(),
    scanStackMembers: vi.fn(),
    addStackMembers: vi.fn(),
    renameProject: vi.fn(),
    removeProject: vi.fn(),
    getSettings: vi.fn(),
    inspectPath: vi.fn(),
    pickFolder: vi.fn(),
    teamsFn: vi.fn(),
    teamMetaFn: vi.fn(),
  }),
);

vi.mock("@bindings/desktop", () => ({
  ProjectGitService: { SuggestPortSetup: suggestPorts, ApplyPortSetup: applyPorts },
  ConfigService: {
    GetProject: (...a: unknown[]) => getProject(...a),
    SaveProject: (...a: unknown[]) => saveProject(...a),
    SetStackMemberLabels: (...a: unknown[]) => setMemberLabels(...a),
    ScanStackMembers: (...a: unknown[]) => scanStackMembers(...a),
    AddStackMembersFromFolder: (...a: unknown[]) => addStackMembers(...a),
    RemoveProject: (...a: unknown[]) => removeProject(...a),
    GetSettings: () => getSettings(),
    InspectPath: (...a: unknown[]) => inspectPath(...a),
    PickFolder: (...a: unknown[]) => pickFolder(...a),
    SandboxImageDefault: () => Promise.resolve("ghcr.io/sushidev-team/lola-sandbox:edge"),
    SandboxStatus: () => Promise.resolve({ tokenStored: true, claudeSource: "" }),
  },
  LinearService: {
    Teams: (...a: unknown[]) => teamsFn(...a),
    TeamMeta: (...a: unknown[]) => teamMetaFn(...a),
  },
  DaemonService: {
    Work: getWork,
    RenameProject: (...a: unknown[]) => renameProject(...a),
  },
}));

// The store imports the Wails runtime at module load; stub it under jsdom.
vi.mock("@wailsio/runtime", () => ({
  Events: { On: () => {}, Emit: () => {} },
  Call: {},
  Create: {},
  CancellablePromise: class {},
}));

import ProjectForm from "./ProjectForm.svelte";
import { nav } from "$lib/nav.svelte";
import { store } from "$lib/store.svelte";
import { work } from "$lib/work.svelte";
import { confirm } from "$lib/confirm.svelte";
import { PICKUP_FIELDS } from "$lib/settingsFields";

// A project that overrides post-create/env/blocked-label but inherits
// symlinks/match-labels/match-mode from [defaults] — so one form exercises both
// sides of the inherit chip.
function sampleDto() {
  return {
    name: "acme",
    autoPRComments: true,
    label: "",
    path: "/Users/me/code/acme",
    repo: "acme/acme",
    defaultBranch: "main",
    branchPrefix: "acme/",
    agent: "claude",
    execution: { goalMode: false, sandbox: "", image: "" },
    symlinks: ["inherited-link"],
    postCreate: ["npm ci"],
    env: ["KEY=own"],

    enabled: true,
    teamId: "team-uuid-1",
    projectId: "proj-1",
    cycleMode: "active",
    cycleId: "",
    stateIds: ["state-1"],
    matchLabels: ["lab-default"],
    matchMode: "all",
    assigneeMode: "user",
    assigneeUserId: "user-1",
    concurrencyCap: 3,
    dedupMode: "label",
    onSentSetLabel: "",

    onSpawnStateId: "state-2",
    onPrStateId: "",
    onMergedStateId: "",
    blockedLabelId: "lab-1",
    commentOnSpawn: false,
    commentOnPr: false,
    commentOnMerged: false,
    commentOnBlocked: false,
    prRequiresChecks: true,
    requirePlan: false,

    inherits: {
      autoPRComments: true,
      symlinks: true,
      postCreate: false,
      env: false,
      matchLabels: true,
      matchMode: true,
      onSentSetLabel: true,
      blockedLabelId: false,
      dedupMode: false,
      prioritySort: true,
      requirePlan: true,
    },
    isNew: false,
  };
}

// [defaults] — what a "revert to inherit" must refill the control with.
function settingsDto() {
  return {
    autoPRComments: true,
    symlinks: ["inherited-link"],
    postCreate: ["make setup", "make build"],
    env: ["SHARED=1"],
    matchLabels: ["lab-default"],
    matchMode: "any",
    onSentSetLabel: "lab-sent",
    blockedLabelId: "lab-blocked",
    dedupMode: "seen",
    prioritySort: ["priority"],
    branchPrefix: "lola/",
    defaultsTeamId: "team-uuid-1",
  };
}

const meta = {
  projects: [{ id: "proj-1", label: "Platform" }],
  cycles: [],
  activeCycleId: "",
  states: [
    { id: "state-1", label: "Todo" },
    { id: "state-2", label: "Doing" },
  ],
  labels: [
    { id: "lab-1", label: "bug" },
    { id: "lab-default", label: "agent" },
  ],
  members: [{ id: "user-1", label: "Ada" }],
};

/** One InspectPath answer; overrides express "this checkout, but …". */
function pathInfo(over: Record<string, unknown> = {}) {
  return {
    path: "",
    isRepo: false,
    repo: "",
    defaultBranch: "",
    branches: [],
    suggestedLabel: "",
    suggestedId: "",
    ...over,
  };
}

/** The grid row that owns a control, so a chip can be found next to its label. */
function rowOf(control: HTMLElement): HTMLElement {
  return control.closest("div.grid") as HTMLElement;
}

describe("ProjectForm", () => {
  beforeEach(() => {
    cleanup();
    work.reset();
    getWork.mockReset().mockResolvedValue(JSON.stringify({version: 1, managers: [
      { id: "lola", name: "Lola", all: true },
      { id: "ops", name: "Operations", projects: ["acme"] },
      { id: "hold", name: "Paused", paused: true, all: true },
      { id: "other", name: "Excluded", all: true, exclude: ["acme"] },
      { id: "legacy", name: "Legacy", projects: ["archive"] },
    ] }));
    suggestPorts.mockReset();
    applyPorts.mockReset();
    getProject.mockReset().mockResolvedValue(sampleDto());
    saveProject.mockReset().mockResolvedValue(undefined);
    setMemberLabels.mockReset().mockResolvedValue(undefined);
    scanStackMembers.mockReset().mockResolvedValue({ apps: [] });
    addStackMembers.mockReset().mockResolvedValue(undefined);
    renameProject.mockReset().mockResolvedValue({ from: "", to: "", blockers: [] });
    removeProject.mockReset().mockResolvedValue(undefined);
    getSettings.mockReset().mockResolvedValue(settingsDto());
    inspectPath.mockReset().mockResolvedValue(pathInfo());
    // The folder chooser is only auto-opened for a NEW project; "" is a cancel.
    pickFolder.mockReset().mockResolvedValue("");
    teamsFn.mockReset().mockResolvedValue([
      { id: "team-uuid-1", key: "ENG", name: "Engineering" },
      { id: "team-uuid-2", key: "OPS", name: "Operations" },
    ]);
    teamMetaFn.mockReset().mockResolvedValue(meta);
    confirm.cancel(); // the confirm store is a singleton — clear it between tests
    nav.overlayProject = "acme";
    nav.overlayTab = "";
  });

  it("saves explicit PR comment automation off and restores inheritance", async () => {
    render(ProjectForm);
    const select = await screen.findByLabelText("Automatically address PR comments");
    expect(select).toHaveValue("inherit");
    await fireEvent.change(select, { target: { value: "off" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saveProject).toHaveBeenCalled());
    expect(saveProject.mock.calls[0][0]).toMatchObject({autoPRComments: false, inherits: {autoPRComments: false}});
    cleanup();
    getProject.mockResolvedValue({...sampleDto(), autoPRComments: false, inherits: {...sampleDto().inherits, autoPRComments: false}});
    render(ProjectForm);
    await fireEvent.change(await screen.findByLabelText("Automatically address PR comments"), { target: { value: "inherit" } });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(2));
    expect(saveProject.mock.calls[1][0]).toMatchObject({autoPRComments: true, inherits: {autoPRComments: true}});
  });

  it("opts a project into team chores and saves hub_chores", async () => {
    render(ProjectForm);
    const box = await screen.findByRole("checkbox", { name: "Team chores" });
    expect(box).toBeEnabled();
    expect(screen.getByText("Accept security and dependency tasks from the team hub.")).toBeInTheDocument();
    await fireEvent.click(box);
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saveProject).toHaveBeenCalled());
    expect(saveProject.mock.calls[0][0]).toMatchObject({ hubChores: true });
  });

  it.each(['Use ticket prefixes.\nKeep bodies short.', ''])('saves project commit instructions or clears the override: %j', async instructions => {
    getProject.mockResolvedValue({...sampleDto(),commitInstructions:'Previous project instructions'});
    render(ProjectForm);
    const field = await screen.findByLabelText('Commit instructions');
    expect(field).toHaveValue('Previous project instructions');
    await fireEvent.input(field, {target:{value:instructions}});
    await fireEvent.click(screen.getByRole('button', {name:'Save'}));
    await waitFor(() => expect(saveProject).toHaveBeenCalledWith(expect.objectContaining({commitInstructions:instructions})));
  });

  it("disables team chores with the reason when the project has no repo", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), repo: "" });
    render(ProjectForm);
    expect(await screen.findByRole("checkbox", { name: "Team chores" })).toBeDisabled();
    expect(screen.getByText("Set a GitHub repository to enable team chores.")).toBeInTheDocument();
  });

  it("disables team chores on a stack", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", stack: "", labels: [], path: "", repo: "" });
    render(ProjectForm);
    expect(await screen.findByRole("checkbox", { name: "Team chores" })).toBeDisabled();
    expect(screen.getByText(/A stack has no repository of its own/)).toBeInTheDocument();
  });

  it("keeps repository fields and filters separate from their operating controls", async () => {
    render(ProjectForm);
    const panel = await screen.findByRole("complementary", { name: "Agent and team" });
    expect(within(panel).getByLabelText("Agent")).toBeVisible();
    expect(within(panel).queryByLabelText("Path")).toBeNull();

    await fireEvent.click(screen.getByRole("tab", { name: "Worktree setup" }));
    const testing = screen.getByRole("complementary", { name: "Local testing" });
    expect(within(testing).getByLabelText("Dev commands")).toBeVisible();
    expect(within(testing).queryByLabelText("Post-create")).toBeNull();

    await fireEvent.click(screen.getByRole("tab", { name: "Execution" }));
    expect(screen.getByLabelText("Concurrency")).toBeVisible();
    await fireEvent.click(screen.getByRole("tab", { name: "Issue pickup" }));
    const pickup = screen.getByRole("complementary", { name: "Automatic pickup" });
    expect(within(pickup).queryByLabelText("Concurrency")).toBeNull();
    expect(within(pickup).getByLabelText("Require plan")).toBeVisible();
    expect(within(pickup).queryByLabelText("Team")).toBeNull();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });

  describe("Work & managers", () => {
    const routing = "Manager for new Linear matches";
    const direct = "Direct start label";
    const workPage = () => screen.getByRole("tab", { name: "Work & managers" });
    afterEach(() => vi.restoreAllMocks());

    it("lists scoped managers, offers active ones for routing and saves the direct-start exception", async () => {
      render(ProjectForm);
      await fireEvent.click(await screen.findByRole("button", { name: "Manager rules" }));
      expect(screen.getByRole("heading", { name: "Work & managers" })).toHaveFocus();
      expect(workPage()).toHaveAttribute("aria-selected", "true");
      await screen.findByRole("button", { name: "Ticket rules for Operations" });
      expect(screen.queryByRole("button", { name: "Ticket rules for Excluded" })).toBeNull();
      const field = within(screen.getByRole("complementary", {name: "Linear routing"})).getByLabelText(routing);
      expect(field).toHaveValue("");
      expect(within(field).getAllByRole("option").map(o => o.textContent)).toEqual(["Start sessions directly", "Lola", "Operations"]);
      expect(screen.queryByLabelText(direct)).toBeNull();
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
      await fireEvent.change(field, { target: { value: "ops" } });
      const label = screen.getByLabelText(direct);
      expect(label).toHaveValue("");
      expect(within(label).getByRole("option", {name: "bug"})).toHaveValue("lab-1");
      await fireEvent.change(label, { target: { value: "lab-1" } });
      await fireEvent.click(screen.getByRole("button", { name: "Issue pickup" }));
      expect(screen.getByText(/New matches go to Operations/)).toBeVisible();
      expect(screen.getByRole("checkbox", { name: "Enabled" })).toBeChecked();
      await fireEvent.click(screen.getByRole("button", { name: "Save" }));
      expect(saveProject.mock.calls[0][0]).toMatchObject({ workManager: "ops", workAutoLabel: "lab-1", enabled: true });
    });

    it("keeps the existing manager and unknown label if a manager loses access", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), workManager: "other", workAutoLabel: "lab-removed" });
      nav.overlayTab = "work";
      render(ProjectForm);
      expect(await screen.findByText(/Excluded is unavailable/)).toBeVisible();
      expect(screen.getByLabelText(routing)).toHaveValue("other");
      expect(screen.getByLabelText(direct)).toHaveValue("lab-removed");
      expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
      await fireEvent.click(screen.getByRole("tab", { name: "General" }));
      await fireEvent.input(screen.getByLabelText("Label"), { target: { value: "Acme Web" } });
      await fireEvent.click(screen.getByRole("button", { name: "Save" }));
      expect(saveProject.mock.calls[0][0]).toMatchObject({ workManager: "other", workAutoLabel: "lab-removed" });
    });

    it("preserves a legacy project ID when saving a manager and a pasted label ID", async () => {
      nav.overlayProject = "Okane";
      nav.overlayTab = "work";
      getProject.mockResolvedValue({ ...sampleDto(), name: "Okane" });
      teamMetaFn.mockRejectedValue(new Error("metadata offline"));
      render(ProjectForm);
      await screen.findByRole("button", { name: "Ticket rules for Lola" });
      await fireEvent.change(screen.getByLabelText(routing), { target: { value: "lola" } });
      await fireEvent.input(screen.getByLabelText(direct), { target: { value: "  pasted-id " } });
      await fireEvent.click(screen.getByRole("button", { name: "Save" }));
      expect(renameProject).not.toHaveBeenCalled();
      expect(saveProject.mock.calls[0][0]).toMatchObject({name: "Okane", workManager: "lola", workAutoLabel: "pasted-id"});
    });

    it("clears the bypass when explicitly switching back to normal pickup, even if Work is offline", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), workManager: "gone", workAutoLabel: "lab-1" });
      getWork.mockRejectedValue(new Error("offline"));
      nav.overlayTab = "work";
      render(ProjectForm);
      await screen.findByText(/Can’t reach Work/);
      expect(screen.getByLabelText(routing)).toHaveValue("gone");
      await fireEvent.change(screen.getByLabelText(routing), { target: { value: "" } });
      expect(screen.queryByLabelText(direct)).toBeNull();
      expect(screen.getByText(/All new matches can start/)).toBeVisible();
      await fireEvent.click(screen.getByRole("button", { name: "Save" }));
      expect(saveProject.mock.calls[0][0]).toMatchObject({ workManager: "", workAutoLabel: "" });
    });

    it("accepts a label ID offline, then removes the exception when the Linear team changes", async () => {
      teamMetaFn.mockRejectedValue(new Error("metadata offline"));
      getProject.mockResolvedValue({ ...sampleDto(), workManager: "ops", enabled: false });
      nav.overlayTab = "work";
      render(ProjectForm);
      await fireEvent.input(await screen.findByLabelText(direct), { target: { value: "  pasted-id  " } });
      await fireEvent.click(screen.getByRole("button", { name: "Issue pickup" }));
      await fireEvent.change(screen.getByLabelText("Team"), { target: { value: "team-uuid-2" } });
      await fireEvent.click(workPage());
      expect(screen.getByLabelText(direct)).toHaveValue("");
      await fireEvent.click(screen.getByRole("button", { name: "Save" }));
      expect(saveProject.mock.calls[0][0]).toMatchObject({ workManager: "ops", workAutoLabel: "", enabled: false });
    });

    it("guards a rules link and opens the saved project only after discarding a rename", async () => {
      const open = vi.spyOn(work, "openRules").mockImplementation(() => {});
      const close = vi.spyOn(nav, "closeOverlay");
      render(ProjectForm);
      await fireEvent.input(await screen.findByLabelText("ID"), { target: {value: "unsaved"} });
      await fireEvent.click(workPage());
      const rules = await screen.findByRole("button", { name: "Ticket rules for Operations" });
      await fireEvent.click(rules);
      expect(confirm.request?.title).toBe("Discard changes?");
      confirm.cancel();
      expect(open).not.toHaveBeenCalled();
      expect(close).not.toHaveBeenCalled();
      await fireEvent.click(rules);
      confirm.accept();
      await tick();
      expect(close).toHaveBeenCalledBefore(open);
      expect(open).toHaveBeenCalledWith("ops", "acme");
      expect(saveProject).not.toHaveBeenCalled();
    });

    it("offers setup from an existing local project without enabling Linear", async () => {
      getWork.mockResolvedValue(JSON.stringify({version: 1}));
      getProject.mockResolvedValue({ ...sampleDto(), linearDisabled: true });
      const open = vi.spyOn(work, "openRules").mockImplementation(() => {});
      nav.overlayTab = "work";
      render(ProjectForm);
      await fireEvent.click(await screen.findByRole("button", { name: "Set up Lola" }));
      await tick();
      expect(open).toHaveBeenCalledWith("", "acme");
      expect(confirm.request).toBeNull();
      expect(teamsFn).not.toHaveBeenCalled();
      expect(teamMetaFn).not.toHaveBeenCalled();
    });

    it.each([{kind: "stack", stack: ""}, {kind: "", stack: "nori"}])("hides routing for stacks and members %o", async role => {
      getProject.mockResolvedValue({ ...sampleDto(), ...role });
      nav.overlayTab = "work";
      render(ProjectForm);
      await screen.findByRole("region", { name: "Work managers" });
      expect(screen.queryByLabelText(routing)).toBeNull();
    });

    it("leaves manager settings out of first-time setup until the project exists", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), isNew: true });
      nav.overlayTab = "work";
      render(ProjectForm);
      await screen.findByLabelText("Path");
      expect(screen.queryByRole("tab", { name: "Work & managers" })).toBeNull();
      expect(getWork).not.toHaveBeenCalled();
    });
  });

  it("loads the whole project and opens on the Repo tab", async () => {
    render(ProjectForm);
    expect(getProject).toHaveBeenCalledWith("acme");
    expect(await screen.findByLabelText("Path")).toHaveValue("/Users/me/code/acme");
    expect(screen.getByText("Project: acme")).toBeInTheDocument();
    expect(screen.queryByLabelText("Branch prefix")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("tab", { name: "Worktree setup" }));
    expect(screen.getByLabelText("Custom Branch prefix")).toHaveValue("acme/");
    // Every tab of the merged overlay is reachable.
    for (const t of ["General", "Worktree setup", "Issue pickup", "Linear updates"]) {
      expect(screen.getByRole("tab", { name: t })).toBeInTheDocument();
    }
    // The stack-only tabs are not offered to a plain project.
    expect(screen.queryByRole("tab", { name: "Members" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Stack" })).not.toBeInTheDocument();
  });

  it("requires Docker before enabling goals and saves availability separately", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Execution" }));
    const toggle = screen.getByRole("checkbox", { name: "Make autonomous goals available" });
    expect(toggle).toBeDisabled();
    await fireEvent.change(screen.getByLabelText("Run agents in"), { target: { value: "docker" } });
    expect(toggle).toBeEnabled();
    await fireEvent.click(toggle);
    await fireEvent.input(screen.getByLabelText("Container image"), { target: { value: "toolchain:stable" } });
    expect(screen.getByText(/Each goal still needs a reviewed plan/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0].execution).toEqual({ goalMode: true, sandbox: "docker", image: "toolchain:stable" });
  });

  it("shows the default sandbox image as the image placeholder", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Execution" }));
    await fireEvent.change(screen.getByLabelText("Run agents in"), { target: { value: "docker" } });
    await waitFor(() =>
      expect(screen.getByLabelText("Container image")).toHaveAttribute("placeholder", "ghcr.io/sushidev-team/lola-sandbox:edge"),
    );
    expect(screen.queryByText(/lola_bin/)).not.toBeInTheDocument();
  });

  it("guides a project without Linear placement to Issue pickup", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), projectId: "", execution: { goalMode: false, sandbox: "docker", image: "" } });
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Execution" }));
    expect(screen.getByRole("checkbox", { name: "Make autonomous goals available" })).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Choose Linear project" }));
    expect(screen.getByRole("tab", { name: "Issue pickup" })).toHaveAttribute("aria-selected", "true");
  });

  it("retains rejected settings and allows goal mode to be turned off", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), execution: { goalMode: true, sandbox: "docker", image: "toolchain:stable" } });
    saveProject.mockRejectedValue(new Error("goal_mode requires sandbox = docker"));
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Execution" }));
    await fireEvent.change(screen.getByLabelText("Run agents in"), { target: { value: "none" } });
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    expect(await screen.findByText(/goal_mode requires sandbox = docker/)).toBeInTheDocument();
    const toggle = screen.getByRole("checkbox", { name: "Make autonomous goals available" });
    expect(toggle).toBeChecked();
    expect(toggle).toBeEnabled();
    expect(screen.getByLabelText("Run agents in")).toHaveValue("none");
    await fireEvent.click(toggle);
    expect(toggle).not.toBeChecked();
  });

  it("hides execution settings on stack members", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), stack: "nori", labels: [] });
    render(ProjectForm);
    await screen.findByLabelText("Path");
    expect(screen.queryByRole("tab", { name: "Execution" })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0].execution).toEqual(sampleDto().execution);
  });

  it("saves explicit defaults for agent and concurrency", async () => {
    render(ProjectForm);
    await fireEvent.change(await screen.findByLabelText("Agent"), { target: { value: "" } });
    await fireEvent.click(screen.getByRole("tab", { name: "Execution" }));
    await fireEvent.change(screen.getByLabelText("Concurrency"), { target: { value: "default" } });
    expect(screen.queryByLabelText("Concurrency cap")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0]).toMatchObject({ agent: "", concurrencyCap: 0 });
  });

  it("keeps a custom limit editable while cleared and rejects invalid limits", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Execution" }));
    const cap = screen.getByLabelText("Concurrency cap");
    for (const value of ["", "0", "1.5"]) {
      await fireEvent.input(cap, { target: { value } });
      expect(screen.getByLabelText("Concurrency cap")).toBe(cap);
      expect(screen.getByRole("button", { name: /^save$/i })).toBeDisabled();
    }
    await fireEvent.click(screen.getByRole("tab", { name: "General" }));
    await fireEvent.click(screen.getByRole("button", { name: "Edit limit" }));
    expect(screen.getByLabelText("Concurrency cap")).toHaveValue(1.5);
    await fireEvent.input(screen.getByLabelText("Concurrency cap"), { target: { value: "7" } });
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0].concurrencyCap).toBe(7);
  });

  it("keeps old label links working and shows labels beside the team filter", async () => {
    nav.overlayTab = "labels";
    render(ProjectForm);
    expect(await screen.findByRole("tab", { name: "Issue pickup" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByLabelText("Team")).toBeInTheDocument();
    expect(screen.getByText("Match labels")).toBeInTheDocument();
  });

  it("honours a deep link to a tab (nav.overlayTab)", async () => {
    nav.overlayTab = "filter";
    render(ProjectForm);
    expect(await screen.findByRole("tab", { name: "Issue pickup" })).toHaveAttribute("aria-selected", "true");
  });

  it.each(["agent/agent-ready", "*/agent-ready"])("shows inherited label reference %s without changing its saved form", async (ref) => {
    getProject.mockResolvedValue({ ...sampleDto(), matchLabels: [ref], onSentSetLabel: "agent/agent-working" });
    teamMetaFn.mockResolvedValue({ ...meta, labels: [
      { id: "ready-id", label: "agent / agent-ready · workspace" },
      { id: "working-id", label: "agent / agent-working" },
    ] });
    nav.overlayTab = "labels";
    render(ProjectForm);
    expect(await screen.findByRole("checkbox", { name: "agent / agent-ready · workspace" })).toBeChecked();
    expect(screen.queryByText(/no longer in Linear/)).not.toBeInTheDocument();
    expect(screen.getByLabelText(PICKUP_FIELDS.onSentSetLabel)).toHaveValue("working-id");

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0]).toMatchObject({
      matchLabels: [ref], onSentSetLabel: "agent/agent-working",
      inherits: { matchLabels: true, onSentSetLabel: true },
    });
  });

  it("promotes an inherited name to an explicit selection when its checkbox changes", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), matchLabels: ["agent/agent-ready"] });
    teamMetaFn.mockResolvedValue({ ...meta, labels: [
      { id: "ready-id", label: "agent / agent-ready" },
      { id: "bug-id", label: "Bug" },
    ] });
    nav.overlayTab = "labels";
    render(ProjectForm);
    const ready = await screen.findByRole("checkbox", { name: "agent / agent-ready" });
    await fireEvent.click(screen.getByRole("checkbox", { name: "Bug" }));
    await fireEvent.click(ready);
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0]).toMatchObject({ matchLabels: ["bug-id"], inherits: { matchLabels: false } });
  });

  it("loads team metadata and renders workflow states as checkboxes, pre-checked from the DTO", async () => {
    render(ProjectForm);
    await waitFor(() => expect(teamMetaFn).toHaveBeenCalledWith("team-uuid-1", false));
    await fireEvent.click(screen.getByRole("tab", { name: "Issue pickup" }));

    const todo = (await screen.findByRole("checkbox", { name: "Todo" })) as HTMLInputElement;
    const doing = screen.getByRole("checkbox", { name: "Doing" }) as HTMLInputElement;
    expect(todo.checked).toBe(true); // state-1 is in dto.stateIds
    expect(doing.checked).toBe(false);
  });

  it("toggling a state and saving sends the cleaned DTO via SaveProject", async () => {
    render(ProjectForm);
    await screen.findByRole("tab", { name: "General" }); // the form is loaded
    await fireEvent.click(screen.getByRole("tab", { name: "Issue pickup" }));

    const doing = (await screen.findByRole("checkbox", { name: "Doing" })) as HTMLInputElement;
    await fireEvent.click(doing); // add state-2

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;
    expect([...arg.stateIds].sort()).toEqual(["state-1", "state-2"]);
    expect(arg.concurrencyCap).toBe(3);
    expect(arg.prRequiresChecks).toBe(true);
    // Repo-tab fields ride along — it is one project, one save.
    expect(arg.path).toBe("/Users/me/code/acme");
    // prioritySort has no control; its inherit bit is passed through untouched.
    expect(arg.inherits.prioritySort).toBe(true);
  });

  it("falls back to raw inputs when Linear metadata is unavailable", async () => {
    teamsFn.mockRejectedValueOnce(new Error("no api key"));
    teamMetaFn.mockRejectedValueOnce(new Error("no api key"));
    render(ProjectForm);
    await screen.findByRole("tab", { name: "General" }); // the form is loaded
    await fireEvent.click(screen.getByRole("tab", { name: "Issue pickup" }));

    // With no team list the team field is a raw text input holding the UUID.
    await waitFor(() => expect(screen.getByLabelText("Team")).toHaveValue("team-uuid-1"));
  });

  it("clears the team-scoped IDs when the team changes, but leaves inherited ones alone", async () => {
    render(ProjectForm);
    await screen.findByRole("tab", { name: "General" }); // the form is loaded
    await fireEvent.click(screen.getByRole("tab", { name: "Issue pickup" }));

    const team = await screen.findByLabelText("Team");
    await fireEvent.change(team, { target: { value: "team-uuid-2" } });
    await waitFor(() => expect(teamMetaFn).toHaveBeenCalledWith("team-uuid-2", false));

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;

    expect(arg.teamId).toBe("team-uuid-2");
    // A UUID from the old team matches nothing, so every dependent ID is dropped.
    expect(arg.projectId).toBe("");
    expect(arg.stateIds).toEqual([]);
    expect(arg.assigneeUserId).toBe("");
    expect(arg.onSpawnStateId).toBe("");
    expect(arg.blockedLabelId).toBe(""); // overridden here → cleared
    // …except keys whose value belongs to [defaults], not this project.
    expect(arg.matchLabels).toEqual(["lab-default"]);
    expect(arg.inherits.matchLabels).toBe(true);
  });

  it("marks an inherited field and offers an explicit customization action", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const symlinks = await screen.findByLabelText("Symlinks");
    expect(symlinks.className).toContain("border-dashed");
    expect(within(rowOf(symlinks)).getByRole("button", { name: /^Customize / })).toBeInTheDocument();

    // An overridden neighbour on the same tab chips the other way.
    const postCreate = screen.getByLabelText("Post-create");
    expect(postCreate.className).not.toContain("border-dashed");
    expect(within(rowOf(postCreate)).getByRole("button", { name: /^Use default for / })).toBeInTheDocument();
  });

  it("inserts a variable from the field's menu at the caret", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const dev = (await screen.findByLabelText("Dev commands")) as HTMLTextAreaElement;
    await fireEvent.input(dev, { target: { value: "serve --port=" } });
    await fireEvent.focus(dev);
    dev.setSelectionRange(dev.value.length, dev.value.length);

    await fireEvent.click(screen.getByRole("button", { name: "Insert variable into Dev commands" }));
    const menu = screen.getByRole("menu", { name: "Variables for Dev commands" });
    await fireEvent.input(screen.getByLabelText("Search variables for Dev commands"), { target: { value: "port" } });
    expect(within(menu).queryByRole("menuitem", { name: /LOLA_DB_NAME/ })).not.toBeInTheDocument();
    await fireEvent.click(within(menu).getByRole("menuitem", { name: /\$LOLA_PORT$/ }));

    expect(dev).toHaveValue("serve --port=$LOLA_PORT");
    expect(screen.queryByRole("menu", { name: "Variables for Dev commands" })).not.toBeInTheDocument();
    // Env offers the same port names alongside its session metadata.
    await fireEvent.click(screen.getByRole("button", { name: "Insert variable into Env" }));
    expect(screen.getByRole("menuitem", { name: /\$LOLA_PORT$/ })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: /\{\{\.DBName\}\}/ })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Insert variable into Symlinks" })).not.toBeInTheDocument();
  });

  it("edits dev_commands as a plain per-project list — no inherit chip", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const dev = await screen.findByLabelText("Dev commands");
    // dev_commands has no [defaults] counterpart on purpose, so the row carries
    // neither the ghost nor an Inherited/Override chip.
    expect(dev.className).not.toContain("border-dashed");
    expect(within(rowOf(dev)).queryByRole("button", { name: /^Customize / })).not.toBeInTheDocument();
    expect(within(rowOf(dev)).queryByRole("button", { name: /^Use default for / })).not.toBeInTheDocument();

    await fireEvent.input(dev, { target: { value: "composer dev\nnpm run dev" } });
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls.at(-1)![0];
    expect(arg.devCommands).toEqual(["composer dev", "npm run dev"]);
  });

  it("edits the port lease and the pre_remove hook", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    // Ports per session only means something once there is a range to lease from.
    expect(screen.queryByLabelText("Ports per session")).not.toBeInTheDocument();
    await fireEvent.input(await screen.findByLabelText("Port range"), { target: { value: " 4100-4199 " } });
    await fireEvent.input(await screen.findByLabelText("Ports per session"), { target: { value: "2" } });
    await fireEvent.input(screen.getByLabelText("Pre-remove"), { target: { value: 'dropdb "$LOLA_DB_NAME"\n' } });
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls.at(-1)![0];
    expect(arg.portRange).toBe("4100-4199");
    expect(arg.portsPerSession).toBe(2);
    expect(arg.preRemove).toEqual(['dropdb "$LOLA_DB_NAME"']);
  });

  it("shows a STACK without any repository field, and its members", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", stack: "", labels: [], path: "", repo: "", matchMode: "any", matchLabels: ["lab-default"] });
    store.projects = [
      { name: "web", stack: "nori", labels: ["bug"] },
      { name: "api", stack: "nori", labels: [] },
      { name: "other" },
    ] as unknown as typeof store.projects;
    render(ProjectForm);
    expect(await screen.findByText("Stack: nori")).toBeInTheDocument();
    expect(screen.queryByLabelText("Path")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Repo")).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Worktree setup" })).not.toBeInTheDocument();
    // The stack owns the branch name every member's worktree shares.
    expect(screen.getByLabelText("Custom Branch prefix")).toHaveValue("acme/");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    const list = screen.getByRole("list", { name: "Members" });
    expect(within(list).getByText("web")).toBeInTheDocument();
    expect(within(list).getByText("every issue")).toBeInTheDocument();
    expect(within(list).queryByText("other")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add parent folder…" })).toBeInTheDocument();
    // A member label outside the stack's Match labels is the normal setup
    // (pickup decides the issue, the label the app), so nothing warns.
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("tab", { name: "Linear updates" }));
    expect(screen.getByLabelText("PR requires checks")).toBeInTheDocument();
    store.projects = [];
  });

  it("rescans members, excludes existing members and saves only selected additions", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", path: "", repo: "" });
    store.projects = [{ name: "api", stack: "nori", labels: [] }] as unknown as typeof store.projects;
    const web = { path: "/src/web", label: "Web", repo: "acme/web", project: "", blocked: "", defaultBranch: "main" };
    const mobile = { ...web, path: "/src/mobile", label: "Mobile" };
    scanStackMembers.mockResolvedValue({ apps: [web, mobile, { ...web, path: "/src/api", project: "api" }, { ...web, path: "/src/other", label: "Other", blocked: "already in stack Other" }] });
    addStackMembers.mockResolvedValue(undefined);
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    expect(screen.queryByText(/The repositories this stack's sessions span/)).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Rescan folders" }));
    await screen.findByRole("checkbox", { name: "Include Web" });
    expect(scanStackMembers).toHaveBeenCalledWith("nori", "");
    expect(pickFolder).not.toHaveBeenCalled();
    expect(screen.queryByRole("checkbox", { name: "Include api" })).not.toBeInTheDocument();
    expect(screen.getByRole("checkbox", { name: "Include Other" })).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Deselect all repositories" }));
    expect(screen.getByRole("checkbox", { name: "Include Web" })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: "Include Mobile" })).not.toBeChecked();
    expect(screen.getByRole("button", { name: "Deselect all repositories" })).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Select all repositories" }));
    expect(screen.getByRole("checkbox", { name: "Include Web" })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "Include Mobile" })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "Include Other" })).not.toBeChecked();
    expect(screen.getByRole("button", { name: "Select all repositories" })).toBeDisabled();
    await fireEvent.click(screen.getByRole("checkbox", { name: "Include Mobile" }));
    expect(addStackMembers).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole("tab", { name: "General" }));
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    expect(screen.getByRole("checkbox", { name: "Include Mobile" })).not.toBeChecked();
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(addStackMembers).toHaveBeenCalledWith("nori", [web]));
  });

  it("adds selected repositories immediately without saving other edits or closing", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", path: "", repo: "" });
    store.projects = [{ name: "api", stack: "nori", labels: [] }] as unknown as typeof store.projects;
    const web = { path: "/src/web", label: "Web", project: "", blocked: "", repo: "acme/web", defaultBranch: "main" };
    scanStackMembers.mockResolvedValue({ apps: [web, { ...web, path: "/src/mobile", label: "Mobile" }] });
    const refresh = vi.spyOn(store, "refresh").mockImplementation(async () => {
      store.projects = [...store.projects, { name: "web", label: "Web", stack: "nori", labels: [] }] as unknown as typeof store.projects;
    });
    try {
      render(ProjectForm);
      await screen.findByText("Stack: nori");
      await fireEvent.input(screen.getByLabelText("Label"), { target: { value: "Nori edited" } });
      await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
      await fireEvent.click(screen.getByRole("button", { name: "Rescan folders" }));
      await screen.findByRole("checkbox", { name: "Include Mobile" });
      await fireEvent.click(screen.getByRole("checkbox", { name: "Include Mobile" }));
      await fireEvent.click(screen.getByRole("button", { name: "Add selected" }));
      await screen.findByText("Added 1 repository.");
      expect(addStackMembers).toHaveBeenCalledWith("nori", [web]);
      expect(saveProject).not.toHaveBeenCalled();
      expect(setMemberLabels).not.toHaveBeenCalled();
      expect(nav.overlayProject).toBe("acme");
      expect(within(screen.getByRole("list", { name: "Members" })).getByText("Web")).toBeInTheDocument();
      expect(screen.queryByRole("checkbox", { name: "Include Web" })).not.toBeInTheDocument();
      expect(screen.getByRole("checkbox", { name: "Include Mobile" })).not.toBeChecked();
      expect(screen.getByRole("button", { name: "Add selected" })).toBeDisabled();
      await fireEvent.click(screen.getByRole("tab", { name: "General" }));
      expect(screen.getByLabelText("Label")).toHaveValue("Nori edited");
      await fireEvent.click(screen.getByRole("button", { name: "Save" }));
      await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
      expect(addStackMembers).toHaveBeenCalledTimes(1);
    } finally { refresh.mockRestore(); }
  });

  it("scans another parent folder and keeps additions unsaved on cancel", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", path: "", repo: "" });
    store.projects = [];
    pickFolder.mockResolvedValue("/src/new");
    scanStackMembers.mockResolvedValue({ apps: [{ path: "/src/new/web", label: "Web", blocked: "" }] });
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    expect(screen.getByRole("button", { name: "Rescan folders" })).toBeDisabled();
    await fireEvent.click(screen.getByRole("button", { name: "Add parent folder…" }));
    await screen.findByRole("checkbox", { name: "Include Web" });
    expect(scanStackMembers).toHaveBeenCalledWith("nori", "/src/new");
    await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(confirm.request?.title).toBe("Discard changes?");
    expect(addStackMembers).not.toHaveBeenCalled();
  });

  it("reports an empty scan and keeps scan failures recoverable", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", path: "", repo: "" });
    store.projects = [{ name: "api", stack: "nori" }] as unknown as typeof store.projects;
    scanStackMembers.mockResolvedValueOnce({ apps: [] }).mockRejectedValueOnce(new Error("Folder unavailable"));
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    await fireEvent.click(screen.getByRole("button", { name: "Rescan folders" }));
    expect(await screen.findByText("No new repositories found. Try another parent folder.")).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Rescan folders" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Folder unavailable");
    expect(screen.getByRole("button", { name: "Rescan folders" })).toBeEnabled();
    expect(addStackMembers).not.toHaveBeenCalled();
  });

  it("keeps failed member additions selected for retry", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", path: "", repo: "" });
    store.projects = [{ name: "api", stack: "nori" }] as unknown as typeof store.projects;
    scanStackMembers.mockResolvedValue({ apps: [{ path: "/src/web", label: "Web", blocked: "" }] });
    addStackMembers.mockRejectedValueOnce(new Error("now belongs to another stack"));
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    await fireEvent.click(screen.getByRole("button", { name: "Rescan folders" }));
    await screen.findByRole("checkbox", { name: "Include Web" });
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("repositories were not added");
    expect(screen.getByRole("checkbox", { name: "Include Web" })).toBeChecked();
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("edits each member's labels on the stack's Members tab and saves only the changed ones", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", stack: "", labels: [], path: "", repo: "", matchMode: "any", matchLabels: ["lab-default"] });
    store.projects = [
      { name: "web", stack: "nori", labels: ["lab-1"] },
      { name: "api", stack: "nori", labels: [] },
    ] as unknown as typeof store.projects;
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    await fireEvent.click(screen.getByRole("button", { name: "Labels for api" }));
    const group = await screen.findByRole("group", { name: "Labels for api" });
    await fireEvent.click(within(group).getByText("bug"));
    const list = screen.getByRole("list", { name: "Members" });
    expect(within(list).getAllByText("bug")).toHaveLength(3); // web's summary, api's summary, api's option
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(setMemberLabels).toHaveBeenCalledWith("nori", { api: ["lab-1"] }));
    expect(saveProject).toHaveBeenCalled();
    store.projects = [];
  });

  it("says the stack was saved when only its member labels failed", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", stack: "", labels: [], path: "", repo: "", matchMode: "any", matchLabels: ["lab-default"] });
    store.projects = [{ name: "api", stack: "nori", labels: [] }] as unknown as typeof store.projects;
    setMemberLabels.mockRejectedValue(new Error("boom"));
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("tab", { name: "Members" }));
    await fireEvent.click(screen.getByRole("button", { name: "Labels for api" }));
    const group = await screen.findByRole("group", { name: "Labels for api" });
    await fireEvent.click(within(group).getByText("bug"));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/Stack settings were saved, but member labels were not: .*boom/)).toBeInTheDocument();
    expect(saveProject).toHaveBeenCalled();
    expect(nav.overlayProject).toBe("acme"); // still open
    store.projects = [];
  });

  it("keeps the stack form open until its removal is confirmed", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", stack: "", labels: [], path: "", repo: "" });
    nav.overlayProject = "nori";
    const removeStack = vi.spyOn(store, "removeStack").mockResolvedValue(undefined as never);
    render(ProjectForm);
    await screen.findByText("Stack: nori");
    await fireEvent.click(screen.getByRole("button", { name: "Remove stack…" }));
    expect(confirm.request?.title).toBe("Remove stack?");
    expect(nav.overlayProject).toBe("nori");
    confirm.cancel();
    expect(nav.overlayProject).toBe("nori");
    await fireEvent.click(screen.getByRole("button", { name: "Remove stack…" }));
    confirm.accept();
    expect(nav.overlayProject).toBe("");
    expect(removeStack).toHaveBeenCalledWith("nori", []);
    removeStack.mockRestore();
  });

  it("shows a MEMBER only its repository half and saves its labels", async () => {
    getProject.mockImplementation(async (name: string) =>
      name === "nori"
        ? { ...sampleDto(), name: "nori", label: "Nori", kind: "stack", stack: "", labels: [], teamId: "team-uuid-2" }
        : { ...sampleDto(), kind: "", stack: "nori", labels: ["Bug"] },
    );
    render(ProjectForm);
    expect(await screen.findByLabelText("Path")).toHaveValue("/Users/me/code/acme");
    // Stack-owned: hidden, never cleared.
    expect(screen.queryByLabelText("Agent")).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Issue pickup" })).not.toBeInTheDocument();
    expect(screen.queryByRole("tab", { name: "Linear updates" })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("tab", { name: "Worktree setup" }));
    expect(screen.queryByLabelText("Custom Branch prefix")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("tab", { name: "Stack" }));
    expect(screen.getByText(/come from the stack/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open stack settings" })).toBeInTheDocument();
    // pr_requires_checks only gates the Linear write-back, which is the stack's.
    expect(screen.queryByLabelText("PR requires checks")).not.toBeInTheDocument();
    // The picker lists the STACK's team labels; a hand-written name shows ticked.
    await waitFor(() => expect(teamMetaFn).toHaveBeenCalledWith("team-uuid-2", false));
    const group = await screen.findByRole("group", { name: "Included for" });
    expect(within(group).getByText("bug").closest("label")!.querySelector("input")!).toBeChecked();
    await fireEvent.click(within(group).getByText("agent"));
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0];
    expect(arg.labels).toEqual(["lab-1", "lab-default"]);
    // The member's own copies of the stack-owned keys ride along untouched.
    expect(arg).toMatchObject({ teamId: "team-uuid-1", agent: "claude", branchPrefix: "acme/", stack: "nori" });
  });

  it("promotes an inherited field to an override when it is edited", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const symlinks = await screen.findByLabelText("Symlinks");

    await fireEvent.input(symlinks, { target: { value: "own-link" } });

    expect(within(rowOf(symlinks)).getByRole("button", { name: /^Use default for / })).toBeInTheDocument();
    expect(symlinks.className).not.toContain("border-dashed");

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;
    expect(arg.inherits.symlinks).toBe(false);
    expect(arg.symlinks).toEqual(["own-link"]);
  });

  it("require plan is an inheritable toggle: ticking it overrides, Use default refills from [defaults]", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), requirePlan: false, inherits: { ...sampleDto().inherits, requirePlan: true } });
    getSettings.mockResolvedValue({ ...settingsDto(), requirePlan: false });
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
    const box = await screen.findByRole("checkbox", { name: "Require plan" });
    expect(box).not.toBeChecked();

    await fireEvent.click(box);
    expect(box).toBeChecked();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;
    expect(arg.requirePlan).toBe(true);
    expect(arg.inherits.requirePlan).toBe(false);
  });

  it("reverting require plan hands it back to [defaults] and shows the default's value", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), requirePlan: false, autoPRComments: false,
      inherits: { ...sampleDto().inherits, requirePlan: false, autoPRComments: false } });
    getSettings.mockResolvedValue({ ...settingsDto(), requirePlan: true });
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
    const box = await screen.findByRole("checkbox", { name: "Require plan" });
    await fireEvent.click(screen.getByRole("button", { name: "Use default for Require plan" }));
    expect(box).toBeChecked();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;
    expect(arg.inherits.requirePlan).toBe(true);
    expect(arg.requirePlan).toBe(true);
    expect(arg.autoPRComments).toBe(false);
    expect(arg.inherits.autoPRComments).toBe(false);
  });

  it("promotes an inherited field when Customize is clicked", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const symlinks = await screen.findByLabelText("Symlinks");

    await fireEvent.click(within(rowOf(symlinks)).getByRole("button", { name: /^Customize / }));

    expect(within(rowOf(symlinks)).getByRole("button", { name: /^Use default for / })).toBeInTheDocument();
  });

  it("reverting an override refills the control from [defaults]", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const postCreate = await screen.findByLabelText("Post-create");
    expect(postCreate).toHaveValue("npm ci");

    await fireEvent.click(within(rowOf(postCreate)).getByRole("button", { name: /^Use default for / }));

    // The field now shows what defaults will actually apply.
    expect(postCreate).toHaveValue("make setup\nmake build");
    expect(postCreate.className).toContain("border-dashed");
    expect(within(rowOf(postCreate)).getByRole("button", { name: /^Customize / })).toBeInTheDocument();

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;
    expect(arg.inherits.postCreate).toBe(true);
    expect(arg.postCreate).toEqual(["make setup", "make build"]);
  });

  it("still reverts when [defaults] can't be read, keeping the shown value", async () => {
    getSettings.mockRejectedValueOnce(new Error("no config"));
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const postCreate = await screen.findByLabelText("Post-create");

    await fireEvent.click(within(rowOf(postCreate)).getByRole("button", { name: /^Use default for / }));

    expect(within(rowOf(postCreate)).getByRole("button", { name: /^Customize / })).toBeInTheDocument();
    expect(postCreate).toHaveValue("npm ci");
  });

  it("restores a custom draft after comparing it with defaults", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    const input = screen.getByLabelText("Post-create");
    await fireEvent.input(input, { target: { value: "composer install\nnpm ci" } });
    await fireEvent.click(screen.getByRole("button", { name: "Use default for Post-create" }));
    expect(input).toHaveValue("make setup\nmake build");
    await fireEvent.click(screen.getByRole("button", { name: "Customize Post-create" }));
    expect(input).toHaveValue("composer install\nnpm ci");
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0]).toMatchObject({ postCreate: ["composer install", "npm ci"], inherits: { postCreate: false } });
  });

  it("retries team metadata without losing manual IDs or selections", async () => {
    teamMetaFn.mockRejectedValueOnce(new Error("offline"));
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
    await screen.findByRole("button", { name: "Retry team options" });
    await fireEvent.input(screen.getByLabelText("Project"), { target: { value: "manual-project" } });
    await fireEvent.click(screen.getByRole("button", { name: "Retry team options" }));
    await screen.findByRole("checkbox", { name: "Todo" });
    expect(screen.getByLabelText("Project")).toHaveValue("manual-project");
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
    expect(saveProject.mock.calls[0][0]).toMatchObject({ projectId: "manual-project", stateIds: ["state-1"] });
  });

  it("ignores an old team's response after switching teams", async () => {
    let resolveOld!: (value: typeof meta) => void;
    teamMetaFn.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve; }));
    teamMetaFn.mockResolvedValue({ ...meta, states: [{ id: "ops-state", label: "Ops ready" }] });
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
    await waitFor(() => expect(teamMetaFn).toHaveBeenCalledTimes(1));
    await fireEvent.change(screen.getByLabelText("Team"), { target: { value: "team-uuid-2" } });
    await screen.findByRole("checkbox", { name: "Ops ready" });
    resolveOld(meta);
    await tick();
    await waitFor(() => expect(screen.queryByRole("checkbox", { name: "Todo" })).not.toBeInTheDocument());
    expect(screen.getByRole("checkbox", { name: "Ops ready" })).toBeInTheDocument();
  });

  it("keeps format hints visible and retains hidden label settings across pickup modes", async () => {
    getProject.mockResolvedValue({ ...sampleDto(), onSentSetLabel: "lab-1", inherits: { ...sampleDto().inherits, onSentSetLabel: false } });
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Worktree setup" }));
    expect(screen.getByLabelText("Env")).toHaveAccessibleDescription("KEY=value, one per line.");
    expect(screen.getByLabelText("Dev commands")).toHaveAccessibleDescription("One command per line.");
    await fireEvent.click(screen.getByRole("tab", { name: "Issue pickup" }));
    await fireEvent.change(screen.getByLabelText(PICKUP_FIELDS.dedupMode), { target: { value: "seen" } });
    expect(screen.queryByLabelText(PICKUP_FIELDS.onSentSetLabel)).not.toBeInTheDocument();
    await fireEvent.change(screen.getByLabelText(PICKUP_FIELDS.dedupMode), { target: { value: "label" } });
    expect(screen.getByLabelText(PICKUP_FIELDS.onSentSetLabel)).toHaveValue("lab-1");
  });

  // Plain words lead; the config.toml key is secondary text beside them.
  it("shows the config key beside the plain pickup captions", async () => {
    render(ProjectForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
    expect(screen.getByLabelText("Avoid starting twice")).toBeInTheDocument();
    expect(screen.getByLabelText("Label to add when started")).toBeInTheDocument();
    const keys = Array.from(document.querySelectorAll("[data-field-key]")).map((n) => n.textContent);
    expect(keys).toEqual(expect.arrayContaining(["dedup_mode", "on_sent_set_label", "match_mode", "match_labels", "state_ids"]));
    expect(screen.queryByText(/Repeat pickup|After pickup label/)).not.toBeInTheDocument();
  });

  // One InspectPath pass fills the whole Repo tab: the folder is the only thing
  // the user has to supply.
  describe("folder-driven autofill", () => {
    it("fills an empty repo from the checkout when Path is set", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), repo: "", path: "" });
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/web", isRepo: true, repo: "acme/web" }));
      render(ProjectForm);

      const path = await screen.findByLabelText("Path");
      await fireEvent.input(path, { target: { value: "/tmp/web" } });
      await fireEvent.blur(path);

      await waitFor(() => {
        expect(inspectPath).toHaveBeenCalledWith("/tmp/web");
        expect(screen.getByLabelText("Repo")).toHaveValue("acme/web");
      });
      await fireEvent.click(screen.getByRole("button", { name: "More about Repo" }));
      expect(screen.getByRole("note")).toHaveTextContent("Detected from the checkout");
    });

    it("never overwrites a repo the user already set", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), repo: "mine/web", path: "" });
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/web", isRepo: true, repo: "acme/web" }));
      render(ProjectForm);

      const path = await screen.findByLabelText("Path");
      await fireEvent.input(path, { target: { value: "/tmp/web" } });
      await fireEvent.blur(path);

      await waitFor(() => expect(inspectPath).toHaveBeenCalled());
      expect(screen.getByLabelText("Repo")).toHaveValue("mine/web");
    });

    it("leaves the field empty when the checkout has no GitHub remote", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), repo: "", path: "" });
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/plain", isRepo: true })); // fail-closed
      render(ProjectForm);

      const path = await screen.findByLabelText("Path");
      await fireEvent.input(path, { target: { value: "/tmp/plain" } });
      await fireEvent.blur(path);

      await waitFor(() => expect(inspectPath).toHaveBeenCalled());
      expect(screen.getByLabelText("Repo")).toHaveValue("");
      expect(screen.queryByText(/detected from the checkout/)).not.toBeInTheDocument();
    });

    it("says so when the path is not a git checkout", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), path: "" });
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/plain", isRepo: false }));
      render(ProjectForm);

      const path = await screen.findByLabelText("Path");
      await fireEvent.input(path, { target: { value: "/tmp/plain" } });
      await fireEvent.blur(path);

      await waitFor(() => expect(screen.getByText(/Not a git checkout/)).toBeInTheDocument());
    });

    it("opens the native chooser and adopts the checkout root", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), isNew: true, name: "", label: "", path: "", repo: "", defaultBranch: "main" });
      pickFolder.mockResolvedValue("/Users/me/code/nori-app/src");
      inspectPath.mockResolvedValue(
        pathInfo({
          path: "/Users/me/code/nori-app",
          isRepo: true,
          repo: "acme/nori-app",
          defaultBranch: "develop",
          branches: ["develop", "main"],
          suggestedLabel: "Nori App",
          suggestedId: "nori-app",
        }),
      );
      render(ProjectForm);

      // A NEW project opens straight into the chooser — the folder is the first
      // decision and everything else falls out of it.
      await waitFor(() => expect(pickFolder).toHaveBeenCalled());
      await waitFor(() => expect(screen.getByLabelText("Path")).toHaveValue("/Users/me/code/nori-app"));
      expect(screen.getByLabelText("Label")).toHaveValue("Nori App");
      expect(screen.getByLabelText("ID")).toHaveValue("nori-app");
      expect(screen.getByLabelText("Repo")).toHaveValue("acme/nori-app");
      expect(screen.getByLabelText("Default branch")).toHaveDisplayValue("develop");
    });

    it("does not open the chooser for an existing project", async () => {
      render(ProjectForm);
      await screen.findByLabelText("Path");
      expect(pickFolder).not.toHaveBeenCalled();
    });

    it("keeps an existing project's configured branch and label", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), label: "", defaultBranch: "release", path: "/tmp/web" });
      inspectPath.mockResolvedValue(
        pathInfo({ path: "/tmp/web", isRepo: true, defaultBranch: "main", suggestedLabel: "Web", suggestedId: "web" }),
      );
      render(ProjectForm);

      const path = await screen.findByLabelText("Path");
      await fireEvent.blur(path);
      await waitFor(() => expect(inspectPath).toHaveBeenCalled());
      expect(screen.getByLabelText("Default branch")).toHaveValue("release");
      expect(screen.getByLabelText("Label")).toHaveValue("");
    });
  });

  // The default branch offers the checkout's branches while staying free text.
  describe("default branch", () => {
    it("offers the checkout's branches as suggestions", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), path: "/tmp/web" });
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/web", isRepo: true, branches: ["main", "develop"] }));
      render(ProjectForm);

      const branch = await screen.findByLabelText("Default branch");
      await fireEvent.focus(branch);

      await waitFor(() => expect(inspectPath).toHaveBeenCalledWith("/tmp/web"));
      await waitFor(() => {
        const labels = Array.from(screen.getByLabelText("Default branch").querySelectorAll("option")).map((o) => o.textContent);
        expect(labels).toEqual(["main", "develop", "Custom…"]);
      });
    });

    it("stays typable when the path is not a checkout", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), path: "/tmp/plain", defaultBranch: "" });
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/plain" }));
      render(ProjectForm);

      const branch = await screen.findByLabelText("Default branch");
      await fireEvent.input(branch, { target: { value: "trunk" } });
      expect(screen.getByLabelText("Default branch")).toHaveValue("trunk");
    });
  });

  // A project has two names: `label` is free text nothing keys by, `name` is the
  // id baked into worktree paths and tmux session names. Editing the label is an
  // ordinary save; editing the id is a rename only the daemon may perform.
  describe("label and id", () => {
    it("derives the id from the label on a NEW project", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), name: "", label: "", isNew: true });
      render(ProjectForm);

      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Nori App" } });

      expect(screen.getByLabelText("ID")).toHaveValue("nori-app");
    });

    it("stops deriving once the id is typed by hand", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), name: "", label: "", isNew: true });
      render(ProjectForm);

      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Nori" } });
      const id = screen.getByLabelText("ID");
      await fireEvent.input(id, { target: { value: "nori2" } });
      await fireEvent.input(label, { target: { value: "Nori App" } });

      expect(screen.getByLabelText("ID")).toHaveValue("nori2");
    });

    it("slugs the id as it is typed, keeping a trailing hyphen typable", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), isNew: true });
      render(ProjectForm);

      const id = await screen.findByLabelText("ID");
      await fireEvent.input(id, { target: { value: "My Repo" } });
      expect(id).toHaveValue("my-repo");
      // A trailing separator must survive, or a hyphenated id cannot be entered.
      await fireEvent.input(id, { target: { value: "my-repo-" } });
      expect(id).toHaveValue("my-repo-");
    });

    it("does NOT rename when only the label changes", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), label: "Acme" });
      render(ProjectForm);

      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Acme Web" } });
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
      expect(renameProject).not.toHaveBeenCalled();
      const arg = saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>;
      expect(arg.label).toBe("Acme Web");
      expect(arg.name).toBe("acme");
    });

    it("drops a label identical to the id", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), label: "" });
      render(ProjectForm);

      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "acme" } });
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
      expect((saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>).label).toBe("");
    });

    it("renames via the daemon BEFORE saving when the id changes", async () => {
      getProject.mockResolvedValue(sampleDto());
      render(ProjectForm);

      const id = await screen.findByLabelText("ID");
      await fireEvent.input(id, { target: { value: "acme-two" } });
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() => expect(renameProject).toHaveBeenCalledWith("acme", "acme-two"));
      await waitFor(() => expect(saveProject).toHaveBeenCalledTimes(1));
      // The field save must target the NEW id, not the one the form opened on.
      expect((saveProject.mock.calls[0][0] as ReturnType<typeof sampleDto>).name).toBe("acme-two");
      expect(renameProject.mock.invocationCallOrder[0]).toBeLessThan(
        saveProject.mock.invocationCallOrder[0],
      );
    });

    it("aborts the whole save when the daemon refuses the rename", async () => {
      getProject.mockResolvedValue(sampleDto());
      renameProject.mockRejectedValue(
        new Error('renameProject: "acme" still has 1 session (lola-acme-eng-1)'),
      );
      render(ProjectForm);

      const id = await screen.findByLabelText("ID");
      await fireEvent.input(id, { target: { value: "acme-two" } });
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() => expect(renameProject).toHaveBeenCalledTimes(1));
      // No partial write: the fields must not be saved against either id.
      expect(saveProject).not.toHaveBeenCalled();
      // ...and the form stays open and re-savable rather than wedging on `saving`.
      expect(screen.getByRole("button", { name: /^save$/i })).toBeEnabled();
    });

    it("removes the project by the id on disk, not a half-typed rename", async () => {
      getProject.mockResolvedValue(sampleDto());
      render(ProjectForm);

      const id = await screen.findByLabelText("ID");
      await fireEvent.input(id, { target: { value: "acme-typo" } });
      await fireEvent.click(screen.getByRole("button", { name: "Remove project…" }));
      await fireEvent.click(screen.getByRole("button", { name: /confirm|yes|remove/i }));

      await waitFor(() => expect(removeProject).toHaveBeenCalledWith("acme"));
    });
  });

  // A mis-click on the big dim backdrop — or a stray Escape — after editing
  // several tabs must not silently drop the edits. Every close path (backdrop, ✕,
  // Escape, this cancel button) runs the same requestClose, so the footer cancel
  // exercises the guard for all of them.
  describe("unsaved-changes guard", () => {
    afterEach(() => vi.restoreAllMocks());

    it("closes a pristine form immediately, with no prompt", async () => {
      render(ProjectForm);
      await screen.findByLabelText("Path"); // fully loaded
      const close = vi.spyOn(nav, "closeOverlay");

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));

      expect(close).toHaveBeenCalledTimes(1);
      expect(confirm.request).toBeNull();
    });

    it("prompts before discarding an edited form and does NOT close until confirmed", async () => {
      render(ProjectForm);
      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Acme Web" } });
      const close = vi.spyOn(nav, "closeOverlay");

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));

      // The confirm dialog is up and the overlay is still open.
      expect(confirm.request?.title).toBe("Discard changes?");
      expect(confirm.request?.confirmLabel).toBe("Discard");
      expect(close).not.toHaveBeenCalled();
    });

    it("closes once the discard is confirmed", async () => {
      render(ProjectForm);
      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Acme Web" } });
      const close = vi.spyOn(nav, "closeOverlay");

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));
      confirm.accept(); // the dialog's "Discard" button

      expect(close).toHaveBeenCalledTimes(1);
    });

    it("does not prompt when only the id was normalized back to the same value", async () => {
      // Re-typing the label to what it already was leaves the DTO unchanged, so a
      // close is instant — the guard keys off value, not focus.
      getProject.mockResolvedValue({ ...sampleDto(), label: "Acme" });
      render(ProjectForm);
      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Acme" } });
      const close = vi.spyOn(nav, "closeOverlay");

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));

      expect(confirm.request).toBeNull();
      expect(close).toHaveBeenCalledTimes(1);
    });
  });

  // A failed save used to vanish into the footer flash behind this backdrop; it
  // now stays visible inline until the next attempt.
  describe("save errors", () => {
    it("shows a saved project's reload warning without the runtime wrapper", async () => {
      saveProject.mockRejectedValueOnce(new Error('RuntimeError: Settings saved. The daemon kept its previous settings.\n\nUpdate the Lola CLI and restart the daemon.\n\nconfig invalid, keeping previous: project "web": port_range'));
      render(ProjectForm);
      await screen.findByLabelText("Path");
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      const warning = await screen.findByText(/Settings saved\./);
      expect(warning).toHaveTextContent("Update the Lola CLI");
      expect(warning).toHaveTextContent("port_range");
      expect(warning).not.toHaveTextContent("RuntimeError");
    });

    it("renders a rejected save inline and keeps the modal open", async () => {
      saveProject.mockRejectedValueOnce(new Error("SaveProject: repo owner/name is invalid\n  (line 2)"));
      render(ProjectForm);
      await fireEvent.input(await screen.findByLabelText("Repo"), { target: { value: "owner/name" } });
      const close = vi.spyOn(nav, "closeOverlay");

      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      expect(await screen.findByText(/repo owner\/name is invalid/)).toBeInTheDocument();
      expect(close).not.toHaveBeenCalled();
      // Re-savable, not wedged on `saving`.
      expect(screen.getByRole("button", { name: /^save$/i })).toBeEnabled();

      vi.restoreAllMocks();
    });

    it("dismisses the inline error on request", async () => {
      saveProject.mockRejectedValueOnce(new Error("boom"));
      render(ProjectForm);
      await screen.findByLabelText("Path");

      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      await screen.findByText(/boom/);
      await fireEvent.click(screen.getByRole("button", { name: /dismiss error/i }));

      expect(screen.queryByText(/boom/)).not.toBeInTheDocument();
    });
  });

  // Adding a project is folder, then team, then states, all on the first tab.
  describe("new project short path", () => {
    const fresh = () => ({ ...sampleDto(), isNew: true, name: "", label: "", path: "", repo: "", teamId: "", projectId: "", stateIds: [], matchLabels: [], enabled: false, cycleMode: "none", assigneeMode: "anyone" });

    it("saves the new project in the group that opened the form", async () => {
      nav.newProjectInGroup("clients");
      getProject.mockResolvedValue(fresh());
      pickFolder.mockResolvedValue("/tmp/web");
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/web", isRepo: true, suggestedLabel: "Web" }));
      render(ProjectForm);
      await waitFor(() => expect(screen.getByLabelText("Path")).toHaveValue("/tmp/web"));
      await fireEvent.click(screen.getByRole("button", { name: "Add project" }));
      await waitFor(() => expect(saveProject).toHaveBeenCalledWith(expect.objectContaining({ name: "web", initialGroup: "clients" })));
    });

    it("offers port setup on folder selection and applies only reviewed edits", async () => {
      getProject.mockResolvedValue(fresh());
      pickFolder.mockResolvedValue("/tmp/web");
      inspectPath.mockResolvedValue(pathInfo({ path: "/tmp/web", isRepo: true, suggestedLabel: "Web" }));
      const ports = { kind: "ports", target: "", line: 0, before: "", after: "2", reason: "Web and API each listen on a port." };
      suggestPorts.mockResolvedValue({ token: "review", changes: [
        ports,
        { kind: "env", target: "APP_URL", line: 0, before: "", after: "http://localhost:$LOLA_PORT", reason: "Point the app at its worktree." },
      ] });
      render(ProjectForm);
      const review = await screen.findByRole("button", { name: "Save & review ports" });
      expect(suggestPorts).not.toHaveBeenCalled();
      await fireEvent.click(review);
      await screen.findByRole("dialog", { name: "Review port setup" });
      expect(saveProject).toHaveBeenCalledWith(expect.objectContaining({ name: "web" }));
      expect(suggestPorts).toHaveBeenCalledWith("web");
      expect(applyPorts).not.toHaveBeenCalled();
      const explanation = await screen.findByText(ports.reason, { exact: false });
      expect(explanation).not.toBeVisible();
      await fireEvent.click(screen.getByText("Why these changes?"));
      expect(explanation).toBeVisible();
      await fireEvent.click(await screen.findByLabelText("Include APP_URL"));
      await fireEvent.input(screen.getByLabelText("Proposed ports per session"), {target: {value: "3"}});
      await fireEvent.click(screen.getByRole("button", { name: "Apply 1 change" }));
      expect(applyPorts).toHaveBeenCalledWith("web", "review", [{ ...ports, after: "3" }]);
    });

    it("never loads Linear teams or metadata for a local project", async () => {
      getProject.mockResolvedValue({ ...fresh(), linearDisabled: true });
      render(ProjectForm);
      await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
      expect(await screen.findByText(/Connect Linear in Settings/)).toBeVisible();
      expect(screen.queryByLabelText("Team")).toBeNull();
      await fireEvent.click(screen.getByRole("tab", { name: "Execution" }));
      expect(screen.getByLabelText("Concurrency")).toBeVisible();
      expect(teamsFn).not.toHaveBeenCalled();
    });

    it("picks the team and states on General without enabling pickup", async () => {
      getProject.mockResolvedValue(fresh());
      pickFolder.mockResolvedValue("/Users/me/code/nori");
      inspectPath.mockResolvedValue(pathInfo({ path: "/Users/me/code/nori", isRepo: true, repo: "acme/nori", suggestedLabel: "Nori" }));
      render(ProjectForm);
      await waitFor(() => expect(screen.getByLabelText("Path")).toHaveValue("/Users/me/code/nori"));
      // The text fallback stands in until the teams load; then the picker.
      await waitFor(() => expect(screen.getByLabelText("Linear team").querySelector('option[value="team-uuid-1"]')).not.toBeNull());
      const team = screen.getByLabelText("Linear team");
      await fireEvent.change(team, { target: { value: "team-uuid-1" } });
      await fireEvent.click(await screen.findByRole("checkbox", { name: "Todo" }));
      await fireEvent.click(screen.getByRole("button", { name: "Add project" }));
      await waitFor(() => expect(saveProject).toHaveBeenCalled());
      expect(saveProject.mock.calls[0][0]).toMatchObject({ name: "nori", teamId: "team-uuid-1", stateIds: ["state-1"], enabled: false, path: "/Users/me/code/nori" });
    });

    it("never overrides an Enabled box the human set", async () => {
      getProject.mockResolvedValue({ ...fresh(), path: "/tmp/x", name: "x" });
      render(ProjectForm);
      await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
      const enabled = screen.getByRole("checkbox", { name: "Enabled" });
      await fireEvent.click(enabled); // on
      await fireEvent.click(enabled); // and off again, by hand
      await waitFor(() => expect(teamsFn).toHaveBeenCalled());
      await fireEvent.change(await screen.findByLabelText("Team"), { target: { value: "team-uuid-1" } });
      expect(screen.getByRole("checkbox", { name: "Enabled" })).not.toBeChecked();
    });

    it("does not turn an existing project's pickup on", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), enabled: false });
      render(ProjectForm);
      await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
      await fireEvent.change(screen.getByLabelText("Team"), { target: { value: "team-uuid-2" } });
      expect(screen.getByRole("checkbox", { name: "Enabled" })).not.toBeChecked();
    });

    it("warns that a team without a state or label filter picks up every issue", async () => {
      getProject.mockResolvedValue({ ...fresh(), path: "/tmp/x", name: "x" });
      render(ProjectForm);
      // The text fallback stands in until the teams load; then the picker.
      await waitFor(() => expect(screen.getByLabelText("Linear team").querySelector('option[value="team-uuid-1"]')).not.toBeNull());
      const team = screen.getByLabelText("Linear team");
      expect(screen.queryByText(/picks up every issue in this team/)).not.toBeInTheDocument();
      await fireEvent.change(team, { target: { value: "team-uuid-1" } });
      await fireEvent.click(await screen.findByRole("checkbox", { name: "Automatic pickup" }));
      expect(await screen.findByText(/picks up every issue in this team/)).toBeInTheDocument();
      await fireEvent.click(await screen.findByRole("checkbox", { name: "Todo" }));
      expect(screen.queryByText(/picks up every issue in this team/)).not.toBeInTheDocument();
    });

    it("keeps the warning on Issue pickup for an existing project too", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), stateIds: [], matchLabels: [] });
      render(ProjectForm);
      await fireEvent.click(await screen.findByRole("tab", { name: "Issue pickup" }));
      expect(screen.getByText(/picks up every issue in this team/)).toBeInTheDocument();
    });

    it("does not offer the short path on an existing project", async () => {
      render(ProjectForm);
      await screen.findByLabelText("Path");
      expect(screen.queryByLabelText("Linear team")).not.toBeInTheDocument();
    });

    it("leaves an untouched new form clean", async () => {
      getProject.mockResolvedValue(fresh());
      render(ProjectForm);
      await screen.findByLabelText("Linear team");
      await waitFor(() => expect(pickFolder).toHaveBeenCalled());
      const close = vi.spyOn(nav, "closeOverlay");
      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));
      expect(confirm.request).toBeNull();
      expect(close).toHaveBeenCalledTimes(1);
      vi.restoreAllMocks();
    });
  });

  // Save says why it is off instead of failing after the click.
  describe("save gate", () => {
    it("names the missing folder", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), path: "" });
      render(ProjectForm);
      await screen.findByLabelText("Label");
      const save = screen.getByRole("button", { name: "Save" });
      expect(save).toBeDisabled();
      expect(save).toHaveAccessibleDescription("Choose the project folder to save.");
      await fireEvent.input(screen.getByLabelText("Path"), { target: { value: "/tmp/acme" } });
      expect(save).toBeEnabled();
      expect(screen.queryByText("Choose the project folder to save.")).not.toBeInTheDocument();
    });

    it("names the missing id", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), isNew: true, name: "", label: "" });
      render(ProjectForm);
      await screen.findByLabelText("Label");
      const save = screen.getByRole("button", { name: "Add project" });
      expect(save).toBeDisabled();
      expect(save).toHaveAccessibleDescription("Give the project a label or an ID to save.");
      await fireEvent.input(screen.getByLabelText("Label"), { target: { value: "Acme" } });
      expect(save).toBeEnabled();
    });

    it("does not ask a stack for a folder", async () => {
      getProject.mockResolvedValue({ ...sampleDto(), name: "nori", kind: "stack", stack: "", labels: [], path: "", repo: "" });
      render(ProjectForm);
      const label = await screen.findByLabelText("Label");
      await fireEvent.input(label, { target: { value: "Nori" } });
      expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    });

    it("is off until something changed, and off again once it is back", async () => {
      render(ProjectForm);
      const label = await screen.findByLabelText("Label") as HTMLInputElement;
      const before = label.value;
      const save = screen.getByRole("button", { name: "Save" });
      expect(save).toBeDisabled();
      await fireEvent.input(label, { target: { value: "Acme Two" } });
      expect(save).toBeEnabled();
      await fireEvent.input(label, { target: { value: before } });
      expect(save).toBeDisabled();
    });
  });
});
