<script lang="ts">
  import Icon from "$lib/components/Icon.svelte";
  // Tabs share a scrolling row. The add and panel controls stay within reach.
  import { tick } from "svelte";
  import { flip } from "svelte/animate";
  import { store, type SessionInfo } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { ssh } from "$lib/ssh.svelte";
  import { OVERVIEW_PANEL, widgetTabLabel } from "$lib/sessionpanels";
  import { TAB_STRIP_H, groupOf } from "$lib/docklayout";
  import { AGENT, terms } from "$lib/terms.svelte";
  import { reviewWorkspace } from "$lib/reviewworkspace.svelte";
  import { sshNeedsHuman } from "$lib/ssh";
  import { isAgentless, changesOffered } from "$lib/sessionview";
  import Button from "../Button.svelte";
  import MenuItem from "../MenuItem.svelte";

  let { session, sidePanels = false }: { session: SessionInfo; sidePanels?: boolean } = $props();

  const id = $derived(session.id);
  const view = $derived(ssh.view(id));
  const parent = $derived(session.agentTabParent || id);
  const members = $derived(ssh.stripMembers(session));
  const tabs = $derived(ssh.stripTabs(session, members));
  const terminals = $derived(tabs.terminals);
  type Tab = (typeof tabs.views)[number];
  const fixedTabs = $derived([...tabs.views, ...tabs.hosts]);
  const all = $derived([...fixedTabs, ...terminals]);
  const selected = $derived(ssh.currentCell(session));
  const current = $derived(!isAgentless(session) && (selected === "terminal" || terms.isDevTab(selected)) ? "conversation" : selected);
  const activeKey = $derived(id + ":" + current);
  const waitsElsewhere = $derived(sshNeedsHuman(session) && current !== "conversation");

  const overviewVisible = $derived(sidePanels && !view.dockHidden && groupOf(view.dock, OVERVIEW_PANEL)?.active === OVERVIEW_PANEL);
  const widgets = $derived(view.knownWidgets.length);
  const widgetDot = $derived(view.dockUnseen.size > 0);

  let tabList = $state<HTMLElement>();
  $effect(() => {
    const tab = refs[activeKey];
    if (!tab || !tabList) return;
    const list = tabList;
    const reveal = () => {
      const row = list.getBoundingClientRect();
      // Include the close button in the visible area.
      const rect = (tab.parentElement ?? tab).getBoundingClientRect();
      if (rect.right > row.right) list.scrollLeft += rect.right - row.right;
      else if (rect.left < row.left) list.scrollLeft -= row.left - rect.left;
    };
    reveal();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(reveal);
    observer.observe(list);
    if (tab.parentElement) observer.observe(tab.parentElement);
    return () => observer.disconnect();
  });

  let refs = $state<Record<string, HTMLElement | undefined>>({});
  async function pick(t: Tab, focus = false) {
    ssh.selectStripTab(id, t);
    if (focus) {
      await tick();
      refs[t.key]?.focus();
    }
  }
  function cellKey(e: KeyboardEvent, c: Tab) {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    e.stopPropagation();
    const ring = all;
    const at = ring.findIndex((x) => x.key === c.key);
    const next = ring[(at + (e.key === "ArrowRight" ? 1 : -1) + ring.length) % ring.length];
    void pick(next, true);
  }

  // --- drag to sort ---------------------------------------------------------------
  //
  // Pointer events, not HTML5 drag-and-drop: WebKit refuses a native drag from a button, and the
  // native drag image paints badly over the WebGL canvas. The pointer is captured only past the
  // slop, so an ordinary click still reaches the tab.
  const dragSlop = 5;
  const flipMs = 140;
  let dragging = $state(-1);
  let dragFrom = -1;
  let dragX = 0;
  let swapLock = false;
  let tabEls = $state<(HTMLElement | undefined)[]>([]);

  function tabIndexAt(x: number, count: number): number {
    for (let i = 0; i < count; i++) {
      const r = tabEls[i]?.getBoundingClientRect();
      if (r && x < r.left + r.width / 2) return i;
    }
    return count - 1;
  }
  function dragStart(i: number, e: PointerEvent) {
    if (e.button !== 0 || tabMenu) return;
    dragFrom = i;
    dragX = e.clientX;
  }
  function dragMove(e: PointerEvent) {
    if (dragFrom < 0) return;
    if (dragging < 0) {
      if (Math.abs(e.clientX - dragX) < dragSlop) return;
      dragging = dragFrom;
      (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    }
    // A swap is locked for the length of the animation: the rects report mid-flight positions,
    // and re-reading them straight away would swap the pair straight back, forever.
    if (swapLock) return;
    const to = tabIndexAt(e.clientX, terminals.length);
    if (to === dragFrom) return;
    const fromTab = terminals[dragFrom], toTab = terminals[to];
    if (!fromTab || !toTab || fromTab.owner !== toTab.owner) return;
    const shells = terms.shellsFor(fromTab.owner);
    terms.moveTab(fromTab.owner, shells.indexOf(fromTab.cell.name), shells.indexOf(toTab.cell.name));
    dragFrom = to;
    dragging = to;
    swapLock = true;
    setTimeout(() => (swapLock = false), flipMs);
  }
  function dragEnd(e: PointerEvent) {
    const el = e.currentTarget as HTMLElement;
    if (el.hasPointerCapture?.(e.pointerId)) el.releasePointerCapture(e.pointerId);
    dragFrom = -1;
    dragging = -1;
    swapLock = false;
  }

  // --- a shell tab's menu ---------------------------------------------------------

  type TabMenu = { owner: string; tab: string; x: number; y: number; mode: "menu" | "rename" };
  let tabMenu = $state<TabMenu | null>(null);
  let menuEl = $state<HTMLElement | null>(null);
  let renameEl = $state<HTMLInputElement | null>(null);
  let renameText = $state("");
  $effect(() => {
    const m = tabMenu;
    const node = menuEl;
    if (!m || !node) return;
    const { width: w, height: h } = node.getBoundingClientRect();
    node.style.left = `${Math.max(4, Math.min(m.x, window.innerWidth - w - 4))}px`;
    node.style.top = `${Math.max(4, Math.min(m.y, window.innerHeight - h - 4))}px`;
  });
  $effect(() => {
    if (tabMenu?.mode === "rename") renameEl?.select();
  });
  function openTabMenu(owner: string, tab: string, e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    tabMenu = { owner, tab, x: e.clientX, y: e.clientY, mode: "menu" };
  }
  function startRename(owner: string, tab: string, at?: MouseEvent) {
    renameText = terms.labelFor(owner, tab);
    tabMenu = { owner, tab, x: at ? at.clientX : (tabMenu?.x ?? 0), y: at ? at.clientY : (tabMenu?.y ?? 0), mode: "rename" };
  }
  function commitRename() {
    const menu = tabMenu;
    tabMenu = null;
    if (menu) terms.rename(menu.owner, menu.tab, renameText);
  }

  // --- add and panel menus ---------------------------------------------------------

  const availablePanels = $derived([
    { id: OVERVIEW_PANEL, title: "Overview", label: "Overview" },
    ...view.items.flatMap(i => i.element?.kind === 'widget' ? [{ id: i.element.id, title: i.element.title || 'Widget', label: widgetTabLabel(i.element.title || '') }] : []),
  ]);
  function togglePanel(panel: string) {
    if (groupOf(view.dock, panel) && !view.dockHidden) {
      view.closeWidget(panel);
    } else view.openWidget(panel);
    panelButton?.focus();
    panelButton = null;
  }
  function placeMenu(node: HTMLElement, trigger: HTMLElement) {
    const position = () => {
      const anchor = trigger.getBoundingClientRect();
      const { width, height } = node.getBoundingClientRect();
      const x = trigger === panelButton ? anchor.right - width : anchor.left;
      const strip = trigger.closest("[data-view-strip]")?.getBoundingClientRect() ?? anchor;
      const below = strip.bottom + 4;
      const above = strip.top - height - 4;
      const y = below + height > window.innerHeight - 4 && above >= 4 ? above : below;
      node.style.left = `${Math.max(4, Math.min(x, window.innerWidth - width - 4))}px`;
      node.style.top = `${Math.max(4, Math.min(y, window.innerHeight - height - 4))}px`;
    };
    position();
    window.addEventListener("resize", position);
    return { destroy: () => window.removeEventListener("resize", position) };
  }
  function menuKey(event: KeyboardEvent) {
    event.stopPropagation();
    const items = [...(event.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('button:not(:disabled)')];
    if (!items.length || !['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (at + (event.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
    items[next].focus();
  }
  let panelButton = $state<HTMLButtonElement | null>(null);
  let addTrigger = $state<HTMLButtonElement | null>(null);
  $effect(() => {
    if (!panelButton && !addTrigger && !tabMenu) return;
    const escape = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.preventDefault();
      e.stopImmediatePropagation();
      (panelButton ?? addTrigger)?.focus();
      panelButton = null;
      addTrigger = null;
      tabMenu = null;
    };
    window.addEventListener("keydown", escape, true);
    return () => window.removeEventListener("keydown", escape, true);
  });
  function portal(node: HTMLDivElement) {
    document.body.appendChild(node);
    // Moving a node drops its focus, so the menu takes it here and not in placeMenu, which runs first.
    node.querySelector<HTMLButtonElement>('[role="menu"][tabindex="-1"] button:not(:disabled)')?.focus();
    return { destroy: () => node.remove() };
  }
  function run(fn: () => void) {
    addTrigger = null;
    fn();
  }
  const menuClass = "fixed z-50 max-w-[calc(100vw-8px)] max-h-[calc(100vh-8px)] overflow-y-auto rounded-lg border border-edge bg-panel p-1 shadow-xl";
  const closeClass = "mr-1 size-5! rounded-sm! text-faint! opacity-0 transition-[opacity,color,background-color] group-hover:opacity-100 group-focus-within:opacity-100 enabled:hover:bg-edge/60 enabled:hover:text-ink!";
</script>

{#snippet tabContent(c: Tab, on: boolean)}
  {@const cell = c.cell}
  {@const icon = cell.kind === "conversation" ? "message-square" : cell.kind === "host" ? "server" : cell.kind === "review" ? "git-compare-arrows" : "square-terminal"}
  <button
    bind:this={refs[c.key]}
    type="button"
    role="tab"
    aria-selected={on}
    tabindex={on ? 0 : -1}
    class="inline-flex min-w-0 items-center self-stretch gap-1.5 rounded-md pl-2.5 pr-1 only:pr-2.5 focus-visible:-outline-offset-2!"
    data-strip-cell={cell.key}
    title={c.label}
    onclick={() => pick(c)}
    oncontextmenu={(e) => { if (cell.kind === "terminal") openTabMenu(c.owner, AGENT, e); }}
    ondblclick={(e) => { if ("name" in cell) startRename(c.owner, cell.name, e); }}
    onkeydown={(e) => cellKey(e, c)}
  >
    <Icon name={icon} size={14} />
    <span class="max-w-56 truncate">{c.label}</span>
    {#if c.owner === id && cell.kind === "conversation" && waitsElsewhere}<span class="text-orange" aria-label="A card is waiting"><Icon name="circle-alert" size={14} /></span>{/if}
  </button>
  {#if cell.kind === "terminal"}
    <Button variant="bare" size="xs" icon class={closeClass} title="Close shell" aria-label="Close original shell" onclick={() => ssh.askClosePrimaryShell(c.owner)}><Icon name="x" size={14} /></Button>
  {:else if cell.kind === "conversation"}
    {#if c.owner !== parent}
      <Button variant="bare" size="xs" icon class={closeClass} aria-label={`Close ${c.label}`} onclick={() => ssh.closeConversation(c.owner)}><Icon name="x" size={14} /></Button>
    {/if}
  {:else if cell.kind === "host"}
    <Button variant="bare" size="xs" icon class={closeClass} aria-label={`Close connection to ${cell.label}`} onclick={() => ssh.askClose(c.owner, cell.conn)}><Icon name="x" size={14} /></Button>
  {:else}
    <Button
      variant="bare"
      size="xs"
      icon
      class={closeClass}
      title={terms.isReviewTab(cell.name) ? "close the review pane" : terms.isDevTab(cell.name) ? "stop this session's dev processes" : "close shell"}
      aria-label={terms.isReviewTab(cell.name) ? "close review" : terms.isDevTab(cell.name) ? "stop dev" : "close shell"}
      onclick={() => terms.closeShell(c.owner, cell.name)}><Icon name="x" size={14} /></Button>
  {/if}
{/snippet}

{#snippet addItems()}
  <MenuItem
    iconName="message-square"
    disabled={!members[0].canOpenAgentTab || ssh.startingAgentTabs.has(parent)}
    title={members[0].canOpenAgentTab ? "Start an agent in this checkout" : "This session can’t share its checkout with another agent"}
    onclick={() => run(() => nav.openOverlay("quick-agent", members[0].project, id))}
  >New agent conversation…</MenuItem>
  <MenuItem iconName="square-terminal" trailing="⌘T" disabled={!session.worktree} title={session.worktree ? undefined : "This session has no folder"} onclick={() => run(() => terms.newShell(id, session.worktree))}>New shell</MenuItem>
  <MenuItem iconName="server" onclick={() => run(() => ssh.connectHost(id))}>{isAgentless(session) && !session.canOpenAgentTab ? "New SSH session…" : "Connect to host…"}</MenuItem>
  {#if session.devCommands?.length}
    <div role="separator" class="mx-1 my-1 h-px bg-edge/80"></div>
    <MenuItem iconName={session.devActive ? "square" : "play"} variant={session.devActive ? "danger" : "default"} onclick={() => run(() => store.dev(id, !session.devActive))}>{session.devActive ? "Stop dev commands" : "Dev commands"}</MenuItem>
  {/if}
{/snippet}

<div style="height:{TAB_STRIP_H}px" class="relative z-10 flex min-w-0 items-stretch gap-1.5 border-b border-edge/60 bg-canvas px-2 select-none" data-view-strip>
  <div bind:this={tabList} role="tablist" aria-label="Session views" class="scrolling-tabs flex min-w-0 items-stretch gap-0.5 overscroll-x-contain">
    {#each fixedTabs as c (c.key)}
      <div class="group strip-tab" class:active={activeKey === c.key}>
        {@render tabContent(c, activeKey === c.key)}
      </div>
    {/each}
    {#each terminals as c, i (c.key)}
      <div
        bind:this={tabEls[i]}
        animate:flip={{ duration: dragging >= 0 ? flipMs : 0 }}
        role="group"
        class="group strip-tab"
        class:active={activeKey === c.key}
        class:opacity-60={dragging === i}
        style="touch-action:none"
        onpointerdown={(e) => dragStart(i, e)}
        onpointermove={dragMove}
        onpointerup={dragEnd}
        onpointercancel={dragEnd}
        oncontextmenu={(e) => openTabMenu(c.owner, c.cell.name, e)}
      >
        {@render tabContent(c, activeKey === c.key)}
      </div>
    {/each}
  </div>

  <div class="flex shrink-0 items-center">
    <Button icon size="xs" class={addTrigger ? "bg-sel text-ink!" : ""} aria-label="Add tab" title="Add tab"
      aria-haspopup="menu" aria-expanded={!!addTrigger} onclick={(e) => (addTrigger = e.currentTarget)}>
      <Icon name="plus" />
    </Button>
  </div>
  <div class="ml-auto flex shrink-0 items-center gap-2">
    {#if !overviewVisible && changesOffered(session)}<Button size="xs" onclick={() => reviewWorkspace.open(id)}>Review</Button>{/if}
    {#if sidePanels}
      <Button icon class={panelButton ? "bg-sel text-ink!" : ""} aria-label="Panels" title="Show or hide panels" aria-haspopup="menu" aria-expanded={!!panelButton} onclick={(e) => (panelButton = e.currentTarget)}>
        <Icon name="panel-right" />
      </Button>
    {/if}
    {#if widgets > 0 && !sidePanels}
      <Button size="xs" class="num" title="Show or hide widgets (w)" data-dock-opener aria-label="Widgets {widgets}" onclick={() => ssh.dockKey(session)}>
        Widgets {widgets}{#if widgetDot}<span class="text-magenta" aria-label="A new widget"><Icon name="circle-dot" size={14} /></span>{/if}
      </Button>
    {/if}
  </div>
</div>

{#if addTrigger || tabMenu || panelButton}
<div use:portal>
{#if addTrigger}
  <div class="fixed inset-0 z-40" role="presentation" onclick={() => (addTrigger = null)} oncontextmenu={(e) => { e.preventDefault(); addTrigger = null; }}></div>
  <div use:placeMenu={addTrigger} class="{menuClass} w-60" role="menu" aria-label="Add tab" tabindex="-1" onkeydown={menuKey}>
    {@render addItems()}
  </div>
{/if}

{#if tabMenu}
  <div class="fixed inset-0 z-40" role="presentation" onclick={() => (tabMenu = null)} oncontextmenu={(e) => { e.preventDefault(); tabMenu = null; }}></div>
  {#if tabMenu.mode === "rename"}
    <form
      bind:this={menuEl}
      class="fixed z-50 w-64 rounded-lg border border-edge bg-panel p-3 shadow-xl"
      style="left:{tabMenu.x}px;top:{tabMenu.y}px"
      onsubmit={(e) => {
        e.preventDefault();
        commitRename();
      }}
    >
      <label class="label mb-1.5 block text-faint" for="tab-rename">Tab name</label>
      <input
        id="tab-rename"
        bind:this={renameEl}
        bind:value={renameText}
        maxlength="40"
        spellcheck="false"
        onkeydown={(e) => {
          if (e.key !== "Escape") return;
          e.preventDefault();
          e.stopPropagation(); // abandon the edit, never leave the session
          tabMenu = null;
        }}
        class="h-8 w-full rounded-md border border-edge bg-canvas px-2.5 text-ink focus:border-accent focus-visible:outline-none!"
      />
      <div class="mt-1.5 text-sm text-faint">Empty resets it to the default name.</div>
      <div class="mt-3 flex justify-end gap-2">
        <Button size="xs" onclick={() => (tabMenu = null)}>Cancel</Button>
        <Button variant="primary" size="xs" type="submit">Save</Button>
      </div>
    </form>
  {:else}
    <div bind:this={menuEl} class="fixed z-50 min-w-[10rem] rounded-lg border border-edge bg-panel p-1 shadow-xl" style="left:{tabMenu.x}px;top:{tabMenu.y}px" role="menu">
      <div class="label truncate px-2 pt-1 pb-1.5 text-faint">{tabMenu.tab === AGENT ? "Shell" : terms.labelFor(tabMenu.owner, tabMenu.tab)}</div>
      {#if tabMenu.tab !== AGENT}
      <MenuItem iconName="pencil" onclick={() => tabMenu && startRename(tabMenu.owner, tabMenu.tab)}>Rename…</MenuItem>
      <div class="my-1 h-px bg-edge/60"></div>
      {/if}
      <MenuItem
        variant="danger"
        iconName="x"
        onclick={() => {
          const menu = tabMenu;
          tabMenu = null;
          if (menu?.tab === AGENT) ssh.askClosePrimaryShell(menu.owner);
          else if (menu) terms.closeShell(menu.owner, menu.tab);
        }}
      >
        {terms.isReviewTab(tabMenu.tab) ? "Close review" : "Close shell"}
      </MenuItem>
    </div>
  {/if}
{/if}

{#if panelButton}
  <div class="fixed inset-0 z-40" role="presentation" onclick={() => panelButton = null}></div>
  <div use:placeMenu={panelButton} class="{menuClass} w-56" role="menu" aria-label="Panels" tabindex="-1" onkeydown={menuKey}>
    {#each availablePanels as panel (panel.id)}
      {@const shown = !!groupOf(view.dock, panel.id) && !view.dockHidden}
      <MenuItem role="menuitemcheckbox" aria-label={panel.title} aria-checked={shown} iconName={shown ? 'check' : undefined} title={panel.title} onclick={() => togglePanel(panel.id)}>{panel.label}</MenuItem>
    {/each}
  </div>
{/if}
</div>
{/if}

<style>
  .strip-tab {
    display: flex;
    flex: none;
    max-width: 100%;
    align-items: center;
    border-radius: 6px 6px 0 0;
    color: var(--color-faint);
    transition: color 120ms, background-color 120ms;
  }
  .strip-tab:hover, .strip-tab:focus-within {
    color: var(--color-ink);
    background: color-mix(in srgb, var(--color-sel) 45%, transparent);
  }
  .strip-tab.active {
    color: var(--color-ink);
    background: transparent;
    box-shadow: inset 0 -2px var(--color-accent);
  }
  .strip-tab.active :global(button + button) { opacity: 1; }
</style>
