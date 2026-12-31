<script lang="ts">
  import type { WorkChange, WorkManager, WorkTicket } from "$lib/work";
  import { phase, projectNames } from "$lib/work.svelte";
  import Icon from "../Icon.svelte";
  import AssigneeAvatar from "./AssigneeAvatar.svelte";
  import TicketPriority from "./TicketPriority.svelte";
  import TicketProperty from "./TicketProperty.svelte";
  import TicketStatus from "./TicketStatus.svelte";

  // The list and the board use the same compact controls and accessible names.
  let { ticket, field, manager, waiting=false, chip=false }: {
    ticket:WorkTicket; field:NonNullable<WorkChange["property"]>; manager?:WorkManager;
    waiting?:boolean; chip?:boolean;
  } = $props();
</script>

<TicketProperty {ticket} {field} compact {chip}>
  {#if field==="priority"}
    <span class="inline-flex" title={ticket.priority===2 ? "Urgent priority" : ticket.priority ? "High priority" : "Normal priority"}>
      <TicketPriority priority={ticket.priority} iconOnly/>
    </span>
  {:else if field==="status"}
    <span class="inline-flex" title={chip ? undefined : waiting ? "Needs you" : phase(ticket.state)}>
      <TicketStatus state={ticket.state} {waiting} {chip} iconOnly={!chip}/>
    </span>
  {:else if field==="labels"}
    {#if ticket.labels.length}
      <span class="flex min-w-0 items-center gap-1 rounded-full border border-edge px-2 py-0.5 text-sm text-ink-2" title={ticket.labels.length>1 ? ticket.labels.join(", ") : undefined}>
        <Icon name="tag" size={11}/>
        <span class="truncate" title={ticket.labels.length===1 ? ticket.labels[0] : undefined}>{ticket.labels[0]}</span>
        {#if ticket.labels.length>1}<span class="num text-faint">+{ticket.labels.length-1}</span>{/if}
      </span>
    {:else}
      <span class="inline-flex text-faint" title="Add labels"><Icon name="tag" size={14}/><span class="sr-only">Add labels</span></span>
    {/if}
  {:else if field==="project"}
    {@const project=projectNames(ticket.projects) || "Unscoped"}
    <Icon name={ticket.projects.length > 1 ? "layers" : "folder"} size={13} class="text-faint"/>
    <span class="truncate" title={project}>{project}</span>
  {:else if field==="agent"}
    <span class="inline-flex text-faint" title="Worker agent"><Icon name="cpu" size={14}/><span class="sr-only">Worker agent</span></span>
  {:else if field==="assignee"}
    <AssigneeAvatar {manager} size={20}/>
    <span class="owner-name truncate">{manager?.name || (ticket.manager ? "Former assignee" : "Unassigned")}</span>
  {/if}
</TicketProperty>
