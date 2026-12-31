<script lang="ts">
  import type { WorkManager, WorkTicket } from "$lib/work";
  import { work } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import TicketCell from "./TicketCell.svelte";

  let { ticket, manager, waiting, uid, focused, dragging, press, open }: {
    ticket:WorkTicket; manager?:WorkManager; waiting:Set<string>; uid:string; focused:string;
    dragging:boolean; press:(e:PointerEvent,ticket:WorkTicket)=>void;
    open:(e:MouseEvent,ticket:WorkTicket)=>void;
  } = $props();

  const needsInput = $derived(ticket.sessions.some(id=>waiting.has(id)));
  const note = $derived(ticket.reason || (ticket.after.length ? "After "+ticket.after.join(", ") : ""));
  const children = $derived(work.byParent.get(ticket.id) ?? []);
  const done = $derived(children.filter(c=>c.state==="done").length);
  const revealChildren = $derived(!!work.query.trim() || !!work.filters.project || work.byID.get(focused)?.parent===ticket.id);
  let expanded = $derived(revealChildren);
</script>

<div class="card" class:dragging data-ticket-id={ticket.id} role="group" aria-labelledby={uid+"-"+ticket.id}>
  <div class="top">
    <TicketCell {ticket} field="status" waiting={needsInput}/>
    <span class="num truncate text-sm text-faint">{ticket.id}</span>
    <div class="reveal ml-auto flex">
      {#if !ticket.labels.length}<TicketCell {ticket} field="labels"/>{/if}
      <TicketCell {ticket} field="agent"/>
    </div>
    <TicketCell {ticket} field="priority"/>
  </div>
  <Button block variant="bare" class="open-card h-auto! whitespace-normal! px-1! py-0.5! text-left font-medium text-ink!"
    id={uid+"-"+ticket.id} aria-label={ticket.id+" "+ticket.title}
    onpointerdown={e=>press(e,ticket)} onclick={e=>open(e,ticket)}>
    <span class="relative line-clamp-3 [overflow-wrap:anywhere]" title={ticket.title}>{ticket.title}</span>
  </Button>
  {#if work.ticketEdits[ticket.id] || needsInput || note}
    <p class="mt-1 px-1 text-sm">
      {#if work.ticketEdits[ticket.id]}<span class="text-orange">Unsaved</span>
      {:else if needsInput}<span class="text-orange">Needs you</span>
      {:else}<span class="block truncate text-ink-2" title={note}>{note}</span>{/if}
    </p>
  {/if}
  {#if ticket.labels.length}
    <div class="mt-1 flex min-w-0"><TicketCell {ticket} field="labels"/></div>
  {/if}
  <div class="meta flex items-center justify-between gap-1 text-sm text-ink-2">
    <TicketCell {ticket} field="project"/>
    <TicketCell {ticket} field="assignee" {manager}/>
  </div>
  {#if children.length}
    <div class="children mt-1 border-t border-edge/70 pt-1">
      <Button block size="xs" class="gap-1.5! px-1! text-ink-2!" aria-expanded={expanded} onclick={()=>expanded=!expanded}>
        <Icon name={expanded ? "chevron-down" : "chevron-right"} size={13}/>
        <span class="num">{done}/{children.length}</span> {children.length===1 ? "subtask" : "subtasks"}
      </Button>
      {#if expanded}
        {#each children as child (child.id)}
          <div class="flex items-center" data-ticket-id={child.id}>
            <TicketCell ticket={child} field="status" waiting={child.sessions.some(id=>waiting.has(id))}/>
            <Button block class="min-w-0 flex-1 px-1! text-sm text-ink-2!" id={uid+"-"+child.id}
              aria-label={child.id+" "+child.title} onclick={()=>work.open(child)}>
              <span class="truncate" title={child.title}>{child.title}</span>
            </Button>
          </div>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<style>
  .card {
    position:relative; isolation:isolate; min-width:0; padding:6px 8px;
    border:1px solid color-mix(in srgb,var(--color-edge) 80%,transparent);
    border-radius:9px; background:var(--color-panel);
  }
  .card:is(:hover,:focus-within) {
    border-color:color-mix(in srgb,var(--color-edge) 65%,var(--color-ink-2));
    background:color-mix(in srgb,var(--color-panel) 84%,var(--color-sel));
  }
  .top { display:flex; align-items:center; gap:2px; }
  .top > span { flex:none; max-width:32%; }
  .meta { margin-top:5px; }
  /* The title's hit area fills the card. The individual controls sit above
     it so clicking a field never opens the ticket or starts a drag. */
  .card :global(.open-card) { position:static; user-select:none; -webkit-user-select:none; }
  .card :global(.open-card)::before { content:""; position:absolute; inset:0; border-radius:9px; }
  .card :global([data-property]), .children { position:relative; z-index:1; }
  .card.dragging { opacity:.45; }
  @media (hover:hover) and (pointer:fine) {
    .card:not(:hover,:focus-within) .reveal:not(:has(:global([aria-expanded="true"]))) { opacity:0; }
  }
</style>
