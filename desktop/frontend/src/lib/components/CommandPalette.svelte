<script lang="ts">
  import type { WorkManager } from "$lib/work";
  import ManagerPortrait from "./work/ManagerPortrait.svelte";
  import { work } from "$lib/work.svelte";
  import { openProject } from "$lib/workspacenav";
  import { onMount, onDestroy, tick } from "svelte";
  import { toggleGitWorkspace } from "$lib/workspacenav";
  import { nav } from "$lib/nav.svelte";
  import { recentProjects } from "$lib/projectlists.svelte";
  import { store } from "$lib/store.svelte";
  import { terms } from "$lib/terms.svelte";
  import { projectActions, openSession, openShell, newSessionHere } from "$lib/projectActions";
  import { ssh } from "$lib/ssh.svelte";
  import { hub } from "$lib/hub.svelte";
  import { hubReason } from "$lib/hubboard";
  import { overlayClose } from "$lib/overlayClose";
  import { matchesSearch, searchMatch } from "$lib/search";
  import { toMillis } from "$lib/time";
  import Icon from "./Icon.svelte";
  import type { IconName } from "$lib/icons";
  import SearchHighlight from "./SearchHighlight.svelte";
  import Keycaps from "./Keycaps.svelte";
  import StateGlyph from "./StateGlyph.svelte";
  import { rosterMark } from "$lib/roster";

  // Search first, act second: sessions and projects are the direct entries and come first; the
  // few actions that matter are shown with them, and everything else is one query away. The
  // selected entry's own actions live in the options panel (⌘L), as in a launcher.
  type Kind = "session" | "project" | "action";
  type Act = { id: string; label: string; search?: string; shortcut?: string; enabled: boolean; run: () => void };
  type Result = { manager?: WorkManager; id: string; kind: Kind; icon: IconName; label: string; detail: string; shortcut?: string; search?: string; mark?: { glyph: string; label: string; cls: string }; project?: string; session?: string; primary?: boolean; run: () => void };
  const HEADING: Record<Kind, string> = { session: "Sessions", project: "Projects", action: "Actions" };
  const IDLE_HEADING: Record<Kind, string> = { session: "Latest sessions", project: "Recent projects", action: "Actions" };
  const LIMIT: Record<Kind, number> = { session: 8, project: 8, action: 8 };

  let query = $state("");
  let index = $state(0);
  let input: HTMLInputElement;
  let optionsOpen = $state(false);
  let optionsQuery = $state("");
  let optionsIndex = $state(0);
  let optionsInput = $state<HTMLInputElement>();
  let mouseUsed = $state(false);
  let lastMouse: { x: number; y: number } | undefined;

  function moveMouse(e: MouseEvent) {
    // WebKit can send a mousemove when the palette or a new row appears under a parked cursor.
    const moved = lastMouse ? e.clientX !== lastMouse.x || e.clientY !== lastMouse.y : !!(e.movementX || e.movementY);
    lastMouse = { x: e.clientX, y: e.clientY };
    if (!moved) return;
    mouseUsed = true;
    const row = e.target instanceof Element ? e.target.closest<HTMLButtonElement>("button[data-palette-index]") : null;
    if (!row || row.disabled) return;
    if (optionsOpen) {
      if (row.getAttribute("role") !== "menuitem") return;
      optionsIndex = Number(row.dataset.paletteIndex);
    } else {
      index = Number(row.dataset.paletteIndex);
    }
  }

  const current = $derived(store.sessionById(nav.focusedTerm || nav.selectedId));
  const actions = $derived.by<Result[]>(() => {
    const a = (id: string, icon: IconName, label: string, detail: string, run: () => void, primary = false, shortcut = ""): Result => ({ id, kind: "action", icon, label, detail, primary, shortcut, run });
    return [
      a("new", "plus", "New session…", "", () => newSessionHere(), true, "C"),
      a("work", "list-checks", "Open Work", "Managers and local tickets", () => nav.goWork(), true),
      a("work-ticket", "plus", "New local ticket…", "Work", () => work.promote({})),
      ...(current ? [a("work-session", "list-checks", "Create follow-up ticket…", current.title || current.id, () => work.promote({
        title: current.title, projects: current.project ? [current.project] : [], link: "session:" + current.id,
      }))] : []),
      ...work.data.managers.map(m => ({
        ...a("manager:" + m.id, "users", m.name, "Work · Manager", () => { nav.goWork(); work.visit("chat", m.id); }),
        manager: m,
      })),
      ...work.data.tickets.map(t => a("ticket:" + t.id, "list-checks", t.id + " · " + t.title, "Work · " + t.state, () => { nav.goWork(); work.visit("ticket", t.manager, t.id); })),
      a("git", "git-branch", nav.inGit ? "Back from Git" : "Open Git workspace", "", () => work.leave(toggleGitWorkspace), true, "⌘⇧G"),
      a("temporary", "square-terminal", "New temporary shell", "", () => { void openShell(); }, true, "⌘⇧N"),
      a("settings", "settings", "Settings", "", () => nav.openOverlay("settings"), true),
      { search: "Team: Open", ...a("team-open", "users", "Open team", hub.needsCount ? `${hub.needsCount} ${hub.needsCount === 1 ? "chore needs" : "chores need"} you` : "Chores and Macs in the team hub", () => work.leave(() => nav.goTeam()), true) },
      a("sidebar", "panel-right", "Toggle sidebar", "", () => nav.toggleSidebar(), false, "⌘B"),
      a("focus-sessions", "list", "Focus sessions", "", () => work.leave(() => nav.focusSessions()), false, "⌘⇧E"),
      a("shortcuts", "slash", "Keyboard shortcuts", "", () => nav.openOverlay("help"), false, "⌘/"),
      a("doctor", "shield-check", "Doctor", "Check tools, keys and the daemon", () => nav.openOverlay("doctor")),
      a("ssh", "server", "New SSH session…", "An agent and a terminal on a host", () => ssh.newSession(), false, "⌘⇧H"),
      ...(current && current.location !== "ssh" ? [a("ssh-connect", "server", "Connect this session to a host…", current.title || current.id.slice(0, 8), () => work.leave(() => { nav.openSession(current.id); ssh.connectHost(current.id); }))] : []),
      ...(current && current.location !== "ssh" && current.prNumber > 0 ? [a("coderabbit-poll", "git-pull-request", "Poll CodeRabbit reviews", current.issue || current.title || current.id, () => { void store.coderabbit(current.id); })] : []),
      ...ssh.hosts.filter(h => !h.directRefused).map((h) => a(`ssh:${h.name}`, "server", `SSH to ${h.label || h.name}`, h.tier, () => ssh.newSession(h.name))),
      a("activity", "activity", "View all activity", "", () => nav.openOverlay("activity")),
      ...(hub.joined ? hub.needs : []).slice(0, 5).map((n) => a(`team-needs:${n.id}`, "users", `Team: ${n.title}`, `Needs you · ${n.why}`, () => work.leave(() => { hub.focus(n.id); nav.goTeam(); }))),
      { search: "Team: Sync now", ...a("team-sync", "refresh-cw", "Sync team", "Ask the team hub for news", () => { void syncTeam(); }) },
    ];
  });
  const sessionRows = $derived(
    [...store.sessions]
      .sort((a, b) => (toMillis(b.firstSeen) || 0) - (toMillis(a.firstSeen) || 0))
      .map<Result>((s) => {
        const place = s.issue || s.branch || (s.worktree ?? "").replace(/^\/Users\/[^/]+/, "~");
        return {
          id: `s:${s.id}`, kind: "session", icon: "terminal", label: s.title || s.branch || s.id, mark: rosterMark(s, nav.seenAt(s.id)),
          detail: [s.project ? store.displayNameFor(s.project) : "Temporary", place].filter(Boolean).join(" · "),
          search: `${s.branch ?? ""} ${s.worktree ?? ""}`, session: s.id, run: () => work.leave(() => openSession(s.id)),
        };
      }),
  );
  const projectRows = $derived(
    store.projects.map<Result>((p) => ({ id: `p:${p.name}`, kind: "project", icon: p.kind === "stack" ? "layers" : "circle", label: store.displayNameFor(p.name), detail: p.path || p.repo, project: p.name, run: () => work.leave(() => openProject(p.name)) })),
  );
  /** A label that starts with the query, then one with a word that does, then the rest in their own order. */
  function closeness(label: string): number {
    const text = label.toLocaleLowerCase(), term = query.trim().toLocaleLowerCase();
    if (text.startsWith(term)) return 0;
    return text.includes(` ${term}`) ? 1 : text.includes(term) ? 2 : 3;
  }
  const results = $derived.by<Result[]>(() => {
    if (!query.trim()) {
      const currentProject = nav.inGit ? nav.project : nav.view === "cockpit" && nav.scopeNames.length === 1 ? nav.scopeNames[0] : "";
      const recent = recentProjects.names.filter(name => name !== currentProject)
        .map(name => projectRows.find(row => row.project === name)).filter(row => row !== undefined);
      return [...recent, ...sessionRows.slice(0, 5), ...actions.filter(action => action.primary)];
    }
    const keep = (rows: Result[], kind: Kind) => {
      return rows.filter(r => matchesSearch(query, r.label, r.detail, r.search))
        .map(row => ({ row, rank: closeness(row.label) })).sort((a, b) => a.rank - b.rank)
        .map(({ row }) => row).slice(0, LIMIT[kind]);
    };
    return [...keep(sessionRows, "session"), ...keep(projectRows, "project"), ...keep(actions, "action")];
  });
  const active = $derived(Math.min(index, Math.max(0, results.length - 1)));
  const selected = $derived(results[active]);
  const openLabel = $derived(!selected ? "Open" : selected.kind === "session" ? "Open session" : selected.kind === "project" ? "Open project" : "Run");
  const sectionStarts = $derived(results.flatMap((row, i) => row.kind !== results[i - 1]?.kind ? [i] : []));
  const sections = $derived(sectionStarts.map((start, n) => ({ kind: results[start].kind, start, rows: results.slice(start, sectionStarts[n + 1]) })));
  const project = $derived(selected?.project ? store.projectByName(selected.project) : undefined);

  // What ⌘L lists for the selected entry. The first is what Enter does.
  const options = $derived.by<Act[]>(() => {
    if (!selected) return [];
    if (project) return projectActions(project);
    if (selected.session) {
      const s = store.sessionById(selected.session);
      if (!s) return [];
      return [
        { id: "open", label: "Open session", shortcut: "↵", enabled: true, run: selected.run },
        { id: "shell", label: "New shell in session", enabled: !!s.worktree, run: () => work.leave(() => { nav.openSession(s.id); terms.newShell(s.id, s.worktree); }) },
        { id: "pr", label: "Open pull request", enabled: !!s.prUrl, run: () => { if (s.prUrl) store.openURL(s.prUrl); } },
        { id: "kill", label: "Kill session…", enabled: true, run: () => store.askKill(s.id) },
      ];
    }
    return [{ id: "run", label: selected.label, shortcut: "↵", enabled: true, run: selected.run }];
  });
  const shownOptions = $derived(options.filter((o) => matchesSearch(optionsQuery, o.label, o.search)));

  // Focus goes back to whatever opened the palette, unless closing it opened another overlay.
  let invoker: HTMLElement | null = null;
  let dialog: HTMLDivElement;
  onMount(() => { invoker = document.activeElement as HTMLElement | null; void tick().then(() => input?.focus()); void ssh.loadHosts(); void work.refresh(); overlayClose.register(close); });
  onDestroy(() => { overlayClose.unregister(close);
    // After a tick: state read during teardown is still the value from before the close.
    void tick().then(() => { if (!nav.overlay && (!document.activeElement || document.activeElement === document.body)) invoker?.focus?.(); });
  });
  // aria-modal does not contain Tab: wrap it between the first and last control.
  function dialogKey(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey) {
      switch (e.key.toLowerCase()) {
        case "k": e.preventDefault(); nav.closeOverlay(); return;
        case "l": e.preventDefault(); void toggleOptions(); return;
      }
    }
    if (e.key !== "Tab") return;
    const els = Array.from(dialog.querySelectorAll<HTMLElement>('input,button:not([disabled]):not([tabindex="-1"])'));
    if (els.length === 0) return;
    const first = els[0], last = els[els.length - 1];
    if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus(); }
    else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus(); }
  }
  // The native ⌘L accelerator reaches the palette through App.
  let seenToggle = nav.commandOptions;
  $effect(() => { if (nav.commandOptions !== seenToggle) { seenToggle = nav.commandOptions; toggleOptions(); } });

  // The daemon answers in its own words, through the one mapper (hubReason);
  // a hub that is not joined says so.
  async function syncTeam() {
    const r = await hub.sync();
    store.setFlash(r.ok ? "Team hub sync queued" : hubReason(r.error), r.ok ? "good" : "warn");
  }
  function run(action: () => void) { nav.closeOverlay(); action(); }
  /** Escape peels the options panel first, then the palette. */
  function close() { if (optionsOpen) closeOptions(); else nav.closeOverlay(); }
  async function toggleOptions() {
    if (optionsOpen) { closeOptions(); return; }
    if (!selected) return;
    optionsQuery = ""; optionsIndex = 0; optionsOpen = true;
    await tick();
    optionsInput?.focus();
  }
  function closeOptions() { optionsOpen = false; void tick().then(() => input?.focus()); }
  function scroll(id: string) { void tick().then(() => document.getElementById(id)?.scrollIntoView?.({ block: "nearest" })); }
  function key(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const step = e.key === "ArrowDown" ? 1 : -1;
      if (e.altKey) {
        const section = sectionStarts.findIndex(start => results[start].kind === selected?.kind);
        index = sectionStarts[section + step] ?? active;
      } else {
        index = Math.max(0, Math.min(results.length - 1, active + step));
      }
      scroll(`command-${index}`);
    } else if ((e.metaKey || e.ctrlKey) && (e.key === "Enter" || e.key.toLowerCase() === "o")) {
      e.preventDefault();
      const action = (project ? projectActions(project) : []).find((a) => a.id === (e.key === "Enter" ? "new" : "shell"));
      if (action?.enabled) run(action.run);
    } else if (e.key === "Enter" && selected) { e.preventDefault(); run(selected.run); }
  }
  function optionsKey(e: KeyboardEvent) {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault(); optionsIndex = Math.max(0, Math.min(shownOptions.length - 1, optionsIndex + (e.key === "ArrowDown" ? 1 : -1)));
    } else if (e.key === "Enter") {
      e.preventDefault(); const o = shownOptions[optionsIndex];
      if (o?.enabled) run(o.run);
    }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events -->
