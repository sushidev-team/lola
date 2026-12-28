<script lang="ts">
  import { work } from "$lib/work.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import { onMount } from "svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import type { PrRow, PrsData } from "@bindings/internal/protocol";
  import type { IconName } from "$lib/icons";
  import Button from "$lib/components/Button.svelte";
  import EmptyState from "$lib/components/EmptyState.svelte";
  import FilterField from "$lib/components/FilterField.svelte";
  import PickList from "$lib/components/PickList.svelte";
  import Skeleton from "$lib/components/Skeleton.svelte";
  import TimeAgo from "$lib/components/TimeAgo.svelte";

  let data = $state<PrsData | null>(null);
  let snapshotAt = $state<number | undefined>();
  let loading = $state(true);
  let error = $state<string | null>(null);
  let filter = $state("");
  let list = $state<{ focusFirst: () => void }>();
  // Narrow: checks, review and author move under the title, which keeps the row.
  // The review column is there only when some pull request has a review to show.
  const reviewed = $derived((data?.prs ?? []).some((p) => REVIEW[p.review]));
  const COLS = $derived(
    reviewed
      ? "grid-cols-[48px_minmax(0,1fr)_112px_120px_128px_96px] @max-3xl:grid-cols-[48px_minmax(0,1fr)_96px]"
      : "grid-cols-[48px_minmax(0,1fr)_112px_120px_96px] @max-3xl:grid-cols-[48px_minmax(0,1fr)_96px]",
  );

  const filtered = $derived.by(() => {
    const rows = data?.prs ?? [];
    const q = filter.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter(
      (p) =>
        p.title.toLowerCase().includes(q) ||
        p.author.toLowerCase().includes(q) ||
        p.branch.toLowerCase().includes(q) ||
        String(p.number).includes(q),
    );
  });

  async function load(refresh = false) {
    loading = true;
    error = null;
    try {
      data = await store.prs(nav.project, refresh);
      snapshotAt = Date.now() - data.ageSeconds * 1000;
    } catch (e) {
      error = String(e).replace(/^(Error:\s*)+/, "");
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void load();
  });

  // Only a failure is coloured as a phrase; a pass is a green tick beside neutral words.
  function checksOf(checks: string): { icon: IconName; mark: string; text: string; cls: string } {
    switch (checks) {
      case "pass":
        return { icon: "check", mark: "text-good", text: "Passed", cls: "text-ink-2" };
      case "fail":
        return { icon: "x", mark: "text-bad", text: "Failing", cls: "text-bad" };
      case "pending":
        return { icon: "circle-dot", mark: "text-info", text: "Running", cls: "text-ink-2" };
      default:
        return { icon: "minus", mark: "text-faint", text: "No checks", cls: "text-faint" };
    }
  }

  const REVIEW: Record<string, string> = {
    APPROVED: "Approved",
    CHANGES_REQUESTED: "Changes requested",
    REVIEW_REQUIRED: "Review required",
  };

  /** Goes to the session that already holds this pull request. */
  function showSession(p: PrRow) {
    const s = store.sessions?.find((x) => x.project === nav.project && x.prNumber === p.number);
    if (s) {
      nav.goCockpit(nav.project);
      nav.openSession(s.id);
    } else store.setFlash(`#${p.number} is already open in a session`, "warn");
  }

  async function openShell(p: PrRow) {
    if (p.alreadyOpen) return showSession(p);
    const r = await store.open(nav.project, String(p.number));
    if (r) nav.goCockpit(nav.project);
  }

  async function openAgent(p: PrRow) {
    if (p.alreadyOpen) return showSession(p);
    if (p.isFork) {
      store.setFlash("An agent cannot push to a fork", "warn");
      return;
    }
    const r = await store.openPr({ project: nav.project, branch: p.branch, number: p.number, isFork: p.isFork });
    if (r) nav.goCockpit(nav.project);
  }

  function openBrowser(p: PrRow) {
    void store.openURL(p.url);
  }
</script>

