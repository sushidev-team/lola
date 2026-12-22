<script lang="ts">
  import Icon from "$lib/components/Icon.svelte";
  // Outside Recents the roster is stable: the order is config project order,
  // then when a session first appeared, then its id, and never state or recency, so a row stays
  // where you learned it was. store.sessions sorts attention first, which is why this does not
  // use it.
  //
  // A row is two lines, 48px whatever its state, so no status change moves the list: the title, then
  // the issue, ONE status phrase and the pull request. A click opens the session, and never closes
  // one: nav.openSession is idempotent.
  //
  // Reads the store itself, as a leaf: a container computing rows and passing them down does not
  // re-render on the daemon push in the production WKWebView.
  import { tick, untrack } from "svelte";
  import { cubicOut } from "svelte/easing";
  import { makeScope } from "$lib/scope";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { reviewWorkspace } from "$lib/reviewworkspace.svelte";
  import { ssh, sshClock } from "$lib/ssh.svelte";
  import { sessionMenu } from "$lib/sessionmenu.svelte";
  import { endedLine, lastTurnStopped } from "$lib/sessionview";
  import { recentSessionGroups, sidebarRosterGroups, rosterMark, rosterOwner, rosterPhrase, endedMark, UNREAD_LABEL } from "$lib/roster";
  import { stageFor, planStage } from "$lib/stage";
  import { isChord } from "$lib/keys";
  import { tooltip } from "$lib/tooltip";
  import { talk } from "$lib/talk.svelte";
  import { fluidAgo } from "$lib/time";
  import Button from "./Button.svelte";
  import Chevron from "./Chevron.svelte";
  import StateGlyph from "./StateGlyph.svelte";
  import HubChip from "./HubChip.svelte";

  // Asked again whenever a session leaves the list, since that is when one becomes ended, and now
  // and then for the ones that age out. A respawned id is live again, so it is not listed twice.
  const liveCount = $derived(store.rosterSessions.length);
  // Made here and read by the rows, because a view created by the reaction reading it is not
  // tracked by that reaction, and a row would then not see its own draft until the next push.
  const views = $derived(new Map(store.rosterSessions.map((s) => [s.id, ssh.view(s.id)])));
  $effect(() => {
    liveCount;
    void talk.loadEnded();
    const t = setInterval(() => void talk.loadEnded(), 60_000);
    return () => clearInterval(t);
  });
  const ended = $derived(talk.endedList().filter((e) => !store.sessionById(e.id)));
  const minute = $derived(Math.floor(sshClock.now / 60_000) * 60_000);
  const groups = $derived(sidebarRosterGroups(nav.recents ? minute : undefined));
  const scope = $derived(makeScope(nav.scopeNames, store.projects) ?? (() => true));
  const filteredEnded = $derived.by(() => {
    if (nav.triage !== 'Ended') return [];
    const query = nav.sidebarQuery.trim().toLowerCase();
    return ended.filter(e => scope(e) && `${e.title} ${e.issue} ${e.id}`.toLowerCase().includes(query));
  });
  const endedGroups = $derived(nav.recents ? recentSessionGroups(filteredEnded, minute)
    : [{ key: 'ended', label: 'Ended', rows: filteredEnded }]);
  // Tickets being started: listed first, since no session exists to sort them by yet.
  const starting = $derived(nav.recents || nav.triage === 'Ended' ? [] : store.starting.filter((t) => scope(t)));
  let root = $state<HTMLElement>();
  let focusSeen = untrack(() => nav.sidebarFocus);
  $effect(() => {
    const request = nav.sidebarFocus;
    if (request === focusSeen) return;
    focusSeen = request;
    void tick().then(() => {
      const rows = root?.querySelectorAll<HTMLButtonElement>('[data-roster-row]:not([hidden] *), [data-roster-ended]');
      const selected = rosterOwner(nav.selectedId);
      const picked = Array.from(rows ?? []).find(el => el.dataset.rosterRow === selected || el.dataset.rosterEnded === selected) ?? rows?.[0];
      picked?.focus();
      picked?.scrollIntoView?.({ block: 'nearest' });
      if (!picked) document.querySelector<HTMLButtonElement>('[aria-label="Filter sessions"]')?.focus();
    });
  });
  function navigate(event: KeyboardEvent) {
    if (isChord(event)) return;
    const buttons = Array.from(root?.querySelectorAll<HTMLButtonElement>('[data-roster-row]:not([hidden] *), [data-roster-ended]') ?? []);
    const at = buttons.indexOf(event.target as HTMLButtonElement);
    if (at < 0) return;
    const next = event.key === 'ArrowDown' ? at + 1 : event.key === 'ArrowUp' ? at - 1 : event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1 : null;
    if (next == null) return;
    event.preventDefault(); event.stopPropagation();
    const button = buttons[Math.max(0, Math.min(buttons.length - 1, next))];
    if (nav.recents) {
      // Opening moves a recent row to the top. Arrow through choices, then Enter opens one.
      button?.focus();
      return;
    }
    if (button) {
      nav.openSession(button.dataset.rosterRow || button.dataset.rosterEnded || '', true);
      void tick().then(() => {
        const target = Array.from(root?.querySelectorAll<HTMLButtonElement>('[data-roster-row]:not([hidden] *), [data-roster-ended]') ?? []).find(el => el.dataset.rosterRow === nav.focusedTerm || el.dataset.rosterEnded === nav.focusedTerm);
        target?.focus(); target?.scrollIntoView?.({ block: 'nearest' });
      });
    }
  }
  // Line 2 and the ages are minutes old at their freshest, so the shared one-second clock is more
  // than they need, but it costs nothing extra to read and it stops when nobody does.
  const now = $derived(sshClock.now);
  const open = $derived(rosterOwner(nav.focusedTerm || nav.selectedId));

  let collapsed = $state(new Set<string>());
  function toggleGroup(key: string) {
    const next = new Set(collapsed);
    if (next.has(key)) next.delete(key); else next.add(key);
    collapsed = next;
  }
  // Search opens groups once per query change; a user can still fold results.
  $effect(() => { if (nav.sidebarQuery.trim()) collapsed = new Set(); });

  const PHRASE_CLS = { orange: "text-orange", bad: "text-bad", faint: "" };

  // A choice made elsewhere (⌘J, the palette, start-up) brings its row into view.
  $effect(() => {
    const id = open;
    void tick().then(() => Array.from(root?.querySelectorAll<HTMLElement>('[data-roster-row]') ?? [])
      .find((el) => el.dataset.rosterRow === id)?.scrollIntoView?.({ block: 'nearest' }));
  });

  // A session that just started opens its own room. One that a filter or a fold brings back is not news.
  const known = new Set<string>();
  $effect(() => {
    const ids = store.rosterSessions.map((s) => s.id);
    void tick().then(() => ids.forEach((id) => known.add(id)));
  });
  function arrive(node: HTMLElement, id: string) {
    const still = !known.size || known.has(id) || !node.animate || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    const height = node.offsetHeight;
    return { duration: still ? 0 : 180, easing: cubicOut, css: (t: number) => `height:${t * height}px;opacity:${t};overflow:hidden` };
  }
