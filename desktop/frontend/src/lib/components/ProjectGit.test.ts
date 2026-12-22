import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import ProjectGit from './ProjectGit.svelte';
import NewSession from './NewSession.svelte';
import ConfirmDialog from './ConfirmDialog.svelte';
import { confirm } from '$lib/confirm.svelte';
import { store, type ProjectInfo } from '$lib/store.svelte';
import { nav } from '$lib/nav.svelte';
import type { GitSnapshot } from '$lib/projectgit';

const api = vi.hoisted(() => ({ SuggestConflictChoices:vi.fn(), ConflictDocument:vi.fn(), SaveConflict:vi.fn(), BranchPullRequests: vi.fn(), Snapshot: vi.fn(), CreateBranch: vi.fn(), CreateWorktree: vi.fn(), Identities: vi.fn(), Diff: vi.fn(), PrepareDiscard: vi.fn(), DiscardUnstaged: vi.fn(), Stage: vi.fn(), Unstage: vi.fn(), Commit: vi.fn(), BranchAction: vi.fn(), Stashes: vi.fn(), StashPush: vi.fn(), StashApply: vi.fn(), StashDrop: vi.fn(), Fetch: vi.fn(), Pull: vi.fn(), Push: vi.fn() }));
vi.mock('@bindings/desktop', () => ({ ProjectGitService: api, ConfigService:{GetProject:vi.fn().mockResolvedValue({execution:{sandbox:"docker"}})} }));
let serial = 0;
let project: string;
const oldSHA = 'b'.repeat(40), newSHA = 'a'.repeat(40);
function snapshot(overrides: Partial<GitSnapshot> = {}): GitSnapshot {
  return {
    path: '/repo', branch: 'main', head: newSHA, upstream: 'origin/main', hasMore: false,
    commits: [{ sha: newSHA, parents: [oldSHA], subject: 'Add project workspace', author: 'Martin', email: 'm@example.test', date: '2026-11-12T10:00:00Z', refs: ['main'] }, { sha: oldSHA, parents: [], subject: 'Initial project', author: 'Martin', email: 'm@example.test', date: '2026-11-11T10:00:00Z', refs: [] }],
    refs: [{ name: 'main', fullName: 'refs/heads/main', sha: newSHA, remote: false, current: true }, { name: 'origin/main', fullName: 'refs/remotes/origin/main', sha: oldSHA, remote: true, current: false }],
    worktrees: [{ path: '/repo', branch: 'main', head: newSHA, locked: false, prunable: false, blocked: false }, { path: '/repo-feature', branch: 'feature', head: oldSHA, locked: false, prunable: false, blocked: false }],
    files: [{ path: 'src/app.ts', oldPath: '', index: 'M', worktree: ' ', untracked: false, conflict: false }, { path: 'new.ts', oldPath: '', index: '?', worktree: '?', untracked: true, conflict: false }],
    signing: { enabled: true, format: 'ssh', key: '~/.ssh/signing.pub' }, ...overrides,
  };
}
beforeEach(() => {
  confirm.cancel();
  store.sessions = [];
  localStorage.removeItem("lola.git.columns");
  localStorage.removeItem("lola.git.sidebar-widths");
  localStorage.removeItem('lola.git.section-heights');
  localStorage.removeItem('lola.git.collapsed-sections');
  vi.stubGlobal('PointerEvent', class extends MouseEvent { pointerId = 1; isPrimary = true; });
  if (!document.elementFromPoint) document.elementFromPoint = () => null;
  project = `project-git-${++serial}`;
  Object.values(api).forEach(fn => fn.mockReset());
  api.Snapshot.mockResolvedValue(snapshot());
  api.Identities.mockResolvedValue({ authors: {} });
  api.Stashes.mockResolvedValue([]); api.BranchPullRequests.mockResolvedValue([]);
  api.BranchAction.mockResolvedValue({path:'/repo'});
  api.Diff.mockResolvedValue({ files: [{ path: 'src/app.ts', status: 'modified', additions: 1, deletions: 1, patch: '@@ -1 +1 @@\n-old text\n+new text\n' }] });
});
afterEach(() => { cleanup(); confirm.cancel(); store.sessions = []; vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });
async function open() { render(ProjectGit, { project }); await screen.findByRole('button', { name: /Add project workspace,/ }); }
async function refreshRepository() {
  await fireEvent.contextMenu(screen.getByRole('navigation', {name:'Repository navigation'}));
  await fireEvent.click(screen.getByRole('menuitem', {name:'Refresh repository'}));
}

it('keeps the staged diff at the selected change while repository polling updates the patch', async () => {
  vi.useFakeTimers();
  vi.spyOn(document, 'hasFocus').mockReturnValue(true);
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
  api.Snapshot.mockResolvedValue(snapshot({ remotes: [{ name: 'origin', host: 'github.com', owner: 'team', repo: 'repo', avatarUrl: '' }] }));
  const file = { path: 'src/app.ts', additions: 2, deletions: 0, patch: '@@ -1 +1,3 @@\n+first\n gap\n+second\n' };
  api.Diff.mockResolvedValue({ files: [file] });
  render(ProjectGit, { project });
  await vi.advanceTimersByTimeAsync(0);
  await fireEvent.click(screen.getByRole('button', { name: 'Inspect staged src/app.ts' }));
  const code = screen.getByRole('region', { name: 'Code changes' });
  await fireEvent.click(screen.getByRole('button', { name: 'Next change' }));
  code.scrollTop = 240;
  const firstChange = within(code).getByText('first').closest('.unified-row') as HTMLElement;
  firstChange.scrollIntoView = vi.fn();

  let finish!: (value: { files: typeof file[] }) => void;
  api.Diff.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
  await vi.advanceTimersByTimeAsync(15_000);
  expect(api.Fetch).toHaveBeenCalledTimes(2);
  expect(code).toBeInTheDocument();
  finish({ files: [{ ...file, patch: file.patch.replace('+second', '+updated') }] });
  await vi.advanceTimersByTimeAsync(0);
  expect(within(code).getByText('updated')).toBeVisible();
  expect(screen.getByText('2 / 2')).toBeVisible();
  expect(code.scrollTop).toBe(240);
  expect(firstChange.scrollIntoView).not.toHaveBeenCalled();
});

it('shows a queued pull until the repository lock is available', async () => {
  let finish!: (result: {path:string}) => void;
  api.BranchAction.mockImplementation(() => new Promise(resolve => { finish = resolve; }));
  await open();
  await fireEvent.click(screen.getByRole('button', {name:'Pull'}));
  const dispatch = (queued:boolean) => (window as any)._wails.dispatchWailsEvent({name:'project-git:queue',data:{project,worktree:'',action:'pull',queued}});
  dispatch(true);
  expect(await screen.findByText('Pull queued')).toBeVisible();
  expect(screen.getByText('Waiting for the current repository action to finish.')).toBeVisible();
  expect(screen.getByRole('button', {name:'Pull'})).toBeDisabled();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  dispatch(false);
  await waitFor(() => expect(screen.queryByText('Pull queued')).not.toBeInTheDocument());
  expect(screen.getByRole('button', {name:'Pull'})).toBeDisabled();
  finish({path:'/repo'});
  await waitFor(() => expect(screen.getByRole('button', {name:'Pull'})).toBeEnabled());
  dispatch(true);
  expect(screen.queryByText('Pull queued')).not.toBeInTheDocument();
  expect(api.BranchAction).toHaveBeenCalledTimes(1);
});
async function pointerDrag(source: Element, target: Element, release = true) {
  vi.spyOn(document, 'elementFromPoint').mockReturnValue(target);
  await fireEvent.pointerDown(source, { button: 0, clientX: 10, clientY: 10 });
  await fireEvent.pointerMove(window, { clientX: 80, clientY: 100 });
  if (release) await fireEvent.pointerUp(window, { clientX: 80, clientY: 100 });
}


