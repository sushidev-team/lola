<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import Checkbox from "../Checkbox.svelte";
  import Button from "../Button.svelte";
  let { label, selected = $bindable<string[]>([]), allowed }: { label: string; selected: string[]; allowed?: string[] } = $props();
  let query = $state("");
  const names = $derived(store.projects.filter(p => !allowed || allowed.includes(p.name)).map(p => p.name));
  const options = $derived([...new Set([...selected, ...names])].filter(name => [name, store.displayNameFor(name)].join(" ").toLowerCase().includes(query.toLowerCase())));
</script>
<fieldset>
  <legend class="mb-1.5">{label} · {selected.length}</legend>
  {#if names.length > 8}<input type="search" placeholder="Filter projects" aria-label="Filter projects" bind:value={query} />{/if}
  <div class="grid max-h-[206px] gap-x-1 overflow-y-auto rounded-lg border border-edge p-1 [grid-template-columns:repeat(auto-fit,minmax(min(100%,165px),1fr))]">
    {#each options as id (id)}
      <label class="flex min-w-0 items-center gap-2 min-h-8 rounded-md px-1.5 py-1 hover:bg-sel">
        <Checkbox checked={selected.includes(id)} onchange={() => selected = selected.includes(id) ? selected.filter(n => n !== id) : [...selected, id]} />
        <span class="truncate">{store.displayNameFor(id)}</span>
        {#if !names.includes(id)}
          <span class="text-sm text-orange">Unavailable</span>
        {:else if store.projectByName(id)?.kind === "stack"}
          <span class="text-sm text-faint">Stack</span>
        {/if}
      </label>
    {:else}
      <p class="px-1.5 py-2 text-faint">{query ? "No matches" : "No available projects"}</p>
      {#if !store.projects.length}<Button variant="accent" onclick={() => nav.openOverlay("project")}>Add project</Button>{/if}
    {/each}
  </div>
</fieldset>
