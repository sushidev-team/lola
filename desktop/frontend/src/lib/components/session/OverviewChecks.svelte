<script lang="ts">
  import type { SessionInfo } from "$lib/store.svelte";
  import { boardStale } from "$lib/board";
  import { agentName } from "$lib/ssh";
  import type { ActivityEvent } from "$lib/sessionactivity";
  import Icon from "../Icon.svelte";
  import LocalChecks, { type CheckRun } from "../LocalChecks.svelte";
  import TimeAgo from "../TimeAgo.svelte";

  let { session, tests, onJump }: { session?: SessionInfo; tests: ActivityEvent[]; onJump: (id: string) => void } = $props();
  let expandedSession = $state<string | null>(null);
  const showOlder = $derived(expandedSession === (session?.id ?? 'local'));
  const board = $derived(session?.board);
  const reported = $derived(board?.checks ?? []);
  const stale = $derived(boardStale(board));
  const live = $derived(!stale && ['working', 'starting'].includes(session?.agentState ?? ''));

  const same = (text: string) => text.trim().replace(/\s+/g, ' ');
  // One row a command, newest first. A reported check joins the run only when it names exactly
  // that command: "npm test" beside "npm test -- --run" may be two different things.
  const runs = $derived.by(() => {
    const byCommand = new Map<string, CheckRun>();
    for (const t of tests.slice().reverse()) {
      const command = same(t.label.replace(/^Ran /, ''));
      const seen = byCommand.get(command);
      if (seen) seen.runs++;
      else byCommand.set(command, { id: t.id, command, status: t.status, runs: 1, claim: reported.find(c => same(c.name) === command) });
    }
    return [...byCommand.values()];
  });
  const RECENT = 3;
  const older = $derived(Math.max(0, runs.length - RECENT));
  const failuresFirst = <T,>(rows: T[], failed: (row: T) => boolean) => [...rows.filter(failed), ...rows.filter(r => !failed(r))];
  const shownRuns = $derived(failuresFirst(showOlder ? runs : runs.slice(0, RECENT), r => r.status === 'error'));
  const joined = $derived(new Set(runs.flatMap(r => r.claim ? [r.claim.name] : [])));
  const checks = $derived(failuresFirst(reported.filter(c => !joined.has(c.name)), c => c.state === 'fail'));
  const passing = $derived(checks.filter(c => c.state === 'pass').length);
  const failing = $derived(checks.filter(c => c.state === 'fail').length);
</script>

<section data-side-checks>
  <h3 class="cv-overview-heading mb-1">Local checks</h3>
  <div role="region" aria-label="Local checks">
    {#if board?.mismatches?.length}
      <div class="mt-1 mb-2 grid gap-1" role="status">
        <span class="flex items-center gap-1.5 font-medium text-ink"><Icon name="triangle-alert" size={14} class="text-warn" />Claim not backed by evidence</span>
        {#each board.mismatches as mismatch}<p class="selectable break-words text-ink-2">{mismatch}</p>{/each}
      </div>
    {/if}
    {#if runs.length}
      {#if checks.length}<p class="checks-caption">Ran in this session</p>{/if}
      <LocalChecks runs={shownRuns} {onJump} />
      {#if older > 0}
        <button type="button" class="older-checks" aria-expanded={showOlder} onclick={() => expandedSession = showOlder ? null : session?.id ?? 'local'}>{showOlder ? 'Show fewer' : `Show ${older} older ${older === 1 ? 'command' : 'commands'}`}<Icon name={showOlder ? 'chevron-up' : 'chevron-down'} size={12} /></button>
      {/if}
    {/if}
    {#if checks.length}
      <p class="checks-caption" class:mt-2={runs.length > 0}>
        <span>Reported by {agentName(session?.agent)}</span>
        <TimeAgo at={board?.updatedAt} hint={stale ? "An older report: the agent may have moved on" : "When the agent last reported these checks"} />
        {#if !failing}<span class="num ml-auto">{passing}/{checks.length} passed</span>{/if}
      </p>
      <LocalChecks {checks} {live} />
    {/if}
    {#if !runs.length && !checks.length}<p class="text-faint">No local checks reported or test commands in loaded history.</p>{/if}
  </div>
</section>

<style>
  section, [role="region"] { min-width: 0; }
  .checks-caption { display: flex; align-items: baseline; gap: 8px; font-size: 12px; line-height: 20px; color: var(--color-faint); }
  .older-checks { display: inline-flex; align-items: center; gap: 4px; margin-left: 24px; padding: 2px 0; font-size: 12px; line-height: 20px; color: var(--color-faint); }
  .older-checks:hover { color: var(--color-ink); }
  .older-checks:focus-visible { outline: 2px solid var(--color-accent); outline-offset: 2px; border-radius: 2px; }
</style>
