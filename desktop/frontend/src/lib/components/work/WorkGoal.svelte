<script lang="ts">
  import { ConfigService } from "@bindings/desktop";
  import type { WorkTicket } from "$lib/work";
  import { work } from "$lib/work.svelte";
  import GoalPlanner from "../GoalPlanner.svelte";

  let { ticket, onaccepted }: { ticket: WorkTicket; onaccepted: (id: string) => void } = $props();
  let eligible = $state(false);

  // Refreshes replace every ticket object. Only recheck the project when
  // eligibility changes, so an unrelated update cannot destroy a paid plan.
  const project = $derived(ticket.state === "draft" && ticket.projects.length === 1 && !ticket.parent &&
    !ticket.link && !ticket.attempts && !ticket.sessions?.length && !ticket.after?.length ? ticket.projects[0] : "");

  $effect(() => {
    eligible = false;
    if (!project) return;
    let active = true;
    ConfigService.GetProject(project).then(p => {
      if (active) eligible = !p.stack && !!p.execution?.goalMode && p.execution.sandbox === "docker";
    }).catch(() => { if (active) eligible = false; });
    return () => { active = false; };
  });
</script>

{#if eligible}
  <div inert={!!work.ticketEdits[ticket.id]} class:opacity-50={!!work.ticketEdits[ticket.id]}>
    {#key ticket.id + ":" + ticket.rev}
      <GoalPlanner project={ticket.projects[0]} {ticket} {onaccepted} />
    {/key}
  </div>
{/if}
