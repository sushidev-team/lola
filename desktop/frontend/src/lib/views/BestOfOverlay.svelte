<script lang="ts">
  import Icon from "$lib/components/Icon.svelte";
  // Best-of-N compare view (SUSHI-623): every attempt of one group side by side —
  // agent/model, the agent pill, the PR and its CI, the review findings recorded
  // for the CURRENT PR, the diff size and the tokens spent — and the one action
  // that ends the race: keep an attempt.
  //
  // The star is the daemon's SUGGESTION (internal/bestof.Suggest: CI, then review
  // findings, then diff size). It is a hint, styled as one; the pick is always a
  // click, and it goes through the confirm dialog because it closes PRs and
  // tears sessions down.
  import { onDestroy } from "svelte";
  import { bestOf } from "$lib/bestof.svelte";
  import { store } from "$lib/store.svelte";
  import { ALL_DISPLAYS, displayLabel, type Display } from "$lib/theme";
  import Modal from "$lib/components/Modal.svelte";
  import Button from "$lib/components/Button.svelte";
  import EmptyState from "$lib/components/EmptyState.svelte";
  import Skeleton from "$lib/components/Skeleton.svelte";
  import { agentName } from "$lib/homerows";

  const d = $derived(bestOf.data);
  const picked = $derived(d?.picked ?? "");

  // The attempts keep moving (CI lands, a review answers) while the overlay is
  // open, so it re-reads on the same cadence the observer refreshes facts.
  // Chained, not an interval: the next read starts only after the last settled.
  const stop = bestOf.poll(15_000);
  onDestroy(stop);

  const CHECKS: Record<string, { text: string; cls: string }> = {
    pass: { text: "Checks passed", cls: "text-ink-2" },
    fail: { text: "Checks failing", cls: "text-bad" },
    pending: { text: "Checks running", cls: "text-ink-2" },
  };
  // What the checks line does not already say.
  const DELIVERY: Record<string, { text: string; cls: string }> = {
    approved: { text: "Approved", cls: "text-ink-2" },
    changes_requested: { text: "Changes requested", cls: "text-orange" },
    merge_conflict: { text: "Merge conflict", cls: "text-bad" },
    merged: { text: "Merged", cls: "text-ink-2" },
    closed: { text: "Closed", cls: "text-ink-2" },
  };

  const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

  // The daemon already reduced the agent axis to the Display vocabulary
  // (state.DisplayFor); an unknown word reads as working, like displayFor's.
  function asDisplay(v: string): Display {
    return (ALL_DISPLAYS as string[]).includes(v) ? (v as Display) : "working";
  }

  function compact(n: number): string {
    if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
    if (n >= 1_000) return `${Math.round(n / 1_000)}k`;
    return String(n);
  }
</script>

