<script module lang="ts">
  import type { QuotaInfo } from "@bindings/internal/protocol";
  import { windowPace } from "$lib/usage";

  const rank = { ok: 0, warn: 1, bad: 2 } as const;
  export const tightest = (q: QuotaInfo) => (q.windows ?? [])
    .map((w) => ({ w, tone: windowPace(w).tone }))
    .sort((a, b) => rank[b.tone] - rank[a.tone] || b.w.usedPercent - a.w.usedPercent)[0];
  /** The limits worth room when there is little of it: those at warn or worse. */
  export const pressing = (quotas: QuotaInfo[]) => quotas.filter((q) => (tightest(q)?.tone ?? "ok") !== "ok");
  export const BUDGET_WARN = 80;
</script>

<script lang="ts">
  // The top bar's subscription limits: each agent's name and how much of its TIGHTEST window is
  // used, plus the day's share of the budget, all in one grammar. The hover card (SpendCard) has
  // every window, its reset and its pace. Grey while the pace holds, so a coloured number means
  // that limit runs out before its reset (windowPace).
  import { AGENT_NAMES, windowName } from "$lib/usage";

  let { quotas, budget = -1 }: { quotas: QuotaInfo[]; /** Percent of the daily budget; -1 without one. */ budget?: number } = $props();
  const ink = { ok: "text-ink-2", warn: "text-warn", bad: "text-bad" } as const;
</script>

<span class="inline-flex items-center gap-3">
  {#each quotas as q (q.agent)}
    {@const name = AGENT_NAMES[q.agent] ?? q.agent}
    {@const top = tightest(q)}
    <span class="inline-flex items-center gap-1 text-faint">
      <span>{name}</span>
      {#if !top}
        <span>unavailable</span>
      {:else}
        <span
          class="num {ink[top.tone]}"
          role="meter"
          aria-label="{name} {windowName(top.w.label)} limit{q.stale ? ' (stale)' : ''}"
          aria-valuemin="0"
          aria-valuemax="100"
          aria-valuenow={Math.round(top.w.usedPercent)}
          aria-valuetext="{Math.round(top.w.usedPercent)}% used">{Math.round(top.w.usedPercent)}%</span
        >
        {#if q.stale}<span>stale</span>{/if}
      {/if}
    </span>
  {/each}
  {#if budget >= 0}
    <span class="inline-flex items-center gap-1 text-faint">
      <span>Budget</span> <span role="meter" aria-label="Daily budget" aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.min(100, budget)} aria-valuetext="{budget}% used" class="num {budget >= 100 ? ink.bad : budget >= BUDGET_WARN ? ink.warn : ink.ok}">{budget}%</span>
    </span>
  {/if}
</span>
