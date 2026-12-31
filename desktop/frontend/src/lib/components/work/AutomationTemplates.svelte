<script lang="ts">
  import type { AutomationTemplate } from "$lib/work";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { choose, plans=false, full=false }: {
    choose:(kind:AutomationTemplate)=>void;
    plans?:boolean;
    full?:boolean;
  } = $props();

  const templates = [
    {id:"schedule", icon:"clock", label:"On a schedule", hint:"Check progress and flag delivery risks."},
    {id:"ci", icon:"git-pull-request", label:"When CI fails", hint:"Group failures on tracked pull requests."},
    {id:"linear", icon:"inbox", label:"When an issue arrives", hint:"Plan new Linear issues routed here."},
    {id:"competitors", icon:"globe", label:"Watch competitors", hint:"Discover new competitors and compare changes."},
    {id:"updates", icon:"refresh-cw", label:"Track releases", hint:"Find upgrades and breaking changes."},
    {id:"security", icon:"shield-check", label:"Review dependency alerts", hint:"Prioritize reported CVEs and fixes."},
  ] as const;
</script>

<section class="@container min-w-0" aria-label="Automation templates">
  <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
    <h2 class="font-semibold">Start with a template</h2>
    {#if !full}
      <Button variant="secondary" onclick={()=>choose("custom")}><Icon name="plus" size={14}/>Start from scratch</Button>
    {/if}
  </div>
  <div class="grid gap-3 @min-[430px]:grid-cols-2 @min-[760px]:grid-cols-3">
    {#each templates as item}
      {#if item.id==="linear" ? !plans : !full}
        <Button block variant="bare" class="h-auto! min-w-0 flex-col items-start! gap-1! rounded-lg! border border-edge bg-panel p-4! text-left whitespace-normal! enabled:hover:border-accent enabled:hover:bg-sel"
          onclick={()=>choose(item.id)}>
          <Icon name={item.icon} size={19} class="mb-2 text-accent-ink"/>
          <span class="font-medium">{item.label}</span>
          <span class="text-sm text-ink-2">{item.hint}</span>
        </Button>
      {/if}
    {/each}
  </div>
  {#if full}<p class="mt-3 text-sm text-ink-2">Remove a report to add another one.</p>{/if}
</section>
