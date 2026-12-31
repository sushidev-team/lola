<script lang="ts">
  import Icon from "../Icon.svelte";
  import { phase } from "$lib/work.svelte";
  import type { WorkTicket } from "$lib/work";

  let { state, waiting=false, chip=false, picker=false, iconOnly=false }: {
    state:WorkTicket["state"]; waiting?:boolean; chip?:boolean; picker?:boolean; iconOnly?:boolean;
  } = $props();

  const label=$derived(waiting ? "Needs you" : phase(state));
</script>

<span class="status" data-state={waiting ? "blocked" : state} class:chip={(chip || picker) && !iconOnly} class:picker>
  <svg viewBox="0 0 16 16" width="15" height="15" fill="none" aria-hidden="true">
    {#if waiting || state==="blocked" || state==="failed"}
      <circle cx="8" cy="8" r="7" fill="currentColor"/>
      {#if state==="failed" && !waiting}
        <path d="M8 4.5v4M8 11.25v.1" stroke="white" stroke-width="1.7" stroke-linecap="round"/>
      {:else}
        <path d="M5 8h6" stroke="white" stroke-width="1.7" stroke-linecap="round"/>
      {/if}
    {:else if state==="done" || state==="cancelled"}
      <circle cx="8" cy="8" r="7" fill="currentColor"/>
      <path d={state==="done" ? "m4.7 8.2 2.1 2.1 4.5-4.6" : "m5.8 5.8 4.4 4.4m0-4.4-4.4 4.4"}
        stroke="white" stroke-width="1.55" stroke-linecap="round" stroke-linejoin="round"/>
    {:else}
      <circle cx="8" cy="8" r="6" stroke="currentColor" stroke-width="2" stroke-dasharray={state==="ready" ? "4.5 1.78" : undefined}/>
      {#if state==="running" || state==="review"}
        <path d={state==="running" ? "M8 8V4a4 4 0 0 1 4 4Z" : "M8 8V4a4 4 0 0 1 0 8Z"} fill="currentColor"/>
      {/if}
    {/if}
  </svg>
  <span class:sr-only={iconOnly}>{label}</span>
  {#if picker}<Icon name="chevron-down" size={13} class="ml-0.5 text-faint"/>{/if}
</span>

<style>
  .status {
    --tone:#a1a7b3;
    display:inline-flex; align-items:center; gap:6px; white-space:nowrap; vertical-align:middle;
  }
  .status[data-state="running"] { --tone:#f2c94c; }
  .status[data-state="review"] { --tone:#f2994a; }
  .status[data-state="done"] { --tone:#5e6ad2; }
  .status[data-state="cancelled"] { --tone:#8a8f98; }
  .status[data-state="blocked"], .status[data-state="failed"] { --tone:#e5484d; }
  .status[data-state="ready"] { --tone:#8a8f98; }
  svg { color:var(--tone); flex:none; }
  .chip {
    border-radius:6px; padding:3px 7px;
    background:color-mix(in srgb,var(--tone) 12%,transparent);
    color:var(--color-ink); line-height:18px;
  }
  .picker { padding:4px 7px 4px 6px; }
  .picker > svg { width:18px; }
  :global(button[data-property="status"]:enabled:is(:hover,:focus-visible,[aria-expanded="true"])) .chip {
    background:color-mix(in srgb,var(--tone) 23%,transparent);
  }
</style>
