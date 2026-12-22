<script lang="ts">
  // The tab strip shared by the config overlays (project editor, settings).
  // Purely presentational: the parent owns which tab is active, so a caller can
  // deep-link to one (nav.overlayTab) without this component knowing about nav.
  let {
    tabs,
    ariaLabel,
    active,
    onSelect,
    vertical = false,
    quiet = false,
    pill = false,
    segmented = false,
  }: {
    tabs: { id: string; label: string; count?: number; group?: string; alert?: boolean }[];
    ariaLabel?: string;
    /** Compact rounded chips with a count badge, for dense toolbars. */
    pill?: boolean;
    /** The one look for a switch between a few views: `.seg` in app.css. */
    segmented?: boolean;
    vertical?: boolean;
    /** Chrome that must stay under the content: ink, not accent, and no margin of its own. */
    quiet?: boolean;
    active: string;
    onSelect: (id: string) => void;
  } = $props();

  // The button elements, so arrow-key selection can move focus onto the newly
  // active tab (the roving-tabindex tablist pattern). $state so `bind:this` into
  // the array is a reactive write (Svelte warns otherwise).
  let btns: HTMLButtonElement[] = $state([]);

  // ←/→ walk the strip, the usual tablist affordance. The handler sits on the
  // buttons (interactive elements) rather than the tablist div.
  function onKey(e: KeyboardEvent, i: number) {
    const previous = vertical ? "ArrowUp" : "ArrowLeft";
    const forward = vertical ? "ArrowDown" : "ArrowRight";
    if (![previous, forward, "Home", "End"].includes(e.key)) return;
    e.preventDefault();
    const step = e.key === forward ? 1 : -1;
    const next = e.key === "Home" ? 0 : e.key === "End" ? tabs.length - 1 : (i + step + tabs.length) % tabs.length;
    onSelect(tabs[next].id);
    // Keep keyboard focus with the selection so the next arrow keeps walking.
    btns[next]?.focus();
  }
</script>

<div role="tablist" aria-label={ariaLabel} aria-orientation={vertical ? "vertical" : "horizontal"} class={segmented ? "seg" : vertical ? "space-y-0.5" : pill ? "flex min-w-0 items-center gap-1" : quiet ? "flex items-center gap-3 px-4" : "mb-3 flex flex-wrap items-center gap-1 border-b border-edge/60"}>
  {#each tabs as t, i (t.id)}
    {#if vertical && t.group && t.group !== tabs[i - 1]?.group}
      <div class="label px-2.5 pt-4 pb-1 text-faint first:pt-0">{t.group}</div>
    {/if}
    <button
      bind:this={btns[i]}
      type="button"
      role="tab"
      aria-selected={active === t.id}
      tabindex={active === t.id ? 0 : -1}
      class={segmented ? 'h-6 px-2.5 text-sm text-ink-2 transition-colors hover:text-ink' : pill
        ? `flex h-6 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-sm transition-colors ${active === t.id ? 'bg-sel font-medium text-ink' : 'text-faint hover:bg-sel/50 hover:text-ink'}`
        : `${quiet ? 'h-7 text-sm' : vertical ? 'px-2.5 py-1.5' : 'px-2.5 py-2'} transition-colors ${vertical ? 'w-full rounded-md text-left' : quiet ? 'border-b-2' : '-mb-px border-b-2'} ${active === t.id
          ? (vertical ? 'bg-sel font-medium text-accent-ink' : quiet ? 'border-ink text-ink' : 'border-accent font-medium text-accent-ink')
          : `border-transparent ${vertical ? 'text-ink-2 hover:bg-sel/50' : 'text-faint'} hover:text-ink`}`}
      onclick={() => onSelect(t.id)}
      onkeydown={(e) => onKey(e, i)}>{t.label}{#if t.count !== undefined}<span class={pill ? (t.alert && t.count > 0 ? 'num rounded-full bg-orange/20 px-1.5 text-xs font-medium text-orange' : 'num text-xs text-faint') : 'num ml-1.5 font-normal text-faint'}>{t.count}</span>{/if}</button
    >
  {/each}
</div>
