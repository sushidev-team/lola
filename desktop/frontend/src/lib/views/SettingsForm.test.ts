import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  render,
  screen,
  fireEvent,
  waitFor,
  within,
  cleanup,
} from "@testing-library/svelte";
// The Go list of accepted theme ids is read straight off disk to prove the two
// sides agree. `@types/node` is deliberately not a dependency, so the builtin is
// asserted in rather than typed — same pattern as catppuccin.test.ts.
// @ts-expect-error node builtin, available under vitest, untyped here
import { readFileSync } from "node:fs";
declare const process: { cwd(): string };

// Fake settings returned by the mocked ConfigService.GetSettings().
const fakeDto = {
  remoteEnabled: false,
  remoteBind: "localhost",
  remoteRelay: true,
  remoteAdvertise: false,
  remoteDevForward: false,
  remotePort: 7717,
  globalCap: 5,
  concurrencyCap: 2,
  pollInterval: "60s",
  agent: "codex",
  notifyDesktop: true,
  slackWebhookEnv: "LOLA_SLACK",
  statusAgentEnabled: false,
  brainEnabled: false,
  brainModel: "claude-x",
  brainTimeout: 30,
  brainSummarizeEscalation: false,
  brainSummarizeApproved: false,
  reviewEnabled: true,
  reviewCommand: "coderabbit review",
  reviewOnPrOpen: true,
  reviewSendToAgent: false,
  reviewCommentOnLinear: false,
  reviewTimeout: 120,
  crEnabled: false,
  crAuthor: "coderabbitai[bot]",
  crNotify: false,
  crSendToAgent: false,
  crCommentOnLinear: false,

  // Project defaults — the [defaults] counterpart of each inheritable
  // [[project]] key.
  branchPrefix: "lola/",
  symlinks: [".env"],
  postCreate: ["make setup"],
  env: ["SHARED=1"],
  matchLabels: ["lab-1"],
  matchMode: "any",
  onSentSetLabel: "",
  blockedLabelId: "",
  dedupMode: "label",
  prioritySort: ["priority", "createdAt"],
  // Still on the Go DTO but no longer read by the UI: the [defaults] label keys
  // take workspace labels, which are not team-scoped. Left set here so the
  // tests prove it is ignored rather than merely absent.
  defaultsTeamId: "team-uuid-1",
};

// vi.mock factories are hoisted; keep their fns in vi.hoisted so they exist when
// the factories run.
const {
  GetSettings,
  ReadWork,
  goWork,
  PickFolder,
  SaveSettings,
  SaveSSHHost,
  PrioritySortKeys,
  RemoteBinds,
  ReviewKinds,
  Themes,
  SetTheme,
  SetAppearance,
  WorkspaceLabels,
  TeamMeta,
  LinearKeyStatus,
  SetLinearKey,
  ValidateLinearKey,
  LinearAgentSecrets,
  SetLinearAgentSecret,
  TeamPolicy,
  HubStatus,
  TeamLimits,
  SaveTeamLimits,
  SaveHubRules,
  setFlash,
  reload,
  closeOverlay,
} = vi.hoisted(() => ({
  GetSettings: vi.fn(),
  ReadWork: vi.fn(),
  goWork: vi.fn(),
  PickFolder: vi.fn(),
  SaveSettings: vi.fn(),
  SaveSSHHost: vi.fn(),
  PrioritySortKeys: vi.fn(),
  RemoteBinds: vi.fn(),
  ReviewKinds: vi.fn(),
  Themes: vi.fn(),
  SetTheme: vi.fn(),
  SetAppearance: vi.fn(),
  WorkspaceLabels: vi.fn(),
  TeamMeta: vi.fn(),
  LinearKeyStatus: vi.fn(),
  SetLinearKey: vi.fn(),
  ValidateLinearKey: vi.fn(),
  LinearAgentSecrets: vi.fn(),
  SetLinearAgentSecret: vi.fn(),
  TeamPolicy: vi.fn(),
  HubStatus: vi.fn(),
  TeamLimits: vi.fn(),
  SaveTeamLimits: vi.fn(),
  SaveHubRules: vi.fn(),
  setFlash: vi.fn(),
  reload: vi.fn(),
  closeOverlay: vi.fn(),
}));

vi.mock("@bindings/desktop", () => ({
  DaemonService: { Work: ReadWork },
  ConfigService: {
    GetSettings: () => GetSettings(),
    SSHHostForms: async () => [{ alias: "web", name: "ops", label: "Web host" }],
    SSHProjectChoices: async () => ({}),
    SSHHostPreview: async () => ({}),
    SSHConfigAliases: async () => ["web"],
    ResolveSSHHost: async () => ({}),
    SaveSSHHost,
    PickFolder: (start: string) => PickFolder(start),
    SaveSettings: (dto: unknown) => SaveSettings(dto),
    PrioritySortKeys: () => PrioritySortKeys(),
    RemoteBinds: () => RemoteBinds(),
    ReviewKinds: () => ReviewKinds(),
    Themes: () => Themes(),
    SetTheme: (name: string) => SetTheme(name),
    SetAppearance: (value: unknown) => SetAppearance(value),
    LinearKeyStatus: () => LinearKeyStatus(),
    SetLinearKey: (k: string) => SetLinearKey(k),
    ValidateLinearKey: (k: string) => ValidateLinearKey(k),
    LinearAgentSecrets: () => LinearAgentSecrets(),
    SetLinearAgentSecret: (k: string, v: string) => SetLinearAgentSecret(k, v),
    TeamPolicy: () => TeamPolicy(),
    HubProjects: () => Promise.resolve([]),
    SaveHubProject: () => Promise.resolve(),
    HubReadiness: () => Promise.resolve([]),
    PolicyKeyFingerprint: () => Promise.resolve(""),
    PinPolicyKey: () => Promise.resolve(false),
    SaveHubRules: (r: unknown) => SaveHubRules(r),
    TeamLimits: () => TeamLimits(),
    SaveTeamLimits: (d: unknown) => SaveTeamLimits(d),
  },
  SSHService: { Hosts: async () => ({ hosts: [] }) },
  HubService: {
    Status: () => HubStatus(),
    DefaultDeviceName: () => Promise.resolve("studio-mac"),
    Kinds: () => Promise.resolve([{ id: "dep_advisory", label: "Security advisories" }]),
    Board: vi.fn().mockResolvedValue({ items: [] }),
    Org: vi.fn().mockResolvedValue({ devices: [] }),
  },
  PhonesService: {
    Devices: () => Promise.resolve({ devices: [] }),
    Begin: vi.fn(),
    Status: vi.fn(),
    Confirm: vi.fn(),
    Reject: vi.fn(),
    Revoke: vi.fn(),
    SetTiers: vi.fn(),
  },
  LinearService: {
    WorkspaceLabels: () => WorkspaceLabels(),
    TeamMeta: (...a: unknown[]) => TeamMeta(...a),
    Teams: vi.fn(),
  },
}));
vi.mock("$lib/store.svelte", () => ({ store: { setFlash, reload, refresh: vi.fn(), displayNameFor: (id:string)=>id==="api" ? "API server" : id } }));
vi.mock("$lib/nav.svelte", () => ({ nav: { closeOverlay, goWork, overlayTab: "" } }));

import SettingsForm from "./SettingsForm.svelte";
// Captions come from the shared vocabulary, so a rewording there is not a
// failure here.
import { PICKUP_FIELDS, ENTRY_FORMAT } from "$lib/settingsFields";
import { nav } from "$lib/nav.svelte"; // the mock above — used to drive overlayTab
import { work } from "$lib/work.svelte";
import { confirm } from "$lib/confirm.svelte"; // the real singleton — the guard uses it
import { terms } from "$lib/terms.svelte";
// The real appearance store, not a mock: the preview's whole job is to repaint
// the document, and asserting on `data-theme` proves it actually happened
// rather than that a spy was called.
import {
  appearance,
  DEFAULT_THEME_ID,
  THEME_IDS,
} from "$lib/theme-runtime.svelte";

// The kind descriptors ConfigService.ReviewKinds() serves. The Review tab is
// rendered ENTIRELY from these — which kinds exist, what each is called, and
// which fields it has — so a review agent added on the Go side needs no change
// in the component. reviewKindsMatchGo below pins this list against the Go one.
const reviewKinds = [
  {
    kind: "coderabbit-cli",
    label: "coderabbit-cli — execs `coderabbit review` on PR-open",
    watch: false,
    cli: true,
    agent: "",
    requiresCommand: false,
    requiresAuthor: false,
  },
  {
    kind: "custom-cli",
    label: "custom-cli — execs your own review CLI on PR-open",
    watch: false,
    cli: true,
    agent: "",
    requiresCommand: true,
    requiresAuthor: false,
  },
  {
    kind: "coderabbit-watch",
    label: "coderabbit-watch — polls the PR for the CodeRabbit app's comments",
    watch: true,
    cli: false,
    agent: "",
    requiresCommand: false,
    requiresAuthor: false,
  },
  {
    kind: "bot-watch",
    label: "bot-watch — polls the PR for any review bot's comments",
    watch: true,
    cli: false,
    agent: "",
    requiresCommand: false,
    requiresAuthor: true,
  },
  {
    kind: "claude-session",
    label: "claude-session — headless `claude` review on PR-open",
    watch: false,
    cli: false,
    agent: "claude",
    requiresCommand: false,
    requiresAuthor: false,
  },
  {
    kind: "codex-session",
    label: "codex-session — headless `codex` review on PR-open",
    watch: false,
    cli: false,
    agent: "codex",
    requiresCommand: false,
    requiresAuthor: false,
  },
  {
    kind: "opencode-session",
    label: "opencode-session — headless `opencode` review on PR-open",
    watch: false,
    cli: false,
    agent: "opencode",
    requiresCommand: false,
    requiresAuthor: false,
  },
];

// Organisation-level labels: no team, so valid for a [defaults] key that
// projects on any team inherit.
const workspaceLabels = [
  { id: "lab-1", label: "agent" },
  { id: "lab-2", label: "blocked" },
];

