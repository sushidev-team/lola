<script lang="ts">
  import { pickHostPath } from "$lib/pickHostPath";
  import { renameListedProject, removeListedProjects } from "$lib/projectlists.svelte";
  import Chevron from "$lib/components/Chevron.svelte";
  import type { IconName } from "$lib/icons";
  import Icon from "$lib/components/Icon.svelte";
  import { onMount, onDestroy, tick, untrack, type Snippet } from "svelte";
  import { linesToText, splitLines, cleanLines } from "$lib/lines";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { scrollfade } from "$lib/scrollfade";
  import { overlayClose } from "$lib/overlayClose";
  import { deepEqual } from "$lib/deepEqual";
  import Modal from "$lib/components/Modal.svelte";
  import PortSetupReview from "./PortSetupReview.svelte";
  import SettingsNav from "$lib/components/SettingsNav.svelte";
  import WorkSettings from "$lib/components/work/WorkSettings.svelte";
  import { managerAllows, work } from "$lib/work.svelte";
  import CommitInstructions from "$lib/components/CommitInstructions.svelte";
  import EditorLayout from "$lib/components/EditorLayout.svelte";
  import HelpText from "$lib/components/HelpText.svelte";
  import Button from "$lib/components/Button.svelte";
  import CheckboxOptions from "$lib/components/CheckboxOptions.svelte";
  import { PICKUP_FIELDS, LABEL_MATCHING, REPEAT_PICKUP, ENTRY_FORMAT, FIELD_KEYS, settingsSaveError } from "$lib/settingsFields";
  import Checkbox from "$lib/components/Checkbox.svelte";
  import AgentModelFields from "$lib/components/AgentModelFields.svelte";
  import PresetInput from "$lib/components/PresetInput.svelte";
  import VariableMenu from "$lib/components/VariableMenu.svelte";
  import { commandVariables, envValueVariables, insertVariable, type VariableGroup } from "$lib/fieldVariables";
  import { BRANCH_PREFIXES } from "$lib/settingPresets";
  import Select from "$lib/components/Select.svelte";
  import SandboxLoginPrompt from "$lib/components/SandboxLoginPrompt.svelte";
  import SandboxToolchains from "$lib/components/SandboxToolchains.svelte";
  import { ConfigService, DaemonService, LinearService } from "@bindings/desktop";
  import { slug, slugTyping, displayName } from "$lib/slug";
  import { labelIdsFor } from "$lib/labelpick";
  import { askRemoveStack } from "$lib/removeAsk";
  import type {
    ProjectFormDTO,
    InheritsDTO,
    PathInfoDTO,
    SettingsDTO,
    LinearTeam,
    LinearTeamMeta,
    LinearOption,
    StackFolderAppDTO,
  } from "@bindings/desktop/models";

  // A project IS the poll unit, so this one overlay covers the whole
  // [[project]] table: repo setup, the Linear filter, labels and write-back.
  //
  // A STACK and a stack MEMBER split that table between them (see
  // internal/config/stack.go): the stack owns the issue side (filter, agent,
  // branch prefix, write-back) and has no checkout; a member owns its
  // repository. Each sees only its own half — a member's copies of the
  // stack-owned keys stay in the DTO untouched (hidden, never cleared), so
  // leaving the stack gives them back.
  const ALL_TABS = [
    { id: "repo", label: "General", group: "Project", icon: "folder" },
    { id: "work", label: "Work & managers", group: "Project", icon: "kanban" },
    { id: "execution", label: "Execution", group: "Project", icon: "cpu" },
    { id: "worktree", label: "Worktree setup", group: "Project", icon: "git-branch" },
    { id: "stack", label: "Stack", group: "Project", icon: "layers" },
    { id: "members", label: "Members", group: "Project", icon: "layers" },
    { id: "filter", label: "Issue pickup", group: "Linear", icon: "list-filter" },
    { id: "writeback", label: "Linear updates", group: "Linear", icon: "arrow-right-left" },
  ] as const;
  type Role = "project" | "stack" | "member";
  const TABS_FOR: Record<Role, string[]> = {
    project: ["repo", "execution", "worktree", "work", "filter", "writeback"],
    stack: ["repo", "execution", "work", "filter", "writeback", "members"],
    member: ["repo", "worktree", "stack", "work"],
  };

  // The [defaults]-inheritable keys, mirroring config.ProjectInherits. A set bit
  // means the value shown is [defaults]', not this project's.
  const INHERIT_KEYS = [
    "symlinks",
    "postCreate",
    "env",
    "matchLabels",
    "matchMode",
    "onSentSetLabel",
    "blockedLabelId",
    "dedupMode",
    "prioritySort",
    "requirePlan",
    "autoPRComments",
  ] as const;
  type InheritKey = (typeof INHERIT_KEYS)[number];

  // The bindings hand back class instances, which $state does NOT deep-proxy —
  // so the DTO is copied into plain objects on load and reassembled on save.
  let f = $state<ProjectFormDTO | null>(null);
  // [defaults] values, so "revert to inherit" can refill a control with what
  // will actually apply rather than leaving the override text behind.
  let defaults = $state<SettingsDTO | null>(null);
  let loadErr = $state("");
  let saving = $state(false);
  let customCap = $state(false);
  // A save that the daemon rejects used to surface only as a footer flash — behind
  // this backdrop, truncated, gone in 4s — so it read like a save that just didn't
  // close. Held here and shown inline instead; cleared on the next attempt.
  let saveErr = $state("");
  let confirmRemove = $state(false);
  let tab = $state(nav.overlayTab === "labels" ? "filter" : ALL_TABS.some((t) => t.id === nav.overlayTab) ? nav.overlayTab : "repo");
  const role = $derived<Role>(f?.kind === "stack" ? "stack" : f?.stack ? "member" : "project");
  const invalidCap = $derived(!!f && customCap && !(Number.isInteger(f.concurrencyCap) && f.concurrencyCap > 0));
  const TABS = $derived(ALL_TABS
    .filter((t) => TABS_FOR[role].includes(t.id) && (t.id !== "work" || !f?.isNew))
    .map(t => ({ ...t, alert: t.id === "execution" && invalidCap })));
  // A tab the role does not have (a deep link to "filter" on a member, say)
  // falls back to General rather than rendering nothing.
  const shownTab = $derived(TABS.some((t) => t.id === tab) ? tab : "repo");
  let heading = $state<HTMLHeadingElement>();
  async function followLink(id: string) {
    tab = id;
    await tick();
    heading?.focus({ preventScroll: true });
  }

  // A member's Linear side is its stack's: the label picker lists the STACK's
  // team labels, and the form links there. Loaded once on open.
  let stackForm = $state<ProjectFormDTO | null>(null);
  /** The team whose metadata the pickers show: the stack's, for a member. */
  const metaTeam = $derived(role === "member" ? (stackForm?.teamId ?? "") : (f?.teamId ?? ""));
  // A stack's members, live from the store (membership is changed in the
  // sidebar, not here).
  const stackMembersList = $derived(f && role === "stack" ? store.projects.filter((p) => p.stack === origName) : []);
  /*
   * Member labels, edited on the stack's Members tab and saved with the stack
   * (ConfigService.SetStackMemberLabels touches ONLY each member's labels).
   * memberBase is what the member had when the form first saw it, so an
   * untouched tab adds nothing to `dirty`.
   */
  let memberLabels = $state<Record<string, string[]>>({});
  let memberBase = $state<Record<string, string[]>>({});
  let memberOpen = $state("");
  let memberCandidates = $state<{ app: StackFolderAppDTO; include: boolean }[]>([]);
  const pendingMembers = $derived(memberCandidates.filter((c) => c.include && !c.app.blocked).map((c) => c.app));
  let scanningMembers = $state(false);
  let addingMembers = $state(false);
  let memberAddNote = $state("");
  let memberScanDone = $state(false);
  let memberScanErr = $state("");
  let memberScanPath = $state("");
  let memberScanRequest = 0;
  onDestroy(() => { memberScanRequest++; });

  async function scanMembers(pick: boolean) {
    if (scanningMembers || addingMembers || saving) return;
    const request = ++memberScanRequest;
    const stack = origName;
    scanningMembers = true;
    memberScanErr = "";
    memberAddNote = "";
    try {
      const path = pick ? await pickHostPath(memberScanPath) : "";
      if (request !== memberScanRequest || (pick && !path)) return;
      const scan = await ConfigService.ScanStackMembers(stack, path);
      if (request !== memberScanRequest || stack !== origName) return;
      if (path) memberScanPath = path;
      const candidates = new Map(memberCandidates.map((c) => [c.app.path, c]));
      for (const app of scan.apps ?? []) {
        const prev = candidates.get(app.path);
        candidates.set(app.path, { app: { ...app }, include: !app.blocked && (prev?.include ?? true) });
      }
      memberCandidates = [...candidates.values()].filter((c) => !stackMembersList.some((m) => m.name === c.app.project));
      memberScanDone = true;
    } catch (e) {
      if (request === memberScanRequest) memberScanErr = `Could not scan folders: ${String(e)}`;
    } finally {
      if (request === memberScanRequest) scanningMembers = false;
    }
  }

  async function addSelectedMembers() {
    if (addingMembers || scanningMembers || saving || !pendingMembers.length) return;
    const apps = [...pendingMembers];
    addingMembers = true;
    memberScanErr = "";
    memberAddNote = "";
    try {
      await ConfigService.AddStackMembersFromFolder(origName, apps);
      const added = new Set(apps.map((a) => a.path));
      memberCandidates = memberCandidates.filter((c) => !added.has(c.app.path));
      memberScanDone = false;
      await store.refresh();
      memberAddNote = `Added ${apps.length} ${apps.length === 1 ? "repository" : "repositories"}.`;
    } catch (e) {
      memberScanErr = `Could not add repositories: ${String(e)}`;
    } finally {
      addingMembers = false;
    }
  }
  $effect(() => {
    for (const m of stackMembersList) {
      if (m.name in memberBase) continue;
      memberBase[m.name] = [...(m.labels ?? [])];
      memberLabels[m.name] = [...(m.labels ?? [])];
    }
  });
  const memberChanged = $derived(
    Object.keys(memberLabels).filter((n) => !deepEqual(cleanLines(memberLabels[n]), cleanLines(memberBase[n]))),
  );

  // The DTO exactly as it was loaded, so a close can tell real edits from an
  // untouched form and only prompt to discard when something changed. Snapshotted
  // AFTER the normalization below so the comparison is against the same shape the
  // form mutates, not the raw backend DTO.
  let loaded = $state<ProjectFormDTO | null>(null);
  const dirty = $derived.by(() => (f && loaded ? !deepEqual($state.snapshot(f), $state.snapshot(loaded)) : false) || memberChanged.length > 0 || pendingMembers.length > 0);

  // Everything on this tab is DERIVED from the folder: one InspectPath pass
  // yields the GitHub remote, the branch worktrees fork from, the branch list
  // and a suggested label/id, so adding a project is "pick the repo, press
  // Save". It only ever FILLS: a detected value never overwrites what the user
  // typed, and a checkout with no GitHub remote leaves Repo empty — the safe,
  // fail-closed value that disables PR checks rather than pointing them at the
  // wrong repository. repoAuto/branchAuto drive the hints and gate the fill.
  let inspectedFor = $state("");
  let pathInfo = $state<PathInfoDTO | null>(null);
  let repoAuto = $state(false);
  let branchAuto = $state(false);
  let picking = $state(false);

  // Label vs ID. The label is free text; the id is a path segment and the prefix
  // of every session/tmux name, so it is slugged as it is typed and changing it
  // on an existing project is a RENAME the daemon has to perform.
  //
  // origName is the id the form opened on — what a rename renames FROM, and what
  // SaveProject must find on disk. idAuto keeps the id tracking the label until
  // the human types an id of their own, after which it is never rewritten.
  let origName = $state("");
  let idAuto = $state(false);
  // An existing ID may predate the current slug rules. Saving a routing or
  // settings change must never turn that into an implicit project rename.
  const saveName = $derived(!f ? "" : !f.isNew && f.name === origName ? origName : slug(f.name));
  // Match intakeWork on the daemon. A missing, paused or excluded manager holds
  // dispatch, so never replace an existing route with ordinary pickup on load.
  const routes = $derived(work.readError ? [] : work.data.managers.filter(m => !m.paused && managerAllows(m, { name: origName })));
  const route = $derived(routes.find(m => m.id === f?.workManager));
  const managerName = $derived(work.data.managers.find(m => m.id === f?.workManager)?.name || f?.workManager);

  // The checkout's branches, offered as suggestions on Default branch. A
  // custom option keeps the input free text, so a path that is not a checkout — or a
  // branch that does not exist yet — is never a dead end.
  let branches = $state<string[]>([]);

  /**
   * Read the checkout behind `path`. `fill` is what separates the two callers:
   * a folder the user just PICKED (or left the field on) fills the derived
   * values, while the pass on open only learns what the path is — filling an
   * untouched form's fields behind the user's back would both surprise them and
   * mark the form dirty. `snap` additionally adopts the repository ROOT, so
   * picking a subdirectory still configures the repo.
   */
  async function inspect(path: string, { fill = false, snap = false } = {}) {
    const p = path.trim();
    if (!p) return;
    if (!fill && p === inspectedFor) return;
    inspectedFor = p;
    let info: PathInfoDTO;
    try {
      info = await ConfigService.InspectPath(p);
    } catch {
      return; // best-effort: an unreadable path just leaves the fields alone
    }
    // Re-check on return: the user may have changed the path while this was in
    // flight, and answering about the old checkout would fill in the wrong facts.
    if (!f || f.path.trim() !== p) return;
    pathInfo = info;
    branches = info.branches ?? [];
    if (!fill) return;
    if (snap && info.path) {
      f.path = info.path;
      inspectedFor = info.path;
    }
    if (info.repo && !f.repo.trim()) {
      f.repo = info.repo;
      repoAuto = true;
    }
    if (info.defaultBranch && (branchAuto || !f.defaultBranch.trim())) f.defaultBranch = info.defaultBranch;
    // Identity is suggested for a NEW project only: filling an existing
    // project's empty label would write a label key nobody asked for.
    if (!f.isNew) return;
    if (!f.label.trim() && info.suggestedLabel) f.label = info.suggestedLabel;
    if (idAuto) f.name = slug(f.label);
  }

  /** The native directory chooser. An empty return is a cancel, not an error. */
  async function pickFolder() {
    if (!f || picking) return;
    picking = true;
    try {
      const chosen = await pickHostPath(f.path.trim());
      if (chosen && f) {
        f.path = chosen;
        await inspect(chosen, { fill: true, snap: true });
      }
    } catch (e) {
      store.setFlash(String(e), "bad");
    } finally {
      picking = false;
    }
  }

  // Linear metadata drives the cascading pickers. When it can't load (no key,
  // API error) the ID fields fall back to raw UUID entry so the form still
  // works — options=null means "render a text input".
  let teams = $state<LinearTeam[]>([]);
  let teamsErr = $state("");
  let meta = $state<LinearTeamMeta | null>(null);
  let metaLoading = $state(false);
  let metaErr = $state("");


  const title = $derived(
    f
      ? f.isNew
        ? "Add project"
        : `${role === "stack" ? "Stack" : "Project"}: ${displayName(f)}`
      : nav.overlayProject === ""
        ? "Add project"
        : `Project: ${nav.overlayProject}`,
  );
  // Why Save is off, said next to it instead of failing after the click.
  // Saving needs a folder (config refuses a project without a path; a stack has
  // none) and a usable ID, not merely non-empty text: an all-non-ASCII label
  // slugs to "" and there is no id to write.
  const validation = $derived.by(() => {
    if (!f) return;
    if (role !== "stack" && !f.path.trim()) return { tab: "repo", text: "Choose the project folder to save." };
    if (!saveName) return { tab: "repo", text: "Give the project a label or an ID to save." };
    if (invalidCap) {
      return { tab: "execution", text: "Set the concurrency cap to a whole number of at least 1 to save." };
    }
  });
  const saveBlock = $derived(validation?.text);
  const canSave = $derived(!!f && !saving && !scanningMembers && !addingMembers && !saveBlock);
  const renaming = $derived(!!f && !f.isNew && saveName !== origName);



  /** Fill in every bit so a DTO from an older backend can't leave one undefined. */
  function inheritsOf(src: Partial<InheritsDTO> | undefined): InheritsDTO {
    const out = {} as InheritsDTO;
    for (const k of INHERIT_KEYS) out[k] = !!src?.[k];
    return out;
  }

  function inherited(k: InheritKey): boolean {
    return !!f?.inherits[k];
  }
  /** Any edit of an inherited field promotes it to a project-level override. */
  // Drafts are presentation state, never persisted. Comparing with defaults
  // must not erase commands or environment variables the user just entered.
  const overrideDrafts = new Map<InheritKey, string | string[] | boolean | null>();
  function promote(k: InheritKey, restoreDraft = false) {
    if (!f || !f.inherits[k]) return;
    if (restoreDraft && overrideDrafts.has(k)) {
      const draft = overrideDrafts.get(k)!;
      Object.assign(f, { [k]: Array.isArray(draft) ? [...draft] : draft });
    }
    f.inherits[k] = false;
  }
  /**
   * Hand the key back to [defaults] AND refill the control from them, so the
   * displayed value is the one that will actually apply.
   */
  function revert(k: InheritKey) {
    if (!f) return;
    if (k !== "prioritySort" && !f.inherits[k]) {
      const value = f[k];
      overrideDrafts.set(k, Array.isArray(value) ? [...value] : value);
    }
    f.inherits[k] = true;
    const d = defaults;
    if (!d) return; // settings unreadable — keep the resolved value visible
    switch (k) {
      case "symlinks":
        f.symlinks = [...(d.symlinks ?? [])];
        break;
      case "postCreate":
        f.postCreate = [...(d.postCreate ?? [])];
        break;
      case "env":
        f.env = [...(d.env ?? [])];
        break;
      case "matchLabels":
        f.matchLabels = [...(d.matchLabels ?? [])];
        break;
      case "matchMode":
        f.matchMode = d.matchMode;
        break;
      case "onSentSetLabel":
        f.onSentSetLabel = d.onSentSetLabel;
        break;
      case "blockedLabelId":
        f.blockedLabelId = d.blockedLabelId;
        break;
      case "dedupMode":
        f.dedupMode = d.dedupMode;
        break;
      case "requirePlan":
        f.requirePlan = !!d.requirePlan;
        break;
      case "autoPRComments":
        f.autoPRComments = d.autoPRComments;
        break;
      case "prioritySort":
        break; // not surfaced by this form; the bit is passed through on save
    }
  }
  function toggleInherit(k: InheritKey) {
    if (inherited(k)) promote(k, true);
    else revert(k);
  }
  function inheritedStyle(k: InheritKey | null): string {
    return k && inherited(k) ? "border-dashed" : "";
  }

  let metaRequest = 0;
  let teamsLoading = $state(false);
  async function loadTeams() {
    if (teamsLoading) return;
    teamsLoading = true;
    teamsErr = "";
    try {
      teams = (await LinearService.Teams()) ?? [];
    } catch (e) {
      teamsErr = String(e);
    } finally {
      teamsLoading = false;
    }
  }

  async function loadMeta(teamId: string) {
    const request = ++metaRequest;
    meta = null;
    metaErr = "";
    metaLoading = !!teamId;
    if (!teamId) return;
    try {
      const result = await LinearService.TeamMeta(teamId, false);
      if (request === metaRequest && metaTeam === teamId) meta = result;
    } catch (e) {
      if (request === metaRequest && metaTeam === teamId) metaErr = String(e);
    } finally {
      if (request === metaRequest) metaLoading = false;
    }
  }

  // The image an empty sandbox_image falls back to ([sandbox].image, else
  // Lola's sandbox image), shown as the field's placeholder.
  let sandboxDefaultImage = $state("");

  onMount(async () => {
    try {
      const initialGroup = nav.newProjectGroup;
      const d = await ConfigService.GetProject(nav.overlayProject);
      // label is normalized like inherits: a DTO from an older backend must not
      // leave it undefined and make every .trim() on it throw.
      f = {
        ...d,
        initialGroup: d.isNew ? initialGroup : undefined,
        label: d.label ?? "",
        workManager: d.workManager ?? "",
        workAutoLabel: d.workAutoLabel ?? "",
        portRange: d.portRange ?? "",
        execution: d.execution ? { ...d.execution } : null,
        inherits: inheritsOf(d.inherits),
        kind: d.kind ?? "",
        stack: d.stack ?? "",
        labels: [...(d.labels ?? [])],
      };
      // The baseline the dirty check compares against — the normalized DTO, not
      // the raw one, and before any user edit.
      loaded = $state.snapshot(f) as ProjectFormDTO;
      origName = d.name;
      customCap = d.concurrencyCap > 0;
      // Only a NEW project derives its id from the label. An existing id is
      // load-bearing and must not drift when someone edits the label.
      idAuto = d.isNew;
      // The seeded "main" is a placeholder, not a choice — the checkout's own
      // default branch replaces it. An existing project's branch is a decision.
      branchAuto = d.isNew;
      if (d.isNew && d.kind !== "stack") {
        // Adding a project STARTS at the folder: nothing else on this tab can be
        // derived without it. Cancelling the chooser leaves an empty form, so
        // nothing is forced.
        void pickFolder();
      } else if (d.path.trim()) {
        // Learn what the path is (branch list, checkout status) without filling
        // anything: an untouched form must not come up dirty.
        void inspect(d.path);
      }
    } catch (e) {
      loadErr = String(e);
      store.setFlash(String(e), "bad");
      return;
    }
    try {
      defaults = { ...(await ConfigService.GetSettings()) };
    } catch {
      // Non-fatal: reverting a key still works, it just keeps the shown value.
    }
    try {
      sandboxDefaultImage = await ConfigService.SandboxImageDefault();
    } catch {
      // Only a placeholder: the generic one stays.
    }
    if (f.stack) {
      try {
        stackForm = await ConfigService.GetProject(f.stack);
      } catch {
        // A stack that cannot be read leaves the picker on its text fallback.
      }
    } else if (!f.linearDisabled) {
      void loadTeams();
    }
    if (!f.linearDisabled && metaTeam) void loadMeta(metaTeam);
  });

  function openStack() {
    const stack = f?.stack;
    if (stack) leaveProject(() => nav.openOverlay("project", stack));
  }

  function openRules(manager:string, _project?:string, rule?:string) {
    const project = origName;
    if (project) leaveProject(() => rule ? work.openRules(manager,project,rule) : work.openRules(manager,project));
  }

  /**
   * Team-scoped UUIDs from the old team match nothing, so switching teams
   * clears every dependent ID — the same thing the TUI's applyPick does. The
   * three inheritable label keys are only cleared when this project overrides
   * them; an inherited value belongs to [defaults], not here.
   */
  function onTeam(v: string) {
    if (!f || v === f.teamId) return;
    f.teamId = v;
    f.workAutoLabel = "";
    if (!v) f.enabled = false;
    // Team-specific drafts cannot be restored into another team's picker.
    for (const key of ["matchLabels", "onSentSetLabel", "blockedLabelId"] as const) overrideDrafts.delete(key);
    f.projectId = "";
    f.cycleId = "";
    f.stateIds = [];
    f.assigneeUserId = "";
    f.onSpawnStateId = "";
    f.onPrStateId = "";
    f.onMergedStateId = "";
    if (!f.inherits.matchLabels) f.matchLabels = [];
    if (!f.inherits.onSentSetLabel) f.onSentSetLabel = "";
    if (!f.inherits.blockedLabelId) f.blockedLabelId = "";
    void loadMeta(v);
  }

  /**
   * Ask the daemon to change the project's id, migrating the runtime state keyed
   * by it (worktree dir, seen file, tmux/session names). Returns true when the
   * save may proceed.
   *
   * A refusal aborts the whole save: the fields below are about to be written
   * against the NEW id, and writing them against the old one instead would be a
   * silently half-applied edit.
   */
  async function renameFirst(to: string): Promise<boolean> {
    try {
      await DaemonService.RenameProject(origName, to);
      renameListedProject(origName, to);
      origName = to;
      return true;
    } catch (e) {
      // The daemon names the live sessions in its message; surface it verbatim
      // so the human knows what to finish rather than just that it failed.
      saveErr = String(e);
      store.setFlash(String(e), "bad");
      saving = false;
      return false;
    }
  }

  let portReviewProject = $state("");

  async function reviewPorts() {
    if (!f || !canSave) return;
    if (dirty || f.isNew) await save(true);
    else portReviewProject = origName;
  }

  async function save(reviewAfter = false) {
    if (!f || !canSave) return;
    saving = true;
    saveErr = "";
    const id = saveName;
    if (!f.isNew && id !== origName && !(await renameFirst(id))) return;
    const label = f.label.trim();
    const dto: ProjectFormDTO = {
      ...f,
      name: id,
      // A label identical to the id carries nothing; Go drops it too, but doing
      // it here keeps the flash message and the saved file in agreement.
      label: label === id ? "" : label,
      path: f.path.trim(),
      repo: f.repo.trim(),
      defaultBranch: f.defaultBranch.trim(),
      branchPrefix: f.branchPrefix.trim(),
      workAutoLabel: (f.workAutoLabel ?? "").trim(),
      symlinks: cleanLines(f.symlinks),
      postCreate: cleanLines(f.postCreate),
      devCommands: cleanLines(f.devCommands),
      portRange: (f.portRange ?? "").trim(),
      portsPerSession: f.portRange?.trim() ? Math.max(0, Math.trunc(Number(f.portsPerSession) || 0)) : 0,
      preRemove: cleanLines(f.preRemove),
      env: cleanLines(f.env),
      labels: cleanLines(f.labels),
      stateIds: cleanLines(f.stateIds),
      matchLabels: cleanLines(f.matchLabels),
      concurrencyCap: Number(f.concurrencyCap) || 0,
      inherits: { ...f.inherits },
    };
    try {
      await ConfigService.SaveProject(dto);
      if (role === "stack" && pendingMembers.length) {
        try {
          await ConfigService.AddStackMembersFromFolder(id, pendingMembers);
          memberCandidates = [];
        } catch (e) {
          throw new Error(`Stack settings were saved, but repositories were not added: ${String(e)}`);
        }
      }
      if (role === "stack" && memberChanged.length) {
        // A second write: name it, so a failure here does not read as if the
        // stack's own settings were lost too (they are saved; Save retries both).
        try {
          await ConfigService.SetStackMemberLabels(id, Object.fromEntries(memberChanged.map((n) => [n, cleanLines(memberLabels[n])])));
        } catch (e) {
          throw new Error(`Stack settings were saved, but member labels were not: ${String(e)}`);
        }
      }
      store.setFlash(
        f.isNew ? `added ${displayName(dto)}` : `saved ${displayName(dto)}`,
        "good",
      );
      if (reviewAfter) portReviewProject = id;
      else nav.closeOverlay();
    } catch (e) {
      const failure = settingsSaveError(e);
      saveErr = [failure.summary, failure.description, failure.details].filter(Boolean).join('\n\n');
      store.setFlash(failure.summary, "bad");
      saving = false;
    }
  }

  /**
   * The single close path for the ✕, the backdrop, Escape and the cancel button
   * (see overlayClose): a stray one of those after editing several tabs would
   * drop every edit, so a dirty form routes the close through the confirm dialog
   * instead of closing outright. Save and remove close directly and never reach
   * here, so neither trips the prompt.
   */
  function leaveProject(afterClose?: () => void) {
    if (addingMembers || saving) return;
    const go = () => {
      nav.closeOverlay();
      // Replacing an overlay needs a fresh mount after this one closes.
      if (afterClose) void tick().then(afterClose);
    };
    if (!dirty) return go();
    confirm.ask({
      title: "Discard changes?",
      subject: f ? displayName(f) : "this project",
      body: "",
      confirmLabel: "Discard",
      onConfirm: go,
    });
  }

  function requestClose() {
    leaveProject();
  }

  // Escape closes from App.svelte's global handler; register so it asks this
  // form (running the dirty guard) rather than closing the overlay blindly.
  onMount(() => overlayClose.register(requestClose));
  onDestroy(() => overlayClose.unregister(requestClose));

  async function remove() {
    if (!f) return;
    try {
      // Remove targets the id on disk (origName), not whatever the id field
      // currently holds — a half-typed rename must not delete the wrong project.
      await ConfigService.RemoveProject(origName);
      removeListedProjects([origName]);
      store.setFlash(`removed ${displayName(f)}`, "warn");
      nav.closeOverlay();
    } catch (e) {
      store.setFlash(String(e), "bad");
      confirmRemove = false;
    }
  }

  const formId = $props.id();
  // Both menus use the same leased port names.
  const lease = $derived({ range: f?.portRange ?? "", perSession: f?.portsPerSession ?? 0 });
  const commandVars = $derived(commandVariables(lease, f?.env));
  const envValueVars = $derived(envValueVariables(lease));
  const rowCls = "project-field grid min-w-0 grid-cols-[170px_minmax(0,1fr)] items-baseline gap-3";
  const rowTopCls = "project-field grid min-w-0 grid-cols-[170px_minmax(0,1fr)] items-start gap-3";
  const labelCls = "flex items-center gap-1.5 text-ink";
  const inputCls =
    "w-full rounded border border-edge bg-canvas px-2 py-1.5 text-ink outline-none focus:border-accent placeholder:text-placeholder";
  const hintCls = "mt-1 block text-sm text-faint";
