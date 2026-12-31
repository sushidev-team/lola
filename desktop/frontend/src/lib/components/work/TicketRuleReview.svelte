<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { agentName } from "$lib/ssh";
  import type { WorkTicket } from "$lib/work";
  import Icon from "../Icon.svelte";
  import { ruleAction, ruleFilter, serializeRule, type RuleDraft } from "./ticketRules";
  let { rules, matches, dailyRuns, workerCap, paused }: {
    rules:RuleDraft[]; matches:{ticket:WorkTicket;rule:RuleDraft}[]; dailyRuns:number; workerCap:number; paused?:boolean;
  }=$props();
</script>

<section aria-label="Review ticket rules" class="grid min-w-0 gap-4 text-ink [overflow-wrap:anywhere]">
  <div class="grid gap-1">
    <p class="font-medium">{matches.length} matching {matches.length===1 ? "ticket" : "tickets"}{#if paused} · Manager paused{/if}</p>
    <p class="text-sm text-ink-2">{paused ? "When resumed, current and future matches" : "Current and future matches"} start without review, subject to your limits. Workers use project permissions and may incur charges.</p>
  </div>
  <ul class="grid min-w-0 divide-y divide-edge rounded-lg border border-edge">
    {#each rules as r (r.id)}
      {@const action=ruleAction(r.mode)}
      {@const current=matches.filter(item=>item.rule.id===r.id)}
      <li class="grid min-w-0 gap-2 p-3">
        <div class="flex items-start gap-2 font-semibold {r.mode==='merge' ? 'text-orange' : 'text-accent-ink'}">
          <Icon name={action.icon} size={16}/>{action.title}
        </div>
        <div class="grid min-w-0 gap-1">
          <p class="font-medium">{store.displayNameFor(r.repository)} · {ruleFilter(r)}</p>
          <p class="text-sm text-ink-2">{[r.worker?.repo,r.destination?.branch,agentName(r.destination?.agent || ""),r.worker?.sandboxed ? "Docker" : "Host"].filter(Boolean).join(" · ")}</p>
        </div>
        {#if r.mode==="merge"}
          <p class="text-sm text-ink-2">Only edits to these files can merge after CI and required reviews.</p>
          <div class="flex flex-wrap gap-1.5">
            {#each serializeRule(r).files ?? [] as file}<code class="min-w-0 rounded bg-sel px-1.5 py-0.5 text-sm">{file}</code>{/each}
          </div>
        {/if}
        {#if current.length}
          <ul class="grid gap-1 border-t border-edge pt-2 text-sm text-ink-2">
            {#each current as {ticket}}<li class="flex gap-2"><span class="shrink-0 font-mono text-faint">{ticket.id}</span>{ticket.title}</li>{/each}
          </ul>
        {/if}
      </li>
    {/each}
  </ul>
  <p class="flex items-center gap-2 text-sm text-ink-2">
    <Icon name="activity" size={15}/>{dailyRuns} {dailyRuns===1 ? "run" : "runs"} per day · {workerCap} {workerCap===1 ? "worker" : "workers"} at a time · Shared with automations
  </p>
</section>