describe('Project Git workspace', () => {
  it('fetches on focus without waiting for cached history to refresh or the poll timer to expire', async () => {
    vi.useFakeTimers();
    vi.spyOn(document, 'hasFocus').mockReturnValue(true);
    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
    const history = snapshot({ remotes: [{ name: 'origin', host: 'github.com', owner: 'team', repo: 'repo', avatarUrl: '' }] });
    api.Snapshot.mockResolvedValue(history);
    render(ProjectGit, { project });
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Fetch).toHaveBeenCalledTimes(1);
    api.Snapshot.mockClear();
    visibility.mockReturnValue('hidden');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(api.Snapshot).not.toHaveBeenCalled();
    let finish!: (value: GitSnapshot) => void;
    api.Snapshot.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    visibility.mockReturnValue('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    window.dispatchEvent(new Event('focus'));
    expect(api.Snapshot).toHaveBeenCalledTimes(1);
    expect(api.Fetch).toHaveBeenCalledTimes(2);
    api.Snapshot.mockResolvedValue({ ...history, commits: [{ ...history.commits[0], subject: 'Fetched tip' }] });
    await vi.advanceTimersByTimeAsync(0);
    finish(history);
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByRole('button', { name: /Fetched tip,/ })).toBeVisible();
    window.dispatchEvent(new Event('focus'));
    expect(api.Fetch).toHaveBeenCalledTimes(3);
  });

  it('auto-fetches every 15 seconds only while focused, and stops on unmount', async () => {
    vi.useFakeTimers();
    let focused = true;
    vi.spyOn(document,'hasFocus').mockImplementation(() => focused);
    vi.spyOn(document,'visibilityState','get').mockReturnValue('visible');
    api.Snapshot.mockResolvedValue(snapshot({remotes:[{name:'origin',host:'github.com',owner:'team',repo:'repo',avatarUrl:''}]}));
    const mounted = render(ProjectGit,{project});
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Fetch).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(14_000);
    expect(api.Fetch).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(api.Fetch).toHaveBeenCalledTimes(2);
    focused = false;
    await vi.advanceTimersByTimeAsync(60_000);
    expect(api.Fetch).toHaveBeenCalledTimes(2);
    focused = true;
    window.dispatchEvent(new Event('focus'));
    await vi.advanceTimersByTimeAsync(1_000);
    expect(api.Fetch).toHaveBeenCalledTimes(3);
    mounted.unmount();
    await vi.advanceTimersByTimeAsync(60_000);
    window.dispatchEvent(new Event('focus'));
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Fetch).toHaveBeenCalledTimes(3);
  });
  it('pulls the current branch with the displayed ref and commit', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', {name:'Pull'}));
    await waitFor(() => expect(api.BranchAction).toHaveBeenCalledWith(project, '', expect.objectContaining({action:'pull',source:'refs/heads/main',sourceSHA:newSHA})));
    expect(api.Pull).not.toHaveBeenCalled();
  });
  it.each(['pull', 'pull-stash'])('scrolls the updated checkout tip below the graph header after %s', async action => {
    const updated = snapshot();
    const head = 'c'.repeat(40);
    // Another branch still has the first commit in the refreshed graph.
    updated.commits.splice(1, 0, {...updated.commits[0], sha: head, parents: [oldSHA], subject: 'Pulled commit'});
    updated.head = updated.refs[0].sha = updated.worktrees[0].head = head;
    if (action === 'pull-stash') api.BranchAction.mockRejectedValueOnce(new Error('commit or stash this checkout’s changes before integrating branches'));
    api.BranchAction.mockImplementation(async () => {
      api.Snapshot.mockResolvedValue(updated);
      return {path: updated.path};
    });
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      if (this.classList.contains('history-columns')) return new DOMRect(0, 50, 600, 26);
      return new DOMRect(0, this.dataset.commit === head ? 110 : 0, 600, 34);
    });
    await open();
    const history = screen.getByRole('group', {name: /Commits; Command/});
    history.scrollTop = 300;
    await fireEvent.click(screen.getByRole('button', {name:'Pull'}));
    await waitFor(() => expect(history.scrollTop).toBe(334));

    history.scrollTop = 170;
    await fireEvent.click(screen.getByRole('button', {name:'Pull'}));
    await waitFor(() => expect(screen.getByRole('button', {name:'Pull'})).toBeEnabled());
    expect(history.scrollTop).toBe(170);
  });
  it('only announces the completed pull when Lola can stash and restore local changes', async () => {
    api.BranchAction.mockRejectedValueOnce(new Error('commit or stash this checkout’s changes before integrating branches'));
    await open();
    const flash = vi.spyOn(store, 'setFlash');
    await fireEvent.click(screen.getByRole('button', {name:'Pull'}));
    await waitFor(() => expect(flash).toHaveBeenCalledWith('Branch updated; local changes restored.'));
    expect(flash).toHaveBeenCalledTimes(1);
  });
  it.each(['branch has diverged', 'push rejected (non-fast-forward)'])('offers a working Pull changes button after %s', async error => {
    api.BranchAction.mockRejectedValueOnce(new Error(error));
    await open();
    await fireEvent.click(screen.getByRole('button', {name:'Push'}));
    const recovery = await screen.findByRole('button', {name:'Pull changes'});
    await waitFor(() => expect(recovery).toBeEnabled());
    await fireEvent.click(recovery);
    await waitFor(() => expect(api.BranchAction).toHaveBeenLastCalledWith(project, '', expect.objectContaining({action:'pull',source:'refs/heads/main',sourceSHA:newSHA})));
    await waitFor(() => expect(screen.queryByRole('button', {name:'Pull changes'})).toBeNull());
  });
  it.each(['commit', 'merge'])('refreshes the graph immediately after a %s in a peeked worktree', async operation => {
    const data = snapshot();
    Object.assign(data.worktrees[1], { changes: 1, modified: 1 });
    const other = snapshot({path:'/repo-feature',branch:'feature',head:oldSHA,files:[data.files[0]],...(operation === 'merge' ? {operation:'merge',mergeMessage:'Merge topic into feature'} : {})});
    let committed = false;
    const sha = 'c'.repeat(40);
    const commit = {...data.commits[0],sha,subject:'New worktree commit',parents:[oldSHA],refs:['feature']};
    api.Snapshot.mockImplementation(async (_project: string, worktree: string) => {
      if (worktree === '/repo-feature') return committed ? {...other,head:sha,files:[],operation:'',commits:[commit]} : other;
      return committed ? {...data,commits:[commit,...data.commits],worktrees:[data.worktrees[0],{...data.worktrees[1],head:sha,changes:0,modified:0}]} : data;
    });
    api.Commit.mockImplementation(async () => { committed = true; });
    api.BranchAction.mockImplementation(async () => { committed = true; return {path:'/repo-feature'}; });
    await open();
    await fireEvent.click(screen.getByRole('button', {name:/Worktree changes on feature, 1 file, worktree/}));
    await screen.findByRole('group', {name:'Worktree feature'});
    await waitFor(() => expect(screen.getByLabelText('Commit subject')).toBeEnabled());
    await fireEvent.input(screen.getByLabelText('Commit subject'), {target:{value:'New worktree commit'}});
    api.Snapshot.mockClear();
    await fireEvent.submit(screen.getByLabelText('Commit subject').closest('form')!);
    expect(await screen.findByRole('button', {name:/New worktree commit,/})).toBeVisible();
    expect(screen.queryByRole('button', {name:/Worktree changes on feature,/})).toBeNull();
    expect(api.Snapshot).toHaveBeenCalledWith(project, '', '', 200);
    expect(screen.getByRole('group', {name:'Worktree feature'})).toBeVisible();
  });
  it.each([false, true])('updates the graph and sidebar with the discard result before the next poll (staged file remains: %s)', async keepStaged => {
    const active = snapshot();
    const tree = active.worktrees[1];
    const [staged, untracked] = active.files;
    const remaining = keepStaged ? [staged] : [];
    Object.assign(tree, { changes: remaining.length + 1, modified: remaining.length, added: 1 });
    const other = snapshot({ path: tree.path, branch: tree.branch, head: tree.head, files: [...remaining, untracked] });
    api.Snapshot.mockImplementation(async (_project: string, worktree: string) => worktree === tree.path ? other : active);
    api.PrepareDiscard.mockResolvedValue({ token: 'reviewed', tracked: [], untracked: [untracked.path] });
    api.DiscardUnstaged.mockImplementation(async () => { other.files = remaining; });
    await open();
    const changeRow = /Worktree changes on feature,/;
    await fireEvent.click(screen.getByRole('button', { name: changeRow }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Discard all unstaged changes' }));
    await waitFor(() => expect(confirm.request?.title).toBe('Discard unstaged changes?'));
    confirm.accept();
    expect(await screen.findByText('No unstaged changes.')).toBeVisible();
    const rail = within(screen.getByRole('region', { name: 'Worktrees' }));
    if (keepStaged) {
      const row = screen.getByRole('button', { name: /Worktree changes on feature, 1 file,/ });
      expect(within(row).getByTitle('1 modified files')).toBeVisible();
      expect(rail.getByTitle('1 uncommitted file')).toBeVisible();
    } else {
      expect(screen.queryByRole('button', { name: changeRow })).toBeNull();
      expect(rail.queryByTitle(/uncommitted file/)).toBeNull();
    }
    await fireEvent.click(screen.getByRole('button', { name: "Back to this checkout's changes" }));
    expect(rail.queryByTitle(`${remaining.length + 1} uncommitted ${keepStaged ? 'files' : 'file'}`)).toBeNull();
    await refreshRepository();
    expect(await screen.findByRole('button', { name: new RegExp(`Worktree changes on feature, ${remaining.length + 1} files?,`) })).toBeVisible();
  });
  it('shows work in progress of another worktree above its commit, split by kind', async () => {
    const data = snapshot();
    Object.assign(data.worktrees[1], { changes: 6, modified: 3, added: 2, deleted: 1 });
    api.Snapshot.mockResolvedValue(data);
    await open();
    const row = screen.getByRole('button', { name: /Worktree changes on feature, 6 files, worktree/ });
    expect(row).toHaveAttribute('data-worktree-changes', '/repo-feature');
    // Above the commit that checkout sits on, below the newer one.
    const rows = Array.from(document.querySelectorAll('.history-list .commit-row'));
    expect(rows.indexOf(row)).toBe(rows.indexOf(screen.getByRole('button', { name: /Initial project,/ })) - 1);
    expect(within(row).getByTitle('3 modified files')).toHaveTextContent('3');
    expect(within(row).getByTitle('2 added files')).toHaveTextContent('2');
    expect(within(row).getByTitle('1 deleted files')).toHaveTextContent('1');
    expect(row).not.toHaveTextContent(/another worktree/);
    expect(within(screen.getByRole('region', { name: 'Worktrees' })).getByTitle('6 uncommitted files')).toBeVisible();
  });
  it('peeks at another worktree in the inspector without leaving this checkout', async () => {
    const data = snapshot();
    Object.assign(data.worktrees[1], { changes: 1, modified: 1 });
    const other = snapshot({ path: '/repo-feature', branch: 'feature', head: oldSHA, files: [{ path: 'peeked.ts', oldPath: '', index: ' ', worktree: 'M', untracked: false, conflict: false }] });
    api.Snapshot.mockImplementation(async (_project: string, worktree: string) => worktree === '/repo-feature' ? other : data);
    await open();
    const row = screen.getByRole('button', { name: /Worktree changes on feature, 1 file, worktree/ });
    await fireEvent.click(row);
    await waitFor(() => expect(api.Snapshot).toHaveBeenCalledWith(project, '/repo-feature', '', 1));
    const heading = await screen.findByRole('group', { name: 'Worktree feature' });
    expect(heading).toHaveTextContent('Worktree · feature');
    expect(row).toHaveAttribute('aria-pressed', 'true');
    // The history is still this checkout's.
    expect(screen.getByRole('button', { name: /Add project workspace,/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /^Working changes, 2 files/ })).not.toHaveAttribute('aria-pressed', 'true');
    const inspector = screen.getByRole('complementary');
    await waitFor(() => expect(within(inspector).getByText(/peeked\.ts/)).toBeVisible());
    expect(within(inspector).queryByText(/new\.ts/)).toBeNull();
    // Another process changed which file is dirty while the count stayed at one.
    const updated = {...other, files: [{...other.files[0], path: 'replacement.ts'}]};
    api.Snapshot.mockImplementation(async (_project: string, worktree: string) =>
      worktree === '/repo-feature' ? updated : structuredClone(data));
    await refreshRepository();
    const unstaged = within(inspector).getByRole('region', { name: 'Unstaged files' });
    expect(await within(unstaged).findByRole('button', {name: 'Inspect unstaged replacement.ts'})).toBeVisible();
    expect(within(inspector).queryByText(/peeked\.ts/)).toBeNull();
    // Back to this checkout's own changes.
    await fireEvent.click(within(heading).getByRole('button', { name: "Back to this checkout's changes" }));
    await waitFor(() => expect(within(screen.getByRole('complementary')).getByText(/new\.ts/)).toBeVisible());
    // "Open" switches the whole view.
    await fireEvent.click(row);
    await fireEvent.click(within(await screen.findByRole('group', { name: 'Worktree feature' })).getByRole('button', { name: 'Open' }));
    await waitFor(() => expect(api.Snapshot).toHaveBeenCalledWith(project, '/repo-feature', '', 200));
  });
  it('draws no row for a clean, blocked or active worktree', async () => {
    const data = snapshot();
    data.worktrees[0].changes = 2;                       // active: its files are the In progress row
    data.worktrees[1].changes = 4; data.worktrees[1].blocked = true;
    api.Snapshot.mockResolvedValue(data);
    await open();
    expect(document.querySelector('[data-worktree-changes]')).toBeNull();
  });
  it('shows named refs and expands extra branch and tag badges without a reference popover', async () => {
    const data = snapshot();
    data.refs = [
      {name:'origin/HEAD',fullName:'refs/remotes/origin/HEAD',sha:newSHA,remote:true,current:false},
      {name:'origin/main',fullName:'refs/remotes/origin/main',sha:newSHA,remote:true,current:false},
      {name:'live',fullName:'refs/heads/live',sha:newSHA,remote:false,current:false},
    ];
    data.commits[0].refs = ['tag: v1.5.0'];
    api.Snapshot.mockResolvedValue(data);
    await open();
    const row = screen.getByRole('button', {name:/Add project workspace,/});
    const refs = row.closest('.history-entry')!.querySelector('.commit-refs')!;
    expect(refs).not.toHaveTextContent('HEAD');
    expect(refs.querySelector('.extra-refs')).toHaveTextContent('+2');
    expect(refs.querySelector('.expanded-refs .ref-name')).toHaveTextContent('main');
    expect(refs.querySelector('.expanded-refs .ref-scope')).toHaveTextContent('origin');
    expect(refs.querySelector('.expanded-refs')).toHaveTextContent('v1.5.0');
    await fireEvent.mouseEnter(refs);
    expect(screen.queryByText('Branches and tags')).toBeNull();
    const remote = refs.querySelector('[data-branch-ref="refs/remotes/origin/main"]')!;
    await fireEvent.contextMenu(remote);
    expect(screen.getByRole('menuitem',{name:'Delete remote branch…'})).toBeInTheDocument();
  });

  it('jumps to a branch tip without filtering and offers Solo through its actions button', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button',{name:'origin/main'}));
    await waitFor(()=>expect(screen.getByRole('button',{name:/Initial project,/})).toHaveAttribute('aria-pressed','true'));
    expect(screen.getByRole('button',{name:/Add project workspace,/})).toBeInTheDocument();
    expect(screen.queryByRole('button',{name:'Clear branch filter'})).toBeNull();
    expect(api.Snapshot).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole('button',{name:'Actions for branch origin/main'}));
    await fireEvent.click(screen.getByRole('menuitem',{name:'Solo branch'}));
    await waitFor(()=>expect(api.Snapshot).toHaveBeenLastCalledWith(project,'','refs/remotes/origin/main',200));
  });
  it('shows upstream counts and leaves other branches usable while deletion is pending', async () => {
    const data=snapshot();data.refs[0]={...data.refs[0],upstream:'origin/main',ahead:3,behind:35};
    data.remotes=[{name:'origin',host:'github.com',owner:'acme',repo:'acme/repo',avatarUrl:''}];
    api.Snapshot.mockResolvedValue(data);
    let resolve!: (value:{path:string})=>void;
    api.BranchAction.mockReturnValue(new Promise(r=>resolve=r));
    await open();
    expect(screen.getByLabelText('3 commits ahead, 35 commits behind upstream')).toHaveTextContent('↑3↓35');
    await fireEvent.click(screen.getByRole('button',{name:'Actions for branch origin/main'}));
    await fireEvent.click(screen.getByRole('menuitem',{name:'Delete remote branch…'}));
    confirm.accept();
    await waitFor(()=>expect(screen.getByRole('button',{name:'origin/main'})).toHaveAttribute('aria-busy','true'));
    expect(screen.getByRole('button',{name:'main'})).toBeEnabled();
    await fireEvent.click(screen.getByRole('button',{name:'main'}));
    await waitFor(()=>expect(screen.getByRole('button',{name:/Add project workspace,/})).toHaveAttribute('aria-pressed','true'));
    resolve({path:'/repo'});
    await waitFor(()=>expect(screen.getByRole('button',{name:'origin/main'})).not.toHaveAttribute('aria-busy'));
  });
  it('queues a confirmed second deletion and updates an open branch menu as deletions finish', async () => {
    const data = snapshot();
    const remote = data.refs[1];
    data.refs.push({...remote, name:'origin/topic', fullName:'refs/remotes/origin/topic'});
    data.remotes = [{name:'origin',host:'github.com',owner:'acme',repo:'acme/repo',avatarUrl:''}];
    api.Snapshot.mockResolvedValue(data);
    let first!: (result: {path: string}) => void, second!: (result: {path: string}) => void;
    api.BranchAction.mockReturnValueOnce(new Promise(resolve => { first = resolve; }))
      .mockReturnValueOnce(new Promise(resolve => { second = resolve; }));
    await open();
    async function confirmDelete(name: string) {
      await fireEvent.click(screen.getByRole('button', {name:`Actions for branch ${name}`}));
      await fireEvent.click(screen.getByRole('menuitem', {name:'Delete remote branch…'}));
      expect(confirm.request?.subject).toBe(name);
      confirm.accept();
    }
    await confirmDelete('origin/main');
    await confirmDelete('origin/topic');
    expect(await screen.findByText('1 branch deletion queued')).toBeVisible();
    expect(api.BranchAction).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', {name:'origin/topic'})).toHaveAttribute('aria-busy','true');
    await fireEvent.click(screen.getByRole('button', {name:'Actions for branch main'}));
    const push = screen.getByRole('menuitem', {name:'Push branch'});
    expect(push).toBeDisabled();
    first({path:'/repo'});
    await waitFor(() => expect(api.BranchAction).toHaveBeenLastCalledWith(project, '', expect.objectContaining({source:'refs/remotes/origin/topic',sourceSHA:oldSHA})));
    expect(push).toBeDisabled();
    second({path:'/repo'});
    await waitFor(() => expect(push).toBeEnabled());
    expect(screen.getByRole('menuitem', {name:'Delete branch…'})).toBeDisabled();
  });
  it('offers a confirmed force retry in the unmerged-worktree error banner', async () => {
    const data = snapshot();
    data.refs.push({name:'feature',fullName:'refs/heads/feature',sha:oldSHA,current:false,remote:false});
    api.Snapshot.mockResolvedValue(data);
    api.BranchAction.mockRejectedValueOnce(new Error('branch is not fully merged; remove only the worktree to keep its branch'));
    render(ConfirmDialog);
    await open();
    await fireEvent.click(screen.getByRole('button', {name:'Actions for worktree /repo-feature'}));
    await fireEvent.click(await screen.findByRole('menuitem', {name:'Remove worktree and branch…'}));
    await fireEvent.click(within(await screen.findByRole('dialog', {name:'Remove worktree and branch?'})).getByRole('button', {name:'Remove worktree and branch'}));
    await fireEvent.click(await screen.findByRole('button', {name:'Force remove…'}));
    const dialog = await screen.findByRole('dialog', {name:'Remove unmerged worktree and branch?'});
    expect(within(dialog).getByText(/may lose commits/)).toBeVisible();
    expect(within(dialog).getByRole('button', {name:'Remove worktree only'})).toBeEnabled();
    expect(api.BranchAction).toHaveBeenCalledTimes(1);
    await fireEvent.click(within(dialog).getByRole('button', {name:'Force remove'}));
    await waitFor(() => expect(api.BranchAction).toHaveBeenLastCalledWith(project, '', {
      action:'remove-worktree-branch',source:'refs/heads/feature',sourceSHA:oldSHA,target:'/repo-feature',targetSHA:'',forceDeleteBranch:true,
    }));
    await waitFor(() => expect(screen.queryByRole('button', {name:'Force remove…'})).toBeNull());
  });
  it('offers branch-only recovery after a directory error unregisters the worktree', async () => {
    const data = snapshot();
    data.refs.push({name:'feature',fullName:'refs/heads/feature',sha:oldSHA,current:false,remote:false});
    api.Snapshot.mockImplementation(async () => data);
    api.BranchAction.mockImplementationOnce(async () => {
      data.worktrees = [data.worktrees[0]];
      throw new Error("git worktree: exit status 255: failed to delete '/repo-feature': Directory not empty");
    });
    render(ConfirmDialog);
    await open();
    await fireEvent.click(screen.getByRole('button', {name:'Actions for worktree /repo-feature'}));
    await fireEvent.click(await screen.findByRole('menuitem', {name:'Remove worktree and branch…'}));
    confirm.accept();
    await fireEvent.click(await screen.findByRole('button', {name:'Delete remaining branch…'}));
    const dialog = await screen.findByRole('dialog', {name:'Force delete local branch?'});
    expect(within(dialog).getByText(/worktree is no longer registered/)).toBeVisible();
    expect(api.BranchAction).toHaveBeenCalledTimes(1);
    await fireEvent.click(within(dialog).getByRole('button', {name:'Force delete branch'}));
    await waitFor(() => expect(api.BranchAction).toHaveBeenLastCalledWith(project, '', {
      action:'delete-branch',source:'refs/heads/feature',sourceSHA:oldSHA,target:'',targetSHA:'',forceDeleteBranch:true,
    }));
  });
  it.each([false, true])('starts a session in the selected checkout (sandboxed project: %s)', async sandboxed => {
    const info = { name: project, path: '/repo', sandboxed } as ProjectInfo;
    const projects = store.projects;
    store.projects = [info];
    try {
      const launch = vi.spyOn(store, 'openManual').mockResolvedValue(undefined);
      await open();
      await fireEvent.click(screen.getByRole('button', {name:'Actions for worktree /repo-feature'}));
      await fireEvent.click(await screen.findByRole('menuitem', {name:'Start session here…'}));
      expect(nav.overlay).toBe('newsession');
      render(NewSession);
      const form = within(screen.getByRole('dialog', {name:'New session'}));
      expect(form.getByText('/repo-feature')).toBeVisible();
      expect(form.getByLabelText('Project')).toBeDisabled();
      expect(form.queryByLabelText('Branch')).toBeNull();
      if (sandboxed) {
        expect(form.getByRole('option', {name:'Coding agent'})).toBeDisabled();
      } else {
        await fireEvent.input(form.getByRole('textbox', {name:/What should/}), {target:{value:'Review my local changes'}});
      }
      await fireEvent.click(form.getByRole('button', {name:'Start'}));
      expect(launch).toHaveBeenCalledWith(expect.objectContaining({
        project, location:'checkout', path:'/repo-feature', branch:'', existing:undefined,
        agent:!sandboxed, prompt:sandboxed ? undefined : 'Review my local changes',
      }));
    } finally {
      nav.closeOverlay();
      store.projects = projects;
    }
  });
  it('opens removal dialogs from a protected branch and its worktree menu', async () => {
    const data = snapshot();
    data.worktrees[1].blocked = true;
    data.refs.push({name:'feature',fullName:'refs/heads/feature',sha:oldSHA,current:false,remote:false});
    api.Snapshot.mockResolvedValue(data);
    store.sessions = [{id:'managed-session',issue:'ENG-42',title:'Update dependency',worktree:'/repo-feature',branch:'feature'} as never];
    render(ConfirmDialog);
    await open();
    await fireEvent.contextMenu(screen.getByRole('button', {name:'feature'}));
    await fireEvent.click(await screen.findByRole('menuitem', {name:'Delete branch…'}));
    const dialog = await screen.findByRole('dialog', {name:'Remove worktree and branch?'});
    expect(within(dialog).getByText(/ENG-42 · Update dependency/)).toBeInTheDocument();
    expect(within(dialog).getByRole('button', {name:'Remove worktree'})).toBeEnabled();
    await fireEvent.click(within(dialog).getByRole('button', {name:'Cancel'}));
    await fireEvent.contextMenu(screen.getByRole('button', {name:'feature /repo-feature'}));
    expect(screen.queryByRole('menuitem', {name:'Start session here…'})).toBeNull();
    await fireEvent.click(await screen.findByRole('menuitem', {name:'Remove worktree and branch…'}));
    expect(await screen.findByRole('dialog', {name:'Remove worktree and branch?'})).toBeInTheDocument();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('scrolls each rail section to the active branch and checkout on open, and not again on refresh', async () => {
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const row = this.classList.contains('rail-row');
      return new DOMRect(0, row ? 400 : 0, 200, row ? 20 : 100);
    });
    await open();
    const box = (name: string) => screen.getByRole('region', { name }).querySelector<HTMLElement>('.section-content')!;
    expect(box('Local').scrollTop).toBe(360);
    expect(box('Remote').scrollTop).toBe(360);
    expect(box('Worktrees').scrollTop).toBe(360);
    expect(box('Stashes').scrollTop).toBe(0);
    box('Local').scrollTop = 0;
    await refreshRepository();
    await waitFor(() => expect(api.Snapshot.mock.calls.length).toBeGreaterThan(1));
    expect(box('Local').scrollTop).toBe(0);
  });

  it('reveals the clicked graph branch in Local, including inside collapsed folders', async () => {
    const branch = { name: 'feat/api/login', fullName: 'refs/heads/feat/api/login', sha: newSHA, remote: false, current: false };
    const base = snapshot();
    base.refs.push(branch);
    api.Snapshot.mockResolvedValue(base);
    await open();
    const local = screen.getByRole('region', { name: 'Local' });
    const box = local.querySelector<HTMLElement>('.section-content')!;
    await fireEvent.click(within(local).getByRole('button', { name: 'Local branch folder feat/api' }));
    await fireEvent.click(within(local).getByRole('button', { name: 'Local branch folder feat' }));
    await fireEvent.click(within(local).getByRole('button', { name: 'Local' }));
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      if (this.classList.contains('branch-leaf') && this.dataset.branchRef === branch.fullName) return new DOMRect(0, 400, 200, 20);
      return new DOMRect(0, 0, 200, 100);
    });

    const commit = screen.getByRole('button', { name: /Add project workspace,/ });
    const badge = commit.closest('.history-entry')!.querySelector(`[data-branch-ref="${branch.fullName}"] .ref-name`)!;
    await fireEvent.click(badge);
    expect(commit).toHaveAttribute('aria-pressed', 'true');
    expect(within(local).getByRole('button', { name: branch.name })).toHaveAttribute('aria-pressed', 'true');
    expect(box.scrollTop).toBe(360);
    expect(screen.getByRole('region', { name: 'Remote' }).querySelector('.section-content')!.scrollTop).toBe(0);
    expect(api.BranchAction).not.toHaveBeenCalled();
  });

  it('resizes section pairs by keyboard and pointer, preserves other sections, and restores saved sizes', async () => {
    await open();
    const names = ['Local', 'Remote', 'Worktrees', 'Stashes'];
    for (const name of names) {
      const section = screen.getByRole('region', { name });
      vi.spyOn(section, 'getBoundingClientRect').mockReturnValue({ height: 160 } as DOMRect);
    }
    const local = screen.getByRole('separator', { name: 'Resize Local section' });
    await fireEvent.keyDown(local, { key: 'ArrowDown' });
    expect(JSON.parse(localStorage.getItem('lola.git.section-heights')!)).toEqual([170, 150, 160, 160]);
    const remote = screen.getByRole('separator', { name: 'Resize Remote section' });
    await fireEvent.pointerDown(remote, { button: 0, clientY: 100 });
    await fireEvent.pointerMove(window, { clientY: 150 });
    await fireEvent.pointerUp(window);
    expect(JSON.parse(localStorage.getItem('lola.git.section-heights')!)).toEqual([160, 210, 110, 160]);
    await fireEvent.keyDown(local, { key: 'Home' });
    expect(JSON.parse(localStorage.getItem('lola.git.section-heights')!)).toEqual([62, 258, 160, 160]);
    cleanup();
    await open();
    expect(screen.getByRole('separator', { name: 'Resize Local section' })).toHaveAttribute('aria-valuenow', '19');
    for (const name of names) expect(screen.getByRole('region', { name })).toBeVisible();
    await fireEvent.doubleClick(screen.getByRole('separator', { name: 'Resize Local section' }));
    expect(JSON.parse(localStorage.getItem('lola.git.section-heights')!)).toEqual([1, 1, 1, 1]);
  });
  it('keeps section headers available when collapsed and preserves their content on reopen', async () => {
    await open();
    const region = screen.getByRole('region', { name: 'Remote' });
    const heading = within(region).getByRole('button', { name: /^Remote/ });
    await fireEvent.click(heading);
    expect(heading).toHaveAttribute('aria-expanded', 'false');
    expect(screen.getByRole('separator', { name: 'Resize Remote section' })).toBeDisabled();
    expect(within(region).queryByRole('button', { name: 'origin/main' })).toBeNull();
    expect(screen.getByRole('region', { name: 'Stashes' })).toBeVisible();
    cleanup();
    await open();
    const restored = screen.getByRole('region', {name:'Remote'});
    expect(within(restored).getByRole('button', {name:'Remote'})).toHaveAttribute('aria-expanded', 'false');
    await fireEvent.click(within(restored).getByRole('button', {name:'Remote'}));
    expect(within(restored).getByRole('button', { name: 'origin/main' })).toBeVisible();
  });
  it('filters each section independently and restores regex and search filters for the project', async () => {
    const refs = [...snapshot().refs, ...['feature/one','fix/two'].map(name => ({name,fullName:`refs/heads/${name}`,sha:oldSHA,remote:false,current:false}))];
    api.Snapshot.mockResolvedValue(snapshot({refs}));
    await open();
    const local = screen.getByRole('region', {name:'Local'});
    await fireEvent.click(screen.getByRole('button', {name:'Filter Local'}));
    expect(within(local).getByRole('button', {name:'Local'})).toHaveAttribute('aria-expanded', 'true');
    await fireEvent.click(screen.getByRole('button', {name:'Add regular expression'}));
    await fireEvent.input(screen.getByLabelText('Regular expression 1'), {target:{value:'^feature/'}});
    expect(within(local).queryByRole('button', {name:'main'})).toBeNull();
    expect(within(local).getByRole('button', {name:'feature/one'})).toBeVisible();
    expect(within(screen.getByRole('region', {name:'Remote'})).getByRole('button', {name:'origin/main'})).toBeVisible();
    await fireEvent.click(screen.getByRole('button', {name:'Add regular expression'}));
    await fireEvent.input(screen.getByLabelText('Regular expression 2'), {target:{value:'^fix/'}});
    expect(within(local).getByRole('button', {name:'fix/two'})).toBeVisible();
    await fireEvent.input(screen.getByLabelText('Name contains'), {target:{value:'one'}});
    expect(within(local).queryByRole('button', {name:'fix/two'})).toBeNull();
    await fireEvent.input(screen.getByLabelText('Regular expression 2'), {target:{value:'['}});
    expect(within(screen.getByRole('dialog', {name:'Filter Local'})).getByRole('status')).toHaveTextContent('Invalid regular expression');
    await fireEvent.input(screen.getByLabelText('Regular expression 2'), {target:{value:'^fix/'}});
    await fireEvent.keyDown(window, {key:'Escape'});
    expect(screen.queryByRole('dialog', {name:'Filter Local'})).toBeNull();
    expect(screen.getByRole('button', {name:'Filter Local'})).toHaveFocus();
    cleanup();
    await open();
    expect(within(screen.getByRole('region', {name:'Local'})).queryByRole('button', {name:'main'})).toBeNull();
    await fireEvent.click(screen.getByRole('button', {name:'Filter Local'}));
    expect(screen.getByLabelText('Regular expression 1')).toHaveValue('^feature/');
    expect(screen.getByLabelText('Name contains')).toHaveValue('one');
    await fireEvent.click(screen.getByRole('button', {name:'Clear filters'}));
    expect(within(screen.getByRole('region', {name:'Local'})).getByRole('button', {name:'main'})).toBeVisible();
  });
  it('filters remote tracking, worktree checkout status and stash branches', async () => {
    api.Stashes.mockResolvedValue([
      {sha:newSHA,selector:'stash@{0}',subject:'On main: current work',date:''},
      {sha:oldSHA,selector:'stash@{1}',subject:'On feature: other work',date:''},
    ]);
    await open();
    await fireEvent.click(screen.getByRole('button', {name:'Filter Remote'}));
    await fireEvent.change(screen.getByLabelText('Tracking status'), {target:{value:'untracked'}});
    expect(within(screen.getByRole('region', {name:'Remote'})).queryByRole('button', {name:'origin/main'})).toBeNull();
    await fireEvent.click(screen.getByRole('button', {name:'Close filters'}));
    await fireEvent.click(screen.getByRole('button', {name:'Filter Worktrees'}));
    await fireEvent.change(screen.getByLabelText('Checkout status'), {target:{value:'other'}});
    expect(within(screen.getByRole('region', {name:'Worktrees'})).queryByRole('button', {name:'Main checkout main'})).toBeNull();
    expect(within(screen.getByRole('region', {name:'Worktrees'})).getByRole('button', {name:'feature /repo-feature'})).toBeVisible();
    await fireEvent.click(screen.getByRole('button', {name:'Close filters'}));
    await fireEvent.click(screen.getByRole('button', {name:'Filter Stashes'}));
    await fireEvent.change(screen.getByLabelText('Original branch'), {target:{value:'current'}});
    const stashes = screen.getByRole('region', {name:'Stashes'});
    expect(within(stashes).queryByRole('button', {name:/other work/})).toBeNull();
    expect(within(stashes).getByRole('button', {name:/current work/})).toBeVisible();
  });
  it('fetches only the chosen remote without collapsing its row or refreshing during the operation', async () => {
    api.Snapshot.mockResolvedValue(snapshot({remotes:['origin','upstream'].map(name=>({name,host:'github.com',owner:'acme',repo:'acme/repo',avatarUrl:''}))}));
    let finish!:(value:{path:string})=>void;
    api.BranchAction.mockReturnValueOnce(new Promise(resolve=>finish=resolve));
    await open();
    const toolbar=screen.getByRole('group',{name:'Repository actions'});
    expect(within(toolbar).queryByRole('button',{name:'Fetch'})).toBeNull();
    expect(within(toolbar).queryByRole('button',{name:'Refresh repository'})).toBeNull();
    const fetch=screen.getByRole('button',{name:'Fetch upstream'}),origin=screen.getByRole('button',{name:'Fetch origin'});
    await fireEvent.click(fetch);
    expect(fetch.closest('details')).toHaveAttribute('open');
    expect(api.BranchAction).toHaveBeenCalledWith(project,'',{action:'fetch',source:'upstream',target:'',sourceSHA:'',targetSHA:''});
    expect(fetch).toHaveAttribute('aria-busy','true');expect(origin).toBeDisabled();expect(origin).not.toHaveAttribute('aria-busy');
    const calls=api.Snapshot.mock.calls.length;
    await fireEvent.focus(window);expect(api.Snapshot).toHaveBeenCalledTimes(calls);
    finish({path:'/repo'});await waitFor(()=>expect(fetch).toBeEnabled());
    expect(origin).toBeEnabled();expect(api.Fetch).not.toHaveBeenCalled();
  });
  it('rereads local state on window focus without losing commit selection',async()=>{
    await open();
    const row=screen.getByRole('button',{name:/Add project workspace,/});await fireEvent.click(row);
    const main=screen.getByRole('button',{name:'Main checkout main'});
    expect(main).toHaveTextContent('main');expect(main).not.toHaveTextContent('Main checkout');expect(main.querySelector('.lucide-house')).not.toBeNull();
    api.Snapshot.mockResolvedValue(snapshot({files:[]}));
    await fireEvent.focus(window);
    await waitFor(()=>expect(screen.queryByRole('button',{name:/Working changes,/})).toBeNull());
    expect(screen.getByRole('button',{name:/Add project workspace,/})).toHaveAttribute('aria-pressed','true');
    expect(api.Fetch).not.toHaveBeenCalled();
  });

  it('shows aligned loading placeholders without false empty states, then retains content during refresh',async()=>{
    let resolve!:(value:ReturnType<typeof snapshot>)=>void;api.Snapshot.mockReturnValueOnce(new Promise(r=>resolve=r));
    const {container}=render(ProjectGit,{project});await waitFor(()=>expect(container.querySelector('.history-skeleton')).not.toBeNull());
    expect(screen.queryByText('No saved stashes')).toBeNull();expect(screen.queryByText('No unstaged changes.')).toBeNull();expect(screen.queryByText('Stage files to include in your commit.')).toBeNull();
    expect(screen.getByRole('navigation',{name:'Repository navigation'})).toHaveAttribute('aria-busy','true');expect(screen.getByLabelText('Commit subject')).toBeDisabled();
    resolve(snapshot());await screen.findByRole('button',{name:/Add project workspace,/});expect(container.querySelector('.history-skeleton')).toBeNull();expect(container.querySelector('.files-skeleton')).toBeNull();
    let refresh!:(value:ReturnType<typeof snapshot>)=>void;api.Snapshot.mockReturnValueOnce(new Promise(r=>refresh=r));
    await refreshRepository();
    expect(container.querySelector('.history-skeleton')).toBeNull();expect(screen.getByRole('button',{name:/Add project workspace,/})).toBeInTheDocument();refresh(snapshot());
  });
  it('resizes both sidebars with the keyboard and remembers independent widths',async()=>{
    await open();
    const rail=screen.getByRole('separator',{name:'Resize repository sidebar'}),inspector=screen.getByRole('separator',{name:'Resize changes sidebar'});
    const left=Number(rail.getAttribute('aria-valuenow')),right=Number(inspector.getAttribute('aria-valuenow'));
    await fireEvent.keyDown(rail,{key:'ArrowRight'});await fireEvent.keyDown(inspector,{key:'ArrowLeft'});
    expect(rail).toHaveAttribute('aria-valuenow',String(left+10));expect(inspector).toHaveAttribute('aria-valuenow',String(right+10));
    expect(JSON.parse(localStorage.getItem('lola.git.sidebar-widths')!)).toEqual({rail:left+10,inspector:right+10});
    await fireEvent.doubleClick(rail);expect(rail).toHaveAttribute('aria-valuenow','260');
    await fireEvent.keyDown(inspector,{key:'Home'});expect(inspector).toHaveAttribute('aria-valuenow','240');
  });
  it('connects the working node to HEAD and removes the connector during search',async()=>{
    await open();
    expect(document.querySelector('[data-commit="working"] .working-edge')).toBeInTheDocument();
    expect(document.querySelector(`[data-commit="${newSHA}"] .working-edge`)).toBeInTheDocument();
    expect(document.querySelector(`[data-commit="${oldSHA}"] .working-edge`)).toBeNull();
    await fireEvent.keyDown(window,{key:'f',metaKey:true});await fireEvent.input(screen.getByRole('textbox',{name:'Search loaded commits'}),{target:{value:'Initial'}});
    expect(document.querySelector('.working-edge')).toBeNull();
  });
  it('stages selected files through their context menu without opening an unrelated diff',async()=>{
    await open();const file=screen.getByRole('button',{name:'Inspect unstaged new.ts'});
    await fireEvent.contextMenu(file);await fireEvent.click(await screen.findByRole('menuitem',{name:'Stage file'}));
    await waitFor(()=>expect(api.Stage).toHaveBeenCalledWith(project,'',['new.ts']));
  });
  it('opens publish from Push for a local-only branch without pushing prematurely', async () => {
    api.Snapshot.mockResolvedValue(snapshot({upstream:'',remotes:[{name:'origin',host:'',owner:'',repo:'',avatarUrl:''}]}));
    await open(); await fireEvent.click(screen.getByRole('button',{name:'Push'}));
    expect(await screen.findByRole('form',{name:'Publish branch'})).toBeInTheDocument();
    expect(screen.getByLabelText('Remote branch')).toHaveValue('main');
    expect(api.Push).not.toHaveBeenCalled();expect(api.BranchAction).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button',{name:'Cancel'}));
    expect(screen.queryByRole('form',{name:'Publish branch'})).toBeNull();
  });
  it('compares a commit to the working copy through an explicit context action', async () => {
    await open(); await fireEvent.contextMenu(screen.getByRole('button',{name:/Initial project,/}));
    await fireEvent.click(await screen.findByRole('menuitem',{name:'Compare against working changes'}));
    await waitFor(()=>expect(api.Diff).toHaveBeenCalledWith(project,'',oldSHA,'','working',''));
    expect(await screen.findByRole('heading',{name:'Compare working changes'})).toBeInTheDocument();
    expect(await screen.findByRole('region',{name:'Diff for src/app.ts'})).toBeInTheDocument();
  });
  it('opens worktree creation from a branch menu without a mutation', async () => {
    await open();await fireEvent.contextMenu(screen.getByRole('button',{name:'main'}));
    await fireEvent.click(await screen.findByRole('menuitem',{name:'Create worktree…'}));
    expect(await screen.findByRole('dialog',{name:'Create worktree'})).toBeInTheDocument();expect(api.CreateWorktree).not.toHaveBeenCalled();
  });
  it('compares modifier-selected commits, swaps direction, and renders a text diff', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', { name: /Initial project,/ }));
    await fireEvent.click(screen.getByRole('button', { name: /Add project workspace,/ }), { metaKey: true });
    await waitFor(() => expect(api.Diff).toHaveBeenCalledWith(project, '', oldSHA, newSHA, 'commit', ''));
    expect(await screen.findByRole('heading', { name: 'Compare commits' })).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Diff for src/app.ts' })).toBeNull();
    await fireEvent.click(await screen.findByRole('button', {name:'View changes'}));
    expect(await screen.findByRole('region', { name: 'Diff for src/app.ts' })).toHaveTextContent('new text');
    await fireEvent.click(screen.getByRole('button', { name: 'Swap comparison direction' }));
    await waitFor(() => expect(api.Diff).toHaveBeenCalledWith(project, '', newSHA, oldSHA, 'commit', ''));
    await fireEvent.click(screen.getByRole('button', { name: 'Close diff' }));
    expect(screen.queryByRole('region', { name:'Selected changes' })).toBeNull();
    expect(screen.getByRole('heading', {name:'Compare commits'})).toBeInTheDocument();
  });
  it('stages literal filenames and retains the commit draft on signing failure', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', { name: 'Stage new.ts' }));
    await waitFor(() => expect(api.Stage).toHaveBeenCalledWith(project, '', ['new.ts']));
    await waitFor(() => expect(screen.getByLabelText('Commit subject')).toBeEnabled());
    await fireEvent.input(screen.getByLabelText('Commit subject'), { target: { value: 'feat: project workspace' } });
    api.Commit.mockRejectedValue(new Error('SSH signing failed'));
    await fireEvent.click(screen.getByRole('button', { name: 'Commit 1 file' }));
    await screen.findByRole('alert');
    expect(screen.getByLabelText('Commit subject')).toHaveValue('feat: project workspace');
    expect(api.Commit).toHaveBeenCalledExactlyOnceWith(project, '', 'feat: project workspace');
    expect(screen.getByRole('button', {name:'SSH signing enabled'})).toBeInTheDocument();
  });
  it('browses refs without checking them out and routes a configured linked checkout correctly', async () => {
    api.Snapshot.mockResolvedValue(snapshot({ path: '/repo-feature', branch: 'feature' }));
    await open();
    await fireEvent.click(screen.getByRole('button', { name: 'origin/main' }));
    await waitFor(() => expect(screen.getByRole('button', {name:/Initial project,/})).toHaveAttribute('aria-pressed','true'));
    await fireEvent.click(screen.getByRole('button', { name: /Main checkout main/ }));
    await waitFor(() => expect(api.Snapshot).toHaveBeenLastCalledWith(project, '/repo', '', 200));
    await fireEvent.click(screen.getByRole('button', { name: 'feature /repo-feature' }));
    await waitFor(() => expect(api.Snapshot).toHaveBeenLastCalledWith(project, '', '', 200));
  });
  it('does not draw graph connections through filtered history and exposes keyboard navigation', async () => {
    await open();
    const first = screen.getByRole('button', { name: /Add project workspace,/ }); first.focus();
    await fireEvent.keyDown(first, { key: 'ArrowDown' });
    expect(screen.getByRole('button', { name: /Initial project,/ })).toHaveFocus();
    await fireEvent.keyDown(window, { key: 'f', metaKey: true });
    await fireEvent.input(screen.getByRole('textbox', { name: 'Search loaded commits' }), { target: { value: 'Initial' } });
    const history = screen.getByRole('group', { name: /Commits;/ });
    expect(within(history).queryByRole('button', { name: /Add project workspace,/ })).not.toBeInTheDocument();
    expect(history.querySelectorAll('.commit-graph .ancestry-edge')).toHaveLength(0);
  });
  it('aligns real ref tips and checkouts with their commit and groups remote owners', async () => {
    api.Snapshot.mockResolvedValue(snapshot({ remotes: [{ name: 'origin', host: 'github.com', owner: 'acme', repo: 'acme/repo', avatarUrl: 'https://github.com/acme.png?size=40' }] }));
    api.Identities.mockResolvedValue({ authors: { [newSHA]: { login: 'martin', avatarUrl: 'https://avatars.githubusercontent.com/u/42?s=40' } } });
    await open();
    const first = screen.getByRole('button', { name: /Add project workspace,/ });
    const old = screen.getByRole('button', { name: /Initial project,/ });
    expect(first.closest('.history-entry')!.querySelector('.commit-refs')).toHaveTextContent('main');
    expect(old.closest('.history-entry')!.querySelector('.ref-name')).toHaveTextContent(/^main$/);
    expect(first.closest('.history-entry')!.querySelector('.ref-label .lucide-monitor')).toBeInTheDocument();
    expect(first.closest('.history-entry')!.querySelector('.checkout-marker')).toBeNull();
    await fireEvent.mouseEnter(first.querySelector('.commit-copy')!);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Checked out here');
    expect(screen.getByRole('tooltip').querySelector('.git-tip-checkout')).toHaveAttribute('aria-label', 'Active checkout: /repo');
    await fireEvent.keyDown(window, {key: 'Escape'});
    expect(within(screen.getByRole('navigation', { name: 'Repository navigation' })).getByText('acme')).toBeInTheDocument();
    await waitFor(() => expect(first.querySelector('img')).toHaveAttribute('src', 'https://avatars.githubusercontent.com/u/42?s=40'));
    await fireEvent.error(first.querySelector('img')!);
    expect(first.querySelector('img')).toBeNull();
    expect(first.querySelector('.graph-avatar')).toHaveTextContent('M');
    await fireEvent.pointerEnter(first.closest('.history-entry')!);
    expect(old).toHaveClass('lane-traced');
    await fireEvent.click(old);
    const inspector = within(screen.getByRole('complementary', { name: 'Commit details' }));
    expect(inspector.getByRole('heading', { name: 'Initial project' })).toBeInTheDocument();
    expect(inspector.queryByText('In branch history')).not.toBeInTheDocument();
  });
  it('shows the author after hovering over a graph avatar', async () => {
    await open();
    const row = screen.getByRole('button', { name: /Add project workspace,/ });
    const avatar = row.querySelector('.graph-avatar')!;
    vi.spyOn(avatar, 'getBoundingClientRect').mockReturnValue(new DOMRect(200, 80, 18, 18));
    await fireEvent.mouseEnter(avatar);
    expect(screen.queryByRole('tooltip')).toBeNull();
    const tip = await screen.findByRole('tooltip');
    expect(tip).toHaveTextContent(/^Martin$/);
    expect(tip).toHaveClass('cv-tooltip-compact');
    expect(tip.style.left).toBe('224px');
    await fireEvent.mouseLeave(avatar);
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
  });
  it('does not pair a similarly suffixed remote branch with the local tip', async () => {
    const base = snapshot();
    base.refs.push({ name: 'origin/feature/main', fullName: 'refs/remotes/origin/feature/main', sha: newSHA, remote: true, current: false });
    base.remotes = [{ name: 'origin', host: 'github.com', owner: 'acme', repo: 'acme/repo', avatarUrl: '' }];
    api.Snapshot.mockResolvedValue(base);
    await open();
    const row = screen.getByRole('button', { name: /Add project workspace,/ });
    expect(row.closest('.history-entry')!.querySelector('.paired-remote')).toBeNull();
    expect(row.closest('.history-entry')!.querySelector('.extra-refs')).toHaveTextContent('+1');
    expect(row).toHaveAccessibleName(/Local branch: main.*Remote branch: origin\/feature\/main.*active checkout/);
  });
  it('collapses branch folders independently and preserves them through refresh and selection', async () => {
    const base = snapshot();
    base.refs.push(
      { name: 'feature/api/login', fullName: 'refs/heads/feature/api/login', sha: newSHA, remote: false, current: false },
      { name: 'origin/feature/api/login', fullName: 'refs/remotes/origin/feature/api/login', sha: newSHA, remote: true, current: false },
    );
    api.Snapshot.mockResolvedValue(base);
    await open();
    const local = screen.getByRole('button', { name: 'Local branch folder feature' });
    const remote = screen.getByRole('button', { name: 'Remote branch folder origin/feature' });
    expect(local).toHaveAttribute('aria-expanded', 'true');
    await fireEvent.click(local);
    expect(screen.queryByRole('button', { name: 'feature/api/login' })).toBeNull();
    expect(screen.getByRole('button', { name: 'origin/feature/api/login' })).toHaveTextContent('login');
    await fireEvent.click(remote);
    await refreshRepository();
    await waitFor(() => expect(api.Snapshot).toHaveBeenCalledTimes(2));
    expect(screen.getByRole('button', { name: 'Remote branch folder origin/feature' })).toHaveAttribute('aria-expanded', 'false');
    await fireEvent.click(screen.getByRole('button', { name: 'Local branch folder feature' }));
    await fireEvent.click(screen.getByRole('button', { name: 'feature/api/login' }));
    await waitFor(() => expect(screen.getByRole('button', {name:/Add project workspace,/})).toHaveAttribute('aria-pressed','true'));
    expect(screen.getByRole('button', { name: 'Remote branch folder origin/feature' })).toHaveAttribute('aria-expanded', 'false');
  });
  it('keeps a clear-filter action after removing the All branches navigation button', async () => {
    await open();
    expect(screen.queryByRole('button', { name: /All branches/ })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Actions for branch origin/main' }));
    await fireEvent.click(screen.getByRole('menuitem', {name:'Solo branch'}));
    await screen.findByRole('button', { name: 'Clear branch filter' });
    await waitFor(() => expect(api.Snapshot).toHaveBeenLastCalledWith(project, '', 'refs/remotes/origin/main', 200));
    await fireEvent.click(screen.getByRole('button', { name: 'Clear branch filter' }));
    await waitFor(() => expect(api.Snapshot).toHaveBeenLastCalledWith(project, '', '', 200));
  });
  it('shows empty and failed states and refuses commits during conflicts', async () => {
    api.Snapshot.mockResolvedValue(snapshot({ commits: [], files: [{ path: 'conflict.ts', oldPath: '', index: 'U', worktree: 'U', untracked: false, conflict: true }] }));
    render(ProjectGit, { project });
    await screen.findByText('No commits yet');
    await fireEvent.input(screen.getByLabelText('Commit subject'), { target: { value: 'Do not commit conflict' } });
    expect(screen.getByRole('button', { name: 'Commit staged changes' })).toBeDisabled();
    expect(screen.queryByText('Resolve conflicted files before committing.')).toBeNull();
    api.Snapshot.mockRejectedValue(new Error('Repository unavailable'));
    await refreshRepository();
    expect(await screen.findByRole('alert')).toHaveTextContent('Repository unavailable');
  });
  it('previews a conflicted file and stages a manual resolution', async () => {
    api.Snapshot.mockResolvedValue(snapshot({ files: [{ path: 'conflict.ts', oldPath: '', index: 'U', worktree: 'U', untracked: false, conflict: true }] }));
    api.ConflictDocument.mockResolvedValue({token:'snapshot',text:'prefix\n<<<<<<< Updated upstream\nfirst\n=======\nsecond\n>>>>>>> Stashed changes\nsuffix\n'});
    await open();
    const conflict = screen.getByRole('button', {name: 'Inspect conflicted conflict.ts'});
    await fireEvent.click(conflict);
    expect(await screen.findByRole('region',{name:'Current lines'})).toHaveTextContent('first');
    expect(screen.getByRole('button',{name:'Save & stage'})).toBeDisabled();
    await fireEvent.click(screen.getByRole('button',{name:'Use incoming'}));
    await fireEvent.click(screen.getByRole('button',{name:'Save & stage'}));
    await waitFor(() => expect(api.SaveConflict).toHaveBeenCalledWith(project,'','conflict.ts','snapshot','prefix\nsecond\nsuffix\n'));
    expect(api.Diff).not.toHaveBeenCalledWith(project,'','','','conflict','conflict.ts');
  });
  it('jumps between changes and scrolls the aligned full file through a bounded row window', async () => {
    const lines = Array.from({length:2000},(_,i) => 'package-'+i+'\n');
    const current = [...lines];
    current.splice(100,0,'first change\n');
    current.splice(1900,0,'second change\n');
    api.Snapshot.mockResolvedValue(snapshot({files:[{path:'lock.json',oldPath:'',index:'U',worktree:'U',untracked:false,conflict:true}]}));
    api.ConflictDocument.mockResolvedValue({token:'large',text:'prefix\n<<<<<<< current\n'+current.join('')+'=======\n'+lines.join('')+'>>>>>>> incoming\nsuffix\n'});
    await open();
    await fireEvent.click(screen.getByRole('button',{name:'Inspect conflicted lock.json'}));
    const left = await screen.findByRole('region',{name:'Current source scroll area'});
    const right = screen.getByRole('region',{name:'Incoming source scroll area'});
    expect(screen.getByText('Change 1 of 2 in file')).toBeVisible();
    expect(left).toHaveTextContent('first change');
    expect(left.querySelectorAll('code').length).toBeLessThan(30);
    await fireEvent.click(screen.getByRole('button',{name:'Next changed range'}));
    expect(left).toHaveTextContent('second change');
    expect(screen.getByText('Change 2 of 2 in file')).toBeVisible();
    right.scrollTop = 0;
    await fireEvent.scroll(right);
    await waitFor(() => expect(left.scrollTop).toBe(0));
    expect(left).toHaveTextContent('prefix');
    expect(right).toHaveTextContent('prefix');
  });
  it('combines individual lines across conflicts and stages the edited full result', async () => {
    api.Snapshot.mockResolvedValue(snapshot({files:[{path:'conflict.txt',oldPath:'',index:'U',worktree:'U',untracked:false,conflict:true}]}));
    api.ConflictDocument.mockResolvedValue({token:'two',text:'<<<<<<< A\nleft\n=======\nright\n>>>>>>> B\ncommon\n<<<<<<< A\nold\n=======\nnew\n>>>>>>> B\n'});
    await open();
    await fireEvent.click(screen.getByRole('button',{name:'Inspect conflicted conflict.txt'}));
    await fireEvent.click(await screen.findByRole('button',{name:'Add incoming line 4'}));
    await fireEvent.click(screen.getByRole('button',{name:'Add current line 2'}));
    expect(screen.getByRole('textbox',{name:'Conflict result'})).toHaveValue('right\nleft\n');
    expect(screen.getByRole('button',{name:'Save & stage'})).toBeDisabled();
    await fireEvent.click(screen.getByRole('button',{name:'Next changed range'}));
    await fireEvent.click(screen.getByRole('button',{name:'Use incoming'}));
    await fireEvent.click(screen.getByRole('button',{name:'Full result'}));
    const editor = screen.getByRole('textbox',{name:'Full merged result'});
    expect(editor).toHaveValue('right\nleft\ncommon\nnew\n');
    await fireEvent.input(editor,{target:{value:'hand-edited\n'}});
    await fireEvent.click(screen.getByRole('button',{name:'Save & stage'}));
    await waitFor(() => expect(api.SaveConflict).toHaveBeenCalledWith(project,'','conflict.txt','two','hand-edited\n'));
  });
  it('opens a sandboxed checkout conflict with reviewable AI choices before staging', async () => {
    api.Snapshot.mockResolvedValue(snapshot({files:[{path:'conflict.txt',oldPath:'',index:'U',worktree:'U',untracked:false,conflict:true}]}));
    api.ConflictDocument.mockResolvedValue({token:'sandbox',text:'<<<<<<< A\nold\n=======\nnew\n>>>>>>> B\n<<<<<<< A\nleft\n=======\nright\n>>>>>>> B\n'});
    api.SuggestConflictChoices.mockResolvedValue('{"0":"incoming","91":"current"}');
    await open();
    await fireEvent.click(screen.getByRole('button',{name:'AI resolve'}));
    await screen.findByText('AI suggested 1 change. Review before staging.');
    expect(screen.getByText('Change 2 of 2 in file')).toBeVisible();
    await fireEvent.click(screen.getByRole('button',{name:'Review suggestion'}));
    expect(screen.getByRole('textbox',{name:'Conflict result'})).toHaveValue('new\n');
    expect(within(screen.getByRole('region',{name:'Incoming lines'})).getByText('AI suggestion')).toBeVisible();
    await fireEvent.click(screen.getByRole('button',{name:'Go to unresolved'}));
    expect(screen.getByText('Change 2 of 2 in file')).toBeVisible();
    expect(screen.queryByText('AI suggestion')).toBeNull();
    await fireEvent.click(screen.getByRole('button',{name:'Use current'}));
    await fireEvent.click(screen.getByRole('button',{name:'Review suggestion'}));
    expect(screen.getByText('Change 1 of 2 in file')).toBeVisible();
    expect(api.SaveConflict).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button',{name:'Save & stage'}));
    await waitFor(() => expect(api.SaveConflict).toHaveBeenCalledWith(project,'','conflict.txt','sandbox','new\nleft\n'));
  });
  it('blocks staging invalid JSON and updates readiness as the result is edited', async () => {
    api.Snapshot.mockResolvedValue(snapshot({files:[{path:'data.json',oldPath:'',index:'U',worktree:'U',untracked:false,conflict:true}]}));
    api.ConflictDocument.mockResolvedValue({token:'json',text:'<<<<<<< A\n1\n=======\n2\n>>>>>>> B\n'});
    api.SuggestConflictChoices.mockResolvedValue(JSON.stringify({'0':{merged:'{"broken":}'}}));
    await open();
    await fireEvent.click(screen.getByRole('button',{name:'AI resolve'}));
    await screen.findByText('Invalid JSON');
    expect(screen.getByRole('button',{name:'Save & stage'})).toBeDisabled();
    expect(api.SaveConflict).not.toHaveBeenCalled();
    await fireEvent.input(screen.getByRole('textbox',{name:'Full merged result'}),{target:{value:'{"fixed":true}'}});
    expect(screen.getByRole('button',{name:'Save & stage'})).toBeEnabled();
    expect(screen.queryByText('Invalid JSON')).toBeNull();
  });
  it('resolves and stages multiple files from one click, including a combined AI edit', async () => {
    const files=['a.json','b.txt'].map(path=>({path,oldPath:'',index:'U',worktree:'U',untracked:false,conflict:true}));
    api.Snapshot.mockImplementation(async()=>snapshot({files:files.filter(f=>!api.SaveConflict.mock.calls.some(args=>args[2]===f.path))}));
    api.ConflictDocument.mockResolvedValue({token:'auto',text:'<<<<<<< A\n1\n=======\n2\n>>>>>>> B\n'});
    api.SuggestConflictChoices.mockResolvedValueOnce('incomplete reply').mockResolvedValueOnce(['My resolution:', '`'.repeat(4)+'JSON', JSON.stringify({'0':{merged:'[1,2]\n'}}), '`'.repeat(4), 'Done.'].join('\n')).mockResolvedValueOnce('{"0":"incoming"}');
    await open();
    await fireEvent.click(screen.getByRole('button',{name:'AI resolve'}));
    await waitFor(()=>expect(api.SaveConflict.mock.calls.map(args=>args.slice(2))).toEqual([
      ['a.json','auto','[1,2]\n'], ['b.txt','auto','2\n']
    ]));
  });
  it('keeps conflict counts, file totals and AI resolution together in the working row', async () => {
    const data=snapshot({operation:'merge'});
    data.files.push({path:'conflict.ts',oldPath:'',index:'U',worktree:'U',untracked:false,conflict:true});
    api.Snapshot.mockResolvedValue(data);
    await open();
    const row=screen.getByRole('button',{name:'Working changes, 3 files'});
    expect(row).toHaveTextContent('Merge · 1 conflicted file');
    expect(row).toHaveTextContent('3');
    const section=row.parentElement!;
    expect(section).toHaveClass('needs-attention');
    expect(within(section).getByRole('button',{name:'AI resolve'})).toBeEnabled();
    expect(screen.queryByText(/Resolve and stage conflicts, then use Continue/)).toBeNull();
    expect(screen.queryByText('Resolve conflicted files before committing.')).toBeNull();
    await fireEvent.click(within(section).getByRole('button',{name:'Conflict actions'}));
    expect(await screen.findByRole('menuitem',{name:'Continue merge'})).toBeDisabled();
    expect(screen.getByRole('menuitem',{name:'Abort merge…'})).toBeEnabled();
  });
  it('keeps Continue available for an operation with no remaining file changes', async () => {
    api.Snapshot.mockResolvedValue(snapshot({operation:'rebase',files:[]}));
    await open();
    expect(screen.getByRole('button',{name:'Working changes, 0 files'})).toHaveTextContent('Rebase in progress');
    expect(screen.getByRole('button',{name:'Continue'})).toBeEnabled();
    expect(screen.queryByRole('button',{name:'AI resolve'})).toBeNull();
  });
  it('prefills the merge message, restores its default, and completes with the edited text', async () => {
    api.Snapshot.mockResolvedValue(snapshot({operation:'merge',mergeMessage:"Merge branch 'live' into main"}));
    await open();
    expect(screen.getByLabelText('Commit subject')).toHaveValue("Merge branch 'live' into main");
    await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'Custom merge title'}});
    await fireEvent.input(screen.getByLabelText('Commit body'),{target:{value:'Custom description'}});
    await refreshRepository();
    expect(screen.getByLabelText('Commit subject')).toHaveValue('Custom merge title');
    await fireEvent.click(screen.getByRole('button',{name:'Reset merge message'}));
    expect(screen.getByLabelText('Commit subject')).toHaveValue("Merge branch 'live' into main");
    expect(screen.getByLabelText('Commit body')).toHaveValue('');
    await fireEvent.input(screen.getByLabelText('Commit subject'),{target:{value:'Merge live changes'}});
    await fireEvent.click(screen.getAllByRole('button',{name:'Complete merge'})[0]);
    await waitFor(()=>expect(api.BranchAction).toHaveBeenCalledWith(project,'',expect.objectContaining({action:'continue',source:'merge',message:'Merge live changes'})));
  });
  it('places working changes in history and identifies the checked-out local branch', async () => {
    await open();
    const history = screen.getByRole('group', { name: /Commits;/ });
    expect(within(history).getAllByRole('button').find(button => button.hasAttribute('data-commit'))).toHaveAccessibleName('Working changes, 2 files');
    expect(screen.getByRole('button', { name: 'main' })).toHaveAttribute('aria-current', 'true');
    expect(document.querySelector('.checkout-title')).toBeNull();
    expect(history.querySelector('.commit-refs button[title]')).toBeNull();
    expect(screen.queryByRole('textbox', { name: 'Search loaded commits' })).toBeNull();
    await fireEvent.keyDown(window, { key: 'f', ctrlKey: true });
    expect(await screen.findByRole('textbox', { name: 'Search loaded commits' })).toHaveFocus();
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('textbox', { name: 'Search loaded commits' })).toBeNull();
  });
  it('hides the working row after a clean repository refresh', async () => {
    await open();
    expect(screen.getByRole('button', { name: 'Working changes, 2 files' })).toBeInTheDocument();
    api.Snapshot.mockResolvedValue(snapshot({files: []}));
    await refreshRepository();
    await waitFor(() => expect(screen.queryByRole('button', {name: /Working changes,/})).toBeNull());
    expect(screen.getByRole('button', {name: /Add project workspace,/})).toBeInTheDocument();
  });
  it.each(['src/app.ts', 'new.ts'])('closes the unstaged diff for %s after discarding all unstaged changes', async path => {
    const before = snapshot();
    before.files[0].worktree = 'M';
    api.Snapshot.mockResolvedValue(before);
    api.PrepareDiscard.mockResolvedValue({ token: 'reviewed', tracked: ['src/app.ts'], untracked: ['new.ts'] });
    api.DiscardUnstaged.mockImplementation(async () => {
      api.Snapshot.mockResolvedValue({ ...before, files: [{ ...before.files[0], worktree: ' ' }] });
    });
    await open();
    await fireEvent.click(screen.getByRole('button', { name: `Inspect unstaged ${path}` }));
    await fireEvent.click(screen.getByRole('button', { name: 'Discard all unstaged changes' }));
    await waitFor(() => expect(confirm.request?.title).toBe('Discard unstaged changes?'));
    expect(screen.getByRole('region', { name: 'Selected changes' })).toBeVisible();
    confirm.accept();
    await waitFor(() => expect(screen.queryByRole('region', { name: 'Selected changes' })).toBeNull());
    expect(screen.getByRole('button', { name: 'Inspect staged src/app.ts' })).toBeVisible();
  });
  it('persists column visibility and supports keyboard resizing without selecting a commit', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', { name: 'Configure history columns' }));
    await fireEvent.click(screen.getByRole('menuitemcheckbox', { name: 'Author' }));
    expect(document.querySelector('.commit-row .commit-author')).toBeNull();
    const divider = screen.getByRole('separator', { name: 'Resize Branches / checkouts column' });
    await fireEvent.keyDown(divider, { key: 'ArrowRight' });
    expect(divider).toHaveAttribute('aria-valuenow', '190');
    expect(JSON.parse(localStorage.getItem('lola.git.columns')!)).toEqual({ hidden: ['author'], widths: { refs: 190 } });
    cleanup(); await open();
    expect(document.querySelector('.commit-row .commit-author')).toBeNull();
    expect(screen.getByRole('separator', { name: 'Resize Branches / checkouts column' })).toHaveAttribute('aria-valuenow', '190');
  });
  it('opens branch creation from the toolbar and a commit without creating until submitted', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', {name:'Branch'}));
    expect(await screen.findByRole('dialog', {name:'New branch'})).toBeInTheDocument();
    expect(screen.getByRole('checkbox', {name:'Switch to new branch'})).toBeChecked();
    expect(api.CreateBranch).not.toHaveBeenCalled();
    await fireEvent.keyDown(screen.getByRole('textbox', {name:'Branch name'}), {key:'Escape'});
    expect(screen.queryByRole('dialog', {name:'New branch'})).toBeNull();
    await fireEvent.contextMenu(screen.getByRole('button', {name:/Initial project,/}));
    await fireEvent.click(await screen.findByRole('menuitem', {name:'Create branch here…'}));
    await fireEvent.input(screen.getByRole('textbox', {name:'Branch name'}), {target:{value:'feature/from-commit'}});
    api.CreateBranch.mockResolvedValue({path:'/repo'});
    await fireEvent.submit(screen.getByRole('textbox', {name:'Branch name'}).closest('form')!);
    await waitFor(() => expect(api.CreateBranch).toHaveBeenCalledWith(project,'','feature/from-commit',oldSHA,true));
    await waitFor(() => expect(screen.queryByRole('dialog', {name:'New branch'})).toBeNull());
  });
  it('replaces the remote branch icon while double-click checkout is pending', async () => {
    let finish!: (result: {path: string}) => void;
    api.BranchAction.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    await open();
    const branch = screen.getByRole('button', {name:'origin/main'});
    await fireEvent.contextMenu(branch, {clientX:40,clientY:100});
    expect(await screen.findByRole('menuitem', {name:'Check out tracking branch'})).toBeInTheDocument();
    expect(api.BranchAction).not.toHaveBeenCalled();
    await fireEvent.keyDown(screen.getByRole('menu', {name:'Git actions'}), {key:'Escape'});
    await fireEvent.doubleClick(branch);
    await waitFor(() => expect(api.BranchAction).toHaveBeenCalledWith(project, '', {action:'checkout',source:'refs/remotes/origin/main',sourceSHA:oldSHA,target:'',targetSHA:''}));
    expect(branch.querySelector('.button-spinner')).toBeInTheDocument();
    expect(branch.querySelector('.branch-glyph')).toBeNull();
    expect(screen.getByRole('button', {name:'main'})).toBeEnabled();
    finish({path:'/repo'});
    await waitFor(() => expect(branch.querySelector('.branch-glyph')).toBeInTheDocument());
    expect(branch.querySelector('.button-spinner')).toBeNull();
  });
  it('opens a branch drop chooser without mutating Git', async () => {
    await open();
    const source = screen.getByRole('button', {name:'origin/main'}), target = screen.getByRole('button', {name:'main'});
    await pointerDrag(source, target, false);
    expect(target).toHaveClass('branch-drop-target');
    expect(document.querySelector('.branch-drag-ghost')).toHaveTextContent(source.textContent!.replace(/\s+/g, ' ').trim());
    await fireEvent.pointerUp(window, { clientX:80, clientY:100 });
    expect(document.querySelector('.branch-drag-ghost')).toBeNull();
    expect(await screen.findByRole('menuitem', {name:'Merge origin/main into main'})).toBeInTheDocument();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('compares dropped branches by their tips and swaps the named endpoints without a mutation', async () => {
    await open();
    await pointerDrag(screen.getByRole('button', {name:'origin/main'}), screen.getByRole('button', {name:'main'}));
    const items = await screen.findAllByRole('menuitem');
    expect(items.slice(0,4).map(item => item.textContent?.trim())).toEqual([
      'Merge origin/main into main', 'Rebase origin/main onto main', 'Create PR…', 'Compare branches',
    ]);
    await fireEvent.click(screen.getByRole('menuitem', {name:'Compare branches'}));
    await waitFor(() => expect(api.Diff).toHaveBeenCalledWith(project, '', newSHA, oldSHA, 'commit', ''));
    expect(screen.getByRole('heading', {name:'Compare branches'})).toBeInTheDocument();
    expect(screen.getByText('main → origin/main')).toBeInTheDocument();
    expect(await screen.findByRole('region', {name:'Diff for src/app.ts'})).toHaveTextContent('new text');
    await fireEvent.click(screen.getByRole('button', {name:'Swap comparison direction'}));
    await waitFor(() => expect(api.Diff).toHaveBeenCalledWith(project, '', oldSHA, newSHA, 'commit', ''));
    expect(screen.getByText('origin/main → main')).toBeInTheDocument();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('picks up a copy at the original badge size and preserves the pointer grab offset', async () => {
    await open();
    const source = document.querySelector<HTMLElement>('.history-list .ref-label[data-branch-ref="refs/heads/main"]')!;
    vi.spyOn(source, 'getBoundingClientRect').mockReturnValue({left:180,top:90,x:180,y:90,width:130,height:20,right:310,bottom:110,toJSON:()=>({})});
    vi.spyOn(document, 'elementFromPoint').mockReturnValue(source);
    await fireEvent.pointerDown(source, {button:0,clientX:205,clientY:98});
    await fireEvent.pointerMove(window, {clientX:255,clientY:138});
    const copy = document.querySelector<HTMLElement>('.branch-drag-ghost')!;
    expect(copy.style.width).toBe('130px'); expect(copy.style.height).toBe('20px');
    expect(copy.style.left).toBe('230px'); expect(copy.style.top).toBe('130px');
    expect(copy.style.pointerEvents).toBe('none');
    expect(copy.querySelector('.ref-expanded')).toBeNull();
    await fireEvent.pointerCancel(window);
    expect(document.querySelector('.branch-drag-ghost')).toBeNull();
  });
  it.each(['sidebar to graph', 'graph to sidebar', 'sidebar to sidebar'])('opens branch actions for %s drops', async (direction) => {
    await open();
    const sidebarSource = screen.getByRole('button', { name: 'origin/main' });
    const sidebarTarget = screen.getByRole('button', { name: 'main' });
    const graphSource = document.querySelector('.history-list [data-branch-ref="refs/remotes/origin/main"]')!;
    const graphTarget = document.querySelector('.history-list [data-branch-ref="refs/heads/main"]')!;
    const source = direction.startsWith('graph') ? graphSource : sidebarSource;
    const target = direction.endsWith('graph') ? graphTarget : sidebarTarget;
    await pointerDrag(source, target);
    expect(await screen.findByRole('menuitem', { name: 'Merge origin/main into main' })).toBeInTheDocument();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('offers normal branch actions when dropped onto its own graph badge', async () => {
    await open();
    const source = screen.getByRole('button', { name: 'main' });
    const badge = document.querySelector('.history-list [data-branch-ref="refs/heads/main"]')!;
    await pointerDrag(source, badge);
    expect(await screen.findByRole('menuitem', { name: 'Pull changes' })).toBeInTheDocument();
    expect(screen.queryByRole('menuitem', { name: /Merge main into main/ })).not.toBeInTheDocument();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it.each(['Initial project', 'Add project workspace'])('does not treat the %s commit row as a branch drop target', async (subject) => {
    const base = snapshot();
    base.refs = [base.refs[0], { name: 'feature', fullName: 'refs/heads/feature', sha: newSHA, remote: false, current: false }];
    api.Snapshot.mockResolvedValue(base);
    await open();
    const row = screen.getByRole('button', { name: new RegExp(`^${subject},`) });
    await pointerDrag(screen.getByRole('button', { name: 'main' }), row.querySelector('.graph-cell')!, false);
    expect(row).not.toHaveClass('branch-drop-target');
    expect(document.querySelector('.branch-drop-target')).toBeNull();
    await fireEvent.pointerUp(window, {clientX:80,clientY:100});
    expect(screen.queryByRole('menu', {name:'Git actions'})).toBeNull();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('cancels pointer drags on Escape and preserves ordinary clicks below the threshold', async () => {
    await open();
    const source = screen.getByRole('button', {name:'origin/main'}), target = screen.getByRole('button', {name:'main'});
    await fireEvent.pointerDown(source, {button:0, clientX:10, clientY:10});
    await fireEvent.pointerMove(window, {clientX:12, clientY:12});
    await fireEvent.pointerUp(window, {clientX:12, clientY:12});
    expect(document.querySelector('.branch-drag-ghost')).toBeNull();
    await fireEvent.click(source);
    await waitFor(() => expect(screen.getByRole('button', {name:/Initial project,/})).toHaveAttribute('aria-pressed','true'));
    await pointerDrag(source, target, false);
    expect(document.querySelector('.branch-drag-ghost')).not.toBeNull();
    await fireEvent.keyDown(window, {key:'Escape'});
    await fireEvent.pointerUp(window, {clientX:80, clientY:100});
    expect(document.querySelector('.branch-drag-ghost')).toBeNull();
    expect(screen.queryByRole('menu', {name:'Git actions'})).toBeNull();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('suppresses the release click and clears drag listeners on cancellation and unmount', async () => {
    await open();
    const source = screen.getByRole('button', {name:'origin/main'}), target = screen.getByRole('button', {name:'main'});
    await pointerDrag(source, target);
    api.Snapshot.mockClear();
    await fireEvent.click(source);
    expect(api.Snapshot).not.toHaveBeenCalled();
    expect(screen.getByRole('menu', {name:'Git actions'})).toBeInTheDocument();
    await fireEvent.keyDown(window, {key:'Escape'});
    await pointerDrag(source, target, false);
    await fireEvent.pointerCancel(window);
    expect(document.querySelector('.branch-drag-ghost')).toBeNull();
    await pointerDrag(source, target, false);
    cleanup();
    await fireEvent.pointerUp(window, {clientX:80, clientY:100});
    expect(document.querySelector('.branch-drag-ghost')).toBeNull();
    expect(screen.queryByRole('menu', {name:'Git actions'})).toBeNull();
    expect(api.BranchAction).not.toHaveBeenCalled();
  });
  it('selects a commit without displaying a diff until a file is opened', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', {name:/Initial project,/}));
    expect(screen.queryByRole('region', {name:'Selected changes'})).toBeNull();
    const changed = await screen.findByRole('button', {name:'src/app.ts'});
    await fireEvent.click(changed);
    expect(await screen.findByRole('region', {name:'Selected changes'})).toBeInTheDocument();
  });
  it('distinguishes an unavailable repository from a repository with no commits', async () => {
    api.Snapshot.mockRejectedValue(new Error('Folder does not exist'));
    render(ProjectGit, { project });
    await screen.findByRole('alert');
    expect(screen.getByText('Repository unavailable')).toBeInTheDocument();
    expect(screen.queryByText('No commits yet')).not.toBeInTheDocument();
    expect(screen.queryByText('Stage your files and create the first commit.')).not.toBeInTheDocument();
    api.Snapshot.mockResolvedValue(snapshot());
  api.Identities.mockResolvedValue({ authors: {} });
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await screen.findByRole('button', { name: /Add project workspace,/ });
    expect(screen.queryByText('Repository unavailable')).not.toBeInTheDocument();
  });
});

it('combines local/upstream tips and exposes draft PRs in the rail and inspector',async()=>{
  const remote={name:'origin',host:'github.com',owner:'acme',repo:'acme/repo',avatarUrl:''};
  const data=snapshot({remotes:[remote],files:[]});
  data.refs[0].upstream='refs/remotes/origin/main'; data.refs[1].sha=newSHA;
  api.Snapshot.mockResolvedValue(data);
  api.BranchPullRequests.mockResolvedValue([{number:42,title:'Draft change',url:'https://github.com/acme/repo/pull/42',repo:'acme/repo',headRepo:'acme/repo',head:'main',base:'develop',draft:true}]);
  const openURL=vi.spyOn(store,'openURL').mockResolvedValue();
  await open();
  const row=screen.getByRole('button',{name:/Add project workspace,/});
  const entry = row.closest<HTMLElement>('.history-entry')!;
  await waitFor(()=>expect(entry.querySelector('.ref-pr')).toHaveTextContent('#42'));
  expect(entry.querySelectorAll('.ref-label')).toHaveLength(1);
  expect(entry.querySelector('.ref-name')).toHaveTextContent('main');
  expect(entry.querySelector('.ref-scope')).not.toHaveTextContent('origin');
  expect(entry.querySelector('.ref-scope .lucide-cloud')).toBeInTheDocument();
  expect(entry.querySelector('.ref-pr .lucide-git-pull-request')).toBeNull();
  expect(entry.querySelector('.ref-scope .lucide-check')).toBeInTheDocument();
  expect(entry.querySelector('.paired-remote')).toBeNull();
  expect(entry.querySelector('.ref-pr')).toHaveClass('draft');
  const graphPR = within(entry).getByRole('button',{name:'Open pull request #42'});
  const refs = entry.querySelector('.commit-refs')!;
  await fireEvent.pointerOver(graphPR);
  expect(refs).not.toHaveClass('refs-open');
  await fireEvent.pointerOver(refs.querySelector('.ref-name')!);
  expect(refs).toHaveClass('refs-open');
  await fireEvent.pointerOver(graphPR);
  expect(refs).toHaveClass('refs-open');
  await fireEvent.pointerLeave(refs);
  expect(refs).not.toHaveClass('refs-open');
  await fireEvent.pointerDown(graphPR);
  await fireEvent.click(graphPR);
  await fireEvent.dblClick(graphPR);
  expect(openURL).toHaveBeenCalledExactlyOnceWith('https://github.com/acme/repo/pull/42');
  expect(row).toHaveAttribute('aria-pressed','false');
  expect(api.BranchAction).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByRole('button',{name:'Open PR #42 for main'}));
  expect(openURL).toHaveBeenCalledWith('https://github.com/acme/repo/pull/42');
  await fireEvent.click(row);
  const inspector = within(screen.getByRole('complementary',{name:'Commit details'}));
  const pr = inspector.getByRole('button',{name:'Draft PR #42'});
  expect(pr.title).toContain('Draft change');
  expect(inspector.queryByText('Draft change')).toBeNull();
  expect(inspector.getAllByText('#42')).toHaveLength(1);
  openURL.mockClear();
  await fireEvent.click(pr);
  expect(openURL).toHaveBeenCalledWith('https://github.com/acme/repo/pull/42');
  expect(document.querySelectorAll('.selected-refs .ref-label')).toHaveLength(1);
  expect(document.querySelector('.selected-refs .ref-scope')).toHaveTextContent('origin');
});
