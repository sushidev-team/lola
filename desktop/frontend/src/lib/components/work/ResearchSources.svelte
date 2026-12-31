<script lang="ts">
  import type { Finding } from "$lib/work";
  import { store } from "$lib/store.svelte";
  import Chevron from "../Chevron.svelte";
  import Icon from "../Icon.svelte";
  import { linkHost } from "./workAnswers";

  let { findings, expanded=false }:{findings:Finding[];expanded?:boolean}=$props();
  const fresh=$derived(new Set(findings.filter(f=>f.new).map(f=>f.name.toLowerCase())).size);
</script>

<details open={expanded} class="mt-3 min-w-0">
  <summary class="cursor-pointer text-sm font-medium text-ink-2">
    <Chevron class="disclosure-chevron"/>{findings.length} {findings.length===1 ? "source" : "sources"}
    {#if fresh}<span class="ml-2 text-accent-ink">{fresh} newly discovered</span>{/if}
  </summary>
  <ol class="mt-1 grid min-w-0 divide-y divide-edge [overflow-wrap:anywhere]">
    {#each findings as f,i}
      {@const host=linkHost(f.url)}
      <li class="flex min-w-0 items-baseline gap-2 py-2">
        <span class="num w-5 shrink-0 text-right text-sm text-faint">{i+1}</span>
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-baseline gap-x-2">
            <span class="select-text font-medium">{f.name}</span>
            {#if f.new}<span class="text-sm text-accent-ink">New</span>{/if}
            {#if host}
              <a class="ml-auto inline-flex items-center gap-1 text-sm text-info hover:underline" href={f.url} title={f.url}
                aria-label={"Open "+f.name+" on "+host} onclick={e=>{e.preventDefault();e.stopPropagation();void store.openURL(f.url);}}>
                {host}<Icon name="external-link" size={12}/>
              </a>
            {/if}
          </div>
          <p class="mt-0.5 select-text whitespace-pre-wrap text-ink-2">{f.details}</p>
        </div>
      </li>
    {/each}
  </ol>
</details>
