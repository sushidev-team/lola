<script lang="ts">
  import { browserUI } from "$lib/browser";
  import ThemeSwatch from "$lib/components/ThemeSwatch.svelte";
  import SystemThemePicker from "$lib/components/SystemThemePicker.svelte";
  import type { AppearancePreference } from "$lib/appearance";
  import Icon from "$lib/components/Icon.svelte";
  import { onMount, onDestroy, tick } from "svelte";
  import Modal from "$lib/components/Modal.svelte";
  import AISettings from "$lib/components/AISettings.svelte";
  import CommitInstructions from "$lib/components/CommitInstructions.svelte";
  import SettingsNav, { type SettingsTab } from "$lib/components/SettingsNav.svelte";
  import HelpText from "$lib/components/HelpText.svelte";
  import Disclosure from "$lib/components/Disclosure.svelte";
  import Button from "$lib/components/Button.svelte";
  import ManagerNotificationSettings from "$lib/components/work/ManagerNotificationSettings.svelte";
  import WorkSettings from "$lib/components/work/WorkSettings.svelte";
  import EditorLayout from "$lib/components/EditorLayout.svelte";
  import SettingsGroup from "$lib/components/SettingsGroup.svelte";
  import Chevron from "$lib/components/Chevron.svelte";
  import CheckboxOptions from "$lib/components/CheckboxOptions.svelte";
  import { PICKUP_FIELDS, LABEL_MATCHING, REPEAT_PICKUP, ENTRY_FORMAT, settingsSaveError } from "$lib/settingsFields";
  import Checkbox from "$lib/components/Checkbox.svelte";
  import AgentModelFields from "$lib/components/AgentModelFields.svelte";
  import PresetInput from "$lib/components/PresetInput.svelte";
  import PathInput from "$lib/components/PathInput.svelte";
  import { POLL_INTERVALS, BRANCH_PREFIXES, BASE_FLAGS } from "$lib/settingPresets";
  import Select from "$lib/components/Select.svelte";
  import ReviewProfiles from "$lib/components/ReviewProfiles.svelte";
  import SSHHostSettings from "$lib/components/ssh/SSHHostSettings.svelte";
  import SandboxSettings from "$lib/components/SandboxSettings.svelte";
  import HubSettings, { CLAIMS_LABEL, POLL_LABEL, hubClaimsError, hubPollError } from "$lib/components/hub/HubSettings.svelte";
  import TeamLock from "$lib/components/TeamLock.svelte";
  import WebAccess from "$lib/components/WebAccess.svelte";
  import PhonesPanel from "$lib/components/phones/PhonesPanel.svelte";
  import { store } from "$lib/store.svelte";
  import { work } from "$lib/work.svelte";
  import { nav } from "$lib/nav.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { overlayClose } from "$lib/overlayClose";
  import { scrollfade } from "$lib/scrollfade";
  import { agentName } from "$lib/ssh";
  import { deepEqual } from "$lib/deepEqual";
  import { ConfigService, LinearService } from "@bindings/desktop";
  import type { ReviewKindDTO } from "@bindings/desktop";
  import type {
    SettingsDTO,
    LinearOption,
    LinearKeyStatusDTO,
    TeamPolicyDTO,
    LinearAgentSecretsDTO,
  } from "@bindings/desktop/models";
  import { linesToText, splitLines, cleanLines } from "$lib/lines";
  import { appearance, THEME_IDS, type ThemeId } from "$lib/theme-runtime.svelte";
  import { terms } from "$lib/terms.svelte";

  // The bindings hand back a class instance, which $state does NOT deep-proxy —
  // copy it into a plain object so the segmented controls and pickers below
  // actually re-render when they are clicked.
  let dto = $state<SettingsDTO | null>(null);
  let loading = $state(true);
  let loadError = $state("");
  let saving = $state(false);
  const globalCapError = $derived(dto && (!Number.isInteger(dto.globalCap) || dto.globalCap < 1) ? "Enter a whole number of at least 1." : "");
  const projectCapError = $derived(dto && (!Number.isInteger(dto.concurrencyCap) || dto.concurrencyCap < 0) ? "Enter a whole number of 0 or more." : "");
  // The Team hub tab's number fields: a cleared one is NaN, which JSON sends as
  // null and the daemon would skip, so the save reports success with the old
  // value. The same gate as the caps blocks the save instead.
  const hubClaimsErr = $derived(dto ? hubClaimsError(dto.hubMaxClaimsPerDay) : "");
  const hubPollErr = $derived(dto ? hubPollError(dto.hubPollSeconds) : "");
  // A rejected SaveSettings used to surface only as a footer flash — behind this
  // backdrop, truncated, gone in 4s — so it read like a save that just didn't
  // close. Held here and shown inline instead; cleared on the next attempt.
  let saveErr = $state("");

  // The DTO exactly as it was loaded, so a close can tell real edits apart from an
  // untouched form and only prompt to discard when something changed. The theme
  // is deliberately NOT part of this: [ui] is not a DTO field and already reverts
  // on every close path (see previewTheme / revertTheme), so a theme-only preview
  // is not "unsaved changes" to guard.
  let loaded = $state<SettingsDTO | null>(null);
  // The footer also commits a pending host draft, including after switching tabs.
  let sshEditor = $state<ReturnType<typeof SSHHostSettings>>();
  let sshHostDirty = $state(false);
  // The Team hub tab saves at once, but a trusted key being typed or a number
  // that is not valid yet is a DRAFT there: it reports itself here so a close
  // asks first and Save stops at it instead of dropping it.
  let hubDirty = $state(false);
  const dirty = $derived.by(() => sshHostDirty || hubDirty || (dto && loaded ? !deepEqual($state.snapshot(dto), $state.snapshot(loaded)) : false));

  /** Reset the dirty baseline to the current DTO — after load and after a migrate. */
  function markPristine() {
    loaded = dto ? ($state.snapshot(dto) as SettingsDTO) : null;
  }

  const TABS = ([
    { id: "defaults", label: "General", group: "Workspace", icon:"sliders-horizontal" },
    { id: "work", label: "Work & managers", group: "Workspace", icon:"kanban" },
    { id: "project", label: "Project defaults", group: "Workspace", icon:"folder" },
    { id: "appearance", label: "Appearance", group: "Workspace", icon:"monitor" },
    { id: "notify", label: "Notifications", group: "Workspace", icon:"megaphone" },
    { id: "sandbox", label: "Sandbox", group: "Workspace", icon:"shield-check" },
    { id: "linear", label: "Linear", group: "Connections", icon:"plug" },
    { id: "linearAgent", label: "Linear agent", group: "Connections", icon:"user-check" },
    { id: "sshhosts", label: "SSH hosts", group: "Connections", icon:"square-terminal" },
    { id: "web", label: "Web access", group: "Connections", icon:"globe" },
    { id: "remote", label: "Phones", group: "Connections", icon:"smartphone" },
    { id: "hub", label: "Team hub", group: "Connections", icon:"users" },
    { id: "pickup", label: "Linear pickup", group: "Automation", icon:"list-filter" },
    { id: "ai", label: "AI", group: "Automation", icon:"cpu" },
    { id: "review", label: "Review", group: "Automation", icon:"git-pull-request" },
    { id: "assistants", label: "Assistants", group: "Automation", icon:"sparkles" },
  ] satisfies SettingsTab[]).filter(t => !browserUI || (t.id !== "remote" && t.id !== "web"));
  // "Summaries" and "Status interpretation" were two tabs; old deep links land
  // on the one tab that holds both.
  const TAB_ALIASES: Record<string, string> = { brain: "assistants", interpreter: "assistants", phones: "remote" };

  // Every tab body is an explicit `{:else if tab === …}` branch with no catch-all,
  // so an unknown deep-link id would render a blank pane. Clamp it to a real tab.
  const linked = TAB_ALIASES[nav.overlayTab] ?? nav.overlayTab;
  let tab = $state(TABS.some((t) => t.id === linked) ? linked : "defaults");

  // The [defaults] label keys offer WORKSPACE (organisation-level) labels, not
  // team labels: a shared default is inherited by projects on any team, and a
  // team-scoped label cannot match issues outside its own team. ProjectForm's
  // per-project pickers keep using TeamMeta, where a team label is correct.
  //
  // Loaded lazily on first visit to Linear pickup so the rest of the
  // settings form never waits on a Linear round-trip.
  let wsLabels = $state<LinearOption[] | null>(null);
  let wsLoading = $state(false);
  let wsErr = $state("");
  let wsRequested = false;

  // A picker is only usable with something in it; an empty workspace falls back
  // to manual entry like a failed call does.
  const wsReady = $derived(!!wsLabels && wsLabels.length > 0);
  const NAME_HINT = "Lola looks up names in each project’s team. Use */agent-ready to match any group.";
  const isKnownLabel = (v: string) => !!wsLabels?.some((l) => l.id === v);
  const matchLabelNames = $derived((dto?.matchLabels ?? []).filter((v) => !isKnownLabel(v)));

  // priority_sort is a tie-break CHAIN over lola's own sort keys — not Linear
  // priorities, and nothing is fetched from the API. Selection ORDER is the
  // value: "priority then createdAt" and the reverse are different sorts, so
  // clicking a key appends it and the rank is shown rather than a tick.
  let sortKeys = $state<string[]>([]);

  const SORT_KEY_HELP: Record<string, string> = {
    priority: "highest first (no priority last)",
    createdAt: "oldest first",
  };

  async function loadSortKeys() {
    try {
      sortKeys = (await ConfigService.PrioritySortKeys()) ?? [];
    } catch {
      sortKeys = []; // falls back to the textarea below
    }
  }

  function toggleSortKey(k: string) {
    if (!dto) return; // `d` in the markup is a template-local {@const}, not this scope
    const cur = dto.prioritySort ?? [];
    dto.prioritySort = cur.includes(k) ? cur.filter((x) => x !== k) : [...cur, k];
  }

  // --- remote ([remote], the phone listener) --------------------------------
  //
  // bind is either one of config.RemoteBinds or an IP LITERAL, so the picker
  // alone cannot express every valid value. That is not a nicety: a form that
  // offered only the keywords would rewrite a configured literal to a keyword on
  // the next save of any unrelated tab, silently rebinding the daemon to a
  // different set of interfaces. So a value the daemon accepts but the picker
  // cannot offer switches the row to a text input instead of being coerced.
  let remoteBinds = $state<string[]>([]);

  async function loadRemoteBinds() {
    if (remoteBinds.length) return;
    try {
      remoteBinds = (await ConfigService.RemoteBinds()) ?? [];
    } catch {
      remoteBinds = []; // the row falls back to plain text entry, never a dead end
    }
  }

  // The sentinel is not a bind value; it only tells the Select to hand the row
  // over to the text input.
  const BIND_LITERAL = "__literal";

  const BIND_LABEL: Record<string, string> = {
    // The listener stays closed; the hub relay does not need it.
    off: "No network, team hub only",
    localhost: "This Mac only",
    lan: "Local network",
    all: "Every network this Mac is on",
  };

  // True when the persisted value is a literal the picker cannot show. Guarded
  // on remoteBinds being loaded, so the row does not flip to text for a split
  // second before the keywords arrive.
  const bindIsLiteral = $derived(!!dto && remoteBinds.length > 0 && !remoteBinds.includes(dto.remoteBind));

  // Set when the user picks "IP literal" for a value that is still a keyword —
  // otherwise choosing it would immediately re-derive back to the picker.
  let bindLiteralPinned = $state(false);
  const bindShowsLiteral = $derived(bindIsLiteral || bindLiteralPinned);

  function onBindChange(v: string) {
    if (!dto) return;
    if (v === BIND_LITERAL) {
      bindLiteralPinned = true;
      // Clear a keyword so the field is ready to type into; an existing literal
      // is kept, since re-picking the same mode must not discard it.
      if (remoteBinds.includes(dto.remoteBind)) dto.remoteBind = "";
      return;
    }
    bindLiteralPinned = false;
    dto.remoteBind = v;
  }

  async function loadWorkspaceLabels(retry = false) {
    if (wsLoading || (wsRequested && !retry)) return;
    wsErr = "";
    wsRequested = true;
    wsLoading = true;
    try {
      wsLabels = (await LinearService.WorkspaceLabels()) ?? [];
    } catch (e) {
      wsErr = String(e); // no key / offline → raw UUID entry, never a dead end
    } finally {
      wsLoading = false;
    }
  }

  // --- appearance ([ui].theme) ----------------------------------------------
  //
  // The theme is the one setting with a LIVE PREVIEW: clicking a flavor repaints
  // the whole app — chrome, live terminals and snapshot tiles — so the choice can
  // be judged before it is committed. The preview is paint-only; nothing reaches
  // config.toml until `save`, and every way out of this overlay (cancel, ✕,
  // Escape, backdrop) puts the persisted flavor back.
  //
  // It is deliberately NOT a SettingsDTO field: [ui] is presentation, not a
  // [defaults] key. `save` persists the appearance preference through its own
  // service method after SaveSettings succeeds.

  // The flavor that is actually in config.toml. `appearance.id` is the LIVE one,
  // which the preview moves around; this is the baseline it snaps back to.
  let savedAppearance = $state.raw(appearance.snapshot());
  // The same baseline outside reactivity: state read while a component is torn down answers with its
  // value from before the last change, which painted the old theme back after a save.
  let baseline = appearance.snapshot();
  let settled = false;
  let themePreference = $state<AppearancePreference>(appearance.snapshot());
  // What the footer calls unsaved: the theme preview counts here, though a close never asks about it.
  const changed = $derived(dirty || !deepEqual($state.snapshot(themePreference), $state.snapshot(savedAppearance)));
  const themeId = $derived(themePreference.theme);

  // Which ids to offer. MEMBERSHIP is the Go side's call — config.Validate
  // rejects anything outside config.UIThemes, so offering more would just build
  // a picker that fails on save. ORDER is ours: config.UIThemes runs light→dark
  // and THEME_IDS runs dark→light, so adopting the bridge's sequence would
  // reflow the grid the moment the call landed. Hence filter, don't replace.
  //
  // Anything the bridge names that we have no palette for is dropped — a swatch
  // needs colours only the frontend carries. An empty or failed answer keeps the
  // local list, so an old desktop binary predating Themes() still picks a theme
  // rather than showing an empty grid.
  let themeIds = $state<ThemeId[]>(THEME_IDS);
  let themesRequested = false;

  async function loadThemes() {
    if (themesRequested) return;
    themesRequested = true;
    try {
      const allowed = new Set((await ConfigService.Themes()) ?? []);
      const known = THEME_IDS.filter((id) => allowed.has(id));
      if (known.length) themeIds = known;
    } catch {
      // keep THEME_IDS
    }
  }

  /**
   * Paint a flavor without persisting it. Driving `appearance.id` + `paint()` is
   * the same pair `appearance.init()` uses, and it is what makes the preview
   * COMPLETE: `applyFlavor()` alone repaints the chrome but leaves
   * `appearance.term` / `appearance.ansi` on the old flavor, so terminals would
   * keep their old colors. Nothing is persisted here — `appearance.commit()`
   * in `save` is the only writer, which is what keeps a preview the user backs
   * out of from reaching config.toml or the boot cache.
   */
  function previewTheme(id: ThemeId) {
    previewAppearance({ ...themePreference, theme: id, followSystem: false });
  }

  function previewAppearance(value: AppearancePreference) {
    themePreference = value;
    appearance.preview(value);
  }

  /** Undo an uncommitted preview. A no-op once save has moved the baseline. */
  function revertTheme() {
    settled = true;
    appearance.preview(baseline);
  }

  /**
   * The single close path for the ✕, the backdrop, Escape and the cancel button
   * (see overlayClose): a stray one of those after editing several tabs would drop
   * every edit, so a dirty form routes the close through the confirm dialog first.
   * Both the plain and the confirmed path go through close(), which also reverts
   * an uncommitted theme preview. Save closes directly and never reaches here.
   */
  function requestClose() {
    leaveSettings();
  }
  function openRules(manager:string, project?:string, rule?:string) {
    leaveSettings(()=>work.openRules(manager,project,rule));
  }
  function leaveSettings(afterClose?:()=>void) {
    // The save closes the form itself, or keeps it open with its error.
    if (saving) return;
    function close() {
      revertTheme();
      nav.closeOverlay();
      afterClose?.();
    }
    if (!dirty) return close();
    confirm.ask({
      title: "Discard changes?",
      subject: "Settings",
      body: afterClose ? "Opening manager rules closes Settings. Your unsaved edits will be lost." : "",
      confirmLabel: "Discard",
      onConfirm: close,
    });
  }

  // Escape closes from App.svelte's global handler; register so it asks this form
  // (running the dirty guard) rather than closing the overlay blindly.
  onMount(() => overlayClose.register(requestClose));
  onDestroy(() => overlayClose.unregister(requestClose));

  // Hung off the lifecycle, not just the cancel button: Escape, the backdrop and
  // the ✕ all close the overlay too, and so does the overlay being swapped out
  // from under us. A preview must never outlive the form that started it.
  onDestroy(() => { if (!settled) queueMicrotask(revertTheme); });

  // Per-tab lazy loads, shared by the tab strip and the deep-link on mount so
  // the two can't drift.
  function lazyLoadFor(id: string) {
    if (id === "pickup") {
      void loadWorkspaceLabels();
      void loadSortKeys();
    } else if (id === "appearance") {
      void loadThemes();
    } else if (id === "linear") {
      void loadKeyStatus();
    } else if (id === "linearAgent") {
      void loadAgentSecrets();
    } else if (id === "review") {
      void loadReviewKinds();
    } else if (id === "remote") {
      void loadRemoteBinds();
    } else if (id === "defaults") {
      void loadTeamLimits();
    }
  }

  let content = $state<HTMLDivElement>();
  function selectTab(id: string) {
    if (content && id !== tab) content.scrollTop = 0;
    tab = id;
    lazyLoadFor(id);
  }
  async function followLink(id:string) {
    selectTab(id);
    await tick();
    content?.querySelector<HTMLElement>(".settings-heading")?.focus({preventScroll:true});
  }
  let sshVisited = $state(false);
  let hubVisited = $state(false);
  $effect(() => {
    if (tab === "hub") hubVisited = true;
    if (tab === "sshhosts") sshVisited = true;
  });

  const statusBinaries = new Map<string, string>();

  // --- team policy ----------------------------------------------------------
  //
  // Which settings the daemon's verified team policy LOCKS (ConfigService.
  // TeamPolicy, one hubStatus round-trip). A locked control is drawn through
  // <TeamLock>: disabled, with the team's value. The form still loads and saves
  // config.toml as before; the overlay never reaches the file. A down or older
  // daemon answers "nothing locked", and a failure here never blocks the form.
  let teamPolicy = $state<TeamPolicyDTO | null>(null);
  async function loadTeamPolicy() {
    try {
      teamPolicy = await ConfigService.TeamPolicy();
    } catch {
      teamPolicy = null;
    }
  }
  const lockFor = (field: string) =>
    teamPolicy?.applied ? (teamPolicy.locked ?? []).find((l) => l.field === field) ?? null : null;
  // max_concurrency is a CEILING, not a lock: the daemon runs min(local, team),
  // so a lower local value still counts. The field stays editable; the team's
  // value is a hint.
  // Read as ceilings whatever an older desktop build's DTO says.
  const ceilingFor = (field: string) => {
    const l = lockFor(field);
    return l ? { ...l, ceiling: true } : null;
  };
  const capCeiling = $derived(ceilingFor("globalCap"));
  const budgetCeiling = $derived(ceilingFor("budgetDaily"));
  const mergeQueueLock = $derived(lockFor("mergeQueue"));

  // --- team-governed limits ([budget].daily_tokens, [merge_queue].enabled) ---
  //
  // Not SettingsDTO fields: they save AT ONCE (ConfigService.SaveTeamLimits),
  // so the team policy's lock and ceiling sit over a real control and the
  // overlay's Save never carries a stale copy of them.
  let limits = $state<{ budgetDaily: number; mergeQueue: boolean } | null>(null);
  let budgetDraft = $state<number | null>(null);
  let limitsBusy = $state(false);
  let limitsMsg = $state("");
  let limitsErr = $state("");
  const budgetValue = $derived(budgetDraft ?? limits?.budgetDaily ?? 0);
  let budgetFocused = $state(false);
  // Grouped at rest, plain digits while typing.
  const budgetText = $derived(Number.isNaN(budgetValue) ? undefined : budgetFocused ? String(budgetValue) : budgetValue.toLocaleString("en-US"));
  const budgetError = $derived(!Number.isInteger(budgetValue) || budgetValue < 0 ? "Enter a whole number of 0 or more." : "");

  async function loadTeamLimits() {
    try {
      limits = { ...(await ConfigService.TeamLimits()) };
      limitsErr = "";
    } catch {
      limits = null; // an older daemon build: the row explains itself
    }
  }

  async function saveTeamLimits(patch: Partial<{ budgetDaily: number; mergeQueue: boolean }>) {
    if (!limits || limitsBusy) return;
    const next = { ...limits, ...patch };
    limitsBusy = true;
    limitsMsg = "";
    limitsErr = "";
    try {
      await ConfigService.SaveTeamLimits(next);
      limits = next;
      budgetDraft = null;
      limitsMsg = "Saved";
    } catch (err) {
      limitsErr = String(err).replace(/^Error:\s*/, "");
    } finally {
      limitsBusy = false;
    }
  }

  function commitBudget() {
    if (budgetDraft === null || budgetError || budgetDraft === limits?.budgetDaily) return;
    void saveTeamLimits({ budgetDaily: budgetDraft });
  }
  // The review_providers lock sets only WHICH kinds are enabled; each kind still
  // runs with its local command, author, model and publishing settings (a
  // locked-on kind with no local entry runs on defaults, and a bot-watch with
  // no author stays off). So only the Enabled toggles are locked: details stay
  // editable and drawn for every provider, and Add provider stays, because
  // adding the local entry is how a member fills a missing author or command.
  const reviewLock = $derived(lockFor("reviewProviders"));

  const inputCls =
    "w-full rounded border border-edge bg-canvas px-2 py-1.5 text-ink outline-none focus:border-accent placeholder:text-placeholder";
  const formId = $props.id();
  let pollingOpen = $state(false);
  const rowCls = "settings-field grid min-w-0 grid-cols-[10rem_minmax(0,1fr)] items-baseline gap-x-6 gap-y-1.5";
  const rowTopCls = "settings-field grid min-w-0 grid-cols-[10rem_minmax(0,1fr)] items-start gap-x-6 gap-y-1.5";
  const hintCls = "mt-1 block text-sm text-faint";



  onMount(async () => {
    try {
      dto = { ...(await ConfigService.GetSettings()) };
      markPristine(); // baseline for the dirty check, before any edit
    } catch (err) {
      loadError = String(err);
      store.setFlash(String(err), "bad");
      return;
    } finally {
      loading = false;
    }
    // Deep-linked straight to the tab that needs them.
    lazyLoadFor(tab);
    void loadTeamPolicy();
  });

  async function save() {
    if (!dto || saving) return;
    if (globalCapError || projectCapError) {
      tab = "defaults";
      await tick();
      document.getElementById(`${formId}-${globalCapError ? "global" : "project"}-cap`)?.focus();
      return;
    }
    if (hubDirty) {
      // A hub draft (a key being typed, a number not valid yet) never goes out
      // with this Save and is never dropped by it: show it instead.
      tab = "hub";
      await tick();
      document.querySelector<HTMLElement>("[data-hub-unsaved]")?.focus();
      return;
    }
    if (hubClaimsErr || hubPollErr) {
      tab = "hub";
      await tick();
      document.querySelector<HTMLElement>(`input[aria-label="${hubClaimsErr ? CLAIMS_LABEL : POLL_LABEL}"]`)?.focus();
      return;
    }
    saving = true;
    saveErr = "";
    try {
      if (sshHostDirty && !(await sshEditor?.saveHost())) {
        tab = "sshhosts";
        await tick();
        document.querySelector("[data-ssh-form] [role=alert]")?.scrollIntoView?.({ block: "nearest" });
        return;
      }
      await ConfigService.SaveSettings({
        ...dto,
        symlinks: cleanLines(dto.symlinks),
        postCreate: cleanLines(dto.postCreate),
        env: cleanLines(dto.env),
        matchLabels: cleanLines(dto.matchLabels),
        prioritySort: cleanLines(dto.prioritySort),
      });
      // [ui] is written on its own path, not as a SettingsDTO field.
      // Sequenced AFTER the settings write so a payload the daemon rejects can
      // never leave a theme change behind on disk.
      //
      // Through appearance.commit, not ConfigService.SetTheme directly: the
      // localStorage cache that lets the next launch paint this flavor on the
      // first frame is written there. Calling the binding straight left the
      // cache on the OLD flavor, so the very next launch — the one right after
      // the user changed the theme — flashed the previous colours.
      if (!deepEqual($state.snapshot(themePreference), $state.snapshot(savedAppearance))) {
        const onlyFixedTheme = !themePreference.followSystem && !savedAppearance.followSystem &&
          themePreference.lightTheme === savedAppearance.lightTheme && themePreference.darkTheme === savedAppearance.darkTheme;
        await appearance.commit(onlyFixedTheme ? themeId : $state.snapshot(themePreference));
        baseline = savedAppearance = { ...themePreference };
      }
      store.setFlash("Settings saved", "good");
      settled = true;
      nav.closeOverlay();
    } catch (err) {
      const failure = settingsSaveError(err);
      saveErr = [failure.summary, failure.description, failure.details].filter(Boolean).join('\n\n');
      if (failure.description) store.setFlash(failure.summary, "bad", { description: failure.description });
      else store.setFlash(failure.summary, "bad");
    } finally {
      saving = false;
    }
  }

  // --- review provider catalog ----------------------------------------------
  //
  // The Review tab edits d.reviewProviders (the [[review.provider]] catalog).
  // A legacy [review]/[coderabbit] config is shown read-only until migrated:
  // editing it alongside a catalog is a hard validation error, so MigrateReview
  // is the one-way path off it.
  // The kind catalog comes from the BACKEND (ConfigService.ReviewKinds), never a
  // hardcoded array here: which kinds exist, what each is called, and which
  // fields it has are config-side facts, and a second copy in TypeScript is a
  // copy that drifts the first time a review agent is added.
  //
  // Until it lands the tab shows a loading line rather than the providers,
  // because EVERY per-kind predicate below is false without it: a watch would be
  // drawn with a Timeout and a github transport (which validation then rejects,
  // with the save failing for no visible reason) and without the Author its
  // whole configuration is. Half a form is worse than a moment of nothing.
  let reviewKinds = $state<ReviewKindDTO[]>([]);
  let reviewKindsError = $state("");

  async function loadReviewKinds() {
    try {
      reviewKinds = (await ConfigService.ReviewKinds()) ?? [];
      reviewKindsError = reviewKinds.length ? "" : "the review provider catalog came back empty";
    } catch (err) {
      reviewKinds = [];
      reviewKindsError = String(err);
    }
  }

  const kindIds = () => reviewKinds.map((k) => k.kind);
  const kindMeta = (kind: string) => reviewKinds.find((k) => k.kind === kind);
  const kindLabel = (kind: string) => kindMeta(kind)?.label ?? kind;
  // Presentation names only; the backend still owns kind membership and fields.
  const PROVIDER_NAMES: Record<string, string> = {
    "claude-session": "Claude", "codex-session": "Codex", "opencode-session": "OpenCode",
    "coderabbit-cli": "CodeRabbit CLI", "custom-cli": "Custom CLI",
    "coderabbit-watch": "CodeRabbit bot", "bot-watch": "Review bot",
  };
  const providerName = (kind: string) => PROVIDER_NAMES[kind] ?? kindLabel(kind).split(" — ")[0];
  const TRANSPORTS = ["lola", "github", "linear"];
  // Copies of internal/config's resolve-time defaults, used ONLY to seed a
  // newly-added provider (the backend re-applies them on load either way).
  // Pinned against the Go source by a test, like the theme ids and the kind list
  // — an unpinned copy is one that drifts the first time a default changes.
  const DEFAULT_BASE_FLAG = "--base";
  const DEFAULT_PASS_TIMEOUT = 300;
  const DEFAULT_AGENT_TIMEOUT = 900;
  const isWatch = (kind: string) => kindMeta(kind)?.watch ?? false;
  const isCLI = (kind: string) => kindMeta(kind)?.cli ?? false;
  const agentOf = (kind: string) => kindMeta(kind)?.agent ?? "";
  const needsCommand = (kind: string) => kindMeta(kind)?.requiresCommand ?? false;
  const needsAuthor = (kind: string) => kindMeta(kind)?.requiresAuthor ?? false;
  // Transports offered per kind: a watch forbids github (its feedback is
  // already on the PR).
  const transportsFor = (kind: string) => (isWatch(kind) ? ["lola", "linear"] : TRANSPORTS);
  // A provider may fall through to any OTHER pass kind (never itself / a watch).
  const fallbackFor = (kind: string) => kindIds().filter((k) => k !== kind && !isWatch(k));

  const providers = () => (dto?.reviewProviders ?? []) as any[];
  const providerOf = (kind: string) => providers().find((p) => p.provider === kind);
  const missingKinds = () => kindIds().filter((k) => !providerOf(k));

  function addProvider(kind: string) {
    if (!dto || providerOf(kind)) return;
    dto.reviewProviders = [
      ...providers(),
      {
        provider: kind,
        enabled: true,
        onPrOpen: !isWatch(kind),
        command: "",
        // Empty appends no base at all, so a cli kind starts with the default
        // flag every review CLI takes.
        baseFlag: isCLI(kind) ? DEFAULT_BASE_FLAG : "",
        // An agent pass reads the PR's files before it reports, so it needs
        // minutes where a CLI pass needs seconds.
        timeoutSeconds: agentOf(kind) ? DEFAULT_AGENT_TIMEOUT : DEFAULT_PASS_TIMEOUT,
        model: "",
        // Only the coderabbit watch has a bot to default to; the generic one
        // exists precisely to name a different one, and validation rejects it
        // empty while enabled.
        author: kind === "coderabbit-watch" ? "coderabbitai" : "",
        transports: ["lola"],
        // The github transport posts anchored, resolvable threads by default;
        // it degrades to one flat comment by itself when nothing can be anchored.
        githubInline: true,
        // Opt-in: a required lola/review status blocks merges until a review
        // has passed the PR's current head.
        githubStatus: false,
        notify: true,
        sendToAgent: true,
        // A pass runs in a watchable "<session>-review" tmux session by default;
        // a watch has no exec to watch.
        visible: !isWatch(kind),
        fallback: [],
      },
    ];
  }

  // Which reviewers are unfolded, by kind. A list of switches first; the fields on request.
  let reviewOpen = $state<Record<string, boolean>>({});
  const reviewLacks = (p: any) =>
    needsCommand(p.provider) && !p.command?.trim() ? "Needs a command" : needsAuthor(p.provider) && !p.author?.trim() ? "Needs an author" : "";
  /** What a folded row says: when it runs and where its findings go. */
  function reviewSummary(p: any): string {
    if (!p.enabled) return "Off";
    const when = isWatch(p.provider) ? `Follows ${p.author?.trim() || "coderabbitai"}` : p.onPrOpen ? "Reviews when a pull request opens" : "Reviews when you ask";
    const to = [p.sendToAgent && "the agent", p.notify && "you", (p.transports ?? []).includes("github") && "GitHub", (p.transports ?? []).includes("linear") && "Linear"].filter(Boolean) as string[];
    if (!to.length) return when;
    return `${when}, tells ${to.length > 1 ? `${to.slice(0, -1).join(", ")} and ${to.at(-1)}` : to[0]}`;
  }

  function removeProvider(kind: string) {
    if (!dto) return;
    dto.reviewProviders = providers().filter((p) => p.provider !== kind);
  }

  function toggleTransport(p: any, t: string, on: boolean) {
    const set = new Set<string>(p.transports ?? []);
    if (on) set.add(t);
    else set.delete(t);
    set.add("lola"); // lola is always present
    p.transports = TRANSPORTS.filter((x) => set.has(x));
  }

  function toggleFallback(p: any, k: string, on: boolean) {
    const set = new Set<string>(p.fallback ?? []);
    if (on) set.add(k);
    else set.delete(k);
    p.fallback = fallbackFor(p.provider).filter((x) => set.has(x));
  }

  // --- Linear API key ([linear]) --------------------------------------------
  //
  // The key is NOT a SettingsDTO field, for the reasons the theme is not one
  // plus one of its own: a whole-form commit would carry a secret through every
  // unrelated save, and a validation failure on some other tab would silently
  // drop the key just typed. So this section has its own read (LinearKeyStatus,
  // which reports the SOURCE and whether it resolves — never the value) and its
  // own write (SetLinearKey), and neither touches `dto` or the dirty baseline.
  //
  // It exists because the key was settable only in the first-run wizard. A
  // config written by hand, or a rotated key, had no path at all — and a daemon
  // without a key fails every poll, the exact silent failure this app is for.
  let keyStatus = $state<LinearKeyStatusDTO | null>(null);
  let keyInput = $state("");
  let keyEditing = $state(false);
  let keyBusy = $state<"" | "validating" | "saving">("");
  let keyMsg = $state("");
  let keyMsgKind = $state<"good" | "bad">("good");

  // The Linear agent's secrets follow the Linear key's rules: never a DTO field,
  // write-only (SetLinearAgentSecret), and the status says only WHETHER each
  // resolves. The OAuth install itself is a browser flow the CLI drives.
  let agentSecrets = $state<LinearAgentSecretsDTO | null>(null);
  let agentSecretInput = $state({ client: "", webhook: "" });
  let agentSecretBusy = $state("");
  let agentSecretMsg = $state("");
  let agentSecretKind = $state<"good" | "bad">("good");

  async function loadAgentSecrets() {
    try {
      agentSecrets = await ConfigService.LinearAgentSecrets();
    } catch {
      agentSecrets = null;
    }
  }

  async function saveAgentSecret(kind: "client" | "webhook") {
    const value = agentSecretInput[kind].trim();
    if (!value) return;
    agentSecretBusy = kind;
    agentSecretMsg = "";
    try {
      await ConfigService.SetLinearAgentSecret(kind, value);
      agentSecretInput[kind] = ""; // never leave a live secret in the DOM
      agentSecretMsg = kind === "client" ? "Client secret stored in the Keychain." : "Webhook secret stored in the Keychain.";
      agentSecretKind = "good";
      await loadAgentSecrets();
    } catch (e) {
      agentSecretMsg = String(e);
      agentSecretKind = "bad";
    } finally {
      agentSecretBusy = "";
    }
  }

  async function editKey(editing: boolean) {
    keyInput = "";
    keyMsg = "";
    keyEditing = editing;
    await tick();
    document.getElementById(`${formId}-${editing ? "linear-key" : "replace-key"}`)?.focus();
  }

  async function loadKeyStatus() {
    try {
      keyStatus = await ConfigService.LinearKeyStatus();
    } catch (e) {
      keyStatus = null;
      keyMsg = String(e);
      keyMsgKind = "bad";
    }
  }

  async function validateKey() {
    if (!keyInput.trim()) return;
    keyBusy = "validating";
    keyMsg = "";
    try {
      await ConfigService.ValidateLinearKey(keyInput);
      keyMsg = "Key is valid.";
      keyMsgKind = "good";
    } catch (e) {
      keyMsg = String(e);
      keyMsgKind = "bad";
    } finally {
      keyBusy = "";
    }
  }

  async function saveKey() {
    if (!keyInput.trim()) return;
    keyBusy = "saving";
    keyMsg = "";
    try {
      const msg = await ConfigService.SetLinearKey(keyInput);
      // Clear the field on success: the key is stored, and leaving it in a DOM
      // input keeps a live secret on screen for as long as the overlay is open.
      keyInput = "";
      keyMsg = msg;
      keyMsgKind = "good";
      await loadKeyStatus();
      // The daemon reads the key at startup and on reload, so a key saved into a
      // running daemon means nothing until it re-reads config.
      await store.reload();
      keyEditing = false;
      await tick();
      document.getElementById(`${formId}-replace-key`)?.focus();
    } catch (e) {
      keyMsg = String(e);
      keyMsgKind = "bad";
    } finally {
      keyBusy = "";
    }
  }

  async function migrateReview() {
    try {
      await ConfigService.MigrateReview();
      dto = { ...(await ConfigService.GetSettings()) };
      // The migrate already wrote config, so the reloaded DTO is the new baseline
      // — not an unsaved edit the discard prompt should fire on.
      markPristine();
      store.setFlash("Migrated to review providers", "good");
    } catch (err) {
      store.setFlash(String(err), "bad");
    }
  }
