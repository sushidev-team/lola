<script lang="ts">
  import { untrack } from "svelte";
  import { DaemonService } from "@bindings/desktop";
  import type { WorktreeCandidate, WorktreeCleanupData } from "@bindings/internal/protocol";
  import { confirm } from "$lib/confirm.svelte";
  import { nav } from "$lib/nav.svelte";
  import { formatDiskBytes } from "$lib/diskbytes";
  import { needsDiscard, worktreeRemoval } from "$lib/worktreecleanup.svelte";
  import { store } from "$lib/store.svelte";
  import { daemonDown, DAEMON_DOWN } from "$lib/daemondown";
  import Button from "./Button.svelte";
  import Checkbox from "./Checkbox.svelte";
  import Icon from "./Icon.svelte";
  import Modal from "./Modal.svelte";

  let data = $state<WorktreeCleanupData | null>(null);
  let checked = $state<Record<string, boolean>>({});
  let error = $state("");
  let starting = $state(false);
  let revision = 0;
  const daemonRunning = $derived(store.status?.worktreeCleanup?.running ?? false);
  const candidateCount = $derived(store.status?.worktreeCleanup?.count ?? 0);
  const scanning = $derived(starting || !!data?.running || daemonRunning);
  const rows = $derived(data?.items ?? []);
  const selected = $derived(rows.filter(row => checked[row.token]));
  const bytes = $derived(selected.reduce((total, row) => total + (row.bytes ?? 0), 0));
  const down = $derived(daemonDown());
  const disabled = $derived(down || scanning || worktreeRemoval.running);

  async function refresh(scan = false) {
    const request = ++revision;
    if (scan) starting = true;
    try {
      const result = await DaemonService.WorktreeCleanup(scan);
      if (request === revision) {
        data = result;
        error = result.error ?? "";
      }
    } catch (e) {
      if (request === revision) error = String(e);
    } finally {
      if (scan) starting = false;
    }
  }

  $effect(() => {
    void daemonRunning;
    void candidateCount;
    if (worktreeRemoval.running && untrack(() => data)) return;
    untrack(() => void refresh());
  });

  // The popup can be closed during a scan. Its worker and sidebar indicator
  // belong to the daemon and the next open reads the latest inventory.
  $effect(() => {
    if (!data?.running) return;
    const timer = setInterval(() => void refresh(), 1000);
    return () => clearInterval(timer);
  });

  // The daemon's short verdicts, in full where one word leaves a question.
  const REASON: Record<string, string> = { Changes: "Uncommitted changes" };

  function askRemove() {
    const batch = [...selected];
    const count = batch.length;
    const risky = batch.some(needsDiscard);
    confirm.ask({
      title: `Remove ${count === 1 ? "this worktree" : count + " worktrees"}?`,
      fileGroups: [{ files: batch.map(row => row.path) }],
      body: risky
        ? "Removing these folders discards local files and can leave detached commits unreachable. Local branches are kept."
        : "The selected folders and their contents will be removed. Local branches are kept.",
      confirmLabel: risky ? "Discard and remove" : "Remove",
      onConfirm: () => void worktreeRemoval.remove(batch),
    });
  }

</script>

<Modal title="Worktree cleanup" width="600px" onClose={() => nav.closeOverlay()}>
  <p class="text-sm text-ink-2">Removing a worktree deletes its folder. Local branches are kept.</p>
  <div class="mt-3 -mx-1.5 flex items-center justify-between gap-2">
    <Button size="xs" disabled={disabled} title={down ? DAEMON_DOWN : undefined} onclick={() => void refresh(true)}>
      <Icon name={scanning ? "loader-circle" : "refresh-cw"} size={13} class={scanning ? "motion-safe:animate-loading-ring" : ""} />
      {scanning ? "Scanning…" : "Scan now"}
    </Button>
    {#if rows.length}
      <div class="flex gap-1" role="group" aria-label="Select worktrees">
        <Button size="xs" disabled={disabled} onclick={() => checked = Object.fromEntries(rows.map(row => [row.token, true]))}>Select all</Button>
        <Button size="xs" disabled={disabled || !selected.length} onclick={() => checked = {}}>Clear</Button>
      </div>
    {/if}
  </div>

  {#if rows.length}
    <ul class="mt-2 divide-y divide-edge/60 border-y border-edge/60" aria-label="Worktrees">
      {#each rows as row (row.token)}
        <li>
          <label class="flex cursor-pointer items-center gap-3 rounded px-1 py-2 transition-colors duration-100 hover:bg-sel/50">
            <Checkbox checked={!!checked[row.token]} disabled={disabled} aria-label={row.path}
              onchange={e => checked[row.token] = e.currentTarget.checked} />
            <span class="min-w-0 flex-1" title={row.path}>
              <span class="block truncate text-ink">{row.title}</span>
              <span class="block truncate text-sm text-faint">{store.displayNameFor(row.project)}</span>
            </span>
            <span class="shrink-0 text-right text-sm">
              {#if row.bytes}<span class="num block text-ink" title="Estimated disk usage">{formatDiskBytes(row.bytes)}</span>{/if}
              <span class={row.reason === "Merged" ? "text-faint" : "text-warn"}>{REASON[row.reason] ?? row.reason}</span>
            </span>
          </label>
          {#if worktreeRemoval.failures[row.token]}<p role="alert" class="px-1 pb-2 text-sm text-bad">{worktreeRemoval.failures[row.token]}</p>{/if}
        </li>
      {/each}
    </ul>
  {:else if !error}
    <p role="status" class="mt-4 text-faint">{scanning ? "Checking managed worktrees…" : data ? "No worktrees to review." : "Loading worktrees…"}</p>
  {/if}
  {#if error}<p role="alert" class="mt-3 text-bad">{error}</p>{/if}

  {#snippet footer()}
    <div class="dialog-actions">
      <span class="mr-auto self-center text-sm text-faint" aria-live="polite">
        {#if selected.length}{selected.length} selected{#if bytes > 0} · {formatDiskBytes(bytes)}{/if}{/if}
      </span>
      <Button variant="secondary" loading={worktreeRemoval.running} disabled={disabled || !selected.length} onclick={askRemove}>
        {worktreeRemoval.running ? "Removing…" : "Remove selected"}
      </Button>
    </div>
  {/snippet}
</Modal>
