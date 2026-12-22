<script lang="ts">
  // One chronological turn. Older ones fold to the ask and the answer's first words, and mount
  // no rows, and an off-screen one becomes a placeholder of its measured height. What a person opened
  // lives on the feed and the view, not in here, so nothing is lost when this stops rendering its rows.
  import { store } from "$lib/store.svelte";
  import { agentName } from "$lib/ssh";
  import { tooltip } from "$lib/tooltip";
  import { feed } from "$lib/feed.svelte";
  import { ssh } from "$lib/ssh.svelte";
  import { answerRowId, foldLabel, turnAsk, turnFiles, turnParts, workLabel, type StoryRow as StoryRowData, type Turn } from "$lib/turns";
  import { plainInline } from "$lib/answerblocks";
  import Chevron from "../Chevron.svelte";
  import Icon from "../Icon.svelte";
  import StoryRow from "./StoryRow.svelte";
  import CatchUp from "./CatchUp.svelte";
  import ActivityLog from "./ActivityLog.svelte";
  import { untrack } from "svelte";


  let {
    sessionId,
    turn,
    folded = false,
    afterFolded = false,
    pinned = false,
    live = false,
    latest = false,
    chars = 72,
    showHost = false,
    cursor = "",
    catchUpRow = "",
    catchUpWords = "",
    fresh,
    observe,
  }: {
    sessionId: string;
    turn: Turn;
    folded?: boolean;
    /** The turn above is folded too: a run of these reads as one list, not as turns apart. */
    afterFolded?: boolean;
    /** Keep the rows mounted whatever the scroll position says: a jump is on its way, or it is the tail. */
    pinned?: boolean;
    /** The newest turn of an agent that can still speak, so its last word is not an answer yet. */
    live?: boolean;
    /** The newest turn of the story, whose receipt keeps its actions out. */
    latest?: boolean;
    chars?: number;
    showHost?: boolean;
    cursor?: string;
    catchUpRow?: string;
    catchUpWords?: string;
    fresh?: (id: string) => boolean;
    observe?: (el: HTMLElement, cb: (near: boolean) => void) => () => void;
  } = $props();

  const session = $derived(store.sessionById(sessionId));
  const f = $derived(feed.view(sessionId));
  const view = $derived(ssh.view(sessionId));
  let el = $state<HTMLElement | null>(null);
  let near = $state(true);
  let height = $state(0);

  $effect(() => {
    if (!el || !observe) return;
    const node = el;
    return observe(node, (isNear) => {
      if (isNear) {
        near = true;
        return;
      }
      // A selection is someone's work, and unmounting its rows would drop it.
      if (window.getSelection?.()?.containsNode?.(node, true)) return;
      height = node.getBoundingClientRect().height;
      near = false;
    });
  });

  const mounted = $derived(near || pinned);
  const answerId = $derived(answerRowId(turn, live));
  const parts = $derived(turnParts(turn.rows, 0, !live, f.standing));
  // History may arrive folded; once a row is presented, later events cannot hide it.
  // Keep this on the feed so virtualization and session navigation preserve the decision.
  $effect(() => {
    if (!mounted || folded) return;
    const shown = parts;
    const id = turn.id;
    untrack(() => {
      f.standing.add(`turn-${id}`);
      for (const part of shown) if (part.kind === "row") f.standing.add(part.row.id);
    });
  });
  // A human message can only open a turn.
  const person = $derived.by(() => {
    const first = parts[0];
    return first?.kind === "row" && (first.row.kind === "you" || first.row.kind === "terminal") ? first.row : undefined;
  });
  const replyTo = $derived.by(() => {
    if (!answerId || !person) return;
    if (person.kind === "you" && (!person.item.human?.delivered || person.item.human.recalled || person.item.human.returned)) return;
    const line = turnAsk(turn);
    if (line) return { id: person.id, quote: line.length > 160 ? line.slice(0, 159).trimEnd() + "…" : line };
  });
  const receipt = $derived.by(() => {
    const last = parts[parts.length - 1];
    return last?.kind === "row" && last.row.kind === "receipt" ? last.row : undefined;
  });
  // Join only adjacent answer + receipt; intervening events keep their chronology.
  const joinedReceipt = $derived(!!receipt && !!answerId && turn.rows.at(-2)?.id === answerId);
  const agentParts = $derived.by(() => {
    const visible = parts.filter(p => !(p.kind === "row" && (p.row === person || p.row === receipt)));
    // In a finished turn the work stack is evidence for the answer. Move only that
    // adjacent pair; leave interruptions, failures and catch-up boundaries in order.
    const index = visible.findIndex(p => p.kind === "row" && p.row.id === answerId);
    const work = visible[index - 1];
    if (work?.kind === "work" && !work.failed && !work.rows.some(r => r.id === catchUpRow) && answerId !== catchUpRow) {
      [visible[index - 1], visible[index]] = [visible[index], work];
    }
    return visible;
  });
  const opener = $derived(agentParts[0]?.kind === "row" && (agentParts[0].row.kind === "origin" || (agentParts[0].row.kind === "moment" && agentParts[0].row.item.system?.kind === "handoff")) ? agentParts[0].row : undefined);
  const files = $derived(receipt ? turnFiles(turn.rows) : undefined);
  // Anchor long stretches of activity to the clock without adding metadata to every call.
  const timedRows = $derived.by(() => {
    const ids = new Set<string>();
    let last = person?.at || (answerId ? turn.rows[0]?.at : 0) || 0;
    for (const row of turn.rows) {
      if (row.at > 0 && (!last || row.at - last >= 5 * 60_000)) {
        ids.add(row.id);
        last = row.at;
      }
    }
    return ids;
  });
  // Keep chronology while grouping each progress note with the work that follows it.
  function workSteps(rows: StoryRowData[]) {
    const groups: StoryRowData[][] = [];
    for (const row of rows) {
      if (!groups.length || row.kind === "prose") groups.push([]);
      groups[groups.length - 1].push(row);
    }
    return groups;
  }
  // A cursor or a jump landing inside a fold opens it for good, or the row it names is not there.
  $effect(() => {
    if (!cursor) return;
    for (const p of parts) {
      for (const row of p.kind === "work" ? p.rows : [p.row]) {
        if (p.kind === "work" && (row.id === cursor || row.ids.includes(cursor))) f.expanded.add(p.id);
        if (row.kind === "run" && row.items.some(item => item.id === cursor)) f.expanded.add(row.id);
      }
    }
  });