</script>

{#snippet timeHeading(label: string)}
  <div class="sidebar-project-heading"><h2>{label}</h2></div>
{/snippet}

<nav bind:this={root} class="sidebar-roster" aria-label="Sessions">
  {#each starting as t (t.issue)}
    <div class="sidebar-session-item" role="status" data-roster-starting={t.issue}>
      <div class="sidebar-session-row">
        <span class="sidebar-state-mark text-accent"><Icon name="loader-circle" size={14} class="animate-loading-ring motion-reduce:animate-none" /></span>
        <span class="sidebar-session-title"><span class="sidebar-session-name">{t.title || t.issue}</span></span>
        <span class="sidebar-session-meta"><span class="sidebar-session-phrase">{t.title ? `${t.issue} · ` : ''}Starting in {store.displayNameFor(t.project)}…</span></span>
      </div>
    </div>
  {/each}
  {#each groups as g (g.key)}
    {#if g.rows.length}
      <section aria-label={g.label}>
        {#if nav.recents}
          {@render timeHeading(g.label)}
        {:else}
          <div class="sidebar-project-heading">
            <h2 class="min-w-0 flex-1">
              <Button variant="bare" size="xs" class="sidebar-group-toggle" aria-expanded={!collapsed.has(g.key)} aria-controls={`roster-group-${g.key}`} onclick={() => toggleGroup(g.key)}>
                <Chevron open={!collapsed.has(g.key)} class="text-faint" />
                <span class="min-w-0 truncate">{g.label}</span><span class="num sidebar-project-count">{g.rows.length}</span>
              </Button>
            </h2>
          </div>
        {/if}
        <div id={nav.recents ? undefined : `roster-group-${g.key}`} hidden={!nav.recents && collapsed.has(g.key)}>
        {#each g.rows as s (s.id)}
          {@const mark = rosterMark(s, nav.seenAt(s.id))}
          {@const phrase = rosterPhrase(s, now, !!talk.state(s.id)?.queueHeld || lastTurnStopped(views.get(s.id)?.items))}
          {@const title = s.title || s.branch || s.issue || (s.status === 'shell' ? 'Shell' : 'Session')}
          {@const issue = s.issue && s.issue !== title ? s.issue : ''}
          {@const place = s.issue ? '' : s.location === 'ssh' ? 'SSH' : s.location === 'temporary' ? 'Temporary shell' : ''}
          {@const projectLabel = nav.recents && s.project ? store.displayNameFor(s.project) : ""}
          {@const waited = mark.glyph === "◉" ? fluidAgo(s.agentStateSince as unknown as string, now).text : ""}
          {@const review = mark.glyph === 'review' && !!s.prNumber && !s.prStale}
          <div in:arrive={s.id} class="sidebar-session-item" class:selected={open === s.id} class:has-pr={!!s.prNumber} class:dev-active={!!s.devActive} class:settled={(mark.glyph === '○' && !mark.unread) || mark.glyph === '✕' || mark.glyph === 'done'}>
          <button
            type="button"
            class="sidebar-session-row"
            aria-current={open === s.id ? "true" : undefined}
            use:tooltip={{ text: [s.title || s.issue || s.id, [issue, mark.glyph === '◐' && phrase.text !== 'Working' ? 'Working' : '', phrase.text, waited && `waiting ${waited}`, mark.unread && UNREAD_LABEL.toLowerCase()].filter(Boolean).join(' · '), phrase.detail].filter(Boolean).join("\n") }}
            onkeydown={navigate}
            data-roster-row={s.id}
            onclick={() => nav.openSession(s.id)}
            oncontextmenu={(e) => { nav.select(s.id); sessionMenu.open(s.id, e); }}
          >
            <span class="sidebar-state-mark" role="img" aria-label={mark.label}><StateGlyph class="sidebar-status-icon" glyph={mark.glyph} label={mark.label} cls={mark.cls} /></span>
            <span class="sidebar-session-title">
              <span class="sidebar-session-name">{title}</span>
              {#if views.get(s.id)?.hasDraft}<span class="shrink-0 self-center text-faint" role="img" aria-label="Has a draft" data-draft-mark><Icon name="pencil" size={11} /></span>{/if}
              {#if mark.unread}<span class="size-1.5 shrink-0 self-center rounded-full bg-accent" role="img" aria-label={UNREAD_LABEL} data-unread-mark></span>{/if}
              {#if waited}<span class="sidebar-session-age num" title="Waiting for {waited}">{waited}</span>{/if}
            </span>
            <!-- In order of importance: what does not fit wraps out of the one line and is gone whole,
                 so nothing is ever cut down to a letter. The issue is drawn first and dropped first. -->
            <span class="sidebar-session-meta" data-roster-meta>
              {#if phrase.text}<span class="sidebar-session-phrase {PHRASE_CLS[phrase.tone]}" class:flexible={phrase.tone === 'faint'} data-roster-line>{#if phrase.failing}<Icon name="x" size={12} class="mr-1 -mt-0.5 text-bad" data-failing-mark />{/if}{phrase.text}</span>{/if}
              <!-- static: the row is itself a <button>, and a nested one would
                   steal its click; the Team view is a press on the chip in the session bar. -->
              {#if s.hub}<HubChip hub={s.hub} static class="max-w-[60%]" />{/if}
              {#if issue || place}<span class="sidebar-session-issue">{issue || place}</span>{/if}
              {#if projectLabel}<span class="sidebar-session-issue">{projectLabel}</span>{/if}
            </span>
          </button>
          {#if s.devActive || s.prNumber}
            <div class="sidebar-session-facts">
              {#if s.devActive}<span class="sidebar-dev-indicator" role="img" aria-label="Dev active" use:tooltip={{ text: 'Dev servers run here' }}><Icon name="globe" size={12} /></span>{/if}
              {#if s.prNumber}
                <span data-roster-pr>
                  {#if s.prUrl}
                    <Button variant="bare" size="xs" class="sidebar-pr-link" aria-label="Open pull request #{s.prNumber}"
                      title="Open pull request #{s.prNumber} on GitHub" onclick={() => store.openURL(s.prUrl)}><span class="num">#{s.prNumber}</span></Button>
                  {:else}<span class="sidebar-pr-label num">#{s.prNumber}</span>{/if}
                </span>
              {/if}
            </div>
          {/if}
          <div class="sidebar-session-actions">
            {#if review}
              <Button size="xs" class="text-ink!" aria-label="Review PR #{s.prNumber}" title="Review PR #{s.prNumber} in Lola" onclick={() => reviewWorkspace.open(s.id)}>Review</Button>
            {/if}
            <Button icon size="xs" aria-label="Actions for {s.title || s.issue || s.id}" aria-haspopup="menu" aria-expanded={sessionMenu.request?.id === s.id}
              title="Session actions" onclick={e => {
                const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
                nav.select(s.id);
                sessionMenu.open(s.id, e);
                if (e.detail === 0) sessionMenu.request = { id: s.id, x: rect.right, y: rect.bottom };
              }}>
              <Icon name="ellipsis" size={14} />
            </Button>
          </div>
          </div>
        {/each}
        </div>
      </section>
    {/if}
  {/each}

  {#each endedGroups as g (g.key)}
    {#if g.rows.length}
      <section aria-label={g.label}>
        {#if nav.recents}{@render timeHeading(g.label)}{/if}
        {#each g.rows as e (e.id)}
          {@const mark = endedMark(e)}
          <div class="sidebar-session-item settled" class:selected={open === e.id}>
          <button
            type="button"
            class="sidebar-session-row"
            aria-current={open === e.id ? "true" : undefined}
            title={e.title || e.id}
            onkeydown={navigate}
            data-roster-ended={e.id}
            onclick={() => nav.openSession(e.id)}
          >
            <span class="sidebar-state-mark" role="img" aria-label={mark.label}><StateGlyph class="sidebar-status-icon" glyph={mark.glyph} label={mark.label} /></span>
            <span class="sidebar-session-title"><span class="sidebar-session-name">{e.title || e.issue || e.id}</span></span>
            <span class="sidebar-session-meta"><span class="sidebar-session-phrase">{endedLine(e, now)}</span></span>
          </button>
          </div>
        {/each}
      </section>
    {/if}
  {/each}
  {#if !groups.some(g => g.rows.length) && !filteredEnded.length && !starting.length}
    <p class="px-2 py-1 text-sm text-faint" role="status">{!store.connected ? 'Connecting…'
      : !store.alive ? 'Sessions show here once the daemon runs.'
      : nav.sidebarQuery || nav.scoped ? 'No sessions match these filters.'
      : nav.triage === 'Ended' ? 'No ended sessions.'
      : nav.triage ? 'No sessions match this filter.' : 'No sessions yet.'}</p>
  {/if}
</nav>
