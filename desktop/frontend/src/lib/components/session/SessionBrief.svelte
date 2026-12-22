<script lang="ts">
  import { IssueBrief } from '@bindings/desktop/linearservice';
  import { store } from '$lib/store.svelte';
  import { ssh } from '$lib/ssh.svelte';
  import { plainInline } from '$lib/answerblocks';
  import Icon from '../Icon.svelte';
  import Button from '../Button.svelte';
  import SessionDev from './SessionDev.svelte';

  let { sessionId }: { sessionId: string } = $props();
  const session = $derived(store.sessionById(sessionId));
  const devSession = $derived(session?.agentTabParent ? store.sessionById(session.agentTabParent) : session);
  const issue = $derived(session?.issue ?? '');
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
  const title = $derived(current?.title || session?.title || 'Session task');
  const opening = $derived(ssh.view(sessionId).items.find(item => item.human?.origin === 'initial' && !item.human.recalled)?.human?.text);
  const taskOutline = $derived((session?.tasks ?? []).filter(task => task.kind === 'task' && task.author === 'user').map(task => task.text).join('\n'));
  // Task intent stays separate from progress summaries and the agent's latest response.
  const source = $derived(issue ? current?.description || '' : opening || taskOutline);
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
