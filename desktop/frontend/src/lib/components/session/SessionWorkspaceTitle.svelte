<script lang="ts">
  import { store } from "$lib/store.svelte";

  let { sessionId }: { sessionId: string } = $props();
  const session = $derived(store.sessionById(sessionId));
  const title = $derived(session?.title || session?.issue || session?.branch || sessionId);
</script>

<h2 class="min-w-0 truncate text-base font-semibold text-ink" {title}>{title}</h2>
