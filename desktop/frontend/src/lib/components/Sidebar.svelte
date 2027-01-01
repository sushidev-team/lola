<script lang="ts">
  import { browserUI } from "$lib/browser";
  import Icon from "$lib/components/Icon.svelte";
  import { nav } from "$lib/nav.svelte";
  import { work as workNav } from "$lib/work.svelte";
  import { updates } from "$lib/update.svelte";
  import { reflowGridRows } from "$lib/reflow";
  import LolaLogo from "./LolaLogo.svelte";
  import Button from "./Button.svelte";
  import SidebarSessionTools from "./SidebarSessionTools.svelte";
  import SidebarResize from "./SidebarResize.svelte";
  let { width = SIDEBAR_DEFAULT, maxWidth = 760 }: { width?: number; maxWidth?: number } = $props();
  import SidebarProjects from "./SidebarProjects.svelte";
  import SidebarStatus from "./SidebarStatus.svelte";
  import SidebarVersion from "./SidebarVersion.svelte";
  import SidebarRoster from "./SidebarRoster.svelte";
  import { toggleGitWorkspace } from "$lib/workspacenav";
  import { SIDEBAR_DEFAULT, SESSIONS_MIN, SPLIT_MIN, PROJECTS_MIN, PROJECTS_GIT_MIN } from "$lib/sidebarwidth";
  import ProjectsResize from "./ProjectsResize.svelte";
  import WorkModeIcon from "./work/WorkModeIcon.svelte";
  import WorkSidebar from "./work/WorkSidebar.svelte";
  import Tabs from "./Tabs.svelte";

  let sessionsArea = $state<HTMLDivElement>();

  const work = $derived(nav.view === "work" && !nav.pendingMode);
  const git = $derived(nav.gitMode);
  // Too narrow for two columns: Projects and Sessions become tabs over one column.
  const narrow = $derived(width < SPLIT_MIN);
  $effect(() => { nav.sidebarSplit = !narrow && !git && !work; });
  // In Git the projects column is the whole sidebar; beside the sessions it leaves them their minimum.
  const projectsCol = $derived(git ? width : Math.min(nav.projectsWidth, Math.max(0, width - SESSIONS_MIN)));
  const TABS = [
    { id: "projects", label: "Projects" },
    { id: "sessions", label: "Sessions" },
  ];

  const MODES = [
    { id: "work", label: "Work" },
    { id: "code", label: "Runs" },
    { id: "git", label: "Git" },
  ];

  // Work, Runs and Git share a window. The switch sits beside the logo so it
  // is one reach away from anywhere; Git remembers the last session (nav.returnFromGit).
  //
  // The switch answers first: the pill and the column layout follow the click at once, and the
  // (heavier) workspace change runs after that frame has painted, so it never holds the click back.
  let settle: ReturnType<typeof setTimeout>;
  let selection = 0;
  function pickMode(id: string) {
    if (id === (git ? "git" : work ? "work" : "code")) return;
    if (work) workNav.leave(() => selectMode(id));
    else selectMode(id);
  }
  function selectMode(id: string) {
    if (id === "work") {
      selection++;
      clearTimeout(settle);
      nav.goWork();
      return;
    }
    const mine = ++selection;
    nav.pendingMode = id === "git" ? "git" : "code";
    if (id === "git") {
      // Opening the workspace is the heavy side. Done in the same frame as the click, the pill's
      // animation starts after it instead of being stalled halfway by it.
      switchMode(id);
      if (!nav.inGit) nav.pendingMode = null;
      clearTimeout(settle);
      settle = setTimeout(() => { nav.pendingMode = null; }, 400);
      return;
    }
    requestAnimationFrame(() => setTimeout(() => {
      if (mine !== selection) return; // a later click superseded this one
      switchMode(id);
      // Nothing to open Git on (no repository): drop the loading shell at once.
      if (id === "git" && !nav.inGit) nav.pendingMode = null;
      // Hold the choice until the nav state agrees, so the pill never bounces back mid-load.
      clearTimeout(settle);
      settle = setTimeout(() => { nav.pendingMode = null; }, 400);
    }, 0));
  }
  function switchMode(id: string) {
    if (id === "git") { if (!nav.inGit) toggleGitWorkspace(); }
    else if (nav.inGit || nav.view === "work") nav.returnToCode();
    else if (nav.view !== "cockpit") nav.goCockpit(nav.scoped ? nav.project : "");
  }

  // Sidebar makes ZERO store reads. It is pure layout; every child reads
  // $lib/store.svelte / $lib/nav.svelte itself. A container that computes rows
  // and passes them down does NOT re-render on the async daemon push in the
  // production WKWebView — that is the documented failure that once left the
  // cockpit saying "select a session" forever.
  //
  // Collapse is the parent's grid track going to 0px plus overflow-hidden +
  // inert here. It is never an {#if}: a new mount boundary in App's template is
  // what froze the template effect before.
