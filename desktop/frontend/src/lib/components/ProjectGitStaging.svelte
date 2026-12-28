<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import { createAttachmentKey, fromAction } from 'svelte/attachments';
  import { tooltip } from '$lib/tooltip';
  import { disclosureSlide } from '$lib/disclosureMotion';
  import GitFilePath from './GitFilePath.svelte';
  import Button from './Button.svelte';
  import Skeleton from './Skeleton.svelte';
  import Checkbox from './Checkbox.svelte';
  import Icon from './Icon.svelte';
  import { confirm } from '$lib/confirm.svelte';
  import type { ProjectGitState } from '$lib/projectgit.svelte';
  import { folderFirstFiles, stagedFiles, unstagedFiles, type GitArea, type GitFile } from '$lib/projectgit';

  let { git, path = '', area = '', ref = '', limit = 200, oninspect, onact, oncommitted, oncontextfile }: {
    git: ProjectGitState; path?: string; area?: GitArea | ''; ref?: string; limit?: number;
    oninspect: (file: GitFile, staged: boolean) => void;
    onact: (action: 'stage' | 'unstage', paths: string[]) => void;
    oncommitted: () => void;
    oncontextfile?: (file: GitFile, staged: boolean, paths: string[], event: MouseEvent) => void;
  } = $props();
  const id = $props.id();
  let mounted = true;
  onDestroy(() => { mounted = false; });
  const data = $derived(git.snapshot);
  const initialLoading = $derived(!data && !git.error);
  const staged = $derived(folderFirstFiles(stagedFiles(data?.files ?? [])));
  const unstaged = $derived(folderFirstFiles(unstagedFiles(data?.files ?? [])));
  const conflicts = $derived((data?.files ?? []).some(file => file.conflict));
  const amendStale = $derived(git.amend && !!data && git.amendHead !== data.head);
  const canCommit = $derived((staged.length > 0 || data?.operation === 'merge') && !!git.subject.trim() && !conflicts && !git.busy && !git.draftingMessage && (!data?.operation || data.operation === 'merge') && !git.amendLoading && (!git.amend || (!!git.amendHead && !!data?.head && !amendStale)));
  const groups = $derived([{ title: 'Unstaged', entries: unstaged, staged: false }, { title: 'Staged', entries: staged, staged: true }]);
  let tree = $state(readTree());
  let collapsed = $state(new Set<string>());
  type GroupKey = 'staged' | 'unstaged';
  let selections = $state<Record<GroupKey, string[]>>({ staged: [], unstaged: [] });
  let anchors = $state<Record<GroupKey, string>>({ staged: '', unstaged: '' });
  let selectionOwner: ProjectGitState | undefined;
  const visibleStaged = $derived(tree ? visibleTree(staged, true) : staged);
  const visibleUnstaged = $derived(tree ? visibleTree(unstaged, false) : unstaged);
  const signingLabel = $derived(data?.signing?.enabled ? `${data.signing.format === 'ssh' ? 'SSH' : data.signing.format === 'x509' ? 'X.509' : 'GPG'} signing enabled` : 'Using your Git configuration');
  const signingTooltipKey = createAttachmentKey();
  const signingTooltip = { [signingTooltipKey]: fromAction(tooltip, () => ({ heading: signingLabel, text: 'Commits use your installed Git and repository signing configuration.', meta: data?.signing?.key ? `Signing key: ${data.signing.key}` : undefined, delay: 500 })) };
  $effect(() => {
    const state = git, currentStaged = staged, currentUnstaged = unstaged;
    untrack(() => {
      if (selectionOwner !== state) {
        selectionOwner = state; selections = { staged: [], unstaged: [] }; anchors = { staged: '', unstaged: '' };
        return;
      }
      for (const [key, entries] of [['staged', currentStaged], ['unstaged', currentUnstaged]] as const) {
        const paths = new Set(entries.map(file => file.path));
        selections[key] = selections[key].filter(path => paths.has(path));
        if (!paths.has(anchors[key])) anchors[key] = '';
      }
    });
  });
  // Rows that just moved between the two lists slide in, so the eye can follow them.
  let arrived = $state<string[]>([]);
  let known: { git: ProjectGitState; rows: Set<string> } | undefined;
  $effect(() => {
    const state = git, loaded = !!data, rows = [...staged.map(file => `staged:${file.path}`), ...unstaged.map(file => `unstaged:${file.path}`)];
    untrack(() => {
      const before = known;
      known = loaded ? { git: state, rows: new Set(rows) } : undefined;
      if (before?.git !== state) { arrived = []; return; }
      const fresh = rows.filter(row => !before.rows.has(row));
      if (fresh.length) arrived = fresh.length > 40 ? [] : fresh;
    });
  });
  const subjectLength = $derived([...git.subject].length);
  let justCommitted = $state(false);
  let committedTimer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(committedTimer));
  function celebrate() {
    clearTimeout(committedTimer);
    justCommitted = true;
    committedTimer = setTimeout(() => justCommitted = false, 1_600);
  }
  const commitBlocker = $derived(
    !data || amendStale ? ''
    : conflicts ? 'Resolve the conflicts to commit.'
    : data?.operation && data.operation !== 'merge' ? 'Finish the current operation to commit.'
    : !staged.length && data?.operation !== 'merge' ? 'Stage files to commit.'
    : !git.subject.trim() ? 'Write a summary to commit.' : '');
  function groupKey(staged: boolean): GroupKey { return staged ? 'staged' : 'unstaged'; }
  function selectedPaths(staged: boolean) { return selections[groupKey(staged)]; }
  function visibleTree(entries: GitFile[], staged: boolean, prefix = ''): GitFile[] {
    return folders(entries, prefix).flatMap(folder => {
      const path = prefix + folder + '/';
      return collapsed.has(`${staged}:${path}`) ? [] : visibleTree(entries.filter(file => file.path.startsWith(path)), staged, path);
    }).concat(entries.filter(file => !file.path.slice(prefix.length).includes('/')));
  }
  function selectFile(entry: GitFile, staged: boolean, event: MouseEvent | KeyboardEvent) {
    const key = groupKey(staged), order = staged ? visibleStaged : visibleUnstaged;
    const additive = event.metaKey || event.ctrlKey;
    if (event.shiftKey) {
      const start = order.findIndex(file => file.path === anchors[key]), end = order.findIndex(file => file.path === entry.path);
      const range = start < 0 || end < 0 ? [entry.path] : order.slice(Math.min(start, end), Math.max(start, end) + 1).map(file => file.path);
      selections[key] = additive ? [...new Set([...selections[key], ...range])] : range;
      if (start < 0) anchors[key] = entry.path;
    } else if (additive) {
      selections[key] = selections[key].includes(entry.path) ? selections[key].filter(path => path !== entry.path) : [...selections[key], entry.path];
      anchors[key] = entry.path;
    } else {
      selections[key] = [entry.path]; anchors[key] = entry.path;
      oninspect(entry, staged);
    }
  }
  function fileKey(event: KeyboardEvent, entry: GitFile, staged: boolean) {
    if (oncontextfile && (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10'))) {
      event.preventDefault(); event.stopPropagation();
      const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
      (event.currentTarget as HTMLElement).dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,clientX:rect.left+12,clientY:rect.bottom,cancelable:true}));
      return;
    }
    const key = groupKey(staged), order = staged ? visibleStaged : visibleUnstaged;
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); selections[key] = []; anchors[key] = ''; return; }
    if ((event.key === ' ' || event.key === 'Enter') && (event.shiftKey || event.metaKey || event.ctrlKey)) { event.preventDefault(); event.stopPropagation(); selectFile(entry, staged, event); return; }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    const current = order.findIndex(file => file.path === entry.path);
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? order.length - 1 : Math.max(0, Math.min(order.length - 1, current + (event.key === 'ArrowDown' ? 1 : -1)));
    if (!order[next]) return;
    event.preventDefault(); event.stopPropagation(); selectFile(order[next], staged, event);
    const root = (event.currentTarget as HTMLElement).closest('.stage-scroll');
    const target = [...(root?.querySelectorAll<HTMLButtonElement>('[data-file-path]') ?? [])].find(button => button.dataset.filePath === order[next].path);
    target?.focus(); target?.scrollIntoView?.({block:'nearest'});
  }
  function actionPaths(entry: GitFile, staged: boolean) { const selection = selectedPaths(staged); return selection.includes(entry.path) ? selection : [entry.path]; }
  function fileContext(event: MouseEvent, entry: GitFile, staged: boolean) {
    if (!oncontextfile) return;
    event.preventDefault(); event.stopPropagation();
    if (!selectedPaths(staged).includes(entry.path)) {selections[groupKey(staged)]=[entry.path];anchors[groupKey(staged)]=entry.path;}
    oncontextfile(entry,staged,actionPaths(entry,staged),event);
  }

  function readTree() { try { return localStorage.getItem('lola.git.files.tree') === '1'; } catch { return false; } }
  function setTree(value: boolean) { tree = value; try { localStorage.setItem('lola.git.files.tree', value ? '1' : '0'); } catch { /* retain in-memory choice */ } }
  function toggle(key: string) { const next = new Set(collapsed); if (next.has(key)) next.delete(key); else next.add(key); collapsed = next; }
  function folders(entries: GitFile[], prefix: string) { return [...new Set(entries.map(file => file.path.slice(prefix.length)).filter(path => path.includes('/')).map(path => path.slice(0, path.indexOf('/'))))].sort((a,b) => a.localeCompare(b)); }
  function status(file: GitFile, staged: boolean) { return file.conflict ? '!' : file.untracked ? '+' : (staged ? file.index : file.worktree).trim() || 'M'; }
  function statusTone(letter: string) { return letter === '+' || letter === 'A' ? 'text-good' : letter === 'D' ? 'text-bad' : 'text-orange'; }
  async function discardFiles(only?: string[]) {
    if (git.busy || !unstaged.length || conflicts || data?.operation) return;
    const state = git, historyRef = ref, count = limit;
    const plan = await state.prepareDiscard(only);
    if (!plan || !mounted || state !== git) return;
    const total = plan.tracked.length + plan.untracked.length;
    if (!total) { await state.load(historyRef, count); return; }
    const stats = await state.unstagedStats(plan.untracked);
    if (!mounted || state !== git) return;
    confirm.ask({
      title: 'Discard unstaged changes?',
      fileGroups: [
        ...(plan.tracked.length ? [{ files: plan.tracked, stats }] : []),
        ...(plan.untracked.length ? [{ tag: 'untracked', files: plan.untracked, stats }] : []),
      ],
      body: '',
      detail: 'This cannot be undone.',
      confirmLabel: 'Discard changes',
      onConfirm: () => {
        if (!mounted || state !== git) return;
        void state.discardUnstaged(plan.token, historyRef, count, only);
      },
    });
  }
  async function aiCommit() {
    const state = git, historyRef = ref, count = limit;
    const preparation = await state.prepareAICommit();
    if (!preparation || !mounted || state !== git) return;
    const run = async () => {
      if (!mounted || state !== git) return;
      await state.commitWithAI(preparation.token, preparation.staged > 0, historyRef, count);
      if (mounted && state === git) oncommitted();
    };
    if (!preparation.staged) { void run(); return; }
    confirm.ask({
      title: 'Include staged changes?',
      body: `${preparation.staged} ${preparation.staged === 1 ? 'file is' : 'files are'} already staged. AI commit will review all ${preparation.files} changed files.`,
      detail: 'For each included file, both staged and unstaged edits will be committed together. AI groups related files and creates one or more commits. Completed commits are kept if you cancel.',
      confirmLabel: 'Include staged & commit', confirmVariant: 'primary', onConfirm: () => { void run(); },
    });
  }
  async function commit(state: ProjectGitState, amend: boolean, head: string, branch: string, count: number) {
    const ok = await state.act(amend ? 'amend' : 'commit', [], branch, count, head);
    if (ok && mounted && state === git) { celebrate(); oncommitted(); }
  }
  function commitShortcut(event: KeyboardEvent & { currentTarget: HTMLInputElement | HTMLTextAreaElement }) {
    if (event.key !== 'Enter' || !event.metaKey || event.shiftKey || event.ctrlKey || event.altKey || event.isComposing) return;
    event.preventDefault();
    event.stopPropagation();
    if (!event.repeat) event.currentTarget.form?.requestSubmit();
  }
  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!canCommit) return;
    if (data?.operation === 'merge') {
      const state = git;
      const result = await state.branchAction({action:'continue',source:'merge',sourceSHA:data.head,target:'',targetSHA:'',message:state.message}, ref, limit);
      if (result !== null && state === git) oncommitted();
      return;
    }
    const state = git, head = git.amendHead, message = git.message, branch = ref, count = limit;
    if (!state.amend) { void commit(state, false, '', branch, count); return; }
    const valid = () => mounted && state === git && state.message === message && state.amend && state.amendHead === head && state.snapshot?.head === head;
    const proceed = () => {
      if (!valid()) { state.error = 'The checkout or commit draft changed. Review it and try again.'; return; }
      void commit(state, true, head, branch, count);
    };
    const published = await state.amendNeedsConfirmation(head);
    if (published === null) return;
    if (!valid()) { state.error = 'The checkout or commit draft changed. Review it and try again.'; return; }
    if (!published) { proceed(); return; }
    confirm.ask({
      title: 'Amend pushed commit?',
      body: `Commit ${head.slice(0, 8)} is already on a remote branch. Amending rewrites shared history.`,
      confirmLabel: 'Amend commit',
      confirmVariant: 'primary',
      onConfirm: proceed,
    });
  }
