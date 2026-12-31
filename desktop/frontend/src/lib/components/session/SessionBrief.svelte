<script lang="ts">
  import { untrack } from 'svelte';
  import { IssueBrief } from '@bindings/desktop/linearservice';
  import { store } from '$lib/store.svelte';
  import { ssh } from '$lib/ssh.svelte';
  import { nav } from '$lib/nav.svelte';
  import { work } from '$lib/work.svelte';
  import { touchSurface } from '$lib/touchsurface';
  import { workerActivities, workerDeliveryLabel } from '../work/workerActivity';
  import { plainInline } from '$lib/answerblocks';
  import Icon from '../Icon.svelte';
  import Button from '../Button.svelte';
  import SessionDev from './SessionDev.svelte';

  let { sessionId }: { sessionId: string } = $props();
  const session = $derived(store.sessionById(sessionId));
  const devSession = $derived(session?.agentTabParent ? store.sessionById(session.agentTabParent) : session);
  const issue = $derived(session?.issue ?? '');
  const phone = touchSurface();
  // The branch is only a hint to refresh the desktop index if manager
  // notifications are off. Match the session to a recorded launch below.
  const localWorker = $derived(!phone && !issue && session?.branch?.startsWith('lola-work/'));
  $effect(() => {
    if (!localWorker || !store.alive) return;
    const version = store.status?.workVersion;
    untrack(() => {
      if (!work.loaded || (version && version > work.data.version)) void work.refresh();
    });
  });
  const worker = $derived.by(() => {
    if (!localWorker || !session || !work.loaded || work.readError) return;
    const { project, branch } = session;
    const t = work.data.tickets.find(t => t.attempts && t.sessions.includes(sessionId) && t.projects.includes(project));
    if (!t) return;
    const events = work.data.events.filter(e => e.ticket === t.id);
    const attempt = workerActivities(events,work.byID,new Map()).sessions.get(sessionId);
    return attempt?.branch && attempt.branch === branch ? attempt : undefined;
  });
  function openTicket() {
    if (!worker) return;
    const { ticket } = worker;
    work.leave(() => {
      nav.goWork();
      work.go('ticket',ticket.manager,ticket.id,false);
    });
  }
  let loaded = $state<{ issue: string; title: string; description: string } | null>(null);
  let loading = $state(false);
  let failed = $state(false);
  let expanded = $state(false);
  let retry = $state(0);

  $effect(() => {
    const identifier = issue;
    sessionId; retry;
    let cancelled = false;
    loaded = null;
    expanded = false;
    failed = false;
    loading = !!identifier;
    if (identifier) {
      void IssueBrief(identifier).then(brief => {
        if (!cancelled) loaded = { issue: identifier, ...brief };
      }).catch(() => {
        if (!cancelled) failed = true;
      }).finally(() => {
        if (!cancelled) loading = false;
      });
    }
    return () => { cancelled = true; };
  });

  const current = $derived(loaded?.issue === issue ? loaded : null);
  const title = $derived(current?.title || worker?.ticket.title || session?.title || 'Session task');
  const opening = $derived(ssh.view(sessionId).items.find(item => item.human?.origin === 'initial' && !item.human.recalled)?.human?.text);
  const delivery = $derived.by(() => {
    if (!worker) return '';
    // Older launch records lack a mode. Only identify their explicit
    // local instruction, never infer permission from a branch or prompt.
    const mode = workerDeliveryLabel(worker);
    if (!mode && opening?.startsWith(`Work on local Lola ticket ${worker.ticket.id}. Keep the patch local for review. Do not publish, push, merge, or modify any tracker.`)) return 'Local only';
    return mode;
  });
  const taskOutline = $derived((session?.tasks ?? []).filter(task => task.kind === 'task' && task.author === 'user').map(task => task.text).join('\n'));
  // Task intent stays separate from progress summaries and the agent's latest response.
  const source = $derived(issue ? current?.description || '' : worker?.ticket.brief || opening || taskOutline);
  type Line = { mark: string; text: string };
  /** Paragraphs and list items, so a list still reads as one. */
  const lines = $derived.by(() => {
    const out: Line[] = [];
    let open = false;
    for (const raw of source.split('\n')) {
      const item = /^\s*(?:([-*+])|(\d+[.)]))\s+(?:\[[ xX]\]\s+)?(.+)$/.exec(raw);
      const text = plainInline(item ? item[3] : raw).trim();
      if (!text) { open = false; continue; }
      if (item) out.push({ mark: item[2] ?? '–', text });
      else if (open) out[out.length - 1].text += `\n${text}`;
      else out.push({ mark: '', text });
      open = !item;
    }
    return out;
  });
  const PREVIEW = 280;
  const long = $derived(lines.reduce((n, line) => n + line.text.length, 0) > PREVIEW);
  const shown = $derived.by(() => {
    if (!long || expanded) return lines;
    const out: Line[] = [];
    let left = PREVIEW;
    for (const line of lines) {
      if (line.text.length <= left) out.push(line);
      else {
        const cut = line.text.slice(0, left).replace(/\s+\S*$/, '');
        if (cut) out.push({ ...line, text: `${cut}…` });
        break;
      }
      left -= line.text.length;
    }
    return out;
  });