</script>

{#snippet timestamp(at: number)}
  {#if Number.isFinite(at) && at > 0}
    {@const date = new Date(at)}
    <time class="cv-time" datetime={date.toISOString()} title={date.toLocaleString()}>{date.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}</time>
  {/if}
{/snippet}

{#snippet rowBody(row: StoryRowData, nested = false)}
    <div
      data-row={row.id}
      data-kind={row.kind}
      class="-mx-2 scroll-mt-2 rounded-sm px-2 {row.id === answerId ? 'cv-result' : ''} {row !== person && fresh?.(row.id) ? 'cv-arrive' : ''} {cursor === row.id ? 'bg-sel/30' : ''}"
    >
      <StoryRow active={live && row.id === turn.rows.at(-1)?.id} {sessionId} {row} {chars} {showHost} {nested} role={row.id === answerId ? "answer" : "narration"} {latest} showReceiptClock={!(joinedReceipt && row === receipt)} files={row.kind === "receipt" ? files : undefined} />
    </div>
{/snippet}

{#snippet rowView(row: StoryRowData, nested = false, gap = row.gap)}
  {#if row.id === catchUpRow}<div class="py-4"><CatchUp words={catchUpWords} /></div>{/if}
  <div class="relative" class:cv-answer-surface={row.id === answerId} style="margin-top:{gap}px">
    {#if row.id === answerId}
      <div class="cv-speaker cv-answer-byline" data-agent-speaker>
        <Icon name="message-square-text" size={14} />
        <strong>{agentName(session?.agent)}</strong>
        {@render timestamp(row.at || receipt?.at || 0)}
        {#if replyTo}
          {@const { id, quote } = replyTo}
          <button type="button" class="cv-reply-link" aria-label={`Jump to your message: ${quote}`} use:tooltip={{ heading: "Your request", text: quote }}
            onclick={() => view.jump = { block: `item:${id}`, n: (view.jump?.n ?? 0) + 1 }}>
            <Icon name="undo-2" size={13} />
          </button>
        {/if}
      </div>
    {:else if timedRows.has(row.id) && row.kind !== "receipt"}
      <div class="cv-work-time">{@render timestamp(row.at)}</div>
    {/if}
    {@render rowBody(row, nested)}
  </div>
{/snippet}

<div
  bind:this={el}
  data-turn={turn.id}
  style="margin-top:{folded && afterFolded ? 4 : turn.gap}px;{mounted ? '' : `height:${height}px`}"
>
  <!-- A folded turn far off screen is a placeholder too: a long story is hundreds of folds. -->
  {#if folded && mounted}
    {@const ask = turnAsk(turn)}
    {@const label = foldLabel(turn)}
    <!-- Only a person can supply the request in a folded turn. -->
    {@const theirs = turn.rows[0]?.kind === "you" || turn.rows[0]?.kind === "terminal"}
    {@const did = label && label !== ask ? plainInline(label) : workLabel(turn.rows)}
    <div class="relative">
      <!-- Opening the whole row also reveals its receipt actions. -->
      <button
        type="button"
        class="cv-fold group -mx-2 min-h-[26px] w-[calc(100%+16px)] items-center rounded-sm px-2 text-left text-sm text-ink-2 hover:bg-sel/30 focus-visible:-outline-offset-1"
        aria-expanded={false}
        title={ask || undefined}
        onclick={() => f.expanded.add(`turn-${turn.id}`)}
        data-turn-fold
      >
        <span class="flex min-w-0 items-center gap-1.5">
          <span class="min-w-0 truncate">{did || (theirs ? "" : ask)}</span>
          <span class="grid shrink-0 place-items-center text-faint group-hover:text-ink"><Chevron /></span>
          {#if turn.meta}<span class="num text-sm whitespace-nowrap text-faint">{turn.meta}</span>{/if}
        </span>
        <span class="cv-fold-ask min-w-0 truncate" data-turn-ask>{theirs ? ask : ""}</span>
      </button>
    </div>
  {:else if mounted}
    {#if person && person.id === catchUpRow}<div class="py-4"><CatchUp words={catchUpWords} /></div>{/if}
    <div class="cv-turn relative">
      {#if person}
        <div class="cv-person">
          <div class="cv-speaker">
            <strong>You</strong>
            {@render timestamp(person.at)}
            {#if person.kind === "terminal"}<span class="cv-source-badge">Terminal</span>
            {:else if person.kind === "you" && person.item.human?.origin === "preview" && !person.item.human.recalled}
              <span class="cv-message-source">Preview comment · {person.item.human.delivered ? "Delivered" : "Queued"}</span>
            {/if}
          </div>
          {@render rowBody(person)}
        </div>
      {/if}
      <div class="cv-agent">
        {#if opener}<div class="mb-4">{@render rowView(opener, false, 0)}</div>{/if}
        {#each agentParts as part, i (part.kind === "row" ? part.row.id : part.id)}
          <div class="cv-turn-part">
          {#if part.kind === "row" && part.row === opener}
            <!-- System origin precedes the agent identity. -->
          {:else if part.kind === "row"}
            {@render rowView(part.row, false, i === 0 ? 0 : part.row.gap)}
          {:else}
            <div class="cv-work-flat" style="margin-top:{i === 0 ? 0 : Math.max(12, part.rows[0].gap)}px">
              {#if !f.expanded.has(part.id) && part.rows.some(row => row.id === catchUpRow)}<div class="py-4"><CatchUp words={catchUpWords} /></div>{/if}
              {#if !f.expanded.has(part.id) && timedRows.has(part.rows[0].id)}<div class="cv-work-time">{@render timestamp(part.rows[0].at)}</div>{/if}
              <ActivityLog {sessionId} id={part.id} rows={part.rows} failed={part.failed}>
              {#each workSteps(part.rows) as step (step[0].id)}
                <section class="cv-work-step" aria-label="Work log entry">
                  {#each step as row (row.id)}
                    {@render rowView(row, true, 0)}
                  {/each}
                </section>
              {/each}
              </ActivityLog>
            </div>
          {/if}
          </div>
        {/each}
      </div>
      {#if receipt}<div class="cv-turn-end" class:cv-result-footer={joinedReceipt}>{@render rowView(receipt, false, joinedReceipt ? 0 : receipt.gap)}</div>{/if}
    </div>
  {/if}
</div>