</script>

{#snippet fileRow(entry: GitFile, staged: boolean, depth: number)}
  {@const selection = selectedPaths(staged)}
  {@const targets = actionPaths(entry, staged)}
  <div class="stage-file" class:arrived={arrived.includes(`${staged ? 'staged' : 'unstaged'}:${entry.path}`)} class:conflicted={entry.conflict} style={`padding-left:${depth * 12}px`}>
    <Button block selected={selection.includes(entry.path)} aria-pressed={selection.includes(entry.path)} class="stage-file-main" data-file-path={entry.path} title={entry.oldPath ? `${entry.oldPath} → ${entry.path}` : entry.path} aria-label={`Inspect ${entry.conflict ? 'conflicted' : staged ? 'staged' : 'unstaged'} ${entry.path}`} onclick={(event) => selectFile(entry, staged, event)} onkeydown={(event) => fileKey(event, entry, staged)} oncontextmenu={(event)=>fileContext(event,entry,staged)}>
      <span class={`file-status ${entry.conflict ? 'text-warn' : statusTone(status(entry, staged))}`}>{status(entry, staged)}</span>
      <GitFilePath path={entry.path} leafOnly={tree}/>
      {#if entry.conflict}<span class="conflict-label">Conflict</span>{/if}
    </Button>
    <span class="row-actions">
    {#if !staged && !entry.conflict}<Button size="xs" icon variant="danger" class="discard-file" disabled={!!git.busy || !!data?.operation || conflicts} aria-label={targets.length > 1 ? `Discard changes in ${targets.length} selected files` : `Discard changes in ${entry.path}`} title={targets.length > 1 ? `Discard changes in ${targets.length} selected files…` : 'Discard changes in this file…'} onclick={() => void discardFiles(targets)}><Icon name="trash-2" size={13} /></Button>{/if}
    <Button size="xs" variant="secondary" class={staged ? 'stage-action unstage-action' : 'stage-action'} disabled={!!git.busy} aria-label={targets.length > 1 ? `${staged ? 'Unstage' : 'Stage'} ${targets.length} selected files` : `${staged ? 'Unstage' : 'Stage'} ${entry.path}`} onclick={() => onact(staged ? 'unstage' : 'stage', targets)}>{staged ? 'Unstage' : 'Stage'}{targets.length > 1 ? ` ${targets.length} files` : ''}</Button>
    </span>
  </div>
{/snippet}

{#snippet fileTree(entries: GitFile[], staged: boolean, prefix = '', depth = 0)}
  {#each folders(entries, prefix) as folder (folder)}
    {@const folderPath = prefix + folder + '/'}
    {@const key = `${staged}:${folderPath}`}
    {@const children = entries.filter(file => file.path.startsWith(folderPath))}
    {@const expanded = !collapsed.has(key)}
    <Button block class="file-folder" style={`padding-left:${5 + depth * 12}px`} aria-expanded={expanded} aria-label={`${staged ? 'Staged' : 'Unstaged'} folder ${folderPath.slice(0,-1)}`} onclick={() => toggle(key)}><Icon name="chevron-down" class={expanded ? 'folder-chevron' : 'folder-chevron collapsed'} size={12} /><Icon name="folder" size={14} /><span>{folder}</span><small>{children.length}</small></Button>
    {#if expanded}<div transition:disclosureSlide>{@render fileTree(children, staged, folderPath, depth + 1)}</div>{/if}
  {/each}
  {#each entries.filter(file => !file.path.slice(prefix.length).includes('/')) as entry (entry.path)}{@render fileRow(entry, staged, depth)}{/each}
{/snippet}

<div class="staging-panel" class:ai-working={!!git.aiCommit} aria-busy={!!git.aiCommit}>
  <div class="inspector-heading"><h3>Changes <span>{#if initialLoading}<Skeleton width="16px" height="12px"/>{:else}{data?.files.length ?? '—'}{/if}</span></h3><Button size="xs" class="ai-action" aria-label="Auto-commit with AI" title="Group all changes into commits with AI and create them right away. Asks first if it suggests leaving files out." disabled={!data?.files.length || !!git.busy || git.draftingMessage || conflicts || !!data?.operation} loading={git.busy === 'prepare-ai-commit'} onclick={() => void aiCommit()}><Icon name="sparkles" size={13}/>Auto-commit</Button><div class="seg" role="group" aria-label="Changed file layout"><Button size="xs" icon disabled={!!git.aiCommit} selected={!tree} aria-label="File list view" title="File list" onclick={() => setTree(false)}><Icon name="list" size={14} /></Button><Button size="xs" icon disabled={!!git.aiCommit} selected={tree} aria-label="File tree view" title="File tree" onclick={() => setTree(true)}><Icon name="folder" size={14} /></Button></div></div>
  {#if git.aiCommit}
    {@const job = git.aiCommit}
    {#if job.phase === 'review'}
      <div class="ai-review">
        <strong>Suggested files to leave uncommitted</strong>
        <ul>{#each job.excluded ?? [] as file}<li><code>{file.path}</code> — {file.reason}</li>{/each}</ul>
        <Button size="xs" variant="primary" disabled={job.stopping} onclick={() => void git.acceptAICommitExclusions()}>{job.total ? `Create ${job.total} ${job.total === 1 ? 'commit' : 'commits'}` : 'Keep all files uncommitted'}</Button>
        <Button size="xs" disabled={job.stopping} onclick={() => void git.cancelAICommit()}>Cancel</Button>
      </div>
    {:else}
      <div class="ai-progress" class:stopping={job.stopping}>
        <Icon name="loader-circle" size={15} class="ai-spinner"/>
        <div role="status" aria-live="polite" aria-atomic="true">
          <strong>{job.stopping ? (job.phase === 'committing' ? 'Finishing current commit…' : 'Cancelling…') : job.phase === 'committing' && !job.total ? 'Keeping files uncommitted…' : job.phase === 'committing' ? `Committing ${Math.min(job.completed + 1, job.total)} of ${job.total}…` : job.phase === 'starting' ? 'Checking changes…' : 'Grouping changes…'}</strong>
          {#if job.subject && !job.stopping}<span title={job.subject}>{job.subject}</span>{/if}
        </div>
        <Button size="xs" disabled={!job.id || job.stopping} onclick={() => void git.cancelAICommit()}>{job.stopping ? 'Stopping…' : 'Cancel'}</Button>
      </div>
    {/if}
  {/if}
  <div class="staging-files" inert={!!git.aiCommit}>
    {#each groups as group (group.title)}
      <section class="stage-group" aria-label={`${group.title} files`}>
        <div class="stage-heading"><h4>{group.title}<span>{#if initialLoading}<Skeleton width="16px" height="12px"/>{:else}{data ? group.entries.length : '—'}{/if}</span></h4>{#if !group.staged}<Button size="xs" variant="danger" class="discard-all" aria-label="Discard all unstaged changes" title={data?.operation || conflicts ? 'Finish the current operation before discarding changes' : 'Discard all unstaged changes…'} disabled={!unstaged.length || !!git.busy || !!data?.operation || conflicts} loading={git.busy === 'prepare-discard' || git.busy === 'discard'} onclick={() => void discardFiles()}>Discard all…</Button>{/if}<div class="stage-group-actions" class:joined={selectedPaths(group.staged).length > 0}>{#if selectedPaths(group.staged).length}<Button size="xs" variant="secondary" class={group.staged ? 'unstage-selected' : ''} disabled={!!git.busy} aria-label={`${group.staged ? 'Unstage' : 'Stage'} ${selectedPaths(group.staged).length} selected files`} onclick={() => onact(group.staged ? 'unstage' : 'stage', selectedPaths(group.staged))}>{group.staged ? 'Unstage' : 'Stage'} {selectedPaths(group.staged).length}</Button>{/if}<Button size="xs" variant="secondary" class={group.staged ? 'unstage-all' : ''} aria-label={group.staged ? 'Unstage all' : 'Stage all'} disabled={!group.entries.length || !!git.busy} onclick={() => onact(group.staged ? 'unstage' : 'stage', group.entries.map(file => file.path))}>{selectedPaths(group.staged).length ? 'All' : group.staged ? 'Unstage all' : 'Stage all'}</Button></div></div>
        <div class="stage-scroll">
          {#if initialLoading}<div class="files-skeleton" aria-hidden="true">{#each Array(group.staged ? 3 : 7) as _, index}<div class="file-placeholder"><Skeleton width="12px" height="12px"/><Skeleton width={`${[85,66,76,58][index % 4]}%`} height="12px"/></div>{/each}</div>{/if}
          {#if tree}{@render fileTree(group.entries, group.staged)}{:else}{#each group.entries as entry (entry.path)}{@render fileRow(entry, group.staged, 0)}{/each}{/if}
          {#if data && !group.entries.length}<p class="stage-empty">{group.staged ? 'Stage files to include in your commit.' : 'No unstaged changes.'}</p>{/if}
        </div>
      </section>
    {/each}
  </div>
  <form inert={!!git.aiCommit} class="commit-composer" onsubmit={submit}>
    <div class="composer-heading"><label for={`${id}-subject`}>Commit message</label><Button size="xs" class="ai-action" loading={git.draftingMessage} disabled={!data || !staged.length || conflicts || !!data.operation || !!git.busy || git.draftingMessage} title="Draft a message from staged changes using your AI settings" aria-label="Generate commit message with AI" onclick={() => void git.draftCommitMessage()}><Icon name="sparkles" size={13}/>{git.draftingMessage ? 'Drafting…' : 'Draft message'}</Button></div>
    {#if git.draftError}<p class="draft-error" role="alert">{git.draftError}</p>{/if}
    <div class="subject-field" class:has-reset={!!data?.mergeMessage && data.operation === 'merge'} class:has-count={subjectLength > 50}>
    <input id={`${id}-subject`} aria-label="Commit subject" placeholder={git.amendLoading ? 'Loading last commit…' : 'Summary'} bind:value={git.subject} onkeydown={commitShortcut} disabled={!!git.busy || !data} maxlength="1000" />
      {#if subjectLength > 50}<span class="subject-count" class:long={subjectLength > 72} title={subjectLength > 72 ? 'Git tools cut a summary after 72 characters' : 'Summaries read best up to 72 characters'}>{subjectLength}</span>{/if}
      {#if data?.operation === 'merge' && data.mergeMessage}<Button icon size="xs" class="reset-merge-message" aria-label="Reset merge message" title="Reset to default merge message" disabled={!!git.busy} onclick={() => git.resetMergeMessage()}><Icon name="rotate-ccw" size={13}/></Button>{/if}
    </div>
    <textarea aria-label="Commit body" placeholder="Description (optional)" rows="3" bind:value={git.body} onkeydown={commitShortcut} disabled={!!git.busy || !data} maxlength="19000"></textarea>
    <div class="commit-options"><label class="amend-option"><Checkbox checked={git.amend} onchange={(event) => void git.setAmend(event.currentTarget.checked)} disabled={!!git.busy || !!data?.operation || !data?.head} /><span>Amend last commit</span>{#if git.amend && git.amendHead}<code>{git.amendHead.slice(0, 8)}</code>{/if}</label><Button size="xs" icon class="signing-icon" aria-label={signingLabel} {...signingTooltip}><Icon name={data?.signing?.enabled ? 'shield-check' : 'info'} size={14} /></Button></div>
    {#if amendStale}<p class="conflict-note" role="alert">HEAD changed since you selected Amend. Turn Amend off, review the last commit, then enable it again.</p>{/if}
    <p class="commit-blocker" id={`${id}-blocker`}>{commitBlocker || (canCommit ? '⌘↩ to commit' : '')}</p>
    <Button block variant="primary" loading={git.busy === 'commit' || git.busy === 'amend' || git.busy === 'check-amend' || (git.busy === 'continue' && data?.operation === 'merge')} disabled={!canCommit} aria-describedby={`${id}-blocker`} class={`commit-button ${justCommitted ? 'committed' : ''}`} type="submit"><Icon name="check" size={14} />{justCommitted && !canCommit ? 'Committed' : data?.operation === 'merge' ? 'Complete merge' : `${git.amend ? 'Amend' : 'Commit'} ${staged.length ? `${staged.length} ${staged.length === 1 ? 'file' : 'files'}` : 'staged changes'}`}</Button>
  </form>
</div>

<style>
  .staging-panel { grid-row:1 / -1; display:grid; grid-template-rows:auto minmax(140px,1fr) auto; min-height:0; min-width:0; overflow:auto; }
  .inspector-heading { display:grid; grid-template-columns:minmax(0,1fr) auto auto; gap:6px; align-items:center; min-height:36px; padding:4px 10px; border-bottom:1px solid var(--color-edge); }
  .inspector-heading h3 { display:flex; gap:8px; align-items:center; font-size:14px; font-weight:600; }
  .inspector-heading h3 span { font-size:12px; font-weight:400; color:var(--color-ink-2); }
  .inspector-heading h3 span,.stage-heading h4 span,.amend-option code { font-family:var(--font-mono); font-variant-numeric:tabular-nums; }
  .staging-panel :global(.file-folder > small) { font-family:var(--font-mono); font-variant-numeric:tabular-nums; }
  .staging-panel :global(.ai-action) { color:var(--color-accent-ink); }
  .staging-panel :global(.ai-action > svg) { color:var(--color-accent-ink); }
  .staging-panel.ai-working { grid-template-rows:auto auto minmax(140px,1fr) auto; }
  .ai-working .staging-files,.ai-working .commit-composer { opacity:.5; }
  .ai-review { padding:8px 10px; font-size:13px; }
  .ai-review ul { max-height:25vh; overflow:auto; padding-left:18px; margin:6px 0; overflow-wrap:anywhere; }
  .ai-progress { position:relative; overflow:hidden; display:flex; align-items:center; gap:8px; padding:8px 10px; background:color-mix(in srgb,var(--color-accent) 10%,var(--color-panel)); border-block:1px solid color-mix(in srgb,var(--color-accent) 35%,var(--color-edge)); }
  .ai-progress::after { content:''; position:absolute; bottom:0; left:0; width:35%; height:2px; background:var(--color-accent); animation:ai-progress-slide 1.6s ease-in-out infinite; }
  .ai-progress.stopping::after { animation-play-state:paused; opacity:.4; }
  .ai-progress :global(.ai-spinner) { color:var(--color-accent); animation:loading-ring .9s linear infinite; }
  @keyframes ai-progress-slide { from { transform:translateX(-100%); } to { transform:translateX(390%); } }
  .ai-progress > div { display:grid; gap:4px; flex:1; min-width:0; }
  .ai-progress strong { font-size:13px; font-weight:600; }
  .ai-progress span { font-size:12px; color:var(--color-ink-2); overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .stage-group-actions.joined { gap:0; }
  .stage-group-actions.joined :global(button:first-child) { border-top-right-radius:0; border-bottom-right-radius:0; }
  .stage-group-actions.joined :global(button:last-child) { border-top-left-radius:0; border-bottom-left-radius:0; border-left:0; }
  .stage-group-actions.joined :global(button:focus-visible) { position:relative; z-index:1; }
  .staging-files { display:grid; grid-template-rows:minmax(60px,1fr) minmax(60px,1fr); min-height:0; }
  .stage-group { display:grid; grid-template-rows:auto minmax(0,1fr); min-width:0; min-height:0; }
  .stage-group + .stage-group { border-top:1px solid var(--color-edge); }
  .stage-heading { display:flex; align-items:center; gap:4px; padding:4px 10px; }
  .stage-heading h4 { margin-right:auto; }
  .stage-heading h4 { display:flex; align-items:center; gap:7px; font-size:13px; font-weight:600; }
  .stage-heading h4 span { color:var(--color-ink-2); font-size:12px; font-weight:400; }
  .stage-scroll { overflow:auto; padding:0 5px 5px; min-height:0; }
  .stage-file { position:relative; display:flex; align-items:center; min-width:0; }
  .stage-group-actions { display:flex; gap:2px; align-items:center; }
  .stage-heading :global(.discard-all) { color:var(--color-bad); }
  /* Green moves a file towards the commit, red takes it back out. */
  .stage-group-actions :global(button),.stage-file :global(.stage-action) { --stage-color:var(--color-good); border:1px solid color-mix(in srgb,var(--stage-color) 45%,transparent); color:var(--stage-color); }
  .stage-group-actions :global(:is(.unstage-all,.unstage-selected)),.stage-file :global(.unstage-action) { --stage-color:var(--color-bad); }
  .stage-group-actions :global(button:enabled:hover),.stage-file :global(.stage-action:enabled:hover) { color:var(--stage-color); background:color-mix(in srgb,var(--stage-color) 16%,var(--color-canvas)); }
  .stage-file .row-actions { position:absolute; right:2px; top:2px; display:flex; gap:2px; padding-left:16px; border-radius:5px; background:linear-gradient(to right,transparent,var(--color-sel) 14px); opacity:0; pointer-events:none; transition:opacity 120ms ease-out; }
  .stage-file :global(.stage-action) { height:24px; background:var(--color-canvas); }
  .stage-file.arrived { animation:row-arrived 180ms ease-out; }
  @keyframes row-arrived { from { opacity:0; transform:translateY(-4px); } }
  .stage-file:hover .row-actions,.stage-file:focus-within .row-actions { opacity:1; pointer-events:auto; }
  .commit-options { display:flex; align-items:center; gap:6px; }
  .commit-options .amend-option { flex:1; min-width:0; }
  .commit-options :global(.signing-icon) { margin-left:auto; color:var(--color-ink-2); }
  .stage-file :global(.stage-file-main) { transition:none; flex:1; height:28px; gap:7px; text-align:left; min-width:0; padding:3px 5px; font-weight:400; }
  .stage-file :global(.stage-file-main:not([aria-pressed="true"])) { color:var(--color-ink-2); }
  .stage-file:hover :global(.stage-file-main),.stage-file :global(.stage-file-main[aria-pressed="true"]) { background:var(--color-sel); color:var(--color-ink); }
  .stage-file.conflicted { background:color-mix(in srgb,var(--color-warn) 12%,transparent); border-inline-start:2px solid var(--color-warn); }
  .conflict-label { color:var(--color-warn); font-size:11px; font-weight:600; }
  .file-status { width:12px; flex-shrink:0; text-align:center; font-family:var(--font-mono); font-size:12px; }
  :global(.file-folder) { height:28px; gap:5px; font-size:13px; font-weight:400; }
  .staging-panel :global(.file-folder > span) { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .staging-panel :global(.file-folder > small) { margin-left:auto; font-size:12px; color:var(--color-ink-2); }
  :global(.folder-chevron) { transition:transform 160ms ease-out; }
  :global(.folder-chevron.collapsed) { transform:rotate(-90deg); }
  .file-placeholder { display:flex; align-items:center; gap:7px; height:28px; padding:3px 5px; }
  .file-placeholder > :global(.skeleton:first-child) { flex-shrink:0; }
  .stage-empty { padding:6px 6px 12px; font-size:13px; color:var(--color-ink-2); line-height:1.6; }
  .commit-composer { display:grid; gap:7px; padding:10px; border-top:1px solid var(--color-edge); }
  .composer-heading { display:flex; align-items:center; justify-content:space-between; gap:8px; }
  .draft-error { color:var(--color-bad); font-size:12px; line-height:1.5; }
  .commit-composer label { font-size:13px; font-weight:500; }
  .subject-field { position:relative; min-width:0; }
  .subject-field.has-reset input { padding-right:34px; }
  .subject-field.has-count input { padding-right:36px; }
  .subject-field.has-reset.has-count input { padding-right:62px; }
  .subject-count { position:absolute; right:9px; top:50%; translate:0 -50%; color:var(--color-ink-2); font-size:12px; font-variant-numeric:tabular-nums; }
  .has-reset .subject-count { right:34px; }
  .subject-count.long { color:var(--color-warn); }
  .commit-blocker { min-height:16px; margin-bottom:-2px; font-size:12px; line-height:16px; color:var(--color-ink-2); }
  .commit-composer :global(.commit-button) { height:32px; justify-content:center; }
  .commit-composer :global(.commit-button.committed) { opacity:1; }
  .commit-composer :global(.committed > svg) { color:var(--color-good); animation:commit-done 180ms ease-out; }
  @keyframes commit-done { from { opacity:0; transform:scale(.6); } }
  .subject-field :global(.reset-merge-message) { position:absolute; right:5px; top:5px; opacity:0; pointer-events:none; }
  .subject-field:hover :global(.reset-merge-message), .subject-field:focus-within :global(.reset-merge-message) { opacity:1; pointer-events:auto; }
  .commit-composer input,.commit-composer textarea { min-width:0; width:100%; border:1px solid var(--color-edge); border-radius:5px; padding:7px 9px; background:var(--color-panel); color:var(--color-ink); font-size:13px; line-height:1.5; outline:none; }
  .commit-composer textarea { resize:vertical; min-height:64px; max-height:140px; }
  .commit-composer input:focus,.commit-composer textarea:focus { border-color:var(--color-accent); }
  .commit-composer input::placeholder,.commit-composer textarea::placeholder { color:var(--color-ink-2); }
  .amend-option { display:flex; align-items:center; gap:7px; cursor:pointer; }
  .amend-option code { margin-left:auto; color:var(--color-ink-2); font-size:12px; font-weight:400; }
  .conflict-note { color:var(--color-warn); font-size:12px; }
  @media (prefers-reduced-motion: reduce) { .ai-progress::after { animation:none; width:100%; opacity:.4; } .ai-progress :global(.ai-spinner) { animation:none; } :global(.folder-chevron),.stage-file .row-actions { transition:none; } .stage-file.arrived,.commit-composer :global(.committed > svg) { animation:none; } }
  @media (hover:none) { .stage-file .row-actions { opacity:1; pointer-events:auto; } }
</style>
