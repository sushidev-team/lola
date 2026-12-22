<script lang="ts">
  // The filter box above a full-page list. `/` jumps to it, ArrowDown leaves it for the rows,
  // Escape clears it first and leaves the view on the next press.
  import Icon from "./Icon.svelte";
  import Button from "./Button.svelte";
  import { nav } from "$lib/nav.svelte";

  let {
    value = $bindable(""),
    label,
    placeholder,
    ondown,
    onenter,
    onleave,
  }: {
    value?: string;
    label: string;
    placeholder: string;
    ondown?: () => void;
    onenter?: () => void;
    /** Escape in an empty field. */
    onleave?: () => void;
  } = $props();
  let field = $state<HTMLInputElement>();

  function key(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === "ArrowDown") ondown?.();
    else if (e.key === "Enter") onenter?.();
    else if (e.key === "Escape") {
      if (value) value = "";
      else if (onleave) onleave();
      else return;
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }

  function slash(e: KeyboardEvent) {
    if (e.key !== "/" || e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || nav.overlay) return;
    if ((e.target as HTMLElement | null)?.closest?.('input,textarea,select,[contenteditable="true"],[role="dialog"]')) return;
    e.preventDefault();
    field?.focus();
  }
</script>

<svelte:window onkeydown={slash} />

<div class="relative w-full max-w-80 min-w-40">
  <Icon name="search" size={14} class="pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2 text-faint" />
  <input
    bind:this={field}
    bind:value
    class="h-8 w-full rounded border border-edge bg-canvas pr-8! pl-8! text-ink outline-none"
    type="text"
    spellcheck="false"
    autocomplete="off"
    aria-label={label}
    {placeholder}
    onkeydown={key}
  />
  {#if value}
    <Button icon size="xs" class="absolute! top-1 right-1" aria-label="Clear filter" title="Clear filter (Esc)" onclick={() => { value = ""; field?.focus(); }}><Icon name="x" size={14} /></Button>
  {/if}
</div>