</script>

{#snippet secretLine(ok: boolean, yes: string, no: string, optional = false)}
  <span class="flex items-center gap-2 {ok ? 'text-ink' : optional ? 'text-faint' : 'text-ink'}">
    <Icon name={ok ? "check" : optional ? "circle" : "triangle-alert"} size={14} class="shrink-0 {ok ? 'text-good' : optional ? 'text-faint' : 'text-warn'}" />{ok ? yes : no}
  </span>
{/snippet}

{#snippet sectionLink(id:string, label:string)}
  <Button variant="accent" class="gap-1! px-1.5!" onclick={()=>followLink(id)}>
    {label}<Icon name="arrow-right" size={14}/>
  </Button>
{/snippet}

{#snippet head(label:string, link?:string, destination?:string)}
  <div class="mb-4 flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1">
    <h3 class="settings-heading" tabindex="-1">{label}</h3>
    {#if link && destination}{@render sectionLink(link,destination)}{/if}
  </div>
{/snippet}

{#snippet areaRow(caption: string, value: string[] | null, onChange: (v: string[]) => void, placeholder = "", hint = "")}
  {@const fieldId = `${formId}-${caption.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`}
  <div class={rowTopCls}>
    <span class="flex items-center gap-1.5 text-faint">
      <label for={fieldId}>{caption}</label>
      {#if hint && !hint.startsWith("one ")}<HelpText label={caption} detail={hint} />{/if}
    </span>
    <span>
      <textarea
        id={fieldId}
        class="{inputCls} block resize-y font-mono"
        aria-label={caption}
        aria-describedby={ENTRY_FORMAT[caption] ? `${fieldId}-format` : undefined}
        rows="3"
        spellcheck="false"
        {placeholder}
        value={linesToText(value)}
        oninput={(e) => onChange(splitLines(e.currentTarget.value))}
      ></textarea>
      {#if ENTRY_FORMAT[caption]}<span id={`${fieldId}-format`} class={hintCls}>{ENTRY_FORMAT[caption]}</span>{/if}
    </span>
  </div>
{/snippet}

{#snippet selectRow(caption: string, current: string, options: LinearOption[], onChange: (v: string) => void, anyLabel = "", hint = "")}
  <div class={rowCls}>
    <span class="text-faint">{caption}</span>
    <span>
      <Select aria-label={caption} value={current} onchange={(e) => onChange(e.currentTarget.value)}>
        {#if anyLabel}<option value="">{anyLabel}</option>{/if}
        {#if current && !options.some((o) => o.id === current)}<option value={current}>{current} (current value)</option>{/if}
        {#each options as o (o.id)}<option value={o.id}>{o.label}</option>{/each}
      </Select>
      {#if hint}<span class={hintCls}>{hint}</span>{/if}
    </span>
  </div>
{/snippet}

<!-- One [defaults] label key: a workspace-label picker, or manual UUID entry
     when the workspace labels couldn't be loaded or there are none. -->
{#snippet labelRow(caption: string, current: string, onChange: (v: string) => void)}
  {#if wsReady}
    {@render selectRow(caption, isKnownLabel(current) ? current : "", wsLabels ?? [], onChange, "(none)")}
    <div class={rowTopCls}>
      <span class="text-faint">{caption} by name</span>
      <span>
        <input
          class="{inputCls} font-mono"
          aria-label="{caption} by name"
          value={isKnownLabel(current) ? "" : current}
          placeholder="e.g. agent/agent-ready"
          oninput={(e) => onChange(e.currentTarget.value.trim())}
        />
      </span>
    </div>
  {:else}
    <div class={rowTopCls}>
      <span class="text-faint">{caption}</span>
      <span>
        <input
          class="{inputCls} font-mono"
          aria-label={caption}
          value={current}
          placeholder="label name or UUID"
          oninput={(e) => onChange(e.currentTarget.value.trim())}
        />
      </span>
    </div>
  {/if}
{/snippet}

<Modal title="Settings" onClose={requestClose} width="1080px" height="min(84vh, 780px)" bodyClass="grid grid-rows-[minmax(0,1fr)] overflow-hidden">
  {#if loading}
    <div class="py-10 text-center text-faint">Loading settings…</div>
  {:else if loadError}
    <div class="py-10 text-center text-bad">{loadError}</div>
  {:else if dto}
    {@const d = dto}
    <SettingsNav tabs={TABS} active={tab} onSelect={selectTab} ariaLabel="Settings sections">

    <!-- No size class: every field caption, control and option inherits the
         13px base. Only the faint explanations and micro-labels step down. -->
    <div bind:this={content} role="region" aria-label="Settings content" use:scrollfade class="settings-content min-h-0 min-w-0 overflow-y-auto overscroll-contain px-5 pt-1 pb-6">
      {#if tab === "defaults"}
        <section>
          {@render head("General","work","Manager rules")}
          <EditorLayout sideLabel="Workspace limits">
            <SettingsGroup title="Agent sessions">
              <AgentModelFields provider={d.agent || "claude"} providerLabel="Default agent" rowClass={rowCls}
                onProviderChange={(value) => { d.agent = value; }} />
              <label class={rowCls}>
                <span class="text-ink">Total running agents</span>
                <span>
                  <TeamLock lock={capCeiling} version={teamPolicy?.version ?? 0}>
                    <input id={`${formId}-global-cap`} aria-label="Total running agents" class={inputCls} type="number" min="1" step="1" bind:value={d.globalCap}
                      aria-invalid={!!globalCapError} aria-describedby={`${formId}-global-cap-help`} />
                  </TeamLock>
                  <span id={`${formId}-global-cap-help`} class={hintCls} aria-live="polite">{globalCapError || "Maximum across all projects."}</span>
                </span>
              </label>
              <label class={rowCls}>
                <span class="text-ink">Agents per project</span>
                <span>
                  <input id={`${formId}-project-cap`} aria-label="Agents per project" class={inputCls} type="number" min="0" step="1" bind:value={d.concurrencyCap}
                    aria-invalid={!!projectCapError} aria-describedby={`${formId}-project-cap-help`} />
                  <span id={`${formId}-project-cap-help`} class={hintCls} aria-live="polite">{projectCapError || (d.concurrencyCap === 0 ? "Set a limit in each project." : "Projects can override this limit.")}</span>
                </span>
              </label>
            </SettingsGroup>
            <SettingsGroup title="Shells">
              <div class={rowCls}>
                <label for={`${formId}-temporary-directory`} class="text-faint">Temporary shell directory</label>
                <div><PathInput id={`${formId}-temporary-directory`} label="Temporary shell directory" placeholder="~" bind:value={d.temporaryDirectory} />
                <span class={hintCls}>Outside projects, defaults to your home folder.</span></div>
              </div>
            </SettingsGroup>
            <div class="border-t border-edge pt-4">
              <Button aria-expanded={pollingOpen} aria-controls={`${formId}-polling-frequency`} onclick={() => { pollingOpen = !pollingOpen; }}>
                <Chevron open={pollingOpen} />Polling frequency
              </Button>
              <div id={`${formId}-polling-frequency`} class="mt-3" hidden={!pollingOpen}>
                <div class={rowCls}>
                  <span class="text-ink">Poll interval</span>
                  <PresetInput label="Poll interval" value={d.pollInterval} options={POLL_INTERVALS} onChange={(v) => { d.pollInterval = v; }} />
                </div>
              </div>
            </div>
            {#snippet side()}
              <SettingsGroup title="Limits" help="Team policy can cap the budget or control the merge queue.">
                {#snippet aside()}
                  <span role="status" class="text-sm text-faint">{limitsBusy ? "Saving…" : limitsMsg || "Saves immediately"}</span>
                {/snippet}
                {#if !limits}
                  <p class="text-sm text-faint">Loading limits…</p>
                {:else}
                  <div class={rowCls}>
                    <label for={`${formId}-budget`} class="text-faint">Daily token budget</label>
                    <span>
                      <TeamLock lock={budgetCeiling} version={teamPolicy?.version ?? 0}>
                        <input id={`${formId}-budget`} aria-label="Daily token budget" class="{inputCls} num max-w-40" type="text" inputmode="numeric" autocomplete="off" value={budgetText}
                          aria-invalid={!!budgetError}
                          onfocus={() => (budgetFocused = true)}
                          onblur={() => (budgetFocused = false)}
                          oninput={(e) => { const digits = e.currentTarget.value.replace(/[,\s_]/g, ""); budgetDraft = digits ? Number(digits) : NaN; }}
                          onchange={commitBudget}
                          onkeydown={(e) => { if (e.key === "Enter") commitBudget(); }} />
                      </TeamLock>
                      <span class={hintCls}>{budgetError || (budgetValue === 0 ? "No limit on weighted tokens." : "Weighted tokens across all projects. Use 0 for no limit.")}</span>
                    </span>
                  </div>
                  <div class={rowCls}>
                    <span class="text-ink">Merge queue</span>
                    <TeamLock lock={mergeQueueLock} version={teamPolicy?.version ?? 0}>
                      <label class="flex cursor-pointer items-center gap-2">
                        <Checkbox checked={limits.mergeQueue} disabled={limitsBusy} onchange={() => void saveTeamLimits({ mergeQueue: !limits?.mergeQueue })} />
                        <span>Merge approved, green pull requests one at a time</span>
                      </label>
                    </TeamLock>
                  </div>
                {/if}
                {#if limitsErr}<p role="alert" class="text-sm text-bad">{limitsErr}</p>{/if}
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "work"}
        <section>
          {@render head("Work & managers","defaults","Agent limits")}
          <EditorLayout sideLabel="Manager updates">
            <WorkSettings onOpen={openRules}/>
            {#snippet side()}
              <ManagerNotificationSettings/>
              <div class="border-t border-edge pt-2">{@render sectionLink("notify","Desktop and Slack")}</div>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "linear"}
        <section>
          {@render head("Linear")}
          <EditorLayout sideLabel="Linear workflows">
            <SettingsGroup title="Personal API key">
              <div class="flex flex-wrap items-center justify-between gap-3">
                <div class="min-w-0">
                  {#if !keyStatus}
                    <span class="text-faint">Checking…</span>
                  {:else if keyStatus.resolvable}
                    <span class="text-good"><Icon name="check" size={14} /> Key configured</span>
                  {:else if keyStatus.configured}
                    <span class="text-bad"><Icon name="x" size={14} /> Key configured but unreadable</span>
                    <span class="mt-1 block text-sm text-faint">{keyStatus.source}: {keyStatus.detail}</span>
                  {:else}
                    <span class="text-ink">No key configured</span>
                    <span class="mt-1 block text-sm text-faint">Add a key to browse Linear issues. Enable pickup separately in each project.</span>
                  {/if}
                </div>
                {#if keyStatus?.configured && !keyEditing}
                  <Button id={`${formId}-replace-key`} variant="secondary" onclick={() => editKey(true)}>Replace key…</Button>
                {/if}
              </div>

              {#if !keyStatus?.configured || keyEditing}
                <div class="space-y-2">
                  <div class={rowTopCls}>
                    <label for={`${formId}-linear-key`} class="text-faint">{keyStatus?.configured ? "New API key" : "API key"}</label>
                    <span>
                      <input
                        id={`${formId}-linear-key`}
                        class="{inputCls} font-mono"
                        type="password"
                        autocomplete="off"
                        aria-label="Linear API key"
                        aria-describedby={`${formId}-linear-key-help`}
                        placeholder="lin_api_…"
                        bind:value={keyInput}
                        disabled={keyBusy !== ""}
                        oninput={() => (keyMsg = "")}
                      />
                      <span id={`${formId}-linear-key-help`} class={hintCls}>Create a personal key in Linear → Settings → Security &amp; access → API keys.</span>
                    </span>
                  </div>
                  <div class={rowCls}>
                    <span></span>
                    <span class="flex flex-wrap items-center gap-2">
                      <Button
                        variant="secondary"
                        disabled={!keyInput.trim() || keyBusy !== ""}
                        loading={keyBusy === "validating"}
                        onclick={validateKey}>Validate</Button
                      >
                      <Button
                        variant="primary"
                        disabled={!keyInput.trim() || keyBusy !== ""}
                        loading={keyBusy === "saving"}
                        onclick={saveKey}>Save key</Button
                      >
                      {#if keyStatus?.configured}
                        <Button disabled={keyBusy !== ""} onclick={() => editKey(false)}>Cancel replacement</Button>
                      {/if}
                    </span>
                  </div>
                </div>
              {/if}
              {#if keyMsg}<p role="status" class="text-sm {keyMsgKind === 'good' ? 'text-good' : 'text-bad'}">{keyMsg}</p>{/if}
            </SettingsGroup>
            {#snippet side()}
              <SettingsGroup title="Start work from Linear">
                <div class="grid justify-items-start gap-1">
                  {@render sectionLink("pickup","Linear pickup")}
                  <p class="text-sm text-ink-2">Start a session when an issue matches a project’s filters.</p>
                </div>
                <div class="grid justify-items-start gap-1">
                  {@render sectionLink("linearAgent","Linear agent")}
                  <p class="text-sm text-ink-2">Delegate an issue to Lola directly in Linear.</p>
                </div>
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "linearAgent"}
        <section>
          {@render head("Linear agent")}
          <EditorLayout sideLabel="Linear agent credentials">
            <div class="copy text-sm text-faint"><HelpText label="Linear agent" summary="Delegate issues to Lola in Linear." detail="Installed as a Linear agent, Lola can be assigned, delegated to or @mentioned. Each delegation starts a session, no labels needed, and its progress, PR and questions show up in the issue. The issue's team picks the project." /></div>
            <div class="grid min-w-0 gap-4">
              <label class="flex cursor-pointer items-center gap-2">
                <Checkbox checked={!!d.linearAgentEnabled} onchange={() => { d.linearAgentEnabled = !d.linearAgentEnabled; }} />
                <span>Enabled</span>
              </label>
              <label class={rowCls}>
                <span class="text-ink">Client ID</span>
                <input class="{inputCls} font-mono" type="text" autocomplete="off" spellcheck="false"
                  placeholder="OAuth application client ID" bind:value={d.linearAgentClientId} />
              </label>
              {#if d.linearAgentEnabled && !(d.linearAgentClientId ?? "").trim()}
                <div class={rowCls}><span></span><span role="alert" class="text-sm text-warn">A client ID is required while the agent is enabled.</span></div>
              {/if}
              <label class={rowCls}>
                <span class="text-ink">Poll interval</span>
                <input class="{inputCls} font-mono" type="text" placeholder="15s" bind:value={d.linearAgentPollInterval} />
              </label>
              <label class={rowCls}>
                <span class="text-ink">Callback port</span>
                <span>
                  <input class="{inputCls} num" type="number" min="0" max="65535" placeholder="8790" bind:value={d.linearAgentRedirectPort} />
                  <span class={hintCls}>Register http://localhost:{d.linearAgentRedirectPort || 8790}/callback on the OAuth app.</span>
                </span>
              </label>
              <label class={rowCls}>
                <span class="text-ink">Webhook listen</span>
                <span>
                  <input class="{inputCls} font-mono" type="text" placeholder="127.0.0.1:8789 (optional)" bind:value={d.linearAgentWebhookListen} />
                  <span class={hintCls}>Signed events prompt a poll. Restart the daemon after changes.</span>
                </span>
              </label>
            </div>
            {#snippet side()}
              <SettingsGroup title="Credentials" description="Save each secret separately.">
                <div class="grid gap-1.5">
                  {#if !agentSecrets}
                    <span class="text-faint">Checking…</span>
                  {:else}
                    {@render secretLine(agentSecrets.token, "Installed in Linear (token stored)", "Not installed. Run lola linear-agent login")}
                    {@render secretLine(agentSecrets.clientSecret, "Client secret stored", "No client secret")}
                    {@render secretLine(agentSecrets.webhookSecret, "Webhook secret stored", "No webhook secret (optional)", true)}
                  {/if}
                </div>
                {#each [["client", "Client secret"], ["webhook", "Webhook secret"]] as [kind, caption] (kind)}
                  {@const k = kind as "client" | "webhook"}
                  <div class={rowCls}>
                    <span class="text-faint">{caption}</span>
                    <span class="flex items-center gap-2">
                      <input class="{inputCls} min-w-0 font-mono" type="password" autocomplete="off" aria-label={caption}
                        placeholder="New value" bind:value={agentSecretInput[k]} oninput={() => (agentSecretMsg = "")} />
                      <Button variant="secondary" disabled={!agentSecretInput[k].trim() || agentSecretBusy !== ""}
                        loading={agentSecretBusy === k} onclick={() => saveAgentSecret(k)}>Save</Button>
                    </span>
                  </div>
                {/each}
                {#if agentSecretMsg}
                  <p class="text-sm {agentSecretKind === 'good' ? 'text-good' : 'text-bad'}">{agentSecretMsg}</p>
                {/if}
                <HelpText label="installing the Linear agent" summary="Install from the terminal." detail="Create an OAuth application in Linear (Settings → API), enable it for agents, store its client secret here, then run `lola linear-agent login`. A workspace admin approves the install in the browser. Use the main Save button for the other settings." />
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "project"}
        <section>
          {@render head("Project defaults","pickup","Linear pickup")}
          <EditorLayout sideLabel="Project permissions">
            <SettingsGroup title="Worktree setup" description="Projects can override these defaults.">
              <div class={rowCls}>
                <span class="text-ink">Branch prefix</span>
                <PresetInput label="Branch prefix" value={d.branchPrefix} options={BRANCH_PREFIXES} onChange={(v) => { d.branchPrefix = v; }} />
              </div>
              {@render areaRow("Symlinks", d.symlinks, (v) => { d.symlinks = v; }, ".env\nnode_modules", "one path per line")}
              {@render areaRow("Post-create", d.postCreate, (v) => { d.postCreate = v; }, "npm install", "one command per line")}
              {@render areaRow("Env", d.env, (v) => { d.env = v; }, "KEY=value", "one KEY=value per line")}

            </SettingsGroup>
            {#snippet side()}
              <SettingsGroup title="Plan approval">
                <label class="flex cursor-pointer items-center gap-2">
                  <Checkbox checked={!!d.requirePlan} onchange={() => { d.requirePlan = !d.requirePlan; }} aria-label="Require plan" />
                  <span>Approve a plan before the agent edits files</span>
                </label>
              </SettingsGroup>
              <SettingsGroup title="PR follow-up">
                <label class="flex items-center gap-2">
                  <Checkbox checked={!!d.autoPRComments} onchange={() => { d.autoPRComments = !d.autoPRComments; }} />
                  Automatically address and resolve PR comments
                </label>
                <p class="text-sm text-faint">When idle, the agent pushes fixes and resolves only the threads it addressed.</p>
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "pickup"}
        <section>
          {@render head("Linear pickup","linear","Linear connection")}
          <EditorLayout sideLabel="Pickup rules">
            <SettingsGroup title="Issue labels" description="Defaults for projects that poll Linear. Each project selects its team and workflow states.">
              {#if wsLoading}
                <p role="status" class="text-sm text-faint">Loading workspace labels…</p>
              {:else if wsErr}
                <div role="alert" class="rounded border border-warn/40 bg-warn/10 px-3 py-2 text-sm text-warn">
                  <p>Couldn’t load workspace labels. Retry or enter IDs manually below.</p>
                  <HelpText label="workspace labels error" detail={wsErr} />
                  <Button size="sm" onclick={() => void loadWorkspaceLabels(true)}>Retry workspace labels</Button>
                </div>
              {:else if wsLabels && wsLabels.length === 0}
                <p class="rounded border border-edge bg-canvas px-3 py-2 text-sm text-faint">
                  This workspace has no organisation-level labels. Create one in Linear or paste a UUID.
                </p>
              {/if}

              {#if wsReady}
                <div class={rowTopCls}>
                  <span class="text-ink">Match labels</span>
                  <span>
                    <CheckboxOptions label="Match labels" options={wsLabels ?? []} selected={(d.matchLabels ?? []).filter(isKnownLabel)}
                      onChange={(value) => { d.matchLabels = [...value, ...matchLabelNames]; }} />
                    <span class={hintCls}>Choose labels or enter names below.</span>
                  </span>
                </div>
                {@render areaRow(
                  "Match label names",
                  matchLabelNames,
                  (v) => { d.matchLabels = [...(d.matchLabels ?? []).filter(isKnownLabel), ...v]; },
                  "one name per line, e.g. agent/agent-ready",
                  NAME_HINT,
                )}
              {:else}
                {@render areaRow(
                  "Match labels",
                  d.matchLabels,
                  (v) => { d.matchLabels = v; },
                  "one name or UUID per line",
                  NAME_HINT,
                )}
              {/if}

              {#if d.dedupMode === "label"}
                {@render labelRow(PICKUP_FIELDS.onSentSetLabel, d.onSentSetLabel, (v) => { d.onSentSetLabel = v; })}
              {/if}
              {@render labelRow("Blocked label", d.blockedLabelId, (v) => { d.blockedLabelId = v; })}
            </SettingsGroup>
            {#snippet side()}
              <SettingsGroup title="Pickup rules">
                {@render selectRow(
                  PICKUP_FIELDS.matchMode,
                  d.matchMode,
                  LABEL_MATCHING,
                  (v) => { d.matchMode = v; },
                )}
                {@render selectRow(
                  PICKUP_FIELDS.dedupMode,
                  d.dedupMode,
                  REPEAT_PICKUP,
                  (v) => { d.dedupMode = v; },
                )}
                {#if sortKeys.length}
                  <div class={rowTopCls}>
                    <span class="flex items-center gap-1.5 text-faint">
                      <span>Priority sort</span>
                      <HelpText label="priority order" detail="Numbers show the tie-break order. Click a key to add or remove it. Empty uses priority, then creation time." />
                    </span>
                    <span>
                      <div class="space-y-1 rounded border border-edge p-1">
                        {#each sortKeys as k (k)}
                          {@const rank = (d.prioritySort ?? []).indexOf(k)}
                          <Button block class="h-auto! py-1 text-left" onclick={() => toggleSortKey(k)}>
                            <span
                              class="w-4 shrink-0 text-center font-mono {rank >= 0 ? 'text-accent-ink' : 'text-faint/40'}"
                            >{rank >= 0 ? rank + 1 : "·"}</span>
                            <span class="grid min-w-0 whitespace-normal">
                              <span>{k === "createdAt" ? "Creation time" : k === "priority" ? "Priority" : k}</span>
                              <span class="text-sm text-faint">{SORT_KEY_HELP[k] ?? ""}</span>
                            </span>
                          </Button>
                        {/each}
                      </div>
                      <span class={hintCls}>Click to order.</span>
                    </span>
                  </div>
                {:else}
                  {@render areaRow(
                    "Priority sort",
                    d.prioritySort,
                    (v) => { d.prioritySort = v; },
                    "priority\ncreatedAt",
                    "one key per line. Empty means priority, then createdAt",
                  )}
                {/if}
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "notify"}
        <section>
          {@render head("Notifications","work","Manager notifications")}
          <EditorLayout sideLabel="Slack settings" balanced>
            <SettingsGroup title="Desktop">
              <label class="flex cursor-pointer items-center gap-2">
                <Checkbox bind:checked={d.notifyDesktop} />
                <span>Desktop notifications</span>
              </label>
            </SettingsGroup>
            {#snippet side()}
              <SettingsGroup title="Slack">
                <label class={rowTopCls}>
                  <span class="text-ink">Webhook environment variable</span>
                  <div>
                    <input class={inputCls} type="text" placeholder="LOLA_SLACK_WEBHOOK" bind:value={d.slackWebhookEnv} />
                    <span class={hintCls}>Keep the webhook URL in the named variable.</span>
                  </div>
                </label>
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "ai"}
        <section>
          {@render head("AI")}
          <AISettings bind:value={d.ai} defaultProvider={d.agent || 'claude'}/>
          <div class="mt-6 border-t border-edge pt-4">
            <CommitInstructions bind:value={d.commitInstructions}/>
          </div>
        </section>
      {:else if tab === "assistants"}
        <section>
          {@render head("Assistants")}
          <p class="mb-6 text-sm text-faint" data-assistants-cost>Both assistants are off by default. Each call uses tokens.</p>
          <EditorLayout sideLabel="Summary settings" balanced>
            <SettingsGroup title="Status interpretation" description="Reads the session screen to estimate progress and write a headline.">
              <label class="flex cursor-pointer items-center gap-2">
                <Checkbox bind:checked={d.statusAgentEnabled} />
                <span>Interpret session status</span>
              </label>
            </SettingsGroup>
            {#if d.statusAgentEnabled}
              <SettingsGroup title="Agent and model">
                <AgentModelFields provider={d.statusAgentAgent || "claude"} model={d.statusAgentModel ?? ""} rowClass={rowCls}
                  onProviderChange={(value) => {
                    statusBinaries.set(d.statusAgentAgent || "claude", d.statusAgentBin);
                    d.statusAgentAgent = value;
                    d.statusAgentBin = statusBinaries.get(value) ?? "";
                  }}
                  onModelChange={(value) => { d.statusAgentModel = value; }} />
                <Disclosure label="Executable override">
                  <div class="mt-3 {rowCls}">
                    <span class="text-ink">Binary</span>
                    <PresetInput label="Binary" value={d.statusAgentBin} pathKind="file"
                      options={[{ value: "", label: `Default (${agentName(d.statusAgentAgent || "claude")} from PATH)` }, { value: d.statusAgentAgent || "claude", label: agentName(d.statusAgentAgent || "claude") }]}
                      onChange={(v) => { d.statusAgentBin = v; }} placeholder={`/path/to/${d.statusAgentAgent || "claude"}`} />
                  </div>
                </Disclosure>
              </SettingsGroup>
              <SettingsGroup title="Frequency and limits">
                <label class={rowCls}>
                  <span class="text-ink">Timeout (seconds)</span>
                  <input class={inputCls} type="number" min="0" bind:value={d.statusAgentTimeout} />
                </label>
                <label class={rowCls}>
                  <span class="text-faint">Min interval (s)</span>
                  <input class={inputCls} type="number" min="0" bind:value={d.statusAgentMinInterval} />
                </label>
                <label class={rowCls}>
                  <span class="text-ink">Max per cycle</span>
                  <input class={inputCls} type="number" min="0" bind:value={d.statusAgentMaxPerCycle} />
                </label>
              </SettingsGroup>
              <SettingsGroup title="Evidence">
                <label class={rowCls}>
                  <span class="text-ink">Min confidence</span>
                  <input class={inputCls} type="number" min="0" max="1" step="0.05" bind:value={d.statusAgentMinConfidence} />
                </label>
                <label class="flex cursor-pointer items-center gap-2">
                  <Checkbox bind:checked={d.statusAgentIncludeTranscript} />
                  <span>Include transcript tail</span>
                </label>
              </SettingsGroup>
            {/if}
            {#snippet side()}
              <SettingsGroup title="Session summaries" description="Summarize escalated or approved sessions.">
                <label class="flex cursor-pointer items-center gap-2">
                  <Checkbox bind:checked={d.brainEnabled} />
                  <span>Summarize sessions</span>
                </label>
              </SettingsGroup>
              {#if d.brainEnabled}
                <SettingsGroup title="When to summarize">
                  <label class="flex cursor-pointer items-center gap-2">
                    <Checkbox bind:checked={d.brainSummarizeEscalation} />
                    <span>Summarize on escalation</span>
                  </label>
                  <label class="flex cursor-pointer items-center gap-2">
                    <Checkbox bind:checked={d.brainSummarizeApproved} />
                    <span>Summarize on approved</span>
                  </label>
                </SettingsGroup>
                <SettingsGroup title="Model and limits">
                  {#if d.ai?.[d.agent || 'claude']?.enabled}
                    <p class={hintCls}>Uses the Session summaries AI profile.</p>
                    <Button size="sm" onclick={()=>selectTab('ai')}>Configure AI profiles</Button>
                  {:else}<AgentModelFields provider="claude" model={d.brainModel} rowClass={rowCls}
                    onModelChange={(value) => { d.brainModel = value; }} />{/if}
                  <label class={rowCls}>
                    <span class="text-ink">Timeout (seconds)</span>
                    <input class={inputCls} type="number" min="0" bind:value={d.brainTimeout} />
                  </label>
                </SettingsGroup>
              {/if}
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "hub"}
        <!-- Drawn below, outside this chain: it stays mounted once visited. -->
      {:else if tab === "sandbox"}
        <section>
          {@render head("Sandbox")}
          <SandboxSettings formId={`${formId}-sandbox`} />
        </section>
      {:else if tab === "sshhosts"}
        <!-- The SSH editor stays mounted below so tab changes preserve its draft. -->
      {:else if tab === "web" && !browserUI}
        <section>
          {@render head("Web access")}
          <WebAccess />
        </section>
      {:else if tab === "remote" && !browserUI}
        <section>
          {@render head("Phones")}
          <EditorLayout sideLabel="Network sharing">
            <SettingsGroup title="Access" description="Paired phones can view sessions and reply.">
              <label class="flex cursor-pointer items-center gap-2">
                <Checkbox bind:checked={d.remoteEnabled} />
                <span>Allow phones to connect</span>
              </label>
              <div class={rowCls}>
                <span class="text-ink">Reachable from</span>
                <span class="grid gap-1">
                  <Select
                    aria-label="Reachable from"
                    value={bindShowsLiteral ? BIND_LITERAL : d.remoteBind}
                    onchange={(e) => onBindChange(e.currentTarget.value)}>
                    {#each remoteBinds as b (b)}<option value={b}>{BIND_LABEL[b] ?? b}</option>{/each}
                    <option value={BIND_LITERAL}>IP address…</option>
                  </Select>
                </span>
              </div>
              {#if bindShowsLiteral}
                <label class={rowCls}>
                  <span class="text-ink">Address</span>
                  <input
                    class="{inputCls} font-mono"
                    type="text"
                    placeholder="192.168.1.20"
                    bind:value={d.remoteBind} />
                </label>
                <div class="copy text-sm text-faint"><HelpText label="bind address" summary="Enter a numeric IP address." detail="Lola validates this address offline. Hostnames require a network lookup." /></div>
              {/if}
              <label class={rowCls}>
                <span class="text-ink">Port</span>
                <input class={inputCls} type="number" min="0" max="65535" bind:value={d.remotePort} />
              </label>

            </SettingsGroup>
            {#snippet side()}
              <SettingsGroup title="On your network">
                <!-- A DISCLOSURE rather than a convenience, which is why it is off
                     by default and why the copy leads with what it announces. What
                     it buys is RECONNECTION, not pairing: the key and the pin
                     already work on any network, and only the address the phone
                     stored at pairing time goes stale. -->
                <div class="pt-1">
                  <label class="flex cursor-pointer items-center gap-2">
                    <Checkbox bind:checked={d.remoteAdvertise} />
                    <span>Advertise on the local network</span>
                  </label>
                  <div class="ml-6"><HelpText label="Advertise on the local network" summary="Paired phones can find this Mac." detail="Announces remote-control availability to nearby devices so paired phones can reconnect on new networks. The announcement contains a version, but no hostname or access key." /></div>
                </div>

                <!-- The ACTIVE session's dev servers, republished. Off by default
                     like the two above, and worth having because the alternative is
                     `--host 0.0.0.0` in every project: permanent, well-known and on
                     every network, where this is temporary, random and scoped to
                     one address lola discovered itself. -->
                <div class="pt-1">
                  <label class="flex cursor-pointer items-center gap-2">
                    <Checkbox bind:checked={d.remoteDevForward} />
                    <span>Publish dev servers of the active session</span>
                  </label>
                  <div class="ml-6"><HelpText label="Publish dev servers of the active session" summary="Anyone on this network can reach them." detail="Shares the active session’s local dev servers on one private interface and a temporary port. Anyone on that network can reach them while the session is active." /></div>
                </div>
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
          <div class="mt-6 border-t border-edge pt-4">
            <PhonesPanel bind:relay={d.remoteRelay} onJoinHub={() => selectTab("hub")} />
          </div>
        </section>
      {:else if tab === "appearance"}
        <section>
          {@render head("Appearance")}
          <EditorLayout sideLabel="Session display">
            <SettingsGroup title="Theme">
              <SystemThemePicker value={themePreference} {themeIds} onchange={previewAppearance} />
              <p class="text-sm text-faint">Preview a theme, then save to keep it.</p>
              <!-- Grid, not flex: WKWebView does not stretch a flex child inside a
                   flex column, so a flex layout that fills correctly in Chrome
                   collapses to content width in the packaged .app. -->
              {#if !themePreference.followSystem}
                <div class="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,180px),1fr))]">
                  {#each themeIds as id (id)}
                    <ThemeSwatch {id} selected={themeId === id} onclick={() => previewTheme(id)} />
                  {/each}
                </div>
              {/if}
            </SettingsGroup>
            {#snippet side()}
              <!-- Applies at once and never joins the form's save: it is this viewer's own preference,
                   in localStorage, and config.toml and the daemon never read it. A session you picked
                   a view for keeps it. -->
              <SettingsGroup title="Session view">
                <div class="grid justify-items-start gap-2" data-open-sessions-in>
                  <span class="text-ink">Open sessions in</span>
                  <div class="seg" role="group" aria-label="Open sessions in">
                    <Button size="xs" selected={terms.globalView === "conversation"} onclick={() => terms.setGlobalView("conversation")}>Conversation</Button>
                    <Button size="xs" selected={terms.globalView === "terminal"} onclick={() => terms.setGlobalView("terminal")}>Terminal</Button>
                  </div>
                </div>
                <p class="text-sm text-faint">Applies immediately. Sessions with a saved view keep it.</p>
              </SettingsGroup>
            {/snippet}
          </EditorLayout>
        </section>
      {:else if tab === "review"}
        {@render head("Review")}
        <SettingsGroup title="Reviewers" description="Reviewers read pull requests without changing code.">
          {#if d.reviewLegacy}
            <div class="grid justify-items-start gap-2">
              <p class="flex items-center gap-1.5 text-ink"><Icon name="circle-alert" size={14} class="text-warn" />Migrate the legacy review config to edit reviewers.</p>
              <Button variant="secondary" size="md" onclick={migrateReview}>Migrate to providers</Button>
            </div>
          {/if}

          {#if !reviewKinds.length}
            <!-- Not "no providers": the config may well have some. Without the
                 backend's kind descriptors this form cannot draw them with the
                 right fields, so it says so instead of drawing them wrong. -->
            <p class="text-ink-2" role="status">
              {#if reviewKindsError}
                Could not read the list of reviewers: {reviewKindsError}
              {:else}
                Loading reviewers…
              {/if}
            </p>
          {/if}

          <TeamLock lock={reviewLock} version={teamPolicy?.version ?? 0} disable={false}>
          <div class="grid gap-3">
          {#if reviewKinds.length && providers().length}
          <div class="divide-y divide-edge/60 border-y border-edge/60">
          {#each providers() as p (p.provider)}
            {@const name = providerName(p.provider)}
            {@const open = !!reviewOpen[p.provider]}
            {@const lacks = reviewLacks(p)}
            <section aria-label={`${name} review`} class:opacity-60={d.reviewLegacy}>
              <div class="grid min-h-12 grid-cols-[auto_minmax(0,1fr)] items-center gap-3">
                <Checkbox aria-label={`Use ${name}`} title={p.enabled ? "On" : "Off"} disabled={d.reviewLegacy || !!reviewLock} checked={p.enabled}
                  onchange={(e) => { p.enabled = e.currentTarget.checked; reviewOpen[p.provider] = p.enabled; }} />
                <button type="button" aria-label={`${name} settings`} aria-expanded={open} aria-controls={`${formId}-review-${p.provider}`}
                  class="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-3 rounded-md py-2 text-left" onclick={() => (reviewOpen[p.provider] = !open)}>
                  <span class="grid min-w-0 gap-0.5">
                    <span class="font-medium {p.enabled ? 'text-ink' : 'text-ink-2'}">{name}</span>
                    <span class="truncate text-sm {lacks && p.enabled ? 'text-warn' : 'text-faint'}">{lacks && p.enabled ? lacks : reviewSummary(p)}</span>
                  </span>
                  <Chevron {open} class="mr-1 text-faint" />
                </button>
              </div>

              <div id={`${formId}-review-${p.provider}`} hidden={!open}>
              {#if open}
                <div class="grid gap-4 pt-1 pb-5 pl-7">
                  <EditorLayout sideLabel="{name} review actions">
                    {#if isCLI(p.provider)}
                      <label class={rowCls}>
                        <span>Command{needsCommand(p.provider) ? " *" : ""}</span>
                        <input class="{inputCls} font-mono" type="text" disabled={d.reviewLegacy} bind:value={p.command}
                          placeholder={needsCommand(p.provider) ? "greptile review --plain" : "coderabbit review"} />
                      </label>
                    {/if}
                    {#if agentOf(p.provider)}
                      <AgentModelFields provider={agentOf(p.provider)} model={p.model} disabled={d.reviewLegacy} rowClass={rowCls}
                        onModelChange={(value) => { p.model = value; }} />
                    {/if}
                    {#if isWatch(p.provider)}
                      <label class={rowCls}>
                        <span>Author{needsAuthor(p.provider) ? " *" : ""}</span>
                        <input class={inputCls} type="text" disabled={d.reviewLegacy} bind:value={p.author}
                          placeholder={needsAuthor(p.provider) ? "GitHub bot username" : "coderabbitai"} />
                      </label>
                    {:else}
                      <div class={rowTopCls}>
                        <span>Starts</span>
                        <label class="flex cursor-pointer items-center gap-2">
                          <Checkbox disabled={d.reviewLegacy} bind:checked={p.onPrOpen} />
                          <span>Review when a pull request opens</span>
                        </label>
                      </div>
                    {/if}
                    {#if !isWatch(p.provider)}
                      <Disclosure label="Advanced settings" class="-ml-2.5">
                        <div class="grid gap-4 pt-3 pl-2.5">
                          <label class={rowCls}>
                            <span>Timeout (seconds)</span>
                            <input class={inputCls} type="number" min="0" disabled={d.reviewLegacy} bind:value={p.timeoutSeconds} />
                          </label>
                          {#if isCLI(p.provider)}
                            <div class={rowTopCls}>
                              <span>Base flag</span>
                              <PresetInput label="Base flag" value={p.baseFlag} options={BASE_FLAGS} disabled={d.reviewLegacy} onChange={(v) => { p.baseFlag = v; }} />
                            </div>
                          {/if}
                          <div class={rowTopCls}>
                            <span>While it runs</span>
                            <label class="flex cursor-pointer items-center gap-2">
                              <Checkbox disabled={d.reviewLegacy} bind:checked={p.visible} />
                              <span>Watch it run</span>
                            </label>
                          </div>
                          <div class={rowTopCls} role="group" aria-label="Fallback reviewers">
                            <span class="flex items-center gap-1">If it fails, try<HelpText label="fallback reviewers" detail="Try these reviewers in order if this one fails. Remove and re-add to reorder." /></span>
                            <span class="grid gap-2">
                              {#each fallbackFor(p.provider) as k}
                                <label class="flex cursor-pointer items-center gap-2">
                                  <Checkbox disabled={d.reviewLegacy} checked={(p.fallback ?? []).includes(k)}
                                    onchange={(e) => toggleFallback(p, k, (e.currentTarget as HTMLInputElement).checked)} />
                                  <span>{providerName(k)}</span>
                                  {#if (p.fallback ?? []).includes(k)}<span class="num text-sm text-faint">{p.fallback.indexOf(k) + 1}</span>{/if}
                                </label>
                              {/each}
                            </span>
                          </div>
                        </div>
                      </Disclosure>
                    {/if}
                    {#if !d.reviewLegacy}
                      <div class="-ml-2.5"><Button variant="danger" aria-label={`Remove ${name}`} onclick={() => removeProvider(p.provider)}>Remove reviewer</Button></div>
                    {/if}
                    {#snippet side()}
                      <div class="grid gap-3" role="group" aria-label="After review">
                        <h4 class="font-semibold">After review</h4>
                        <span class="grid gap-2">
                          <label class="flex cursor-pointer items-center gap-2">
                            <Checkbox disabled={d.reviewLegacy} bind:checked={p.sendToAgent} />
                            <span>Send to agent</span>
                          </label>
                          <label class="flex cursor-pointer items-center gap-2">
                            <Checkbox disabled={d.reviewLegacy} bind:checked={p.notify} />
                            <span>Notify me</span>
                          </label>
                          {#each transportsFor(p.provider).filter((t) => t !== "lola") as t}
                            <label class="flex cursor-pointer items-center gap-2">
                              <Checkbox disabled={d.reviewLegacy} checked={(p.transports ?? []).includes(t)}
                                onchange={(e) => toggleTransport(p, t, (e.currentTarget as HTMLInputElement).checked)} />
                              <span>{t === "github" ? "Post on GitHub" : "Post on Linear"}</span>
                            </label>
                            {#if t === "github" && !isWatch(p.provider) && (p.transports ?? []).includes("github")}
                              <label class="ml-6 flex cursor-pointer items-center gap-2">
                                <Checkbox disabled={d.reviewLegacy} bind:checked={p.githubInline} />
                                <span>Inline PR threads</span>
                              </label>
                            {/if}
                          {/each}
                          {#if !isWatch(p.provider)}
                            <span class="flex items-center gap-1">
                              <label class="flex cursor-pointer items-center gap-2">
                                <Checkbox disabled={d.reviewLegacy} checked={p.githubStatus ?? false}
                                  onchange={(e) => (p.githubStatus = (e.currentTarget as HTMLInputElement).checked)} />
                                <span>Commit status gate</span>
                              </label>
                              <HelpText label={`Commit status gate for ${name}`} detail={`Posts lola/review/${p.provider} on the PR head and re-reviews each new head; require it in a ruleset to block merges on blocking findings.`} />
                            </span>
                          {/if}
                        </span>
                      </div>
                    {/snippet}
                  </EditorLayout>
                </div>
              {/if}
              </div>
            </section>
          {/each}
          </div>
          {/if}

          {#if !d.reviewLegacy && providers().length === 0}
            <p class="text-ink-2">No reviewer yet.</p>
          {/if}

          {#if !d.reviewLegacy && missingKinds().length}
            <Disclosure label="Add reviewer" class="-ml-2.5">
              <div class="flex flex-wrap items-center gap-2 pt-3 pl-2.5">
                {#each missingKinds() as k}
                  <Button variant="secondary" class="whitespace-normal! text-left" title={kindLabel(k)} onclick={() => { addProvider(k); reviewOpen[k] = true; }}>{providerName(k)}</Button>
                {/each}
              </div>
            </Disclosure>
          {/if}
          </div>
          </TeamLock>
        </SettingsGroup>
        <SettingsGroup title="Specialists" description="Add focused checks to a reviewer.">
          <ReviewProfiles bind:profiles={d.reviewProfiles} specialties={d.reviewSpecialties ?? []} providers={d.reviewProviders ?? []} kinds={reviewKinds} />
        </SettingsGroup>
      {/if}
      {#if sshVisited}
        <section hidden={tab !== "sshhosts"}>
          <SSHHostSettings bind:this={sshEditor} onDirty={(v) => (sshHostDirty = v)} />
        </section>
      {/if}
      <!-- The Team hub tab stays MOUNTED once visited: its drafts (a key being
           typed, a number not valid yet) must survive a look at another tab,
           so the overlay's Save can lead back to them instead of losing them. -->
      {#if hubVisited}
        <section hidden={tab !== "hub"}>
          {@render head("Team hub")}
          <HubSettings values={d} policy={teamPolicy} onChange={(patch) => Object.assign(d, patch)}
            onSaved={(patch) => {
              // Already in config.toml: the values AND the dirty baseline take it.
              Object.assign(d, patch);
              if (loaded) loaded = { ...loaded, ...($state.snapshot(patch) as Partial<SettingsDTO>) };
            }}
            onIdentityChange={() => void loadTeamPolicy()} onOpenTab={selectTab} onDirty={(v) => (hubDirty = v)} />
        </section>
      {/if}
    </div>
    </SettingsNav>
  {/if}

  {#snippet footer()}
  <!-- The save error, inline and above the footer where it can't hide behind the
       backdrop. A Go error can be long and multi-line, so it wraps rather than
       truncating and stays selectable; dismissable, and cleared on the next save. -->
  {#if saveErr}
    <div role="alert" class="mb-3 flex max-h-32 items-start gap-2 overflow-auto rounded border border-bad/40 bg-bad/10 px-3 py-2 text-sm text-bad">
      <span class="min-w-0 flex-1 font-mono break-words whitespace-pre-wrap select-text">{saveErr}</span>
      <Button variant="danger" size="xs" icon aria-label="Dismiss error" onclick={() => (saveErr = "")}><Icon name="x" size={14} /></Button>
    </div>
  {/if}

    <div class="flex items-center justify-end gap-2">
      {#if dto && !saving}
        <span role="status" class="mr-auto flex items-center gap-2 text-sm {changed ? 'text-ink' : 'text-faint'}">
          {#if changed}<span class="size-1.5 rounded-full bg-accent" aria-hidden="true"></span>Unsaved changes{:else}No unsaved changes{/if}
        </span>
      {/if}
      <Button size="md" onclick={requestClose}>{changed || !dto ? "Cancel" : "Close"}</Button>
      <Button variant="primary" size="md" onclick={save} disabled={saving || loading || !dto || !changed}>
        {saving ? "Saving…" : "Save"}
      </Button>
    </div>
  {/snippet}
</Modal>

<style>
  /* A field responds to its own column, including inside the side panel. */
  .settings-content, .settings-content :global(.editor-fields) { container-type: inline-size; }
  .settings-content :global(.editor-fields > .settings-group + .settings-group) {
    margin-top: 0;
    padding-top: 16px;
  }
  .settings-content :global(.editor-fields > .settings-group > header) { margin-bottom: 12px; }
  .settings-content :global(aside.editor-fields) { background: color-mix(in srgb, var(--color-canvas) 52%, var(--color-panel)); }
  .settings-content :global(aside.editor-fields h4) { font-size: 13px; font-weight: 600; }
  .settings-content :global(.settings-field > :last-child) { min-width: 0; }
  .settings-heading, .settings-content :global([data-ssh-settings] > h3) {
    font-size: 18px;
    line-height: 24px;
    font-weight: 600;
    color: var(--color-ink);
  }
  .settings-content :global([data-ssh-settings] > h3) { margin-bottom: 16px; }
  .settings-content :global(.settings-field > :first-child) { color: var(--color-ink); }
  .settings-content :global(input[type="number"]) { width: 7.5rem; max-width: 100%; }
  .settings-content :global(.settings-field > span) { min-width: 0; }
  @container (min-width: 441px) and (max-width: 580px) {
    .settings-content :global(.settings-field) { grid-template-columns: 9rem minmax(0, 1fr); column-gap: 1rem; }
  }
  @container (max-width: 440px) {
    .settings-content :global(.settings-field) { grid-template-columns: minmax(0, 1fr); gap: 0.375rem; }
  }
  @container (min-width: 316px) and (max-width: 440px) {
    .settings-content :global(.settings-field:has(> input[type="number"])) {
      grid-template-columns: minmax(0, 1fr) 7.5rem;
      align-items: center;
      gap: 12px;
    }
  }
</style>
