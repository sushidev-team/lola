<script lang="ts" module>
  import { work } from "$lib/work.svelte";
  import { nav } from "$lib/nav.svelte";
  import { SvelteSet } from 'svelte/reactivity';
  // Commits whose failing checks a person already sent, for the life of the window: the panel remounts
  // with every session switch and must not offer the same message twice.
  const ciAsked = new SvelteSet<string>();
</script>

<script lang="ts">
  import { DaemonService } from '@bindings/desktop';
  import { readPRReadiness } from '$lib/prreadiness';
  import type { PRReadinessData } from '@bindings/internal/protocol';
  import type { SessionInfo } from '$lib/store.svelte';
  import { store } from '$lib/store.svelte';
  import { confirm } from '$lib/confirm.svelte';
  import { appLabel } from '$lib/stackapps';
  import { tooltip } from '$lib/tooltip';
  import Icon from '../Icon.svelte';
  import Skeleton from '../Skeleton.svelte';
  import type { IconName } from '$lib/icons';
  import Button from '../Button.svelte';
  import Tabs from '../Tabs.svelte';
  import Select from '../Select.svelte';
  import { untrack } from 'svelte';
  import { slide } from 'svelte/transition';
  import { touchSurface } from '$lib/touchsurface';
  import { fixRequest } from '$lib/prchecks';
  import { isAgentless } from '$lib/sessionview';
  import { agentName } from '$lib/ssh';
  import { talk } from '$lib/talk.svelte';

  // `can` answers whether this client may send a command; a control it may not send is not drawn.
  // `hideMerge` leaves the merge controls to the host (the phone's sticky bar owns the one merge CTA);
  // `heading = false` drops the "PR status" title. Both default to the desktop's layout.
  // `onunknown` (phone only) tells the host when GitHub could not be read, so its merge button can say so.
  // `onfacts` hands each readiness answer to the host (the phone's Review segment summarises its checks
  // from it instead of asking GitHub a second time); `target` is the session or stack lane it is for.
  let { session, reviewLayout = false, can = () => true, hideMerge = false, heading = true, onunknown, onfacts, onmergerequested }: { session: SessionInfo; reviewLayout?: boolean; can?: (cmd: string) => boolean; hideMerge?: boolean; heading?: boolean; onunknown?: (unknown: boolean) => void; onmergerequested?: (pr: { id: string; number: number }) => void; onfacts?: (f: { target: string; number: number; data: PRReadinessData }) => void } = $props();
  const phone = touchSurface();
  const prs = $derived(session.stack
    ? (session.apps ?? []).filter(a => a.number).map(a => ({ id: `${session.id}~${a.name}`, number: a.number!, label: appLabel(a), url: a.url ?? '' }))
    : session.prNumber ? [{ id: session.id, number: session.prNumber, label: 'Pull request', url: session.prUrl ?? '' }] : []);
  let chosen = $state('');
  const selected = $derived(prs.find(p => p.id === chosen) ?? prs.find(p => p.id === `${session.id}~${session.focusApp}`) ?? prs[0]);
  const identity = $derived(selected ? `${selected.id}:${selected.number}` : '');
  let loadedFor = $state('');
  let data = $state<PRReadinessData | null>(null);
  let loading = $state(false);
  let error = $state('');
  let notice = $state('');
  let sending = $state(false);
  let accepted = $state(false);
  let merging = $state(false);
  let mergeRequested = $state(false);
  const mergeMethodKey = 'lola.mergeMethod';
  function readMergeMethod(): string {
    try {
      const value = localStorage.getItem(mergeMethodKey);
      return value === 'squash' || value === 'merge' || value === 'rebase' ? value : '';
    } catch { return ''; }
  }
  let chosenMethod = $state(readMergeMethod());
  function chooseMergeMethod(value: string) {
    chosenMethod = value;
    try { localStorage.setItem(mergeMethodKey, value); } catch { /* best effort */ }
  }
  $effect(() => { if (phone) onunknown?.(!!error); });
  let viewGeneration = 0;
  let expandedReviewers = $state<string[]>([]);
  let collapsedReviewers = $state<string[]>([]);
  let generation = 0;
  let summaryRefreshes = 0;
  const current = $derived(loadedFor === identity ? data : null);
  const threads = $derived(current?.threads ?? []);
  const reviewerGroups = $derived.by(() => {
    const groups = new Map<string, typeof threads>();
    for (const thread of threads) {
      const author = thread.author || 'Unknown reviewer';
      groups.set(author, [...(groups.get(author) ?? []), thread]);
    }
    return Array.from(groups, ([author, items]) => ({ author, items }));
  });
  // The daemon's own delivery fact. A merge is final, so it wins over a GitHub answer that is a minute old.
  const delivery = $derived(session.stack ? session.apps?.find(a => `${session.id}~${a.name}` === selected?.id)?.delivery : session.delivery);
  const merged = $derived(current?.state === 'MERGED' || delivery === 'merged');
  const terminal = $derived(merged || (current ? current.state === 'CLOSED' : delivery === 'closed'));
  const mergeMethod = $derived(current?.mergeMethod ? chosenMethod || current.mergeMethod : '');
  const mergeLabel = $derived(({squash:'Squash and merge',merge:'Merge pull request',rebase:'Rebase and merge'} as Record<string,string>)[mergeMethod]);
  const readyToMerge = $derived(!!mergeLabel && current?.mergeBlocked === '');
  const canMerge = $derived(!!current && !!mergeLabel && !!current.head && current.state === 'OPEN' && !error && !loading && !merging && !mergeRequested && store.alive);
  const DOWN = 'The daemon is down. Start it to do this.';
  const mergeHint = $derived(!store.alive ? DOWN : !mergeLabel ? 'Restart the daemon to enable merging.' : error ? 'Refresh GitHub status before merging.' : current?.mergeBlocked ? 'Asks you to confirm first.' : '');
  // Emphasis only. Merging stays possible, but it does not lead while something is still open.
  const mergeLeads = $derived(readyToMerge && !!current && !threads.length && current.checks !== 'fail' && current.review !== 'CHANGES_REQUESTED' && current.mergeable !== 'CONFLICTING');
  const mergeShown = $derived(session.location !== 'ssh' && can('mergePR') && !hideMerge);
  const blockNote = $derived(mergeShown && mergeLabel ? current?.mergeBlocked ?? '' : '');

  // Failing CI. The daemon's reaction speaks for itself when it already asked this agent. Otherwise a
  // person can ask, as an ordinary Conversation message with that path's gates and queue. The phone
  // asks from its checks sheet.
  const agent = $derived(agentName(session.agent));
  const ciFailed = $derived(!phone && !terminal && current?.checks === 'fail');
  const agentGone = $derived(['exited', 'dead'].includes(session.agentState ?? ''));
  const agentBusy = $derived(['working', 'starting'].includes(session.agentState ?? ''));
  const retry = $derived(session.stack ? null : /^ci retry (\d+)\/(\d+)$/.exec(session.reacting ?? ''));
  const alreadyAsked = $derived(!!retry && Number(retry[1]) > 0 && agentBusy);
  const ciLine = $derived(!ciFailed || isAgentless(session) ? ''
    : agentGone ? `${agent} exited. Revive it to fix the failing checks.`
    : alreadyAsked ? `Lola asked ${agent} to fix the failing checks. Attempt ${retry![1]} of ${retry![2]}.`
    : !session.stack && session.reacting === 'escalated' ? 'Lola stopped retrying. The checks still fail.' : '');
  const ciRequest = $derived.by(() => {
    if (!ciFailed || agentGone || alreadyAsked || session.goalId || session.location === 'ssh' || isAgentless(session) || !can('agentSay')) return '';
    const base = fixRequest(current?.checkList ?? []);
    if (!base || !session.stack || !selected) return base;
    return `In the ${JSON.stringify(selected.label.replace(/\s+/g, ' ').trim())} checkout, pull request #${selected.number}. ${base}`;
  });
  const ciHead = $derived(`${identity}:${current?.checksHead || current?.head || ''}`);
  let ciSending = $state(false);
  let ciNotice = $state<{ head: string; text: string; bad?: boolean }>({ head: '', text: '' });
  async function askFixCI() {
    if (!ciRequest || ciSending || !store.alive) return;
    const head = ciHead;
    ciSending = true; ciNotice = { head: '', text: '' };
    try {
      const sent = await talk.say({ session: session.id, text: ciRequest });
      ciAsked.add(head);
      if (!sent.delivered) ciNotice = { head, text: sent.why || `Queued until ${agent} is ready.` };
    } catch (e) { ciNotice = { head, text: `Not sent. ${String(e).replace(/^Error: /, '')}`, bad: true }; }
    finally { ciSending = false; }
  }
  type Signal = { label: string; value: string; icon: IconName; tone: string };
  const signals = $derived.by((): Signal[] => {
    if (!current) return [];
    return [
      { label: 'CI', value: ({pass:'Passed',fail:'Failed',pending:'Running',none:'No checks'}[current.checks] ?? 'Unknown'), icon: current.checks === 'pass' ? 'check' : current.checks === 'fail' ? 'x' : current.checks === 'pending' ? 'loader-circle' : 'circle', tone: tone(current.checks) },
      { label: 'Review', value: ({APPROVED:'Approved',CHANGES_REQUESTED:'Changes requested',REVIEW_REQUIRED:'Required'}[current.review] ?? (phone ? 'None' : 'No review')), icon: current.review === 'APPROVED' ? 'check' : current.review === 'CHANGES_REQUESTED' ? 'circle-alert' : 'shield-check', tone: current.review === 'APPROVED' ? 'good' : current.review === 'CHANGES_REQUESTED' ? 'bad' : 'faint' },
      { label: 'Branch', value: current.mergeable === 'CONFLICTING' ? 'Conflicts' : current.mergeState === 'BEHIND' ? 'Behind base' : current.mergeable === 'MERGEABLE' ? 'No conflicts' : 'Checking', icon: current.mergeable === 'CONFLICTING' ? 'git-compare-arrows' : current.mergeable === 'MERGEABLE' ? 'check' : 'circle', tone: current.mergeable === 'CONFLICTING' ? 'bad' : current.mergeState === 'BEHIND' ? 'warn' : current.mergeable === 'MERGEABLE' ? 'good' : 'faint' },
      { label: 'Comments', value: threads.length ? `${threads.length} unresolved` : 'All resolved', icon: threads.length ? 'message-square-text' : 'check', tone: threads.length ? 'warn' : 'good' },
    ];
  });
  // Review's column is wide and its actions are full-width rows; the phone sizes its own.
  const wideAction = $derived(reviewLayout && !phone ? 'w-full! h-[34px]!' : '');
  const everyGreen = $derived(!!current && current.checks === 'pass' && current.review !== 'CHANGES_REQUESTED' && current.mergeable === 'MERGEABLE' && !threads.length);
  const next = $derived.by(() => {
    if (!current || terminal) return '';
    if (current.draft) return 'Draft · mark ready on GitHub when ready for review.';
    if (current.mergeable === 'CONFLICTING') return 'Resolve branch conflicts before merging.';
    if (current.checks === 'fail') return '';
    if (threads.length) return 'Validate and address the open feedback.';
    if (current.review === 'CHANGES_REQUESTED') return 'Address the requested changes and ask for another review.';
    if (current.checks === 'pending') return '';
    if (current.mergeState === 'BEHIND') return 'Update the branch with the latest base.';
    if (current.review === 'REVIEW_REQUIRED') return 'Request the required review.';
    if (current.mergeState === 'BLOCKED') return 'GitHub has additional merge requirements.';
    if (current.mergeState === 'CLEAN') return current.mergeBlocked || (phone && everyGreen ? '' : 'No blockers reported.');
    return 'Confirm remaining merge requirements on GitHub.';
  });
  function tone(value: string) { return value === 'pass' ? 'good' : value === 'fail' ? 'bad' : value === 'pending' ? 'info' : 'faint'; }
  function open(url: string) {
    try { const u = new URL(url); if (u.protocol === 'https:' && u.hostname === 'github.com') store.openURL(u.href); } catch { /* invalid API URL: don't navigate */ }
  }
  async function refresh() {
    if (!selected) return;
    const target = selected, key = identity, version = ++generation;
    loading = true;
    try {
      const result = await readPRReadiness(target.id, target.number);
      if (version !== generation || key !== identity) return;
      data = result; loadedFor = key; error = '';
      onfacts?.({ target: target.id, number: target.number, data: result });
    } catch (e) { if (version === generation && key === identity) error = String(e); }
    finally { if (version === generation) loading = false; }
  }
  $effect(() => {
    const key = identity;
    if (!key) return;
    expandedReviewers = []; collapsedReviewers = []; notice = ''; error = ''; data = null; loadedFor = ''; accepted = false; mergeRequested = false; summaryRefreshes = 0;
    untrack(() => void refresh());
    const timer = setInterval(() => { if (document.visibilityState !== 'hidden') void refresh(); }, 60000);
    return () => { clearInterval(timer); generation++; viewGeneration++; };
  });
  $effect(() => {
    if (!current?.summariesPending || loading || error || summaryRefreshes >= 10) return;
    const timer = setTimeout(() => {
      if (document.visibilityState !== 'hidden') { summaryRefreshes++; void refresh(); }
    }, 3000);
    return () => clearTimeout(timer);
  });
  async function address() {
    if (!selected || sending) return;
    const target = selected, key = identity;
    sending = true; notice = '';
    try {
      await DaemonService.AddressPRFeedback(target.id, target.number);
      if (key === identity) accepted = true;
    } catch (e) { if (key === identity) notice = String(e); }
    finally { sending = false; }
  }
  async function requestReview() {
    const target = selected, view = viewGeneration;
    if (!target) return;
    const result = await store.review(target.id);
    if (result?.ran && view === viewGeneration && identity === `${target.id}:${target.number}`) await refresh();
  }
  function askMerge() {
    if (!selected || !current || !canMerge) return;
    const target = selected, key = identity, view = viewGeneration;
    const { repo, head } = current;
    const method = mergeMethod;
    if (readyToMerge) {
      void merge(target, key, view, repo, head, method, false);
      return;
    }
    confirm.ask({
      title: `Merge PR #${target.number} anyway?`,
      body: current.mergeBlocked,
      subject: `${repo}#${target.number}`,
      detail: "GitHub still enforces branch protections.",
      confirmLabel: mergeLabel,
      onConfirm: () => {
        if (view !== viewGeneration || key !== identity || !canMerge || current?.head !== head || current?.repo !== repo || mergeMethod !== method) return;
        void merge(target, key, view, repo, head, method, true);
      },
    });
  }
  async function merge(target: {id:string;number:number}, key: string, view: number, repo: string, head: string, method: string, confirmUnready: boolean) {
    const notifyRequested = onmergerequested;
    merging = true; notice = '';
    try {
      await DaemonService.MergePR(target.id, target.number, repo, head, method, confirmUnready);
      // Cleanup can remove this panel before the successful reply arrives.
      notifyRequested?.(target);
      if (view !== viewGeneration || key !== identity) return;
      mergeRequested = true;
      notice = 'Merge requested. GitHub status will update shortly.';
    } catch (e) {
      if (view === viewGeneration && key === identity) notice = `Could not merge: ${String(e)}`;
    } finally {
      if (view === viewGeneration && key === identity) await refresh();
      merging = false;
    }
  }
  function disclose(node: Element) {
    return slide(node, { duration: typeof node.animate !== 'function' || window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 160 });
  }
