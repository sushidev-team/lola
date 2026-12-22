<script lang="ts">
  // How many sessions wait on you, in the roster's header: a press (or ⌘J) opens the next one. The
  // list keeps its order, so this is a jump, never a sort. Nothing waiting draws nothing. A daemon
  // that is down draws nothing either: nobody can say whether something waits now.
  import { store } from "$lib/store.svelte";
  import { ssh } from "$lib/ssh.svelte";
  import { waitingQueue } from "$lib/queue";
  import Button from "./Button.svelte";

  const count = $derived(store.alive ? waitingQueue(store.rosterSessions).length : 0);
</script>

{#if count > 0}
  <Button size="xs" class="gap-1! text-orange!" title="Open the next session waiting on you (⌘J)" onclick={() => ssh.nextWaiting()} data-sidebar-waiting>
    <span><span class="num">{count}</span> waiting</span><span class="sidebar-waiting-key text-faint" aria-hidden="true">⌘J</span>
  </Button>
{/if}
