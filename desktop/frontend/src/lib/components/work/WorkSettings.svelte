<script lang="ts">
  import { onMount } from "svelte";
  import { store } from "$lib/store.svelte";
  import { managerAllows, scopeOf, work } from "$lib/work.svelte";
  import { ruleAction, ruleFilter } from "./ticketRules";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import ManagerPortrait, { sharePortraits } from "./ManagerPortrait.svelte";

  let { project, onOpen }:{project?:string; onOpen:(manager:string,project?:string,rule?:string)=>void}=$props();
  const repo=$derived(project && store.projects.find(p=>p.name===project));
  const supportsRules=$derived(!repo || repo.kind!=="stack" && !repo.stack);
  const managers=$derived(work.data.managers.filter(m=>!project || managerAllows(m,repo || {name:project})));
  const workspace=$derived(work.data.managers.find(m=>m.id==="lola"));
  sharePortraits();
  // Work is not always mounted behind settings. Refresh even if an old
  // snapshot is available, so permission changes are visible here.
  onMount(()=>{ if (!work.saving) void work.refresh(); });
</script>

<section class="@container grid min-w-0 gap-3" aria-label="Work managers">
  <div class="grid gap-1">
    <h3 class="font-semibold">Managers</h3>
    <p class="text-sm text-ink-2">{supportsRules ? "Choose a manager to set rules for its To do tickets." : "These managers have access to this project. Ticket rules require a standalone repository."}</p>
  </div>
  {#if work.readError}
    <div role="status" class="flex flex-wrap items-center gap-2 text-sm text-orange">
      Can’t reach Work. <Button variant="secondary" size="sm" onclick={()=>void work.refresh()}>Retry</Button>
    </div>
  {:else if !work.loaded}
    <p role="status" class="text-sm text-faint">Loading managers…</p>
  {:else}
    {#if managers.length}
      <ul class="grid min-w-0 divide-y divide-edge overflow-hidden rounded-xl border border-edge">
        {#each managers as m (m.id)}
          {@const rules = m.ticketRules?.filter(r=>!project || r.destination.repository===project) ?? []}
          {@const active = rules.filter(r=>r.enabled)}
          {@const count = active.length}
          {@const merges = rules.some(r=>r.enabled && r.mode==="merge")}
          <li class="min-w-0">
            <Button block variant="bare" class="h-auto! w-full min-w-0 gap-3! rounded-none! p-3! text-left enabled:hover:bg-sel"
              aria-label={(supportsRules ? "Ticket rules for " : "Manager settings for ")+m.name} onclick={()=>onOpen(m.id,project)}>
              <ManagerPortrait manager={m} size={36}/>
              <span class="grid min-w-0 flex-1 items-center gap-x-3 gap-y-1 @min-[380px]:grid-cols-[minmax(0,1fr)_auto]">
                <span class="grid min-w-0 gap-0.5">
                  <span class="truncate font-medium">{m.name}</span>
                  <span class="truncate text-sm text-faint">{scopeOf(m)}</span>
                </span>
                {#if supportsRules || m.paused}
                  <span class="flex min-w-0 items-center gap-2 text-sm {m.paused || !count ? 'text-faint' : 'text-ink-2'}">
                    {#if m.paused}Paused
                    {:else if count}
                      {#if merges && count>3}<Icon name="git-merge" size={14} class="text-orange"/>Auto-merge · {/if}
                      {count} {count===1 ? "active rule" : "active rules"}
                    {:else if rules.length}Rules off
                    {:else}<span class="text-accent-ink">Set up rules</span>{/if}
                  </span>
                {/if}
              </span>
              <Icon name="chevron-right" size={15} class="text-faint"/>
            </Button>
            {#if supportsRules && !m.paused && count}
              <div class="mx-3 grid min-w-0 gap-1 border-t border-edge/60 py-1.5">
                {#each active.slice(0,3) as rule (rule.id)}
                  {@const action = ruleAction(rule.mode)}
                  {@const repoName=store.displayNameFor(rule.destination.repository)}
                  <Button variant="bare" block class="h-auto! min-w-0 gap-2! px-2! py-1.5! text-left text-sm! text-ink-2! enabled:hover:bg-sel"
                    aria-label={"Edit rule for "+m.name+" · "+repoName+" · "+ruleFilter(rule)} onclick={()=>onOpen(m.id,project,rule.id)}>
                    <Icon name={action.icon} size={14} class={rule.mode==="merge" ? "text-orange" : "text-accent-ink"}/>
                    <span class="grid min-w-0 flex-1 items-center gap-x-3 gap-y-1 @min-[400px]:grid-cols-[minmax(0,1fr)_auto]">
                      <span class="truncate">{!project ? repoName+" · " : ""}{ruleFilter(rule)}</span>
                      <span class="text-faint">{action.title}</span>
                    </span>
                    <Icon name="chevron-right" size={12} class="text-faint"/>
                  </Button>
                {/each}
                {#if count>3}
                  <Button variant="accent" size="sm" class="justify-self-start" onclick={()=>onOpen(m.id,project)}>View all {count} rules</Button>
                {/if}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if workspace}
      <p class="text-sm text-ink-2">No manager has access yet. Select this project in Lola’s settings.</p>
    {/if}
    {#if !workspace || !managers.length}
      <div>
        <Button variant="secondary" onclick={()=>onOpen(workspace?.id ?? "",project)}>
          <Icon name={workspace ? "settings" : "plus"} size={14}/>{workspace ? "Edit Lola’s access" : "Set up Lola"}
        </Button>
      </div>
    {/if}
  {/if}
</section>