describe("SettingsForm", () => {
  beforeEach(() => {
    cleanup();
    work.reset();
    ReadWork.mockReset().mockResolvedValue(JSON.stringify({version:1, managers:[]}));
    goWork.mockReset();
    GetSettings.mockReset().mockResolvedValue({ ...fakeDto });
    PickFolder.mockReset().mockResolvedValue("");
    SaveSettings.mockReset().mockResolvedValue(undefined);
    WorkspaceLabels.mockReset().mockResolvedValue(workspaceLabels);
    PrioritySortKeys.mockReset().mockResolvedValue(["priority", "createdAt"]);
    RemoteBinds.mockReset().mockResolvedValue([
      "off",
      "localhost",
      "lan",
      "all",
    ]);
    ReviewKinds.mockReset().mockResolvedValue(
      reviewKinds.map((k) => ({ ...k })),
    );
    Themes.mockReset().mockResolvedValue([...THEME_IDS]);
    SetTheme.mockReset().mockResolvedValue(undefined);
    SetAppearance.mockReset().mockResolvedValue(undefined);
    TeamMeta.mockReset();
    LinearKeyStatus.mockReset().mockResolvedValue({
      configured: true,
      resolvable: true,
      source: "macOS Keychain (lola-linear)",
      detail: "",
    });
    SetLinearKey.mockReset().mockResolvedValue(
      "key stored in the macOS Keychain (service lola-linear)",
    );
    ValidateLinearKey.mockReset().mockResolvedValue(undefined);
    TeamPolicy.mockReset().mockResolvedValue({ available: false, joined: false, org: "", version: 0, applied: false, note: "", keys: [], summary: [], locked: [] });
    HubStatus.mockReset().mockResolvedValue({ enabled: false, joined: false, claimsToday: 0, maxClaimsPerDay: 4, pendingOutcomes: 0, sessions: [] });
    TeamLimits.mockReset().mockResolvedValue({ budgetDaily: 0, mergeQueue: false });
    SaveTeamLimits.mockReset().mockResolvedValue(undefined);
    SaveHubRules.mockReset().mockResolvedValue(undefined);
    setFlash.mockReset();
    reload.mockReset().mockResolvedValue(undefined);
    closeOverlay.mockReset();
    confirm.cancel(); // the confirm store is a singleton — clear it between tests
    // `appearance` is a module singleton, so a preview would otherwise leak into
    // the next test. Reset it to the persisted-default state the app boots in.
    appearance.preview({ theme: DEFAULT_THEME_ID, followSystem: false, lightTheme: "github-light", darkTheme: DEFAULT_THEME_ID });
    appearance.paint();
  });

  it("saves the SSH host draft from the footer across tabs and keeps it editable on failure", async () => {
    SaveSSHHost.mockReset().mockRejectedValueOnce(new Error("Could not save this host")).mockResolvedValue(undefined);
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "SSH hosts" }));
    await fireEvent.click(await screen.findByRole("button", { name: /Web host/ }));
    await fireEvent.input(screen.getByLabelText("When to use"), { target: { value: "Inspect web logs" } });
    await fireEvent.click(screen.getByRole("tab", { name: "General" }));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not save this host");
    expect(screen.getByLabelText("When to use")).toHaveValue("Inspect web logs");
    expect(closeOverlay).not.toHaveBeenCalled();
    await fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    await waitFor(() => expect(closeOverlay).toHaveBeenCalled());
    expect(SaveSSHHost).toHaveBeenLastCalledWith("ops", expect.objectContaining({ name: "ops", agentNote: "Inspect web logs" }));
    expect(SaveSettings).toHaveBeenCalledTimes(1);
  });

  it("shows the team's concurrency ceiling as a hint and keeps the cap editable", async () => {
    TeamPolicy.mockResolvedValue({
      available: true, joined: true, org: "acme", version: 4, applied: true, note: "", keys: ["max_concurrency_hint"], summary: [],
      locked: [{ key: "max_concurrency_hint", label: "Global concurrency cap", value: "2", local: "5", configKey: "defaults.global_cap", field: "globalCap" }],
    });
    render(SettingsForm);
    await screen.findByLabelText("Total running agents");
    // max_concurrency is min(local, team): a lower local value still counts.
    expect(await screen.findByText(/Team ceiling 2 \(policy v4\)/)).toBeInTheDocument();
    const cap = screen.getByLabelText("Total running agents");
    expect(cap).toBeEnabled();
    expect(cap).toHaveValue(5);
    expect(screen.queryByText("Set by team policy v4")).not.toBeInTheDocument();
  });

  it("locks only the review providers' Enabled toggles under the team policy", async () => {
    TeamPolicy.mockResolvedValue({
      available: true, joined: true, org: "acme", version: 3, applied: true, note: "", keys: ["review_providers"], summary: [],
      locked: [{ key: "review_providers", label: "Review providers", value: "bot-watch", local: "none", configKey: "review.provider[].enabled", field: "reviewProviders" }],
    });
    const provider = {
      provider: "claude-session", enabled: false, onPrOpen: false, model: "", timeoutSeconds: 0, transports: ["lola"],
      githubInline: false, notify: false, sendToAgent: false, visible: false, fallback: [],
    };
    GetSettings.mockResolvedValue({ ...fakeDto, reviewProviders: [provider] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Review" }));
    expect(await screen.findByText("Set by team policy v3")).toBeInTheDocument();
    const card = within(await screen.findByRole("region", { name: "Claude review" }));
    await waitFor(() => expect(card.getByRole("checkbox", { name: "Use Claude" })).toBeDisabled());
    await fireEvent.click(card.getByRole("button", { name: "Claude settings" }));
    // The details stay drawn and usable: they are the member's own settings.
    const advanced = card.getByRole("button", { name: "Advanced settings" });
    expect(advanced).toBeEnabled();
    await fireEvent.click(advanced);
    expect(advanced).toHaveAttribute("aria-expanded", "true");
    expect(card.getByLabelText("Timeout (seconds)")).toBeEnabled();
    const actions = within(card.getByRole("complementary", { name: "Claude review actions" }));
    expect(actions.getByRole("checkbox", { name: "Commit status gate" })).toBeEnabled();
    // Adding the local entry is how a member fills a locked-on kind's author.
    expect(screen.getByRole("button", { name: "Add reviewer" })).toBeEnabled();
  });

  it("opens the Team hub tab with the join form before joining", async () => {
    GetSettings.mockResolvedValue({ ...fakeDto, hubAcceptKinds: [], hubMaxClaimsPerDay: 4, hubRequireSandbox: true, hubPollSeconds: 300, hubApplyPolicy: true, hubTrustedKeys: [] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Team hub" }));
    expect(await screen.findByLabelText("Invite")).toBeInTheDocument();
  });

  it("saves a hub rule at once, so the overlay is not dirty and its Save agrees", async () => {
    HubStatus.mockResolvedValue({ enabled: true, joined: true, org: "acme", claimsToday: 0, maxClaimsPerDay: 4, pendingOutcomes: 0, sessions: [] });
    GetSettings.mockResolvedValue({ ...fakeDto, hubAcceptKinds: [], hubMaxClaimsPerDay: 4, hubRequireSandbox: true, hubPollSeconds: 300, hubApplyPolicy: true, hubTrustedKeys: [] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Team hub" }));
    const claims = await screen.findByLabelText("Claims per day");
    await fireEvent.input(claims, { target: { value: "2" } });
    await fireEvent.change(claims);
    await waitFor(() => expect(SaveHubRules).toHaveBeenCalledWith(expect.objectContaining({ maxClaimsPerDay: 2 })));
    // Already written: closing does not ask to discard it.
    await fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(confirm.request).toBeNull();
    expect(closeOverlay).toHaveBeenCalled();
  });

  it("carries the saved hub rule in a later overlay Save", async () => {
    HubStatus.mockResolvedValue({ enabled: true, joined: true, org: "acme", claimsToday: 0, maxClaimsPerDay: 4, pendingOutcomes: 0, sessions: [] });
    GetSettings.mockResolvedValue({ ...fakeDto, hubAcceptKinds: [], hubMaxClaimsPerDay: 4, hubRequireSandbox: true, hubPollSeconds: 300, hubApplyPolicy: true, hubTrustedKeys: [] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Team hub" }));
    const claims = await screen.findByLabelText("Claims per day");
    await fireEvent.input(claims, { target: { value: "2" } });
    await fireEvent.change(claims);
    await waitFor(() => expect(SaveHubRules).toHaveBeenCalled());
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ hubMaxClaimsPerDay: 2, hubRequireSandbox: true });
  });

  it("blocks Save while a Team hub number field is cleared", async () => {
    HubStatus.mockResolvedValue({ enabled: true, joined: true, org: "acme", claimsToday: 0, maxClaimsPerDay: 4, pendingOutcomes: 0, sessions: [] });
    GetSettings.mockResolvedValue({ ...fakeDto, hubAcceptKinds: [], hubMaxClaimsPerDay: 4, hubRequireSandbox: true, hubPollSeconds: 300, hubApplyPolicy: true, hubTrustedKeys: [] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Team hub" }));
    await fireEvent.input(await screen.findByLabelText("Check every (seconds)"), { target: { value: "" } });
    expect(screen.getByText("Enter seconds from 60 to 900.")).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("tab", { name: "General" }));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(screen.getByLabelText("Check every (seconds)")).toHaveFocus());
    expect(SaveSettings).not.toHaveBeenCalled();
  });

  it("saves the daily budget and merge queue at once under the team's ceiling and lock", async () => {
    TeamLimits.mockResolvedValue({ budgetDaily: 5000, mergeQueue: true });
    TeamPolicy.mockResolvedValue({
      available: true, joined: true, org: "acme", version: 6, applied: true, note: "", keys: [], summary: [], escalateAfter: 0,
      locked: [
        { key: "budget_daily_weighted_tokens", label: "Daily token budget", value: "3000", local: "5000", configKey: "budget.daily_tokens", field: "budgetDaily", ceiling: true },
        { key: "merge_queue_enabled", label: "Merge queue", value: "false", local: "true", configKey: "merge_queue.enabled", field: "mergeQueue", ceiling: false },
      ],
    });
    render(SettingsForm);
    const budget = await screen.findByLabelText("Daily token budget");
    expect(budget).toHaveValue("5,000");
    // A ceiling: still editable, read as the team ceiling.
    expect(budget).toBeEnabled();
    expect(await screen.findByText("Team ceiling 3000 (policy v6)")).toBeInTheDocument();
    // A lock: the merge queue toggle is the team's.
    await waitFor(() => expect(screen.getByRole("checkbox", { name: /Merge approved/ })).toBeDisabled());
    expect(screen.getByText("Set by team policy v6")).toBeInTheDocument();
    await fireEvent.input(budget, { target: { value: "2000" } });
    await fireEvent.change(budget);
    await waitFor(() => expect(SaveTeamLimits).toHaveBeenCalledWith({ budgetDaily: 2000, mergeQueue: true }));
    expect(SaveSettings).not.toHaveBeenCalled();
  });

  it("folds summaries and status interpretation into one Assistants tab, off by default with a cost note", async () => {
    GetSettings.mockResolvedValue({ ...fakeDto, statusAgentAgent: "", statusAgentBin: "", statusAgentModel: "", statusAgentMinConfidence: 0.5, statusAgentIncludeTranscript: false });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Assistants" }));
    expect(screen.queryByRole("tab", { name: "Summaries" })).toBeNull();
    expect(screen.queryByRole("tab", { name: "Status interpretation" })).toBeNull();
    expect(document.querySelector("[data-assistants-cost]")).toHaveTextContent(/off by default.*tokens/);
    expect(screen.getByRole("checkbox", { name: "Summarize sessions" })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: "Interpret session status" })).not.toBeChecked();
    await fireEvent.click(screen.getByRole("checkbox", { name: "Interpret session status" }));
    expect(screen.getByRole("checkbox", { name: "Interpret session status" })).toBeChecked();
    expect(await screen.findByText("Frequency and limits")).toBeInTheDocument();
    expect(screen.getByLabelText("Min confidence")).toBeInTheDocument();
  });

  it("lands an old Summaries deep link on the Assistants tab", async () => {
    nav.overlayTab = "brain";
    try {
      render(SettingsForm);
      expect(await screen.findByRole("tab", { name: "Assistants" })).toHaveAttribute("aria-selected", "true");
    } finally {
      nav.overlayTab = "";
    }
  });

  it("saves a temporary shell directory selected with Browse", async () => {
    PickFolder.mockResolvedValue("/Users/me/Shell projects");
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("button", { name: "Browse for temporary shell directory" }));
    await waitFor(() => expect(screen.getByLabelText("Temporary shell directory")).toHaveValue("/Users/me/Shell projects"));
    expect(PickFolder).toHaveBeenCalledWith("");
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ temporaryDirectory: "/Users/me/Shell projects" });
  });

  it("saves the global PR comment automation default", async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Project defaults" }));
    await fireEvent.click(screen.getByRole("checkbox", { name: "Automatically address and resolve PR comments" }));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({autoPRComments: true});
  });

  it("says whether anything is unsaved and offers Save only then", async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Notifications" }));
    expect(screen.getByText("No unsaved changes")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Close" })).toBeEnabled();
    await fireEvent.click(screen.getByLabelText("Desktop notifications"));
    expect(screen.getByText("Unsaved changes")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled();
  });

  it("keeps immediate controls separate from the settings draft across sections", async () => {
    TeamLimits.mockResolvedValue({ budgetDaily: 5000, mergeQueue: true });
    render(SettingsForm);
    const limits = within(await screen.findByRole("complementary", { name: "Workspace limits" }));
    expect(await limits.findByLabelText("Daily token budget")).toHaveValue("5,000");
    expect(limits.queryByLabelText("Total running agents")).toBeNull();

    const content = screen.getByRole("region", { name: "Settings content" });
    content.scrollTop = 90;
    await fireEvent.click(screen.getByRole("tab", { name: "Project defaults" }));
    expect(content.scrollTop).toBe(0);
    const permissions = within(screen.getByRole("complementary", { name: "Project permissions" }));
    expect(permissions.getByLabelText("Require plan")).toBeInTheDocument();
    expect(screen.getByLabelText("Symlinks")).toHaveValue(".env");
    expect(WorkspaceLabels).not.toHaveBeenCalled();
    expect(screen.queryByRole("complementary", { name:"Pickup rules" })).toBeNull();
    await fireEvent.click(screen.getByRole("button", {name:"Linear pickup"}));
    expect(screen.getByRole("heading",{name:"Linear pickup"})).toHaveFocus();
    const pickup = within(screen.getByRole("complementary", { name: "Pickup rules" }));
    expect(pickup.getByLabelText(PICKUP_FIELDS.matchMode)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    expect(SaveTeamLimits).not.toHaveBeenCalled();
  });

  it("supports vertical keyboard navigation without dirtying settings", async () => {
    render(SettingsForm);
    const general = await screen.findByRole("tab", { name: "General" });
    expect(screen.getByRole("tablist")).toHaveAttribute("aria-orientation", "vertical");
    await fireEvent.keyDown(general, { key: "ArrowDown" });
    const managers = screen.getByRole("tab", { name: "Work & managers" });
    expect(managers).toHaveFocus();
    await fireEvent.keyDown(managers, { key: "ArrowDown" });
    const project = screen.getByRole("tab", { name: "Project defaults" });
    expect(project).toHaveFocus();
    expect(project).toHaveAttribute("aria-selected", "true");
    await fireEvent.keyDown(project, { key: "End" });
    expect(screen.getByRole("tab", { name: "Assistants" })).toHaveFocus();
    await fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(closeOverlay).toHaveBeenCalled();
  });

  it("uses a compact section picker when settings have little horizontal space", async () => {
    const width=vi.spyOn(HTMLElement.prototype,"clientWidth","get").mockReturnValue(480);
    try {
      render(SettingsForm);
      const picker=await screen.findByRole("combobox",{name:"Settings sections"});
      expect(screen.queryByRole("tablist")).toBeNull();
      await fireEvent.change(picker,{target:{value:"work"}});
      expect(await screen.findByRole("heading",{name:"Work & managers"})).toBeVisible();
      expect(await screen.findByRole("button",{name:"Set up Lola"})).toBeVisible();
      expect(screen.getByRole("button",{name:"Save"})).toBeDisabled();
    } finally { width.mockRestore(); }
  });

  it("opens workspace manager setup from a deep link without saving or fetching Linear labels",async()=>{
    nav.overlayTab="work";
    try {
      render(SettingsForm);
      expect(await screen.findByRole("tab",{name:"Work & managers"})).toHaveAttribute("aria-selected","true");
      const updates=within(screen.getByRole("complementary",{name:"Manager updates"}));
      expect(updates.getByLabelText("In-app notifications")).toBeVisible();
      await fireEvent.click(await screen.findByRole("button",{name:"Set up Lola"}));
      expect(confirm.request).toBeNull();
      expect(closeOverlay).toHaveBeenCalledBefore(goWork);
      expect(work.page).toBe("settings");
      expect(work.managerID).toBe("lola");
      expect(work.ruleTarget).toBeUndefined();
      expect(SaveSettings).not.toHaveBeenCalled();
      expect(WorkspaceLabels).not.toHaveBeenCalled();
    } finally { nav.overlayTab=""; }
  });

  it("keeps settings on cancel and opens the requested manager’s rules only after discarding edits",async()=>{
    ReadWork.mockResolvedValue(JSON.stringify({version:2,managers:[
      {id:"security",name:"Security",all:true,rev:1,ticketRules:[{
        id:"security-fixes",enabled:true,mode:"merge",labels:["Dependencies"],files:["go.sum"],
        destination:{repository:"api",agent:"codex",branch:"main",token:"verified"},
      }]},
    ]}));
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab",{name:"Notifications"}));
    await fireEvent.click(screen.getByLabelText("Desktop notifications"));
    await fireEvent.click(screen.getByRole("button",{name:"Manager notifications"}));
    const rules=await screen.findByRole("button",{name:"Ticket rules for Security"});
    expect(rules).toHaveTextContent("1 active rule");
    await fireEvent.click(rules);
    expect(confirm.request?.title).toBe("Discard changes?");
    confirm.cancel();
    expect(closeOverlay).not.toHaveBeenCalled();
    expect(goWork).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole("button",{name:"Desktop and Slack"}));
    expect(screen.getByLabelText("Desktop notifications")).not.toBeChecked();
    await fireEvent.click(screen.getByRole("tab",{name:"Work & managers"}));
    const specific=await screen.findByRole("button",{name:"Edit rule for Security · API server · Dependencies"});
    expect(specific).toHaveTextContent("Merge after checks");
    await fireEvent.click(specific);
    confirm.accept();
    expect(closeOverlay).toHaveBeenCalledBefore(goWork);
    expect(work.managerID).toBe("security");
    expect(work.ruleTarget).toMatchObject({rule:"security-fixes"});
    expect(SaveSettings).not.toHaveBeenCalled();
  });

  it("preserves summary tuning while the feature is disabled", async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Assistants" }));
    expect(screen.queryByLabelText("Model")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("checkbox", { name: "Summarize sessions" }));
    expect(screen.getByLabelText("Custom Model")).toHaveValue("claude-x");
    await fireEvent.click(screen.getByRole("checkbox", { name: "Summarize sessions" }));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ brainEnabled: false, brainModel: "claude-x", brainTimeout: 30 });
  });

  it("saves the plan-approval default from Project defaults", async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Project defaults" }));
    await fireEvent.click(screen.getByRole("checkbox", { name: "Require plan" }));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ requirePlan: true });
  });

  it("edits the Linear agent and stores its secrets write-only", async () => {
    LinearAgentSecrets.mockReset().mockResolvedValue({ clientSecret: false, token: false, webhookSecret: false });
    SetLinearAgentSecret.mockReset().mockResolvedValue(undefined);
    GetSettings.mockResolvedValue({ ...fakeDto, linearAgentEnabled: false, linearAgentClientId: "", linearAgentPollInterval: "", linearAgentRedirectPort: 0, linearAgentWebhookListen: "" });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Linear agent" }));
    expect(await screen.findByText(/Not installed/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("checkbox", { name: "Enabled" }));
    expect(screen.getByRole("alert")).toHaveTextContent("client ID is required");
    await fireEvent.input(screen.getByPlaceholderText("OAuth application client ID"), { target: { value: "cid" } });

    const credentials = within(screen.getByRole("complementary", { name: "Linear agent credentials" }));
    const secret = credentials.getByLabelText("Client secret");
    await fireEvent.input(secret, { target: { value: "s3cret" } });
    const saves = screen.getAllByRole("button", { name: "Save" });
    await fireEvent.click(saves[0]); // the secret row's Save, not the overlay's
    await waitFor(() => expect(SetLinearAgentSecret).toHaveBeenCalledWith("client", "s3cret"));
    await waitFor(() => expect(secret).toHaveValue(""));
    expect(SaveSettings).not.toHaveBeenCalled(); // a secret never rides the form

    await fireEvent.click(saves[saves.length - 1]);
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    const sent = SaveSettings.mock.calls[0][0];
    expect(sent).toMatchObject({ linearAgentEnabled: true, linearAgentClientId: "cid" });
    expect(JSON.stringify(sent)).not.toContain("s3cret");
  });

  it("loads settings on mount and binds fields on the Defaults tab", async () => {
    render(SettingsForm);
    expect(await screen.findByDisplayValue("60s")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    // The shared provider selector reflects the loaded default.
    expect(screen.getByLabelText("Default agent")).toHaveValue("codex");
  });

  it("switches status providers with their own model and executable drafts", async () => {
    GetSettings.mockResolvedValue({ ...fakeDto, statusAgentEnabled: true, statusAgentIncludeTranscript: false, statusAgentAgent: "", statusAgentBin: "/opt/claude", statusAgentModel: "sonnet" });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Assistants" }));
    expect(screen.getByLabelText("Provider")).toHaveValue("claude");
    await fireEvent.change(screen.getByLabelText("Provider"), { target: { value: "codex" } });
    expect(screen.getByRole("option", { name: "GPT-6 Astra" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Sonnet · balanced" })).not.toBeInTheDocument();
    await fireEvent.change(screen.getByLabelText("Model"), { target: { value: "custom" } });
    await fireEvent.input(screen.getByLabelText("Custom Model"), { target: { value: "my-codex-model" } });
    await fireEvent.change(screen.getByLabelText("Provider"), { target: { value: "claude" } });
    expect(screen.getByLabelText("Custom Binary")).toHaveValue("/opt/claude");
    expect(screen.getByLabelText("Model")).toHaveDisplayValue("Sonnet · balanced");
    await fireEvent.change(screen.getByLabelText("Provider"), { target: { value: "codex" } });
    expect(screen.getByLabelText("Custom Model")).toHaveValue("my-codex-model");
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ statusAgentAgent: "codex", statusAgentModel: "my-codex-model", statusAgentBin: "" });
  });

  it("tabs the sections instead of stacking them", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    // The provider-catalog tab is "Review", not "CodeRabbit": it holds every
    // [[review.provider]] kind, claude-session included.
    for (const t of [
      "General",
      "Work & managers",
      "Linear pickup",
      "Project defaults",
      "Notifications",
      "Assistants",
      "Review",
      "Phones",
      "Appearance",
    ]) {
      expect(screen.getByRole("tab", { name: t })).toBeInTheDocument();
    }
    // Off-tab content isn't mounted…
    expect(
      screen.queryByText(/No reviewer yet/),
    ).not.toBeInTheDocument();
    // …until its tab is picked. This DTO has no [[review.provider]] entries, so
    // the tab must explain itself rather than showing bare kind buttons.
    await fireEvent.click(screen.getByRole("tab", { name: "Review" }));
    expect(screen.getByText(/No reviewer yet/)).toBeInTheDocument();
    // Every kind the BACKEND offers is addable — the list is not hardcoded here
    // or in the component, so a new review agent shows up on both sides at once.
    await waitFor(() => expect(ReviewKinds).toHaveBeenCalled());
    await fireEvent.click(screen.getByRole("button", { name: "Add reviewer" }));
    for (const k of reviewKinds) {
      expect(
        await screen.findByRole("button", { name: ({ "claude-session": "Claude", "codex-session": "Codex", "opencode-session": "OpenCode", "coderabbit-cli": "CodeRabbit CLI", "custom-cli": "Custom CLI", "coderabbit-watch": "CodeRabbit bot", "bot-watch": "Review bot" } as Record<string, string>)[k.kind] }),
      ).toBeInTheDocument();
    }
  });

  it('preserves each provider’s AI profiles while switching the editing context', async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole('tab',{name:'AI'}));
    expect(screen.getByLabelText('AI provider')).toHaveValue('codex');
    const actions = within(screen.getByRole('complementary', {name:'Action profiles'}));
    expect(actions.getByLabelText('Planning profile')).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('checkbox',{name:'Use these profiles for Codex'}));
    await fireEvent.change(screen.getByLabelText('Thorough model'),{target:{value:'custom'}});
    await fireEvent.input(screen.getByLabelText('Custom Thorough model'),{target:{value:'my-codex-model'}});
    await fireEvent.change(screen.getByLabelText('Conflict resolution profile'),{target:{value:'balanced'}});
    await fireEvent.change(screen.getByLabelText('AI provider'),{target:{value:'claude'}});
    expect(screen.getByLabelText('Thorough model')).toHaveDisplayValue('Opus · complex reasoning');
    await fireEvent.click(screen.getByRole('checkbox',{name:'Use these profiles for Claude Code'}));
    await fireEvent.change(screen.getByLabelText('AI provider'),{target:{value:'opencode'}});
    await fireEvent.change(screen.getByLabelText('Fast model'),{target:{value:'custom'}});
    await fireEvent.input(screen.getByLabelText('Custom Fast model'),{target:{value:'provider/fast'}});
    await fireEvent.change(screen.getByLabelText('AI provider'),{target:{value:'codex'}});
    expect(screen.getByLabelText('Custom Thorough model')).toHaveValue('my-codex-model');
    expect(screen.getByLabelText('Conflict resolution profile')).toHaveValue('balanced');
    await fireEvent.click(screen.getByRole('button',{name:/^save$/i}));
    await waitFor(()=>expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({agent:'codex',ai:{
      codex:{enabled:true,profiles:{thorough:{model:'my-codex-model'}},actions:{resolve:'balanced'}},
      claude:{enabled:true,profiles:{thorough:{model:'opus'}}},
      opencode:{enabled:false,profiles:{fast:{model:'provider/fast'}}},
    }});
  });

  it('saves multiline workspace commit instructions independently of provider profiles', async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole('tab', {name:'AI'}));
    const instructions = 'Use Conventional Commits.\nExplain why in the body.';
    await fireEvent.input(screen.getByLabelText('Commit instructions'), {target:{value:instructions}});
    await fireEvent.change(screen.getByLabelText('AI provider'), {target:{value:'claude'}});
    expect(screen.getByLabelText('Commit instructions')).toHaveValue(instructions);
    await fireEvent.click(screen.getByRole('button', {name:/^save$/i}));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledWith(expect.objectContaining({commitInstructions:instructions})));
  });

  it("clamps an unknown deep-linked tab id to Defaults instead of a blank pane", async () => {
    nav.overlayTab = "nope";
    try {
      render(SettingsForm);
      expect(await screen.findByDisplayValue("60s")).toBeInTheDocument();
      expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute(
        "aria-selected",
        "true",
      );
    } finally {
      nav.overlayTab = "";
    }
  });

  it("validates General limits before saving and focuses the invalid field", async () => {
    render(SettingsForm);
    const total = await screen.findByLabelText("Total running agents");
    for (const value of ["0", "1.5", ""]) {
      await fireEvent.input(total, { target: { value } });
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      expect(SaveSettings).not.toHaveBeenCalled();
      expect(total).toHaveAttribute("aria-invalid", "true");
      expect(total).toHaveFocus();
    }
    await fireEvent.input(total, { target: { value: "6" } });
    await fireEvent.input(screen.getByLabelText("Agents per project"), { target: { value: "0" } });
    expect(screen.getByText("Set a limit in each project.")).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ globalCap: 6, concurrencyCap: 0 });
  });

  it("retries workspace labels and preserves IDs entered during failure", async () => {
    WorkspaceLabels.mockRejectedValueOnce(new Error("offline"));
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Linear pickup" }));
    await screen.findByRole("button", { name: "Retry workspace labels" });
    await fireEvent.input(screen.getByLabelText("Blocked label"), { target: { value: "manual-label" } });
    await fireEvent.click(screen.getByRole("button", { name: "Retry workspace labels" }));
    await screen.findByRole("checkbox", { name: "agent" });
    // Once the picker loads, unmatched entries live in the free-text field.
    expect(screen.getByLabelText("Blocked label by name")).toHaveValue("manual-label");
    expect(WorkspaceLabels).toHaveBeenCalledTimes(2);
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0].blockedLabelId).toBe("manual-label");
  });

  it("offers workspace-label pickers for all three [defaults] label keys", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    // Lazy: nothing is fetched until the tab that needs it is opened.
    expect(WorkspaceLabels).not.toHaveBeenCalled();

    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );
    await waitFor(() => expect(WorkspaceLabels).toHaveBeenCalledTimes(1));

    // matchLabels is a checkbox list built from the workspace labels.
    expect(
      (await screen.findByRole("checkbox", {
        name: "agent",
      })) as HTMLInputElement,
    ).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "blocked" })).not.toBeChecked();
    // …and the two single-select keys are real selects, with a "(none)" option.
    for (const caption of [PICKUP_FIELDS.onSentSetLabel, "Blocked label"]) {
      const el = screen.getByLabelText(caption);
      expect(el.tagName).toBe("SELECT");
      expect(
        within(el).getByRole("option", { name: "(none)" }),
      ).toBeInTheDocument();
      expect(
        within(el).getByRole("option", { name: "agent" }),
      ).toBeInTheDocument();
    }
    // The team-scoped picker is never used for a workspace-wide default.
    expect(TeamMeta).not.toHaveBeenCalled();
  });

  it("toggling a workspace match label updates the saved list", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );

    await fireEvent.click(
      await screen.findByRole("checkbox", { name: "blocked" }),
    ); // add lab-2
    expect(screen.getByRole("checkbox", { name: "blocked" })).toBeChecked();

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({
      matchLabels: ["lab-1", "lab-2"],
    });
  });

  it("falls back to manual UUID entry when the workspace labels can't be loaded", async () => {
    WorkspaceLabels.mockRejectedValueOnce(new Error("no api key"));
    render(SettingsForm);
    await screen.findByDisplayValue("60s");

    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );

    expect(
      await screen.findByText(/Couldn’t load workspace labels/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText("Blocked label").tagName).toBe("INPUT");
    expect(screen.getByLabelText("Match labels")).toHaveAccessibleDescription(ENTRY_FORMAT["Match labels"]);
    expect(screen.getByLabelText("Match labels")).toHaveValue("lab-1"); // the textarea escape hatch
  });

  it("falls back to manual entry, and explains why, in a workspace with no organisation labels", async () => {
    WorkspaceLabels.mockResolvedValueOnce([]);
    render(SettingsForm);
    await screen.findByDisplayValue("60s");

    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );

    expect(
      await screen.findByText(/no organisation-level labels/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(PICKUP_FIELDS.onSentSetLabel).tagName).toBe("INPUT");
  });

  it("loads the workspace labels once, not on every visit to the tab", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");

    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );
    await waitFor(() => expect(WorkspaceLabels).toHaveBeenCalledTimes(1));
    await fireEvent.click(screen.getByRole("tab", { name: "Notifications" }));
    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );

    expect(WorkspaceLabels).toHaveBeenCalledTimes(1);
  });

  // --- remote ([remote], the phone listener) --------------------------------
  //
  // bind is a keyword OR an IP literal, and the picker can only offer the
  // keywords. These pin the half of that which is a data-loss bug rather than a
  // cosmetic one: a configured literal must survive a save of any other tab.

  it("offers the bind keywords the backend serves rather than a hardcoded list", async () => {
    RemoteBinds.mockResolvedValue([
      "off",
      "localhost",
      "lan",
      "all",
      "invented",
    ]);
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(screen.getByRole("tab", { name: "Phones" }));

    await waitFor(() => expect(RemoteBinds).toHaveBeenCalled());
    const sel = screen.getByLabelText("Reachable from") as HTMLSelectElement;
    const opts = [...sel.options].map((o) => o.value);
    expect(opts).toEqual([
      "off",
      "localhost",
      "lan",
      "all",
      "invented",
      "__literal",
    ]);
  });

  it("opens phone help without changing the checkbox or dirtying settings", async () => {
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Phones" }));
    const box = screen.getByRole("checkbox", { name: "Advertise on the local network" });
    expect(box).not.toBeChecked();
    expect(screen.queryByRole("note")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "More about Advertise on the local network" }));
    expect(screen.getByRole("note")).toHaveTextContent("no hostname or access key");
    expect(box).not.toBeChecked();
    await fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(closeOverlay).toHaveBeenCalled();
    expect(confirm.request).toBeNull();
  });

  it("carries the local-network advertisement, which is off until it is asked for", async () => {
    // A DISCLOSURE rather than a convenience: the service announces that this
    // machine runs coding agents and accepts remote control. It is reachable
    // from this form because the alternative is hand-editing config.toml —
    // which is where it lived when it shipped, and nobody found it.
    GetSettings.mockResolvedValue({ ...fakeDto, remoteEnabled: true });
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(screen.getByRole("tab", { name: "Phones" }));

    const box = await screen.findByRole("checkbox", { name: "Advertise on the local network" });
    expect(box).not.toBeChecked();

    await fireEvent.click(box);
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({
      remoteAdvertise: true,
    });
  });

  it("keeps a configured IP literal instead of coercing it to a keyword", async () => {
    GetSettings.mockResolvedValue({
      ...fakeDto,
      remoteEnabled: true,
      remoteBind: "192.168.1.20",
    });
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(screen.getByRole("tab", { name: "Phones" }));

    // The picker cannot show the literal, so the row hands over to a text input
    // carrying the real value — it is never silently rewritten.
    await waitFor(() => expect(RemoteBinds).toHaveBeenCalled());
    expect(await screen.findByDisplayValue("192.168.1.20")).toBeInTheDocument();

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({
      remoteBind: "192.168.1.20",
    });
  });

  it("switches to a literal on request and saves what was typed", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(screen.getByRole("tab", { name: "Phones" }));
    await waitFor(() => expect(RemoteBinds).toHaveBeenCalled());

    await fireEvent.change(screen.getByLabelText("Reachable from"), {
      target: { value: "__literal" },
    });
    await fireEvent.input(await screen.findByPlaceholderText("192.168.1.20"), {
      target: { value: "10.0.0.5" },
    });

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({
      remoteBind: "10.0.0.5",
    });
  });

  it("saves the listener toggle and port", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(screen.getByRole("tab", { name: "Phones" }));
    await waitFor(() => expect(RemoteBinds).toHaveBeenCalled());

    await fireEvent.click(screen.getByRole("checkbox", { name: "Allow phones to connect" }));
    await fireEvent.input(screen.getByLabelText("Port"), {
      target: { value: "7800" },
    });

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({
      remoteEnabled: true,
      remotePort: 7800,
    });
  });

  it("saves the relay checkbox with the rest of the form", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(screen.getByRole("tab", { name: "Phones" }));

    const box = screen.getByRole("checkbox", { name: "Reach this Mac away from home" });
    expect(box).toBeChecked();
    await fireEvent.click(box);
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings.mock.calls[0][0]).toMatchObject({ remoteRelay: false });
  });

  it("saves the dto with the list fields cleaned, flashes good, and closes the overlay", async () => {
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(
      screen.getByRole("tab", { name: "Project defaults" }),
    );
    await fireEvent.input(screen.getByLabelText("Post-create"), {
      target: { value: " make setup \n\n npm ci\n" },
    });

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

    await waitFor(() => expect(SaveSettings).toHaveBeenCalledTimes(1));
    expect(SaveSettings).toHaveBeenCalledWith(
      expect.objectContaining({
        globalCap: 5,
        agent: "codex",
        branchPrefix: "lola/",
        postCreate: ["make setup", "npm ci"], // trimmed, blanks dropped
        prioritySort: ["priority", "createdAt"],
      }),
    );
    expect(setFlash).toHaveBeenCalledWith("Settings saved", "good");
    expect(closeOverlay).toHaveBeenCalledTimes(1);
  });

  it("flashes bad and stays open when save fails", async () => {
    SaveSettings.mockRejectedValueOnce(new Error("boom"));
    render(SettingsForm);
    await screen.findByDisplayValue("60s");

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

    await waitFor(() =>
      expect(setFlash).toHaveBeenCalledWith(
        expect.stringContaining("boom"),
        "bad",
      ),
    );
    expect(closeOverlay).not.toHaveBeenCalled();
  });

  // priority_sort is an ORDERED chain over lola's own sort keys — not Linear
  // priorities, and nothing is fetched from Linear for it.
  it("picks priority-sort keys in order", async () => {
    // Start with no chain so the clicks below ADD in order rather than clearing
    // the fixture's existing selection.
    GetSettings.mockResolvedValue({ ...fakeDto, prioritySort: [] });
    render(SettingsForm);
    await screen.findByDisplayValue("60s"); // the form only renders once loaded
    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );

    await waitFor(() => expect(PrioritySortKeys).toHaveBeenCalled());
    // Click createdAt first, then priority — the reverse of the default.
    await fireEvent.click(
      await screen.findByRole("button", { name: /Creation time/ }),
    );
    await fireEvent.click(
      await screen.findByRole("button", { name: /Priority highest/ }),
    );

    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls.at(-1)?.[0].prioritySort).toEqual([
      "createdAt",
      "priority",
    ]);
  });

  it("falls back to text entry when the sort keys cannot be read", async () => {
    PrioritySortKeys.mockRejectedValue(new Error("nope"));
    render(SettingsForm);
    await screen.findByDisplayValue("60s");
    await fireEvent.click(
      screen.getByRole("tab", { name: "Linear pickup" }),
    );

    await waitFor(() => expect(PrioritySortKeys).toHaveBeenCalled());
    expect(await screen.findByLabelText("Priority sort")).toBeInTheDocument();
  });

  it("adds independent specialists on the same provider and saves their scopes", async () => {
    const provider = { provider: "codex-session", enabled: true, model: "", transports: ["lola"], onPrOpen: false, sendToAgent: false, notify: false, githubInline: false, visible: false };
    GetSettings.mockResolvedValue({ ...fakeDto, reviewProviders: [provider], reviewProfiles: [], reviewSpecialties: [
      { kind: "backend", label: "Backend", rubric: "Check persistence and concurrency.", artifacts: [] },
      { kind: "uiux", label: "UI/UX", rubric: "Check interaction and accessibility.", artifacts: ["screenshot", "interaction"] },
    ] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Review" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Backend" })).toBeEnabled());
    await fireEvent.click(screen.getByRole("button", { name: "Backend" }));
    const backend = within(screen.getByRole("group", { name: "backend settings" }));
    expect(backend.getByLabelText("ID")).not.toBeVisible();
    expect(backend.getByLabelText("Provider")).toHaveValue("codex-session");
    expect(backend.getByLabelText("Enabled")).not.toBeChecked();
    await fireEvent.click(backend.getByLabelText("Enabled"));
    await fireEvent.click(backend.getByLabelText("Review when a pull request opens"));
    await fireEvent.click(backend.getByRole("button", { name: /Rubric and scope/ }));
    await fireEvent.input(backend.getByLabelText("Path prefixes"), { target: { value: "internal\nbackend" } });
    await fireEvent.click(screen.getByRole("button", { name: "UI/UX" }));
    const ui = within(screen.getByRole("group", { name: "uiux settings" }));
    expect(ui.getByLabelText("Provider")).toHaveValue("codex-session");
    expect(ui.getByText(/Required evidence: screenshot, interaction/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls.at(-1)?.[0].reviewProfiles).toEqual([
      expect.objectContaining({ id: "backend", provider: "codex-session", enabled: true, on_pr_open: true, paths: ["internal", "backend"] }),
      expect.objectContaining({ id: "uiux", provider: "codex-session", enabled: false }),
    ]);
  });

  it("preserves existing specialist fields and shows failed saves", async () => {
    const specialist = { id: "api-review", kind: "backend", provider: "codex-session", version: "custom-2", enabled: true, required: true, on_pr_open: false, projects: ["nori"], paths: ["src/api"], artifacts: ["contract-test"], rubric: "Check tenant isolation", timeout_seconds: 400, max_rounds: 2 };
    GetSettings.mockResolvedValue({ ...fakeDto, reviewProviders: [], reviewProfiles: [specialist], reviewSpecialties: [{ kind: "backend", label: "Backend", rubric: "Check contracts", artifacts: [] }] });
    SaveSettings.mockRejectedValueOnce(new Error("specialist requires an enabled agent provider"));
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Review" }));
    await fireEvent.click(screen.getByText("Backend", { selector: "summary span.font-medium" }));
    const group = within(screen.getByRole("group", { name: "api-review settings" }));
    expect(group.getByLabelText("Enabled")).toBeEnabled();
    expect(group.getByText(/provider is unavailable or disabled/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    expect(await screen.findByText("specialist requires an enabled agent provider")).toBeInTheDocument();
    expect(SaveSettings.mock.calls.at(-1)?.[0].reviewProfiles).toEqual([specialist]);
    await fireEvent.click(group.getByLabelText("Enabled"));
    expect(group.getByLabelText("Enabled")).toBeDisabled();
  });

  it("removes the last specialist explicitly without removing its provider", async () => {
    GetSettings.mockResolvedValue({ ...fakeDto, reviewProviders: [{ provider: "codex-session", enabled: true, onPrOpen: false, sendToAgent: false, notify: false, githubInline: false, visible: false }], reviewProfiles: [{ id: "backend", kind: "backend", provider: "codex-session", version: "1", enabled: false, required: false, on_pr_open: false }], reviewSpecialties: [{ kind: "backend", label: "Backend", artifacts: [] }] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Review" }));
    await fireEvent.click(screen.getByText("Backend", { selector: "summary span.font-medium" }));
    await fireEvent.click(screen.getByRole("button", { name: "Remove specialist backend" }));
    expect(screen.getByText(/No specialists configured/)).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls.at(-1)?.[0].reviewProfiles).toEqual([]);
    expect(SaveSettings.mock.calls.at(-1)?.[0].reviewProviders).toHaveLength(1);
  });

  it("collapses disabled review cards without losing their configuration", async () => {
    const provider = {
      provider: "claude-session", enabled: false, onPrOpen: false,
      model: "private/model", timeoutSeconds: 420, transports: ["lola", "github"],
      githubInline: false, notify: false, sendToAgent: false, visible: false,
      fallback: ["codex-session"],
    };
    GetSettings.mockResolvedValue({ ...fakeDto, reviewProviders: [provider] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Review" }));
    const card = within(await screen.findByRole("region", { name: "Claude review" }));
    expect(card.queryByLabelText("Model")).not.toBeInTheDocument();
    await fireEvent.click(card.getByRole("checkbox", { name: "Use Claude" }));
    expect(card.getByLabelText("Custom Model")).toHaveValue("private/model");
    // A DTO without githubStatus (an older daemon build) renders it off.
    expect(card.getByRole("checkbox", { name: "Commit status gate" })).not.toBeChecked();
    const advanced = card.getByRole("button", { name: "Advanced settings" });
    expect(advanced).toHaveAttribute("aria-expanded", "false");
    const advancedPanel = document.getElementById(advanced.getAttribute("aria-controls")!)!;
    expect(advancedPanel).not.toBeVisible();
    await fireEvent.click(advanced);
    expect(advanced).toHaveAttribute("aria-expanded", "true");
    expect(advancedPanel).toBeVisible();
    await fireEvent.click(card.getByRole("checkbox", { name: "Use Claude" }));
    expect(card.queryByLabelText("Model")).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls.at(-1)?.[0].reviewProviders).toEqual([provider]);
  });

  it("saves the commit status gate toggle", async () => {
    const provider = {
      provider: "codex-session", enabled: true, onPrOpen: true, model: "", timeoutSeconds: 900,
      transports: ["lola", "github"], githubInline: true, githubStatus: false,
      notify: true, sendToAgent: true, visible: true, fallback: [],
    };
    GetSettings.mockResolvedValue({ ...fakeDto, reviewProviders: [provider] });
    render(SettingsForm);
    await fireEvent.click(await screen.findByRole("tab", { name: "Review" }));
    const card = within(await screen.findByRole("region", { name: "Codex review" }));
    // Folded, the row still says when it runs and where the findings go.
    expect(card.getByText("Reviews when a pull request opens, tells the agent, you and GitHub")).toBeInTheDocument();
    await fireEvent.click(card.getByRole("button", { name: "Codex settings" }));
    await fireEvent.click(card.getByRole("checkbox", { name: "Commit status gate" }));
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
    expect(SaveSettings.mock.calls.at(-1)?.[0].reviewProviders[0].githubStatus).toBe(true);
  });

  // The github transport is the only sink with two shapes, so the choice between
  // them appears only once github is actually selected — and defaults to the
  // resolvable-threads one.
  describe("review provider github shape", () => {
    const inlineBox = () =>
      screen.queryByRole("checkbox", { name: /Inline PR threads/ });

    async function openClaudeProvider() {
      render(SettingsForm);
      await screen.findByDisplayValue("60s");
      await fireEvent.click(screen.getByRole("tab", { name: "Review" }));
      await fireEvent.click(screen.getByRole("button", { name: "Add reviewer" }));
      await fireEvent.click(
        screen.getByRole("button", { name: "Claude" }),
      );
      // A reviewer just added comes unfolded.
      expect(screen.getByRole("button", { name: "Claude settings" })).toHaveAttribute("aria-expanded", "true");
    }

    it("hides the shape toggle until the github transport is picked", async () => {
      await openClaudeProvider();
      expect(inlineBox()).not.toBeInTheDocument();

      await fireEvent.click(screen.getByRole("checkbox", { name: "Post on GitHub" }));
      expect(inlineBox()).toBeChecked();
    });

    it("saves the opt-out back to the provider", async () => {
      await openClaudeProvider();
      await fireEvent.click(screen.getByRole("checkbox", { name: "Post on GitHub" }));
      await fireEvent.click(inlineBox()!);

      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
      const saved = SaveSettings.mock.calls.at(-1)?.[0].reviewProviders ?? [];
      const claude = saved.find((p: any) => p.provider === "claude-session");
      expect(claude.transports).toContain("github");
      expect(claude.githubInline).toBe(false);
    });
  });

  // The fixture above stands in for ConfigService.ReviewKinds(). It is the ONE
  // hardcoded copy of the kind catalog left in the frontend, and it exists only
  // so the component can be rendered without a backend — so pin it against the
  // Go source, the same way the theme ids are pinned. Without this a review
  // agent added on the Go side would keep every test green while the app never
  // offered it.
  it("mocks exactly the provider kinds internal/config defines", () => {
    const go = readFileSync(
      process.cwd() + "/../../internal/config/reviewprovider.go",
      "utf8",
    ) as string;
    const block = /var provKinds = \[\]provKind\{([^}]*)\}/.exec(go);
    expect(
      block,
      "provKinds not found in internal/config/reviewprovider.go",
    ).not.toBeNull();
    // The list names the CONSTANTS, so resolve each to its string value.
    const consts = new Map(
      [...go.matchAll(/(prov[A-Za-z]+)\s+provKind = "([^"]+)"/g)].map((m) => [
        m[1],
        m[2],
      ]),
    );
    const goKinds = block![1]
      .split(",")
      .map((x) => x.trim())
      .filter(Boolean)
      .map((name) => consts.get(name));
    expect(goKinds).toEqual(reviewKinds.map((k) => k.kind));
  });

  // The form seeds a newly-added provider with three defaults copied from
  // internal/config. Pin them, or a changed Go default silently leaves the app
  // creating providers with the old one.
  it("seeds new providers with the defaults internal/config resolves", () => {
    const go = readFileSync(
      process.cwd() + "/../../internal/config/review.go",
      "utf8",
    ) as string;
    const num = (name: string) => {
      const m = new RegExp(`const ${name} = (\\d+)`).exec(go);
      expect(
        m,
        `${name} not found in internal/config/review.go`,
      ).not.toBeNull();
      return Number(m![1]);
    };
    const str = (name: string) => {
      const m = new RegExp(`const ${name} = "([^"]*)"`).exec(go);
      expect(
        m,
        `${name} not found in internal/config/review.go`,
      ).not.toBeNull();
      return m![1];
    };
    const svelte = readFileSync(
      process.cwd() + "/src/lib/views/SettingsForm.svelte",
      "utf8",
    ) as string;
    const ts = (name: string) => {
      const m = new RegExp(`const ${name} = "?([^";\n]+)"?;`).exec(svelte);
      expect(m, `${name} not found in SettingsForm.svelte`).not.toBeNull();
      return m![1];
    };
    expect(ts("DEFAULT_BASE_FLAG")).toBe(str("DefaultReviewBaseFlag"));
    expect(Number(ts("DEFAULT_PASS_TIMEOUT"))).toBe(
      num("DefaultReviewTimeoutSeconds"),
    );
    expect(Number(ts("DEFAULT_AGENT_TIMEOUT"))).toBe(
      num("DefaultClaudeReviewTimeoutSeconds"),
    );
  });

  // The theme is the only setting with a live preview, and the only one that is
  // not carried on the SettingsDTO: [ui] is presentation rather than a
  // [defaults] key, and ConfigService.SetTheme is its sole writer.
  describe("appearance", () => {
    const swatch = (label: RegExp) =>
      screen.getByRole("button", { name: label });

    async function openAppearance() {
      render(SettingsForm);
      await screen.findByDisplayValue("60s");
      await fireEvent.click(screen.getByRole("tab", { name: "Appearance" }));
      await waitFor(() => expect(Themes).toHaveBeenCalled());
    }

    it("offers every flavor by name, drawn in its own palette, with the live one marked", async () => {
      await openAppearance();
      for (const label of ["Mocha", "Macchiato", "Frappé", "Latte"]) {
        expect(
          screen.getByRole("button", { name: new RegExp(label) }),
        ).toBeInTheDocument();
      }
      // Midnight is DEFAULT_THEME_ID, so it is the live flavor on boot.
      expect(swatch(/Midnight/)).toHaveAttribute("aria-pressed", "true");
      expect(swatch(/Latte/)).toHaveAttribute("aria-pressed", "false");
      // Each option previews itself: latte's card is painted latte base, not the
      // app's current (mocha) surface, and carries a row of colour chips.
      // (jsdom normalises the hex we write into rgb() when parsing `style`.)
      expect((swatch(/Latte/) as HTMLElement).style.backgroundColor).toBe(
        "rgb(247, 248, 252)",
      ); // #f7f8fc
      expect(
        swatch(/Latte/).querySelectorAll("span[style*='background']"),
      ).toHaveLength(9);
    });

    it("previewing a flavor repaints the app immediately and persists nothing", async () => {
      await openAppearance();
      await fireEvent.click(swatch(/Latte/));

      expect(appearance.id).toBe("catppuccin-latte");
      expect(document.documentElement.dataset.theme).toBe("catppuccin-latte");
      expect(
        document.documentElement.style.getPropertyValue("--color-panel"),
      ).toBe("#f7f8fc");
      expect(swatch(/Latte/)).toHaveAttribute("aria-pressed", "true");
      // The point of a preview: config.toml is untouched until save.
      expect(SetTheme).not.toHaveBeenCalled();
      expect(SaveSettings).not.toHaveBeenCalled();
    });

    it("saves system mode and its separately filtered light/dark choices", async () => {
      await openAppearance();
      await fireEvent.click(screen.getByRole("checkbox", { name: "Follow system appearance" }));
      const light = within(screen.getByRole("group", { name: "Light theme" }));
      const dark = within(screen.getByRole("group", { name: "Dark theme" }));
      expect(light.queryByRole("button", { name: "Midnight" })).toBeNull();
      expect(dark.queryByRole("button", { name: "One Light" })).toBeNull();
      await fireEvent.click(light.getByRole("button", { name: "One Light" }));
      await fireEvent.click(dark.getByRole("button", { name: "Frappé" }));
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      await waitFor(() => expect(SetAppearance).toHaveBeenCalledWith({ theme: DEFAULT_THEME_ID, followSystem: true, lightTheme: "one-light", darkTheme: "catppuccin-frappe" }));
      expect(SetTheme).not.toHaveBeenCalled();
    });

    it("cancel restores the saved system mode and pair", async () => {
      appearance.preview({ theme: "catppuccin-mocha", followSystem: true, lightTheme: "one-light", darkTheme: "catppuccin-frappe" });
      const saved = appearance.snapshot();
      await openAppearance();
      await fireEvent.click(within(screen.getByRole("group", { name: "Dark theme" })).getByRole("button", { name: "Midnight" }));
      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));
      expect(appearance.snapshot()).toEqual(saved);
      expect(SetAppearance).not.toHaveBeenCalled();
    });

    it("saves the previewed flavor through SetTheme, never as a settings field", async () => {
      await openAppearance();
      await fireEvent.click(swatch(/Frappé/));
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() =>
        expect(SetTheme).toHaveBeenCalledWith("catppuccin-frappe"),
      );
      expect(SaveSettings.mock.calls[0][0]).not.toHaveProperty("theme");
      await waitFor(() => expect(setFlash).toHaveBeenCalledWith("Settings saved", "good"));
      expect(closeOverlay).toHaveBeenCalledTimes(1);
    });

    it("caches the saved flavor so the next launch paints it on the first frame", async () => {
      // The regression: save used to call ConfigService.SetTheme directly,
      // which wrote config.toml but left the localStorage cache on the OLD
      // flavor. appearance.init() paints from that cache before the bridge can
      // answer, so the launch immediately after a theme change — the one where
      // it matters — flashed the previous colours. Routing the save through
      // appearance.commit() is what closes it.
      localStorage.setItem("lola.theme", DEFAULT_THEME_ID);
      await openAppearance();
      await fireEvent.click(swatch(/Frappé/));
      expect(localStorage.getItem("lola.theme")).toBe(DEFAULT_THEME_ID); // preview caches nothing

      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      await waitFor(() =>
        expect(localStorage.getItem("lola.theme")).toBe("catppuccin-frappe"),
      );
    });

    it("caches nothing when the write fails, so the cache cannot lead config.toml", async () => {
      localStorage.setItem("lola.theme", DEFAULT_THEME_ID);
      SetTheme.mockRejectedValueOnce(new Error("read-only config"));
      await openAppearance();
      await fireEvent.click(swatch(/Frappé/));
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() =>
        expect(setFlash).toHaveBeenCalledWith(
          expect.stringContaining("read-only config"),
          "bad",
        ),
      );
      expect(localStorage.getItem("lola.theme")).toBe(DEFAULT_THEME_ID);
      expect(closeOverlay).not.toHaveBeenCalled();
    });

    it("sets where sessions open at once, and leaves it out of the form's save", async () => {
      await openAppearance();
      const view = within(screen.getByRole("complementary", { name: "Session display" }));
      const group = view.getByRole("group", { name: "Open sessions in" });
      await fireEvent.click(within(group).getByRole("button", { name: "Terminal" }));
      expect(terms.globalView).toBe("terminal");
      expect(localStorage.getItem("lola.session.view")).toBe("terminal");
      await fireEvent.click(within(group).getByRole("button", { name: "Conversation" }));
      expect(terms.globalView).toBe("conversation");
    });

    it("writes no theme at all when the appearance tab was never touched", async () => {
      await openAppearance();
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      await waitFor(() => expect(SaveSettings).toHaveBeenCalled());
      expect(SetTheme).not.toHaveBeenCalled();
    });

    it("cancel reverts the preview to the persisted flavor", async () => {
      await openAppearance();
      await fireEvent.click(swatch(/Macchiato/));
      expect(appearance.id).toBe("catppuccin-macchiato");

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));

      expect(appearance.id).toBe(DEFAULT_THEME_ID);
      expect(document.documentElement.dataset.theme).toBe(DEFAULT_THEME_ID);
      expect(SetTheme).not.toHaveBeenCalled();
      expect(closeOverlay).toHaveBeenCalledTimes(1);
    });

    it("keeps the saved flavor painted when the form goes away", async () => {
      const { unmount } = render(SettingsForm);
      await screen.findByDisplayValue("60s");
      await fireEvent.click(screen.getByRole("tab", { name: "Appearance" }));
      await waitFor(() => expect(Themes).toHaveBeenCalled());
      await fireEvent.click(swatch(/Latte/));
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      await waitFor(() => expect(closeOverlay).toHaveBeenCalled());
      unmount();
      await Promise.resolve();
      expect(document.documentElement.dataset.theme).toBe("catppuccin-latte");
    });

    it("reverts on any close path, not just the cancel button", async () => {
      // Escape, the backdrop and the close the overlay too, so the revert
      // hangs off the lifecycle — none of them can strand a preview.
      const { unmount } = render(SettingsForm);
      await screen.findByDisplayValue("60s");
      await fireEvent.click(screen.getByRole("tab", { name: "Appearance" }));
      await waitFor(() => expect(Themes).toHaveBeenCalled());
      await fireEvent.click(swatch(/Latte/));
      expect(appearance.id).toBe("catppuccin-latte");

      unmount();
      await Promise.resolve();

      expect(appearance.id).toBe(DEFAULT_THEME_ID);
      expect(document.documentElement.dataset.theme).toBe(DEFAULT_THEME_ID);
    });

    it("offers only what the daemon accepts, in the frontend's own dark→light order", async () => {
      // config.UIThemes is the authority on MEMBERSHIP — offering an id it drops
      // would build a picker that fails on save. Order stays ours: the Go list
      // runs light→dark, and adopting it would reflow the grid mid-open.
      Themes.mockResolvedValueOnce([
        "catppuccin-latte",
        "catppuccin-mocha",
        "catppuccin-unknown",
      ]);
      await openAppearance();

      expect(
        screen.queryByRole("button", { name: /Macchiato/ }),
      ).not.toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: /unknown/i }),
      ).not.toBeInTheDocument();
      const following = swatch(/Mocha/).compareDocumentPosition(
        swatch(/Latte/),
      );
      expect(following & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it("falls back to the built-in list when the bridge cannot enumerate", async () => {
      // A desktop binary predating ConfigService.Themes answers `unknown cmd`;
      // an empty grid would be a worse outcome than a slightly stale list.
      Themes.mockRejectedValueOnce(new Error("unknown cmd"));
      await openAppearance();

      for (const label of ["Mocha", "Macchiato", "Frappé", "Latte"]) {
        expect(
          screen.getByRole("button", { name: new RegExp(label) }),
        ).toBeInTheDocument();
      }
    });

    it("offers exactly the ids internal/config accepts", async () => {
      // The picker enumerates over the bridge at runtime, but the fallback list
      // and every flavor's palette are compiled in, so the two sides can still
      // drift within a build. Compare against the Go source directly.
      const go = readFileSync(
        process.cwd() + "/../../internal/config/ui.go",
        "utf8",
      ) as string;
      const block = /var UIThemes = \[\]string\{([^}]*)\}/.exec(go);
      expect(
        block,
        "config.UIThemes not found in internal/config/ui.go",
      ).not.toBeNull();
      const goIds = [...block![1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
      expect(goIds.slice().sort()).toEqual(THEME_IDS.slice().sort());
    });
  });

  // A mis-click on the dim backdrop — or a stray Escape — after editing across
  // tabs must not silently drop the edits. All four close paths (backdrop, ✕,
  // Escape, this cancel button) run one requestClose, so the footer cancel stands
  // in for them. Dirty is keyed off the DTO; a theme-only preview is not counted
  // (it reverts on close on its own — see the appearance tests above).
  describe("unsaved-changes guard", () => {
    it("closes a pristine form immediately, with no prompt", async () => {
      render(SettingsForm);
      await screen.findByDisplayValue("60s"); // fully loaded

      await fireEvent.click(screen.getByRole("button", { name: /^Close$/ }));

      expect(closeOverlay).toHaveBeenCalledTimes(1);
      expect(confirm.request).toBeNull();
    });

    it("prompts before discarding an edited form and does NOT close until confirmed", async () => {
      render(SettingsForm);
      const poll = await screen.findByDisplayValue("60s");
      await fireEvent.change(poll, { target: { value: "0" } });

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));

      expect(confirm.request?.title).toBe("Discard changes?");
      expect(confirm.request?.confirmLabel).toBe("Discard");
      expect(closeOverlay).not.toHaveBeenCalled();
    });

    it("closes once the discard is confirmed", async () => {
      render(SettingsForm);
      const poll = await screen.findByDisplayValue("60s");
      await fireEvent.change(poll, { target: { value: "0" } });

      await fireEvent.click(screen.getByRole("button", { name: /^cancel$/i }));
      confirm.accept(); // the dialog's "Discard" button

      expect(closeOverlay).toHaveBeenCalledTimes(1);
    });
  });

  // A failed save used to vanish into the footer flash behind this backdrop; it
  // now stays visible inline until the next attempt.
  describe("save errors", () => {
    it("keeps the reload warning ahead of older pickup rules", async () => {
      const summary = "Settings saved. The daemon kept its previous settings.";
      SaveSettings.mockRejectedValueOnce(new Error(
        `RuntimeError: ${summary}\n\nUpdate the Lola CLI and restart the daemon.\n\nconfig invalid, keeping previous: project "web": port_range\nproject "two" polling: dedup_mode=label requires match_labels`,
      ));
      render(SettingsForm);
      await screen.findByDisplayValue("60s");
      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      const warning = await screen.findByText(/Settings saved\./);
      expect(warning).toHaveTextContent("Update the Lola CLI");
      expect(warning).toHaveTextContent("port_range");
      expect(setFlash).toHaveBeenCalledWith(summary, "bad");
    });

    it("renders a rejected save inline and keeps the modal open", async () => {
      SaveSettings.mockRejectedValueOnce(
        new Error(
          "SaveSettings: poll_interval is not a duration\n  (check [defaults])",
        ),
      );
      render(SettingsForm);
      await screen.findByDisplayValue("60s");

      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));

      expect(
        await screen.findByText(/poll_interval is not a duration/),
      ).toBeInTheDocument();
      expect(closeOverlay).not.toHaveBeenCalled();
    });

    it("dismisses the inline error on request", async () => {
      SaveSettings.mockRejectedValueOnce(new Error("boom"));
      render(SettingsForm);
      await screen.findByDisplayValue("60s");

      await fireEvent.click(screen.getByRole("button", { name: /^save$/i }));
      await screen.findByText(/boom/);
      await fireEvent.click(
        screen.getByRole("button", { name: /dismiss error/i }),
      );

      expect(screen.queryByText(/boom/)).not.toBeInTheDocument();
    });
  });

  // The Linear API key. It was settable ONLY in the first-run wizard: neither
  // this form nor the TUI's had a field for it, so a hand-written config could
  // never gain a key and rotating one meant editing the Keychain by hand — while
  // a daemon without a key fails every poll.
  describe("Linear API key", () => {
    async function openLinearTab(edit = true) {
      render(SettingsForm);
      await screen.findByDisplayValue("60s");
      await fireEvent.click(screen.getByRole("tab", { name: "Linear" }));
      await waitFor(() => expect(screen.queryByText("Checking…")).not.toBeInTheDocument());
      if (!edit) return screen.getByRole("button", { name: "Replace key…" });
      const replace = screen.queryByRole("button", { name: "Replace key…" });
      if (replace) await fireEvent.click(replace);
      return screen.findByLabelText("Linear API key");
    }

    it("shows the configured status and reveals replacement on request", async () => {
      await openLinearTab(false);
      expect(await screen.findByText("Key configured")).toBeInTheDocument();
      expect(screen.queryByLabelText("Linear API key")).not.toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Save key" })).not.toBeInTheDocument();
      await fireEvent.click(screen.getByRole("button", { name: "Replace key…" }));
      expect(await screen.findByLabelText("Linear API key")).toHaveFocus();
    });

    it("cancels replacement without writing and discards the draft", async () => {
      const input = await openLinearTab();
      await fireEvent.input(input, { target: { value: "lin_api_secret" } });
      await fireEvent.click(screen.getByRole("button", { name: "Validate" }));
      expect(await screen.findByText("Key is valid.")).toBeInTheDocument();
      await fireEvent.click(screen.getByRole("button", { name: "Cancel replacement" }));

      expect(SetLinearKey).not.toHaveBeenCalled();
      expect(screen.queryByLabelText("Linear API key")).not.toBeInTheDocument();
      const replace = screen.getByRole("button", { name: "Replace key…" });
      expect(replace).toHaveFocus();
      await fireEvent.click(replace);
      expect(await screen.findByLabelText("Linear API key")).toHaveValue("");
      expect(screen.queryByText("Key is valid.")).not.toBeInTheDocument();
    });

    // The state the app exists to surface: a config naming a source that yields
    // nothing means every poll fails.
    it("calls out a configured-but-unreadable key", async () => {
      LinearKeyStatus.mockResolvedValue({
        configured: true,
        resolvable: false,
        source: "environment variable LINEAR_API_KEY",
        detail: "environment variable LINEAR_API_KEY is empty",
      });
      await openLinearTab();
      expect(
        await screen.findByText("Key configured but unreadable"),
      ).toBeInTheDocument();
    });

    it("offers an optional connection when no key is configured", async () => {
      LinearKeyStatus.mockResolvedValue({
        configured: false,
        resolvable: false,
        source: "",
        detail: "",
      });
      await openLinearTab();
      expect(
        await screen.findByText("No key configured"),
      ).toBeInTheDocument();
    });

    // A password input, not a text one: the value must not be readable over a
    // shoulder or in a screenshot of the settings overlay.
    it("masks the input", async () => {
      const input = await openLinearTab();
      expect(input).toHaveAttribute("type", "password");
    });

    it("validates a typed key against Linear before it is stored", async () => {
      const input = await openLinearTab();
      await fireEvent.input(input, { target: { value: "lin_api_secret" } });
      await fireEvent.click(screen.getByRole("button", { name: "Validate" }));

      expect(ValidateLinearKey).toHaveBeenCalledWith("lin_api_secret");
      expect(await screen.findByText("Key is valid.")).toBeInTheDocument();
      expect(SetLinearKey).not.toHaveBeenCalled(); // validating is not saving
    });

    it("surfaces a rejected key instead of storing it", async () => {
      ValidateLinearKey.mockRejectedValueOnce(new Error("401 unauthorized"));
      const input = await openLinearTab();
      await fireEvent.input(input, { target: { value: "bad" } });
      await fireEvent.click(screen.getByRole("button", { name: "Validate" }));

      expect(await screen.findByText(/401 unauthorized/)).toBeInTheDocument();
    });

    // Saved on its own, NOT through SaveSettings: a whole-form commit would carry
    // a secret through every unrelated save, and a validation failure on another
    // tab would silently drop the key just typed.
    it("saves the key on its own and reloads the daemon", async () => {
      const input = await openLinearTab();
      await fireEvent.input(input, { target: { value: "lin_api_secret" } });
      await fireEvent.click(screen.getByRole("button", { name: "Save key" }));

      await waitFor(() =>
        expect(SetLinearKey).toHaveBeenCalledWith("lin_api_secret"),
      );
      expect(SaveSettings).not.toHaveBeenCalled();
      // The daemon reads the key on start and on reload; without this the key is
      // stored but the running daemon keeps failing every poll.
      await waitFor(() => expect(reload).toHaveBeenCalled());
      await waitFor(() => expect(screen.queryByLabelText("Linear API key")).not.toBeInTheDocument());
      await waitFor(() => expect(screen.getByRole("button", { name: "Replace key…" })).toHaveFocus());
    });

    // Leaving a stored key in a DOM input keeps a live secret on screen for as
    // long as the overlay is open.
    it("clears the field once the key is stored", async () => {
      const input = (await openLinearTab()) as HTMLInputElement;
      await fireEvent.input(input, { target: { value: "lin_api_secret" } });
      await fireEvent.click(screen.getByRole("button", { name: "Save key" }));

      await waitFor(() => expect(input.value).toBe(""));
    });

    it("reports a failed store rather than claiming success", async () => {
      SetLinearKey.mockRejectedValueOnce(
        new Error("config.toml is not writable"),
      );
      const input = await openLinearTab();
      await fireEvent.input(input, { target: { value: "lin_api_secret" } });
      await fireEvent.click(screen.getByRole("button", { name: "Save key" }));

      expect(
        await screen.findByText(/config.toml is not writable/),
      ).toBeInTheDocument();
      expect(input).toHaveValue("lin_api_secret");
      expect(screen.getByRole("button", { name: "Save key" })).toBeEnabled();
    });

    // Typing a key must not make the FORM dirty — it is not part of the DTO, and
    // a discard prompt about it would be about changes the form does not hold.
    it("does not arm the unsaved-changes guard", async () => {
      const input = await openLinearTab();
      await fireEvent.input(input, { target: { value: "lin_api_secret" } });

      await fireEvent.click(screen.getByRole("button", { name: /^Close$/ }));
      expect(closeOverlay).toHaveBeenCalled();
    });
  });

});


it("exposes the polling disclosure state and toggles its panel", async () => {
  render(SettingsForm);
  const toggle = await screen.findByRole("button", { name: "Polling frequency" });
  const panel = document.getElementById(toggle.getAttribute("aria-controls")!)!;
  expect(toggle).toHaveAttribute("aria-expanded", "false");
  expect(panel).not.toBeVisible();
  await fireEvent.click(toggle);
  expect(toggle).toHaveAttribute("aria-expanded", "true");
  expect(panel).toBeVisible();
  await fireEvent.click(toggle);
  expect(toggle).toHaveAttribute("aria-expanded", "false");
  expect(panel).not.toBeVisible();
});
