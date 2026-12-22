<script lang="ts">
  import { updates } from "$lib/update.svelte";
  import { nav } from "$lib/nav.svelte";
  import { worktreeRemoval } from "$lib/worktreecleanup.svelte";
  import { store } from "$lib/store.svelte";
  import Icon from "./Icon.svelte";
  import Button from "./Button.svelte";

  const cleanup = $derived(store.alive ? store.status?.worktreeCleanup : null);

  const busy = $derived(worktreeRemoval.running || cleanup?.running);

  const cleanupLabel = $derived(
    worktreeRemoval.running ? "Removing…" : cleanup?.running ? "Scanning…" :
    cleanup?.count ? `${cleanup.count} worktree${cleanup.count === 1 ? "" : "s"}` : "Worktree cleanup"
  );
</script>

<div class="flex min-w-0 items-center justify-between gap-1 px-3 pt-2 pb-2.5 empty:hidden">
  {#if !updates.isDev && updates.available}
    <Button variant="secondary" size="xs" class="num"
      title="Update available: v{updates.info?.latestVersion}" onclick={() => nav.openOverlay("update")}>
      <Icon name="arrow-up" size={12} />Update
    </Button>
  {:else if updates.version && !updates.isDev}
    <Button size="xs" class="num min-w-0 shrink!" title="Check for updates" onclick={() => nav.openOverlay("update")}>
      <span class="truncate">v{updates.version}</span>
    </Button>
  {/if}
  {#if cleanup}
    <Button size="xs" icon={!busy && !cleanup.count}
      class="ml-auto min-w-0 shrink! "
      title={busy || cleanup.count ? "Review worktrees" : cleanupLabel}
      aria-label={cleanupLabel} onclick={() => nav.openOverlay("worktree-cleanup")}>
      <Icon name={busy ? "loader-circle" : "archive"} size={13} class={busy ? "motion-safe:animate-loading-ring" : ""} />
      {#if busy || cleanup.count}<span class="truncate">{cleanupLabel}</span>{/if}
    </Button>
  {/if}
</div>