</script>

<section aria-label="Session task summary" data-side-brief>
  <div class="brief-copy">
    {#if worker}
      <div class="-ml-1.5 mb-1 flex flex-wrap items-center gap-x-2 gap-y-1">
        <Button variant="accent" size="xs" aria-label="Open {worker.ticket.id} in Work" onclick={openTicket}>
          <Icon name="list-checks" size={14}/>{worker.ticket.id}<Icon name="arrow-up-right" size={12}/>
        </Button>
        {#if delivery}
          <span class="text-sm text-ink-2">{delivery}{delivery==='Local only' && !session?.prNumber ? ' · No PR' : ''}</span>
        {/if}
      </div>
    {/if}
    <div class="brief-heading">
      <h3 class="cv-overview-heading">{title}</h3>
      {#if issue}
        <Button variant="accent" size="xs" aria-label="Open {issue} in Linear" title="Open in Linear"
          onclick={() => store.openURL(`https://linear.app/issue/${encodeURIComponent(issue)}`)}>{issue}<Icon name="external-link" size={12} /></Button>
      {/if}
    </div>
    {#if lines.length}
      <div class="brief-description selectable">
        {#each shown as line, i (i)}
          {#if line.mark}<div class="brief-item"><span class="num" aria-hidden="true">{line.mark}</span><p>{line.text}</p></div>
          {:else}<p>{line.text}</p>{/if}
        {/each}
      </div>
      {#if long}<Button size="xs" class="-ml-1.5 mt-1" aria-expanded={expanded} onclick={() => expanded = !expanded}>{expanded ? 'Show less' : 'Show more'}<Icon name={expanded ? 'chevron-up' : 'chevron-down'} size={12} /></Button>{/if}
    {:else if loading}
      <p class="brief-status" role="status">Loading task description…</p>
    {:else if failed}
      <div class="brief-status" role="status">Could not load the Linear description. <Button size="xs" onclick={() => retry++}>Retry</Button></div>
    {/if}
  </div>
  {#if devSession}<SessionDev session={devSession} />{/if}
</section>

<style>
  .brief-heading { display:flex;align-items:baseline;justify-content:space-between;gap:12px; }
  .brief-heading h3 { min-width:0; }
  .brief-description { display:grid;gap:4px;margin-top:4px;font-size:12px;line-height:20px;color:var(--color-ink-2);overflow-wrap:anywhere; }
  .brief-description p { min-width:0;white-space:pre-line; }
  .brief-item { display:grid;grid-template-columns:12px minmax(0,1fr);gap:4px; }
  .brief-item > span { color:var(--color-faint); }
  .brief-status { margin-top:4px;font-size:12px;line-height:18px;color:var(--color-faint); }
</style>