<div class="@container grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
  <div class="flex items-center gap-3 px-4 py-3">
    <FilterField bind:value={filter} label="Filter pull requests" placeholder="Filter by title, author or branch" ondown={() => list?.focusFirst()}
      onenter={() => filter && filtered[0] && openShell(filtered[0])} onleave={() => nav.goCockpit(nav.project)} />
    {#if data}
      <span class="ml-auto flex min-w-0 items-center gap-1.5 text-sm text-faint">
        {#if error}<span class="flex min-w-0 items-center gap-1.5 text-ink-2" title={error}><span class="text-bad"><Icon name="circle-alert" size={14} /></span><span class="truncate">Could not refresh</span></span>
        {:else if data.stale}<span class="text-ink-2">GitHub did not answer</span>{/if}
        <span class="num whitespace-nowrap">{data.prs?.length ?? 0} open, <TimeAgo at={snapshotAt} prefix={error || data.stale ? "as of " : "read "} hint="List read from GitHub" /></span>
      </span>
    {/if}
    <Button icon class={data ? "" : "ml-auto"} aria-label="Refresh" title="Refresh" {loading} disabled={!store.alive} onclick={() => load(true)}>{#if !loading}<Icon name="refresh-cw" size={14} />{/if}</Button>
  </div>

  <div class="min-h-0 overflow-auto px-4 pb-6">
    {#if !store.alive && !data}
      <EmptyState tone="bad" icon="circle-alert" title="The daemon is not running" body="It reads the pull requests from GitHub.">
        <Button variant="primary" size="md" onclick={() => store.startDaemon()}>Start daemon</Button>
      </EmptyState>
    {:else if error && !data}
      <EmptyState tone="bad" icon="circle-alert" title="Could not read the pull requests" body={error}>
        <Button variant="primary" size="md" onclick={() => load(true)}>Try again</Button>
      </EmptyState>
    {:else if data && !data.prs?.length}
      <EmptyState icon="git-pull-request" title="No open pull requests" body={data.repo ? `Nothing is open in ${data.repo}.` : ""}>
        <Button variant="secondary" size="md" onclick={() => nav.goTicketPicker(nav.project)}>Start a ticket instead</Button>
      </EmptyState>
    {:else if data && !filtered.length}
      <EmptyState icon="search" title={`No pull request matches “${filter.trim()}”`}>
        <Button variant="secondary" size="md" onclick={() => (filter = "")}>Clear filter</Button>
      </EmptyState>
    {:else}
      <PickList bind:this={list} items={filtered} key={(p) => String(p.number)} label="Open pull requests" cols={COLS} loading={!data} onpick={openShell} dim={(p) => p.alreadyOpen}>
        {#snippet head()}
          <span role="columnheader" class="text-right">No.</span>
          <span role="columnheader">Title</span>
          <span role="columnheader" class="@max-3xl:hidden">Author</span>
          <span role="columnheader" class="@max-3xl:hidden">Checks</span>
          {#if reviewed}<span role="columnheader" class="@max-3xl:hidden">Review</span>{/if}
          <span role="columnheader"><span class="sr-only">Actions</span></span>
        {/snippet}
        {#snippet ghost(i)}
          <Skeleton height="12px" />
          <Skeleton width={["62%", "44%", "71%"][i % 3]} />
          <span class="@max-3xl:hidden"><Skeleton width="96px" height="12px" /></span>
          <span class="@max-3xl:hidden"><Skeleton width="64px" height="12px" /></span>
        {/snippet}
        {#snippet row(p)}
          {@const ci = checksOf(p.checks)}
          <span role="gridcell" class="num text-right text-sm text-faint">#{p.number}</span>
          <span role="gridcell" class="flex min-w-0 items-center gap-2">
            <!-- Wrapped and clipped: the branch leaves whole before the title is cut. -->
            <span class="flex h-5 min-w-0 flex-wrap gap-x-2 overflow-hidden">
              <span class="max-w-full truncate" data-row-title title={p.title}>{p.title}</span>
              <span class="max-w-full truncate font-mono text-sm leading-5 text-faint @max-3xl:hidden" title={p.branch}>{p.branch}</span>
            </span>
            {#if p.isDraft}<span class="shrink-0 text-sm text-ink-2">Draft</span>{/if}
            {#if p.isFork}<span class="shrink-0 text-sm text-ink-2">From a fork</span>{/if}
          </span>
          <span class="contents @max-3xl:col-start-2 @max-3xl:row-start-2 @max-3xl:flex @max-3xl:min-w-0 @max-3xl:items-center @max-3xl:gap-4">
            <span role="gridcell" class="min-w-0 truncate text-sm text-faint @max-3xl:order-last" title={p.author}>{p.author}</span>
            <span role="gridcell" class="flex min-w-0 items-center gap-1.5 text-sm whitespace-nowrap {ci.cls}"><Icon name={ci.icon} size={14} class={ci.mark} />{ci.text}</span>
            {#if reviewed}<span role="gridcell" class="truncate text-sm @max-3xl:empty:hidden {p.review === 'CHANGES_REQUESTED' ? 'text-ink-2' : 'text-faint'}">{REVIEW[p.review] ?? ""}</span>{/if}
          </span>
          <span role="gridcell" class="relative flex items-center justify-end gap-0.5 @max-3xl:col-start-3 @max-3xl:row-span-2 @max-3xl:row-start-1">
            <span class="flex items-center gap-0.5 rounded-md bg-sel opacity-0 transition-opacity duration-100 absolute right-full mr-1 group-focus-within/row:opacity-100 group-hover/row:opacity-100">
              <Button icon size="xs" aria-label={`Create local ticket from #${p.number}`} title="Create local ticket" onclick={() => work.promote({title:p.title, projects:[nav.project], link:p.url})}><Icon name="list-checks" size={14} /></Button>
              <Button icon size="xs" aria-label={`Open #${p.number} on GitHub`} title="Open on GitHub" onclick={() => openBrowser(p)}><Icon name="external-link" size={14} /></Button>
              {#if !p.alreadyOpen}
                <Button icon size="xs" disabled={p.isFork} aria-label={`Start an agent on #${p.number}`} title={p.isFork ? "An agent cannot push to a fork" : "Start an agent on this branch"} onclick={() => openAgent(p)}><Icon name="sparkles" size={14} /></Button>
              {/if}
            </span>
            <Button size="xs" variant="secondary" class="w-24" onclick={() => openShell(p)}>{p.alreadyOpen ? "Show session" : "Open shell"}</Button>
          </span>
        {/snippet}
      </PickList>
    {/if}
  </div>
</div>