<div class="fixed inset-0 z-40 flex items-start justify-center bg-black/45 px-4 pt-[12vh] backdrop-blur-[2px]" role="presentation" onmousemove={moveMouse} onclick={(e) => e.target === e.currentTarget && nav.closeOverlay()}>
  <div bind:this={dialog} onkeydown={dialogKey} class="relative flex w-full max-w-[640px] flex-col overflow-hidden rounded-xl border border-edge bg-panel shadow-2xl" role="dialog" tabindex="-1" aria-modal="true" aria-label="Search projects, sessions and actions">
    <div class="flex items-center gap-3 border-b border-edge/70 px-4">
      <Icon name="search" size={16} class="shrink-0 text-faint" />
      <input bind:this={input} class="h-13 min-w-0 flex-1 bg-transparent text-lg font-normal text-ink outline-none placeholder:text-placeholder" placeholder="Search projects, sessions and actions" aria-label="Search projects, sessions, and actions" role="combobox" aria-autocomplete="list" aria-expanded="true" aria-controls="command-results" aria-activedescendant={selected ? `command-${active}` : undefined} bind:value={query} oninput={() => { index = 0; scroll("command-0"); }} onkeydown={key} />
    </div>
    <!-- A fixed height: the box must not jump while a query narrows the list. -->
    <div id="command-results" role="listbox" aria-label="Results" class="h-[min(27.5rem,56vh)] overflow-auto overscroll-contain p-1.5">
      {#each sections as section (section.kind)}
        <div role="group" aria-labelledby="command-section-{section.kind}">
          <div id="command-section-{section.kind}" class="label px-2.5 pt-2.5 pb-1.5 text-faint">{(query.trim() ? HEADING : IDLE_HEADING)[section.kind]}</div>
          {#each section.rows as r, offset (r.id)}
            {@const i = section.start + offset}
            {@const match = searchMatch(query, r.label, r.detail, r.search)}
            <button id={`command-${i}`} role="option" tabindex="-1" aria-selected={selected?.id === r.id} class="flex h-9 w-full min-w-0 items-center gap-2.5 rounded-md px-2.5 text-left {selected?.id === r.id ? 'bg-sel' : ''}" data-palette-index={i} onclick={() => run(r.run)}>
              {#if r.mark}<span class="shrink-0" role="img" aria-label={r.mark.label} title={r.mark.label}><StateGlyph glyph={r.mark.glyph} label={r.mark.label} cls={r.mark.cls} /></span>
              {:else if r.manager}<span class="-mx-1.5 flex shrink-0"><ManagerPortrait manager={r.manager} size={28}/></span>
              {:else}<Icon name={r.icon} size={16} class="shrink-0 text-faint" />{/if}
              <span class="min-w-0 truncate text-ink"><SearchHighlight text={r.label} indices={match?.[0]} /></span>
              {#if r.detail}<span class="min-w-28 flex-1 truncate text-sm {selected?.id === r.id ? 'text-ink-2' : 'text-faint'}" title={r.detail}><SearchHighlight text={r.detail} indices={match?.[1]} /></span>{/if}
              {#if r.shortcut}<span class="ml-auto"><Keycaps keys={r.shortcut} /></span>{/if}
            </button>
          {/each}
        </div>
      {:else}<div class="grid h-full place-content-center gap-1 text-center"><p class="text-ink">Nothing matches “{query.trim()}”</p><p class="text-sm text-faint">Try an issue number, a branch or a project path.</p></div>{/each}
    </div>
    <div class="flex h-11 items-center gap-4 border-t border-edge/70 pr-2 pl-4 text-sm text-faint">
      <span class="mr-auto flex items-center gap-1.5"><Keycaps keys="⌥↑" /><Keycaps keys="⌥↓" />Jump by section</span>
      <span class="flex items-center gap-1.5 {selected ? 'text-ink-2' : 'opacity-50'}">{openLabel}<Keycaps keys="↵" /></span>
      <button type="button" class="flex h-7 items-center gap-1.5 rounded-md px-2 text-ink-2 disabled:opacity-50 {optionsOpen ? 'bg-sel' : ''} {mouseUsed ? 'enabled:hover:bg-sel' : ''}" aria-haspopup="menu" aria-expanded={optionsOpen} disabled={!selected} onclick={toggleOptions}>Actions<Keycaps keys="⌘L" /></button>
    </div>
    {#if optionsOpen}
      <div class="palette-options absolute right-2 bottom-12 z-10 w-72 overflow-hidden rounded-lg border border-edge bg-panel shadow-xl">
        <p class="label truncate px-3 pt-2.5 pb-1 text-faint">{selected?.label}</p>
        <div id="command-options" role="menu" aria-label="{selected?.label} actions" class="max-h-60 overflow-auto p-1">
          {#each shownOptions as o, i (o.id)}
            <button id="command-option-{i}" role="menuitem" tabindex="-1" class="flex h-8 w-full items-center justify-between gap-2 rounded-md px-2 text-left disabled:opacity-40 {optionsIndex === i ? 'bg-sel' : ''}" disabled={!o.enabled} data-palette-index={i} onclick={() => run(o.run)}><span class="min-w-0 truncate">{o.label}</span>{#if o.shortcut}<Keycaps keys={o.shortcut} />{/if}</button>
          {:else}<p class="px-2 py-3 text-sm text-faint">No matching actions.</p>{/each}
        </div>
        <input bind:this={optionsInput} role="combobox" aria-expanded="true" aria-controls="command-options" aria-activedescendant={shownOptions[optionsIndex] ? `command-option-${optionsIndex}` : undefined} class="w-full border-t border-edge/70 bg-transparent px-3 py-2.5 outline-none focus-visible:outline-none! focus:border-edge/70! placeholder:text-placeholder" placeholder="Filter actions" aria-label="Search for actions" bind:value={optionsQuery} oninput={() => { optionsIndex = 0; }} onkeydown={optionsKey} />
      </div>
    {/if}
  </div>
</div>

<style>
  .palette-options { transform-origin:bottom right; animation:options-in 120ms cubic-bezier(.23,1,.32,1); }
  @keyframes options-in { from { opacity:0; transform:scale(.97); } }
  @media (prefers-reduced-motion: reduce) { .palette-options { animation:none; } }
</style>
