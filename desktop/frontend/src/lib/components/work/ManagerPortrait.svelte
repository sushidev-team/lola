<script lang="ts" module>
  import { getContext, setContext } from "svelte";
  import { SvelteMap } from "svelte/reactivity";
  import type { WorkManager } from "$lib/work";
  import type { IconName } from "$lib/icons";

  const listKey = Symbol("manager portraits");
  type PortraitList = {
    owners: SvelteMap<string,string>;
    source: (id:string) => string | null | undefined;
  };

  // Limit live animation, never identity. One visible row per manager draws
  // the still SVG for all its repeats. Reassign it when that row is filtered
  // out. Keep references local to the list so no other pane has to stay open.
  export function sharePortraits() {
    const owners = new SvelteMap<string,string>();
    const sources = $derived.by(() => {
      const live = new Set<string>();
      const stills = new Map<string,string>();
      const rows = new Map<string,string | null>();
      for (const [id,owner] of owners) {
        if (live.size < 4 && !live.has(owner)) {
          live.add(owner);
          rows.set(id,null);
        } else {
          if (!stills.has(owner)) stills.set(owner,id);
          rows.set(id,stills.get(owner)!);
        }
      }
      return rows;
    });
    setContext<PortraitList>(listKey,{ owners, source:id => sources.get(id) });
  }
</script>

<script lang="ts">
  import LolaSprite from "./LolaSprite.svelte";
  import Icon from "../Icon.svelte";

  let { manager, size = 32, fallback = "user", tone = "text-faint" }: {
    manager?: WorkManager;
    size?: number;
    fallback?: IconName;
    tone?: string;
  } = $props();
  const list = getContext<PortraitList | undefined>(listKey);
  const id = $props.id();
  const owner = $derived(manager?.id);
  $effect(() => {
    if (!list || !owner) return;
    list.owners.set(id,owner);
    return () => { list.owners.delete(id); };
  });
  const source = $derived(list ? list.source(id) : null);
</script>

<span class="inline-grid shrink-0 place-items-center" aria-hidden="true" data-portrait={owner}
  class:paused={source && manager?.paused} style:width={size+"px"} style:height={size+"px"}>
  {#if !manager}
    <Icon name={fallback} class={tone}/>
  {:else if source === null || source === id}
    <LolaSprite manager={source === null ? manager : undefined} source={manager} stillId={source ?? undefined}
      name={manager.name} instructions={manager.instructions} avatar={manager.avatar} {size}/>
  {:else if source}
    <svg width={size} height={size}><use href={"#"+source} width="100%" height="100%"/></svg>
  {/if}
</span>

<style>
  .paused { opacity:.65; filter:saturate(.6); }
</style>
