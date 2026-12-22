<script lang="ts" generics="T">
  // The rows of a full-page list (projects, tickets, pull requests): one column template for the
  // head, the rows and the loading rows, one focusable row at a time, arrows to move, Enter or a
  // click to pick. A click on a control inside a row stays with that control.
  import type { Snippet } from "svelte";
  import { onMount } from "svelte";
  import { nav } from "$lib/nav.svelte";

  let {
    items,
    key,
    label,
    cols,
    onpick,
    head,
    row,
    ghost,
    loading = false,
    group,
    tall = false,
    dim,
  }: {
    items: T[];
    key: (item: T) => string;
    label: string;
    /** A literal grid-cols-* class, container variants included. */
    cols: string;
    onpick: (item: T) => void;
    head: Snippet;
    row: Snippet<[T]>;
    /** One loading row's cells. */
    ghost: Snippet<[number]>;
    loading?: boolean;
    /** Heading shown above the first row of each run of equal names. */
    group?: (item: T) => string;
    /** Two text lines per row. */
    tall?: boolean;
    dim?: (item: T) => boolean;
  } = $props();

  let root = $state<HTMLDivElement>();
  let active = $state("");
  const keys = $derived(items.map(key));
  const current = $derived(keys.includes(active) ? active : (keys[0] ?? ""));
  const height = $derived(tall ? "min-h-14 py-2" : "min-h-11 py-1.5");
  const counts = $derived.by(() => {
    const n: Record<string, number> = {};
    if (group) for (const it of items) n[group(it)] = (n[group(it)] ?? 0) + 1;
    return n;
  });

  function focusAt(i: number) {
    const rows = root?.querySelectorAll<HTMLElement>("[data-pick-row]");
    if (!rows?.length) return;
    const el = rows[Math.max(0, Math.min(rows.length - 1, i))];
    el.focus();
    el.scrollIntoView?.({ block: "nearest" });
  }
  export function focusFirst() {
    focusAt(0);
  }

  // The session view stays mounted under a full page, so its composer can still hold the focus
  // and would swallow the arrow keys. Focus inside this page (its filter) is left alone.
  onMount(() => {
    const el = document.activeElement;
    const page = root?.parentElement?.parentElement;
    if (el instanceof HTMLElement && page && root?.closest("main")?.contains(el) && !page.contains(el)) el.blur();
  });

  function rowKey(e: KeyboardEvent, item: T, i: number) {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    const own = e.target === e.currentTarget;
    if (own && (e.key === "Enter" || e.key === " ")) onpick(item);
    else if (e.key === "ArrowDown") focusAt(i + 1);
    else if (e.key === "ArrowUp") focusAt(i - 1);
    else if (e.key === "Home") focusAt(0);
    else if (e.key === "End") focusAt(items.length - 1);
    else return;
    e.preventDefault();
  }

  function fromPage(e: KeyboardEvent) {
    if (e.defaultPrevented || e.target !== document.body || nav.overlay) return;
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    focusAt(Math.max(0, keys.indexOf(current)));
  }
</script>

<svelte:window onkeydown={fromPage} />

<div bind:this={root} role="grid" aria-label={label} aria-busy={loading}>
  <div role="row" class="label sticky top-0 z-10 grid h-8 items-center gap-x-4 border-b border-edge bg-canvas px-3 text-faint {cols}">
    {@render head()}
  </div>
  {#if loading}
    {#each { length: 6 } as _, i (i)}
      <div aria-hidden="true" class="grid items-center gap-x-4 border-b border-edge/40 px-3 {height} {cols}">{@render ghost(i)}</div>
    {/each}
  {:else}
    {#each items as item, i (key(item))}
      {@const k = keys[i]}
      {@const g = group?.(item)}
      {#if g && (i === 0 || group?.(items[i - 1]) !== g)}
        <div role="row" class="px-3 pt-6 pb-2 first-of-type:pt-4"><span role="gridcell" class="font-medium text-ink-2">{g} <span class="num ml-1 font-normal text-faint">{counts[g]}</span></span></div>
      {/if}
      <!-- svelte-ignore a11y_interactive_supports_focus -->
      <div
        role="row"
        data-pick-row={k}
        tabindex={k === current ? 0 : -1}
        class="group/row grid cursor-pointer items-center gap-x-4 gap-y-0.5 border-b border-edge/40 px-3 transition-colors duration-100 hover:bg-sel/50 focus-visible:bg-sel focus-visible:-outline-offset-2! {height} {cols} {dim?.(item) ? 'text-faint' : 'text-ink'}"
        onfocusin={() => (active = k)}
        onclick={(e) => { if (!(e.target as HTMLElement).closest("button,a,select,label")) onpick(item); }}
        onkeydown={(e) => rowKey(e, item, i)}
      >
        {@render row(item)}
      </div>
    {/each}
  {/if}
</div>
