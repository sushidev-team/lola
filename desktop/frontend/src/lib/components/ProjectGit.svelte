<script lang="ts">
  import { tick, untrack, onDestroy, type Snippet } from 'svelte';
  import Button from './Button.svelte';
  import Skeleton from './Skeleton.svelte';
  import MenuItem from './MenuItem.svelte';
  import GitFilePath from './GitFilePath.svelte';
  import ProjectGitStaging from './ProjectGitStaging.svelte';
  import ProjectGitError from './ProjectGitError.svelte';
  import ProjectGitRail from './ProjectGitRail.svelte';
  import ProjectGitSectionFilter from './ProjectGitSectionFilter.svelte';
  import { compileSectionFilter, emptySectionFilters, filterActive, readSectionFilters, saveSectionFilters, stashBranch } from '$lib/gitsectionfilters';
  import ProjectGitActionMenu from './ProjectGitActionMenu.svelte';
  import ProjectGitWorktree from './ProjectGitWorktree.svelte';
  import ProjectGitPullRequest from './ProjectGitPullRequest.svelte';
  import ProjectGitPublish from './ProjectGitPublish.svelte';
  import ProjectGitNewBranch from './ProjectGitNewBranch.svelte';
  import { GitActions, type GitDestination } from '$lib/gitactions.svelte';
  import { gitCommitTooltip } from '$lib/gittooltip';
  import { tooltip } from '$lib/tooltip';
  import { confirm } from '$lib/confirm.svelte';
  import { nav } from '$lib/nav.svelte';
  import { store } from '$lib/store.svelte';
  import { daemonDown, DAEMON_DOWN } from '$lib/daemondown';
  import {branchRemote, pairedBranch, branchPRs, type BranchPR} from '$lib/gitrefdisplay';
  import { openSession } from '$lib/projectActions';
  import { disclosureMotion, disclosureSlide } from '$lib/disclosureMotion';
  import { gitColumns, readGitColumns, saveGitColumns, defaultGitColumns, fitGitColumns, type GitColumnID } from '$lib/gitcolumns';
  import GitProviderIcon from './GitProviderIcon.svelte';
  import Icon from './Icon.svelte';
  import ProjectGitConflict from './ProjectGitConflict.svelte';
  import ProjectGitDiff from './ProjectGitDiff.svelte';
  import GitAvatar from './GitAvatar.svelte';
  import { projectGitState, type ProjectGitState } from '$lib/projectgit.svelte';
  import { changeCounts, folderFirstFiles, unstagedFiles, workingGraphConnection, worktreeChanges, type GitWorktree, commitGraph, defaultBranchTip, graphColor, graphPath, branchesByCommit, branchTree, type BranchNode, GRAPH_LANE_WIDTH, GRAPH_NODE_X, selectCommits, type GitArea, type GitDiffFile, type GitFile, type GitRef, type GitRemote } from '$lib/projectgit';
  import { agoPhrase, exactTime } from '$lib/time';
  import { middleParts } from '$lib/middletruncate';

  let { project, heading, actions, windowInset = false, active = true }: { project: string; heading?: Snippet; actions?: Snippet; windowInset?: boolean; active?: boolean } = $props();
  const rowHeight = 34;
  let worktree = $state('');
  let ref = $state('');
  let query = $state('');
  let searchOpen = $state(false);
  let searchInput = $state<HTMLInputElement>();
  let columnMenu = $state(false);
  let columnOptions = $state<HTMLDivElement>();
  async function toggleColumnMenu() { columnMenu = !columnMenu; if (columnMenu) { await tick(); columnOptions?.querySelector<HTMLButtonElement>('[role=menuitemcheckbox]:not(:disabled)')?.focus(); } }
  function menuKey(event: KeyboardEvent) {
    const items = Array.from(columnOptions?.querySelectorAll<HTMLButtonElement>('[role^=menuitem]:not(:disabled)') ?? []);
    const index = items.indexOf(document.activeElement as HTMLButtonElement);
    if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) { event.preventDefault(); items[event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (index + (event.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length]?.focus(); }
    if (event.key === 'Escape') { event.stopPropagation(); columnMenu = false; columnOptions?.querySelector<HTMLButtonElement>('[aria-haspopup]')?.focus(); }
  }
  let columnPrefs = $state(readGitColumns());
  let historyWidth = $state(0);
  const fitted = $derived(fitGitColumns(gitColumns.filter(c => !columnPrefs.hidden.includes(c.id)).map(c => ({ id: c.id, width: wantedWidth(c.id) })), historyWidth));
  const shownColumns = $derived(gitColumns.filter(c => fitted.widths.has(c.id)));
  const shows = (id: GitColumnID) => fitted.widths.has(id);
  const columnTemplate = $derived(shownColumns.map(c => c.id === 'subject' && (columnPrefs.widths.subject === undefined || fitted.dropped.length) ? `minmax(${columnWidth(c.id)}px,1fr)` : `${columnWidth(c.id)}px`).join(' '));
  const detailsOffset = $derived(8 + shownColumns.slice(0, shownColumns.findIndex(column => column.id === 'subject')).reduce((sum, column) => sum + columnWidth(column.id) + 10, 0));
  const tableWidth = $derived(fitted.total);
  function columnWidth(id: GitColumnID) { return fitted.widths.get(id) ?? wantedWidth(id); }
  function wantedWidth(id: GitColumnID) {
    const column = gitColumns.find(c => c.id === id)!;
    return id === 'graph' ? Math.max(columnPrefs.widths[id] ?? 0, search ? 40 : graphWidth) : columnPrefs.widths[id] ?? column.width;
  }
  function toggleColumn(id: GitColumnID) {
    if (id === 'subject') return;
    columnPrefs = { ...columnPrefs, hidden: columnPrefs.hidden.includes(id) ? columnPrefs.hidden.filter(c => c !== id) : [...columnPrefs.hidden, id] };
    saveGitColumns(columnPrefs);
  }
  function setColumnWidth(id: GitColumnID, width: number) {
    const c = gitColumns.find(c => c.id === id)!;
    columnPrefs = { ...columnPrefs, widths: { ...columnPrefs.widths, [id]: Math.round(Math.max(c.min, Math.min(c.max, width))) } };
    saveGitColumns(columnPrefs);
  }
  function resizeColumn(event: PointerEvent, id: GitColumnID) {
    if (event.button !== 0) return;
    event.preventDefault();
    const target = event.currentTarget as HTMLElement, start = event.clientX, width = target.parentElement?.getBoundingClientRect().width || columnWidth(id);
    target.setPointerCapture(event.pointerId);
    const move = (e: PointerEvent) => setColumnWidth(id, width + e.clientX - start);
    const finish = () => { target.removeEventListener('pointermove', move); target.removeEventListener('lostpointercapture', finish); };
    target.addEventListener('pointermove', move); target.addEventListener('lostpointercapture', finish);
  }
  type Sidebar = 'rail' | 'inspector';
  const sidebarDefaults = {rail:260, inspector:320};
  function readSidebarWidths() {
    try {
      const saved = JSON.parse(localStorage.getItem('lola.git.sidebar-widths') || '{}');
      return {rail:Number.isFinite(saved.rail) ? Math.max(180,Math.min(480,saved.rail)) : 260, inspector:Number.isFinite(saved.inspector) ? Math.max(240,Math.min(600,saved.inspector)) : 320};
    } catch { return {...sidebarDefaults}; }
  }
  let sidebarWidths = $state(readSidebarWidths());
  let workbenchWidth = $state(1200);
  let resizingSidebar = $state<Sidebar | ''>('');
  const availableWidth = $derived(workbenchWidth || 1200);
  const railMax = $derived(Math.max(180,Math.min(480,availableWidth - 560)));
  const railWidth = $derived(Math.min(sidebarWidths.rail,railMax));
  const inspectorMax = $derived(Math.max(240,Math.min(600,availableWidth - (availableWidth > 950 ? railWidth : 0) - 320)));
  const inspectorWidth = $derived(Math.min(sidebarWidths.inspector,inspectorMax));
  function setSidebarWidth(side: Sidebar, width: number) {
    sidebarWidths = {...sidebarWidths,[side]:Math.round(Math.max(side === 'rail' ? 180 : 240,Math.min(side === 'rail' ? railMax : inspectorMax,width)))};
    try { localStorage.setItem('lola.git.sidebar-widths',JSON.stringify(sidebarWidths)); } catch { /* retain the current layout */ }
  }
  function resizeSidebar(event: PointerEvent, side: Sidebar) {
    if (event.button !== 0) return;
    event.preventDefault();
    const target = event.currentTarget as HTMLElement, start = event.clientX, width = side === 'rail' ? railWidth : inspectorWidth;
    target.setPointerCapture(event.pointerId); resizingSidebar = side;
    const move = (e: PointerEvent) => setSidebarWidth(side,width + (e.clientX - start) * (side === 'rail' ? 1 : -1));
    const finish = () => { resizingSidebar = ''; target.removeEventListener('pointermove',move); target.removeEventListener('lostpointercapture',finish); };
    target.addEventListener('pointermove',move); target.addEventListener('lostpointercapture',finish);
  }
  function sidebarKey(event: KeyboardEvent, side: Sidebar) {
    if (!['ArrowLeft','ArrowRight','Home','End'].includes(event.key)) return;
    event.preventDefault(); event.stopPropagation();
    const width = side === 'rail' ? railWidth : inspectorWidth;
    setSidebarWidth(side,event.key === 'Home' ? (side === 'rail' ? 180 : 240) : event.key === 'End' ? (side === 'rail' ? railMax : inspectorMax) : width + (event.key === 'ArrowRight' ? 10 : -10) * (side === 'rail' ? 1 : -1));
  }
  async function openSearch() { searchOpen = true; columnMenu = false; await tick(); searchInput?.focus(); searchInput?.select(); }
  function closeSearch() { searchOpen = false; query = ''; }
  function searchKey(event: KeyboardEvent) {
    if (!active) return;
    if (event.defaultPrevented || nav.overlay || confirm.request) return;
    if (event.target instanceof Element && event.target.closest('[aria-label="Merge editor"]')) return;
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f' && !nav.overlay && !confirm.request) { event.preventDefault(); void openSearch(); }
    if (event.key === 'Escape') { if (columnMenu) columnMenu = false; else if (searchOpen) closeSearch(); }
  }
  let lastSearchRequest = untrack(() => nav.gitSearchRequest);
  $effect(() => { if (nav.gitSearchRequest !== lastSearchRequest) { lastSearchRequest = nav.gitSearchRequest; void openSearch(); } });
  let limit = $state(200);
  let selected = $state<string[]>([]);
  let comparisonBranches = $state<GitRef[]>([]);
  const comparingBranches = $derived(selected.length === 2 && selected.every((sha, index) => comparisonBranches[index]?.sha === sha));
  function comparisonLabel(index: number) { return comparingBranches ? comparisonBranches[index].name : selected[index].slice(0,8); }
  let area = $state<GitArea | ''>('');
  let diffOpen = $state(false);
  let path = $state('');
  let activeFile = $state('');
  let showRail = $state(false);
  let draggedBranch = $state<GitRef | null>(null);
  let dropTarget = $state('');
  let newWorktree = $state<{git: ProjectGitState; branch: GitRef; historyRef: string; limit: number} | null>(null);
  function openNewWorktree(branch: GitRef) {
    if (git.busy || data?.operation) return;
    gitActions.close(); publishBranch = null; newBranch = null;
    newWorktree = {git, branch:{...branch}, historyRef:ref, limit};
  }
  let publishBranch = $state<{git: ProjectGitState; branch: GitRef; destination?: GitDestination; historyRef: string; limit: number} | null>(null);
  function openPublish(branch: GitRef, destination?: GitDestination) {
    if (git.busy || data?.operation) return;
    git.error = ''; newWorktree = null; newBranch = null; gitActions.close();
    publishBranch = {git, branch: {...branch}, destination, historyRef: ref, limit};
  }
  let newBranch = $state<{ git: ProjectGitState; start: { sha: string; label: string; ref?: string }; refs: GitRef[]; historyRef: string; limit: number } | null>(null);
  function openNewBranch(sha: string, label: string, baseRef?: string) {
    if (!sha || git.busy || data?.operation) return;
    gitActions.close(); cancelBranchDrag();
    publishBranch = null; newWorktree = null;
    newBranch = { git, start: { sha, label, ref: baseRef }, refs: (data?.refs ?? []).map(branch => ({ ...branch })), historyRef: ref, limit };
  }
  let newPR = $state<{git:ProjectGitState;branch:GitRef;target?:GitRef;historyRef:string;limit:number}|null>(null);
  function openPullRequest(branch = data?.refs.find(r=>r.current&&!r.remote), target?:GitRef) {
    if(!branch||git.busy||data?.operation)return;
    gitActions.close();cancelBranchDrag();publishBranch=null;newWorktree=null;newBranch=null;
    newPR={git,branch:{...branch},target:target?{...target}:undefined,historyRef:ref,limit};
  }
  const gitActions = new GitActions(() => ({ git, ref, limit, configuredPath }), {
    viewHistory: chooseRef,
    revealPulledTip: branch => { if (active) void goToBranch(branch, 'pull'); },
    compareBranches: (source, target) => { branchJump++; comparisonBranches = [target, source]; selected = [target.sha, source.sha]; area = 'commit'; diffOpen = true; path = ''; activeFile = ''; },
    createPullRequest: openPullRequest,
    openWorktree: (value) => chooseWorktree(value === configuredPath ? '' : value),
    openSession: (id) => openSession(id, project),
    startSessionHere: (checkout) => nav.newSession(project, { checkout }),
    isManagedWorktree: (tree) => !!store.sessionForWorktree(tree.path),
    removeManagedWorktree: (tree, deleteBranch, onRemoved) => store.askRemoveManagedWorktree(tree.path, {branch: deleteBranch ? tree.branch : "", onRemoved}),
    viewCommit: showCommitDiff,
    createBranch: openNewBranch,
    publishBranch: openPublish,
    createWorktree: openNewWorktree,
    inspectFile,
    stageFiles: (paths, staged) => void act(staged ? 'unstage' : 'stage', paths),
    compareWorking: (sha) => {selected = [sha]; area = 'working'; diffOpen = true; path = ''; activeFile = '';},
    canCompareCommit: (sha) => selected.length === 1 && selected[0] !== sha,
    compareCommit: (sha) => { selected = selectCommits(selected, sha, true); area = 'commit'; diffOpen = false; path = ''; activeFile = ''; },
  });
  let cancelBranchDrag = () => {};
  let suppressClickUntil = 0;
  let workspace: HTMLDivElement;
  function copyBranchBadge(source: HTMLElement, rect: DOMRect) {
    const copy = source.cloneNode(true) as HTMLElement;
    const originals = [source, ...source.querySelectorAll('*')];
    const copies = [copy, ...copy.querySelectorAll('*')];
    // Preserve the rendered appearance when moving the copy outside its rail/
    // graph ancestors. A DOM clone carries no source event listeners.
    originals.forEach((original, index) => {
      const clone = copies[index] as HTMLElement | SVGElement;
      const style = getComputedStyle(original);
      for (const property of Array.from(style)) clone.style.setProperty(property, style.getPropertyValue(property), 'important');
      clone.style.setProperty('pointer-events', 'none', 'important');
      clone.style.setProperty('transition', 'none', 'important');
      clone.removeAttribute('id'); clone.removeAttribute('title'); clone.removeAttribute('aria-describedby');
    });
    copy.classList.add('branch-drag-ghost');
    copy.setAttribute('aria-hidden', 'true'); copy.inert = true;
    for (const [property, value] of Object.entries({ position:'fixed', margin:'0', width:`${rect.width}px`, height:`${rect.height}px`, 'box-sizing':'border-box', 'z-index':'10001' })) copy.style.setProperty(property, value, 'important');
    document.body.append(copy);
    return copy;
  }
  function clickAfterDrag(event: MouseEvent) {
    if (Date.now() >= suppressClickUntil) return false;
    event.preventDefault(); event.stopPropagation(); return true;
  }
  function pointerTarget(event: PointerEvent) {
    const hit = document.elementFromPoint(event.clientX, event.clientY);
    if (!hit || !workspace?.contains(hit)) return null;
    const name = hit.closest<HTMLElement>('[data-branch-ref]')?.dataset.branchRef;
    // Branch actions need an explicit ref; ancestry does not identify a target.
    return data?.refs.find(branch => branch.fullName === name);
  }
  function startBranchDrag(event: PointerEvent, branch?: GitRef) {
    if (!branch || git.busy || data?.operation || event.button !== 0 || event.isPrimary === false) return;
    cancelBranchDrag();
    const node = event.currentTarget as HTMLElement, pointer = event.pointerId;
    const source = (event.target instanceof Element ? event.target.closest<HTMLElement>('[data-branch-ref]') : null) ?? node;
    const sourceRect = source.getBoundingClientRect();
    const start = { x: event.clientX, y: event.clientY };
    let preview: HTMLElement | undefined;
    let active = false;
    const clear = () => {
      window.removeEventListener('pointermove', move, true);
      window.removeEventListener('pointerup', finish, true);
      window.removeEventListener('pointercancel', cancel, true);
      window.removeEventListener('keydown', escape, true);
      window.removeEventListener('blur', cancel);
      node.removeEventListener('lostpointercapture', cancel);
      if (node.hasPointerCapture?.(pointer)) node.releasePointerCapture(pointer);
      preview?.remove(); preview = undefined;
      draggedBranch = null; dropTarget = ''; cancelBranchDrag = () => {};
    };
    const cancel = () => { if (active) suppressClickUntil = Date.now() + 300; clear(); };
    const escape = (e: KeyboardEvent) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); cancel(); } };
    const move = (e: PointerEvent) => {
      if (e.pointerId !== pointer) return;
      if (!active && Math.hypot(e.clientX - start.x, e.clientY - start.y) < 5) return;
      if (!active) {
        active = true; draggedBranch = { ...branch }; gitActions.close();
        preview = copyBranchBadge(source, sourceRect);
        node.setPointerCapture?.(pointer);
        // Also dismiss delayed previews; no native drag session is created.
        node.dispatchEvent(new Event('dragstart', { bubbles: true, cancelable: true }));
        window.getSelection()?.removeAllRanges();
      }
      e.preventDefault();
      preview?.style.setProperty('left', `${sourceRect.left + e.clientX - start.x}px`, 'important');
      preview?.style.setProperty('top', `${sourceRect.top + e.clientY - start.y}px`, 'important');
      const target = pointerTarget(e);
      dropTarget = target && gitActions.canDrop(branch,target) ? target.fullName : '';
    };
    const finish = (e: PointerEvent) => {
      if (e.pointerId !== pointer) return;
      if (active && !git.busy) {
        e.preventDefault(); suppressClickUntil = Date.now() + 300;
        const target = pointerTarget(e);
        if (target && gitActions.canDrop(branch,target)) dropBranch(e, target);
      }
      clear();
    };
    cancelBranchDrag = cancel;
    window.addEventListener('pointermove', move, true);
    window.addEventListener('pointerup', finish, true);
    window.addEventListener('pointercancel', cancel, true);
    window.addEventListener('keydown', escape, true);
    window.addEventListener('blur', cancel);
    node.addEventListener('lostpointercapture', cancel);
  }
  onDestroy(() => { cancelBranchDrag(); gitActions.dispose(); });
  function dropBranch(event: MouseEvent, branch?: GitRef) {
    if (!draggedBranch || !branch) return;
    const source = draggedBranch;
    if (source.fullName === branch.fullName) gitActions.openBranch(branch, event);
    else gitActions.dropBranches(source, branch, event);
  }
  function isGraphPR(event: Event) {
    return event.target instanceof Element && !!event.target.closest('.pr-link');
  }
  function eventBranch(event: Event) {
    const name = event.target instanceof Element ? event.target.closest<HTMLElement>('[data-branch-ref]')?.dataset.branchRef : undefined;
    return data?.refs.find(branch => branch.fullName === name);
  }
  function keyboardContext(event: KeyboardEvent) {
    if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return;
    event.preventDefault(); event.stopPropagation();
    const node = event.target as HTMLElement, rect = node.getBoundingClientRect();
    node.dispatchEvent(new MouseEvent('contextmenu', { bubbles:true, cancelable:true, clientX:rect.left + 12, clientY:rect.bottom }));
  }
  let collapsedFolders = $state<Set<string>>(new Set());
  let sectionFilters = $state(emptySectionFilters());
  let hoveredLane = $state<number | null>(null);
  let expandedRefs = $state('');
  let focusedLane = $state<number | null>(null);
  const tracedLane = $derived(hoveredLane ?? focusedLane);
  const git = $derived(projectGitState(project, worktree));
  const configuredPath = $derived(projectGitState(project, '').snapshot?.path ?? '');
  const data = $derived(git.snapshot);
  // A PEEK shows another checkout's uncommitted files in the inspector without
  // leaving this one: the history, the toolbar and every branch action stay on
  // the active checkout, and only staging, commit and the diff follow the peek.
  let peekPath = $state('');
  const peek = $derived(peekPath ? projectGitState(project, peekPath) : null);
  const peekTree = $derived(peekPath ? data?.worktrees.find(tree => tree.path === peekPath) : undefined);
  const view = $derived(peek ?? git);
  const currentRef = $derived(data?.refs.find(branch => branch.current && !branch.remote));
  const canPush = $derived(!!currentRef?.ahead || (!!data?.branch && !data.upstream && !!data.remotes?.length));
  const initialLoading = $derived(!data && !git.error);
  const workingCounts = $derived(changeCounts(data?.files ?? []));
  const worktrees = $derived(git.worktrees);
  const namedRefs = $derived(data?.refs.filter(branch => branch.name !== 'HEAD' && !(branch.remote && branch.name.endsWith('/HEAD'))) ?? []);
  const localRefs = $derived(namedRefs.filter(branch => !branch.remote));
  const remoteRefs = $derived(namedRefs.filter(branch => branch.remote));
  const localMatch = $derived(compileSectionFilter(sectionFilters.local));
  const remoteMatch = $derived(compileSectionFilter(sectionFilters.remote));
  const worktreeMatch = $derived(compileSectionFilter(sectionFilters.worktrees));
  const stashMatch = $derived(compileSectionFilter(sectionFilters.stashes));
  const filteredLocal = $derived(localRefs.filter(branch => {
    const checkedOut = !!data?.worktrees.some(tree => tree.branch === branch.name);
    const status = sectionFilters.local.status;
    return localMatch(branch.name, status === 'current' ? branch.current : status === 'checked-out' ? checkedOut : status === 'not-checked-out' ? !checkedOut : true);
  }));
  const filteredRemote = $derived(remoteRefs.filter(branch => {
    const tracked = localRefs.some(local => (local.upstream || (local.current ? data?.upstream : ''))?.replace(/^refs\/remotes\//, '') === branch.name);
    const status = sectionFilters.remote.status;
    return remoteMatch(branch.name, status === 'tracked' ? tracked : status === 'untracked' ? !tracked : true);
  }));
  const filteredWorktrees = $derived(worktrees.filter(tree => {
    const status = sectionFilters.worktrees.status;
    return worktreeMatch(`${tree.branch} ${tree.path}`, status === 'current' ? tree.path === data?.path : status === 'other' ? tree.path !== data?.path : status === 'locked' ? tree.locked : status === 'unlocked' ? !tree.locked : true);
  }));
  const filteredStashes = $derived(git.stashes.filter(stash => {
    const branch = stashBranch(stash.subject), status = sectionFilters.stashes.status;
    return stashMatch(stash.subject, status === 'current' ? !!branch && branch === data?.branch : status === 'other' ? !!branch && branch !== data?.branch : status === 'unknown' ? !branch : true);
  }));
  const localBranches = $derived(branchTree(filteredLocal));
  const commits = $derived(data?.commits ?? []);
  const graph = $derived(commitGraph(commits, defaultBranchTip(data?.refs ?? [], store.defaultBranchFor(project), commits)));
  const graphBySHA = $derived(new Map(graph.map(row => [row.sha, row])));
  const operationLabel = $derived(({ merge:'Merge', rebase:'Rebase', 'cherry-pick':'Cherry-pick', revert:'Revert' } as Record<string,string>)[data?.operation ?? ''] ?? 'Git operation');
  const workingColumns = $derived(data?.operation || workingCounts.conflicts ? shownColumns.filter(column => ['refs','graph','subject'].includes(column.id)) : shownColumns);
  const workingTemplate = $derived(workingColumns.map(column => column.id === 'subject' ? 'minmax(0,1fr)' : `${columnWidth(column.id)}px`).join(' '));
  const workingSummary = $derived(workingCounts.conflicts ? `${data?.operation ? operationLabel + ' · ' : ''}${workingCounts.conflicts} conflicted ${workingCounts.conflicts === 1 ? 'file' : 'files'}` : data?.operation ? `${operationLabel} in progress` : 'Working changes');
  const workingConnection = $derived(!query.trim() && data?.files.length ? workingGraphConnection(graph, data.head) : null);
  const workingX = $derived(GRAPH_NODE_X + (workingConnection?.lane ?? 0) * GRAPH_LANE_WIDTH);
  // Work in progress in the other checkouts, drawn above the commit each sits on.
  const otherChanges = $derived(query.trim() || !data ? new Map() as ReturnType<typeof worktreeChanges> : worktreeChanges(graph, worktrees, data.path, workingConnection));
  const otherChangeLanes = $derived(Math.max(-1, ...[...otherChanges.values()].flat().map(change => change.lane)));
  const graphWidth = $derived(Math.max(64, workingConnection ? workingX + GRAPH_LANE_WIDTH : 0, otherChangeLanes >= 0 ? GRAPH_NODE_X + (otherChangeLanes + 1) * GRAPH_LANE_WIDTH : 0, ...graph.map(row => row.width * GRAPH_LANE_WIDTH + GRAPH_NODE_X)));
  const branchHistory = $derived(branchesByCommit(commits, namedRefs));
  const refsAt = $derived.by(() => {
    const result = new Map<string, GitRef[]>();
    for (const branch of [...namedRefs].sort((a, b) => Number(b.current) - Number(a.current) || Number(a.remote) - Number(b.remote) || a.name.localeCompare(b.name))) result.set(branch.sha, [...(result.get(branch.sha) ?? []), branch]);
    return result;
  });
  const remoteGroups = $derived.by(() => {
    const remotes = [...(data?.remotes ?? [])];
    const branches = filteredRemote;
    for (const branch of branches) {
      if (!remoteFor(branch, remotes)) {
        const name = branch.name.split('/')[0];
        if (!remotes.some(remote => remote.name === name)) remotes.push({ name, host: '', owner: '', repo: '', avatarUrl: '' });
      }
    }
    return remotes.map(remote => {
      const children = branches.filter(branch => remoteFor(branch, remotes)?.name === remote.name);
      return { ...remote, branches: children, tree: branchTree(children, remote.name + '/') };
    }).filter(remote => !filterActive(sectionFilters.remote) || remote.branches.length);
  });
  const search = $derived(query.trim().toLocaleLowerCase());
  const visible = $derived(search ? commits.filter(c => [c.subject, c.author, c.sha, ...(c.refs ?? [])].some(v => v.toLocaleLowerCase().includes(search))) : commits);
  const currentCommit = $derived(commits.find(c => c.sha === selected[selected.length - 1]));
  const files = $derived(folderFirstFiles(view.diff?.files ?? []));
  const file = $derived(files.find(f => f.path === activeFile) ?? files[0]);
  // A commit or comparison lists every changed file as chunks; the one on screen is read again
  // with all its lines, so the diff can show the whole file. Staged and unstaged diffs already do.
  let fullFile = $state<GitDiffFile | null>(null);
  $effect(() => {
    const chosen = file, chosenArea = area, state = view, selection = selected;
    if (!diffOpen || !chosen || !['commit', 'working'].includes(chosenArea) || chosen.binary || chosen.tooLarge || chosen.status === 'renamed') {
      fullFile = null;
      return; // a path-limited diff cannot see the rename
    }
    // Keep the full context on screen while refreshing this file. Falling back
    // to the short patch here would shrink the scroll area between replies.
    if (untrack(() => fullFile?.path) !== chosen.path) fullFile = null;
    let live = true;
    untrack(() => { void state.loadFile(chosenArea as GitArea, chosenArea === 'working' || selection.length === 2 ? selection[0] : '', chosenArea === 'working' ? '' : selection.at(-1) ?? '', chosen.path).then(result => { if (live) fullFile = result; }); });
    return () => { live = false; };
  });
  const shownFile = $derived(fullFile && fullFile.path === file?.path ? fullFile : file);
  const totals = $derived(files.reduce((sum, f) => ({ add: sum.add + f.additions, del: sum.del + f.deletions }), { add: 0, del: 0 }));
  const diffTitle = $derived(area === 'conflict' ? path : area === 'working' ? `${selected[0]?.slice(0,8)} → Working changes` : selected.length === 2 ? `${comparisonLabel(0)} → ${comparisonLabel(1)}` : area === 'commit' ? 'Commit changes' : area === 'staged' ? 'Staged changes' : 'Working changes');

  $effect(() => {
    project;
    untrack(() => { sectionFilters = readSectionFilters(project); newPR = null; newWorktree = null; publishBranch = null; newBranch = null; gitActions.close(); cancelBranchDrag(); worktree = ''; peekPath = ''; ref = ''; query = ''; focusedBranch = ''; branchJump++; limit = 200; selected = []; area = ''; diffOpen = false; path = ''; activeFile = ''; });
  });
  $effect(() => {
    const state = git;
    // A different history resets the selection. Returning to the same view keeps it.
    ref;
    limit;
    untrack(() => {
      if (newPR && newPR.git !== state) newPR = null;
      if (newWorktree && newWorktree.git !== state) newWorktree = null;
      if (publishBranch && publishBranch.git !== state) publishBranch = null;
      if (newBranch && newBranch.git !== state) newBranch = null;
      gitActions.close();
      cancelBranchDrag();
      working();
      hoveredLane = null;
      focusedLane = null;
      state.clearDiff();
    });
  });
  $effect(() => {
    const state = view, snapshot = view.snapshot, selection = selected, chosenArea = area, chosenPath = path;
    untrack(() => {
      if (!snapshot || !chosenArea || chosenArea === 'conflict') { state.clearDiff(); return; }
      if ((chosenArea === 'unstaged' || chosenArea === 'untracked') && !unstagedFiles(snapshot.files).some(file => file.path === chosenPath)) {
        working();
        return;
      }
      void state.loadDiff(chosenArea, chosenArea === 'working' || selection.length === 2 ? selection[0] : '', chosenArea === 'working' ? '' : selection.at(-1) ?? '', chosenPath);
    });
  });

  let historyLoad: Promise<void> = Promise.resolve();
  let lastProject = '', lastActivation = -1;
  $effect(() => {
    if (!active) { lastProject = ''; return; }
    const state = git, branch = ref, count = limit;
    const activating = lastProject !== project || lastActivation !== nav.gitActivation;
    lastProject = project;
    lastActivation = nav.gitActivation;
    let disposed = false;
    const visible = () => !disposed && document.visibilityState === 'visible' && document.hasFocus();
    const refresh = (activation: boolean) => {
      const load = state.loadVisibleHistory(branch, count);
      historyLoad = load;
      // Start both reads immediately for a known checkout. A new one first
      // needs the snapshot to tell us whether it has remotes and can fetch.
      if (activation && visible() && state.canAutoFetch) void state.autoFetch('activation');
      else void load.then(() => {
        if (historyLoad === load && visible()) void state.autoFetch(activation ? 'activation' : 'poll');
      });
    };
    untrack(() => refresh(activating));
    const resume = () => {
      if (document.visibilityState === 'visible' && !state.busy && !state.loading && !state.fetching) refresh(true);
    };
    // Retry after busy operations, sharing the poll interval across worktrees.
    const timer = setInterval(() => { if (visible()) void state.autoFetch(); }, 1_000);
    document.addEventListener('visibilitychange', resume);
    window.addEventListener('focus', resume);
    return () => { disposed = true; clearInterval(timer); document.removeEventListener('visibilitychange', resume); window.removeEventListener('focus', resume); };
  });

  let lastPeek: typeof peek = null;
  $effect(() => {
    const state = peek, tree = peekTree;
    const reopening = state !== lastPeek;
    lastPeek = state;
    if (!state || !tree || tree.prunable || tree.blocked) return;
    // Each fresh graph snapshot supplies a new tree, even if the file count
    // stayed the same while the files themselves changed.
    untrack(() => {
      if (reopening) state.clearDiff();
      void state.load('', 1, !reopening);
    });
  });
  // A peeked checkout that was removed or turned managed has nothing to show.
  $effect(() => { if (peekPath && data && (!peekTree || peekTree.blocked || peekTree.prunable)) peekPath = ''; });

  $effect(() => { saveSectionFilters(project, sectionFilters); });

  function chooseCommit(sha: string, event: MouseEvent) {
    branchJump++; peekPath = '';
    selected = selectCommits(selected, sha, event.metaKey || event.ctrlKey);
    const badge = event.target instanceof Element ? event.target.closest<HTMLElement>('.ref-label[data-branch-ref]') : null;
    const local = badge && selected.includes(sha) ? filteredLocal.find(branch => branch.fullName === badge.dataset.branchRef) : undefined;
    focusedBranch = local?.fullName ?? '';
    if (local) void revealLocalBranch(local);
    area = selected.length ? 'commit' : '';
    diffOpen = false;
    path = ''; activeFile = '';
  }
  function working() { selected = []; area = ''; diffOpen = false; path = ''; activeFile = ''; }
  let freshCommit = $state('');
  let freshTimer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(freshTimer));
  function committed() {
    working();
    if (!peek) {
      clearTimeout(freshTimer);
      freshCommit = data?.head ?? '';
      freshTimer = setTimeout(() => freshCommit = '', 1_600);
    }
    // The inspector refreshes its own checkout; the graph belongs to the active one.
    if (peek) void git.load(ref, limit);
  }
  function showCommitDiff(sha: string) { selected = [sha]; area = 'commit'; path = ''; activeFile = ''; diffOpen = true; }
  let suggestionRequest = $state(0);
  let suggestionPath = $state('');
  let pendingResolution: {paths:string[]; head:string; operation?:string} | null = null;
  function inspectFile(file: GitFile, staged: boolean) {
    diffOpen = true;
    selected = []; area = file.conflict ? 'conflict' : staged ? 'staged' : file.untracked ? 'untracked' : 'unstaged'; path = file.path; activeFile = file.path;
  }
  async function act(action: 'stage' | 'unstage' | 'commit' | 'fetch' | 'pull' | 'push', paths: string[] = []) {
    const local = ['stage', 'unstage', 'commit'].includes(action);
    // Fetch, pull and push belong to the toolbar, which is the active checkout's.
    const state = local ? view : git, peeking = state !== git;
    const conflicts = action === 'stage' ? state.snapshot?.files.filter(f => f.conflict && paths.includes(f.path)) : [];
    if (conflicts?.length) {
      const snapshot = state.snapshot;
      confirm.ask({
        title: 'Stage conflict resolution?',
        subject: conflicts.map(file => file.path).join('\n'),
        body: 'Git will use the saved working files as the resolution, including any conflict markers left in them.',
        confirmLabel: 'Stage resolution',
        onConfirm: () => { if (state === view && snapshot?.head === state.snapshot?.head && snapshot?.branch === state.snapshot?.branch) void apply(); },
      });
      return;
    }
    await apply();
    async function apply() {
      const ok = await state.act(action, paths, peeking ? '' : ref, peeking ? 1 : limit);
      if (ok && state === view && local) working();
      // The peeked checkout's counts live in the active snapshot.
      if (ok && peeking) void git.load(ref, limit);
    }
  }
  // Single lines move only for a tracked, modified text file in the staged or unstaged list.
  const lineAction = $derived(file?.status === 'modified' && !file.binary && !file.tooLarge ? area === 'unstaged' ? 'stage' as const : area === 'staged' ? 'unstage' as const : null : null);
  const diffKey = () => [area, path, activeFile, selected.join(',')].join('|');
  async function changeLines(lines: number[]) {
    const state = view, chosenArea = area, chosen = file, peeking = state !== git, shown = diffKey();
    if (!chosen || !chosenArea || !chosen.patch) return;
    const ok = await state.changeLines(chosenArea, chosen.path, chosen.patch, lines, peeking ? '' : ref, peeking ? 1 : limit);
    if (peeking && ok) void git.load(ref, limit);
    // A refused patch (the file moved on) is redrawn too, so the next click is on what is really there.
    // Another file or view may have been picked meanwhile; it owns the diff now.
    if (state !== view || shown !== diffKey()) return;
    await state.loadDiff(chosenArea, '', '', chosen.path);
    if (shown !== diffKey() || state !== view) return;
    if (ok && !state.diff?.files.length) working();
  }
  function peekWorktree(tree: GitWorktree) { working(); peekPath = tree.path; }
  function ownWorking() { peekPath = ''; working(); }
  function openWorktreeChanges(tree: GitWorktree) { chooseWorktree(tree.path === configuredPath ? '' : tree.path); working(); }
  function chooseWorktree(value: string) { peekPath = ''; branchJump++; focusedBranch = ''; worktree = value; ref = ''; limit = 200; query = ''; showRail = false; }
  let rail = $state<HTMLElement>();
  let railSections: ProjectGitRail;
  function scrollRailRow(row: HTMLElement) {
    const box = row.closest<HTMLElement>('.section-content');
    if (!box) return;
    const outer = box.getBoundingClientRect(), inner = row.getBoundingClientRect();
    if (inner.top < outer.top || inner.bottom > outer.bottom) box.scrollTop += inner.top - outer.top - (outer.height - inner.height) / 2;
  }
  async function revealLocalBranch(branch: GitRef) {
    railSections.openSection('Local');
    animatedFolder = '';
    const parts = branch.name.split('/');
    const next = new Set(collapsedFolders);
    for (let i = 1; i < parts.length; i++) next.delete(folderKey('local', parts.slice(0, i).join('/')));
    collapsedFolders = next;
    await tick();
    if (focusedBranch !== branch.fullName || !rail) return;
    const row = [...rail.querySelectorAll<HTMLElement>('.branch-leaf')].find(row => row.dataset.branchRef === branch.fullName);
    if (row) scrollRailRow(row);
  }
  // Opening a repository (or switching checkout) brings the active rows of each
  // rail section into view; later refreshes leave the person's scroll alone.
  let railRevealed: ProjectGitState | undefined, railWasOpen = false;
  $effect(() => {
    const state = git, opened = showRail && !railWasOpen;
    railWasOpen = showRail;
    if (!data || !rail || (railRevealed === state && !opened)) return;
    railRevealed = state;
    const upstream = data.upstream ? `refs/remotes/${data.upstream.replace(/^refs\/remotes\//, '')}` : '';
    const rows = [...rail.querySelectorAll<HTMLElement>('.worktree-row[aria-pressed="true"]')];
    const local = rail.querySelector<HTMLElement>('.branch-leaf[data-branch-ref^="refs/heads/"][aria-pressed="true"]') ?? rail.querySelector<HTMLElement>('.current-branch');
    if (local) rows.push(local);
    for (const row of rail.querySelectorAll<HTMLElement>('.branch-leaf[data-branch-ref]')) if (upstream && row.dataset.branchRef === upstream) rows.push(row);
    rows.forEach(scrollRailRow);
  });
  let branchJump = 0;
  let focusedBranch = $state('');
  let historyList = $state<HTMLDivElement>();
  async function goToBranch(branch: GitRef, reason: 'select' | 'pull' = 'select') {
    const state = git, jump = ++branchJump;
    if (reason === 'select') {
      ref = ''; query = ''; showRail = false; focusedBranch = branch.fullName;
    } else if (!visible.some(commit => commit.sha === branch.sha)) {
      if (!graphBySHA.has(branch.sha) && ref !== branch.fullName) ref = '';
      if (query) closeSearch();
    }
    await tick();
    await historyLoad;
    if (state !== git || jump !== branchJump) return;
    const sha = await state.revealBranchTip(branch);
    if (!sha || state !== git || jump !== branchJump) return;
    if (reason === 'select') {
      selected = [sha]; area = 'commit'; diffOpen = false; path = ''; activeFile = '';
    }
    await tick();
    if (state !== git || jump !== branchJump || !historyList) return;
    const row = historyList.querySelector<HTMLElement>(`[data-commit="${sha}"]`);
    if (reason === 'pull') {
      const header = historyList.querySelector('.history-columns');
      if (active && row && header) historyList.scrollTop += row.getBoundingClientRect().top - header.getBoundingClientRect().bottom;
    } else row?.scrollIntoView?.({block:'center'});
  }
  function chooseRef(value: string) { branchJump++; focusedBranch = value; ref = value; limit = 200; query = ''; showRail = false; }
  function historyKey(event: KeyboardEvent) {
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    const buttons = Array.from(event.currentTarget instanceof HTMLElement ? event.currentTarget.querySelectorAll<HTMLButtonElement>('[data-commit]') : []);
    if (!buttons.length) return;
    const focused = document.activeElement;
    const commit = focused?.closest('.history-entry')?.querySelector<HTMLButtonElement>('[data-commit]');
    const current = buttons.indexOf(commit ?? focused as HTMLButtonElement);
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1 : Math.max(0, Math.min(buttons.length - 1, current + (event.key === 'ArrowDown' ? 1 : -1)));
    event.preventDefault(); event.stopPropagation(); buttons[next].focus(); buttons[next].scrollIntoView?.({ block: 'nearest' });
  }
  function remoteFor(branch: GitRef, remotes = data?.remotes ?? []): GitRemote | undefined {
    return branchRemote(branch, remotes);
  }
  function refColor(branch: GitRef) { const row = graphBySHA.get(branch.sha); return row ? graphColor(row.color) : 'var(--color-faint)'; }
  function badgeName(branch: GitRef) { const remote = remoteFor(branch); return branch.remote ? branch.name.slice((remote?.name ?? branch.name.split('/')[0]).length + 1) : branch.name; }
  function prsFor(branch: GitRef) { return branchPRs(branch, data?.refs ?? [], data?.remotes ?? [], git.branchPullRequests); }
  function prTitle(pr: BranchPR) { return `${pr.draft ? 'Draft' : 'Open'} PR #${pr.number}: ${pr.title} · ${pr.repo} → ${pr.base}${git.branchPRError ? ' · Last known status; refresh unavailable' : ''}`; }
  function hasCheckout(branch: GitRef) { return !branch.remote && data?.worktrees.some(tree => tree.branch === branch.name && !tree.prunable); }

  function branchDescription(branch: GitRef) { return `${branch.remote ? 'Remote' : 'Local'} branch: ${branch.name}${branch.current ? ' · active checkout' : hasCheckout(branch) ? ' · checked out in a worktree' : ''}${!branch.remote ? branch.upstream ? ` · tracks ${branch.upstream.replace('refs/remotes/','')} · ${branch.ahead ?? 0} ahead, ${branch.behind ?? 0} behind` : ' · no upstream configured' : ''}`; }
  function folderKey(scope: string, path: string) { return JSON.stringify([project, worktree, scope, path]); }
  // Graph navigation needs the expanded folder's final height before scrolling.
  let animatedFolder = '';
  function folderSlide(node: HTMLElement, key: string) {
    return key === animatedFolder ? disclosureSlide(node) : { duration: 0 };
  }
  function toggleFolder(key: string) {
    animatedFolder = key;
    const next = new Set(collapsedFolders);
    if (next.has(key)) next.delete(key); else next.add(key);
    collapsedFolders = next;
  }
</script>

{#snippet branchName(name: string)}{@const parts = middleParts(name)}<span class="ref-name" title={name}>{#if parts.tail}<span class="ref-head">{parts.head}</span><span class="ref-tail">{parts.tail}</span>{:else}{name}{/if}</span>{/snippet}

{#snippet refBadge(branch: GitRef, pair?: GitRef, compact = false)}
  {@const remote = remoteFor(pair ?? branch)}
  {@const prs = compact ? prsFor(branch.remote ? branch : pair ?? branch) : []}
  {@const implicitOrigin = compact && remote?.name === 'origin' && data?.remotes?.length === 1}
  <span class="ref-label" class:compact class:active={branch.current} class:branch-drop-target={dropTarget === branch.fullName} data-branch-ref={branch.fullName} draggable={false}>
    <span class="ref-main"><Icon name={branch.current ? 'monitor' : branch.remote ? 'cloud' : hasCheckout(branch) ? 'folder' : 'git-branch'} size={13}/>{@render branchName(badgeName(branch))}</span>
    {#if pair || (branch.remote && !implicitOrigin)}
      <span class="ref-scope" class:branch-drop-target={!!pair && dropTarget === pair.fullName} data-branch-ref={pair?.fullName ?? branch.fullName}>
        {#if pair}<Icon name="cloud" size={11}/>{/if}{#if !implicitOrigin}<span>{remote?.name ?? (pair ?? branch).name.split('/')[0]}</span>{/if}{#if pair}<Icon name="check" size={11}/>{/if}
      </span>
    {:else if branch.ahead || branch.behind}
      <span class="ref-scope">{#if branch.ahead}↑{branch.ahead}{/if}{#if branch.behind} ↓{branch.behind}{/if}</span>
    {:else if !branch.remote && !branch.upstream && !compact}<span class="ref-scope">local</span>{/if}
    {#each prs as pr, i (pr.url)}
      <Button variant="bare" size="xs" class={`ref-pr pr-link ${pr.draft ? 'draft' : ''} ${i ? 'additional-pr' : ''}`} disabled={daemonDown()} title={daemonDown() ? DAEMON_DOWN : prTitle(pr)} aria-label={`Open pull request #${pr.number}`} onclick={(event) => { event.stopPropagation(); if (!clickAfterDrag(event)) void store.openURL(pr.url); }}>#{pr.number}</Button>
    {/each}
    {#if prs.length > 1}<span class="ref-pr pr-count">+{prs.length-1}</span>{/if}
  </span>
{/snippet}

{#snippet branchNodes(nodes: BranchNode[], scope: 'local' | 'remote', depth: number)}
  {#each nodes as node (node.kind + ':' + node.path)}
    {#if node.kind === 'folder'}
      {@const key = folderKey(scope, node.path)}
      {@const expanded = !collapsedFolders.has(key)}
      {@const containsSelection = ref.startsWith(`${scope === 'local' ? 'refs/heads/' : 'refs/remotes/'}${node.path}/`)}
      <Button block class={`rail-row branch-folder ${containsSelection ? 'contains-selection' : ''}`} style={`padding-left:${7 + Math.min(depth, 8) * 13}px`} aria-label={`${scope === 'local' ? 'Local' : 'Remote'} branch folder ${node.path}`} aria-expanded={expanded} title={node.path} onclick={() => toggleFolder(key)}><Icon name={expanded ? 'chevron-down' : 'chevron-right'} size={12} /><Icon name="folder" size={14} /><span class="truncate">{node.name}</span><span class="rail-count">{node.count}</span></Button>
      {#if expanded}<div transition:folderSlide={key}>{@render branchNodes(node.children, scope, depth + 1)}</div>{/if}
    {:else}
      {@const branch = node.branch}
      {@const pending = git.busyBranchRefs.includes(branch.fullName) || git.queuedDeleteRefs.includes(branch.fullName) || git.fetchingBranchRef === branch.fullName}
      <div class="rail-entry" class:has-pr={prsFor(branch).length > 0}>
      <Button block selected={focusedBranch === branch.fullName || ref === branch.fullName} loading={pending} class={`rail-row branch-leaf ${branch.current ? "current-branch" : ""} ${dropTarget === branch.fullName ? "branch-drop-target" : ""}`} style={`--branch-color:${refColor(branch)};padding-left:${19 + Math.min(depth, 8) * 13}px`} aria-current={branch.current ? "true" : undefined} aria-label={branch.name} title={`Go to latest commit of ${branch.name}`} onclick={(event) => { if (!clickAfterDrag(event)) void goToBranch(branch); }} ondblclick={(event) => { if (!clickAfterDrag(event)) gitActions.checkout(branch); }} oncontextmenu={(event) => gitActions.openBranch(branch, event)} data-branch-ref={branch.fullName} draggable={false} onpointerdown={(event) => startBranchDrag(event, branch)} ondragstart={(event) => event.preventDefault()}>{#if !pending}<span class="branch-glyph" style:color={refColor(branch)}><Icon name="git-branch" size={14} /></span>{/if}<span class="truncate">{node.name}</span>{#if branch.current}<span title="Active checkout"><Icon name="monitor" size={13} /></span>{/if}
        {#if !branch.remote && branch.upstream && (branch.ahead || branch.behind)}<span class="branch-divergence" title={`${branch.ahead ?? 0} ahead, ${branch.behind ?? 0} behind ${branch.upstream}`} aria-label={`${branch.ahead ?? 0} commits ahead, ${branch.behind ?? 0} commits behind upstream`}>{#if branch.ahead}<span>↑{branch.ahead}</span>{/if}{#if branch.behind}<span>↓{branch.behind}</span>{/if}</span>{/if}
      </Button>
      {#if prsFor(branch).length}<span class="rail-prs">{#each prsFor(branch) as pr (pr.url)}<Button size="xs" class={`rail-pr ${pr.draft ? 'draft' : ''}`} aria-label={`Open PR #${pr.number} for ${branch.name}`} disabled={daemonDown()} title={daemonDown() ? DAEMON_DOWN : prTitle(pr)} onclick={() => void store.openURL(pr.url)}><Icon name="git-pull-request" size={12}/><span>#{pr.number}</span></Button>{/each}</span>{/if}
      <Button icon size="xs" class="rail-more" aria-label={`Actions for branch ${branch.name}`} title="Branch actions" aria-haspopup="menu" onclick={(event) => gitActions.openBranch(branch,event)}><Icon name="ellipsis-vertical" size={14}/></Button>
      </div>
    {/if}
  {/each}
{/snippet}

<svelte:window onkeydown={searchKey} onclick={(event) => { if (!(event.target instanceof Element) || !event.target.closest('.column-options')) columnMenu = false; }} />

{#snippet loadingRailRows(count: number)}
  <div class="rail-skeleton" aria-hidden="true">{#each Array(count) as _, index}<div class="rail-placeholder"><Skeleton width="12px" height="12px"/><Skeleton width={`${[65,80,52,72][index % 4]}%`} height="11px"/></div>{/each}</div>
{/snippet}

<div class="project-git" class:branch-dragging={!!draggedBranch} data-testid="project-git" bind:this={workspace}>
  <header class="git-toolbar drag" class:window-inset={windowInset} aria-label="Project toolbar">
    <div class="toolbar-heading">{#if heading}{@render heading()}{:else}<strong class="standalone-title">{project}</strong>{/if}</div>
    <div class="toolbar-actions no-drag" role="group" aria-label="Repository actions">
      <Button icon size="xs" class="rail-toggle" selected={showRail} aria-label="Toggle repository navigation" title="Branches and worktrees" onclick={() => showRail = !showRail}><Icon name="list-filter" size={16} /></Button>
      <div class="toolbar-group">
        <Button size="sm" class="pull-action" aria-label="Pull" disabled={!data?.upstream || !!git.busy || !!data?.operation} loading={git.busy === 'pull'} onclick={() => gitActions.pull()} title={currentRef?.behind ? `Pull ${currentRef.behind} ${currentRef.behind === 1 ? 'commit' : 'commits'} from ${data?.upstream}` : 'Pull and merge remote changes'}><span class="sync-arrow-window button-icon" aria-hidden="true"><Icon name="arrow-down" size={15} class="sync-arrow" /></span><span class="git-action-label">Pull</span>{#if currentRef?.behind}<span class="sync-count">{currentRef.behind}</span>{/if}</Button>
        <Button size="sm" variant={canPush ? 'primary' : 'ghost'} class="push-action" aria-label="Push" disabled={!data?.head || !data?.branch || !!git.busy || !!data?.operation} loading={git.busy === 'push' || git.busy === 'publish'} onclick={() => gitActions.push()} title={currentRef?.ahead ? `Push ${currentRef.ahead} ${currentRef.ahead === 1 ? 'commit' : 'commits'}` : 'Push current branch'}><span class="sync-arrow-window button-icon" aria-hidden="true"><Icon name="arrow-up" size={16} class="sync-arrow" /></span><span class="git-action-label">Push</span>{#if currentRef?.ahead}<span class="sync-count">{currentRef.ahead}</span>{/if}</Button>
      </div>
      <span class="toolbar-divider"></span>
      <div class="toolbar-group">
        <Button size="sm" aria-label="Branch" disabled={!data?.head || !!git.busy || !!data?.operation} loading={git.busy === 'create-branch'} onclick={() => openNewBranch(data?.head ?? '', data?.branch || 'Detached HEAD', data?.refs.find(branch => branch.current)?.fullName)} title="Create a branch from the current checkout"><Icon name="git-branch" size={16} /><span class="git-action-label">Branch</span></Button>
        <Button size="sm" aria-label="Create PR" disabled={!data?.branch || !!git.busy || !!data?.operation || !data?.remotes?.some(r=>r.host==='github.com'&&r.repo)} onclick={()=>openPullRequest()} title="Create a GitHub pull request"><Icon name="git-pull-request" size={16}/><span class="git-action-label">Create PR</span></Button>
        <Button size="sm" aria-label="Stash changes" disabled={!data?.head || !data?.files.length || !!git.busy || !!data?.operation} loading={git.busy === 'stash'} onclick={() => gitActions.stash()} title="Stash staged, unstaged and untracked changes"><Icon name="archive" size={16} /><span class="git-action-label">Stash</span></Button>
        <Button size="sm" aria-label="Pop latest stash" disabled={!git.stashes.length || !!data?.files.length || !!git.busy || !!data?.operation} loading={git.busy === 'pop'} onclick={() => gitActions.pop()} title={data?.files.length ? 'Commit or stash current changes before popping a stash' : 'Pop latest stash'}><Icon name="archive-restore" size={16} /><span class="git-action-label">Pop</span></Button>
      </div>
    </div>
    <div class="toolbar-project-actions">{#if actions}{@render actions()}{/if}</div>
  </header>
  {#if newPR}{#key newPR}<ProjectGitPullRequest {...newPR} onClose={()=>newPR=null}/>{/key}{/if}
  <div class="git-notices">
  {#if publishBranch}
    {@const request = publishBranch}
    {#key request}<ProjectGitPublish {...request} onClose={() => { if (publishBranch === request) publishBranch = null; }} />{/key}
  {/if}
  {#if git.error}<ProjectGitError error={git.error} operation={git.failedAction?.action} busy={!!git.busy} recovery={gitActions.recovery()} onrefresh={() => void git.load(ref, limit)} ondismiss={() => git.error=''}/>{/if}
  {#if git.queuedDeleteRefs.length}<div class="git-queued" role="status"><Icon name="clock" size={16}/><strong>{git.queuedDeleteRefs.length} branch {git.queuedDeleteRefs.length === 1 ? 'deletion' : 'deletions'} queued</strong></div>{/if}
  {#if git.queued}<div class="git-queued" role="status"><Icon name="clock" size={16}/><strong>{git.busy === 'pull' || git.busy === 'pull-stash' ? 'Pull' : git.busy === 'push' ? 'Push' : 'Repository action'} queued</strong><span>Waiting for the current repository action to finish.</span></div>{/if}
  </div>
  <div class="git-workbench" class:inspector-hidden={!nav.asideOpen} class:rail-open={showRail} class:resizing={!!resizingSidebar} bind:clientWidth={workbenchWidth} style={`--rail-width:${railWidth}px;--inspector-width:${inspectorWidth}px`}>
    <Button variant="bare" class="sidebar-resize rail-resize" role="separator" aria-label="Resize repository sidebar" aria-orientation="vertical" aria-valuemin={180} aria-valuemax={railMax} aria-valuenow={railWidth} title="Drag to resize · Double-click to reset" onpointerdown={(event) => resizeSidebar(event,'rail')} onkeydown={(event) => sidebarKey(event,'rail')} ondblclick={() => setSidebarWidth('rail',sidebarDefaults.rail)}><span class="sr-only">Resize repository sidebar</span></Button>
    <Button variant="bare" class="sidebar-resize inspector-resize" role="separator" aria-label="Resize changes sidebar" aria-orientation="vertical" aria-valuemin={240} aria-valuemax={inspectorMax} aria-valuenow={inspectorWidth} title="Drag to resize · Double-click to reset" onpointerdown={(event) => resizeSidebar(event,'inspector')} onkeydown={(event) => sidebarKey(event,'inspector')} ondblclick={() => setSidebarWidth('inspector',sidebarDefaults.inspector)}><span class="sr-only">Resize changes sidebar</span></Button>
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <nav class="repo-rail" bind:this={rail} aria-busy={initialLoading} aria-label="Repository navigation" oncontextmenu={(event) => gitActions.openRepository(event)} onkeydown={keyboardContext}>
      {#snippet localHeading()}<Icon name="git-branch" size={16} /><span>Local</span><Icon name="chevron-down" class="git-disclosure-chevron" size={13} />{/snippet}
      {#snippet localControls()}<ProjectGitSectionFilter name="Local" count={filteredLocal.length} total={localRefs.length} loading={initialLoading} bind:filter={sectionFilters.local} statuses={[{value:'all',label:'All branches'},{value:'current',label:'Current branch'},{value:'checked-out',label:'Checked out'},{value:'not-checked-out',label:'Not checked out'}]}/>{/snippet}
      {#snippet localContent()}
        {#if initialLoading}{@render loadingRailRows(5)}{:else}{@render branchNodes(localBranches, 'local', 0)}{/if}
        {#if data && !filteredLocal.length}<p class="rail-empty">{filterActive(sectionFilters.local) ? 'No branches match these filters' : 'No local branches yet'}</p>{/if}
      {/snippet}
      {#snippet remoteHeading()}<Icon name="cloud" size={16} /><span>Remote</span><Icon name="chevron-down" class="git-disclosure-chevron" size={13} />{/snippet}
      {#snippet remoteControls()}<ProjectGitSectionFilter name="Remote" count={filteredRemote.length} total={remoteRefs.length} loading={initialLoading} bind:filter={sectionFilters.remote} statuses={[{value:'all',label:'All branches'},{value:'tracked',label:'Tracked locally'},{value:'untracked',label:'Not tracked locally'}]} statusLabel="Tracking status"/>{/snippet}
      {#snippet remoteContent()}
        {#if initialLoading}{@render loadingRailRows(4)}{/if}
        {#each remoteGroups as remote (remote.name)}
          <details use:disclosureMotion class="remote-group" open>
            <summary title={remote.repo || remote.host || remote.name} oncontextmenu={(event) => gitActions.openRemote(remote, event)}>
              <Icon name="chevron-down" class="git-disclosure-chevron" size={11} />
              {#if remote.owner}<GitAvatar src={git.remoteAvatars[remote.name]} name={remote.owner} size={20} loading={git.remoteIdentityLoading} />{:else}<Icon name="cloud" size={17} />{/if}
              <span class="remote-copy"><strong>{remote.name}</strong>{#if remote.owner}<small>{remote.owner}</small>{:else if remote.host}<small>{remote.host}</small>{/if}</span>
              <Button size="xs" icon class="remote-fetch" aria-label={`Fetch ${remote.name}`} title={`Fetch from ${remote.name}`} disabled={git.fetching} loading={git.fetching && (!git.fetchingRemote || git.fetchingRemote === remote.name)} onclick={(event) => { event.preventDefault(); event.stopPropagation(); gitActions.fetch(remote.name); }}><Icon name="refresh-cw" size={14}/></Button>
              {#if remote.host}<GitProviderIcon host={remote.host}/>{/if}
            </summary>
            {@render branchNodes(remote.tree, 'remote', 0)}
            {#if !remote.branches.length}<p class="rail-empty">Fetch to load branches</p>{/if}
          </details>
        {/each}
        {#if data && !remoteGroups.length}<p class="rail-empty">{filterActive(sectionFilters.remote) ? 'No branches match these filters' : 'No remotes configured'}</p>{/if}
      {/snippet}
      {#snippet worktreesHeading()}<Icon name="layers" size={16} /><span>Worktrees</span><Icon name="chevron-down" class="git-disclosure-chevron" size={13} />{/snippet}
      {#snippet worktreesControls()}<ProjectGitSectionFilter name="Worktrees" count={filteredWorktrees.length} total={data?.worktrees.length ?? 0} loading={initialLoading} bind:filter={sectionFilters.worktrees} statuses={[{value:'all',label:'All worktrees'},{value:'current',label:'Current checkout'},{value:'other',label:'Other checkouts'},{value:'locked',label:'Locked'},{value:'unlocked',label:'Unlocked'}]} searchLabel="Branch or path contains"/>{/snippet}
      {#snippet worktreesContent()}
        {#if initialLoading}{@render loadingRailRows(2)}{/if}
        {#each filteredWorktrees as tree (tree.path)}
          {@const mainTree = tree.path === data?.worktrees[0]?.path}
          <div class="rail-entry">
          <Button block selected={tree.path === data?.path} disabled={tree.prunable} class="rail-row worktree-row" aria-label={mainTree ? `Main checkout ${tree.branch || 'Detached HEAD'}` : `${tree.branch || 'Detached HEAD'} ${tree.path}`} oncontextmenu={(event) => gitActions.openWorktree(tree, event)} title={tree.blocked ? `${tree.path} · managed worktree; open actions for details` : tree.path} onclick={(event) => { if (tree.blocked) gitActions.openWorktree(tree, event); else chooseWorktree(tree.path === configuredPath ? '' : tree.path); }}>
            <Icon name={tree.blocked ? 'shield-check' : mainTree ? 'house' : 'folder'} size={14} /><span class="tree-copy"><span>{tree.branch || 'Detached HEAD'}</span></span>{#if tree.changes && tree.path !== data?.path}<span class="rail-count worktree-changes" title={`${tree.changes} uncommitted ${tree.changes === 1 ? 'file' : 'files'}`}><Icon name="pencil" size={11} />{tree.changes}</span>{/if}
          </Button>
          <Button icon size="xs" class="rail-more" aria-label={`Actions for worktree ${tree.path}`} title="Worktree actions" aria-haspopup="menu" onclick={(event) => gitActions.openWorktree(tree,event)}><Icon name="ellipsis-vertical" size={14}/></Button>
          </div>
        {/each}
        {#if data && !filteredWorktrees.length}<p class="rail-empty">No worktrees match these filters</p>{/if}
      {/snippet}
      {#snippet stashesHeading()}<Icon name="archive" size={16} /><span>Stashes</span><Icon name="chevron-down" class="git-disclosure-chevron" size={13} />{/snippet}
      {#snippet stashesControls()}<ProjectGitSectionFilter name="Stashes" count={filteredStashes.length} total={git.stashes.length} loading={initialLoading} bind:filter={sectionFilters.stashes} statuses={[{value:'all',label:'All stashes'},{value:'current',label:'Current branch'},{value:'other',label:'Other branches'},{value:'unknown',label:'Unknown branch'}]} statusLabel="Original branch" searchLabel="Stash message contains"/>{/snippet}
      {#snippet stashesContent()}
          {#each filteredStashes as stash (stash.sha)}<div class="rail-entry"><Button block class="rail-row stash-row" title={stash.subject} onclick={(event) => gitActions.openStash(stash, event)} oncontextmenu={(event) => gitActions.openStash(stash, event)}><Icon name="archive" size={14} /><span class="truncate">{stash.subject}</span><small>{stash.selector.replace('stash@', '')}</small></Button><Button icon size="xs" class="rail-more" aria-label={`Actions for stash ${stash.selector}`} title="Stash actions" aria-haspopup="menu" onclick={(event) => gitActions.openStash(stash,event)}><Icon name="ellipsis-vertical" size={14}/></Button></div>{/each}
          {#if initialLoading || (data && git.stashesState === 'loading')}{@render loadingRailRows(1)}{:else if data && !filteredStashes.length}<p class="rail-empty">{git.stashesState !== 'ready' ? 'Stashes unavailable' : filterActive(sectionFilters.stashes) ? 'No stashes match these filters' : 'No saved stashes'}</p>{/if}
      {/snippet}
      <ProjectGitRail bind:this={railSections} sections={[
        { name: 'Local', heading: localHeading, content: localContent, controls: localControls },
        { name: 'Remote', heading: remoteHeading, content: remoteContent, controls: remoteControls },
        { name: 'Worktrees', heading: worktreesHeading, content: worktreesContent, controls: worktreesControls },
        { name: 'Stashes', heading: stashesHeading, content: stashesContent, controls: stashesControls },
      ]} />
    </nav>

    <main class="history-stage" class:with-diff={!!area && diffOpen}>
      <section class="history" aria-label="Commit history" bind:clientWidth={historyWidth}>
        {#if searchOpen}
          <div class="history-find" transition:disclosureSlide><label class="history-search"><Icon name="search" size={14} /><input bind:this={searchInput} aria-label="Search loaded commits" placeholder="Message, author, branch or SHA…" bind:value={query} onkeydown={(event) => { if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); closeSearch(); } }} /></label><span>{visible.length} matches{data?.hasMore ? ' in loaded history' : ''}</span><Button size="xs" icon aria-label="Close commit search" onclick={closeSearch}><Icon name="x" size={14} /></Button></div>
        {/if}
        <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
        <div class="history-list" bind:this={historyList} style={`--columns:${columnTemplate};--table-width:${tableWidth}px;--details-offset:${detailsOffset}px;--ref-width:${columnWidth('refs')}px`} onkeydown={historyKey} role="group" aria-label="Commits; Command or Control click to compare two" aria-busy={git.loading}>
          <div class="history-columns">
            {#each shownColumns as column}<div class="column-heading" class:end={column.id === 'age'}><span>{column.label}</span><Button variant="bare" role="separator" tabindex={0} aria-label={`Resize ${column.label} column`} aria-orientation="vertical" aria-valuenow={columnWidth(column.id)} aria-valuemin={column.min} aria-valuemax={Math.max(column.max, columnWidth(column.id))} class="column-resize" onpointerdown={(event) => resizeColumn(event, column.id)} onkeydown={(event) => { if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') { event.preventDefault(); event.stopPropagation(); setColumnWidth(column.id, ((event.currentTarget as HTMLElement).parentElement?.getBoundingClientRect().width || columnWidth(column.id)) + (event.key === 'ArrowRight' ? 10 : -10)); } }}><span class="sr-only">Resize {column.label}</span></Button></div>{/each}
          </div>
          {#if data && ((data.files.length && !search) || data.operation || workingCounts.conflicts)}
            <div class="working-section" class:needs-attention={!!data.operation || !!workingCounts.conflicts}>
            <Button block variant="bare" selected={!selected.length && !peekPath} class="commit-row working-row" style={`--columns:${workingTemplate}`} title={`Uncommitted changes on ${data.branch || 'detached HEAD'}`} oncontextmenu={(event) => gitActions.openRepository(event)} onkeydown={keyboardContext} data-commit="working" aria-label={`Working changes, ${data.files.length} files`} onclick={ownWorking}>
              {#each workingColumns as column}
                {#if column.id === 'refs'}<span class="working-state"><span class="wip-label"><Icon name="pencil" size={12} />In progress</span></span>
                {:else if column.id === 'graph'}<span class="working-graph"><svg width={graphWidth} height="34" aria-hidden="true">{#if workingConnection}<path class="working-edge" d={`M${workingX} 17V34`} stroke="currentColor" stroke-width="1.7" fill="none" />{/if}<circle cx={workingX} cy="17" r="9" fill="var(--color-canvas)" stroke="currentColor" stroke-width="1.8" stroke-dasharray="3 2.5" /><circle cx={workingX} cy="17" r="2.5" fill="currentColor" /></svg></span>
                {:else if column.id === 'subject'}<span class="working-copy"><strong>{workingSummary}</strong><span class="working-count">{data.files.length}</span><span class="working-stats">{#if workingCounts.modified}<span class="working-stat modified" title={`${workingCounts.modified} modified files`}><Icon name="pencil" size={12} />{workingCounts.modified}</span>{/if}{#if workingCounts.added}<span class="working-stat added" title={`${workingCounts.added} added files`}><Icon name="plus" size={12} />{workingCounts.added}</span>{/if}{#if workingCounts.deleted}<span class="working-stat deleted" title={`${workingCounts.deleted} deleted files`}><Icon name="minus" size={12} />{workingCounts.deleted}</span>{/if}{#if workingCounts.conflicts}<span class="working-stat deleted" title={`${workingCounts.conflicts} conflicted files`}><Icon name="circle-alert" size={12} />{workingCounts.conflicts}</span>{/if}</span><span class="working-open">Review changes<Icon name="chevron-right" size={13} /></span></span>
                {:else if column.id === 'author'}<span class="commit-author">You</span>{:else}<span></span>{/if}
              {/each}
            </Button>
            {#if data.operation || workingCounts.conflicts}
              <div class="working-recovery">
                {#if workingCounts.conflicts}<Button size="xs" variant="secondary" class="ai-resolve" disabled={!!git.busy || daemonDown()} title={daemonDown() ? DAEMON_DOWN : undefined} loading={git.busy === 'ai-resolve'} onclick={async () => { const state = git; const id = await state.resolveConflicts(ref, limit, file => {
                  if (state !== git) return;
                  const snapshot = state.snapshot!;
                  pendingResolution = {paths:snapshot.files.filter(f => f.conflict && f.path !== file.path).map(f => f.path),head:snapshot.head,operation:snapshot.operation};
                  peekPath = ''; suggestionPath = file.path; suggestionRequest++;
                  inspectFile(file, false);
                }); if (id && state === git) openSession(id, project); }}><Icon name="sparkles" size={13}/>AI resolve</Button>
                {:else if ['merge','rebase','cherry-pick','revert'].includes(data.operation ?? '')}<Button size="xs" variant="secondary" disabled={!!git.busy} loading={git.busy === 'continue'} onclick={() => gitActions.continueOperation()}>{data.operation === 'merge' ? 'Complete merge' : 'Continue'}</Button>{/if}
                <Button size="xs" icon aria-label="Conflict actions" title="Continue, skip or abort" onclick={(event) => gitActions.openRepository(event)}><Icon name="ellipsis-vertical" size={14}/></Button>
              </div>
            {/if}
            </div>
          {/if}
          {#if initialLoading}
            <div class="history-skeleton" aria-hidden="true">
              {#each Array(16) as _, index}<div class="history-placeholder">
                {#each shownColumns as column}<span class="placeholder-cell">
                  {#if column.id === 'refs'}{#if index % 4 === 0}<Skeleton width={`${index % 8 ? 62 : 82}%`} height="18px"/>{/if}
                  {:else if column.id === 'graph'}<span class="placeholder-node" style={`margin-left:${GRAPH_NODE_X - 9}px`}><Skeleton width="18px" height="18px"/></span>
                  {:else}<Skeleton width={`${column.id === 'subject' ? [76,56,88,65,48][index % 5] : column.id === 'author' ? [70,85,60][index % 3] : 65}%`} height="11px"/>{/if}
                </span>{/each}
              </div>{/each}
            </div>
          {:else if !data && git.error}<div class="git-empty"><Icon name="circle-alert" size={24} /><p>Repository unavailable</p><span>Check the error above, then retry to load the repository.</span></div>
          {:else if !visible.length}<div class="git-empty"><Icon name="git-branch" size={24} /><p>{search ? 'No matching commits' : 'No commits yet'}</p><span>{search ? 'Try a message, author, branch, or commit hash.' : 'Stage your files and create the first commit.'}</span></div>
          {:else}
            {#each visible as commit, commitIndex (commit.sha)}
              {@const row = graphBySHA.get(commit.sha)!}
              {@const tips = refsAt.get(commit.sha) ?? []}
              {@const primary = tips[0]}
              {@const pairedRemote = pairedBranch(primary, tips, data?.remotes ?? [])}
              {@const extraTips = tips.filter(branch => branch !== primary && branch !== pairedRemote)}
              {@const tags = commit.refs.filter(ref => ref.startsWith('tag: ')).map(ref => ref.slice(5))}
              {@const moreRefs = extraTips.length + Math.max(0, tags.length - (primary ? 0 : 1))}
              {@const checkouts = data?.worktrees.filter(tree => tree.head === commit.sha) ?? []}
              {@const author = git.authors[commit.sha]}
              {@const memberships = branchHistory.get(commit.sha) ?? []}
              {@const nodeX = search ? GRAPH_NODE_X : GRAPH_NODE_X + row.lane * GRAPH_LANE_WIDTH}
              {@const wip = otherChanges.get(commit.sha) ?? []}
              {#each wip as change, wipIndex (change.tree.path)}
                {@const wipX = GRAPH_NODE_X + change.lane * GRAPH_LANE_WIDTH}
                {@const where = change.tree.branch || 'detached HEAD'}
                <Button block variant="bare" selected={peekPath === change.tree.path && !selected.length} class="commit-row worktree-wip-row" data-worktree-changes={change.tree.path} title={`Uncommitted changes in ${change.tree.path}`} aria-label={`Worktree changes on ${where}, ${change.tree.changes} ${change.tree.changes === 1 ? 'file' : 'files'}, worktree`} ondblclick={() => openWorktreeChanges(change.tree)} onclick={() => peekWorktree(change.tree)}>
                  {#each shownColumns as column}
                    {#if column.id === 'refs'}<span class="working-state"><span class="wip-label wip-elsewhere"><Icon name="layers" size={12} /><span class="ref-name">{where}</span></span></span>
                    {:else if column.id === 'graph'}<span class="graph-cell wip-graph"><svg class="commit-graph" width={graphWidth} height={rowHeight} aria-hidden="true">
                      {#each row.edges.filter(edge => edge.start === 'top') as edge}<path class="ancestry-edge" d={`M${GRAPH_NODE_X + edge.from * GRAPH_LANE_WIDTH} 0V${rowHeight}`} stroke={graphColor(edge.color)} stroke-width="1.7" fill="none" />{/each}
                      {#if workingConnection && commitIndex <= workingConnection.index}<path class="working-edge" d={`M${workingX} 0V${rowHeight}`} stroke="var(--color-accent-ink)" stroke-width="1.7" fill="none" />{/if}
                      {#each wip.slice(0, wipIndex) as above}<path class="worktree-edge" d={`M${GRAPH_NODE_X + above.lane * GRAPH_LANE_WIDTH} 0V${rowHeight}`} stroke="currentColor" stroke-width="1.7" fill="none" />{/each}
                      <path class="worktree-edge" d={`M${wipX} ${rowHeight / 2 + 9}V${rowHeight}`} stroke="currentColor" stroke-width="1.7" fill="none" />
                      <circle cx={wipX} cy={rowHeight / 2} r="9" fill="var(--color-canvas)" stroke="currentColor" stroke-width="1.8" stroke-dasharray="3 2.5" /><circle cx={wipX} cy={rowHeight / 2} r="2.5" fill="currentColor" />
                    </svg></span>
                    {:else if column.id === 'subject'}<span class="working-copy"><strong>Worktree changes</strong><span class="working-count">{change.tree.changes}</span><span class="working-stats">{#if change.tree.modified}<span class="working-stat modified" title={`${change.tree.modified} modified files`}><Icon name="pencil" size={12} />{change.tree.modified}</span>{/if}{#if change.tree.added}<span class="working-stat added" title={`${change.tree.added} added files`}><Icon name="plus" size={12} />{change.tree.added}</span>{/if}{#if change.tree.deleted}<span class="working-stat deleted" title={`${change.tree.deleted} deleted files`}><Icon name="minus" size={12} />{change.tree.deleted}</span>{/if}{#if change.tree.conflicts}<span class="working-stat deleted" title={`${change.tree.conflicts} conflicted files`}><Icon name="circle-alert" size={12} />{change.tree.conflicts}</span>{/if}</span><span class="working-open">Review changes<Icon name="chevron-right" size={13} /></span></span>
                    {:else}<span></span>{/if}
                  {/each}
                </Button>
              {/each}
              <!-- The row delegates branch gestures across the commit button and its sibling ref links. -->
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <div class="history-entry" style={`--lane-color:${graphColor(row.color)}`}
                onpointerenter={() => hoveredLane = row.color} onpointerleave={() => hoveredLane = null}
                oncontextmenu={(event) => { if (isGraphPR(event)) return; const branch = eventBranch(event); if (branch) gitActions.openBranch(branch, event); else gitActions.openCommit(commit, event); }}
                onkeydown={keyboardContext}
                ondblclick={(event) => { if (isGraphPR(event) || clickAfterDrag(event)) return; const branch = eventBranch(event); if (branch) gitActions.checkout(branch); }}
                onpointerdown={(event) => { if (!isGraphPR(event)) startBranchDrag(event, eventBranch(event)); }}
                ondragstart={(event) => event.preventDefault()}
                onclick={(e) => { if (!clickAfterDrag(e)) chooseCommit(commit.sha, e); }}>
                <Button block variant="bare" class={`commit-row ${selected.includes(commit.sha) ? 'commit-selected' : ''} ${tracedLane === row.color ? 'lane-traced' : ''} ${freshCommit === commit.sha ? 'commit-fresh' : ''}`} data-commit={commit.sha} data-lane={row.color} aria-pressed={selected.includes(commit.sha)} aria-label={`${commit.subject}, ${commit.sha.slice(0, 8)}, ${commit.author}${tips.length ? ", " + tips.map(branchDescription).join(", ") : ""}${checkouts.length ? ", " + checkouts.map(tree => tree.path === data?.path ? "active checkout" : "worktree " + tree.branch).join(", ") : ""}`} onfocus={() => focusedLane = row.color} onblur={() => focusedLane = null} {...gitCommitTooltip(commit, memberships, checkouts.map(tree => `${tree.path === data?.path ? "Active checkout" : "Worktree"}: ${tree.path}`), tips)}>
                  {#if shows('refs')}<span aria-hidden="true"></span>{/if}
                  {#if shows('graph')}<span class="graph-cell">
                    <svg class="commit-graph" width={search ? 40 : graphWidth} height={rowHeight} aria-hidden="true">
                      {#if !search}{#each row.edges as edge}<path class="ancestry-edge" stroke-linecap="round" stroke-linejoin="round" d={graphPath(edge, rowHeight)} stroke={graphColor(edge.color)} stroke-width={tracedLane === edge.color ? 2.5 : 1.7} fill="none" />{/each}{/if}
                      {#if workingConnection && commitIndex <= workingConnection.index}<path class="working-edge" d={graphPath({from:workingConnection.lane,to:commitIndex === workingConnection.index ? row.lane : workingConnection.lane,start:'top',end:commitIndex === workingConnection.index ? 'node' : 'bottom',color:0},rowHeight)} stroke="var(--color-accent-ink)" stroke-width="1.7" fill="none" stroke-linecap="round" />{/if}
                      {#if !search}{#each wip as change}<path class="worktree-edge" d={graphPath({from:change.lane,to:row.lane,start:'top',end:'node',color:0},rowHeight)} stroke="var(--color-orange)" stroke-width="1.7" fill="none" stroke-linecap="round" />{/each}{/if}
                      <circle cx={nodeX} cy={rowHeight / 2} r={commit.parents?.length > 1 ? 5 : 10.5} fill={commit.parents?.length > 1 || selected.includes(commit.sha) ? graphColor(row.color) : 'var(--color-panel)'} stroke={graphColor(row.color)} stroke-width="2" />
                    </svg>
                    {#if commit.parents?.length <= 1}<span class="graph-avatar" style:left={`${nodeX - 9}px`} use:tooltip={commit.author} data-tooltip-compact data-tooltip-placement="right"><GitAvatar src={author?.avatarUrl} name={commit.author} size={18} loading={!!git.identityLoading[commit.sha]} /></span>{/if}
                  </span>
                  {/if}
                  <span class="commit-copy"><span class="commit-subject">{commit.subject}</span></span>
                  {#if shows('author')}<span class="commit-author">{commit.author}</span>{/if}{#if shows('sha')}<span class="commit-sha">{commit.sha.slice(0, 7)}</span>{/if}{#if shows('age')}<span class="commit-time" title={exactTime(commit.date)}>{fitted.shortAge ? agoPhrase(commit.date).replace(/ ago$|^just /, '') : agoPhrase(commit.date)}</span>{/if}
                </Button>
                {#if shows('refs')}<span class="commit-refs" class:refs-open={expandedRefs === commit.sha}
                  onpointerover={event => { if (event.pointerType !== 'touch' && event.target instanceof Element && event.target.closest('.ref-name')) expandedRefs = commit.sha; }}
                  onpointerleave={() => expandedRefs = ''}>
                  {#if primary}{@render refBadge(primary, pairedRemote, true)}{:else if tags.length}<span class="ref-label"><Icon name="tag" size={13}/><span class="ref-name">{tags[0]}</span></span>{/if}
                  {#if moreRefs}<span class="extra-refs">+{moreRefs}</span>{/if}
                  {#if moreRefs}<span class="expanded-refs">
                    {#each extraTips as branch (branch.fullName)}
                      {@render refBadge(branch, undefined, true)}
                    {/each}
                    {#each tags.slice(primary ? 0 : 1) as tag}<span class="ref-label"><Icon name="tag" size={13}/><span class="ref-name">{tag}</span></span>{/each}
                  </span>{/if}
                  {#if checkouts.length && (!primary?.current || checkouts.length > 1)}<span class="checkout-marker"><Icon name={checkouts.some(tree => tree.path === data?.path) ? 'monitor' : 'folder'} size={14} />{#if checkouts.length > 1}<small>{checkouts.length}</small>{/if}</span>{/if}
                </span>
                {/if}
              </div>
            {/each}
            {#if data?.hasMore && limit < 1000}<Button block size="xs" disabled={!!git.busy} class="load-more" onclick={() => limit = Math.min(1000, limit + 200)}>Load more commits</Button>{/if}
          {/if}
        </div>
        <div class="history-hint"><div class="history-tools"><div class="column-options" bind:this={columnOptions}><Button size="xs" icon aria-label="Configure history columns" title="Columns" aria-expanded={columnMenu} aria-haspopup="menu" onclick={() => void toggleColumnMenu()}><Icon name="settings" size={14} /></Button>{#if columnMenu}<div class="column-menu" onkeydown={menuKey} role="menu" tabindex="-1" aria-label="History columns">{#each gitColumns as column}<MenuItem role="menuitemcheckbox" aria-checked={!columnPrefs.hidden.includes(column.id)} disabled={column.id === 'subject'} onclick={() => toggleColumn(column.id)} icon={!columnPrefs.hidden.includes(column.id) ? '✓' : ''}>{column.label}{#if fitted.dropped.includes(column.id)}<small class="column-note">No room</small>{/if}</MenuItem>{/each}<MenuItem onclick={() => { columnPrefs = defaultGitColumns(); saveGitColumns(columnPrefs); }}>Reset columns</MenuItem></div>{/if}</div></div><span>{search ? 'Searching loaded history · graph connections hidden' : '⌘ / Ctrl + click two commits to compare'}</span>{#if ref}<Button size="xs" disabled={!!git.busy} onclick={() => chooseRef('')}>Clear branch filter</Button>{/if}</div>
      </section>
      {#if area && diffOpen}
        <section class="diff-stage" class:merge-view={area === 'conflict'} aria-label="Selected changes">
          {#if area !== 'conflict'}
          <div class="comparison-bar"><span><Icon name={selected.length === 2 ? 'git-compare-arrows' : 'file-text'} size={14} />{diffTitle}</span><div>{#if selected.length === 2}<Button size="xs" aria-label="Swap comparison direction" onclick={() => { comparisonBranches = [...comparisonBranches].reverse(); selected = [...selected].reverse(); }}><Icon name="arrow-right-left" size={13} />Swap</Button>{/if}<Button size="xs" icon aria-label="Close diff" onclick={() => diffOpen = false}><Icon name="x" size={14} /></Button></div></div>
          {/if}
          {#if area === 'conflict'}
            {@const owner = view}
            {@const chosenPath = path}
            {#key JSON.stringify([owner.project,owner.worktree,chosenPath,suggestionRequest])}
              <ProjectGitConflict autosuggest={chosenPath === suggestionPath} onrequesthandled={() => suggestionPath = ''} git={owner} path={chosenPath} onclose={() => diffOpen = false} onstageexternal={() => void act('stage',[chosenPath])} onstaged={async (automatic) => {
                const peeking = owner !== git;
                await owner.load(peeking ? '' : ref, peeking ? 1 : limit);
                if (owner === view && path === chosenPath && area === 'conflict') {
                  const snapshot = owner.snapshot;
                  const queue = pendingResolution;
                  let next: GitFile | undefined;
                  if (automatic && queue && snapshot && !owner.error && snapshot.head === queue.head && snapshot.operation === queue.operation) {
                    next = snapshot.files.find(f => f.conflict && queue.paths.includes(f.path));
                  }
                  if (next && queue) {
                    queue.paths = queue.paths.filter(p => p !== next.path);
                    suggestionPath = next.path; suggestionRequest++;
                    inspectFile(next,false);
                  } else {
                    pendingResolution = null;
                    working();
                    if (automatic) owner.notice = 'AI resolution staged.';
                  }
                }
                if (peeking) void git.load(ref,limit);
              }}/>
            {/key}
          {:else if view.diffLoading}<div class="git-empty"><Icon name="loader-circle" class="animate-loading-ring" size={18} /><p>Loading changes…</p></div>
          {:else if view.diffError}<div class="git-empty" role="alert"><Icon name="circle-alert" size={20} /><p>{view.diffError}</p><Button onclick={() => void view.loadDiff(area as GitArea, area === 'working' || selected.length === 2 ? selected[0] : '', area === 'working' ? '' : selected.at(-1) ?? '', path)}>Retry diff</Button></div>
          {:else if shownFile}<ProjectGitDiff file={shownFile} fullContext={shownFile === fullFile} lineAction={lineAction} busy={!!view.busy} onlines={(lines) => void changeLines(lines)} oncontext={(title, items, event) => gitActions.openItems(title, items, event)} />
          {:else}<div class="git-empty"><Icon name="check" size={20} /><p>No file changes in this comparison</p></div>{/if}
          {#if view.diff?.truncated}<p class="truncated-note">This diff exceeds the preview limit. Some changes are not shown.</p>{/if}
        </section>
      {/if}
    </main>

    <aside class="git-inspector" aria-busy={initialLoading} aria-label={selected.length ? 'Commit details' : 'Staging and commit'}>
      {#if selected.length}
        <div class="selection-details">
          <div class="inspector-heading"><h3>{area === 'working' ? 'Compare working changes' : selected.length === 2 ? comparingBranches ? 'Compare branches' : 'Compare commits' : 'Commit'}</h3><code>{selected.at(-1)?.slice(0, 8)}</code></div>
          {#if area === 'working'}<div class="compare-endpoints"><span><small>From</small><code>{selected[0]?.slice(0,8)}</code></span><Icon name="arrow-down" size={14}/><span>Working copy</span></div>{/if}
          {#if selected.length === 2}<div class="compare-endpoints"><span><small>From</small><code>{comparisonLabel(0)}</code></span><Icon name="arrow-down" size={14} /><span><small>To</small><code>{comparisonLabel(1)}</code></span></div>{/if}
          {#if currentCommit}
            {@const login = git.authors[currentCommit.sha]?.login}
            {@const tips = refsAt.get(currentCommit.sha) ?? []}
            {@const paired = new Set(tips.map(branch => pairedBranch(branch,tips,data?.remotes ?? [])?.fullName).filter(Boolean))}
            {@const prs = [...new Map(tips.flatMap(prsFor).map(pr => [pr.url,pr])).values()]}
            <div class="commit-summary">
              <h2 class="selected-subject">{currentCommit.subject}</h2>
              <div class="commit-person">
                <GitAvatar src={git.authors[currentCommit.sha]?.avatarUrl} name={currentCommit.author} size={24} loading={!!git.identityLoading[currentCommit.sha]} />
                <span class="commit-byline" title={login ? `${currentCommit.author} (@${login})` : currentCommit.author}>
                  <span>{currentCommit.author}</span>
                  {#if login && login.toLowerCase() !== currentCommit.author.toLowerCase()}<small>@{login}</small>{/if}
                </span>
                <time title={exactTime(currentCommit.date)} datetime={currentCommit.date}>{agoPhrase(currentCommit.date)}</time>
              </div>
              {#if tips.length}
                <div class="selected-refs">
                  {#each tips.filter(branch => !paired.has(branch.fullName)) as branch}
                    <span class="selected-ref" style={`--lane-color:${refColor(branch)}`}>{@render refBadge(branch,pairedBranch(branch,tips,data?.remotes ?? []))}</span>
                  {/each}
                  {#each prs as pr (pr.url)}
                    <Button size="xs" class={`selected-pr ${pr.draft ? 'draft' : ''}`} disabled={daemonDown()} title={daemonDown() ? DAEMON_DOWN : prTitle(pr)} aria-label={`${pr.draft ? 'Draft' : 'Open'} PR #${pr.number}`} onclick={() => void store.openURL(pr.url)}>
                      <Icon name="git-pull-request" size={12}/>#{pr.number}<Icon name="external-link" size={11}/>
                    </Button>
                  {/each}
                </div>
              {/if}
            </div>
          {/if}
          <div class="change-totals"><span>{files.length} changed {files.length === 1 ? 'file' : 'files'}</span><span class="text-good">+{totals.add}</span><span class="text-bad">−{totals.del}</span></div>
        </div>
        <div class="changed-file-list">
          {#each files as f (f.path)}<Button block selected={file?.path === f.path} class="changed-file" title={f.path} aria-label={f.path} onclick={() => { activeFile = f.path; diffOpen = true; }}><span class={`file-status ${f.status === 'deleted' ? 'text-bad' : f.status === 'added' ? 'text-good' : 'text-orange'}`}>{({ added: 'A', deleted: 'D', renamed: 'R', modified: 'M' } as Record<string, string>)[f.status ?? ''] ?? 'M'}</span><GitFilePath path={f.path}/></Button>{/each}
        </div>
        <div class="inspector-bottom"><Button block variant="secondary" disabled={!files.length || view.diffLoading} onclick={() => diffOpen = true}><Icon name="file-text" size={14} />View changes</Button><Button block onclick={ownWorking}><Icon name="circle-dot" size={14} />Back to working changes</Button></div>
      {:else}
        {#if peek && peekTree}
          {@const tree = peekTree}
          <div class="peek-heading" role="group" aria-label={`Worktree ${tree.branch || 'detached HEAD'}`}>
            <Icon name="layers" size={14} /><span class="peek-copy" title={tree.path}><strong>Worktree · {tree.branch || 'Detached HEAD'}</strong><small>{tree.path}</small></span>
            <Button size="xs" variant="secondary" title="Switch the whole view to this worktree" onclick={() => openWorktreeChanges(tree)}>Open</Button>
            <Button icon size="xs" aria-label="Back to this checkout's changes" title="Back to this checkout's changes" onclick={ownWorking}><Icon name="x" size={14} /></Button>
          </div>
          {#key peek}<ProjectGitStaging git={peek} {path} {area} ref="" limit={1} oninspect={inspectFile} onact={(action, paths) => void act(action, paths)} oncommitted={committed} oncontextfile={() => {}} />{/key}
        {:else}
        <ProjectGitStaging {git} {path} {area} {ref} {limit} oninspect={inspectFile} onact={(action, paths) => void act(action, paths)} oncommitted={committed} oncontextfile={(file,staged,paths,event) => gitActions.openFile(file,staged,paths,event)} />
        {/if}
      {/if}
    </aside>
  </div>
  <ProjectGitActionMenu actions={gitActions} />
  {#if newWorktree}
    {@const request = newWorktree}
    {#key request}<ProjectGitWorktree {...request} onClose={() => {if (newWorktree === request) newWorktree = null;}} onCreated={(path) => {if (request.git !== git) return; newWorktree = null; chooseWorktree(path);}} />{/key}
  {/if}
  {#if newBranch}
    {@const request = newBranch}
    <ProjectGitNewBranch {...request} onClose={() => newBranch = null} onCreated={(createdPath, checkout) => { if (request.git !== git) return; newBranch = null; if (checkout) { chooseWorktree(createdPath === configuredPath ? '' : createdPath); working(); } }} />
  {/if}
  <footer class="git-status"><span class="footer-checkout" title={`Active checkout: ${data?.branch || 'Detached HEAD'}`}><Icon name="git-branch" size={13} /><strong>{data?.branch || (data?.head ? 'Detached HEAD' : 'Repository')}</strong></span><span class="repo-path" title={data?.path}>{data?.path || ''}</span>{#if git.branchPRError}<span class="pr-unavailable" title={git.branchPRError}>PR info unavailable</span>{/if}<span role="status" title={git.autoFetchError || undefined}>{initialLoading ? 'Loading repository…' : git.queued ? 'Queued…' : git.busy ? `${({ 'pull-stash':'Stashing, pulling and restoring', 'ai-resolve':'Starting conflict resolution', 'delete-branch':'Deleting branch', 'remove-worktree':'Removing worktree', 'remove-worktree-branch':'Removing worktree and branch', 'create-pr':'Creating pull request', 'prepare-discard': 'Reviewing unstaged changes', discard: 'Discarding unstaged changes', 'create-worktree': 'Creating worktree', 'cherry-pick': 'Cherry-picking commit', revert: 'Reverting commit', 'create-branch': 'Creating branch', stage: 'Staging files', unstage: 'Unstaging files', checkout:'Checking out branch', merge:'Merging branches', rebase:'Rebasing branch', continue:'Continuing operation', abort:'Aborting operation', stash:'Stashing changes', pop:'Popping stash', apply:'Applying stash', drop:'Dropping stash', commit: 'Creating commit', amend: 'Amending commit', fetch: 'Fetching', pull: 'Pulling', 'set-upstream': 'Setting upstream', skip: 'Skipping commit', publish: 'Publishing branch', push: 'Pushing' } as Record<string, string>)[git.busy] ?? 'Updating repository'}…` : git.autoFetchError ? 'Automatic fetch failed; retrying shortly.' : git.notice || (data?.upstream ? `Tracks ${data.upstream}` : '')}</span></footer>
</div>

<style>
  .repo-rail :global(.branch-leaf),.ref-label { user-select:none; touch-action:none; -webkit-user-drag:none; }
  .project-git { container-type:inline-size; display:grid; grid-template-columns:minmax(0,1fr); grid-template-rows:auto auto minmax(0,1fr) auto; min-width:0; min-height:0; height:100%; color:var(--color-ink); background:var(--color-panel); }
  .git-toolbar { min-width:0; display:grid; grid-template-columns:minmax(0,1fr) auto minmax(0,1fr); gap:8px; align-items:center; height:44px; padding:0 12px; border-bottom:1px solid var(--color-edge); }
  .git-toolbar.window-inset { padding-left:82px; }
  .toolbar-heading { min-width:0; overflow:hidden; }
  .toolbar-project-actions { display:flex; justify-content:flex-end; min-width:0; }
  .toolbar-group { display:flex; align-items:center; gap:3px; }
  .standalone-title { flex:1; font-size:15px; }
  .toolbar-actions { display:flex; justify-content:center; gap:6px; align-items:center; flex-shrink:0; }
  .toolbar-actions :global(button) { font-size:13px; height:28px; }
  .toolbar-actions :global(button:not(.push-action)) { color:var(--color-ink-2); }
  .toolbar-actions :global(button:enabled:hover:not(.push-action)) { color:var(--color-ink); }
  .sync-count { font-size:12px; font-variant-numeric:tabular-nums; }
  .toolbar-actions :global(.push-action) { padding-inline:10px; }
  .toolbar-actions :global(.push-action) { --arrow-travel:-20px; }
  .toolbar-actions :global(.pull-action) { --arrow-travel:20px; }
  .toolbar-actions :global(button:enabled:hover .sync-arrow) { animation:sync-arrow-travel 260ms linear 1; }
  .sync-arrow-window { display:grid; place-items:center; width:16px; height:16px; flex-shrink:0; overflow:hidden; }
  @keyframes sync-arrow-travel {
    0% { transform:translateY(0); animation-timing-function:cubic-bezier(.55,0,1,.45); }
    49% { transform:translateY(var(--arrow-travel)); animation-timing-function:step-end; }
    50% { transform:translateY(calc(-1 * var(--arrow-travel))); animation-timing-function:cubic-bezier(.16,1,.3,1); }
    100% { transform:translateY(0); }
  }
  @media (prefers-reduced-motion:reduce) {
    .toolbar-actions :global(button:enabled:hover .sync-arrow) { animation:none; }
  }
  .toolbar-divider { width:1px; height:16px; background:var(--color-edge); margin:0 4px; }
  .git-notices { grid-row:2; min-width:0; }
  .git-queued { display:flex; align-items:center; flex-wrap:wrap; gap:8px; padding:10px 12px; font-size:13px; background:var(--color-canvas); border-bottom:1px solid var(--color-edge); }
  .git-queued > :global(svg) { color:var(--color-accent-ink); }
  .git-queued strong { font-weight:600; }
  .git-queued > span { color:var(--color-ink-2); }
  .git-workbench { position:relative; grid-row:3; display:grid; grid-template-columns:var(--rail-width) minmax(0,1fr) var(--inspector-width); min-width:0; min-height:0; overflow:hidden; }
  .git-workbench :global(.sidebar-resize) { position:absolute; top:0; bottom:0; z-index:4; width:8px; height:auto; padding:0; border-radius:0; cursor:col-resize; touch-action:none; background:linear-gradient(to right,transparent 3px,var(--color-accent) 3px,var(--color-accent) 5px,transparent 5px); opacity:0; transition:opacity 120ms ease-out; }
  .git-workbench :global(.rail-resize) { left:var(--rail-width); transform:translateX(-50%); }
  .git-workbench :global(.inspector-resize) { right:var(--inspector-width); transform:translateX(50%); }
  .git-workbench :global(.sidebar-resize:hover),.git-workbench :global(.sidebar-resize:focus-visible) { opacity:1; outline:none; }
  .git-workbench.inspector-hidden { --inspector-width:0px !important; }
  .git-workbench.inspector-hidden .git-inspector,.git-workbench.inspector-hidden :global(.inspector-resize) { display:none; }
  .git-workbench.resizing { cursor:col-resize; user-select:none; }
  .git-workbench.resizing :global(*) { cursor:col-resize; user-select:none; }
  .repo-rail { min-height:0; overflow:hidden; border-right:1px solid var(--color-edge); background:var(--color-canvas); padding:0; }
  .repo-rail :global(.rail-row) { transition:none; height:28px; gap:7px; font-size:13px; border-radius:0; text-align:left; font-weight:400; min-width:0; }
  .repo-rail :global(.rail-row:not([aria-pressed="true"])) { color:var(--color-ink-2); }
  .repo-rail :global(.rail-row[aria-pressed="true"]) { background:var(--color-sel); color:var(--color-ink); }
  .repo-rail :global(.rail-row > svg) { flex-shrink:0; }
  .repo-rail :global(.branch-folder) { gap:6px; font-size:13px; }
  .repo-rail :global(.branch-folder.contains-selection) { color:var(--color-ink); }
  .rail-count { margin-left:auto; color:var(--color-ink-2); font-size:12px; font-variant-numeric:tabular-nums; }
  details { margin-top:10px; }
  summary { list-style:none; display:flex; align-items:center; gap:6px; padding:5px 7px; cursor:pointer; color:var(--color-ink-2); font-size:13px; font-weight:600; }
  summary::-webkit-details-marker { display:none; }
  :global(.git-disclosure-chevron) { transition:transform 180ms ease-out; }
  @media (prefers-reduced-motion:reduce) { :global(.git-disclosure-chevron) { transition:none; } }
  details:not([open]) > summary :global(.git-disclosure-chevron) { transform:rotate(-90deg); }
  .rail-placeholder { display:flex; align-items:center; gap:9px; height:28px; padding:0 12px; }
  .rail-placeholder > :global(.skeleton:first-child) { flex-shrink:0; }
  .history-placeholder { height:34px; align-items:center; border-bottom:1px solid color-mix(in srgb,var(--color-edge) 20%,transparent); }
  .placeholder-cell { display:flex; align-items:center; min-width:0; }
  .placeholder-node { display:block; flex-shrink:0; border-radius:50%; overflow:hidden; }
  .history-skeleton { mask-image:linear-gradient(to bottom,#000 65%,transparent); }
  .rail-empty { color:var(--color-ink-2); font-size:12px; line-height:1.6; padding:6px 10px; }
  .repo-rail :global(.worktree-row) { padding:3px 12px; height:28px; min-height:28px; align-items:center; }
  .repo-rail :global(.branch-drop-target),.branch-drop-target { outline:2px solid var(--color-accent); outline-offset:-2px; background:var(--color-accent-fill); }
  .repo-rail :global(.stash-row) { padding-left:12px; }
  .repo-rail :global(.stash-row small) { margin-left:auto; font-size:12px; color:var(--color-ink-2); }
  .branch-glyph { display:inline-flex; flex-shrink:0; }
  .remote-group { margin-top:4px; }
  .remote-group :global(.remote-fetch) { flex-shrink:0; opacity:0; pointer-events:none; transition:none; }
  .remote-group summary:hover :global(.remote-fetch),.remote-group summary:focus-within :global(.remote-fetch),.remote-group :global(.remote-fetch[aria-busy="true"]) { opacity:1; pointer-events:auto; }
  .remote-group summary { min-height:28px; height:28px; gap:7px; }
  .remote-copy { display:flex; align-items:baseline; gap:7px; min-width:0; flex:1; }
  .remote-copy strong { font-size:13px; font-weight:500; }
  .remote-copy small { font-size:12px; font-weight:400; color:var(--color-ink-2); overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .tree-copy { display:flex; align-items:center; min-width:0; gap:8px; flex:1; }
  .rail-entry { position:relative; min-width:0; }
  .rail-entry :global(.rail-row) { padding-right:7px; }
  .rail-entry:hover :global(.rail-row), .rail-entry:focus-within :global(.rail-row) { padding-right:30px; }
  .rail-entry :global(.rail-more) { position:absolute; right:3px; top:2px; color:var(--color-ink-2); }
  .rail-entry :global(.rail-more) { opacity:0; pointer-events:none; }
  .rail-entry:hover :global(.rail-more), .rail-entry:focus-within :global(.rail-more) { opacity:1; pointer-events:auto; }
  .branch-divergence { display:flex; gap:5px; margin-left:auto; flex-shrink:0; color:var(--color-ink-2); font-size:12px; font-variant-numeric:tabular-nums; }
  .tree-copy > span { min-width:0; }
  .tree-copy > span { white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  .history-stage { display:grid; grid-template-rows:minmax(0,1fr); min-height:0; min-width:0; }
  .history { container:history / inline-size; display:grid; grid-template-columns:minmax(0,1fr); grid-template-rows:minmax(0,1fr) auto; min-height:0; min-width:0; position:relative; }
  .history-search { display:flex; align-items:center; gap:6px; padding:0 7px; border:1px solid var(--color-edge); border-radius:5px; background:var(--color-canvas); width:210px; min-width:90px; height:28px; color:var(--color-ink-2); }
  .history-search:focus-within { border-color:var(--color-accent); }
  .history-search input { width:100%; min-width:0; outline:none; background:transparent; color:var(--color-ink); font-size:13px; }
  .history :global(.working-row) { height:34px; border-radius:0; font-size:13px; }
  .history-list :global(.commit-row.working-row) { background:var(--color-canvas); border-bottom:1px solid var(--color-edge); }
  .history-list :global(.commit-row.working-row[aria-pressed="true"]) { background:var(--color-accent-fill); color:var(--color-ink); box-shadow:inset 2px 0 var(--color-accent); }
  .history-list :global(.commit-row.working-row:hover),.history-list :global(.commit-row.working-row:focus-visible) { background:var(--color-sel); }
  .working-section { position:relative; min-width:var(--table-width); }
  .working-section.needs-attention { background:color-mix(in srgb,var(--color-warn) 16%,var(--color-panel)); color:var(--color-warn); border-block:1px solid color-mix(in srgb,var(--color-warn) 35%,var(--color-edge)); }
  .history-list .needs-attention :global(.commit-row.working-row) { background:transparent; color:var(--color-warn); border:0; box-shadow:none; }
  .history-list .needs-attention :global(.commit-row.working-row:hover), .history-list .needs-attention :global(.commit-row.working-row:focus-visible) { background:color-mix(in srgb,var(--color-warn) 12%,transparent); }
  .needs-attention .wip-label { color:var(--color-warn); border-color:currentColor; }
  .working-recovery { position:absolute; right:8px; top:3px; height:28px; display:flex; align-items:center; gap:4px; white-space:nowrap; }
  .needs-attention .working-copy { padding-right:128px; }
  .needs-attention .working-open { display:none; }
  .needs-attention .working-copy strong { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; min-width:0; }
  .working-stats,.working-count { flex-shrink:0; }
  .working-recovery :global(.ai-resolve) { border-color:color-mix(in srgb,var(--color-ink) 40%,transparent); }
  .working-section:hover :global(.ai-resolve), .working-section:focus-within :global(.ai-resolve) { border-color:var(--color-ink); }
  .working-recovery :global(.ai-resolve:enabled:hover), .working-recovery :global(.ai-resolve:enabled:focus-visible) { background:var(--color-ink); color:var(--color-canvas); border-color:var(--color-ink); }
  .working-state { display:flex; justify-content:flex-start; min-width:0; }
  .wip-label { display:inline-flex; align-items:center; gap:5px; padding:2px 7px; border:1px dashed color-mix(in srgb,var(--color-accent) 45%,transparent); border-radius:4px; color:var(--color-accent-ink); font-size:12px; line-height:18px; white-space:nowrap; }
  .wip-label > :global(svg) { flex-shrink:0; }
  .wip-label.wip-elsewhere { max-width:100%; min-width:0; color:var(--color-orange); border-color:color-mix(in srgb,var(--color-orange) 45%,transparent); }
  .wip-elsewhere .ref-name { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; min-width:0; }
  .history-list :global(.commit-row.worktree-wip-row) { background:color-mix(in srgb,var(--color-orange) 5%,var(--color-canvas)); }
  .history-list :global(.commit-row.worktree-wip-row:enabled:hover),.history-list :global(.commit-row.worktree-wip-row:focus-visible) { background:color-mix(in srgb,var(--color-orange) 12%,var(--color-panel)); }
  :global(.worktree-wip-row:hover) .working-open,:global(.worktree-wip-row:focus-visible) .working-open { opacity:1; }
  .wip-graph { color:var(--color-orange); background:none; border-right-color:transparent; }
  .history-list :global(.commit-row.worktree-wip-row[aria-pressed="true"]) { background:color-mix(in srgb,var(--color-orange) 18%,var(--color-panel)); color:var(--color-ink); box-shadow:inset 2px 0 var(--color-orange); }
  .peek-heading { display:flex; align-items:center; gap:8px; min-height:41px; padding:6px 8px 6px 12px; border-bottom:1px solid var(--color-edge); background:color-mix(in srgb,var(--color-orange) 8%,var(--color-panel)); color:var(--color-orange); }
  .peek-heading + :global(.staging-panel) { grid-row:2 / -1; }
  .peek-copy { display:grid; min-width:0; flex:1; color:var(--color-ink); }
  .peek-copy strong { font-size:13px; font-weight:600; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .peek-copy small { color:var(--color-ink-2); font-size:11px; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; direction:rtl; text-align:left; }
  .worktree-changes { display:inline-flex; align-items:center; gap:3px; color:var(--color-orange); }
  .working-stats { display:flex; gap:10px; margin-left:5px; }
  .working-stat { display:inline-flex; align-items:center; gap:3px; font:12px var(--font-mono); font-variant-numeric:tabular-nums; }
  .working-stat.modified { color:var(--color-orange); }
  .working-stat.added { color:var(--color-good); }
  .working-stat.deleted { color:var(--color-bad); }
  .working-open { --cue-bg:var(--color-sel); position:relative; z-index:1; display:flex; flex-shrink:0; align-items:center; gap:4px; margin-left:auto; padding:2px 6px; border-radius:4px; background:var(--cue-bg); box-shadow:0 0 6px 3px var(--cue-bg); font-size:12px; color:var(--color-ink-2); opacity:0; transition:opacity 120ms ease-out; }
  :global(.working-row:hover) .working-open,:global(.working-row:focus-visible) .working-open { opacity:1; }
  /* No layout width of its own at narrow sizes: it lies over the counts instead of widening the list. */
  @container history (max-width:680px) { .working-copy { position:relative; } .working-open { position:absolute; right:0; } }
  @media (prefers-reduced-motion:reduce) { .working-open { transition:none; } }
  @container history (max-width:480px) { .working-stats { display:none; } }
  .working-count { font-size:12px; color:var(--color-ink-2); font-variant-numeric:tabular-nums; }
  .history-list { overflow:auto; min-height:0; min-width:0; }
  .history-columns,.history-placeholder,.history-list :global(.commit-row) { display:grid; grid-template-columns:var(--columns); gap:10px; min-width:var(--table-width); width:100%; padding:0 12px 0 8px; }
  .history-columns { position:sticky; top:0; z-index:2; align-items:center; height:26px; color:var(--color-ink-2); font-size:12px; background:var(--color-canvas); border-bottom:1px solid var(--color-edge); }
  .column-heading > span { overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
  .history-list :global(.commit-row) { transition:none; height:34px; border-radius:0; text-align:left; border-bottom:1px solid color-mix(in srgb,var(--color-edge) 35%,transparent); font-weight:400; --lane-tint:color-mix(in srgb,var(--lane-color) 7%,var(--color-panel)); background:transparent; }
  .history-list :global(.commit-row.lane-traced) { --lane-tint:color-mix(in srgb,var(--lane-color) 13%,var(--color-panel)); }
  .history-list :global(.commit-row:hover) { --lane-tint:color-mix(in srgb,var(--lane-color) 18%,var(--color-panel)); }
  .history-list :global(.commit-row:not(.working-row):not(.commit-selected):hover),.history-list :global(.commit-row:not(.working-row):not(.commit-selected):focus-visible) { background:linear-gradient(to right,transparent var(--details-offset),var(--color-sel) var(--details-offset)); }
  .history-list :global(.commit-row.commit-selected) { background:var(--color-accent-fill); color:var(--color-ink); box-shadow:inset 2px 0 var(--color-accent); }
  .history-list :global(.commit-row.commit-fresh) { animation:commit-arrived 1.4s ease-out; }
  @keyframes commit-arrived { from { background-color:var(--color-accent-fill); } to { background-color:transparent; } }
  @media (prefers-reduced-motion:reduce) { .history-list :global(.commit-row.commit-fresh) { animation:none; } .git-workbench :global(.sidebar-resize) { transition:none; } }
  .graph-cell { height:34px; position:relative; background:linear-gradient(to left,var(--lane-tint),transparent); border-right:1px solid color-mix(in srgb,var(--lane-color) 55%,transparent); }
  .commit-graph { display:block; overflow:visible; }
  .graph-avatar { display:grid; position:absolute; top:8px; }
  .commit-copy { display:flex; align-items:center; min-width:0; }
  .commit-subject { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:13px; min-width:0; }
  .history-entry { position:relative; min-width:var(--table-width); }
  .history-entry > .commit-refs { position:absolute; inset:0 auto 0 8px; width:var(--ref-width); }
  .commit-refs { position:relative; display:flex; align-items:center; justify-content:flex-start; gap:5px; min-width:0; height:100%; }
  .ref-label { position:relative; display:flex; align-items:center; gap:0; min-width:0; border:1px solid var(--color-edge); border-left-color:var(--lane-color); color:var(--color-ink); background:var(--color-canvas); border-radius:4px; padding:0 6px; font-size:12px; font-weight:500; line-height:21px; transition:background-color 160ms ease; }
  .ref-label > .ref-name { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .ref-main { display:flex; align-items:center; gap:5px; min-width:0; }
  .ref-main > :global(svg) { color:var(--lane-color); flex-shrink:0; }
  .ref-main .ref-name { display:flex; min-width:0; overflow:hidden; white-space:pre; }
  .ref-head { min-width:0; overflow:hidden; text-overflow:ellipsis; }
  .ref-tail { flex-shrink:0; }
  .ref-scope,.ref-pr { display:inline-flex; align-items:center; gap:4px; flex-shrink:0; margin-left:7px; padding-left:7px; border-left:1px solid var(--color-edge); color:var(--color-ink-2); font-size:11px; font-weight:400; }
  .ref-pr { color:var(--color-good); font-variant-numeric:tabular-nums; }
  .ref-label.compact { padding:0 4px; line-height:19px; }
  .ref-label.compact .ref-main { gap:3px; }
  .ref-label.compact .ref-scope,.ref-label.compact .ref-pr { gap:2px; margin-left:4px; padding-left:4px; }
  .compact :global(.pr-link) { flex:none; height:auto; align-self:stretch; margin-left:4px; padding:0 2px 0 4px; border-left:1px solid var(--color-edge); border-radius:0; color:var(--color-good); font:inherit; font-size:11px; }
  .compact :global(.pr-link.draft) { color:var(--color-ink-2); }
  .compact :global(.pr-link:is(:hover,:focus-visible)) { text-decoration:underline; }
  .compact :global(.additional-pr) { display:none; }
  .rail-entry.has-pr { display:flex; align-items:center; }
  .rail-entry.has-pr :global(.branch-leaf) { flex:1; min-width:0; }
  .rail-entry :global(.rail-pr) { flex-shrink:0; color:var(--color-good); gap:3px; padding:2px 5px; margin-right:5px; font-size:11px; font-variant-numeric:tabular-nums; }
  .rail-entry :global(.rail-pr.draft) { color:var(--color-ink-2); }
  .rail-prs { display:flex; align-items:center; flex-shrink:0; margin-right:25px; }
  .selected-refs :global(.selected-pr) { height:23px; padding:0 6px; gap:4px; border:1px solid var(--color-edge); border-radius:4px; color:var(--color-ink); font-size:12px; font-variant-numeric:tabular-nums; }
  .selected-refs :global(.selected-pr.draft) { color:var(--color-ink-2); }
  .pr-unavailable { color:var(--color-warn); }
  .history-entry > .commit-refs.refs-open:hover,
  .history-entry:has(:global(:focus-visible)) > .commit-refs {
    z-index:5; width:max-content; min-width:var(--ref-width);
    & .ref-label { flex-shrink:0; min-width:max-content; }
    & .expanded-refs { display:flex; }
    & :global(.additional-pr) { display:inline-flex; }
    & .extra-refs, & .pr-count { display:none; }
  }
  .ref-label.active { font-weight:600; background:color-mix(in srgb,var(--lane-color) 12%,var(--color-canvas)); }
  .expanded-refs { display:none; position:absolute; left:0; top:calc(50% + 10px); padding-top:3px; width:max-content; flex-direction:column; align-items:flex-start; gap:3px; }
  .ref-label:hover { z-index:5; background:var(--color-panel); }
  @media (prefers-reduced-motion:reduce) { .ref-label { transition:none; } }
  .ref-label > :global(svg) { color:inherit; flex-shrink:0; }
  .extra-refs { color:var(--color-ink-2); font-size:12px; flex-shrink:0; }
  .checkout-marker { display:flex; align-items:center; min-width:16px; gap:2px; color:var(--lane-color); flex-shrink:0; }
  .checkout-marker small { font-size:11px; font-variant-numeric:tabular-nums; line-height:16px; }
  .commit-author { color:var(--color-ink-2); font-size:12px; min-width:0; text-overflow:ellipsis; overflow:hidden; white-space:nowrap; }
  .commit-sha { color:var(--color-ink-2); font-family:var(--font-mono); font-size:12px; }
  code,.working-count,.rail-count,.commit-sha,.commit-time,.extra-refs,.checkout-marker small,.history-find > span,.commit-person time { font-family:var(--font-mono); font-variant-numeric:tabular-nums; }
  .repo-rail :global(.stash-row small) { font-family:var(--font-mono); }
  .change-totals > .text-good,.change-totals > .text-bad { font-family:var(--font-mono); }
  .commit-time { color:var(--color-ink-2); font-size:12px; min-width:0; text-align:right; }
  .history-list :global(.load-more) { margin:8px 0; }
  .repo-rail :global(.branch-leaf.current-branch) { background:color-mix(in srgb,var(--branch-color) 14%,var(--color-canvas)); color:var(--color-ink); font-weight:600; }
  .history-find { position:absolute; top:31px; right:10px; z-index:5; display:flex; align-items:center; gap:8px; max-width:calc(100% - 20px); padding:7px; border:1px solid var(--color-edge); border-radius:7px; background:var(--color-canvas); box-shadow:0 8px 24px #0003; }
  .history-find > span { color:var(--color-ink-2); font-size:12px; white-space:nowrap; }
  .history-search { width:260px; }
  .column-heading { position:relative; min-width:0; height:100%; display:flex; align-items:center; }
  .column-heading > span { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .column-heading :global(.column-resize) { height:100%; padding:0; border-radius:0; position:absolute; right:-6px; top:0; bottom:0; width:9px; cursor:col-resize; touch-action:none; border-right:1px solid transparent; }
  .column-heading :global(.column-resize:hover),.column-heading :global(.column-resize:focus-visible) { border-color:var(--color-accent); background:var(--color-accent-fill); outline:none; }
  .column-heading.end { justify-content:flex-end; }
  .history-tools { display:flex; gap:2px; }
  .column-options { position:relative; }
  .column-note { margin-left:8px; color:var(--color-ink-2); font-size:12px; }
  .column-menu { position:absolute; bottom:29px; left:0; z-index:20; width:220px; border:1px solid var(--color-edge); border-radius:8px; padding:4px; background:var(--color-canvas); box-shadow:0 8px 24px #0003; color:var(--color-ink); }
  .working-copy { display:flex; align-items:center; gap:9px; min-width:0; }
  .working-copy strong { font-weight:500; }
  .working-graph { display:flex; align-items:center; height:34px; color:var(--color-accent-ink); }
  /* Four repeats fit a 34px graph row. The working node starts its path at
     the half-row (two repeats), and each SVG boundary falls inside a gap. */
  .working-edge { stroke-dasharray:3.5 5; stroke-dashoffset:6; stroke-linecap:round; }
  .history-hint > span { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .history-hint { display:flex; align-items:center; justify-content:space-between; min-height:28px; padding:4px 12px; border-top:1px solid var(--color-edge); font-size:12px; color:var(--color-ink-2); }
  .diff-stage { position:absolute; top:0; bottom:0; left:0; right:var(--inspector-width); z-index:5; display:grid; grid-template-rows:auto minmax(0,1fr); min-width:0; min-height:0; background:var(--color-panel); border-right:1px solid var(--color-edge); }
  .diff-stage.merge-view { grid-template-rows:minmax(0,1fr); }
  .comparison-bar { display:flex; align-items:center; justify-content:space-between; gap:8px; padding:5px 12px; background:var(--color-canvas); border-bottom:1px solid var(--color-edge); }
  .comparison-bar > span,.comparison-bar > div { display:flex; align-items:center; gap:7px; font-size:12px; }
  .comparison-bar > span { color:var(--color-ink-2); }
  .truncated-note { color:var(--color-warn); font-size:12px; padding:5px 12px; }
  .git-empty { display:grid; align-content:center; justify-items:center; gap:8px; min-height:120px; padding:24px; text-align:center; color:var(--color-ink-2); }
  .git-empty p { color:var(--color-ink-2); font-size:13px; overflow-wrap:anywhere; }
  .git-empty span { font-size:12px; max-width:260px; }
  .git-inspector { border-left:1px solid var(--color-edge); min-width:0; min-height:0; display:grid; grid-template-rows:auto minmax(0,1fr) auto; background:var(--color-canvas); }
  .inspector-heading { display:flex; align-items:center; justify-content:space-between; height:41px; padding:6px 12px; border-bottom:1px solid var(--color-edge); }
  .inspector-heading h3 { font-size:14px; font-weight:600; }
  .inspector-heading > code { color:var(--color-ink-2); font-size:12px; }
  .file-status { width:12px; flex-shrink:0; text-align:center; font-family:var(--font-mono); font-size:12px; }
  .selection-details { min-width:0; }
  .commit-summary { display:grid; gap:10px; padding:12px 14px; }
  .selected-subject { font-size:15px; line-height:1.4; font-weight:600; overflow-wrap:anywhere; }
  .commit-person { display:flex; align-items:center; gap:7px; font-size:13px; }
  .commit-byline { display:grid; min-width:0; }
  .commit-byline > * { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .commit-byline small,.commit-person time { font-size:12px; color:var(--color-ink-2); }
  .commit-person time { margin-left:auto; white-space:nowrap; }
  .selected-refs { display:flex; align-items:center; flex-wrap:wrap; gap:5px; min-width:0; }
  .selected-ref { min-width:0; max-width:100%; }
  .selected-ref .ref-label { max-width:100%; }
  .change-totals { display:flex; gap:7px; font-size:12px; padding:11px 14px; border-top:1px solid var(--color-edge); border-bottom:1px solid var(--color-edge); }
  .change-totals > span:not(:first-child) { font-family:var(--font-mono); font-variant-numeric:tabular-nums; }
  .change-totals > span:first-child { margin-right:auto; color:var(--color-ink-2); }
  .changed-file-list { padding:6px; overflow:auto; min-height:0; }
  .changed-file-list :global(.changed-file[aria-pressed="true"]) { background:var(--color-sel); color:var(--color-ink); font-weight:400; }
  .inspector-bottom :global(button) { justify-content:center; }
  .changed-file-list :global(.changed-file) { min-height:28px; height:auto; text-align:left; gap:7px; padding:5px 7px; }
  .inspector-bottom { display:grid; gap:5px; padding:10px; border-top:1px solid var(--color-edge); }
  .compare-endpoints { display:flex; align-items:center; gap:10px; padding:12px 14px 0; }
  .compare-endpoints > span { display:flex; min-width:0; gap:6px; align-items:center; font-size:12px; }
  .compare-endpoints code { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
  .compare-endpoints small { color:var(--color-ink-2); font-size:12px; }
  .compare-endpoints > :global(svg) { transform:rotate(-90deg); color:var(--color-faint); }
  .git-status { grid-row:4; display:flex; align-items:center; justify-content:space-between; gap:12px; padding:5px 12px; font-size:12px; color:var(--color-ink-2); border-top:1px solid var(--color-edge); background:var(--color-canvas); min-width:0; }
  .footer-checkout { display:flex; align-items:center; gap:6px; min-width:0; max-width:40%; color:var(--color-ink-2); }
  .footer-checkout strong { overflow:hidden; white-space:nowrap; text-overflow:ellipsis; font-weight:500; }
  .repo-path { flex:1; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; min-width:0; }
  .git-status > span:last-child { flex-shrink:0; }
  :global(.rail-toggle) { display:none; }
  @container (max-width:1100px) { .toolbar-group:last-child .git-action-label { display:none; } .toolbar-actions :global(button) { min-width:28px; } .toolbar-group:last-child :global(button) { padding:0 6px; gap:3px; } }
  @container (max-width:760px) { .git-toolbar { grid-template-columns:minmax(0,1fr) auto auto; } .toolbar-actions { gap:2px; } }
  @container (max-width:540px) { .git-action-label { display:none; } .toolbar-heading :global(.project-title) { display:none; } }
  @container (max-width:950px) { .git-workbench { grid-template-columns:minmax(0,1fr) var(--inspector-width); position:relative; } .repo-rail { display:none; } .git-workbench :global(.rail-resize) { display:none; } .rail-open .repo-rail { display:block; position:absolute; inset:0 auto 0 0; width:280px; z-index:10; box-shadow:8px 0 20px #0002; } :global(.rail-toggle) { display:inline-flex; } }
  @container (max-width:580px) { .history-stage.with-diff { grid-template-rows:minmax(150px,0.9fr) minmax(180px,1.1fr); } .diff-stage { position:static; border-right:0; border-top:1px solid var(--color-edge); } .git-workbench :global(.sidebar-resize) { display:none; } .git-workbench { grid-template-columns:minmax(0,1fr); overflow:auto; grid-template-rows:max-content max-content; align-content:start; } .history-stage { height:330px; min-height:330px; } .history-stage.with-diff { height:550px; min-height:550px; } .git-inspector { height:620px; border-left:0; border-top:1px solid var(--color-edge); min-height:0; grid-template-rows:auto auto auto; align-content:start; } .changed-file-list { overflow:visible; } .git-toolbar { gap:4px; padding-inline:8px; } .git-toolbar.window-inset { padding-left:82px; } .toolbar-divider { margin-inline:0; } .git-status > span:last-child { max-width:50%; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; } }
</style>
