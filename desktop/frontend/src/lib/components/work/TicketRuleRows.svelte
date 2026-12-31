<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { ruleAction, ruleFilter, type RuleDraft } from "./ticketRules";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { rules, paused, edit, issue }: {
    rules:RuleDraft[]; paused?:boolean; edit:(rule:RuleDraft)=>void; issue?:(rule:RuleDraft)=>string;
  }=$props();
</script>

<ul aria-label="Ticket rules" class="@container min-w-0 divide-y divide-edge rounded-xl border border-edge">
  {#each rules as r (r.id)}
    {@const action=ruleAction(r.mode)}
    {@const project=store.displayNameFor(r.repository) || r.repository || "Choose project"}
    {@const invalid=issue?.(r)}
    <li class="min-w-0 p-1.5">
      <Button block variant="bare" class="h-auto! w-full min-w-0 gap-3! px-2.5! py-2! text-left enabled:hover:bg-sel"
        aria-label={"Edit ticket rule · "+project+" · "+ruleFilter(r)} onclick={()=>edit(r)}>
        <Icon name={action.icon} size={17} class={r.enabled && !paused ? "text-accent-ink" : "text-faint"}/>
        <span class="grid min-w-0 flex-1 items-center gap-x-3 gap-y-1 @min-[560px]:grid-cols-[minmax(0,1fr)_auto]">
          <span class="grid min-w-0 gap-1">
            <span class="truncate font-medium">{project}</span>
            <span class="flex min-w-0 items-center gap-1.5 text-sm text-ink-2">
              <Icon name="tag" size={13} class="shrink-0 text-faint"/><span class="truncate">{ruleFilter(r)}</span>
            </span>
          </span>
          <span class="text-sm text-ink-2">{action.title}</span>
        </span>
        <span class="flex items-center justify-end gap-1.5 text-sm @min-[560px]:w-24 {invalid ? 'text-orange' : !paused && r.enabled ? 'text-good' : 'text-faint'}">
          {invalid ? "Incomplete" : !r.enabled ? "Off" : paused ? "Paused" : "Active"}
        </span>
        <Icon name="chevron-right" size={14} class="text-faint"/>
      </Button>
    </li>
  {/each}
</ul>