</script>

{#snippet section(title: string, children: Snippet, icon?: IconName)}
  <section aria-label={title} class="project-group grid min-w-0 grid-cols-1 gap-4">
    <h4 class="flex items-center gap-2 text-lg text-ink">
      {#if icon}<Icon name={icon} class="text-accent-ink" />{/if}{title}
    </h4>
    {@render children()}
  </section>
{/snippet}

{#snippet sectionLink(id: string, label: string)}
  <Button variant="accent" class="gap-1! px-1.5!" onclick={() => followLink(id)}>
    {label}<Icon name="arrow-right" size={14} />
  </Button>
{/snippet}

<!--
  Keep help with the caption and inheritance below it. State and action
  have distinct labels, so reading a badge never implies a reset.
-->
{#snippet cap(caption: string, k: InheritKey | null = null, hint = "", controlId: string | null = null)}
  <span class="project-caption flex min-w-0 flex-col items-start gap-1.5">
    <span class={labelCls}>
      {#if controlId}<label for={controlId}>{caption}</label>{:else}<span>{caption}</span>{/if}
      {#if hint}<HelpText label={caption} detail={hint} />{/if}
    </span>
    <!-- The config.toml key, secondary to the plain caption. -->
    {#if FIELD_KEYS[caption]}<code class="font-mono text-sm text-faint" data-field-key>{FIELD_KEYS[caption]}</code>{/if}
    {#if k}
      {@const on = inherited(k)}
      <span class="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-sm">
        <span class="rounded border border-edge px-1 py-px text-faint">{on ? "Default" : "Project override"}</span>
        <Button size="xs" aria-label={`${on ? "Customize" : "Use default for"} ${caption}`}
          onclick={() => toggleInherit(k)}>{on ? "Customize" : "Use default"}</Button>
      </span>
    {/if}
  </span>
{/snippet}

{#snippet textRow(
  caption: string,
  value: string,
  onChange: (v: string) => void,
  placeholder = "",
  k: InheritKey | null = null,
  readonly = false,
  hint = "",
  onBlur: (() => void) | null = null,
)}
  {@const fieldId = `${formId}-${caption.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`}
  <div class={rowCls}>
    {@render cap(caption, k, hint, fieldId)}
    <span>
      <input
        id={fieldId}
        spellcheck="false"
        class="{inputCls} {caption === 'Label' ? '' : 'font-mono'} {inheritedStyle(k)} {readonly ? 'cursor-not-allowed text-faint' : ''}"
        aria-label={caption}
        {placeholder}
        {readonly}
        {value}
        oninput={(e) => {
          if (k) promote(k);
          onChange(e.currentTarget.value);
        }}
        onblur={() => onBlur?.()}
      />
    </span>
  </div>
{/snippet}

{#snippet areaRow(
  caption: string,
  value: string[] | null,
  onChange: (v: string[]) => void,
  placeholder = "",
  hint = "",
  k: InheritKey | null = null,
  vars: VariableGroup[] | null = null,
)}
  {@const fieldId = `${formId}-${caption.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`}
  <div class={rowTopCls}>
    {@render cap(caption, k, hint, fieldId)}
    <span class="relative">
      {#if vars}
        <!-- Overlaid top right; the textarea keeps that corner clear (pr-9). -->
        <VariableMenu label={caption} groups={vars} class="absolute top-1 right-1 z-10"
          onpick={(token) => {
            const el = document.getElementById(fieldId) as HTMLTextAreaElement | null;
            if (!el) return;
            const next = insertVariable(el, token, el.dataset.caret === "1");
            el.dataset.caret = "1";
            if (k) promote(k);
            onChange(splitLines(next));
            el.focus();
          }} />
      {/if}
      <textarea
        id={fieldId}
        class="{inputCls} block resize-y font-mono {inheritedStyle(k)} {vars ? 'pr-9!' : ''}"
        onfocus={(e) => { e.currentTarget.dataset.caret = "1"; }}
        aria-label={caption}
        aria-describedby={ENTRY_FORMAT[caption] ? `${fieldId}-format` : undefined}
        rows="3"
        spellcheck="false"
        {placeholder}
        value={linesToText(value)}
        oninput={(e) => {
          if (k) promote(k);
          onChange(splitLines(e.currentTarget.value));
        }}
      ></textarea>
      {#if ENTRY_FORMAT[caption]}<span id={`${fieldId}-format`} class={hintCls}>{ENTRY_FORMAT[caption]}</span>{/if}
    </span>
  </div>
{/snippet}

<!-- A single-select row. `options` null → raw UUID entry (the fallback). -->
{#snippet idRow(
  caption: string,
  current: string,
  options: LinearOption[] | null,
  onChange: (v: string) => void,
  anyLabel = "",
  k: InheritKey | null = null,
)}
  <div class={rowCls}>
    {@render cap(caption, k)}
    {#if options}
      {@const ids = k === "onSentSetLabel" || k === "blockedLabelId" ? labelIdsFor([current], options, true) : [current]}
      {@const picked = ids.length === 1 ? ids[0] : current}
      <Select
        class={inheritedStyle(k)}
        aria-label={caption}
        value={picked}
        onchange={(e) => {
          if (k) promote(k);
          onChange(e.currentTarget.value);
        }}
      >
        {#if anyLabel}<option value="">{anyLabel}</option>{/if}
        {#if picked && !options.some((o) => o.id === picked)}<option value={picked}>{picked} (current value)</option>{/if}
        {#each options as o (o.id)}<option value={o.id}>{o.label}</option>{/each}
      </Select>
    {:else}
      <input
        class="{inputCls} font-mono {inheritedStyle(k)}"
        aria-label={caption}
        value={current}
        placeholder="UUID"
        oninput={(e) => {
          if (k) promote(k);
          onChange(e.currentTarget.value);
        }}
      />
    {/if}
  </div>
{/snippet}

<!-- A multi-select. `options` null → a newline-per-UUID textarea (fallback). -->
{#snippet multiRow(
  caption: string,
  selected: string[] | null,
  options: LinearOption[] | null,
  onChange: (v: string[]) => void,
  k: InheritKey | null = null,
)}
  {#if options}
    <div class={rowTopCls}>
      {@render cap(caption, k)}
      <CheckboxOptions label={caption} {options} selected={k === "matchLabels" ? labelIdsFor(selected, options, true) : selected} onChange={(value) => {
        if (k) promote(k);
        onChange(value);
      }} />
    </div>
  {:else}
    {@render areaRow(caption, selected, onChange, "One ID per line", "", k)}
  {/if}
{/snippet}

<!-- A boolean [defaults]-inheritable key: ticking it while inherited promotes
     it to a project override, exactly like typing into an inherited text row. -->
{#snippet inheritBoolRow(caption: string, k: InheritKey, checked: boolean, onToggle: () => void, hint = "", help = "")}
  <div class={rowCls}>
    {@render cap(caption, k, help)}
    <label class="flex items-center gap-2 text-ink {inherited(k) ? 'opacity-70' : ''}">
      <Checkbox {checked} onchange={() => { promote(k); onToggle(); }} aria-label={caption} />
      {#if hint}<span>{hint}</span>{/if}
    </label>
  </div>
{/snippet}

{#snippet boolRow(caption: string, checked: boolean, onToggle: () => void, hint = "")}
  <label class="flex cursor-pointer items-start gap-2 text-ink">
    <span class="mt-0.5"><Checkbox {checked} onchange={onToggle} aria-label={caption} /></span>
    <span>{caption}{#if hint}<span class="block text-sm text-faint">{hint}</span>{/if}</span>
  </label>
{/snippet}

<!-- A member's pointer to where its Linear side lives. -->
{#snippet stackNote()}
  <div class="grid min-w-0 justify-items-start gap-2">
    <h3 class="text-lg text-ink">{stackForm ? displayName(stackForm) : f?.stack}</h3>
    <p class="text-sm text-faint">The Linear filter, agent, branch prefix and updates come from the stack. Leaving restores this project’s settings.</p>
    <Button size="sm" variant="secondary" onclick={openStack}>Open stack settings</Button>
  </div>
{/snippet}

{#snippet portOffer()}
  <div class="grid justify-items-start gap-2 border-t border-edge pt-4">
    <div>
      <h3 class="font-semibold text-ink">Parallel dev servers</h3>
      <p class="mt-1 text-sm text-faint">Review AI suggestions for dev commands, variables and repository files.</p>
    </div>
    <Button variant="secondary" disabled={!canSave} onclick={reviewPorts}>
      <Icon name="sparkles" size={14} />{dirty || f?.isNew ? "Save & review ports" : "Review port setup"}
    </Button>
  </div>
{/snippet}

{#if portReviewProject && f}
  <PortSetupReview project={portReviewProject} label={displayName(f)} path={f.path.trim()} range={f.portRange ?? ""} onClose={() => nav.closeOverlay()} />
{:else}
<Modal {title} onClose={requestClose} width="1080px" height="min(84vh, 780px)" bodyClass="grid grid-rows-[minmax(0,1fr)] overflow-hidden">
  {#if loadErr}
    <div role="alert" class="mx-5 overflow-auto text-sm break-words text-bad">{loadErr}</div>
  {:else if !f}
    <div class="px-3 py-8 text-center text-sm text-faint">Loading project…</div>
  {:else}
    {@const d = f}
    <!-- Team drives every dependent picker. -->
    {#snippet teamRow(caption: string)}
      <div class={rowCls}>
        <span class={labelCls}>{caption}</span>
        {#if teams.length > 0}
          <Select aria-label={caption} value={d.teamId} onchange={(e) => onTeam(e.currentTarget.value)}>
            <option value="">Choose a team</option>
            {#each teams as t (t.id)}<option value={t.id}>{t.key} · {t.name}</option>{/each}
          </Select>
        {:else}
          <!-- onchange, not oninput: switching teams clears the dependent IDs,
               which must not happen on every keystroke of a pasted UUID. -->
          <input
            class="{inputCls} font-mono"
            aria-label={caption}
            value={d.teamId}
            placeholder="Team UUID"
            onchange={(e) => onTeam(e.currentTarget.value)}
          />
        {/if}
      </div>
    {/snippet}
    <!-- A team with neither a state nor a label filter matches EVERY issue in
         it, which is almost never what someone setting up pickup meant. Said
         wherever those filters are chosen; it never blocks the save. -->
    {#snippet unfilteredWarning()}
      {#if d.teamId && d.enabled && cleanLines(d.stateIds).length === 0 && cleanLines(d.matchLabels).length === 0}
        <p class="rounded border border-warn/40 bg-warn/10 px-3 py-2 text-sm text-warn" data-unfiltered>
          Without a state or label filter, Lola picks up every issue in this team.
        </p>
      {/if}
    {/snippet}
    <SettingsNav tabs={TABS} ariaLabel="Project settings" active={shownTab} onSelect={(id) => (tab = id)}>

    <!-- Keep navigation in view and start each newly selected tab at the top. -->
    {#key shownTab}
    <div use:scrollfade role="region" aria-label="Project settings content" class="project-pane min-h-0 min-w-0 overflow-y-auto overscroll-contain px-5 pt-1 pb-6">
    <div class="mb-4 flex min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1">
      <h3 bind:this={heading} tabindex="-1" class="text-[18px] leading-6 font-semibold text-ink">
        {TABS.find(t => t.id === shownTab)?.label}
      </h3>
      {#if shownTab === "repo" && !d.isNew}
        {@render sectionLink("work", role === "project" ? "Manager rules" : "Managers")}
      {:else if shownTab === "work" && role !== "member"}
        {@render sectionLink("execution", "Session limits")}
      {:else if shownTab === "filter" && role === "project" && !d.isNew}
        {@render sectionLink("work", "Manager routing")}
      {:else if shownTab === "writeback"}
        {@render sectionLink("filter", "Issue filters")}
      {/if}
    </div>
    {#if shownTab === "repo"}
      {#snippet repository()}
        {#if role !== "stack"}
        <!-- The folder is the FIRST decision and everything below is derived
             from it, so the chooser sits on the row rather than in a menu. The
             field stays typable: a path you already know is never a dead end. -->
        <div class={rowCls}>
          {@render cap("Path", null)}
          <span>
            <span class="flex items-center gap-2">
              <input
                {@attach (el) => { if (untrack(() => d.isNew && !d.path)) el.focus(); }}
                class="{inputCls} min-w-0 flex-1 font-mono"
                aria-label="Path"
                placeholder="/Users/you/code/my-project"
                value={d.path}
                oninput={(e) => { d.path = e.currentTarget.value; }}
                onblur={() => void inspect(d.path, { fill: true })}
              />
              <Button size="sm" variant="secondary" class="h-auto! self-stretch" onclick={pickFolder} loading={picking} aria-label="Browse for project folder">
                <Icon name="folder" size={14} />Browse…
              </Button>
            </span>
            <span class={hintCls}>
              {#if pathInfo && pathInfo.path === d.path.trim() && !pathInfo.isRepo}
                <span class="text-warn">Not a git checkout. Choose a repository for new worktrees.</span>
              {:else if pathInfo?.isRepo}
                Git checkout found.
              {:else}
                Choose a local Git checkout.
              {/if}
            </span>
          </span>
        </div>
        {/if}
        {@render textRow(
          "Label",
          d.label,
          (v) => {
            d.label = v;
            // While the id still tracks the label, every keystroke re-derives it,
            // so one typed name yields a valid identity for free.
            if (idAuto) d.name = slug(v);
          },
          "Storefront",
          null,
          false,
          "The name shown in the app. Rename it any time.",
        )}
        {#if role !== "stack"}
        {@render textRow(
          "Repo",
          d.repo,
          (v) => { d.repo = v; repoAuto = false; },
          "owner/name",
          null,
          false,
          repoAuto
            ? "Detected from the checkout. Check it if this is a fork."
            : "Used for pull requests and CI. Empty turns both off.",
        )}
        <!-- Branch options come from the checkout; custom values are preserved. -->
        <div class={rowCls}>
          {@render cap("Default branch", null, "New worktrees start from this branch.")}
          <span>
            <PresetInput label="Default branch" value={d.defaultBranch}
              options={branches.map((value) => ({ value, label: value }))}
              onChange={(v) => { d.defaultBranch = v; branchAuto = false; }}
              onFocus={() => void inspect(d.path)} placeholder="main" />
          </span>
        </div>
        {/if}
        {#if role === "stack"}
          <p class="text-sm text-faint">Each session works across the member repositories in one folder.</p>
          <!-- A stack session is ONE branch name across every member's
               worktree, so the prefix is the stack's. -->
          <div class={rowCls}>
            <span class={labelCls}>Branch prefix</span>
            <PresetInput label="Branch prefix" value={d.branchPrefix} options={BRANCH_PREFIXES}
              onChange={(v) => { d.branchPrefix = v; }} placeholder="lola/" />
          </div>
        {/if}
      {/snippet}
      <EditorLayout sideLabel={role === "member" ? "Stack and team" : "Agent and team"}>
        {@render section(role === "stack" ? "Stack" : "Repository", repository)}
        <details class="project-identity">
          <summary class="flex min-w-0 cursor-pointer items-center gap-1.5 text-sm text-ink-2">
            <Chevron class="disclosure-chevron" />{role === "stack" ? "Stack" : "Project"} ID
            <code class="min-w-0 truncate text-faint">{d.name}</code>
          </summary>
          <div class="mt-3">
            {@render textRow(
              "ID",
              d.name,
              (v) => {
                // slugTyping, not slug: trimming mid-typing would eat the hyphen the
                // moment it is typed, making "nori-app" impossible to enter.
                d.name = slugTyping(v);
                idAuto = false;
              },
              "storefront",
              null,
              false,
              renaming
                ? `Renames ${origName} to ${saveName}. Needs no live sessions.`
                : "Used in paths and tmux names. Changing it renames the project.",
            )}
          </div>
        </details>
        {#if d.isNew && role !== "member" && !d.linearDisabled}
          <!-- The short path for a new project: folder, then team, then the
               states to pick up, all on this first tab. Issue pickup has every
               other filter. -->
          {#snippet newPickup()}
            {@render teamRow("Linear team")}
            {#if d.teamId}
              {@render boolRow("Automatic pickup", d.enabled, () => { d.enabled = !d.enabled; }, "Start coding sessions for matching issues")}
              {#if metaLoading}<p class="text-sm text-faint">Loading workflow states…</p>{/if}
              {@render multiRow("Workflow states", d.stateIds, meta?.states ?? null, (v) => { d.stateIds = v; })}
            {/if}
            {@render unfilteredWarning()}
          {/snippet}
          {@render section("Linear pickup", newPickup)}
        {/if}
        {#if role !== "stack"}<CommitInstructions bind:value={d.commitInstructions} inherited={defaults?.commitInstructions ?? ''}/>{/if}
        {#snippet side()}
          {#if role === "member"}
            {@render stackNote()}
          {:else}
            {#snippet agentSettings()}
              <AgentModelFields provider={d.agent} providerLabel="Agent" defaultProvider={defaults?.agent ?? "claude"}
                rowClass={rowCls} labelClass={labelCls} onProviderChange={(value) => { d.agent = value; }} />
              <div class={rowCls}>
                <span class={labelCls}>PR comments</span>
                <Select aria-label="Automatically address PR comments"
                  value={d.inherits.autoPRComments ? "inherit" : d.autoPRComments ? "on" : "off"}
                  onchange={(e) => {
                    const value = e.currentTarget.value;
                    if (value === "inherit") revert("autoPRComments");
                    else { promote("autoPRComments"); d.autoPRComments = value === "on"; }
                  }}>
                  <option value="inherit">Use default ({defaults?.autoPRComments ? "on" : "off"})</option>
                  <option value="on">Fix and resolve</option>
                  <option value="off">Off</option>
                </Select>
              </div>
              <p class="-mt-2 text-sm text-faint">When on, the idle agent pushes fixes and resolves the threads it addressed.</p>
            {/snippet}
            {@render section("Agent settings", agentSettings, "sparkles")}
          {/if}
          <!-- [[project]].hub_chores: the team hub's opt-in. Not inheritable (an
               inherited opt-in would enrol every project by accident), and
               refused by Validate on a stack or without an owner/name repo, so
               the box is disabled with the reason instead of failing the save. -->
          {@const choresBlocked = role === "stack"
            ? "A stack has no repository of its own. Turn it on in the member projects."
            : !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test((d.repo ?? "").trim())
              ? "Set a GitHub repository to enable team chores."
              : ""}
          <div class="grid min-w-0 gap-1.5 border-t border-edge pt-4">
            <label class="flex items-center gap-2 text-ink">
              <Checkbox checked={!!d.hubChores} disabled={!!choresBlocked && !d.hubChores}
                onchange={() => { d.hubChores = !d.hubChores; }} />
              Team chores
            </label>
            {#if choresBlocked}
              <p class="text-sm {d.hubChores ? 'text-warn' : 'text-faint'}">{choresBlocked}{d.hubChores ? " Turn this off to save." : ""}</p>
            {:else}
              <p class="text-sm text-faint">Accept security and dependency tasks from the team hub.</p>
            {/if}
          </div>
          {#if role !== "stack" && d.isNew && pathInfo?.isRepo && pathInfo.path === d.path.trim()}
            {@render portOffer()}
          {/if}
        {/snippet}
      </EditorLayout>
    {:else if shownTab === "execution"}
      {#snippet limits()}
        <div class={rowTopCls}>
          <span class="{labelCls} sm:pt-1.5">Concurrency cap</span>
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <div class="min-w-[140px] flex-1">
                <Select aria-label="Concurrency" value={customCap ? "custom" : "default"}
                  onchange={(e) => {
                    customCap = e.currentTarget.value === "custom";
                    d.concurrencyCap = customCap ? Math.max(1, defaults?.concurrencyCap ?? 1) : 0;
                  }}>
                  <option value="default">Use default{defaults?.concurrencyCap ? ` (${defaults.concurrencyCap})` : ""}</option>
                  <option value="custom">Set project limit</option>
                </Select>
              </div>
              {#if customCap}
                <input type="number" min="1" step="1" class="{inputCls} num w-20!" aria-label="Concurrency cap"
                  aria-invalid={invalidCap} aria-describedby={`${formId}-cap-help`} bind:value={d.concurrencyCap} />
              {/if}
            </div>
            {#if invalidCap}
              <span id={`${formId}-cap-help`} role="alert" class="mt-1 block text-sm text-warn">Enter a whole number of at least 1.</span>
            {:else}
              <span id={`${formId}-cap-help`} class={hintCls}>
                {role === "stack" ? "Maximum automatic sessions in this stack." : "Shared by Work and Linear sessions in this project."}
              </span>
            {/if}
          </div>
        </div>
      {/snippet}
      {#if d.execution}
        {@const execution = d.execution}
        {#snippet isolation()}
          <div class={rowCls}>
            {@render cap("Run agents in", null)}
            <Select aria-label="Run agents in" value={execution.sandbox === "docker" ? "docker" : "none"}
              onchange={(event) => { execution.sandbox = event.currentTarget.value; }}>
              <option value="none">Host workspace</option>
              <option value="docker">Docker workspace</option>
            </Select>
          </div>
          <p class="text-sm text-faint">Changes apply to new sessions.</p>
          {#if execution.sandbox === "docker" || execution.image}
            {@render textRow("Container image", execution.image, (value) => { execution.image = value; }, sandboxDefaultImage || "Lola’s sandbox image")}
            <p class="text-sm text-faint">Leave blank to use Lola’s image. <HelpText label="container image" detail="Lola’s image carries Claude Code, Codex, OpenCode, git, gh and Node, plus the toolchains below. A custom image replaces the toolchains and must include the agent and git. Clear this override when switching to Host workspace." /></p>
          {/if}
          {#if execution.sandbox === "docker" && !execution.image.trim()}
            <SandboxToolchains path={d.path} toolchains={execution.toolchains ?? []} packages={execution.packages ?? []}
              onChange={(t, p) => { execution.toolchains = t; execution.packages = p; }} />
          {/if}
          {#if execution.sandbox === "docker"}
            <SandboxLoginPrompt />
          {/if}
        {/snippet}
        {#snippet goals()}
          <label class="flex items-center gap-2 text-ink">
            <Checkbox checked={execution.goalMode}
              disabled={!execution.goalMode && (execution.sandbox !== "docker" || !!d.teamId !== !!d.projectId)}
              onchange={(event) => { execution.goalMode = event.currentTarget.checked; }} />
            Make autonomous goals available
          </label>
          <p class="text-sm text-faint">Each goal still needs a reviewed plan, limits and permission to run. A person merges the draft pull request.</p>
          {#if execution.sandbox !== "docker"}
            <p class="text-sm text-warn">Choose Docker workspace{execution.goalMode ? " or turn off goals before saving" : " to enable goals"}.</p>
          {/if}
          {#if !d.teamId && !d.projectId}
            <p class="text-sm text-faint">Goals are tracked locally in Lola.</p>
          {:else if !d.teamId || !d.projectId}
            <p class="text-sm text-faint">Choose both a team and project, or clear both for local tracking.</p>
            <Button size="sm" onclick={() => followLink("filter")}>Choose Linear project</Button>
          {/if}
        {/snippet}
        <EditorLayout sideLabel="Autonomous goals">
          {@render section("Session limits", limits)}
          {@render section("Workspace isolation", isolation)}
          {#snippet side()}
            {@render section("Autonomous goals", goals, "list-checks")}
          {/snippet}
        </EditorLayout>
      {:else}
        {@render section("Session limits", limits)}
        <p class="mt-4 text-sm text-faint">Update the daemon to edit workspace isolation and autonomous goals.</p>
      {/if}
    {:else if shownTab === "worktree"}
      {#snippet preparation()}
        {#if role === "project"}
        <div class={rowCls}>
          <span class={labelCls}>Branch prefix</span>
          <PresetInput label="Branch prefix" value={d.branchPrefix} options={BRANCH_PREFIXES}
            onChange={(v) => { d.branchPrefix = v; }} placeholder="lola/" />
        </div>
        {/if}
        {@render areaRow(
          "Symlinks",
          d.symlinks,
          (v) => { d.symlinks = v; },
          ".env\nnode_modules",
          "One path per line, linked into each worktree.",
          "symlinks",
        )}
        {@render areaRow("Env", d.env, (v) => { d.env = v; }, "KEY=value\nAPI_URL=http://localhost", "One KEY=value per line.", "env", envValueVars)}
      {/snippet}
      {#snippet hooks()}
        {@render areaRow(
          "Post-create",
          d.postCreate,
          (v) => { d.postCreate = v; },
          "npm install\nmake build",
          "One command per line. Runs after the worktree is created.",
          "postCreate",
          commandVars,
        )}
        {@render areaRow(
          "Pre-remove",
          d.preRemove,
          (v) => { d.preRemove = v; },
          'dropdb --if-exists "$LOLA_DB_NAME"',
          "Runs before Lola removes a clean worktree. Commands have a time limit and failures appear in the log.",
          null,
          commandVars,
        )}
      {/snippet}
      {#snippet testing()}
        {@render areaRow(
          "Dev commands",
          d.devCommands,
          (v) => { d.devCommands = v; },
          "composer dev\nnpm run dev",
          d.portRange
            ? "One long-running command per line, each in its own terminal tab. Every session can run them at once, on its own $LOLA_PORT."
            : "One long-running command per line, each in its own terminal tab. Only the active session of the project runs them.",
          null,
          commandVars,
        )}
        {@render boolRow(
          "Automatic ports",
          d.portRange.trim().toLowerCase() === "auto",
          () => { d.portRange = d.portRange.trim().toLowerCase() === "auto" ? "" : "auto"; },
          "Pick free ports for each session",
        )}
        {#if d.portRange.trim().toLowerCase() !== "auto"}
        {@render textRow(
          "Port range",
          d.portRange,
          (v) => { d.portRange = v; },
          "4100-4999",
          null,
          false,
          "Each session gets its own ports as LOLA_PORT and LOLA_PORT_1..N, so dev commands can run in several sessions at once. Empty allows one active session.",
        )}
        {/if}
        {#if d.portRange}
          <div class={rowCls}>
            <span class={labelCls}>Ports per session</span>
            <span>
              <input type="number" min="1" max="20" step="1" class="{inputCls} num" aria-label="Ports per session"
                placeholder="1" value={d.portsPerSession || ""}
                oninput={(e) => { d.portsPerSession = Number(e.currentTarget.value) || 0; }} />
              <span class={hintCls}>LOLA_PORT_1…N · Defaults to 1</span>
            </span>
          </div>
        {/if}
      {/snippet}
      <EditorLayout sideLabel="Local testing">
        {@render section("Branch and environment", preparation)}
        {@render section("Setup and cleanup", hooks)}
        {#snippet side()}
          {@render section("Local testing", testing, "square-terminal")}
          {#if d.path.trim()}{@render portOffer()}{/if}
        {/snippet}
      </EditorLayout>
    {:else if shownTab === "members"}
      <EditorLayout sideLabel="Add repositories" balanced>
        <h3 class="text-lg text-ink">Current members</h3>
        {#if stackMembersList.length === 0}
          <p class="rounded border border-dashed border-edge px-3 py-4 text-center text-sm text-faint">No members yet.</p>
        {:else}
          <ul class="divide-y divide-edge rounded border border-edge" aria-label="Members">
            {#each stackMembersList as m (m.name)}
              {@const opts = meta?.labels ?? []}
              {@const sel = memberLabels[m.name] ?? m.labels ?? []}
              <li class="px-3 py-2">
                <div class="flex items-center gap-3">
                  <span class="min-w-0 truncate text-ink">{displayName(m)}</span>
                  <span class="ml-auto min-w-0 truncate text-sm text-faint">
                    {#if sel.length}
                      {labelIdsFor(sel, opts).map((lid) => opts.find((o) => o.id === lid)?.label ?? lid).join(", ")}
                    {:else}
                      every issue
                    {/if}
                  </span>
                  <Button size="xs" selected={memberOpen === m.name} aria-expanded={memberOpen === m.name}
                    aria-label="Labels for {displayName(m)}"
                    onclick={() => (memberOpen = memberOpen === m.name ? "" : m.name)}>Labels</Button>
                </div>
                {#if memberOpen === m.name}
                  <div class="mt-2">
                    {#if meta?.labels}
                      <CheckboxOptions label="Labels for {displayName(m)}" options={opts}
                        selected={labelIdsFor(sel, opts)} onChange={(v) => { memberLabels[m.name] = v; }} />
                    {:else}
                      <textarea class="{inputCls} block resize-y font-mono" rows="2" spellcheck="false"
                        aria-label="Labels for {displayName(m)}" placeholder={"apps/website\nOne label name or UUID per line"}
                        value={linesToText(sel)} oninput={(e) => { memberLabels[m.name] = splitLines(e.currentTarget.value); }}></textarea>
                    {/if}
                    <span class={hintCls}>Checked out only for issues carrying one of these labels. None means every issue.</span>
                  </div>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
        {#snippet side()}
          <h3 class="flex items-center gap-2 text-lg text-ink"><Icon name="folder" class="text-accent-ink" />Add repositories</h3>
          <div class="flex flex-wrap items-center gap-2">
            <Button variant="secondary" size="sm" disabled={scanningMembers || addingMembers || saving || stackMembersList.length === 0}
              onclick={() => void scanMembers(false)}>Rescan folders</Button>
            <Button variant="secondary" size="sm" disabled={scanningMembers || addingMembers || saving}
              onclick={() => void scanMembers(true)}><Icon name="folder" size={14} />Add parent folder…</Button>
            {#if scanningMembers}<span role="status" class="text-sm text-faint">Scanning repositories…</span>{/if}
          </div>
          {#if memberScanErr}<p role="alert" class="text-sm text-bad">{memberScanErr}</p>{/if}
          {#if memberCandidates.length}
            <section aria-label="Repositories to add" class="space-y-2">
              <div class="flex flex-wrap items-center justify-between gap-3">
                <h4 class="text-sm font-medium text-ink">Repositories to add</h4>
                <div role="group" aria-label="Repository selection" class="flex items-center gap-1">
                  <Button size="xs" aria-label="Select all repositories"
                    disabled={saving || scanningMembers || addingMembers || !memberCandidates.some((c) => !c.app.blocked && !c.include)}
                    onclick={() => { for (const c of memberCandidates) c.include = !c.app.blocked; }}>All</Button>
                  <span aria-hidden="true" class="h-3 w-px bg-edge"></span>
                  <Button size="xs" aria-label="Deselect all repositories"
                    disabled={saving || scanningMembers || addingMembers || pendingMembers.length === 0}
                    onclick={() => { for (const c of memberCandidates) c.include = false; }}>None</Button>
                </div>
              </div>
              <ul class="max-h-56 divide-y divide-edge overflow-auto rounded border border-edge" aria-label="Discovered repositories">
                {#each memberCandidates as c (c.app.path)}
                  <li>
                    <label class="flex items-start gap-3 px-3 py-2 {c.app.blocked ? '' : 'cursor-pointer'}">
                      <span class="pt-0.5"><Checkbox bind:checked={c.include} disabled={!!c.app.blocked || saving || addingMembers}
                        aria-label="Include {c.app.label}" /></span>
                      <span class="min-w-0 flex-1">
                        <span class="block truncate text-ink">{c.app.label}</span>
                        <span class="block truncate text-sm text-faint" title={c.app.path}>{c.app.path}</span>
                        {#if c.app.blocked}<span class="block text-sm text-warn">{c.app.blocked}</span>
                        {:else if c.app.project}<span class="block text-sm text-faint">Existing project</span>{/if}
                      </span>
                    </label>
                  </li>
                {/each}
              </ul>
              <div class="flex flex-wrap items-center justify-between gap-2">
                <p role="status" class="text-sm text-faint">{pendingMembers.length} {pendingMembers.length === 1 ? "repository" : "repositories"} selected</p>
                <Button variant="secondary" size="sm" loading={addingMembers}
                  disabled={saving || scanningMembers || addingMembers || pendingMembers.length === 0}
                  onclick={() => void addSelectedMembers()}>Add selected</Button>
              </div>
            </section>
          {:else if memberScanDone && !scanningMembers && !memberScanErr}
            <p role="status" class="text-sm text-faint">No new repositories found. Try another parent folder.</p>
          {/if}
          {#if memberAddNote}<p role="status" class="text-sm text-good">{memberAddNote}</p>{/if}
        {/snippet}
      </EditorLayout>
    {:else if shownTab === "stack"}
      {#snippet included()}
        <div class={rowTopCls}>
          {@render cap("Included for", null, "Checked out only for issues carrying one of these labels. Empty means every issue.")}
          {#if meta?.labels}
            {@const opts = meta.labels}
            <span>
              <CheckboxOptions label="Included for" options={opts}
                selected={labelIdsFor(d.labels, opts)} onChange={(v) => { d.labels = v; }} />
              <span class={hintCls}>Checked out only for issues carrying one of these labels. Empty means every issue.</span>
            </span>
          {:else}
            <span>
              <textarea class="{inputCls} block resize-y font-mono" rows="2" spellcheck="false"
                aria-label="Included for" placeholder={"apps/website\nOne label name or UUID per line"}
                value={linesToText(d.labels)} oninput={(e) => { d.labels = splitLines(e.currentTarget.value); }}></textarea>
              <span class={hintCls}>{metaTeam ? (metaLoading ? "Loading Linear labels…" : "Linear labels are unavailable. Type names, group/name or UUIDs.") : "The stack has no team yet. Type label names, group/name or UUIDs."} Empty means every issue.</span>
            </span>
          {/if}
        </div>
      {/snippet}
      <EditorLayout sideLabel="Parent stack">
        {#snippet side()}{@render stackNote()}{/snippet}
        {@render section("Issues", included)}
      </EditorLayout>
    {:else if shownTab === "work"}
      {#snippet managers()}
        <WorkSettings project={origName} onOpen={openRules} />
      {/snippet}
      {#if role === "project" && (!d.linearDisabled || loaded?.workManager)}
        <EditorLayout sideLabel="Linear routing">
          {@render managers()}
          {#snippet side()}
            <div class="flex flex-wrap items-center justify-between gap-1">
              <h4 class="font-semibold text-ink">Linear routing</h4>
              {@render sectionLink("filter", "Issue pickup")}
            </div>
            {#if d.linearDisabled}
              <p class="text-sm text-faint">Connect Linear in Settings to use issue pickup.</p>
            {:else if !d.teamId || !d.enabled}
              <p class="text-sm text-faint">Pickup is off. Enable it in Issue pickup to use this route.</p>
            {/if}
            <div class="grid min-w-0 content-start gap-1.5">
              <label for={`${formId}-route`}>Manager for new Linear matches</label>
              <Select id={`${formId}-route`} value={d.workManager ?? ""} aria-describedby={`${formId}-route-help`}
                onchange={(e) => {
                  d.workManager = e.currentTarget.value;
                  if (!d.workManager) d.workAutoLabel = "";
                }}>
                <option value="">Start sessions directly</option>
                {#if d.workManager && !route}
                  <option value={d.workManager} disabled>{managerName} (current)</option>
                {/if}
                {#each routes as manager (manager.id)}
                  <option value={manager.id}>{manager.name}</option>
                {/each}
              </Select>
              <p id={`${formId}-route-help`} class="text-sm text-ink-2 [overflow-wrap:anywhere]" aria-live="polite">
                {#if d.workManager && work.readError}
                  <span class="text-warn">Can’t verify {managerName}. The saved route stays in place.</span>
                {:else if d.workManager && work.loaded && !route}
                  <span class="text-warn">{managerName} is unavailable. Pickup waits for an active manager with access.</span>
                {:else if d.workManager}
                  Lola creates a To do ticket for each match.{route?.autoPlan ? " The manager can propose subtasks." : ""}
                {:else if loaded?.workManager}
                  <span class="text-warn">All new matches can start coding sessions without a Work ticket or a direct start label.</span>
                {:else}
                  Matching issues can start coding sessions without a Work ticket.
                {/if}
              </p>
            </div>
            {#if d.workManager}
              <div class="grid min-w-0 content-start gap-1.5">
                <label for={`${formId}-direct`}>Direct start label <span class="text-sm text-faint">· Optional</span></label>
                {#if meta?.labels}
                  <Select id={`${formId}-direct`} aria-label="Direct start label" aria-describedby={`${formId}-direct-help`}
                    value={d.workAutoLabel ?? ""} onchange={(e) => { d.workAutoLabel = e.currentTarget.value; }}>
                    <option value="">None</option>
                    {#if d.workAutoLabel && !meta.labels.some(l => l.id === d.workAutoLabel)}
                      <option value={d.workAutoLabel}>{d.workAutoLabel} (current)</option>
                    {/if}
                    {#each meta.labels as label (label.id)}
                      <option value={label.id}>{label.label}</option>
                    {/each}
                  </Select>
                {:else}
                  <input id={`${formId}-direct`} aria-label="Direct start label" aria-describedby={`${formId}-direct-help`}
                    class="{inputCls} font-mono" placeholder="Linear label UUID" spellcheck="false"
                    value={d.workAutoLabel ?? ""} oninput={(e) => { d.workAutoLabel = e.currentTarget.value; }} />
                {/if}
                <p id={`${formId}-direct-help`} class="text-sm {d.workAutoLabel ? 'text-warn' : 'text-ink-2'}">
                  New matches with this label can start coding sessions directly, skipping Work.
                </p>
              </div>
            {/if}
          {/snippet}
        </EditorLayout>
      {:else}
        {@render managers()}
      {/if}
    {:else if shownTab === "filter"}
      {#snippet pickup()}
        {#if d.linearDisabled}
          <p class="text-sm text-faint">Connect Linear in Settings for automatic issue pickup. Local tickets don’t require Linear.</p>
        {:else}
          {@render boolRow("Enabled", d.enabled, () => { d.enabled = !d.enabled; }, "Check Linear for matching issues")}
          <p class="text-sm text-ink-2 [overflow-wrap:anywhere]">
            {#if d.workManager && work.loaded && !work.readError && !route}
              <span class="text-warn">Pickup is waiting for {managerName} to be active and have access.</span>
            {:else if d.workManager}
              New matches go to {managerName} in Work.{d.workAutoLabel ? " A direct start label can bypass Work." : ""}
            {:else}
              New matches can start coding sessions directly.
            {/if}
          </p>
        {/if}
      {/snippet}
      {#snippet planGate()}
        {@render inheritBoolRow(
          "Require plan",
          "requirePlan",
          !!d.requirePlan,
          () => { d.requirePlan = !d.requirePlan; },
          "Ask for approval before editing files",
          "Approve plans in Lola or Linear. Claude Code blocks file-edit tools while connected. Shell commands and other agents rely on instructions.",
        )}
      {/snippet}
      {#snippet filters()}
        {@render teamRow("Team")}
        {#if metaLoading}
          <p role="status" class="text-sm text-faint">Loading team options…</p>
        {:else if metaErr}
          <div role="alert" class="rounded border border-warn/40 bg-warn/10 px-3 py-2 text-sm text-warn">
            <p>Couldn’t load team options. Retry or enter IDs manually below.</p>
            <HelpText label="team options error" detail={metaErr} />
            <Button size="sm" onclick={() => void loadMeta(d.teamId)}>Retry team options</Button>
          </div>
        {/if}
        {@render idRow("Project", d.projectId, meta?.projects ?? null, (v) => { d.projectId = v; }, "Any project")}
        {@render idRow(
          "Cycle mode",
          d.cycleMode,
          [
            { id: "none", label: "All cycles" },
            { id: "active", label: "Active cycle" },
            { id: "pinned", label: "Choose a cycle" },
          ],
          (v) => { d.cycleMode = v; },
        )}
        {#if d.cycleMode === "pinned"}
          {@render idRow("Cycle", d.cycleId, meta?.cycles ?? null, (v) => { d.cycleId = v; }, "Choose a cycle")}
        {/if}
        {@render multiRow("Workflow states", d.stateIds, meta?.states ?? null, (v) => { d.stateIds = v; })}
        {@render unfilteredWarning()}
        {@render idRow(
          "Assignee",
          d.assigneeMode,
          [
            { id: "anyone", label: "Anyone" },
            { id: "me", label: "Me" },
            { id: "user", label: "Choose a person" },
          ],
          (v) => { d.assigneeMode = v; },
        )}
        {#if d.assigneeMode === "user"}
          {@render idRow("Assignee user", d.assigneeUserId, meta?.members ?? null, (v) => { d.assigneeUserId = v; }, "Choose a person")}
        {/if}
      {/snippet}
      {#snippet labels()}
        {@render multiRow("Match labels", d.matchLabels, meta?.labels ?? null, (v) => { d.matchLabels = v; }, "matchLabels")}
        {@render idRow(
          PICKUP_FIELDS.matchMode,
          d.matchMode,
          LABEL_MATCHING,
          (v) => { d.matchMode = v; },
          "",
          "matchMode",
        )}
        {@render idRow(
          PICKUP_FIELDS.dedupMode,
          d.dedupMode,
          REPEAT_PICKUP,
          (v) => { d.dedupMode = v; },
          "",
          "dedupMode",
        )}
        {#if d.dedupMode === "label"}
        {@render idRow(
          PICKUP_FIELDS.onSentSetLabel,
          d.onSentSetLabel,
          meta?.labels ?? null,
          (v) => { d.onSentSetLabel = v; },
          "None",
          "onSentSetLabel",
        )}
        {/if}
        <HelpText label="team labels" summary="Labels follow the team." detail="Changing the team clears this project’s label overrides. Inherited workspace labels stay unchanged." />
      {/snippet}
      <EditorLayout sideLabel={d.linearDisabled ? "Plan approval" : "Automatic pickup"}>
        {#if teamsErr}
          <div role="alert" class="rounded border border-warn/40 bg-warn/10 px-3 py-2 text-sm text-warn">
            <p>Couldn’t load Linear teams. Retry or enter team IDs manually below.</p>
            <HelpText label="team loading error" detail={teamsErr} />
            <Button size="sm" loading={teamsLoading} onclick={loadTeams}>Retry teams</Button>
          </div>
        {/if}

        {#if d.linearDisabled}
          {@render section("Automatic pickup", pickup)}
        {:else}
          {@render section("Issue filters", filters)}
          {@render section("Labels and repeat pickup", labels)}
        {/if}
        {#snippet side()}
          {#if !d.linearDisabled}
            {@render section("Automatic pickup", pickup, "inbox")}
          {/if}
          {@render section("Plan approval", planGate, "shield-check")}
        {/snippet}
      </EditorLayout>
    {:else if shownTab === "writeback" && d.linearDisabled}
      <p class="text-sm text-faint">Linear write-back is off. Connect Linear in Settings to configure issue updates.</p>
    {:else if shownTab === "writeback"}
      <p class="mb-4 text-sm text-faint">Choose “None” to leave the issue state or label unchanged.</p>
      <div class="update-grid grid min-w-0 grid-cols-1 gap-5">
        {#snippet spawned()}
          {@render idRow("On-spawn state", d.onSpawnStateId, meta?.states ?? null, (v) => { d.onSpawnStateId = v; }, "None")}
          {@render boolRow("Comment on spawn", d.commentOnSpawn, () => { d.commentOnSpawn = !d.commentOnSpawn; })}
        {/snippet}
        {@render section("Session starts", spawned, "play")}
        {#snippet pullRequest()}
          {@render idRow("On-PR state", d.onPrStateId, meta?.states ?? null, (v) => { d.onPrStateId = v; }, "None")}
          {@render boolRow("PR requires checks", d.prRequiresChecks, () => { d.prRequiresChecks = !d.prRequiresChecks; }, "Only after CI passes")}
          {@render boolRow("Comment on PR", d.commentOnPr, () => { d.commentOnPr = !d.commentOnPr; })}
        {/snippet}
        {@render section("Pull request opens", pullRequest, "git-pull-request")}
        {#snippet merged()}
          {@render idRow("On-merged state", d.onMergedStateId, meta?.states ?? null, (v) => { d.onMergedStateId = v; }, "None")}
          {@render boolRow("Comment on merged", d.commentOnMerged, () => { d.commentOnMerged = !d.commentOnMerged; })}
        {/snippet}
        {@render section("Pull request merges", merged, "git-merge")}
        {#snippet blocked()}
          {@render idRow("Blocked label", d.blockedLabelId, meta?.labels ?? null, (v) => { d.blockedLabelId = v; }, "None", "blockedLabelId")}
          {@render boolRow("Comment on blocked", d.commentOnBlocked, () => { d.commentOnBlocked = !d.commentOnBlocked; })}
        {/snippet}
        {@render section("Session is blocked", blocked, "circle-alert")}
      </div>
    {/if}
    </div>
    {/key}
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
    <div class="flex items-center gap-2">
      {#if f && !f.isNew}
        {#if confirmRemove}
          <Button variant="danger-solid" size="md" onclick={remove}>{role === "stack" ? "Remove stack" : "Remove project"}</Button>
          <Button size="md" onclick={() => (confirmRemove = false)}>Cancel</Button>
        {:else}
          <Button variant="danger" size="md" class="-ml-3.5" onclick={() => {
            // A stack asks which members to keep, in the shared confirm dialog.
            // The form closes only once the removal is confirmed; Cancel keeps it and its edits.
            if (role === "stack") askRemoveStack(origName, () => nav.closeOverlay());
            else confirmRemove = true;
          }}>{role === "stack" ? "Remove stack…" : "Remove project…"}</Button>
        {/if}
      {/if}
      <span class="ml-auto min-w-0 text-right text-sm {dirty && !saveBlock ? 'text-ink' : 'text-faint'}">
        {#if validation}
          <span id={`${formId}-save-why`}>{validation.text}</span>
          {#if validation.tab !== shownTab}
            {@render sectionLink(validation.tab, validation.tab === "execution" ? "Edit limit" : "Edit project")}
          {/if}
        {:else if f && !f.isNew && !saving && !confirmRemove}<span role="status">{dirty ? "Unsaved changes" : "No unsaved changes"}</span>{/if}
      </span>
      {#if !confirmRemove}<Button size="md" onclick={requestClose}>Cancel</Button>{/if}
      <Button variant="primary" size="md" disabled={!canSave || (!dirty && !f?.isNew)} aria-describedby={saveBlock ? `${formId}-save-why` : undefined} onclick={() => save()}>{f?.isNew ? (saving ? "Adding…" : "Add project") : saving ? "Saving…" : "Save"}</Button>
    </div>
  {/snippet}
</Modal>
{/if}

<style>
  .project-pane { container: project / inline-size; }
  .project-pane :global(aside.editor-fields) { background: color-mix(in srgb, var(--color-canvas) 52%, var(--color-panel)); }
  .project-pane :global(aside.editor-fields h4) { font-size: 13px; font-weight: 600; }
  .project-group, .project-identity { container: fields / inline-size; }
  :global(.project-group) + .project-group { padding-top: 16px; border-top: 1px solid var(--color-edge); }
  @container project (min-width: 680px) {
    .update-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 20px 32px; align-items: start; }
    .update-grid .project-group:nth-child(2) { border-top: 0; padding-top: 0; }
  }
  .project-pane :global(.project-field > *) { min-width: 0; }
  @container fields (min-width: 441px) and (max-width: 580px) {
    .project-pane :global(.project-field) { grid-template-columns: 9rem minmax(0, 1fr); column-gap: 16px; }
  }
  @container fields (max-width: 440px) {
    .project-pane :global(.project-field) { grid-template-columns: minmax(0, 1fr); gap: 6px; }
    .project-caption { flex-direction: row; align-items: center; flex-wrap: wrap; }
  }
</style>
