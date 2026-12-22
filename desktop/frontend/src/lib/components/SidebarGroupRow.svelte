<script lang="ts">
  import Icon from "$lib/components/Icon.svelte";
  import Button from "./Button.svelte";
  import MenuItem from "./MenuItem.svelte";

  // A project FOLDER's row. It sits in the project list beside the projects
  // rather than heading a section below them, and a project row dropped on it is
  // filed inside — so it is a drop TARGET as much as a control.
  //
  // Hand-rolled rather than a NavRow because it is not a nav target: clicking it
  // discloses its members and it carries no glyph column of its own (the
  // triangle takes that slot). Its density is NavRow's h-7 verbatim so the list
  // reads as one ladder.

  let {
    label,
    count,
    needs = 0,
    collapsed = false,
    dragging = false,
    dropTarget = false,
    ontoggle,
    onaddproject,
    onaddprojects,
    onkeydown,
    onrename,
    onremove,
    onpointerdown,
  }: {
    label: string;
    count: number;
    /** Sessions inside that wait on a person. Shown while collapsed, when no member can say so. */
    needs?: number;
    collapsed?: boolean;
    /** True while THIS row is the one being dragged. */
    dragging?: boolean;
    /** True while a dragged project would be filed INTO this folder. */
    dropTarget?: boolean;
    ontoggle: () => void;
    onaddproject: () => void;
    onaddprojects: () => void;
    /** alt+arrow reorder, handled on the header's own control. */
    onkeydown?: (e: KeyboardEvent) => void;
    onrename: () => void;
    onremove: () => void;
    onpointerdown: (e: PointerEvent) => void;
  } = $props();

  let header: HTMLButtonElement;
  let menuAt = $state<{ x: number; y: number } | null>(null);

  function openContextMenu(event: MouseEvent) {
    event.preventDefault();
    menuAt = { x: event.clientX, y: event.clientY };
  }

  function headerKey(event: KeyboardEvent) {
    if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) {
      event.preventDefault();
      event.stopPropagation();
      const rect = header.getBoundingClientRect();
      menuAt = { x: rect.left, y: rect.bottom };
    } else onkeydown?.(event);
  }

  function placeMenu(node: HTMLElement, point: { x: number; y: number }) {
    const rect = node.getBoundingClientRect();
    node.style.left = `${Math.max(4, Math.min(point.x, window.innerWidth - rect.width - 4))}px`;
    node.style.top = `${Math.max(4, Math.min(point.y, window.innerHeight - rect.height - 4))}px`;
    node.querySelector("button")?.focus();
  }

  function closeMenu() {
    menuAt = null;
    header.focus();
  }

  function menuKey(event: KeyboardEvent) {
    event.stopPropagation();
    if (event.key === "Escape" || event.key === "Tab") {
      if (event.key === "Escape") event.preventDefault();
      closeMenu();
      return;
    }
    if (!["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const items = Array.from((event.currentTarget as HTMLElement).querySelectorAll("button"));
    const index = items.indexOf(document.activeElement as HTMLButtonElement);
    const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
      : (index + (event.key === "ArrowUp" ? -1 : 1) + items.length) % items.length;
    items[next].focus();
  }

  function choose(action: () => void) {
    closeMenu();
    action();
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<!-- The pointerdown is a drag ENHANCEMENT; the row's own control below is a real
     <button>, so the keyboard and AT path are unaffected. -->
<!-- `relative` for the actions, which are taken OUT of the flow: an
     opacity-0 control still occupies its width, which pushed the count off the
     right edge and left the row looking permanently mid-hover. -->
<div
  data-head
  class="sidebar-nav-row group/row relative flex h-7 w-full items-center rounded-md text-ink-2 hover:bg-sel/50 hover:text-ink"
  class:opacity-40={dragging}
  class:bg-accent-fill={dropTarget}
  class:text-accent-ink={dropTarget}
  {onpointerdown}
  oncontextmenu={openContextMenu}
>
  <button
    bind:this={header}
    class="flex h-full min-w-0 grow cursor-pointer items-center gap-2 rounded-md px-2 text-left group-hover/row:pr-14 group-focus-within/row:pr-14"
    aria-expanded={!collapsed}
    title={collapsed ? "Expand group" : "Collapse group"}
    onclick={ontoggle}
    onkeydown={headerKey}
  >
    <!-- A drawn chevron rather than a ▸/▾ glyph: the glyph rendered at a
         fraction of its em box, so it read as a speck next to 13px type, and its
         two characters could not animate between states. This is the sidebar's
         own icon language (see the project row's gear) at the same 14px as the
         glyph column it sits in, and it ROTATES rather than swapping shape. -->
    <Icon name="chevron-right" class="h-3.5 w-3.5 shrink-0 text-faint transition-transform duration-150 ease-out motion-reduce:transition-none {!collapsed ? 'rotate-90' : ''}" />
    <span class="truncate">{label}</span>
    <!-- An open group shows its projects, so its count is for a screen reader. A collapsed one
         says how many it holds, or how many sessions in it wait. The slot is shared with the
         actions, which take it on hover. -->
    {#if collapsed && needs > 0}
      <span class="num ml-auto min-w-[18px] shrink-0 rounded-full border border-orange/40 px-1 text-center text-sm leading-4 font-medium text-orange group-hover/row:opacity-0 group-focus-within/row:opacity-0" title="{needs} waiting on you"
        ><span aria-hidden="true">{needs}</span><span class="sr-only">{count}, {needs} waiting on you</span></span>
    {:else}
      <span class={collapsed ? "num ml-auto shrink-0 pl-2 text-sm text-faint group-hover/row:opacity-0 group-focus-within/row:opacity-0" : "sr-only"}>{count}</span>
    {/if}
  </button>
  <!-- data-drag-ignore: controls, not drag handles (see SidebarProjects).
       ABSOLUTE, so at rest they cost no width — see the wrapper's comment. -->
  <span
    class="absolute right-2 flex items-center opacity-0 group-hover/row:opacity-100 focus-within:opacity-100"
    data-drag-ignore
  >
    <Button size="xs" icon title="Rename group" aria-label="Rename {label}" onclick={onrename}><Icon name="pencil" size={14} /></Button>
    <!-- Deleting a folder never deletes a project — they return to the top
         level — but it is still irreversible arrangement, so it confirms. -->
    <Button size="xs" icon variant="danger" title="Remove group" aria-label="Remove {label}" onclick={onremove}
      ><Icon name="x" size={14} /></Button
    >
  </span>
</div>

{#if menuAt}
  <div class="fixed inset-0 z-40" role="presentation" onclick={closeMenu}
    oncontextmenu={(e) => { e.preventDefault(); closeMenu(); }}></div>
  <div class="fixed z-50 w-56 max-w-[calc(100vw-8px)] max-h-[calc(100vh-8px)] overflow-auto rounded-lg border border-edge bg-panel p-1 shadow-xl"
    role="menu" aria-label="{label} actions" tabindex="-1" use:placeMenu={menuAt} onkeydown={menuKey}
    oncontextmenu={(e) => e.preventDefault()}>
    <MenuItem icon="+" onclick={() => choose(onaddproject)}>Add project</MenuItem>
    <MenuItem icon="+" onclick={() => choose(onaddprojects)}>Add projects from folder…</MenuItem>
    <div class="my-1 border-t border-edge"></div>
    <MenuItem variant="danger" onclick={() => choose(onremove)}>Remove group…</MenuItem>
  </div>
{/if}

<style>
  .sidebar-nav-row { transition:background-color 120ms ease-out,color 120ms ease-out; }
  @media (prefers-reduced-motion:reduce) { .sidebar-nav-row { transition:none; } }
</style>