</script>

<aside
  class="sidebar group/side relative grid h-full min-h-0 min-w-0 grid-cols-[minmax(0,1fr)] bg-canvas {nav.sidebarOpen ? 'border-r border-edge' : 'overflow-hidden'}"
  style="grid-template-rows:44px 40px minmax(0,1fr) 44px"
  aria-label="Sidebar"
  inert={!nav.sidebarOpen}
  {@attach reflowGridRows}
>
  <!-- 1. Brand row + window drag band. The pl-[82px] clears the inset traffic
       lights (roughly x 13–73, y 10–26). NOTHING may be placed left of that
       padding, ever. Every control
       in this row is a real <button>, so app.css's `.no-drag, button, a, input…`
       rule opts it out of the drag region automatically — a clickable <div>
       here would be neither draggable nor reliably clickable. -->
  <div class="drag flex min-w-0 items-center gap-2 overflow-hidden pr-3 {browserUI ? 'pl-3' : 'pl-[82px]'}">
    <LolaLogo class="h-[18px] w-auto shrink-0" />
    {#if updates.isDev}
      <span class="shrink-0 rounded border border-accent/35 bg-accent/10 px-1 text-sm leading-4 font-medium text-accent-ink">Dev</span>
    {/if}
    <Button
      icon
      class="ml-auto opacity-0 transition-opacity group-hover/side:opacity-100 focus-visible:opacity-100"
      title="Hide sidebar (⌘B)"
      aria-label="Hide sidebar"
      onclick={() => nav.toggleSidebar()}><Icon name="chevrons-left" size={14} /></Button
    >
  </div>

  <!-- 2. Workspace row: the workspace switch, and a search that opens the command palette. -->
  <div class="flex min-w-0 items-center gap-2 px-3 pb-1">
    <div role="group" aria-label="Workspace" class="mode-switch shrink-0" class:tight={width < 312} class:compact={width < 250} data-mode={git ? "git" : work ? "work" : "code"}>
      <span class="mode-thumb" aria-hidden="true"></span>
      {#each MODES as m (m.id)}
        <button
          type="button"
          aria-pressed={m.id === (git ? "git" : work ? "work" : "code")}
          class="mode-btn" data-tooltip-placement="bottom" data-tooltip-compact
          title={m.id === "work" ? "Managers and tickets" : m.id === "git" ? "Git workspace (⌘⇧G)" : "Agent sessions and terminals"}
          onclick={() => pickMode(m.id)}>
          {#if m.id === "work" && !work}
            <WorkModeIcon />
          {:else}
            <Icon name={m.id === "work" ? "layers" : m.id === "git" ? "git-branch" : "square-terminal"} size={13} />
          {/if}
          <span>{m.label}</span></button
        >
      {/each}
    </div>
    <button type="button" class="palette-hint" data-tooltip-placement="bottom" data-tooltip-compact class:compact={width < 380} aria-label="Search projects and sessions" title="Search projects, sessions and actions (⌘K)" onclick={() => nav.openOverlay("commands")}>
      <Icon name="search" size={13} /><span class="min-w-0 flex-1 truncate text-left">Search</span><kbd>⌘K</kbd>
    </button>
  </div>

  <!-- Projects on the left, the sessions of the chosen project (or all) beside them. Both are always
       mounted, so each keeps its scroll and folders. In Git mode the aside shrinks to the projects
       column and the sessions column is hidden. Nothing in the content animates: the switch is just
       the pill above. -->
  <div class="relative grid min-h-0 min-w-0">
  {#if work}<WorkSidebar />{/if}
  <div inert={work} class="relative grid min-h-0 min-w-0 {work ? 'hidden' : ''}" style="grid-template-rows:{narrow && !git ? 'auto ' : ''}minmax(0,1fr);grid-template-columns:{narrow && !git ? 'minmax(0,1fr)' : `${projectsCol}px minmax(0,1fr)`}">
    {#if narrow && !git}
      <Tabs tabs={TABS} active={nav.sidebarTab} quiet onSelect={(t) => (nav.sidebarTab = t === "projects" ? "projects" : "sessions")} />
    {/if}
    <div class="grid min-h-0 min-w-0 {git ? '' : narrow ? (nav.sidebarTab === 'projects' ? '' : 'hidden') : 'border-r border-edge'}" style="grid-template-rows:minmax(0,1fr) auto">
      <div class="sidebar-scroll"><SidebarProjects /></div>
      <SidebarVersion />
    </div>
    <div bind:this={sessionsArea} class="grid min-h-0 min-w-0 {git || (narrow && nav.sidebarTab !== 'sessions') ? 'hidden' : ''}" inert={git} style="grid-template-rows:auto minmax(0,1fr)" data-sidebar-sessions>
      <SidebarSessionTools contextTarget={sessionsArea} titled={!narrow} />
      <div class="sidebar-scroll"><SidebarRoster /></div>
    </div>
    {#if !(narrow && !git)}<ProjectsResize width={projectsCol} minWidth={git ? PROJECTS_GIT_MIN : PROJECTS_MIN} maxWidth={git ? 440 : width - SESSIONS_MIN} />{/if}
  </div>

  </div>

  <!-- 3. Utility row -->
  <SidebarStatus />
  {#if !git && !work}<SidebarResize {width} {maxWidth} />{/if}
</aside>

<style>
  .mode-switch { position:relative; display:grid; width:min(calc(100% - 36px),214px); grid-template-columns:repeat(3,minmax(0,1fr)); padding:2px; border-radius:9px; background:var(--color-panel); box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--color-edge) 80%,transparent); }
  .palette-hint { display:flex; min-width:0; flex:1; align-items:center; gap:6px; height:28px; padding:0 8px; border-radius:9px; font-size:13px; color:var(--color-faint); background:var(--color-panel); box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--color-edge) 80%,transparent); transition:color 120ms,box-shadow 120ms; }
  .palette-hint.compact { flex:none; width:28px; justify-content:center; margin-left:auto; padding:0; }
  .palette-hint.compact span, .palette-hint.compact kbd { display:none; }
  .palette-hint:hover { color:var(--color-ink); box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--color-accent) 45%,transparent); }
  .palette-hint kbd { font:inherit; font-size:12px; padding:0 5px; border-radius:5px; background:color-mix(in srgb,var(--color-edge) 70%,transparent); }
  .mode-thumb { will-change:transform; position:absolute; top:2px; bottom:2px; left:2px; width:calc((100% - 4px) / 3); border-radius:7px; background:linear-gradient(135deg,color-mix(in srgb,var(--color-accent) 85%,white),var(--color-accent)); box-shadow:0 1px 6px color-mix(in srgb,var(--color-accent) 45%,transparent); transition:transform 340ms cubic-bezier(.45,.05,.2,1),box-shadow 340ms; }
  .mode-switch[data-mode="code"] .mode-thumb { transform:translateX(100%); }
  .mode-switch[data-mode="git"] .mode-thumb { transform:translateX(200%); }
  .mode-switch.tight .mode-btn { gap:3px; }
  .mode-switch.compact .mode-btn :global(svg), .mode-switch.compact .mode-btn :global([data-work-attention]) { display:none; }
  .mode-btn { position:relative; z-index:1; display:flex; align-items:center; justify-content:center; gap:5px; height:22px; padding:0; border-radius:7px; font-size:13px; color:var(--color-faint); }
  .mode-btn :global(svg) { transition:transform 340ms cubic-bezier(.45,.05,.2,1); }
  .mode-btn:hover { color:var(--color-ink); }
  .mode-btn[aria-pressed="true"] { color:var(--color-canvas); font-weight:600; }
  .mode-btn[aria-pressed="true"] :global(svg) { transform:scale(1.15) rotate(-8deg); }
  .mode-btn:focus-visible, .palette-hint:focus-visible { outline:2px solid var(--color-accent); outline-offset:1px; }
  @media (prefers-reduced-motion:reduce) { .mode-thumb,.mode-btn,.mode-btn :global(svg) { transition:none; } }
</style>
