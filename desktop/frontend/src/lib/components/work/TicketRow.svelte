<script lang="ts">
  import type { WorkTicket } from "$lib/work";
  import { phase, projectNames, work } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  let { ticket: t, compact = false }: { ticket: WorkTicket; compact?: boolean } = $props();
  const waiting = $derived(t.sessions.some(id => work.waiting.some(w => w.id === id)));
  const warn = $derived(waiting || t.state === "review" || t.state === "blocked");
  const tone = $derived(warn ? "text-orange" : t.state === "done" ? "text-good" : t.state === "failed" ? "text-bad" : t.state === "running" ? "text-accent-ink" : "text-faint");
</script>

<Button block class="h-auto! min-w-0 items-start! gap-2.5! py-2! text-left text-ink! {work.ticketID === t.id ? 'bg-sel' : ''}" onclick={() => work.open(t)}>
  <Icon name={warn ? "circle-alert" : t.state === "done" ? "circle-check" : t.state === "running" ? "circle-dot" : t.state === "failed" ? "circle-x" : t.state === "ready" ? "clock" : "circle"} class="mt-0.5 {tone}" />
  <span class="min-w-0 flex-1">
    <span class="block truncate">{t.title}</span>
    <span class="block truncate text-sm text-faint">
      {t.id} · {projectNames(t.projects) || "Unscoped"}{#if compact} · <span class={tone}>{waiting ? "Needs you" : phase(t.state)}</span>{/if}
      {#if t.priority}<span class="text-warn"> · {t.priority === 2 ? "Urgent" : "High"}</span>{/if}
      {#if !compact && t.labels.length} · {t.labels.join(", ")}{/if}
    </span>
    {#if t.reason || t.after.length}
      <span class="block truncate text-sm text-ink-2" title={t.reason}>{t.reason || "After " + t.after.join(", ")}</span>
    {/if}
  </span>
  {#if !compact}<span class="text-sm {tone}">{waiting ? "Needs you" : phase(t.state)}</span>{/if}
  <Icon name="chevron-right" class="mt-0.5 text-faint" size={14} />
</Button>
