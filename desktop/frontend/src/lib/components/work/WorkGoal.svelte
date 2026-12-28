<script lang="ts">
  import { ConfigService } from "@bindings/desktop";
  import type { WorkTicket } from "$lib/work";
  import GoalPlanner from "../GoalPlanner.svelte";

  let { ticket, onaccepted }: { ticket: WorkTicket; onaccepted: (id: string) => void } = $props();
  let eligible = $state(false);

  $effect(() => {
    eligible = false;
    if (ticket.state !== "draft" || ticket.projects.length !== 1 || ticket.parent ||
        ticket.link || ticket.attempts || ticket.sessions?.length || ticket.after?.length) return;
    let active = true;
    ConfigService.GetProject(ticket.projects[0]).then(p => {
      if (active) eligible = !p.stack && !!p.execution?.goalMode && p.execution.sandbox === "docker";
    }).catch(() => { if (active) eligible = false; });
    return () => { active = false; };
  });
</script>

{#if eligible}
  {#key ticket.id + ":" + ticket.rev}
    <GoalPlanner project={ticket.projects[0]} {ticket} {onaccepted} />
  {/key}
{/if}
