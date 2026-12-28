<script lang="ts" module>
  // Pushing a worker moves this screen between the two router outlets.
  // Keep the Mac identity across those remounts.
  let host = $state("");
</script>

<script lang="ts">
  import { untrack } from "svelte";
  import { work } from "$lib/work.svelte";
  import { connection } from "@mobile/lib/connection.svelte";
  import { can } from "@mobile/lib/tiers.svelte";
  import { router } from "@mobile/lib/router.svelte";
  import TouchButton from "@mobile/lib/components/TouchButton.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import WorkWorkspace from "$lib/components/work/WorkWorkspace.svelte";

  // Preserve the thread behind a pushed session, but never display the
  // previous Mac's data to a newly selected daemon or a revoked device.
  $effect(() => {
    const id = connection.daemonId;
    if (host !== id || !can("work")) {
      untrack(() => work.reset());
      host = id;
    }
  });
  $effect(() => {
    if (connection.ready && connection.daemonId === host && can("work") && router.top.name === "work") {
      return untrack(() => work.watch());
    }
  });
  function back() {
    if (router.stack.length > 1) router.back();
    else router.replace({name:"tab", tab:"inbox"});
  }
</script>

<div class="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)] bg-canvas pt-[var(--lola-top-inset,env(safe-area-inset-top,0px))] pb-[env(safe-area-inset-bottom,0px)]">
  <div class="flex items-center justify-between pr-4">
    <TouchButton onclick={back}><Icon name="chevron-left" />Inbox</TouchButton>
    <span class="truncate text-sm text-faint">{connection.label}</span>
  </div>
  {#if host === connection.daemonId && can("work")}
    <WorkWorkspace phone openSession={(id) => router.push({name:"session", id, seg:"conversation"})} />
  {:else}
    <p class="px-4 text-ink-2">Reconnect to a Mac with Work access.</p>
  {/if}
</div>
