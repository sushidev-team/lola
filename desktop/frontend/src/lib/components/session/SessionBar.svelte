<script lang="ts">
  import HubChip from "$lib/components/HubChip.svelte";
  import Icon from "$lib/components/Icon.svelte";
  // Session identity and actions live here. Delivery details and Dev controls
  // live in the overview; the title hover card keeps checkout and agent facts.
  //
  // A fixed 44px with no wrap, so a chip arriving can never reflow the PTY below. Still the
  // window's drag band: every control here is a real button, which app.css opts out of it.
  //
  // Below 900px of main column the action goes into the session menu.
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { bestOf } from "$lib/bestof.svelte";
  import { sessionMenu } from "$lib/sessionmenu.svelte";
  import UsageCard from "../UsageCard.svelte";
  import { usageHeadline } from "$lib/usage";
  import { toMillis } from "$lib/time";
  import { agentName } from "$lib/ssh";
  import { isAgentless } from "$lib/sessionview";
  import { talk } from "$lib/talk.svelte";
  import { endedMark, rosterMark } from "$lib/roster";
  import { widthOf } from "./measure";
  import StateGlyph from "../StateGlyph.svelte";
  import Button from "../Button.svelte";
  import HoverCard from "../HoverCard.svelte";
  import ShareControl from "./ShareControl.svelte";

  let { sessionId, compact = false }: { sessionId: string; /** Too narrow for more than the title and its controls. */ compact?: boolean } = $props();

  const session = $derived(store.sessionById(sessionId));
  // A session that left the list has only its record, and nothing here can act on it.
  const ended = $derived(session ? undefined : talk.ended(sessionId));
  const owner = $derived(session?.agentTabParent ? store.sessionById(session.agentTabParent) ?? session : session);
  const title = $derived(owner?.title || owner?.branch || owner?.issue || ended?.title || ended?.issue || "Session");
  const issue = $derived(owner?.issue || ended?.issue || "");
  // The roster row's own mark, so opening a session never changes what its state looks like.
  const mark = $derived(owner ? rosterMark(owner) : ended ? endedMark(ended) : null);
  const agentless = $derived(!!session && isAgentless(session));
  // Only a session lola owns can be shared: not a plain shell, a stack, or a borrowed directory.
  const shareable = $derived(!!session && !agentless && !session.stack && (!session.location || session.location === "worktree"));

  let width = $state(0);
  // 0 means not measured yet, which is the wide layout: never narrow a bar on a guess.
  const narrow = $derived(width > 0 && width < 880);
  const tight = $derived(width > 0 && width < 440);
  const usageShown = $derived(!!session?.usage && !compact);

  const hoverRows = $derived.by<[string, string][]>(() => {
    const s = session;
    if (!s) return [];
    const rows: [string, string][] = [];
    if (tight && issue) rows.push(["Issue", issue]);
    if (!agentless) rows.push(["Agent", agentName(s.agent)]);
    if (s.model) rows.push(["Model", s.model]);
    if (s.branch) rows.push(["Branch", s.branch]);
    if (s.worktree) rows.push([s.location === "main" ? "Checkout" : "Worktree", s.worktree]);
    if (s.sandbox) rows.push(["Sandbox", s.sandbox]);
    if (s.ports?.length) rows.push(["Ports", `:${s.ports.join(", :")}`]);
    if (s.firstSeen && Number.isFinite(toMillis(s.firstSeen as unknown as string))) rows.push(["Started", new Date(toMillis(s.firstSeen as unknown as string)).toLocaleString()]);
    return rows;
  });

  // Conflicts first, because nothing else on this list stops a merge. One at most, never solid.
  // Revive is not here: the footer owns it in every view, composer and strip alike, and it is that
  // state's focal point, so a second one up here would only compete with it.
  const action = $derived.by<{ label: string; run: () => void; loading?: boolean } | null>(() => {
    const s = session;
    if (!s) return null;
    if (s.delivery === "merge_conflict" || s.status === "merge_conflict") {
      return { label: "Resolve conflicts", run: () => store.resolveConflict(s.id), loading: store.resolvePending[s.id] };
    }
    if (s.bestOf && !s.bestOf.winner) return { label: "Compare attempts", run: () => bestOf.open(s.id) };
    return null;
  });

</script>

<div class="grid h-full min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-center gap-2" {@attach widthOf((w) => (width = w))} data-session-bar>

  <div class="flex min-w-0 items-center gap-3">
    <HoverCard class="flex min-w-0 items-baseline gap-2 outline-none">
      {#snippet card()}
        <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1" data-session-facts>
          {#each hoverRows as [k, v] (k)}
            <dt class="text-faint">{k}</dt>
            <dd class="min-w-0 break-all text-ink">{v}</dd>
          {/each}
        </dl>
        {#if session?.usage && !usageShown}<div class="mt-2 border-t border-edge pt-2" data-session-usage><UsageCard usage={session.usage} agent={false} /></div>{/if}
      {/snippet}
      {#if mark}<span class="grid size-4 shrink-0 place-items-center self-center" role="img" aria-label={mark.label} data-session-mark><StateGlyph class="sidebar-status-icon" glyph={mark.glyph} label={mark.label} cls={mark.cls} /></span>{/if}
      {#if issue && !tight}<span class="selectable shrink-0 text-sm text-faint">{issue}</span>{/if}
      {#if owner}
        <Button variant="bare" size="xs" class="h-auto! min-w-0 shrink! truncate px-0! text-[13px]! font-medium text-ink" title="Rename session" onclick={() => nav.openOverlay("rename-session", owner.id)}>
          <span class="min-w-0 truncate">{title}</span>
        </Button>
      {:else}
        <span class="min-w-0 truncate font-medium text-ink">{title}</span>
      {/if}
    </HoverCard>
    {#if session?.hub}<HubChip hub={session.hub} class="max-w-[16rem]" />{/if}
    {#if ended}<span class="min-w-0 truncate text-sm text-faint" data-ended-tag>Ended{#if ended.reason}{" · "}{ended.reason}{/if}</span>{/if}
    <!-- Beside the title, because these act on this session; the far end is about the account. -->
    <span class="-ml-1 flex shrink-0 items-center gap-0.5">
      {#if shareable}<ShareControl {sessionId} />{/if}
      {#if session}<Button icon size="xs" aria-label="Session actions" aria-haspopup="menu" title="Session actions" onclick={(e) => sessionMenu.open(sessionId, e)}><Icon name="ellipsis" size={14} /></Button>{/if}
    </span>
    {#if usageShown && session?.usage}
      <HoverCard class="num inline-flex shrink-0 items-center gap-1 text-sm whitespace-nowrap text-faint outline-none">
        {#snippet card()}<UsageCard usage={session.usage!} />{/snippet}
        {#if session.usage.burning}<Icon name="flame" size={13} class="text-orange" role="img" aria-label="Burning tokens fast" aria-hidden={false} />{/if}
        {usageHeadline(session.usage)}
      </HoverCard>
    {/if}
  </div>

  <div class="flex shrink-0 items-center gap-3 pr-1">
    {#if action && !narrow}
      <Button variant="secondary" size="xs" loading={action.loading} onclick={action.run} data-session-action>{action.label}</Button>
    {/if}
  </div>
</div>
