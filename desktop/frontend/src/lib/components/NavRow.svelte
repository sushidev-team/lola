<script lang="ts">
  import GlyphIcon from "$lib/components/GlyphIcon.svelte";
  import type { Snippet } from "svelte";

  // The single definition of sidebar row density, so the triage rows and the
  // project rows cannot drift apart. 28px tall (h-7) against 13px type — the
  // generous-row / small-type ratio the Linear sidebar gets its calm from.
  //
  // Active state is `bg-sel` + weight 500 and NOTHING else: no accent bar, no
  // accent text, no larger size. Hierarchy spends at most two of
  // size / weight / colour on one row (see the type map's rule 5).
  //
  // Structure note: the row is a <div> wrapper around a real <button>, not a
  // button carrying the whole row, because the trailing actions are themselves
  // buttons and a nested button is invalid HTML (and unfocusable in WebKit).
  // The wrapper owns the background so hover/active still cover the actions.
  let {
    label,
    labelContent,
    count,
    glyph = "",
    glyphCls = "",
    icon,
    active = false,
    expanded,
    ontoggle,
    dim = false,
    title,
    onclick,
    onkeydown,
    badges,
    actions,
  }: {
    label: string;
    /** Optional rich label. */
    labelContent?: Snippet;
    /** Rendered even when 0 — a nav whose counts appear and vanish is jumpy. */
    count?: number;
    /** ≤1-char leading glyph. The slot is always reserved so labels line up. */
    glyph?: string;
    glyphCls?: string;
    /** Drawn icon in the same leading column, replacing the text glyph. */
    icon?: Snippet;
    active?: boolean;
    expanded?: boolean;
    ontoggle?: () => void;
    /** Quieten the label (a project whose polls are off), never the whole row. */
    dim?: boolean;
    title?: string;
    onclick: (event: MouseEvent) => void;
    /** Optional key handling ON THE ROW's own control (the sidebar's alt+arrow
     *  reorder). Left undefined by every other caller. */
    onkeydown?: (e: KeyboardEvent) => void;
    /** Always-visible trailing content (counts/badges that must not hide). */
    badges?: Snippet;
    /** Trailing controls revealed on row hover / keyboard focus. */
    actions?: Snippet;
  } = $props();

  // Built as a string rather than `class:` directives: `hover:bg-sel/60` is not
  // a legal class-directive name, and Tailwind's scanner sees the literal here.
  //
  // Active is band + weight + foreground. `sel` on
  // `canvas` measures 1.40:1 on mocha and only 1.27:1 on latte, so on the light
  // flavor the band is very nearly invisible and a 400→500 weight step on 13px
  // text was carrying the entire selected state on its own. The `text-ink` /
  // `text-ink-2` split is the one signal that survives both flavors.
  const rowCls = $derived(
    "sidebar-nav-row group/row relative flex h-7 w-full items-center rounded-md " +
      (active ? "bg-sel text-ink" : "text-ink-2 hover:bg-sel/50 hover:text-ink"),
  );
</script>

<div class={rowCls} {title}>
  {#if ontoggle}
    <button
      class="flex h-full shrink-0 cursor-pointer items-center rounded-md pl-2 pr-1 {glyphCls}"
      aria-label={`${expanded ? "Collapse" : "Expand"} ${label}`}
      title={expanded ? "Collapse stack" : "Expand stack"}
      aria-expanded={expanded}
      data-drag-ignore
      onclick={ontoggle}
    >
      {@render icon?.()}
    </button>
  {/if}
  <button
    class="flex h-full min-w-0 grow cursor-pointer items-center gap-2 rounded-md pr-2 text-left {ontoggle ? 'pl-1' : 'pl-2'}"
    aria-current={active ? "true" : undefined}
    {onclick}
    {onkeydown}
  >
    {#if !ontoggle}
      <span class="flex w-3.5 shrink-0 items-center justify-center text-sm {glyphCls}" aria-hidden="true">
        {#if icon}{@render icon()}{:else}<GlyphIcon {glyph} />{/if}
      </span>
    {/if}
    <span class="truncate" class:font-medium={active} class:text-faint={dim && !active}>{#if labelContent}{@render labelContent()}{:else}{label}{/if}</span>
    {#if count !== undefined}
      <span class="num ml-auto shrink-0 text-sm text-faint">{count}</span>
    {/if}
  </button>
  {#if badges || actions}
    <!-- Badges keep their place at the right edge. The actions float over the label's trailing end,
         just left of them (right-full), so they never cover a badge or reserve space. -->
    <span class="relative flex shrink-0 items-center gap-1 pr-2">
      {#if actions}
        <span
          class="pointer-events-none absolute inset-y-0 right-full flex items-center rounded-md bg-sel pr-1 pl-1 opacity-0 group-hover/row:pointer-events-auto group-hover/row:opacity-100 focus-within:pointer-events-auto focus-within:opacity-100"
          >{@render actions()}</span
        >
      {/if}
      {#if badges}{@render badges()}{/if}
    </span>
  {/if}
</div>

<style>
  .sidebar-nav-row { transition:background-color 120ms ease-out,color 120ms ease-out; }
  @media (prefers-reduced-motion:reduce) { .sidebar-nav-row { transition:none; } }
</style>
