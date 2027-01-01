<script lang="ts">
  import { pickHostPath } from "$lib/pickHostPath";
  import { openProject as openProjectWorkspace } from "$lib/workspacenav";
  import Icon from "$lib/components/Icon.svelte";
  import type { IconName } from "$lib/icons";
  import { projectTools } from "$lib/projectActions";
  import { projectFavorites } from "$lib/projectlists.svelte";
  import { matchesSearch, searchMatch } from "$lib/search";
  import SearchHighlight from "./SearchHighlight.svelte";
  import { onDestroy, tick } from "svelte";
  import { store, type ProjectInfo } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { waitingByProject } from "$lib/queue";
  import { confirm } from "$lib/confirm.svelte";
  import { displayName } from "$lib/slug";
  import {
    buildRows,
    moveProject,
    moveGroup,
    toLayout,
    dropIndex,
    groupRowZone,
    liftedIndex,
    isStack,
    memberOf,
    stackMembers,
    stackChange,
    leaveStackLayout,
    type Row,
    type ProjectTarget,
    type DropTarget,
  } from "$lib/sidebarlayout";
  import NavRow from "./NavRow.svelte";
  import SidebarGroupRow from "./SidebarGroupRow.svelte";
  import Button from "./Button.svelte";
  import MenuItem from "./MenuItem.svelte";
  import SidebarMenu from "./SidebarMenu.svelte";
  import SidebarStartMenu from "./SidebarStartMenu.svelte";
  import { askRemoveProject, askRemoveStack } from "$lib/removeAsk";
  import { bulkProjectActions } from "$lib/projectbulk";
  import Modal from "./Modal.svelte";
  import Checkbox from "./Checkbox.svelte";
  import SetupChecklist from "./SetupChecklist.svelte";
  import { ConfigService, type StackFolderAppDTO } from "@bindings/desktop";

  // The project switcher, moved out of the old Rail panel onto the shared
  // NavRow. Reads the store directly (leaf component) — see Sidebar.svelte.
  //
  // The panel draws ONE list in which a FOLDER is a row beside the projects, not
  // a section under them: drag a project onto a folder to file it there, drag it
  // out to a gap to un-file it, drag a folder to move it, members and all. Both
  // facts are config.toml — `[[project]].group` plus the `[[project]]` order and
  // each `[[group]]`'s position — and neither has any effect on what the daemon
  // does. The arrangement maths lives in $lib/sidebarlayout.
  //
  // A STACK is a project row with its members nested under it. Membership is
  // NOT arrangement (it decides what the daemon checks out), so dropping a
  // project onto a stack's row — or a member anywhere outside its stack —
  // asks first and then calls SetProjectStack; it never rides the layout.

  // pending holds the arrangement a drop just applied, until the daemon's push
  // catches up. Without it the row snaps back to its old place for the frame
  // between the drop and the reload, which reads as "the drag didn't take".
  let query = $state("");
  let searchInput = $state<HTMLInputElement>();
  // The search field lives behind the header's filter button; a live query keeps it open.
  let filterOpen = $state(false);
  const searching = $derived(filterOpen || query !== "");
  async function toggleFilter() {
    if (searching) { query = ""; filterOpen = false; return; }
    filterOpen = true;
    await tick();
    searchInput?.focus();
  }
  // Escape clears the search first, then puts the field away and returns to its button.
  let headerEl = $state<HTMLDivElement>();
  async function filterKey(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    e.preventDefault();
    e.stopPropagation();
    if (query) { query = ""; return; }
    filterOpen = false;
    await tick();
    headerEl?.querySelector<HTMLButtonElement>("[data-filter-projects]")?.focus();
  }
  const matches = $derived(store.projects.filter(p => matchesSearch(query, displayName(p), p.repo, p.path)));
  let pending = $state<Row<ProjectInfo>[] | null>(null);
  const rows = $derived(pending ?? buildRows(store.projects, store.groups));
  const members = $derived(stackMembers(store.projects));
  const stacks = $derived(store.projects.filter(isStack));
  const favorites = $derived(projectFavorites.names.map(name => store.projectByName(name)).filter(p => p !== undefined));
  const stackDisclosureKey = "lola.sidebar.collapsed-stacks";
  function readCollapsedStacks(): string[] {
    try {
      const saved = JSON.parse(localStorage.getItem(stackDisclosureKey) ?? "[]");
      return Array.isArray(saved) ? saved.filter(name => typeof name === "string") : [];
    } catch { return []; }
  }
  let collapsedStacks = $state(readCollapsedStacks());
  const openGroups = $derived(store.groups.filter(g => !store.groupCollapsed(g.name)));
  const canCollapse = $derived(openGroups.length > 0 || stacks.some(p => !collapsedStacks.includes(p.name)));

  function saveCollapsedStacks(names: string[]) {
    collapsedStacks = names;
    try { localStorage.setItem(stackDisclosureKey, JSON.stringify(names)); } catch { /* Keep the live choice. */ }
  }

  function collapseAll() {
    closeAddMenu(true);
    query = "";
    filterOpen = false;
    saveCollapsedStacks(stacks.map(p => p.name));
    void store.setGroupsCollapsed(openGroups.map(g => g.name), true);
  }

  function toggleStack(name: string) {
    if (suppressClick) return;
    saveCollapsedStacks(collapsedStacks.includes(name)
      ? collapsedStacks.filter(stack => stack !== name)
      : [...collapsedStacks, name]);
  }

  // A circle per project, the layers mark per stack. Its colour is the poll: green on, hollow off,
  // red failing (the hint and an sr-only text say so in words). Folders carry a disclosure chevron
  // and poll nothing.
  function pollMark(p: ProjectInfo, stack: string): { icon: IconName; cls: string; off: boolean; hint: string } {
    // A member's own poll is intentionally off: its stack dispatches work.
    const ps = (store.status?.polls ?? []).find((x) => x.name === (stack || p.name));
    const prefix = stack ? `Part of ${nameOf(stack)} · ` : '';
    const icon = (on: boolean): IconName => isStack(p) ? 'layers' : on ? 'circle-dot' : 'circle';
    const error = ps?.lastError || (stack ? '' : p.lastError);
    if (error) return { icon: icon(true), cls: 'text-bad', off: false, hint: `${prefix}Polling fails: ${error}` };
    if (!ps) return { icon: icon(false), cls: 'text-faint', off: false, hint: `${prefix}Polling status unavailable` };
    if (ps.enabled) return { icon: icon(true), cls: 'text-good', off: false, hint: `${prefix}Polling is on` };
    return { icon: icon(false), cls: 'text-faint', off: true, hint: `${prefix}Polling is paused` };
  }

  // From the same queue as the roster's count and ⌘J, so the numbers add up. ProjectInfo.needsYou
  // is the daemon's wider attention set and would not.
  const waiting = $derived(waitingByProject(store.alive ? store.rosterSessions : []));

  const nameOf = (name: string) => {
    const p = store.projectByName(name);
    return p ? displayName(p) : name;
  };

  // --- add menu ---------------------------------------------------------------
  // Fixed-positioned off the button's own rect rather than absolutely positioned
  // inside the header: the sidebar body scrolls and clips, and a popover that
  // can be cut in half is worse than one that floats.
  let addMenu = $state<{ x: number; y: number } | null>(null);
  // The element that opened the menu, so focus can return to it on Escape. Kept
  // from the event rather than a bind:this — Button is a component, and binding
  // it would hand back the instance, not the node.
  let addTrigger: HTMLElement | null = null;

  function openAddMenu(e: MouseEvent) {
    rowMenu = null;
    addTrigger = e.currentTarget as HTMLElement;
    const r = addTrigger.getBoundingClientRect();
    addMenu = { x: r.left, y: r.bottom + 4 };
  }

  function openBackgroundMenu(e: MouseEvent) {
    // Row menus own their events; text fields keep the native editing menu.
    if (e.defaultPrevented || (e.target as HTMLElement).closest("input, textarea, [contenteditable], button, a")) return;
    e.preventDefault();
    rowMenu = null;
    addTrigger = searchInput ?? (e.currentTarget as HTMLElement);
    addMenu = { x: e.clientX, y: e.clientY };
  }

  function placeProjectMenu(node: HTMLElement, point: { x: number; y: number }) {
    const rect = node.getBoundingClientRect();
    node.style.left = `${Math.max(4, Math.min(point.x, window.innerWidth - rect.width - 4))}px`;
    node.style.top = `${Math.max(4, Math.min(point.y, window.innerHeight - rect.height - 4))}px`;
    node.querySelector("button")?.focus();
  }

  function closeAddMenu(refocus = false) {
    addMenu = null;
    if (refocus) addTrigger?.focus();
  }

  // Escape closes the menu, on the CAPTURE phase and swallowed: App.svelte's
  // global handler is on window too, and without this the key would fall through
  // to a view shortcut with a menu still open on top of it.
  $effect(() => {
    if (!addMenu) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopPropagation();
      closeAddMenu(true);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  });

  // --- group add / rename, stack add ------------------------------------------
  type PickedFolder = { path: string; apps: StackFolderAppDTO[]; include: boolean[] };
  let dialog = $state<{
    mode: "add" | "rename" | "stack" | "projects";
    name: string;
    value: string;
    folder?: PickedFolder;
    picking?: boolean;
    saving?: boolean;
    error?: string;
    /** stack mode: the name the folder suggested, replaced on a re-pick unless edited. */
    suggested?: string;
  } | null>(null);

  function openProjectsFolder(group = "") {
    closeAddMenu();
    dialog = { mode: "projects", name: group, value: "" };
    void pickFolder();
  }

  const selectedApps = $derived(dialog?.folder?.apps.filter((a, i) => dialog?.folder?.include[i] && !a.blocked) ?? []);
  const eligibleCount = $derived(dialog?.folder?.apps.filter(app => !app.blocked).length ?? 0);

  function selectFolderApps(all: boolean) {
    const folder = dialog?.folder;
    if (folder) folder.include = folder.apps.map(app => all && !app.blocked);
  }
  const dialogTitle = $derived.by(() => {
    switch (dialog?.mode) {
      case "add": return "New group";
      case "rename": return "Rename group";
      case "stack": return "New stack";
      case "projects": {
        const group = store.groups.find(g => g.name === dialog?.name);
        return group ? `Add projects to ${group.label || group.name}` : "Add projects from folder";
      }
      default: return "";
    }
  });

  async function submitDialog() {
    const d = dialog;
    if (!d || d.picking || d.saving) return;
    if (d.mode === "projects") {
      if (!selectedApps.length) return;
      d.saving = true;
      d.error = "";
      try {
        const added = await ConfigService.AddProjectsFromFolder(d.name, selectedApps.map(app => app.path));
        store.setFlash(added ? `Added ${added} project${added === 1 ? "" : "s"}` : "Projects already added", "good");
        void store.refresh();
        dialog = null;
      } catch (err) {
        d.error = String(err);
      } finally {
        d.saving = false;
      }
      return;
    }
    const value = d.value.trim();
    if (!value) return;
    const apps = selectedApps;
    dialog = null;
    if (d.mode === "add") await store.addGroup(value);
    else if (d.mode === "rename") await store.renameGroup(d.name, value);
    else {
      // A stack from a parent folder brings its members along; otherwise it is
      // empty. Either way it has no Linear filter yet, so its form is the next
      // thing anyone needs.
      const name = apps.length > 0 ? await store.createStackFromFolder(value, apps) : await store.createStack(value);
      if (name) nav.openOverlay("project", name);
    }
  }

  // --- stack from a parent folder ---------------------------------------------
  // Picking the folder that holds a stack's repositories lists the checkouts
  // nested directly in it (local git only, ConfigService.ScanStackFolder), each
  // with a checkbox. Every app is included by default except one the backend
  // says cannot join (a member of another stack). The name is suggested from
  // the folder only while the human has not typed one.
  async function pickFolder() {
    const d = dialog;
    if (!d || d.picking || d.saving) return;
    d.picking = true;
    d.error = "";
    try {
      const chosen = await pickHostPath(d.folder?.path ?? "");
      if (dialog !== d) return;
      if (!chosen) {
        if (d.mode === "projects" && !d.folder) dialog = null;
        return;
      }
      const scan = d.mode === "projects" ? await ConfigService.ScanProjectFolder(chosen) : await ConfigService.ScanStackFolder(chosen);
      if (dialog !== d) return;
      const apps = scan.apps ?? [];
      d.folder = { path: scan.path, apps, include: apps.map((a) => !a.blocked) };
      if (d.mode === "stack") {
        if (!d.value.trim() || d.value === d.suggested) d.value = scan.suggestedLabel;
        d.suggested = scan.suggestedLabel;
      }
    } catch (err) {
      d.error = String(err);
    } finally {
      d.picking = false;
    }
  }

  // --- stack membership --------------------------------------------------------

  function askJoinStack(project: string, stack: string) {
    const p = nameOf(project);
    const s = nameOf(stack);
    confirm.ask({
      title: "Add to stack?",
      subject: `${p} → ${s}`,
      body: "",
      detail:
        "Its Linear filter, agent and write-back settings are kept but ignored while it is part of the stack; it is checked out for issues the stack picks up that carry its labels.",
      confirmLabel: "Add",
      onConfirm: () => void store.setProjectStack(project, stack),
    });
  }

  /** `to`, when set, is where a dragged member was dropped: it is placed there once freed. */
  function askLeaveStack(project: string, stack: string, to?: ProjectTarget) {
    confirm.ask({
      title: "Remove from stack?",
      subject: `${nameOf(project)} ← ${nameOf(stack)}`,
      body: "",
      detail: "It polls with its own Linear filter, agent and write-back settings again.",
      confirmLabel: "Remove",
      onConfirm: async () => {
        const ok = await store.setProjectStack(project, "");
        if (ok && to) await store.setProjectLayout(leaveStackLayout(store.projects, store.groups, project, to));
      },
    });
  }

  // --- project row context menu --------------------------------------------------
  // The pointer-free path to stack membership: the drag is otherwise the only
  // way in or out, exactly as with folders.
  let rowMenu = $state<{ x: number; y: number; name: string } | null>(null);
  let rowPage = $state<"root" | "more" | "membership" | "selected">("root");
  let rowTrigger: HTMLElement | null = null;
  const menuProject = $derived(rowMenu ? store.projectByName(rowMenu.name) : undefined);
  // Projects a stack's menu can pull in: not a stack, not already in any stack
  // (a member of another stack leaves that one first).
  const joinable = $derived(store.projects.filter((x) => !isStack(x) && !memberOf(store.projects, x.name)));

  function openRowMenu(e: MouseEvent, name: string) {
    const p = store.projectByName(name);
    if (!p) return;
    e.preventDefault();
    closeAddMenu();
    rowTrigger = (e.target as HTMLElement).closest("button") ?? (e.currentTarget as HTMLElement).querySelector("button");
    const rect = rowTrigger?.getBoundingClientRect();
    rowPage = "root";
    rowMenu = { x: e.clientX || rect?.left || 0, y: e.clientY || rect?.bottom || 0, name };
  }

  function closeRowMenu(focus = false) {
    rowMenu = null;
    if (focus) rowTrigger?.focus();
  }

  // Capture the target before closing clears the reactive menu project.
  function chooseRowAction<T extends unknown[]>(run: (...args: T) => void, ...args: T) {
    closeRowMenu();
    run(...args);
  }

  function previousPage() {
    rowPage = rowPage === "membership" ? "more" : "root";
  }

  function askRemoveGroup(name: string, label: string) {
    confirm.ask({
      title: "Remove group?",
      subject: label,
      body: "",
      // Said plainly because the opposite is the reasonable fear: this is the
      // one "remove" in the sidebar that costs nothing but the folder.
      detail: "Its projects move back to the top level — nothing is deleted.",
      confirmLabel: "Remove",
      onConfirm: () => void store.removeGroup(name),
    });
  }

  // --- drag to arrange ---------------------------------------------------------
  // Pointer events rather than HTML5 drag-and-drop: this ships inside a
  // WKWebView, where dragover/dragimage behaviour differs from the Chrome the
  // dev server runs, and the decisions worth getting right (which gap, which
  // folder) live in $lib/sidebarlayout so they can be tested without a DOM.
  const DRAG_THRESHOLD = 4;

  type DragKind = "project" | "group";
  let listEl = $state<HTMLDivElement | null>(null);
  let press: { kind: DragKind; name: string; x: number; y: number } | null = null;
  let drag = $state<{ kind: DragKind; name: string } | null>(null);
  /** Where the dragged PROJECT would land (or which stack it would join). */
  let target = $state<DropTarget | null>(null);
  /** Which top-level gap the dragged FOLDER would land in. */
  let groupTarget = $state<number | null>(null);
  // A completed drag ends in a pointerup that the browser may follow with a
  // click on the row's primary button. Without this, every reorder would also
  // toggle the project's scope (or collapse the folder it landed in).
  let suppressClick = false;

  function startPress(e: PointerEvent, kind: DragKind, name: string) {
    if (query.trim()) return;
    if (e.button !== 0) return;
    // The trailing controls (settings, hub, rename, remove) are not drag
    // handles; a press on one of them stays a plain click.
    if ((e.target as HTMLElement).closest("[data-drag-ignore]")) return;
    press = { kind, name, x: e.clientX, y: e.clientY };
    window.addEventListener("pointermove", onPointerMove);
    window.addEventListener("pointerup", onPointerUp);
    // pointercancel, not just pointerup: the OS takes the pointer away on a
    // gesture, a system dialog or a lost capture, and no pointerup follows.
    // Without it the move listener and the half-drag state would both survive,
    // leaving the next unrelated mouse move dragging a row.
    window.addEventListener("pointercancel", cancelDrag);
  }

  function stopTracking() {
    window.removeEventListener("pointermove", onPointerMove);
    window.removeEventListener("pointerup", onPointerUp);
    window.removeEventListener("pointercancel", cancelDrag);
  }

  /** Abandon a drag WITHOUT writing anything — the arrangement is unchanged. */
  function cancelDrag() {
    stopTracking();
    press = null;
    drag = null;
    target = null;
    groupTarget = null;
  }

  function onPointerMove(e: PointerEvent) {
    if (!press) return;
    if (!drag) {
      // A threshold, so a slightly shaky click is still a click.
      if (Math.hypot(e.clientX - press.x, e.clientY - press.y) < DRAG_THRESHOLD) return;
      drag = { kind: press.kind, name: press.name };
    }
    if (drag.kind === "project") target = resolveProjectDrop(e.clientY);
    else groupTarget = resolveGroupDrop(e.clientY);
  }

  async function onPointerUp() {
    stopTracking();
    const d = drag;
    const toProject = target;
    const toGroup = groupTarget;
    press = null;
    drag = null;
    target = null;
    groupTarget = null;
    if (!d) return;
    suppressClick = true;
    setTimeout(() => (suppressClick = false), 0);

    if (d.kind === "project" && toProject) {
      const change = stackChange(store.projects, d.name, toProject);
      if (change?.kind === "join") askJoinStack(d.name, change.stack);
      else if (change?.kind === "leave") askLeaveStack(d.name, change.stack, toProject as ProjectTarget);
      else if (toProject.kind !== "stack" && toProject.kind !== "stay")
        void tryArrangement(moveProject(rows, d.name, dropped(toProject, d.name)));
    } else if (d.kind === "group" && toGroup !== null) {
      const src = rows.findIndex((r) => r.kind === "group" && r.group.name === d.name);
      void tryArrangement(moveGroup(rows, d.name, liftedIndex(toGroup, src < 0 ? null : src)));
    }
  }

  /**
   * Re-base a drop target from the LIVE list the indicator was drawn against to
   * the post-lift list moveProject works in. Only a drag that ends BELOW its own
   * starting row in the SAME list needs it — see liftedIndex.
   */
  function dropped(to: ProjectTarget, name: string): ProjectTarget {
    if (to.kind === "into") return to;
    if (to.kind === "top") {
      const src = rows.findIndex((r) => r.kind === "project" && r.project.name === name);
      return { kind: "top", index: liftedIndex(to.index, src < 0 ? null : src) };
    }
    const row = rows.find((r) => r.kind === "group" && r.group.name === to.group);
    const src = row?.kind === "group" ? row.projects.findIndex((p) => p.name === name) : -1;
    return { kind: "group", group: to.group, index: liftedIndex(to.index, src < 0 ? null : src) };
  }

  /**
   * Persist a new arrangement, holding it on screen meanwhile. Shared by the
   * drop handler and the keyboard moves so the two cannot drift.
   */
  async function applyArrangement(next: Row<ProjectInfo>[]) {
    pending = next;
    await store.setProjectLayout(toLayout(next, members));
    pending = null;
  }

  /**
   * Apply only a REAL change. A drop back where it started, or a nudge at the
   * end of a list, must not write: the layout is the whole arrangement, so it
   * would touch config.toml (and reload the daemon) for nothing.
   */
  function tryArrangement(next: Row<ProjectInfo>[]) {
    if (JSON.stringify(toLayout(rows, members)) === JSON.stringify(toLayout(next, members))) return;
    return applyArrangement(next);
  }

  /** Which gap — or which folder, or which stack — the pointer is over. */
  function resolveProjectDrop(y: number): DropTarget {
    const tops = Array.from(listEl?.querySelectorAll<HTMLElement>("[data-toprow]") ?? []);
    if (tops.length === 0) return { kind: "top", index: 0 };

    // Stacks first: one may sit inside a folder, whose member band below would
    // otherwise claim the pointer. Over a stack's members, or the middle of its
    // row, a project JOINS it (when it can) and a member of it stays put.
    const name = drag?.name ?? "";
    const own = memberOf(store.projects, name);
    const onStack = (stack: string): DropTarget | null => {
      if (own === stack) return { kind: "stay" };
      return stackChange(store.projects, name, { kind: "stack", stack }) ? { kind: "stack", stack } : null;
    };
    for (const el of Array.from(listEl?.querySelectorAll<HTMLElement>("[data-stack-members]") ?? [])) {
      const r = el.getBoundingClientRect();
      if (r.height > 0 && y >= r.top && y <= r.bottom) {
        const hit = onStack(el.dataset.stackMembers!);
        if (hit) return hit;
      }
    }
    for (const el of Array.from(listEl?.querySelectorAll<HTMLElement>("[data-stack-head]") ?? [])) {
      const r = el.getBoundingClientRect();
      if (y >= r.top && y <= r.bottom && groupRowZone({ top: r.top, height: r.height }, y) === "into") {
        const hit = onStack(el.dataset.stackHead!);
        if (hit) return hit;
      }
    }

    // Inside an open folder's member list: this is a placement among ITS rows.
    for (const el of tops) {
      const g = el.dataset.group;
      const members = g ? el.querySelector<HTMLElement>("[data-members]") : null;
      if (!members) continue;
      const r = members.getBoundingClientRect();
      if (r.height > 0 && y >= r.top && y <= r.bottom) {
        // `:scope >` so a stack's nested members do not count as folder rows.
        return { kind: "group", group: g!, index: dropIndex(rects(members.querySelectorAll(":scope > [data-row]")), y) };
      }
    }
    // On a folder's own row: its middle band files the project INTO it, its
    // edges are the gaps either side (which the top-level pass below resolves).
    for (const el of tops) {
      const g = el.dataset.group;
      const head = g ? el.querySelector<HTMLElement>("[data-head]") : null;
      if (!head) continue;
      const r = head.getBoundingClientRect();
      if (y >= r.top && y <= r.bottom && groupRowZone({ top: r.top, height: r.height }, y) === "into") {
        return { kind: "into", group: g! };
      }
    }
    return { kind: "top", index: dropIndex(rects(tops), y) };
  }

  /** Which top-level gap a dragged folder is over. */
  function resolveGroupDrop(y: number): number {
    return dropIndex(rects(listEl?.querySelectorAll("[data-toprow]") ?? []), y);
  }

  function rects(els: ArrayLike<Element>): { top: number; height: number }[] {
    return Array.from(els).map((el) => {
      const r = el.getBoundingClientRect();
      return { top: r.top, height: r.height };
    });
  }

  function openProject(name: string, event?: MouseEvent) {
    if (suppressClick) return;
    // Git mode: a project is a workspace to open. Code mode: it filters the sessions beside it,
    // with filters cleared through the chips in the sessions panel.
    if (nav.gitMode) openProjectWorkspace(name);
    else if (event && (event.metaKey || event.ctrlKey || event.shiftKey)) nav.toggleScope(name);
    else { nav.scopeTo(name); nav.sidebarTab = "sessions"; }
  }

  function toggleGroup(name: string, collapsed: boolean) {
    if (suppressClick) return;
    void store.setGroupsCollapsed([name], !collapsed);
  }

  // --- keyboard arranging -------------------------------------------------------
  // The pointer drag is otherwise the ONLY way to arrange the panel — the project
  // form deliberately has no group field — so the same moves are bound on the
  // focused row: ⌥↑/⌥↓ to move it, ⌥→ to file it into the nearest folder, ⌥← to
  // take it back out.

  function nudgeProject(e: KeyboardEvent, name: string, group: string, index: number) {
    if (!e.altKey) return;
    const inGroup = group !== "";
    let next: Row<ProjectInfo>[] | null = null;
    switch (e.key) {
      case "ArrowUp":
      case "ArrowDown": {
        const to = index + (e.key === "ArrowUp" ? -1 : 1);
        next = moveProject(rows, name, inGroup ? { kind: "group", group, index: to } : { kind: "top", index: to });
        break;
      }
      case "ArrowRight": {
        if (inGroup) return; // already filed; ⌥→ has nothing further to do
        const g = nearestGroup(index);
        if (!g) return;
        next = moveProject(rows, name, { kind: "into", group: g });
        break;
      }
      case "ArrowLeft": {
        if (!inGroup) return;
        // Out of the folder and immediately after it, so the row stays where the
        // eye last saw it.
        const at = rows.findIndex((r) => r.kind === "group" && r.group.name === group);
        next = moveProject(rows, name, { kind: "top", index: at + 1 });
        break;
      }
      default:
        return;
    }
    e.preventDefault();
    if (next) void tryArrangement(next);
  }

  /** The folder nearest a top-level row: the closest one above, else below. */
  function nearestGroup(index: number): string | null {
    for (let i = index - 1; i >= 0; i--) {
      const r = rows[i];
      if (r.kind === "group") return r.group.name;
    }
    for (let i = index + 1; i < rows.length; i++) {
      const r = rows[i];
      if (r.kind === "group") return r.group.name;
    }
    return null;
  }

  function nudgeGroup(e: KeyboardEvent, name: string, index: number) {
    if (!e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
    e.preventDefault();
    void tryArrangement(moveGroup(rows, name, index + (e.key === "ArrowUp" ? -1 : 1)));
  }

  onDestroy(stopTracking);
</script>

<!-- A project's whole entry: its row, and for a STACK its members nested under
     it (indented, config order) — whatever folder each member names, since a
     member's group is ignored while it is one. The stack's row is wrapped so the
     resolver can find its "into" band. -->
{#snippet projectEntry(p: ProjectInfo, group: string, index: number)}
  {#if isStack(p)}
    {@const ms = members.get(p.name) ?? []}
    <div
      class="rounded-md"
      data-stack-head={p.name}
      class:bg-accent-fill={target?.kind === "stack" && target.stack === p.name}
    >
      {@render projectRow(p, group, index, !collapsedStacks.includes(p.name))}
    </div>
    {#if !collapsedStacks.includes(p.name) && (ms.length > 0 || drag?.kind === "project")}
      <ul class="pl-3" data-stack-members={p.name}>
        {#each ms as m (m.name)}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <li
            data-stack-member
            class:opacity-40={drag?.kind === "project" && drag.name === m.name}
            onpointerdown={(e) => {
              // Stopped: the stack's own row (an ancestor) would otherwise
              // take the press over and drag the whole stack instead.
              e.stopPropagation();
              startPress(e, "project", m.name);
            }}
            oncontextmenu={(e) => {
              e.stopPropagation();
              openRowMenu(e, m.name);
            }}
          >
            {@render projectRow(m, "", -1)}
          </li>
        {/each}
        <!-- Like an empty open folder: a stack without members has no member
             band to drop on, so one exists mid-drag. -->
        {#if ms.length === 0}
          <li class="mx-2 h-6 rounded-md border border-dashed border-edge" aria-hidden="true"></li>
        {/if}
      </ul>
    {/if}
  {:else}
    {@render projectRow(p, group, index)}
  {/if}
{/snippet}

{#snippet projectRow(p: ProjectInfo, group: string, index: number, expanded?: boolean)}
  {@const stack = memberOf(store.projects, p.name)}
  {@const d = pollMark(p, stack)}
  {@const needs = waiting.get(p.name) ?? 0}
  {@const match = searchMatch(query, displayName(p), p.repo, p.path)}
  {@const active = (nav.view === "cockpit" ? nav.scopeNames.includes(p.name) : ["detail", "prpicker", "ticketpicker"].includes(nav.view) && nav.project === p.name)}
  <NavRow
    label={displayName(p)}
    glyphCls={d.cls}
    dim={d.off}
    {active}
    {expanded}
    ontoggle={expanded !== undefined ? () => toggleStack(p.name) : undefined}
    title={stack || d.cls === "text-bad" ? d.hint : `${d.hint}\n${nav.gitMode ? "Open in Git" : "Show its sessions (⌘-click to add more)"}`}
    onclick={(e) => openProject(p.name, e)}
    onkeydown={(e) => {
      // A member is placed by its stack, not by the arrangement keys.
      if (!query.trim() && index >= 0) nudgeProject(e, p.name, group, index);
    }}
  >
    {#snippet labelContent()}<SearchHighlight text={displayName(p)} indices={match?.[0]} />{/snippet}
    {#snippet icon()}
      <Icon name={d.icon} size={14} />
    {/snippet}
    {#snippet badges()}
      <!-- A filled count is always "waiting on you"; a plain one is a size. `title` is mouse-only,
           so the meaning is also in the sr-only text. -->
      {#if d.cls === "text-bad"}<span class="sr-only">Polling fails</span>{/if}
      {#if needs > 0}<span class="num min-w-[18px] rounded-full border border-orange/40 px-1 text-center text-sm leading-4 font-medium text-orange" title="{needs} waiting on you"
          ><span aria-hidden="true">{needs}</span><span class="sr-only">{needs} waiting on you</span></span
        >{/if}
    {/snippet}
    {#snippet actions()}
      <!-- data-drag-ignore: these are controls, not drag handles. -->
      <span class="flex items-center" data-drag-ignore>
        <Button size="xs" icon aria-label="{displayName(p)} actions" onclick={(e) => openRowMenu(e, p.name)}><Icon name="ellipsis" size={14} /></Button>
        <Button
          size="xs"
          icon
          title="Project settings"
          aria-label="{displayName(p)} settings"
          onclick={() => nav.openOverlay("project", p.name)}
        >
          <Icon name="settings" class="h-3.5 w-3.5" />
        </Button>
      </span>
    {/snippet}
  </NavRow>
{/snippet}

<!-- A 2px accent rule in the gap the drop would land in. It replaces no row and
     takes no height of its own (-my-px), so the list does not shuffle under the
     pointer while the indicator moves. -->
{#snippet dropLine()}
  <li class="-my-px h-0.5 rounded-full bg-accent" aria-hidden="true"></li>
{/snippet}

<nav class="min-h-full min-w-0 px-2 pt-2 pb-6" aria-label="Projects" oncontextmenu={openBackgroundMenu}>
  {#if !nav.gitMode}
    <div class="mb-4">
      <NavRow label="Recents" active={nav.view === "cockpit" && nav.recents} onclick={() => nav.showRecents()}>
        {#snippet icon()}<Icon name="history" size={14} />{/snippet}
      </NavRow>
    </div>
  {/if}
  {#if favorites.length && !query.trim()}
    <section class="mb-3" aria-label="Favorites">
      <h2 class="label flex h-6 items-center px-2 text-faint">Favorites</h2>
      <ul>
        {#each favorites as p (p.name)}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <li oncontextmenu={(e) => openRowMenu(e, p.name)}>
            {@render projectRow(p, "", -1)}
          </li>
        {/each}
      </ul>
    </section>
  {/if}
  <div bind:this={headerEl} class="flex h-6 items-center pl-2">
    <h2 class="label text-faint">Projects</h2>
    <Button
      size="xs"
      icon
      class="ml-auto transition-opacity {searching ? '' : 'opacity-0 group-hover/side:opacity-100 focus-visible:opacity-100'}"
      title="Filter projects"
      aria-label="Filter projects"
      aria-pressed={searching}
      data-filter-projects
      onclick={toggleFilter}><Icon name="list-filter" size={14} /></Button
    >
    <Button
      size="xs"
      icon
      class={store.projects.length ? "" : "opacity-0 transition-opacity group-hover/side:opacity-100 focus-visible:opacity-100"}
      title="Add or arrange projects"
      aria-label="Project options"
      aria-expanded={!!addMenu}
      aria-haspopup="menu"
      onclick={openAddMenu}><Icon name="plus" size={14} /></Button
    >
  </div>

  {#if searching}
  <div class="px-2 py-2">
    <div class="relative">
      <input bind:this={searchInput} class="w-full rounded border border-edge bg-panel py-1.5 pr-8 pl-2 text-sm outline-none focus:border-accent" placeholder="Search projects…" aria-label="Search projects" bind:value={query} onkeydown={filterKey} />
      {#if query}
        <Button icon size="xs" class="absolute top-1/2 right-1 -translate-y-1/2" aria-label="Clear project search" title="Clear search" onclick={() => { query = ""; searchInput?.focus(); }}>
          <Icon name="x" class="size-3" />
        </Button>
      {/if}
    </div>
  </div>
  {/if}
  {#if query.trim()}
    <ul class="grid gap-0.5" aria-label="Matching projects">
      {#each matches as p (p.name)}
        {@const match = searchMatch(query, displayName(p), p.repo, p.path)}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <li oncontextmenu={(e) => openRowMenu(e,p.name)}>
          {@render projectRow(p,"",-1)}
          {#each [p.repo, p.path] as value, i}
            {#if value && match?.[i + 1]?.length}
              <div class="pb-1 pl-8 pr-2 text-sm text-faint break-all" title={value}>
                <span>{i === 0 ? "Repo" : "Path"} · </span><SearchHighlight text={value} indices={match[i + 1]} />
              </div>
            {/if}
          {/each}
        </li>
      {:else}<li class="px-2 py-3 text-sm text-faint">No matching projects</li>{/each}
    </ul>
  {:else if !store.alive && store.projects.length === 0 && store.groups.length === 0}
    <!-- Nobody can say yet whether this workspace is empty, so it does not offer to set one up. -->
    <p class="px-2 py-1 text-sm text-faint">{store.connected ? "Projects show here once the daemon runs." : "Connecting…"}</p>
  {:else if store.projects.length === 0 && store.groups.length === 0}
    <div class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2" aria-label="Get started" role="region">
      <Button variant="secondary" size="sm" block onclick={() => nav.openOverlay("project", "")}>
        <Icon name="plus" size={14} /> Add project
      </Button>
    </div>
  {:else}
    {#if store.connected && store.alive && !store.projects.some((p) => p.pollsEnabled > 0)}
      <!-- Projects exist but none picks up issues: the checklist stays while
           anything else is left to do. Polling alone does not keep it up — a
           Mac that only takes hub chores or manual sessions never polls — and
           the frame is the checklist's own, so nothing is left behind when it
           hides. Mounted only while no project polls, so its checks stop with it. -->
      <SetupChecklist compact dismissKey="sidebar" hideWhenComplete optional={["poll", "linear"]} class="mb-2" />
    {/if}
    {@const gap = drag?.kind === "group" ? groupTarget : target?.kind === "top" ? target.index : null}
    <!-- The sidebar owns scrolling; Activity has its own bounded footer. -->
    <div bind:this={listEl} class="min-w-0" class:select-none={!!drag}>
      <ul>
        {#each rows as row, i (row.kind === "group" ? "g:" + row.group.name : "p:" + row.project.name)}
          {#if gap === i}{@render dropLine()}{/if}
          {#if row.kind === "project"}
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <!-- The pointerdown is a drag ENHANCEMENT on a row whose own control
                 is a real <button> (NavRow's), which keeps the keyboard and AT
                 path intact; the same moves are on ⌥+arrow there. -->
            <li
              data-toprow
              data-row
              class:opacity-40={drag?.kind === "project" && drag.name === row.project.name}
              onpointerdown={(e) => startPress(e, "project", row.project.name)}
              oncontextmenu={(e) => openRowMenu(e, row.project.name)}
            >
              {@render projectEntry(row.project, "", i)}
            </li>
          {:else}
            {@const g = row.group}
            {@const collapsed = store.groupCollapsed(g.name)}
            <li data-toprow data-group={g.name}>
              <SidebarGroupRow
                label={g.label || g.name}
                count={row.projects.length}
                needs={row.projects.reduce((n, p) => n + (waiting.get(p.name) ?? 0), 0)}
                {collapsed}
                dragging={drag?.kind === "group" && drag.name === g.name}
                dropTarget={target?.kind === "into" && target.group === g.name}
                ontoggle={() => toggleGroup(g.name, collapsed)}
                onaddproject={() => nav.newProjectInGroup(g.name)}
                onaddprojects={() => openProjectsFolder(g.name)}
                onkeydown={(e) => nudgeGroup(e, g.name, i)}
                onrename={() => (dialog = { mode: "rename", name: g.name, value: g.label || g.name })}
                onremove={() => askRemoveGroup(g.name, g.label || g.name)}
                onpointerdown={(e) => startPress(e, "group", g.name)}
              />
              {#if !collapsed}
                <ul class="pl-3" data-members={g.name}>
                  {#each row.projects as p, j (p.name)}
                    {#if target?.kind === "group" && target.group === g.name && target.index === j}
                      {@render dropLine()}
                    {/if}
                    <!-- svelte-ignore a11y_no_static_element_interactions -->
                    <li
                      data-row
                      class:opacity-40={drag?.kind === "project" && drag.name === p.name}
                      onpointerdown={(e) => startPress(e, "project", p.name)}
                      oncontextmenu={(e) => openRowMenu(e, p.name)}
                    >
                      {@render projectEntry(p, g.name, j)}
                    </li>
                  {/each}
                  {#if target?.kind === "group" && target.group === g.name && target.index === row.projects.length}
                    {@render dropLine()}
                  {/if}
                  <!-- An open, empty folder has no height of its own and could
                       never be hit; the placeholder exists only mid-drag so it
                       can still receive the row. -->
                  {#if row.projects.length === 0 && drag?.kind === "project"}
                    <li class="mx-2 h-6 rounded-md border border-dashed border-edge" aria-hidden="true"></li>
                  {/if}
                </ul>
              {/if}
            </li>
          {/if}
        {/each}
        {#if gap === rows.length}{@render dropLine()}{/if}
      </ul>
    </div>
  {/if}
</nav>

{#if addMenu}
  <!-- Backdrop: any click outside dismisses without falling through to the
       surface underneath. Same shape as the session context menu. -->
  <div class="fixed inset-0 z-40" role="presentation" onclick={() => closeAddMenu()}></div>
  <div
    class="fixed z-50 max-h-[calc(100vh-8px)] w-56 max-w-[calc(100vw-8px)] overflow-auto rounded-lg border border-edge bg-panel p-1 shadow-xl"
    use:placeProjectMenu={addMenu}
    role="menu"
  >
    <MenuItem
      icon="+"
      onclick={() => {
        closeAddMenu();
        nav.openOverlay("project", "");
      }}>New project</MenuItem
    >
    <MenuItem icon="+" onclick={() => openProjectsFolder()}>Add projects from folder…</MenuItem>
    <MenuItem
      icon="▸"
      onclick={() => {
        closeAddMenu();
        dialog = { mode: "add", name: "", value: "" };
      }}>New group</MenuItem
    >
    <MenuItem
      icon="◆"
      onclick={() => {
        closeAddMenu();
        dialog = { mode: "stack", name: "", value: "" };
      }}>New stack</MenuItem
    >
    <div class="my-1 border-t border-edge"></div>
    <MenuItem disabled={!canCollapse} onclick={collapseAll}>Collapse all</MenuItem>
  </div>
{/if}

{#if rowMenu && menuProject}
  {@const project = menuProject}
  {@const name = project.name}
  {@const stack = memberOf(store.projects, name)}
  {@const tools = projectTools(project)}
  {@const label = displayName(project) + " actions"}
  <div class="fixed inset-0 z-40" role="presentation" onclick={() => closeRowMenu()}></div>
  {#if rowPage === "root"}
    <SidebarStartMenu point={rowMenu} {project} {label} onclose={closeRowMenu}>
      {#if tools.preview.enabled}
        <MenuItem icon={tools.preview.icon} onclick={() => chooseRowAction(tools.preview.run)}>{tools.preview.label}</MenuItem>
      {/if}
      <div class="my-1 border-t border-edge"></div>
      {#each [tools.open, tools.favorite, tools.edit] as action (action.id)}
        <MenuItem icon={action.icon} onclick={() => chooseRowAction(action.run)}>{action.label}</MenuItem>
      {/each}
      <MenuItem icon="…" trailing="›" onclick={() => rowPage = "more"}>More actions</MenuItem>
      {#if nav.scopeNames.length > 1 && nav.scopeNames.includes(name)}
        <div class="my-1 border-t border-edge"></div>
        <MenuItem icon="✓" trailing="›" onclick={() => rowPage = "selected"}>{nav.scopeNames.length} projects selected</MenuItem>
      {/if}
    </SidebarStartMenu>
  {:else}
    {#key rowPage}
      <SidebarMenu point={rowMenu} {label} onclose={() => closeRowMenu(true)} onback={previousPage}>
        <MenuItem icon="‹" onclick={previousPage}>{rowPage === "membership" ? "More actions" : displayName(project)}</MenuItem>
        <div class="my-1 border-t border-edge"></div>
        {#if rowPage === "selected"}
          {#each bulkProjectActions(nav.scopeNames) as action (action.id)}
            <MenuItem variant={action.variant} disabled={!action.enabled} onclick={() => chooseRowAction(action.run)}>{action.label}</MenuItem>
          {/each}
        {:else if rowPage === "membership"}
          {#each isStack(project) ? joinable : stacks as target (target.name)}
            <MenuItem icon="◆" onclick={() => isStack(project) ? chooseRowAction(askJoinStack, target.name, name) : chooseRowAction(askJoinStack, name, target.name)}>{displayName(target)}</MenuItem>
          {/each}
        {:else}
          {#each [tools.goals, tools.knowledge, tools.broadcast] as action (action.id)}
            <MenuItem icon={action.icon} onclick={() => chooseRowAction(action.run)}>{action.label}</MenuItem>
          {/each}
          <div class="my-1 border-t border-edge"></div>
          {#if stack}
            <MenuItem icon="↖" variant="danger" onclick={() => chooseRowAction(askLeaveStack, name, stack)}>Remove from stack</MenuItem>
          {:else if isStack(project)}
            <MenuItem icon="◆" trailing="›" disabled={!joinable.length} title={!joinable.length ? "Every project is already in a stack" : undefined}
              onclick={() => rowPage = "membership"}>Add project…</MenuItem>
          {:else if stacks.length}
            <MenuItem icon="◆" trailing="›" onclick={() => rowPage = "membership"}>Add to stack…</MenuItem>
          {/if}
          <MenuItem variant="danger" icon="−" onclick={() => chooseRowAction(isStack(project) ? askRemoveStack : askRemoveProject, name)}>
            {isStack(project) ? "Remove stack…" : "Remove project…"}
          </MenuItem>
        {/if}
      </SidebarMenu>
    {/key}
  {/if}
{/if}

{#if dialog}
  <Modal
    title={dialogTitle}
    width={dialog.mode === "projects" || dialog.folder ? "800px" : "420px"}
    onClose={() => { if (!dialog?.saving) dialog = null; }}
    onkey={(e) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        if (!dialog?.saving) dialog = null;
      }
    }}
  >
    {#if dialog.mode !== "projects"}
      <label class="block">
        <span class="label mb-1 block text-faint">Name</span>
        <input
          class="w-full rounded border border-edge bg-canvas px-2 py-1.5 text-ink outline-none focus:border-accent placeholder:text-placeholder"
          placeholder={dialog.mode === "stack" ? "Nori" : "Clients"}
          bind:value={dialog.value}
          onkeydown={(e) => { if (e.key === "Enter") void submitDialog(); }}
        />
      </label>
    {/if}
    {#if dialog.mode === "stack" || dialog.mode === "projects"}
      <div class:mt-3={dialog.mode === "stack"}>
        <div class="flex items-center justify-between gap-2">
          <span class="label text-faint">Parent folder</span>
          <Button size="sm" variant="secondary" loading={dialog.picking} disabled={dialog.saving} onclick={() => void pickFolder()}>
            {dialog.folder ? "Change…" : "Choose parent folder…"}
          </Button>
        </div>
        {#if !dialog.folder}
          <p class="mt-1 text-sm text-faint">
            {dialog.mode === "stack" ? "Optional. Pick the folder that holds the stack's repositories to add them as apps automatically." : "Choose the folder that contains your Git repositories."}
          </p>
        {:else}
          <p class="mt-1 truncate font-mono text-sm text-faint" title={dialog.folder.path}>{dialog.folder.path}</p>
          {#if dialog.folder.apps.length === 0}
            <p class="mt-2 text-sm text-warn">No git checkouts directly inside this folder.{dialog.mode === "stack" ? " The stack is created empty." : ""}</p>
          {:else}
            <div class="mt-3 mb-1 flex items-center justify-between gap-3">
              <p class="text-sm text-faint">{selectedApps.length} of {dialog.folder.apps.length} included</p>
              <div role="group" aria-label="Repository selection" class="flex items-center gap-1">
                <Button size="xs" aria-label="Select all repositories" disabled={dialog.picking || dialog.saving || selectedApps.length === eligibleCount} onclick={() => selectFolderApps(true)}>All</Button>
                <span aria-hidden="true" class="h-3 w-px bg-edge"></span>
                <Button size="xs" aria-label="Deselect all repositories" disabled={dialog.picking || dialog.saving || !selectedApps.length} onclick={() => selectFolderApps(false)}>None</Button>
              </div>
            </div>
            <ul class="@container max-h-[min(52dvh,36rem,max(8rem,calc(84dvh-16rem)))] overflow-y-auto overscroll-contain rounded border border-edge" aria-label={dialog.mode === "projects" ? "Projects in folder" : "Apps in folder"}>
              {#each dialog.folder.apps as app, i (app.path)}
                <li class="border-b border-edge last:border-b-0">
                  <label class="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-3 px-3 py-2 @lg:grid-cols-[auto_minmax(0,1fr)_minmax(0,1.1fr)] {app.blocked ? '' : 'cursor-pointer hover:bg-sel/40'}" title={app.path}>
                    <Checkbox
                      bind:checked={dialog.folder.include[i]}
                      disabled={!!app.blocked || dialog.saving || dialog.picking}
                      aria-label="Include {app.label}"
                    />
                    <span class="wrap-anywhere text-ink {app.blocked ? 'opacity-55' : ''}">{app.label}</span>
                    <span class="col-start-2 wrap-anywhere text-sm text-faint @lg:col-start-3">
                      {#if app.blocked}{app.blocked}{:else if app.project}joins existing project{:else}{app.repo || "no GitHub remote"}{/if}
                    </span>
                  </label>
                </li>
              {/each}
            </ul>
          {/if}
        {/if}
      </div>
    {/if}
    {#if dialog.error}<p role="alert" class="mt-2 text-sm text-bad">{dialog.error}</p>{/if}
    {#snippet footer()}
      <div class="flex justify-end gap-2">
        <Button disabled={dialog?.saving} onclick={() => (dialog = null)}>Cancel</Button>
        <Button variant="primary" loading={dialog?.saving} disabled={dialog?.picking || (dialog?.mode === "projects" ? !selectedApps.length : !dialog?.value.trim())} onclick={() => void submitDialog()}>
          {dialog?.mode === "projects" ? `Add ${selectedApps.length} project${selectedApps.length === 1 ? "" : "s"}` : dialog?.mode === "rename" ? "Rename" : "Create"}
        </Button>
      </div>
    {/snippet}
  </Modal>
{/if}
