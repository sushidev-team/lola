<script lang="ts">
  import type { WorkManager } from "$lib/work";
  import ManagerPortrait from "./ManagerPortrait.svelte";
  import Icon from "../Icon.svelte";

  let { manager, size=24 }: {manager?:WorkManager; size?:number} = $props();
</script>

<span class="assignee" aria-hidden="true" style:width={size+"px"} style:height={size+"px"}>
  {#if manager}
    <span class="portrait"><ManagerPortrait {manager} size={Math.round(size*1.76)}/></span>
  {:else}
    <Icon name="user" class="text-faint" size={size*.62}/>
  {/if}
</span>

<style>
  .assignee {
    position:relative; flex:none; display:inline-grid; place-items:center; vertical-align:middle;
    overflow:hidden; border-radius:50%; background:var(--color-sel);
    box-shadow:inset 0 0 0 1px color-mix(in srgb,var(--color-ink) 12%,transparent);
  }
  .portrait { position:absolute; top:-11%; left:50%; transform:translateX(-52%); display:flex; }
</style>
