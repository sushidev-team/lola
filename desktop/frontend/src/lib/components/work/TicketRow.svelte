<script lang="ts">
  import { ticketNote } from "./workerActivity";
  import type { WorkTicket } from "$lib/work";
  import { phase, projectNames, work } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import TicketPriority from "./TicketPriority.svelte";
  import Icon from "../Icon.svelte";
  let { ticket: t, compact = false }: { ticket: WorkTicket; compact?: boolean } = $props();
  const waiting = $derived(t.sessions.some(id => work.waiting.some(w => w.id === id)));
</script>

<Button block class="h-auto! min-w-0 items-start! gap-2.5! py-2! text-left text-ink! {work.ticketID === t.id ? 'bg-sel' : ''}" onclick={() => work.open(t)}>
  {#if compact}<span class="mt-0.5"><TicketStatus state={t.state} {waiting} iconOnly/></span>{/if}
  <span class="min-w-0 flex-1">
    <span class="block truncate">{t.title}</span>
    <span class="block truncate text-sm text-faint">
      {t.id} · {projectNames(t.projects) || "Unscoped"}{#if compact} · {waiting ? "Needs you" : phase(t.state)}{/if}
      {#if t.priority} · <TicketPriority priority={t.priority}/>{/if}
      {#if !compact && t.labels.length} · {t.labels.join(", ")}{/if}
    </span>
    {#if t.reason || t.after.length}
      <span class="block truncate text-sm text-ink-2">{ticketNote(t)}</span>
    {/if}
  </span>
  {#if !compact}<span class="text-sm"><TicketStatus state={t.state} {waiting} chip/></span>{/if}
  <Icon name="chevron-right" class="mt-0.5 text-faint" size={14} />
</Button>
