<script lang="ts">
  import type { Snippet } from "svelte";
  import type { WorkChange, WorkTicket } from "$lib/work";
  import { work } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import TicketPropertyMenu from "./TicketPropertyMenu.svelte";

  let { ticket, field, compact=false, chip=false, class:klass="", title, children }: {
    ticket:WorkTicket;
    field:NonNullable<WorkChange["property"]>;
    compact?:boolean;
    chip?:boolean;
    class?:string;
    title?:string;
    children:Snippet;
  } = $props();

  // Capture the exact revision the user saw. Keep the menu out of the
  // component tree for closed cells, even on very long lists.
  let selection = $state.raw<{anchor:HTMLButtonElement; ticket:WorkTicket}>();
  function open(event:MouseEvent & {currentTarget:HTMLButtonElement}) {
    event.stopPropagation();
    selection = selection ? undefined : {anchor:event.currentTarget,ticket};
  }
  const valueID = $props.id();
  const action = $derived("Change "+field+" for "+ticket.id);
  // A chip supplies its own inset and hover fill.
  const inset = $derived(compact ? "px-1! min-w-6! justify-center!" : chip ? "-ml-1.5 px-0!" : "-mx-1.5 px-1.5! py-0.5!");
</script>

<Button variant="bare" {title} data-property={field} data-ticket={ticket.id}
  class={"min-w-0 max-w-full shrink! h-auto! min-h-7 justify-start! text-left " + (chip ? "" : "hover:bg-sel ") + inset + " " + klass}
  aria-label={action} aria-describedby={valueID} aria-haspopup={field==="labels" ? "dialog" : "menu"} aria-expanded={!!selection}
  disabled={!!work.saving || !!work.readError || !!work.ticketEdits[ticket.id]} onclick={open}
  onkeydown={e=>{ if (e.key==="ArrowDown" || e.key==="ArrowUp") {
    e.stopPropagation(); e.preventDefault(); selection={anchor:e.currentTarget,ticket};
  }}}>
  <span id={valueID} class="inline-flex min-w-0 items-center gap-1.5">{@render children()}</span>
</Button>
{#if selection}
  <TicketPropertyMenu {field} {action} {...selection} onclose={()=>selection=undefined}/>
{/if}