</script>

{#if selected}
{@const linkLabel = session.stack && prs.length === 1 ? `${selected.label} #${selected.number}` : `#${selected.number}`}
<section data-before-merge class:review-layout={reviewLayout} aria-label="PR status">
  <header>
    {#if phone && reviewLayout}<h3 class="phone-section"><Icon name="git-pull-request" size={18} /><span>Pull request <span class="num">#{selected.number}</span></span></h3>
      {#if current?.base}<span class="phone-base"><Icon name="git-branch" size={13}/><span>{current.base}</span></span>{/if}{:else if heading}<h3 class="cv-overview-heading">PR status</h3>{:else}<span class="heading-gap"></span>{/if}
    {#if !phone}<button type="button" class="pr-link" onclick={() => open(current?.url || selected.url)} aria-label="Open pull request {linkLabel}"><Icon name="git-pull-request" size={13} />{linkLabel}<Icon name="external-link" size={11} /></button>{/if}
    {#if !(phone && error)}<button type="button" class="refresh" disabled={loading || !store.alive} onclick={refresh} aria-label="Refresh PR status" use:tooltip={store.alive ? 'Refresh PR status' : DOWN}><Icon name="refresh-cw" size={13} /></button>{/if}
  </header>
  {#if prs.length > 1}<Tabs ariaLabel="Pull requests by repository" tabs={prs.map(p => ({ id:p.id, label:phone ? p.label : `${p.label} #${p.number}` }))} active={selected.id} onSelect={id => chosen = id} />{/if}
  {#if error}{#if phone}<p class="error error-phone" role="status"><span class="text-subhead text-pill-urgent-soft-fg">Can't reach GitHub.</span><button type="button" class="retry text-subhead text-accent" onclick={refresh} title={error}>Retry</button></p>{:else}<p class="error text-warn" role="status">{current ? 'Status may be outdated. ' : ''}Could not refresh GitHub. <button type="button" onclick={refresh} title={error}>Retry</button></p>{/if}{/if}
  {#if terminal}
    <p class="terminal" class:merged>
      <Icon name={merged ? 'git-merge' : 'circle-minus'} size={15} />
      <span>{merged ? 'Merged' : 'Closed without merging'}</span>
    </p>
  {:else if !current && !error}
    <div role="status" aria-label="Loading PR status">
      <span class="sr-only">Loading PR status…</span>
      <div class="signals" aria-hidden="true">
        {#each ['CI','Review','Branch','Comments'] as label}
          <div class="signal"><Skeleton width="15px" height="15px"/><span class="signal-label">{label}</span><span class="signal-value"><Skeleton width="76px"/></span></div>
        {/each}
      </div>
      <p class="next"><Skeleton width="52%" height="18px"/></p>
      {#if session.location !== 'ssh' && !hideMerge}<div class="pr-actions loading-actions"><Skeleton height={reviewLayout ? '34px' : '26px'}/><Skeleton height={reviewLayout ? '34px' : '26px'}/></div>{/if}
    </div>
  {:else if current}
    <div class="signals" aria-label="Merge checks">
      {#each signals as signal}<div class="signal" data-signal={signal.label.toLowerCase()} use:tooltip={`${signal.label}: ${signal.value}`}><Icon name={signal.icon} size={15} class={`text-${signal.tone} ${signal.icon === 'loader-circle' ? 'merge-spinner' : ''}`} /><span class="signal-label">{signal.label}</span><span class="signal-value {phone ? `text-${signal.tone}` : ''}">{signal.value}</span></div>{/each}
    </div>
    {#if next && next !== 'Validate and address the open feedback.' && !(blockNote && (current.draft || next === blockNote || !(current.mergeable === 'CONFLICTING' || current.review === 'CHANGES_REQUESTED' || current.mergeState === 'BEHIND')))}<p class="next">{next}</p>{/if}
    {#if ciLine || ciRequest}
      <div class="ci-fix">
        {#if ciLine}<p>{ciLine}</p>{/if}
        {#if ciRequest}<Button variant={ciAsked.has(ciHead) ? 'secondary' : 'primary'} size="xs" class={wideAction} loading={ciSending} disabled={ciAsked.has(ciHead) || !store.alive} title={store.alive ? `Sends ${agent} a message that names the failing checks` : DOWN} onclick={askFixCI}>{#if !ciSending}<Icon name="message-square-text" size={13} />{/if}{ciSending ? 'Sending…' : ciAsked.has(ciHead) ? 'Requested' : 'Ask agent to fix CI'}</Button>{/if}
        {#if ciNotice.text && ciNotice.head === ciHead}<p class={ciNotice.bad ? "text-bad" : "ci-note"} role="status">{ciNotice.text}</p>{/if}
      </div>
    {/if}
    {#if threads.length}
      <div class="reviewers">
        {#each reviewerGroups as group (group.author)}
          <section class="reviewer-group" aria-label={`Feedback from ${group.author}`}>
            <h4 class="reviewer-heading"><button type="button" class="reviewer-toggle" aria-expanded={!collapsedReviewers.includes(group.author)} onclick={() => collapsedReviewers = collapsedReviewers.includes(group.author) ? collapsedReviewers.filter(author => author !== group.author) : [...collapsedReviewers, group.author]}><Icon name={collapsedReviewers.includes(group.author) ? 'chevron-right' : 'chevron-down'} size={13} /><span class="reviewer-name">{group.author}</span><span class="count" aria-label={`${group.items.length} unresolved threads`}>{group.items.length}</span></button></h4>
            {#if !collapsedReviewers.includes(group.author)}
            <div transition:disclose>
            <ul class="threads">
              {#each (expandedReviewers.includes(group.author) ? group.items : group.items.slice(0, 3)) as thread (thread.id)}
                <li><button type="button" onclick={() => open(thread.url || current!.url)} aria-label={`Open review thread: ${thread.summary || thread.preview || thread.path}`} title={thread.summary ? 'AI summary · open original comment on GitHub' : undefined}>
                  <span class="preview">{thread.summary || thread.preview || 'Open conversation on GitHub'}</span>
                  <span class="thread-context"><span class="path" use:tooltip={thread.path}>{thread.path.split('/').pop()}{thread.line ? `:${thread.line}` : ''}</span>{#if thread.outdated}<span class="outdated">Outdated</span>{/if}<Icon name="external-link" size={10} class="thread-link" /></span>
                </button>
                  {#if !phone}
                    <Button size="xs" onclick={() => {
                      if (nav.overlay === "pr-review") nav.closeOverlay();
                      work.promote({
                        title: thread.summary || thread.preview || thread.path,
                        brief: [thread.path, thread.preview].filter(Boolean).join("\n"),
                        projects: [session.project], link: thread.url || current?.url,
                      });
                    }}><Icon name="list-checks" size={13} />Create local ticket</Button>
                  {/if}
                </li>
              {/each}
            </ul>
            {#if group.items.length > 3}
              <button type="button" class="more" aria-expanded={expandedReviewers.includes(group.author)} onclick={() => expandedReviewers = expandedReviewers.includes(group.author) ? expandedReviewers.filter(author => author !== group.author) : [...expandedReviewers, group.author]}>{expandedReviewers.includes(group.author) ? 'Show fewer' : `Show ${group.items.length - 3} more`}</button>
            {/if}
            </div>
            {/if}
          </section>
        {/each}
      </div>
      {#if session.location !== 'ssh' && can('addressPRFeedback')}
        <div class="feedback-action"><Button variant={!phone && !ciFailed && !accepted ? 'primary' : 'secondary'} size="xs" class={wideAction} disabled={sending || accepted || !!error || !store.alive} onclick={address} title={store.alive ? "Ask the agent to validate findings, fix valid issues, and resolve addressed threads after verification" : DOWN}><Icon name="shield-check" size={13} />{sending ? 'Sending…' : accepted ? 'Requested' : 'Ask agent to address'}</Button></div>
      {/if}
    {/if}
    {#if session.location !== 'ssh' && (can('mergePR') || can('review')) && !(phone && hideMerge)}
      <div class="pr-actions">
        {#if can('mergePR') && !hideMerge}
        <div class="merge-split" class:leads={mergeLeads}>
          <span use:tooltip={mergeHint}><Button class="rounded-r-none!" variant={mergeLeads ? 'primary' : 'secondary'} size="xs" disabled={!canMerge} loading={merging} onclick={askMerge}>{#if !merging}<Icon name="git-merge" size={13} />{/if}{#if merging}Merging…{:else if mergeRequested}Merge requested{:else if mergeLabel}{mergeLabel}{readyToMerge ? '' : '…'}{:else}Merge pull request{/if}</Button></span>
          <span class="merge-method" use:tooltip={'Choose merge method'}>
            <Select aria-label="Merge method" minMenuWidth={220} value={mergeMethod} disabled={!canMerge} onchange={(event) => chooseMergeMethod(event.currentTarget.value)}>
              <option value="squash">Squash and merge</option>
              <option value="merge">Create merge commit</option>
              <option value="rebase">Rebase and merge</option>
            </Select>
          </span>
        </div>
        {/if}
        {#if !phone && !threads.length && current.review !== 'APPROVED' && can('review')}
          {@const reviewing = !!store.reviewPending[selected.id] || (!session.stack && !!session.reviewRunning)}
          <Button variant="secondary" size="xs" loading={reviewing} disabled={!store.alive} title={store.alive ? undefined : DOWN} onclick={requestReview}>
            {#if reviewing}Reviewing…{:else}<Icon name="shield-check" size={13} />Request agent review{/if}
          </Button>
        {/if}
      </div>
      {#if blockNote}<p class="block-note">{blockNote}</p>{/if}
      {#if !mergeLabel && can('mergePR') && !hideMerge}<p class="muted">Restart the daemon to enable merging.</p>{/if}
    {/if}
    {#if session.mergeQueue}<p class="muted">Merge queue · position {session.mergeQueue.position}</p>{/if}
    {#if session.overlaps?.length}<p class="overlaps"><Icon name="layers" size={12} /><span>Overlaps · {session.overlaps.map(o => o.issue || o.session).join(', ')}</span></p>{/if}
  {/if}
  {#if notice && !(terminal && mergeRequested)}<p class="notice" role="status">{notice}</p>{/if}
</section>
{/if}

<style>
  [data-before-merge] { container-type:inline-size; }
  header { display:flex;align-items:center;gap:8px;margin-bottom:8px; }
  header h3 { margin-right:auto; }
  .pr-link,.refresh { display:inline-flex;align-items:center;gap:4px;color:var(--color-faint);font-size:12px; }
  .pr-link:hover,.refresh:hover,.more:hover { color:var(--color-ink); }
  .pr-link,.refresh { min-height:24px; } .refresh { min-width:24px;justify-content:center; } .refresh:disabled { opacity:.4; }
  button:focus-visible { outline:2px solid var(--color-accent);outline-offset:3px;border-radius:3px; }
  .signals { display:grid;grid-template-columns:minmax(0,1fr);gap:4px; }
  .signal { min-width:0;display:grid;grid-template-columns:16px minmax(0,1fr) auto;gap:8px;align-items:center;line-height:20px; }
  @media (prefers-reduced-motion: no-preference) {
    .signal :global(.merge-spinner) { animation:loading-ring 1.4s linear infinite; }
  }
  .signal-label { white-space:nowrap;font-size:12px;color:var(--color-ink); }
  .signal-value { font-size:12px;color:var(--color-ink-2); }
  .next { margin:10px 0;font-size:12px;line-height:18px;color:var(--color-ink-2); }
  .ci-fix { display:grid;justify-items:start;gap:8px;margin:12px 0;font-size:12px;line-height:18px;color:var(--color-ink-2); }
  .ci-note { color:var(--color-faint); }
  .block-note { margin-top:6px;font-size:12px;line-height:18px;color:var(--color-faint); }
  .reviewers { display:grid;gap:16px;margin-top:14px; }
  .reviewer-heading { color:var(--color-ink-2);font-size:12px;line-height:16px;font-weight:500; }
  .reviewer-toggle { display:flex;align-items:center;gap:7px;width:100%;min-height:24px;padding:2px 0;text-align:left; }
  .reviewer-toggle:hover { color:var(--color-ink); }
  .reviewer-toggle[aria-expanded="true"] { margin-bottom:3px; }
  .reviewer-name { min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap; }
  .count { color:var(--color-faint);font-size:11px;font-weight:400;font-variant-numeric:tabular-nums; }
  .threads { margin-left:6px;padding-left:13px;border-left:1px solid var(--color-edge); }
  .threads li + li { margin-top:4px; }
  .threads button { display:block;width:100%;text-align:left;padding:6px 0;border-radius:3px; }
  .threads button:hover .preview { color:var(--color-accent); }
  .threads button:hover :global(.thread-link),.threads button:focus-visible :global(.thread-link) { opacity:1; }
  .thread-context { display:flex;align-items:center;gap:6px;font-size:11px;line-height:16px;color:var(--color-faint);margin-top:4px; }
  .path { min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap; }
  .outdated { flex-shrink:0; }
  :global(.thread-link) { flex-shrink:0;opacity:0; }
  .preview { display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;line-clamp:2;overflow:hidden;overflow-wrap:anywhere;font-size:12px;line-height:18px; }
  .more { display:block;font-size:11px;color:var(--color-faint);margin:4px 0 0 20px;min-height:24px; }
  .feedback-action { margin-top:12px; }
  .loading-actions > :global(.skeleton) { flex:1; }
  .pr-actions { display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin-top:12px; }
  .merge-split { display:inline-flex;align-items:stretch; }
  .merge-method { display:block;width:24px;flex-shrink:0; }
  .merge-method :global(.lola-field) { min-height:24px;height:24px;padding:0;border-radius:0 6px 6px 0;color:transparent; }
  .merge-method :global(.lola-select-caret) { right:5px;color:var(--color-ink); }
  .merge-split.leads .merge-method :global(.lola-field) { background:var(--color-accent-fill);border-color:transparent;border-left-color:var(--color-edge); }
  .merge-split.leads .merge-method :global(.lola-field:enabled:hover) { background:var(--color-accent-fill-hover); }
  .merge-split.leads .merge-method :global(.lola-select-caret) { color:var(--color-accent-ink); }
  .overlaps { display:flex;align-items:center;gap:6px;margin-top:12px;font-size:12px;line-height:18px;color:var(--color-faint); }
  .muted,.notice,.error { font-size:12px;line-height:18px;margin-top:8px; } .muted,.notice { color:var(--color-faint); }
  .error button { text-decoration:underline; } .terminal { display:flex;align-items:center;gap:7px;color:var(--color-faint);font-size:12px; }
  .terminal.merged {
    color:var(--color-ink);
    font-weight:500;
    line-height:20px;
  }
  .terminal.merged :global(svg) { color:var(--color-magenta); }
  .review-layout .signals { grid-template-columns:minmax(0,1fr); gap:14px; padding:6px 0 16px; border:0; }
  .review-layout .signal { display:grid; grid-template-columns:18px minmax(0,1fr) auto; gap:8px; align-items:center; }
  .review-layout .signal-label,.review-layout .signal-value { font-size:12px; line-height:18px; }
  .review-layout .signal-value { grid-column:auto; text-align:right; }
  .review-layout .next { margin:0 0 16px; font-size:12px; }
  .review-layout .pr-actions { display:grid; gap:10px; }
  .review-layout .merge-split { display:flex; }
  .review-layout .merge-split > span:first-child { flex:1; min-width:0; }
  .review-layout .pr-actions :global(button) { min-height:34px; width:100%; font-size:12px; }
  .review-layout .merge-method { width:32px; }
  .review-layout .merge-method :global(.lola-field) { height:34px; }
  .review-layout .merge-method :global(.lola-select-caret) { right:9px; }
  .review-layout .overlaps { font-size:12px; }
  .heading-gap { margin-right:auto; }
  .phone-section { display:flex; align-items:center; gap:8px; min-width:0; font-size:var(--text-headline); font-weight:600; }
  .phone-section :global(svg) { flex:none; color:var(--color-magenta); }
  .phone-base { display:inline-flex; align-items:center; gap:4px; min-width:0; max-width:38%; color:var(--color-faint); font-size:var(--text-footnote); }
  .phone-base span { overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
  :global([data-phone-desk]) .review-layout > header { min-height:48px; margin:0; }
  :global([data-phone-desk]) .review-layout .signals {
    display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,8.5rem),1fr)); gap:1px;
    padding:0; margin-bottom:8px; overflow:clip; border:1px solid var(--color-edge-soft);
    border-radius:10px; background:var(--color-edge-soft);
  }
  :global([data-phone-desk]) .review-layout .signal {
    display:grid; grid-template-columns:18px minmax(0,1fr); gap:2px 6px; align-content:center;
    min-height:56px; padding:7px 12px; background:var(--color-panel);
  }
  :global([data-phone-desk]) .review-layout .signal-label { font-size:var(--text-footnote); line-height:1.3; color:var(--color-subtext); }
  :global([data-phone-desk]) .review-layout .signal-value { grid-column:2; text-align:left; font-size:var(--text-subhead); font-weight:600; line-height:1.35; overflow-wrap:anywhere; }
  :global([data-phone-desk]) .review-layout .refresh { flex:none; min-width:44px; min-height:44px; justify-content:center; padding:0; }
  :global([data-phone-desk]) .review-layout .pr-actions :global(button) { min-height:44px; font-size:15px; }
  :global([data-phone-desk]) .review-layout .next { font-size:var(--text-subhead); }
  .error-phone { display:flex; align-items:center; justify-content:space-between; gap:12px; margin:0 0 12px; padding:0 0 0 12px; border-radius:10px; background:var(--color-pill-urgent-soft); }
  .error-phone .retry { min-height:44px; min-width:44px; padding:0 12px; border:0; background:none; text-decoration:none; }
</style>
