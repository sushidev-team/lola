<script lang="ts">
  import type { QuotaInfo } from "@bindings/internal/protocol";
  import { agoPhrase } from "$lib/time";
  import { AGENT_NAMES, paceNote, untilShort, windowName, windowPace } from "$lib/usage";

  // Account windows are read-only and never determine a particular worker's cost.
  let { quotas }: { quotas: QuotaInfo[] } = $props();
  const fill = { ok: "bg-accent", warn: "bg-warn", bad: "bg-bad" } as const;
  const ink = { ok: "text-faint", warn: "text-warn", bad: "text-bad" } as const;
  const fresh = (iso: string) => {
    const a = agoPhrase(iso);
    return a ? `updated ${a}` : "";
  };
</script>

{#each quotas as q (q.agent)}
  <div class="flex min-w-0 flex-col gap-2 [overflow-wrap:anywhere]">
    <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
      <span class="font-medium text-ink">
        {AGENT_NAMES[q.agent] ?? q.agent}
        {#if q.plan}<span class="ml-1 rounded bg-sel px-1.5 py-px text-sm font-normal text-faint">{q.plan}</span>{/if}
      </span>
      <span class="text-sm text-faint">{q.stale && q.windows?.length ? 'stale · ' : ''}{fresh(q.at)}</span>
    </div>
    {#if !q.windows?.length}<p class="text-sm text-faint">Usage unavailable</p>{/if}
    {#if q.detail}<p class="text-sm text-faint">{q.detail}</p>{/if}
    {#each q.windows ?? [] as w (w.label)}
      {@const p = windowPace(w)}
      <div class="flex flex-col gap-1">
        <div class="flex items-baseline justify-between">
          <span class="text-ink">{windowName(w.label)}</span>
          <span><span class="num font-medium text-ink">{Math.round(w.usedPercent)}%</span><span class="ml-1 text-sm text-faint">used</span></span>
        </div>
        <div class="relative h-1.5 rounded-full bg-sel">
          <div class="h-full rounded-full {fill[p.tone]}" style="width: {Math.min(100, Math.max(2, w.usedPercent))}%"></div>
          {#if p.elapsed !== null}
            <!-- The pace mark: where usage would be if spread evenly. -->
            <div class="absolute -top-0.5 h-2.5 w-px bg-faint" style="left: {p.elapsed * 100}%"></div>
          {/if}
        </div>
        <div class="flex flex-wrap justify-between gap-x-3 gap-y-1 text-sm">
          <span class="text-faint">{#if untilShort(w.resetsAt)}resets {untilShort(w.resetsAt)}{/if}</span>
          <span class={ink[p.tone]}>{paceNote(p)}</span>
        </div>
      </div>
    {/each}
  </div>
{/each}
