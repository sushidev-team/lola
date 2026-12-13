import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import ProjectDetail from './ProjectDetail.svelte';
import { store, type ProjectInfo } from '$lib/store.svelte';
import { nav } from '$lib/nav.svelte';
import { projectGitState } from '$lib/projectgit.svelte';
const api = vi.hoisted(() => ({ Snapshot: vi.fn(), Fetch: vi.fn(), Identities: vi.fn(), Stashes: vi.fn(), Diff: vi.fn() }));
vi.mock('@bindings/desktop', () => ({ ProjectGitService: api }));
let serial = 0, name = '';
const sha = 'a'.repeat(40);
const snapshot = () => ({ path:'/repo',branch:'main',head:sha,upstream:'origin/main',hasMore:false,commits:[{sha,parents:[],subject:'Selected commit',author:'Martin',email:'',date:'2026-11-12T10:00:00Z',refs:[]}],refs:[],remotes:[],worktrees:[],files:[],signing:{enabled:false,format:'',key:''} });
function project(): ProjectInfo { return { name, label:'Project',path:'/repo',repo:'acme/project',defaultBranch:'main',kind:'',agent:'claude',agentBin:'claude',agentOk:true,pathOk:true,repoConfigured:true,pollCount:1,pollsEnabled:1,lastRun:'',sessions:0,liveCounted:0,needsYou:0,ciRed:0,openPrs:0 } as ProjectInfo; }
beforeEach(() => {
  name = `refresh-project-${++serial}`;
  api.Fetch.mockReset();
  api.Snapshot.mockReset().mockResolvedValue(snapshot()); api.Identities.mockResolvedValue({authors:{}}); api.Stashes.mockResolvedValue([]); api.Diff.mockResolvedValue({files:[]});
  store.projects=[project()];store.sessions=[];store.status=null;store.alive=true;store.connected=false;
  nav.goGit(name);nav.sidebarOpen=true;
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.useRealTimers(); });
describe('Project Git background updates', () => {
  it('fetches immediately on return, re-selection, and switching back to a recently fetched repo', async () => {
    vi.useFakeTimers();
    vi.spyOn(document, 'hasFocus').mockReturnValue(true);
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
    const other = name + '-other';
    store.projects = [project(), { ...project(), name: other }];
    const history = { ...snapshot(), remotes: [{ name: 'origin' }] };
    api.Snapshot.mockResolvedValue(history);
    const mounted = render(ProjectDetail, { active: true });
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Fetch.mock.calls).toEqual([[name, '']]);

    await mounted.rerender({ active: false });
    await mounted.rerender({ active: true });
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Fetch).toHaveBeenCalledTimes(2);
    api.Snapshot.mockClear();
    nav.goGit(name);
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Snapshot).toHaveBeenCalledWith(name, '', '', 200);
    expect(api.Fetch).toHaveBeenCalledTimes(3);

    nav.goGit(other);
    await vi.advanceTimersByTimeAsync(0);
    nav.goGit(name);
    await vi.advanceTimersByTimeAsync(0);
    expect(api.Fetch.mock.calls.slice(3)).toEqual([[other, ''], [name, '']]);
    store.projects = [{ ...project(), sessions: 1 }];
    await vi.advanceTimersByTimeAsync(14_000);
    expect(api.Fetch).toHaveBeenCalledTimes(5);
  });

  it('reads local history immediately on returning to Git and keeps the selected commit', async () => {
    const mounted = render(ProjectDetail, { active: true });
    await fireEvent.click(await screen.findByRole('button', { name: /Selected commit,/ }));
    await mounted.rerender({ active: false });
    const updated = snapshot();
    updated.commits.unshift({ ...updated.commits[0], sha: 'b'.repeat(40), subject: 'Committed in Code' });
    api.Snapshot.mockClear().mockResolvedValue(updated);

    await mounted.rerender({ active: true });
    expect(api.Snapshot.mock.calls).toEqual([[name, '', '', 200]]);
    expect(await screen.findByRole('button', { name: /Committed in Code,/ })).toBeVisible();
    expect(screen.getByRole('button', { name: /Selected commit,/ })).toHaveAttribute('aria-pressed', 'true');
  });

  it('refreshes the chosen project immediately even while the previous project is loading', async () => {
    const other = name + '-other';
    store.projects = [project(), { ...project(), name: other }];
    const mounted = render(ProjectDetail, { active: true });
    await screen.findByRole('button', { name: /Selected commit,/ });
    let finish!: (value: ReturnType<typeof snapshot>) => void;
    api.Snapshot.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    nav.goGit(other);
    await tick();
    expect(api.Snapshot).toHaveBeenLastCalledWith(other, '', '', 200);
    expect(screen.queryByRole('button', { name: /Selected commit,/ })).toBeNull();

    await mounted.rerender({ active: false });
    nav.goGit(name);
    let finishRefresh!: (value: ReturnType<typeof snapshot>) => void;
    api.Snapshot.mockClear().mockReturnValueOnce(new Promise(resolve => { finishRefresh = resolve; }));
    await mounted.rerender({ active: true });
    expect(api.Snapshot.mock.calls).toEqual([[name, '', '', 200]]);
    expect(screen.getByRole('group', { name: /Commits;/ })).toHaveAttribute('aria-busy', 'false');
    expect(screen.getByRole('button', { name: /Selected commit,/ })).toBeVisible();
    const updated = snapshot();
    updated.commits[0].subject = 'Latest project commit';
    finishRefresh(updated);
    const row = await screen.findByRole('button', { name: /Latest project commit,/ });
    finish(snapshot());
    await tick();
    expect(row).toBeVisible();
    expect(screen.queryByRole('button', { name: /Selected commit,/ })).toBeNull();
  });

  it('keeps the selected commit when daemon project objects are replaced', async () => {
    render(ProjectDetail);
    const row = await screen.findByRole('button',{name:/Selected commit,/});
    await fireEvent.click(row);
    expect(row).toHaveAttribute('aria-pressed','true');
    const calls = api.Snapshot.mock.calls.length;
    store.projects=[{...project(),lastRun:'new polling timestamp',sessions:1}];
    await tick(); await tick();
    expect(screen.getByRole('button',{name:/Selected commit,/})).toHaveAttribute('aria-pressed','true');
    expect(api.Snapshot).toHaveBeenCalledTimes(calls);
  });
  it('preserves comparison endpoints and the explicitly opened file across repeated daemon updates', async () => {
    const olderSHA = 'b'.repeat(40);
    const history = snapshot();
    history.commits.push({ ...history.commits[0], sha: olderSHA, subject: 'Earlier commit' });
    api.Snapshot.mockResolvedValue(history);
    api.Diff.mockResolvedValue({ files: [
      { path: 'src/first.ts', status: 'modified', additions: 1, deletions: 0, patch: '@@ -1 +1,2 @@\n old first\n+new first\n' },
      { path: 'src/second.ts', status: 'modified', additions: 1, deletions: 0, patch: '@@ -1 +1,2 @@\n old second\n+new second\n' },
    ] });
    render(ProjectDetail);
    await fireEvent.click(await screen.findByRole('button', { name: /Earlier commit,/ }));
    await fireEvent.click(screen.getByRole('button', { name: /Selected commit,/ }), { metaKey: true });
    await waitFor(() => expect(api.Diff).toHaveBeenLastCalledWith(name, '', olderSHA, sha, 'commit', ''));
    expect(screen.queryByRole('region', { name: 'Diff for src/second.ts' })).not.toBeInTheDocument();
    await fireEvent.click(await screen.findByRole('button', { name: /src\/second\.ts/ }));
    expect(await screen.findByRole('region', { name: 'Diff for src/second.ts' })).toHaveTextContent('new second');
    const snapshotCalls = api.Snapshot.mock.calls.length, diffCalls = api.Diff.mock.calls.length;
    for (let update = 1; update <= 3; update++) {
      store.projects = [{ ...project(), lastRun: `poll-${update}`, sessions: update }];
      await tick(); await tick();
      expect(screen.getByRole('button', { name: /Earlier commit,/ })).toHaveAttribute('aria-pressed', 'true');
      expect(screen.getByRole('button', { name: /Selected commit,/ })).toHaveAttribute('aria-pressed', 'true');
      expect(screen.getByRole('heading', { name: 'Compare commits' })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /src\/second\.ts/ })).toHaveAttribute('aria-pressed', 'true');
      expect(screen.getByRole('region', { name: 'Diff for src/second.ts' })).toHaveTextContent('new second');
      expect(api.Snapshot).toHaveBeenCalledTimes(snapshotCalls);
      expect(api.Diff).toHaveBeenCalledTimes(diffCalls);
    }
    // The visible direction still agrees with the original modifier selection.
    expect(screen.getByText(`${olderSHA.slice(0, 8)} → ${sha.slice(0, 8)}`)).toBeInTheDocument();
  });
  it('clears selection when the user actually chooses another project', async () => {
    render(ProjectDetail);
    await fireEvent.click(await screen.findByRole('button',{name:/Selected commit,/}));
    store.projects=[project(), {...project(), name: name + '-next'}];
    nav.goGit(name + '-next');
    await tick(); await tick();
    expect(screen.getByRole('button',{name:/Selected commit,/})).toHaveAttribute('aria-pressed','false');
    expect(api.Snapshot).toHaveBeenLastCalledWith(name + '-next', '', '', 200);
  });
  it('keeps the full file on screen while its context is being refreshed', async () => {
    const path = 'src/file.ts';
    const file = { path, status: 'modified', additions: 2, deletions: 0, patch: '@@ -8 +8,3 @@\n+first\n gap\n+second\n' };
    const full = { ...file, patch: file.patch.replace('@@ -8 +8,3 @@', '@@ -7,2 +7,4 @@\n context') };
    api.Diff.mockImplementation(async (...args) => ({ files: [args[5] ? full : file] }));
    render(ProjectDetail);
    await fireEvent.click(await screen.findByRole('button', { name: /Selected commit,/ }));
    await fireEvent.click(await screen.findByRole('button', { name: /src\/file\.ts/ }));
    await screen.findByText('context');
    await fireEvent.click(screen.getByRole('button', { name: 'Next change' }));
    const code = screen.getByRole('region', { name: 'Code changes' });
    code.scrollTop = 180;

    let finish!: (value: { files: typeof file[] }) => void;
    api.Diff.mockResolvedValueOnce({ files: [{ ...file }] })
      .mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    await projectGitState(name).load('', 200, true);
    await waitFor(() => expect(api.Diff).toHaveBeenLastCalledWith(name, '', '', sha, 'commit', path));
    expect(code).toHaveTextContent('context');
    expect(code).toBeInTheDocument();
    finish({ files: [{ ...full, patch: full.patch.replace(' context', ' refreshed') }] });
    expect(await screen.findByText('refreshed')).toBeVisible();
    expect(code.scrollTop).toBe(180);
    expect(screen.getByText('2 / 2')).toBeVisible();
  });
  it('keeps selection through repository facts and author identity refreshes', async () => {
    render(ProjectDetail);
    const row = await screen.findByRole('button',{name:/Selected commit,/}); await fireEvent.click(row);
    const state = projectGitState(name);
    await state.load();
    state.authors = {[sha]:{login:'martin',avatarUrl:''}};
    await tick();
    expect(screen.getByRole('button',{name:/Selected commit,/})).toHaveAttribute('aria-pressed','true');
    expect(screen.getByRole('heading',{name:'Commit'})).toBeInTheDocument();
  });
});
