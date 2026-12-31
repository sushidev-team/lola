<script lang="ts">
  import { store, type SessionInfo } from "$lib/store.svelte";
  import { agentName } from "$lib/homerows";
  import { bestOf } from "$lib/bestof.svelte";
  import { reviewWorkspace } from "$lib/reviewworkspace.svelte";
  import Button from "../Button.svelte";

  let { session:s }: {session:SessionInfo} = $props();
  const agents = ["claude", "codex", "opencode"] as const;
</script>

<div class="flex flex-wrap gap-1">
  {#if s.prNumber && !s.prStale}
    <Button size="xs" onclick={() => reviewWorkspace.open(s.id)}>Review</Button>
  {/if}
  {#if s.bestOf}
    <Button size="xs" onclick={() => bestOf.open(s.id)}>Compare attempts</Button>
  {/if}
  {#if !s.location && s.agentState !== "shell" && s.status !== "shell"}
    {#each agents.filter(a => a !== (s.agent || "claude")) as agent}
      <Button size="xs" onclick={() => store.askSwitchAgent(s.id, agent)}>Switch to {agentName(agent)}</Button>
    {/each}
  {/if}
</div>