<Modal title={d ? `Compare attempts on ${d.issue}` : "Compare attempts"} onClose={() => bestOf.close()} width={d || bestOf.loading ? "980px" : "520px"}>
  {#if bestOf.error && !d}
    <EmptyState tone="bad" icon="circle-alert" title="Could not compare the attempts" body={bestOf.error.replace(/^(Error:\s*)+/, "")}>
      <Button variant="primary" size="md" onclick={() => void bestOf.load()}>Try again</Button>
    </EmptyState>
  {:else if !d && bestOf.loading}
    <div role="status" aria-label="Comparing attempts" class="divide-y divide-edge/40 border-t border-edge">
      {#each [0, 1, 2] as i (i)}
        <div class="grid min-h-14 grid-cols-[minmax(0,1fr)_96px_160px_128px_64px] items-center gap-4 px-2">
          <span class="grid gap-1.5"><Skeleton width="40%" /><Skeleton width="64%" height="10px" /></span><Skeleton /><Skeleton /><Skeleton /><Skeleton height="24px" />
        </div>
      {/each}
    </div>
  {:else if !d}
    <EmptyState icon="layers" title="No attempts to compare" body="Start several attempts on one ticket, and compare them here." />
  {:else}
    <p class="mb-4 truncate text-ink-2" title={d.title}>{d.title}</p>
    {#if bestOf.error}<p role="alert" class="mb-3 flex items-center gap-2 text-ink-2"><span class="text-bad"><Icon name="circle-alert" size={14} /></span>Could not refresh: {bestOf.error.replace(/^(Error:\s*)+/, "")}</p>{/if}
    <table class="w-full table-fixed">
      <thead class="label text-left text-faint">
        <tr class="border-b border-edge">
          <th class="px-2 pb-1.5 font-medium">Attempt</th>
          <th class="w-[88px] px-2 pb-1.5 font-medium">State</th>
          <th class="w-[168px] px-2 pb-1.5 font-medium">Pull request</th>
          <th class="w-[144px] px-2 pb-1.5 font-medium">Review</th>
          <th class="w-[112px] px-2 pb-1.5 text-right font-medium">Diff</th>
          <th class="w-[72px] px-2 pb-1.5 text-right font-medium">Tokens</th>
          <th class="w-[80px] px-2 pb-1.5"><span class="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each d.attempts as a (a.session)}
          {@const disp = asDisplay(a.display)}
          {@const suggested = !picked && a.session === d.suggested}
          {@const ci = CHECKS[a.checks ?? ""]}
          {@const delivery = DELIVERY[a.delivery ?? ""]}
          <tr class="border-b border-edge/40 align-top {a.winner ? 'bg-sel' : ''} {!!picked && !a.winner ? 'text-faint' : 'text-ink'}">
            <td class="px-2 py-2.5" title={a.session}>
              <span class="flex min-w-0 items-center gap-2">
                <span class="num w-3 shrink-0 text-right text-faint">{a.attempt}</span>
                <span class="truncate font-medium">{agentName(a.agent)}</span>
                {#if a.model}<span class="truncate text-sm text-faint">{a.model}</span>{/if}
                {#if a.winner}<span class="flex shrink-0 items-center gap-1 text-sm text-ink-2"><span class="text-good"><Icon name="check" size={14} /></span>Kept</span>
                {:else if suggested}<span class="flex shrink-0 items-center gap-1 text-sm text-ink-2" title="Lola's suggested attempt: checks first, then review findings, then diff size"><Icon name="star" size={14} />Suggested</span>{/if}
              </span>
              <span class="block truncate pl-5 font-mono text-sm text-faint" title={a.branch}>{a.branch}</span>
            </td>
            <td class="px-2 py-2.5"><span class="block first-letter:uppercase {disp === 'needs_you' && !picked ? 'text-orange' : 'text-ink-2'}">{displayLabel(disp)}</span></td>
            <td class="px-2 py-2.5">
              {#if (a.prNumber ?? 0) > 0}
                <span class="flex items-center gap-2">
                  <Button variant="bare" size="xs" class="num h-auto! px-0! py-0! text-base! enabled:hover:underline" title={`Open pull request #${a.prNumber}`} onclick={() => store.openURL(a.prUrl ?? "")}>#{a.prNumber}</Button>
                  {#if a.draft}<span class="text-sm text-faint">Draft</span>{/if}
                </span>
                {#if delivery}<span class="block text-sm {delivery.cls}">{delivery.text}</span>
                {:else if ci}<span class="block text-sm {ci.cls}">{ci.text}</span>{/if}
              {:else}
                <span class="text-faint">Not opened yet</span>
              {/if}
            </td>
            <td class="px-2 py-2.5">
              {#if a.review}
                {@const minor = a.review.minor + a.review.other}
                {@const lead = a.review.blocker || a.review.major || minor}
                {#if !lead}
                  <span class="text-ink-2">No findings</span>
                {:else}
                  <span class="num grid" title={`Findings across ${plural(a.review.passes, "review")}`}>
                    <span class={a.review.blocker ? "text-bad" : "text-ink-2"}>{a.review.blocker ? plural(a.review.blocker, "blocker") : a.review.major ? `${a.review.major} major` : `${minor} minor`}</span>
                    {#if a.review.blocker && (a.review.major || minor) || a.review.major && minor}<span class="text-sm text-faint">{[a.review.blocker && a.review.major ? `${a.review.major} major` : "", minor ? `${minor} minor` : ""].filter(Boolean).join(", ")}</span>{/if}
                  </span>
                {/if}
              {:else}
                <span class="text-faint" title="No review has answered for this pull request yet">Not reviewed</span>
              {/if}
            </td>
            <td class="num px-2 py-2.5 text-right whitespace-nowrap">
              {#if a.diffError}
                <span class="text-faint" title={a.diffError}>Unknown</span>
              {:else}
                <span class="text-good">+{a.additions}</span> <span class="text-bad">−{a.deletions}</span>
                <span class="block text-sm text-faint">{plural(a.files, "file")}</span>
              {/if}
            </td>
            <td class="num px-2 py-2.5 text-right text-ink-2">{a.usage ? compact(a.usage.tokens) : ""}</td>
            <td class="px-2 py-2 text-right">
              {#if !picked}
                <Button size="sm" variant={suggested ? "primary" : "secondary"} loading={bestOf.busy} onclick={() => bestOf.askPick(a.session)}>Keep</Button>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
    <p class="mt-4 max-w-[80ch] text-ink-2">
      {#if picked && bestOf.problems.length}
        Kept {picked}, but some steps did not complete. Finish them by hand:
      {:else if picked}
        Kept {picked}. The other attempts were closed and torn down.
      {:else if d.suggested}
        Keeping an attempt marks its pull request ready, closes the others and removes their worktrees. A worktree with uncommitted changes stays.
      {:else}
        No attempt has an open pull request yet. Each one opens a draft when it is done.
      {/if}
    </p>
    {#if bestOf.problems.length}
      <ul class="mt-1.5 list-disc pl-5 text-warn">
        {#each bestOf.problems as p (p)}<li class="[overflow-wrap:anywhere]">{p}</li>{/each}
      </ul>
    {/if}
  {/if}
</Modal>
