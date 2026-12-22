import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { freshSession, ssh, terms, store, talkSvc } from './talk.testkit';
import { SSH } from '$lib/terms.svelte';
import { feed } from '$lib/feed.svelte';
import { feedback } from '$lib/feedback.svelte';
import { changes } from '$lib/changes.svelte';
import { preview } from '$lib/preview.svelte';
import { nav } from '$lib/nav.svelte';
import { DaemonService, PreviewService } from '@bindings/desktop';
import ConfirmDialog from '../ConfirmDialog.svelte';
import SessionPreview from './SessionPreview.svelte';
import PreviewWorkspace from './PreviewWorkspace.svelte';
import SessionSide from './SessionSide.svelte';
import SessionBrief from './SessionBrief.svelte';
import SessionDev from './SessionDev.svelte';
import OverviewChecks from './OverviewChecks.svelte';

afterEach(cleanup);

it('keeps the preview header on its owning session across page tabs and renames', async () => {
  const id = freshSession({title:'Customer form', devUrls:['http://localhost:3000']});
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/');
  try {
    preview.openTabs(id, [
      {title:'Dashboard', url:'http://localhost:3000/dashboard'},
      {title:'Settings', url:'http://localhost:3000/settings'},
    ]);
    render(PreviewWorkspace);
    expect(screen.getByRole('heading', {name:'Customer form'})).toBeVisible();
    const navigation = within(screen.getByRole('group', {name:'Preview navigation'}));
    const sidebar = navigation.getByRole('button', {name:'Page sidebar'});
    expect(navigation.getByRole('button', {name:'Back'})).toBeDisabled();
    if (sidebar.getAttribute('aria-expanded') === 'false') await fireEvent.click(sidebar);
    await fireEvent.click(screen.getByRole('tab', {name:'Settings'}));
    store.sessions = store.sessions.map(s => ({...s, title:'Customer form updates'}));
    expect(await screen.findByRole('heading', {name:'Customer form updates'})).toHaveAttribute('title', 'Customer form updates');
  } finally { preview.close(); }
});

it('keeps the preview sidebar dedicated to open pages when a dev server is running', async () => {
  vi.stubGlobal('innerWidth', 1440);
  const url = 'http://localhost:3000';
  const id = freshSession({project:'web', status:'shell', agentState:'shell', canOpenAgentTab:true, devActive:true, devCommands:['vite'], devUrls:[url]});
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/');
  try {
    preview.open(id, url);
    render(PreviewWorkspace);
    const toggle = screen.getByRole('button', {name:'Page sidebar'});
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await fireEvent.click(toggle);
    const sidebar = within(screen.getByRole('complementary', {name:'Preview pages'}));
    expect(sidebar.getByRole('tab', {name:'localhost:3000'})).toBeVisible();
    expect(sidebar.queryByRole('heading', {name:'Dev'})).toBeNull();
    expect(sidebar.queryByRole('button', {name:'New agent conversation'})).toBeNull();
  } finally {
    preview.close();
    vi.unstubAllGlobals();
  }
});

describe('conversation overview', () => {
  it('opens the parent dev output from its agent conversation', async () => {
    const id = freshSession({project:'web', devActive:true, devCommands:['vite'], devUrls:['http://localhost:3000']});
    store.sessions = [...store.sessions, {...store.sessions[0], id:'child', agentTabParent:id, devCommands:[]}];
    const tab = id + '-dev-1';
    const shells = vi.spyOn(terms, 'shellsFor').mockReturnValue([tab]);
    try {
      render(SessionSide, {sessionId:'child'});
      await fireEvent.click(screen.getByRole('button', {name:'View output for vite'}));
      expect(nav.focusedTerm).toBe(id);
      expect(terms.activeTab(id)).toBe(tab);
    } finally { shells.mockRestore(); }
  });

  it('places each terminal after its project links, including projects still waiting for a URL', async () => {
    const id = freshSession({
      stack: true, devActive: true, devCommands: ['web: serve', 'web: watch', 'api: serve'],
      apps: [{ name: 'web', label: 'Storefront', devUrls: ['http://localhost:3000'] }, { name: 'api', label: 'Catalog API' }],
    });
    const tabs = [1, 2, 3].map(n => `${id}-dev-${n}`);
    const shells = vi.spyOn(terms, 'shellsFor').mockReturnValue(tabs);
    try {
      render(SessionSide, { sessionId: id });
      const buttons = within(screen.getByRole('list', { name: 'Storefront' })).getAllByRole('button');
      expect(buttons.map(b => b.textContent?.trim())).toEqual(['localhost:3000', '', '']);
      expect(buttons[1]).toHaveAccessibleName('View output for web: serve');
      expect(buttons[2]).toHaveAccessibleName('View output for web: watch');
      const api = within(screen.getByRole('list', { name: 'Catalog API' }));
      await fireEvent.click(api.getByRole('button', { name: 'View output for api: serve' }));
      expect(terms.activeTab(id)).toBe(tabs[2]);
    } finally { shells.mockRestore(); }
  });

  it('shows progress reported by the agent', async () => {
    const id = freshSession({ worktree: '/w', board: {
      updatedAt: new Date().toISOString(), hasProgress: true, percent: 40,
      progressDerived: true, done: 2, total: 5,
      todos: [{ text: 'Implement', state: 'done' }, { text: 'Test', state: 'active' }],
    } });
    terms.select(id, SSH);
    render(SessionSide, { sessionId: id });
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '40');
    expect(screen.getByText('Test')).toBeInTheDocument();

  });

  it('uses posted plans when there is no report board, without inventing progress', () => {
    const id = freshSession({ worktree: '/w' });
    ssh.view(id).items = [{ id: 'plan', kind: 'element', element: {
      id: 'plan', kind: 'plan', title: 'Improve history', steps: [
        { text: 'Inspect', state: 'done' }, { text: 'Implement', state: 'active' },
      ],
    } }] as never;
    render(SessionSide, { sessionId: id });
    expect(screen.getByRole('progressbar', { name: 'Reported plan' })).toHaveAttribute('aria-valuenow', '1');
    expect(screen.getByText('Improve history')).toBeInTheDocument();
    expect(screen.queryByText('No plan reported yet.')).toBeNull();
  });
});

it('shows measured changes and test command results and links test results to the conversation', async () => {
  const id = freshSession({ worktree: '/w' });
  changes.note(id, { files: [{ additions: 12, deletions: 3 }] } as never);
  feed.view(id).items = [{ id: 'test-run', kind: 'tool', order: 1, seq: 1, tool: { name: 'Bash', category: 'run', summary: 'npm test', status: 'error' } }];
  const { container } = render(SessionSide, { sessionId: id });
  expect(screen.getByText('1 file')).toBeInTheDocument();
  expect(screen.getByText('+12')).toBeInTheDocument();
  expect(screen.getByRole('region', { name: 'Local checks' })).toHaveTextContent('Failed');
  expect(screen.queryByText('Recent test commands')).toBeNull();
  expect(screen.queryByRole('button', { name: /older command/ })).toBeNull();
  expect(container.querySelector('[data-side-activity]')).toBeNull();
  await fireEvent.click(within(screen.getByRole('region', { name: 'Local checks' })).getByRole('button', {name: /npm test/}));
  expect(ssh.view(id).jump?.block).toBe('item:test-run');
});


it('unifies reported checks and command evidence without an empty duplicate', async () => {
  const id = freshSession({ worktree: '/w', prNumber: 12, prUrl: 'https://github.com/acme/app/pull/12', checks: 'fail', prStale: true, board: {
    updatedAt: new Date().toISOString(), phase: 'done',
    checks: [{ name: 'tests', state: 'pass', summary: '340 passed, 7 skipped', evidence: 'ran' }, { name: 'typecheck', state: 'pass' }],
  } });
  const { container } = render(SessionSide, { sessionId: id });
  expect(screen.getAllByRole('heading', { name: 'Local checks' })).toHaveLength(1);
  expect(screen.getByText('340 passed, 7 skipped')).toBeInTheDocument();
  expect(screen.queryByText(/^[· ]*ran$/)).toBeNull();
  expect(container.querySelector('[data-side-tests]')).toBeNull();
  expect(screen.queryByText(/No test commands/)).toBeNull();
  expect(screen.queryByText('Local checks', { selector: 'span' })).toBeNull();
  expect(screen.getByRole('region', { name: 'PR status' })).toBeInTheDocument();

});

it('keeps local report results separate from actual command outcomes', () => {
  const id = freshSession({ worktree: '/w', board: { updatedAt: new Date().toISOString(), checks: [{ name: 'tests', state: 'pass', evidence: 'contradicted', evidenceNote: 'Latest run failed' }] } });
  feed.view(id).items = [{ id: 'failed-test', kind: 'tool', order: 1, seq: 1, tool: { name: 'Bash', category: 'run', summary: 'npm test', status: 'error' } }];
  render(SessionSide, { sessionId: id });
  const local = screen.getByRole('region', { name: 'Local checks' });
  expect(within(local).getByText('1/1 passed')).toBeInTheDocument();
  expect(within(local).getByText(/last run failed/)).toBeInTheDocument();
  expect(within(local).getByText('Failed')).toBeInTheDocument();
});

it('moves Dev controls into the overview and preserves actions and URLs', async () => {
  const id = freshSession({ devCommands: ['npm run dev'], devActive: true, devUrls: ['http://localhost:3000', 'http://127.0.0.1:5173'] });
  const dev = vi.spyOn(store, 'dev').mockResolvedValue(undefined);
  const open = vi.spyOn(preview, 'open').mockImplementation(() => {});
  const { container } = render(SessionSide, { sessionId: id });
  const brief = screen.getByRole('region', { name: 'Session task summary' });
  expect(container.querySelector('[data-session-side]')?.firstElementChild).toBe(brief);
  const panel = within(brief).getByRole('region', { name: 'Dev' });
  await fireEvent.click(within(panel).getByRole('button', { name: 'Stop dev' }));
  expect(dev).toHaveBeenCalledWith(id, false);
  await fireEvent.click(within(panel).getByRole('button', { name: /3000/ }));
  expect(open).toHaveBeenCalledWith(id, 'http://localhost:3000');
  await fireEvent.click(within(panel).getByRole('button', { name: /5173/ }));
  expect(open).toHaveBeenCalledWith(id, 'http://127.0.0.1:5173');
  dev.mockRestore(); open.mockRestore();
});




it('groups stack links by display name and keeps legacy links accessible', async () => {
  const id = freshSession({
    stack: true, devActive: true, devCommands: ['web: vite', 'api: serve'],
    apps: [{ name: 'web', label: 'Storefront', ports: [20006, 20007] }, { name: 'api', label: 'Catalog API', devUrls: ['http://localhost:8000'] }],
    devUrls: ['http://127.0.0.1:20006', 'http://localhost:20007', 'http://localhost:9191'],
  });
  const open = vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/');
  const external = vi.spyOn(store, 'openURL').mockResolvedValue(undefined);
  render(SessionSide, { sessionId: id });
  render(PreviewWorkspace);
  try {
    await fireEvent.click(within(screen.getByRole('list', { name: 'Catalog API' })).getByRole('button', { name: /8000/ }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Edit preview address' }));
    const servers = within(await screen.findByRole('navigation', { name: 'Dev servers' }));
    const api = within(servers.getByRole('group', { name: 'Catalog API' }));
    expect(api.getByRole('button', { name: 'Open localhost:8000 in a new tab' })).not.toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(open).toHaveBeenCalledWith(id, 'http://localhost:8000'));
    const site = within(servers.getByRole('group', { name: 'Storefront' }));
    expect(servers.getAllByRole('heading', { name: 'Storefront' })).toHaveLength(1);
    expect(site.getAllByRole('button')).toHaveLength(2);
    expect(within(servers.getByRole('group', { name: 'Other addresses' })).getByRole('button', { name: 'Open localhost:9191 in a new tab' })).toBeInTheDocument();
    await fireEvent.click(site.getByRole('button', { name: 'Open localhost:20007 in a new tab' }));
    expect(open).toHaveBeenLastCalledWith(id, 'http://localhost:20007');
    expect(external).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Open in external browser' }));
    expect(external).toHaveBeenCalledWith('http://localhost:20007');
  } finally {
    preview.close();
    external.mockRestore();
  }
});

it('collapses completed plans and keeps the detail available', async () => {
  const id = freshSession({ board: { phase: 'done', hasProgress: true, percent: 100, todos: [{ text: 'Implement it', state: 'done' }] } });
  render(SessionSide, { sessionId: id });
  expect(screen.queryByText('Implement it')).toBeNull();
  await fireEvent.click(screen.getByRole('button', { name: /Plan complete/ }));
  expect(screen.getByText('Implement it')).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Session' })).toBeNull();
});

it('keeps the brief first and moves actionable evidence ahead of routine sections', async () => {
  const id = freshSession({ worktree: '/w', agentState: 'working', board: { phase: 'investigating' } });
  const { container } = render(SessionSide, { sessionId: id });
  const overview = container.querySelector('[data-session-side]')!;
  const firstAfterBrief = () => overview.children[1];
  const review = screen.getByRole('region', { name: 'Session review' });
  expect(firstAfterBrief()).toBe(review);
  expect(screen.queryByText('investigating')).toBeNull();
  expect(screen.queryByRole('heading', { name: 'Local checks' })).toBeNull();
  expect(screen.queryByRole('region', { name: 'PR status' })).toBeNull();

  store.sessions = [{ ...store.sessions[0], board: { blocked: 'Choose a migration window' } }] as never;
  await waitFor(() => expect(firstAfterBrief()).toHaveTextContent('Choose a migration window'));
  store.sessions = [{ ...store.sessions[0], board: { checks: [{ name: 'Build', state: 'fail' }] } }] as never;
  await waitFor(() => expect(firstAfterBrief()).toHaveTextContent('Local checks'));
  store.sessions = [{ ...store.sessions[0], board: {}, prNumber: 42 }] as never;
  await waitFor(() => expect(firstAfterBrief()).toBe(review));
  expect(within(review).getByRole('region', { name: 'PR status' })).toBeInTheDocument();
});

it('opens code changes from the Review section', async () => {
  const id = freshSession({ worktree: '/w' });
  const open = vi.spyOn(ssh, 'openChanges').mockImplementation(() => {});
  render(SessionSide, { sessionId: id });
  await fireEvent.click(screen.getByRole('button', { name: 'View changes in Review' }));
  expect(open).toHaveBeenCalledWith(store.sessionById(id));
  open.mockRestore();
});


it('places the editable task outline in Overview', () => {
  const id = freshSession({ tasks: [{ id: 'work', kind: 'task', text: 'Implement invitations', state: 'doing', author: 'user', updatedAt: new Date().toISOString() }] });
  render(SessionSide, { sessionId: id });
  const overview = screen.getByRole('complementary', { name: 'Session overview' });
  expect(within(screen.getByRole('region', { name: 'Session tasks' })).getByText('Implement invitations')).toBeInTheDocument();
  expect(within(overview).getByRole('button', { name: 'Add task' })).toBeInTheDocument();
  expect(screen.queryByText('No plan reported yet.')).toBeNull();
});


it('reveals older test commands only when more than three are available', async () => {
  const id = freshSession({ worktree: '/w' });
  feed.view(id).items = Array.from({ length: 5 }, (_, i) => ({ id: `test-${i}`, kind: 'tool', order: i + 1, seq: i + 1, tool: { name: 'Bash', category: 'run', summary: `npm test -- test${i}`, status: 'ok' } }));
  render(SessionSide, { sessionId: id });
  const local = within(screen.getByRole('region', { name: 'Local checks' }));
  expect(local.queryByRole('button', { name: /test0/ })).toBeNull();
  await fireEvent.click(local.getByRole('button', { name: 'Show 2 older commands' }));
  expect(local.getByRole('button', { name: /test0/ })).toBeInTheDocument();
  await fireEvent.click(local.getByRole('button', { name: /test0/ }));
  expect(ssh.view(id).jump?.block).toBe('item:test-0');
  await fireEvent.click(local.getByRole('button', { name: 'Show fewer' }));
  expect(local.queryByRole('button', { name: /test0/ })).toBeNull();
});

it('shows the agent\'s port-setup request beside the dev toggle and opens the review, never applying anything', async () => {
  const { nav } = await import('$lib/nav.svelte');
  const id = freshSession({ worktree: '/w', project: 'fe', devCommands: ['npm run dev'], portSetupAsk: 'Port 3000 is fixed in vite.config.ts' });
  render(SessionSide, { sessionId: id });
  expect(screen.getByText('Port 3000 is fixed in vite.config.ts')).toBeInTheDocument();
  await fireEvent.click(screen.getByRole('button', { name: 'Review port setup' }));
  expect(nav.overlay).toBe('project');
  expect(nav.overlayTab).toBe('worktree');
  await fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
  expect(screen.queryByText('Port 3000 is fixed in vite.config.ts')).toBeNull();
});

it('shows a sandboxed agent\'s dev-start request while dev is off and starts nothing until the click', async () => {
  const id = freshSession({ worktree: '/w', project: 'fe', devCommands: ['npm run dev'], devStartAsk: 'check the cart page' });
  const dev = vi.spyOn(store, 'dev').mockResolvedValue(undefined as never);
  render(SessionSide, { sessionId: id });
  expect(screen.getByText('check the cart page')).toBeInTheDocument();
  expect(dev).not.toHaveBeenCalled();
  const buttons = screen.getAllByRole('button', { name: 'Start dev' });
  await fireEvent.click(buttons[buttons.length - 1]);
  expect(dev).toHaveBeenCalledWith(id, true);
});

it('prepares each tab the way the agent said: viewport, caption, then asks the page to scroll and outline, once per document', async () => {
  const id = freshSession({ devActive: true, devUrls: ['http://localhost:3000'] });
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/');
  render(PreviewWorkspace);
  preview.openTabs(id, [
    { url: 'http://localhost:3000/a', title: 'Home', caption: 'Check the header', prep: { device: 'mobile', marks: [{ selector: '#x', label: 'Header' }] } },
    { url: 'http://localhost:3000/b', title: 'Settings' },
  ]);
  try {
    const toggle = await screen.findByRole('button', { name: 'Page sidebar' });
    if (toggle.getAttribute('aria-expanded') === 'false') await fireEvent.click(toggle);
    expect(screen.getByRole('tab', { name: 'Home' })).toBeInTheDocument();
    expect(screen.getByText(/Check the header/)).toBeInTheDocument();
    const frame = await waitFor(() => { const f = document.querySelector('iframe'); expect(f).not.toBeNull(); return f as HTMLIFrameElement; });
    expect(frame.getAttribute('style')).toContain('390');
    const post = vi.spyOn(frame.contentWindow!, 'postMessage');
    const say = (data: object) => window.dispatchEvent(new MessageEvent('message', { data: { source: 'lola-preview', ...data }, source: frame.contentWindow, origin: 'http://preview.localhost:5555' }));
    say({ type: 'ready', url: 'http://127.0.0.1:5555/somewhere-else' });
    expect(post).not.toHaveBeenCalled();
    say({ type: 'ready', url: 'http://127.0.0.1:5555/a' });
    expect(post).toHaveBeenCalledWith({ target: 'lola-preview', type: 'prepare', spec: { waitFor: undefined, scrollY: undefined, marks: [{ selector: '#x', label: 'Header' }] } }, 'http://preview.localhost:5555');
    say({ type: 'prepared', found: [false], waited: true });
    const warning = await screen.findByText('One review highlight is missing');
    expect(warning.closest('details')).not.toHaveAttribute('open');
    await fireEvent.click(warning.closest('summary')!);
    expect(within(warning.closest('details')!).getByText('Header')).toBeVisible();
    await fireEvent.click(screen.getByRole('tab', { name: 'Settings' }));
    expect(screen.getByText(/Check the header/)).not.toBeVisible();
    say({ type: 'ready', url: 'http://127.0.0.1:5555/b' });
    expect(post).toHaveBeenCalledTimes(1);
  } finally {
    preview.close();
  }
});

it('runs a prepared flow across navigations: first document at any path, resume after the last step seen, then stop', async () => {
  const id = freshSession({ devActive: true, devUrls: ['http://shop.test'] });
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/');
  render(PreviewWorkspace);
  const steps = [
    { do: 'fill', selector: '#e', value: 'dev@shop.test' },
    { do: 'click', text: 'Sign in' },
    { do: 'goto', path: '/cart' },
    { do: 'click', text: 'Checkout' },
  ];
  preview.open(id, 'http://shop.test/cart', { prep: { steps, marks: [{ selector: '.total' }] }, caption: 'Cart total' });
  try {
    const frame = await waitFor(() => { const f = document.querySelector('iframe'); expect(f).not.toBeNull(); return f as HTMLIFrameElement; });
    expect(screen.getByText(/it performs 4 steps here/)).toBeInTheDocument();
    const post = vi.spyOn(frame.contentWindow!, 'postMessage');
    const say = (data: object) => window.dispatchEvent(new MessageEvent('message', { data: { source: 'lola-preview', ...data }, source: frame.contentWindow, origin: 'http://preview.localhost:5555' }));
    const specs = () => post.mock.calls.map((c) => (c[0] as { spec: { from?: number; steps?: unknown[] } }).spec);
    // The app redirected to its login page: a flow starts there all the same.
    say({ type: 'ready', url: 'http://127.0.0.1:5555/login' });
    expect(specs()).toHaveLength(1);
    expect(specs()[0].from).toBeUndefined();
    // jsdom's postMessage spy accepts reactive proxies that WKWebView rejects.
    expect(structuredClone(post.mock.calls[0][0]).spec).toMatchObject({ steps, marks: [{ selector: '.total' }] });
    // Step 1 (Sign in) navigated: the next document resumes after it.
    say({ type: 'step', i: 0 });
    say({ type: 'step', i: 1 });
    say({ type: 'ready', url: 'http://127.0.0.1:5555/dashboard' });
    expect(specs()[1].from).toBe(2);
    // The goto navigated too.
    say({ type: 'step', i: 2 });
    say({ type: 'ready', url: 'http://127.0.0.1:5555/cart' });
    expect(specs()[2].from).toBe(3);
    // A step that did not work is shown as text, and nothing resumes afterwards.
    say({ type: 'prepared', found: [false], waited: false, failed: { index: 3, step: 'click Checkout', why: '<b>nothing</b> to click was found' } });
    const warning = await screen.findByText('Review step 4 couldn’t finish');
    expect(screen.queryByText(/review highlight is missing/)).toBeNull();
    await fireEvent.click(warning.closest('summary')!);
    expect(screen.getByText('click Checkout')).toBeVisible();
    expect(screen.getByText(/<b>nothing<\/b> to click was found/)).toBeVisible();
    say({ type: 'ready', url: 'http://127.0.0.1:5555/elsewhere' });
    expect(post).toHaveBeenCalledTimes(3);
    await fireEvent.click(screen.getByRole('button', {name:'Retry preparation'}));
    await waitFor(() => expect(warning).not.toBeInTheDocument());
  } finally {
    preview.close();
  }
});

it('stops resuming a flow that keeps navigating', async () => {
  const id = freshSession({ devActive: true, devUrls: ['http://shop.test'] });
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/');
  render(PreviewWorkspace);
  preview.open(id, 'http://shop.test/', { prep: { steps: [{ do: 'click', text: 'Next' }, { do: 'click', text: 'Next' }] } });
  try {
    const frame = await waitFor(() => { const f = document.querySelector('iframe'); expect(f).not.toBeNull(); return f as HTMLIFrameElement; });
    const post = vi.spyOn(frame.contentWindow!, 'postMessage');
    const say = (data: object) => window.dispatchEvent(new MessageEvent('message', { data: { source: 'lola-preview', ...data }, source: frame.contentWindow, origin: 'http://preview.localhost:5555' }));
    say({ type: 'ready', url: 'http://127.0.0.1:5/' });
    for (let n = 0; n < 6; n++) { say({ type: 'step', i: 0 }); say({ type: 'ready', url: 'http://127.0.0.1:5/loop' }); }
    expect(post).toHaveBeenCalledTimes(3); // the first load plus two resumes, one per step
  } finally {
    preview.close();
  }
});

it('reopens a verified protected route directly and replays sign-in when the route redirects to login', async () => {
  const origin = 'http://preview.localhost:5555';
  const open = vi.mocked(PreviewService.Open).mockReset().mockResolvedValueOnce(origin + '/login').mockResolvedValueOnce(origin + '/settings').mockResolvedValueOnce(origin + '/login');
  const inline = { sessionId: 'stack', url: 'http://shop.test/login', prep: {
    steps: [{ do: 'fill', selector: '#email', value: 'review@example.test' }, { do: 'goto', path: '/settings' }],
    marks: [{selector: '#legal'}],
  }};
  const props = {inline, resumeKey:'stack-settings-reopen'};
  const frame = () => screen.getByLabelText('Preview of shop.test/login') as HTMLIFrameElement;
  const say = (data: object) => window.dispatchEvent(new MessageEvent('message', { data: {source:'lola-preview', ...data}, origin, source:frame().contentWindow }));
  const first = render(SessionPreview, props);
  await waitFor(() => expect(frame()).toHaveAttribute('src', origin + '/login'));
  say({type:'prepared', found:[true], url:origin + '/settings'});
  first.unmount();
  render(SessionPreview, props);
  await waitFor(() => expect(frame()).toHaveAttribute('src', origin + '/settings'));
  const post = vi.spyOn(frame().contentWindow!, 'postMessage');
  say({type:'ready', documentId:'restored', url:origin + '/settings'});
  say({type:'ready', documentId:'restored', url:origin + '/settings'});
  expect(post.mock.calls.filter(([m]) => m.type === 'prepare')).toHaveLength(1);
  expect(post).toHaveBeenCalledWith(expect.objectContaining({spec:expect.objectContaining({steps:undefined, marks:inline.prep.marks})}), origin);
  say({type:'ready', documentId:'expired', url:origin + '/login'});
  await waitFor(() => expect(frame()).toHaveAttribute('src', origin + '/login'));
  expect(open).toHaveBeenCalledTimes(3);
});

it('starts a shell’s agent on Send and retains newer drafts and unrelated review notes', async () => {
  const origin = 'http://preview.localhost:5555', url = 'http://localhost:3000';
  const id = freshSession({ project: 'web', location: 'main', agentState: 'shell', canOpenAgentTab: true, devUrls: [url] });
  vi.mocked(DaemonService.Sessions).mockResolvedValueOnce({ sessions: store.sessions } as never);
  const launch = vi.spyOn(store, 'openManual').mockResolvedValue({ sessionId: 'new-agent' } as never);
  vi.mocked(PreviewService.Open).mockResolvedValue(origin + '/');
  let finish!: () => void;
  vi.mocked(DaemonService.SendFeedback).mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve({ delivered: true } as never);
  }) as ReturnType<typeof DaemonService.SendFeedback>);
  const refresh = vi.spyOn(store, 'refresh').mockResolvedValue();
  render(PreviewWorkspace);
  preview.open(id, url);
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000') as HTMLIFrameElement;
    const picker = screen.getByRole('button', { name: 'Comment on element' });
    const say = (data: object) => fireEvent(window, new MessageEvent('message', {
      source: frame.contentWindow, origin, data: { source: 'lola-preview', ...data },
    }));
    expect(picker).toBeDisabled();
    await say({ type: 'ready', documentId: 'one' });
    expect(picker).toBeEnabled();
    await fireEvent.click(picker);
    expect(picker).not.toHaveAttribute('aria-pressed', 'true');
    await say({ type: 'mode', picking: true });
    expect(picker).toHaveAttribute('aria-pressed', 'true');
    await say({ type: 'pick', selector: '#title', url: origin + '/#/details' });
    const note = screen.getByRole('textbox', { name: 'Element comment' });
    await fireEvent.input(note, { target: { value: 'Change title' } });
    const calls = vi.mocked(DaemonService.SendFeedback).mock.calls.length;
    await fireEvent.keyDown(note, { key: 'Enter', metaKey: true });
    expect(DaemonService.SendFeedback).toHaveBeenCalledTimes(calls);
    expect(launch).not.toHaveBeenCalled();
    feedback.setNote(id, 'Separate code review');
    await say({ type: 'mode', picking: false });
    await fireEvent.click(picker);
    await say({ type: 'mode', picking: true });
    await say({ type: 'pick', selector: '#second', url: origin + '/settings' });
    const second = screen.getByRole('textbox', { name: 'Element comment' });
    await fireEvent.keyDown(second, { key: 'Enter', metaKey: true, shiftKey: true });
    expect(launch).not.toHaveBeenCalled();
    expect(second).toHaveFocus();
    await fireEvent.input(second, { target: { value: 'Also fix spacing' } });
    await fireEvent.keyDown(second, { key: 'Enter', metaKey: true, shiftKey: true });
    expect(launch).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ location: 'agent-tab', parentSession: id, project: 'web' }));
    await waitFor(() => expect(DaemonService.SendFeedback).toHaveBeenCalledWith({
      session: 'new-agent', comments: [], note: '', elements: [
        expect.objectContaining({ url: url + '/#/details', note: 'Change title' }),
        expect.objectContaining({ selector: '#second', note: 'Also fix spacing' }),
      ],
    }));
    feedback.addElement(id, {url, selector: '#title', note: 'A later comment'});
    finish();
    await waitFor(() => expect(refresh).toHaveBeenCalled());
    expect(feedback.elementsFor(id).map(e => e.note)).toEqual(['A later comment']);
    expect(feedback.noteFor(id)).toBe('Separate code review');
  } finally { preview.close(); launch.mockRestore(); refresh.mockRestore(); }
});

it('sends a native page comment from its original URL and ignores a retired page', async () => {
  const url = 'http://127.0.0.1:20034/cp/team', origin = new URL(url).origin;
  const id = freshSession({ devUrls: [origin] });
  vi.mocked(PreviewService.OpenNative).mockResolvedValueOnce({ url, port:'45123', token:'test-token' });
  const postMessage = vi.fn();
  vi.stubGlobal('webkit', { messageHandlers: { lolaSessionPreview: { postMessage } } });
  vi.mocked(DaemonService.SendFeedback).mockResolvedValueOnce({ queued:true } as never);
  const refresh = vi.spyOn(store, 'refresh').mockResolvedValue();
  const component = render(SessionPreview, {inline:{sessionId:id,url}});
  try {
    expect(await screen.findByLabelText('Preview of 127.0.0.1:20034/cp/team')).toBeInstanceOf(HTMLCanvasElement);
    const open = postMessage.mock.calls.map(([m]) => m).find(m => m.action === 'load');
    expect(open.route.url).toBe(url);
    const say = (message: object, instance = open.instance) => fireEvent(window, new CustomEvent('lola-external-preview', {
      detail:{id:open.id,instance,type:'picker',message:{source:'lola-preview',documentId:'blueprint',...message}},
    }));
    const picker = screen.getByRole('button',{name:'Comment on element'});
    await say({type:'ready',url}, 'retired');
    expect(picker).toBeDisabled();
    await say({type:'ready',url});
    await fireEvent.click(picker);
    expect(postMessage).toHaveBeenCalledWith(expect.objectContaining({ action:'command', origin, cmd:expect.objectContaining({type:'pick',on:true}) }));
    await say({type:'mode',picking:true});
    await say({type:'pick',url,selector:'#save'});
    const note = screen.getByRole('textbox',{name:'Element comment'});
    await fireEvent.input(note,{target:{value:'Rename the save button'}});
    await fireEvent.keyDown(note,{key:'Enter',metaKey:true,shiftKey:true});
    await waitFor(() => expect(DaemonService.SendFeedback).toHaveBeenCalledWith(expect.objectContaining({
      session:id,elements:[expect.objectContaining({url,selector:'#save',note:'Rename the save button'})],
    })));
    component.unmount();
    expect(postMessage).toHaveBeenCalledWith({id:open.id,instance:open.instance,action:'close'});
  } finally { refresh.mockRestore(); vi.unstubAllGlobals(); }
});

it('lets you type a native region comment while its screenshot is still being captured', async () => {
  const url = 'http://localhost:3000', id = freshSession({ devUrls:[url], worktree:'/w' });
  const image = '/w/.lola/images/paste-0123456789abcdef.jpg';
  const postMessage = vi.fn();
  let resolve!: (jpg: string) => void;
  const snapshot = vi.fn(() => new Promise<string>(r => resolve = r));
  vi.stubGlobal('webkit', { messageHandlers:{ lolaSessionPreview:{postMessage}, lolaSessionSnapshot:{postMessage:snapshot} } });
  vi.mocked(PreviewService.OpenNative).mockResolvedValueOnce({url,port:'80',token:'dev'});
  vi.mocked(PreviewService.SaveAnnotationImage).mockResolvedValueOnce(image);
  render(SessionPreview, {inline:{sessionId:id,url}});
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000');
    vi.spyOn(frame, 'getBoundingClientRect').mockReturnValue(new DOMRect(0,0,320,200));
    const page = postMessage.mock.calls.map(([m]) => m).find(m => m.action === 'load');
    const say = (data: object) => fireEvent(window, new CustomEvent('lola-external-preview', {
      detail:{id:page.id, instance:page.instance, type:'picker', message:{source:'lola-preview', documentId:'one', ...data}},
    }));
    await say({type:'ready', url});
    await fireEvent.click(screen.getByRole('button', {name:'Comment on element'}));
    await say({type:'mode', picking:true});
    const surface = screen.getByRole('button', {name:'Place preview annotation'});
    surface.setPointerCapture = vi.fn();
    vi.spyOn(surface, 'getBoundingClientRect').mockReturnValue(new DOMRect(0,0,320,200));
    const pointer = (type: string, x: number) => fireEvent(surface,
      Object.assign(new MouseEvent(type, {bubbles:true, button:0, clientX:x, clientY:x}), {pointerId:1}));
    await pointer('pointermove', 10);
    await pointer('pointerdown', 10);
    await pointer('pointermove', 80);
    const hover = postMessage.mock.calls.map(([m]) => m.cmd).filter(cmd => cmd?.type === 'hover-at');
    expect(hover.map(cmd => [cmd.x, cmd.y])).toEqual([[10,10], [undefined,undefined]]);
    expect(snapshot).not.toHaveBeenCalled();
    await pointer('pointerup', 80);
    await say({type:'pick', url, selector:'#section', rect:{x:0,y:0,w:320,h:200}});
    const field = screen.getByRole('textbox', {name:'Element comment'});
    await fireEvent.input(field, {target:{value:'More room here'}});
    expect(snapshot).toHaveBeenCalledExactlyOnceWith({id:page.id, instance:page.instance, crop:{x:10/320,y:10/200,w:70/320,h:70/200}});
    expect(screen.getByRole('button', {name:'Save'})).toBeDisabled();
    resolve('jpeg');
    await screen.findByText('Selected section screenshot');
    expect(field).toHaveValue('More room here');
    await fireEvent.click(screen.getByRole('button', {name:'Save'}));
    expect(feedback.elementsFor(id)).toMatchObject([{selector:'#section',note:'More room here',screenshot:image,mark:{kind:'area'}}]);
  } finally { feedback.clear(id); vi.unstubAllGlobals(); }
});

it('keeps annotations after a failed launch and reuses a live agent tab on retry', async () => {
  const id = freshSession({ agentState: 'shell', canOpenAgentTab: true });
  const owner = store.sessions[0];
  const draft = { url: 'http://localhost:3000', selector: '#title', note: 'Change the title' };
  const launch = vi.spyOn(store, 'openManual').mockResolvedValue(undefined);
  const refresh = vi.spyOn(store, 'refresh').mockResolvedValue();
  const sessions = vi.mocked(DaemonService.Sessions);
  const send = vi.mocked(DaemonService.SendFeedback);
  const before = send.mock.calls.length;
  try {
    feedback.addElement(id, draft);
    sessions.mockResolvedValueOnce({ sessions: [owner,
      { id: 'gone', agentTabParent: id, agentState: 'exited' },
      { id: 'unrelated', agentTabParent: 'other', agentState: 'idle' },
    ] } as never);
    expect(await feedback.send(id, feedback.elementsFor(id))).toBe(false);
    expect(feedback.elementsFor(id)).toEqual([draft]);
    expect(send).toHaveBeenCalledTimes(before);
    sessions.mockResolvedValueOnce({ sessions: [owner, { id: 'live', agentTabParent: id, agentState: 'working' }] } as never);
    send.mockResolvedValueOnce({ queued: true } as never);
    expect(await feedback.send(id, feedback.elementsFor(id))).toBe(true);
    expect(send).toHaveBeenLastCalledWith(expect.objectContaining({ session: 'live', elements: [draft] }));
    expect(launch).toHaveBeenCalledTimes(1);
    expect(feedback.elementsFor(id)).toEqual([]);
  } finally { feedback.clear(id); launch.mockRestore(); refresh.mockRestore(); }
});

it('revives the original agent when its preview outlives it', async () => {
  const id = freshSession({ agentState: 'exited' });
  const revive = vi.spyOn(store, 'revive').mockResolvedValue({} as never);
  try {
    expect(await ssh.previewFeedbackTarget(id)).toBe(id);
    expect(revive).toHaveBeenCalledExactlyOnceWith(id);
  } finally { revive.mockRestore(); }
});

it('sends the selected section screenshot with its DOM reference, note and additional images', async () => {
  const url = 'http://localhost:3000', origin = 'http://preview.localhost:5555', root = '/scratch/session';
  const id = freshSession({ devUrls: [url], worktree: '/checkout', attachmentRoot: root });
  const first = root + '/.lola/images/paste-aaaa.png', second = root + '/.lola/images/paste-bbbb.jpg';
  const section = root + '/.lola/images/paste-cccc.jpg';
  const snapshot = vi.fn().mockResolvedValue('section-jpeg');
  vi.stubGlobal('webkit', { messageHandlers: { lolaAnnotationSnapshot: { postMessage: snapshot } } });
  vi.mocked(PreviewService.SaveAnnotationImage).mockResolvedValueOnce(section);
  const thumb = 'data:image/jpeg;base64,AA';
  vi.mocked(PreviewService.Open).mockResolvedValue(origin);
  let finish!: () => void;
  talkSvc.AttachClipboardImage.mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve({ path: first, thumb });
  }));
  talkSvc.AttachImageFile.mockResolvedValueOnce({ path: second, thumb }).mockRejectedValueOnce(new Error('Image unreadable'));
  vi.mocked(DaemonService.SendFeedback).mockResolvedValueOnce({ queued: true } as never);
  const refresh = vi.spyOn(store, 'refresh').mockResolvedValue();
  render(PreviewWorkspace);
  preview.open(id, url);
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000') as HTMLIFrameElement;
    const say = (data: object) => fireEvent(window, new MessageEvent('message', {
      source: frame.contentWindow, origin, data: { source: 'lola-preview', ...data },
    }));
    await say({ type: 'ready', documentId: 'one' });
    await fireEvent.click(screen.getByRole('button', { name: 'Comment on element' }));
    await say({ type: 'mode', picking: true });
    vi.spyOn(frame, 'getBoundingClientRect').mockReturnValue(new DOMRect(100, 50, 800, 600));
    await fireEvent.click(screen.getByRole('button', { name: 'Place preview annotation' }));
    await say({ type: 'pick', documentId: 'one', selector: '#picked', url: origin, html: '<section id="picked">Brands</section>',
      text: 'Brands', rect: { x: 20, y: -10, w: 300, h: 110 } });
    expect(snapshot).toHaveBeenCalledExactlyOnceWith({ x: 120, y: 50, w: 300, h: 100, viewport: innerWidth });
    expect(PreviewService.SaveAnnotationImage).toHaveBeenCalledWith(root, 'section-jpeg');
    await screen.findByText('Selected section screenshot');
    const dialog = screen.getByRole('dialog', { name: 'Element comment' });
    const field = within(dialog).getByRole('textbox'), send = within(dialog).getByRole('button', {name:'Save'});
    await fireEvent.paste(field, { clipboardData: { getData: () => '', items: [{type:'image/png'}] } });
    expect(talkSvc.AttachClipboardImage).toHaveBeenCalledWith(root);
    const drop = (target: string, files: string[]) => (window as any)._wails.dispatchWailsEvent({ name: 'files:dropped', data: { target, files } });
    drop('other-editor', ['/tmp/unrelated.png']);
    drop(dialog.id, ['/tmp/design.jpg', '/tmp/broken.png']);
    expect(talkSvc.AttachImageFile.mock.calls.slice(-2)).toEqual([[root, '/tmp/design.jpg'], [root, '/tmp/broken.png']]);
    await within(dialog).findByText('Image unreadable');
    await fireEvent.click(within(dialog).getByRole('button', { name: 'Remove image 3' }));
    expect(send).toBeDisabled();
    finish();
    await waitFor(() => expect(send).toBeEnabled()); // Images alone are a valid comment.
    expect(await fireEvent.paste(field, { clipboardData: { getData: () => 'ordinary words' } })).toBe(true);
    await fireEvent.input(field, { target: { value: 'Match this design' } });
    await fireEvent.click(send);
    const toolbarButton = screen.getByRole('button', {name:'Comment on element'});
    expect(toolbarButton).toHaveFocus();
    await fireEvent.keyDown(toolbarButton, {key:'Enter', metaKey:true, shiftKey:true});
    expect(DaemonService.SendFeedback).toHaveBeenCalledWith({
      session: id, comments: [], note: '', elements: [expect.objectContaining({ selector: '#picked', text: 'Brands', html: '<section id="picked">Brands</section>',
        note: ['Match this design', 'Selected section screenshot at comment time:', section, first, second].join('\n') })],
    });
    expect(ssh.view(id).sentThumbs.get(first)).toBe(thumb);
  } finally { preview.close(); refresh.mockRestore(); vi.unstubAllGlobals(); }
});

it('drops a screenshot from a previous page and lets a comment through if capture fails', async () => {
  const url = 'http://localhost:3000', origin = 'http://preview.localhost:5555';
  const id = freshSession({ devUrls: [url], worktree: '/checkout' });
  let finish!: (jpg: string) => void;
  const snapshot = vi.fn().mockImplementationOnce(() => new Promise<string>(resolve => { finish = resolve; }))
    .mockRejectedValueOnce(new Error('capture unavailable'));
  vi.stubGlobal('webkit', { messageHandlers: { lolaAnnotationSnapshot: { postMessage: snapshot } } });
  vi.mocked(PreviewService.Open).mockResolvedValue(origin);
  const save = vi.mocked(PreviewService.SaveAnnotationImage).mockClear();
  render(SessionPreview, { inline: { sessionId: id, url } });
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000') as HTMLIFrameElement;
    vi.spyOn(frame, 'getBoundingClientRect').mockReturnValue(new DOMRect(20, 20, 500, 300));
    const say = (documentId: string, data: object) => fireEvent(window, new MessageEvent('message', {
      source: frame.contentWindow, origin, data: { source: 'lola-preview', documentId, ...data },
    }));
    const pick = async (doc: string) => {
      await say(doc, { type: 'ready' });
      await fireEvent.click(screen.getByRole('button', {name:'Comment on element'}));
      await say(doc, { type: 'mode', picking:true });
      await fireEvent.click(screen.getByRole('button', {name:'Place preview annotation'}));
      await say(doc, { type: 'pick', selector: '#' + doc, url: origin, rect: {x:0,y:10,w:150,h:50} });
    };
    await pick('first');
    expect(snapshot).toHaveBeenCalledOnce();
    expect(screen.queryByRole('dialog', {name:'Element comment'})).toBeNull();
    await say('second', { type: 'ready' });
    finish('obsolete');
    await pick('second');
    await fireEvent.input(await screen.findByRole('textbox', {name:'Element comment'}), {target:{value:'Reduce the gap'}});
    await fireEvent.click(screen.getByRole('button', {name:'Save'}));
    expect(snapshot).toHaveBeenCalledTimes(2);
    expect(save).not.toHaveBeenCalled();
    expect(feedback.elementsFor(id)).toEqual([expect.objectContaining({selector:'#second', note:'Reduce the gap', screenshot:undefined})]);
  } finally { feedback.clear(id); vi.unstubAllGlobals(); }
});

it('shows dev page loading through proxy startup, document navigation and a failed reload', async () => {
  const url = 'http://shop.test', origin = 'http://preview.localhost:5555';
  const sessionId = freshSession({ devUrls: [url] });
  let resolveOpen!: (value: string) => void;
  const open = vi.mocked(PreviewService.Open).mockImplementationOnce(() => new Promise<string>(resolve => {
    resolveOpen = resolve;
  }) as ReturnType<typeof PreviewService.Open>);
  const view = render(SessionPreview, { inline: { sessionId, url } });
  const bar = () => screen.queryByRole('progressbar', { name: 'Loading page' });
  expect(bar()).toBeVisible();
  expect(bar()).not.toHaveAttribute('aria-valuenow');
  resolveOpen(origin + '/');
  const frame = await screen.findByLabelText('Preview of shop.test') as HTMLIFrameElement;
  await fireEvent.load(frame);
  expect(bar()).toBeNull();
  const say = (data: object) => fireEvent(window, new MessageEvent('message', {
    origin, source: frame.contentWindow, data: { source: 'lola-preview', documentId: 'page', ...data },
  }));
  await say({ type: 'ready', url: origin + '/' });
  await say({ type: 'page-loading', loading: true, documentId: 'stale' });
  expect(bar()).toBeNull();
  await say({ type: 'page-loading', loading: true });
  expect(bar()).toBeVisible();
  await fireEvent.load(frame);
  expect(bar()).toBeNull();
  open.mockRejectedValueOnce(new Error('server offline'));
  view.component.reloadPage();
  await screen.findByRole('alert');
  expect(bar()).toBeNull();
});

it('removes a parked preview when its stack stops advertising the origin', async () => {
  const url = 'http://shop.test', id = freshSession({ apps: [{ name: 'shop', devUrls: [url] }] });
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost:5555/settings');
  render(SessionPreview, { inline: { sessionId: id, url: url + '/settings' }, active: false });
  await screen.findByLabelText('Preview of shop.test/settings');
  store.sessions = [];
  expect(await screen.findByRole('alert')).toHaveTextContent('no longer reports this dev server');
  expect(document.querySelector('iframe')).toBeNull();
});

it('hides Open preview when dev stops even with a saved preview for this session', async () => {
  const url = 'http://localhost:3000';
  const id = freshSession({ devActive: true, devCommands: ['vite'], devUrls: [url] });
  preview.open(id, url);
  preview.visible = false;
  try {
    render(SessionSide, { sessionId: id });
    expect(screen.getByRole('button', { name: 'Open preview' })).toBeVisible();
    store.sessions = store.sessions.map(session => ({ ...session, devActive: false }));
    expect(await screen.findByRole('button', { name: 'Start dev' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Open preview' })).toBeNull();
  } finally {
    preview.close();
  }
});

it('keeps duplicate pages live and targets toolbar actions at the selected route', async () => {
  vi.stubGlobal('innerWidth', 1440);
  const url = 'http://localhost:20000', origin = 'http://preview.localhost:5555';
  const id = freshSession({ devActive: true, devCommands: ['vite'], devUrls: [url] });
  const open = vi.mocked(PreviewService.Open).mockClear().mockResolvedValue(origin + '/');
  const external = vi.spyOn(store, 'openURL').mockResolvedValue();
  const sidebar = within(render(SessionSide, { sessionId: id }).container);
  render(PreviewWorkspace);
  expect(sidebar.queryByRole('button', { name: 'Open preview' })).toBeNull();
  const server = sidebar.getByRole('button', { name: 'localhost:20000' });
  server.focus();
  await fireEvent.click(server);
  try {
    const dialog = within(screen.getByRole('dialog', { name: 'Preview' }));
    const activeFrame = () => within(dialog.getByRole('tabpanel')).getByLabelText('Preview of localhost:20000');
    const first = await screen.findByLabelText('Preview of localhost:20000') as HTMLIFrameElement;
    await fireEvent(window, new MessageEvent('message', { source: first.contentWindow, origin,
      data: { source: 'lola-preview', type: 'location', title: 'Billing', url: origin + '/billing#details', favicon: origin + '/brand.svg' },
    }));
    const billingTab = dialog.getByRole('tab', { name: 'Billing', hidden: true });
    const icon = billingTab.querySelector('img')!;
    expect(icon).toHaveAttribute('src', origin + '/brand.svg');
    await fireEvent.error(icon);
    expect(billingTab.querySelector('img')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Edit preview address' }));
    const add = screen.getByRole('button', { name: 'Open localhost:20000 in a new tab' });
    expect(add).toHaveTextContent(/^localhost:20000$/);
    await fireEvent.click(add);
    const second = activeFrame();
    expect(first).not.toBe(second);
    await fireEvent.click(screen.getByRole('button', { name: 'Mobile' }));
    expect(second.getAttribute('style')).toContain('390px');
    await fireEvent.click(dialog.getByRole('button', { name: 'close' }));
    expect(screen.queryByRole('dialog', { name: 'Preview' })).toBeNull();
    expect(server).toHaveFocus();
    expect(first).toBeInTheDocument();
    expect(second).not.toBeVisible();
    const reopen = sidebar.getByRole('button', { name: 'Open preview' });
    reopen.focus();
    await fireEvent.click(reopen);
    // A dialog takes focus on its own box, not on whichever control comes first.
    expect(screen.getByRole('dialog', { name: 'Preview' })).toHaveFocus();
    expect(activeFrame()).toBe(second);
    expect(second.getAttribute('style')).toContain('390px');
    await fireEvent.click(screen.getByRole('tab', { name: 'Billing' }));
    expect(activeFrame()).toBe(first);
    expect(first.getAttribute('style')).toContain('100%');
    expect(open).toHaveBeenCalledTimes(2);
    await fireEvent.click(screen.getByRole('button', { name: 'Open in external browser' }));
    expect(external).toHaveBeenCalledWith(url + '/billing#details');
    await fireEvent.click(screen.getByRole('button', { name: 'Reload' }));
    expect(open).toHaveBeenLastCalledWith(id, url + '/billing#details');
    await fireEvent.keyDown(screen.getByRole('tab', { name: 'Billing' }), { key: 'ArrowDown' });
    const selected = within(screen.getByRole('tablist', { name: 'Open pages' })).getByRole('tab', { selected: true });
    expect(selected).toHaveFocus();
    await fireEvent.keyDown(selected, { key: 'Delete' });
    expect(second).not.toBeInTheDocument();
    expect(preview.tabs).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Page sidebar' })).toHaveFocus();
    await fireEvent.click(screen.getByRole('button', { name: 'Page sidebar' }));
    await fireEvent.keyDown(dialog.getByRole('tab', { selected: true }), { key: 'Delete' });
    expect(first).not.toBeInTheDocument();
    expect(sidebar.queryByRole('button', { name: 'Open preview' })).toBeNull();
  } finally {
    vi.unstubAllGlobals();
    external.mockRestore();
    preview.close();
  }
});

it('navigates to /cp in place, follows the sign-in redirect, and switches stack origins', async () => {
  const site = 'https://shop.test', api = 'http://localhost:8000';
  const id = freshSession({ apps: [{ name: 'site', devUrls: [site] }, { name: 'api', devUrls: [api] }] });
  const proxy = 'http://preview.localhost:5555';
  const open = vi.mocked(PreviewService.Open).mockClear().mockImplementation((_, url) => {
    const { pathname, search, hash } = new URL(url);
    return Promise.resolve(proxy + pathname + search + hash) as ReturnType<typeof PreviewService.Open>;
  });
  render(PreviewWorkspace);
  preview.open(id, site, { prep: { steps: [{ do: 'click', text: 'Prepare' }] } });
  const edit = () => fireEvent.click(screen.getByRole('button', { name: 'Edit preview address' }));
  const submit = async (value: string) => {
    const input = screen.getByRole('combobox', { name: 'Preview address' });
    await fireEvent.input(input, { target: { value } });
    await fireEvent.click(screen.getByRole('button', { name: 'Go' }));
  };
  try {
    const original = await screen.findByLabelText('Preview of shop.test');
    await edit();
    await submit('file:///tmp/example');
    expect(await screen.findByRole('alert')).toHaveTextContent('website address');
    expect(open).toHaveBeenCalledTimes(1);
    expect(original).toBeInTheDocument();

    await submit('/cp');
    await waitFor(() => expect(document.querySelector('iframe')).toHaveAttribute('src', proxy + '/cp'));
    const frame = document.querySelector('iframe')!;
    const post = vi.spyOn(frame.contentWindow!, 'postMessage');
    await fireEvent(window, new MessageEvent('message', { source: frame.contentWindow, origin: proxy,
      data: { source: 'lola-preview', type: 'ready', documentId: 'login', url: proxy + '/cp/auth/login' },
    }));
    expect(post.mock.calls.some(([data]) => data.type === 'prepare')).toBe(false);
    expect(screen.getByRole('button', { name: 'Edit preview address' })).toHaveTextContent(site + '/cp/auth/login');
    await fireEvent.click(screen.getByRole('button', { name: 'Mobile' }));

    await edit();
    await submit('localhost:8000/status?debug=1#health');
    expect(preview.tabs).toHaveLength(1);
    expect(open).toHaveBeenLastCalledWith(id, api + '/status?debug=1#health');
    expect(preview.request).toMatchObject({ url: api + '/status?debug=1#health', prep: { device: 'mobile' } });
    expect(preview.request?.prep?.steps).toBeUndefined();
    expect(await screen.findByLabelText('Preview of localhost:8000/status?debug=1#health')).toHaveStyle({ width: '390px' });
    await fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(open).toHaveBeenLastCalledWith(id, site + '/cp/auth/login');
    await fireEvent.click(screen.getByRole('button', { name: 'Back' }));
    expect(open).toHaveBeenLastCalledWith(id, site);
    expect(screen.getByRole('button', { name: 'Back' })).toBeDisabled();

    const postMessage = vi.fn();
    vi.stubGlobal('webkit', { messageHandlers: { lolaExternalPreview: { postMessage } } });
    const tab = preview.tabs[preview.active];
    await edit();
    await submit('sushi.dev');
    expect(preview.tabs).toHaveLength(1);
    expect(postMessage).toHaveBeenCalledWith({ action: 'load', id: tab.id, url: 'https://sushi.dev/' });
    await edit();
    await submit('example.org/docs');
    expect(postMessage).toHaveBeenCalledWith({ action: 'load', id: tab.id, url: 'https://example.org/docs' });
    await edit();
    await submit('localhost:8000/login');
    expect(open).toHaveBeenLastCalledWith(id, api + '/login');
    expect(preview.request?.external).toBeFalsy();
  } finally {
    preview.close();
    vi.unstubAllGlobals();
  }
});

it('opens dev and external new-tab links in Preview, keeping the source page live', async () => {
  const site = 'https://shop.test', proxy = 'http://preview.localhost:5555';
  const id = freshSession({ devUrls: [site] });
  const open = vi.mocked(PreviewService.Open).mockClear().mockResolvedValue(proxy + '/');
  const postMessage = vi.fn();
  vi.stubGlobal('webkit', { messageHandlers: { lolaExternalPreview: { postMessage } } });
  render(PreviewWorkspace);
  preview.open(id, site);
  try {
    const frame = await screen.findByLabelText('Preview of shop.test') as HTMLIFrameElement;
    const message = (data: object) => fireEvent(window, new MessageEvent('message', {
      source: frame.contentWindow, origin: proxy, data: { source: 'lola-preview', documentId: 'shop', ...data },
    }));
    await message({ type: 'ready', url: proxy + '/' });
    await message({ type: 'new-tab', url: proxy + '/cart?items=2#summary' });
    expect(preview.request?.url).toBe(site + '/cart?items=2#summary');
    expect(open).toHaveBeenLastCalledWith(id, preview.request?.url);
    preview.select(0);
    await waitFor(() => expect(frame).toBeVisible());
    const docs = 'https://docs.example.org/guide';
    await message({ type: 'new-tab', documentId: 'stale', url: docs });
    expect(preview.tabs).toHaveLength(2);
    await message({ type: 'new-tab', url: docs });
    const tab = preview.tabs[preview.active];
    expect(tab.request.external).toBe(true);
    expect(postMessage).toHaveBeenCalledWith({ action: 'load', id: tab.id, url: docs });
    expect(open).toHaveBeenCalledTimes(2);
    const progress = (loading: boolean, fraction: number) => fireEvent(window, new CustomEvent('lola-external-preview', {
      detail: { id: tab.id, type: 'progress', loading, fraction },
    }));
    const bar = () => screen.queryByRole('progressbar', { name: 'Loading page' });
    await progress(true, 0.42);
    expect(bar()).toHaveAttribute('aria-valuenow', '42');
    preview.select(0);
    await waitFor(() => expect(screen.queryByRole('progressbar', { name: 'Loading page', value: { now: 42 } })).toBeNull());
    preview.select(preview.tabs.indexOf(tab));
    await waitFor(() => expect(bar()).toHaveAttribute('aria-valuenow', '42'));
    await progress(false, 1);
    expect(bar()).toBeNull();
    window.dispatchEvent(new CustomEvent('lola-external-preview', { detail: {
      id: tab.id, type: 'location', url: docs + '/second', title: 'Second page', back: true,
    } }));
    const back = screen.getByRole('button', { name: 'Back' });
    await waitFor(() => expect(back).toBeEnabled());
    await fireEvent.click(back);
    expect(postMessage).toHaveBeenCalledWith({ action: 'back', id: tab.id });
    expect(frame).toBeInTheDocument();
  } finally {
    preview.close();
    cleanup();
    vi.unstubAllGlobals();
  }
});

it('edits a staged label inline and sends its revised text alongside the drawings', async () => {
  const origin = 'http://preview.localhost:5555', url = 'http://localhost:3000';
  const id = freshSession({ devUrls: [url], worktree: '/w' });
  const snapshot = vi.fn().mockResolvedValue('marked-image');
  const path = '/w/.lola/images/paste-0123456789abcdef.jpg';
  vi.stubGlobal('webkit', {messageHandlers:{lolaAnnotationSnapshot:{postMessage:snapshot}}});
  const regionPath = '/w/.lola/images/paste-1111111111111111.jpg';
  vi.mocked(PreviewService.SaveAnnotationImage).mockResolvedValueOnce(path).mockResolvedValueOnce(regionPath);
  vi.mocked(PreviewService.Open).mockResolvedValue(origin);
  vi.mocked(DaemonService.SendFeedback).mockResolvedValueOnce({ queued: true } as never);
  const refresh = vi.spyOn(store, 'refresh').mockResolvedValue();
  const calls = vi.mocked(DaemonService.SendFeedback).mock.calls.length;
  render(SessionPreview, { inline: {sessionId: id, url} });
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000') as HTMLIFrameElement;
    vi.spyOn(frame, 'getBoundingClientRect').mockReturnValue(new DOMRect(100, 50, 800, 600));
    const post = vi.spyOn(frame.contentWindow!, 'postMessage');
    const say = (data: object) => fireEvent(window, new MessageEvent('message', {
      source: frame.contentWindow, origin, data: {source:'lola-preview', documentId:'test-page', ...data},
    }));
    await say({type:'ready', url:origin});
    const button = (name: string) => screen.getByRole('button', { name });
    const place = async (name: string) => {
      await fireEvent.click(button(name));
      await say({type:'mode', picking:true});
      const surface = button('Place preview annotation');
      Object.defineProperties(surface, {clientWidth: {value: 800}, clientHeight: {value: 600}});
      await fireEvent.wheel(surface, {clientX:160, clientY:85, deltaY:45});
      expect(post).toHaveBeenLastCalledWith({
        target:'lola-preview', type:'scroll-at', documentId:'test-page', x:60, y:35, dx:0, dy:45, mode:0,
      }, origin);
      await fireEvent.click(surface); // Keyboard placement at the visible center.
      const arrow = name === 'Draw arrow' ? {tail:'5.1 PPH 1 Projektvorbereitung', tip:'iframe#proposal', embedded:true} : undefined;
      await say({type:'pick', selector:arrow ? 'iframe#proposal' : '#delivery', arrow, url:origin, rect:{x:0,y:0,w:50,h:50}});
      await say({type:'mode', picking:false});
    };
    await place('Draw arrow');
    expect(snapshot).toHaveBeenCalledOnce();
    await waitFor(() => expect(PreviewService.SaveAnnotationImage).toHaveBeenCalledWith('/w', 'marked-image'));
    expect(screen.queryByRole('textbox', {name:'Element comment'})).toBeNull();
    await place('Draw rectangle');
    expect(feedback.elementsFor(id).map(e => e.mark?.kind)).toEqual(['arrow', 'area']);
    await place('Draw freehand');
    const tracking = post.mock.calls.map(([m]) => m).findLast(m => m.type === 'comment-anchors' && m.anchors.length === 3);
    await say({type:'comment-bounds', revision:tracking.revision, rects:[{number:3,x:25,y:10,w:24,h:12}]});
    const stroke = button('Move annotation 3');
    stroke.focus();
    await fireEvent.keyDown(stroke, {key:'Backspace'});
    expect(feedback.elementsFor(id).map(e => e.mark?.kind)).toEqual(['arrow', 'area']);
    await place('Place text label');
    const label = screen.getByRole('textbox', {name:'Text label'});
    expect(screen.queryByRole('dialog', {name:'Element comment'})).toBeNull();
    await fireEvent.input(label, {target:{value:'Shipping'}});
    await fireEvent.keyDown(label, {key:'Enter'});
    const anchors = post.mock.calls.map(([m]) => m).findLast(m => m.type === 'comment-anchors' && m.anchors.length === 3);
    await say({type:'comment-bounds', revision:anchors.revision, rects:[{number:3,x:25,y:10,w:1,h:1}]});
    await fireEvent.dblClick(screen.getByText('Shipping'));
    const reopened = screen.getByRole('textbox', {name:'Text label'});
    expect(reopened).toHaveFocus();
    expect(reopened).toHaveValue('Shipping');
    expect(screen.queryByRole('dialog', {name:'Element comment'})).toBeNull();
    expect(screen.queryByRole('button', {name:'Live comment 3'})).toBeNull();
    await fireEvent.input(reopened, {target:{value:'Delivery options'}});
    expect(DaemonService.SendFeedback).toHaveBeenCalledTimes(calls);
    await fireEvent.click(button('Send feedback (3)'));
    expect(DaemonService.SendFeedback).toHaveBeenLastCalledWith(expect.objectContaining({
      session:id, elements:[
        expect.objectContaining({selector:'iframe#proposal', annotation:expect.stringContaining('Arrow starts at: 5.1 PPH 1 Projektvorbereitung\nArrow points to: iframe#proposal'), note:expect.stringContaining(path)}),
        expect.objectContaining({annotation:expect.stringContaining('Rectangle at'), note:expect.stringContaining(regionPath)}),
        expect.objectContaining({selector:':root', annotation:expect.stringContaining('Position anchor: #delivery\nLabel: Delivery options'), note:'Delivery options'}),
      ],
    }));
    await waitFor(() => expect(feedback.elementsFor(id)).toHaveLength(0));
  } finally { feedback.clear(id); refresh.mockRestore(); vi.unstubAllGlobals(); }
});

it('confirms clearing preview feedback and keeps the session’s diff drafts', async () => {
  const url = 'http://localhost:3000', id = freshSession({ devUrls: [url] });
  vi.mocked(PreviewService.Open).mockResolvedValue('http://preview.localhost');
  const add = () => feedback.addElement(id, { selector: '#price', url, note: 'Check price' });
  feedback.setNote(id, 'Review the diff too');
  add();
  render(SessionPreview, { inline: { sessionId: id, url } });
  render(ConfirmDialog);
  const button = (name: string) => screen.getByRole('button', { name });
  try {
    await fireEvent.click(button('Clear all'));
    await fireEvent.click(button('Cancel'));
    expect(feedback.elementsFor(id)).toHaveLength(1);
    const escape = () => fireEvent.keyDown(button('Clear all'), { key: 'Escape' });
    await escape();
    expect(screen.getByText(/again to clear preview feedback/)).toBeVisible();
    expect(feedback.elementsFor(id)).toHaveLength(1);
    await fireEvent.keyDown(button('Clear all'), { key:'Escape', repeat:true });
    expect(feedback.elementsFor(id)).toHaveLength(1);
    await escape();
    expect(feedback.elementsFor(id)).toHaveLength(0);
    add();
    await fireEvent.click(await screen.findByRole('button', {name:'Clear all'}));
    await fireEvent.click(button('Clear feedback'));
    expect(feedback.elementsFor(id)).toHaveLength(0);
    expect(feedback.noteFor(id)).toBe('Review the diff too');
  } finally { feedback.clear(id); }
});

it('asks about the picked element and follows up in its preview tab without sending review feedback', async () => {
  const url = 'http://localhost:3000/orders', origin = 'http://preview.localhost:5555';
  const id = freshSession({devUrls:[url]});
  vi.mocked(PreviewService.Open).mockResolvedValue(origin + '/orders');
  const ask = vi.mocked(PreviewService.AskQuestion);
  ask.mockResolvedValueOnce('This is the due date.').mockRejectedValueOnce(new Error('Helper unavailable')).mockResolvedValueOnce('**Yes.** See `Order.vue:42`.');
  const send = vi.mocked(DaemonService.SendFeedback).mock.calls.length;
  render(PreviewWorkspace);
  preview.open(id, url);
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000/orders') as HTMLIFrameElement;
    const say = (data: object) => fireEvent(window, new MessageEvent('message', {
      source:frame.contentWindow, origin, data:{source:'lola-preview',...data},
    }));
    await say({type:'ready', documentId:'orders'});
    await fireEvent.click(screen.getByRole('button',{name:'Comment on element'}));
    await say({type:'mode',picking:true});
    await say({type:'pick',selector:'#due',url:origin + '/orders?token=private',text:'01.12.2026',html:'<span>secret markup</span>'});
    await fireEvent.input(screen.getByRole('textbox',{name:'Element comment'}), {target:{value:'What does this mean?'}});
    await fireEvent.click(screen.getByRole('button',{name:'Ask in chat'}));
    expect(await screen.findByText('This is the due date.')).toBeVisible();
    const [session, question, context] = ask.mock.calls.at(-1)!;
    expect([session, question]).toEqual([id,'What does this mean?']);
    expect(JSON.parse(context)).toMatchObject({origin:'http://localhost:3000',canHandoff:true});
    expect(JSON.parse(context).selection).toEqual({selector:'#due',text:'01.12.2026',path:'/orders'});
    expect(context).not.toMatch(/secret markup|token=private/);
    const field = screen.getByRole('textbox',{name:'Quick chat question'});
    await fireEvent.input(field,{target:{value:'Is that December?'}});
    await fireEvent.keyDown(field,{key:'Enter'});
    expect(await screen.findByRole('alert')).toHaveTextContent('Helper unavailable');
    expect(field).toHaveValue('Is that December?');
    await fireEvent.click(screen.getByRole('button',{name:'Ask'}));
    expect(await screen.findByText('Yes.')).toBeVisible();
    expect(screen.getByText('Yes.').closest('strong')).toBeTruthy();
    expect(screen.getByRole('log').querySelector('[data-rich] code')).toHaveTextContent('Order.vue:42');
    expect(screen.getByRole('log')).toContainElement(screen.getByRole('button',{name:'Continue in Conversation'}));
    expect(JSON.parse(ask.mock.calls.at(-1)![2]).history[0].answer).toBe('This is the due date.');
    const view = ssh.view(id);
    view.agentDraft = 'Keep the existing date format.';
    view.runDefault = true;
    await fireEvent.input(field,{target:{value:'Please update the label.'}});
    const calls = talkSvc.Say.mock.calls.length;
    const handoff = () => fireEvent.click(screen.getByRole('button',{name:'Continue in Conversation'}));
    await handoff();
    const panel = screen.getByRole('complementary',{name:'Coding agent conversation'});
    const composer = panel.querySelector<HTMLTextAreaElement>('[data-action-zone] textarea')!;
    const draft = composer.value;
    for (const part of ['/orders','#due','01.12.2026','What does this mean?','This is the due date.','Is that December?','Yes.','Please update the label.','Keep the existing date format.']) {
      expect(draft).toContain(part);
    }
    expect(draft).not.toMatch(/secret markup|token=private/);
    await waitFor(() => expect(composer).toHaveFocus());
    expect(view.runDefault).toBe(false);
    expect(talkSvc.Say).toHaveBeenCalledTimes(calls);
    await fireEvent.click(screen.getByRole('button',{name:'Quick chat'}));
    await handoff();
    expect(view.agentDraft).toBe(draft);
    await fireEvent.keyDown(screen.getByRole('complementary',{name:'Coding agent conversation'}).querySelector('textarea')!,{key:'Enter'});
    await waitFor(() => expect(talkSvc.Say).toHaveBeenCalledWith(expect.objectContaining({session:id,text:draft})));
    expect(feedback.elementsFor(id)).toHaveLength(0);
    expect(DaemonService.SendFeedback).toHaveBeenCalledTimes(send);
  } finally { preview.close(); }
});

it('opens the coding session conversation beside its preview and releases it on close', async () => {
  const url = 'http://localhost:3000', id = freshSession({devUrls:[url]});
  render(PreviewWorkspace);
  preview.open(id, url);
  try {
    await fireEvent.click(await screen.findByRole('button',{name:'Conversation'}));
    const panel = screen.getByRole('complementary',{name:'Coding agent conversation'});
    const composer = panel.querySelector<HTMLTextAreaElement>('[data-action-zone] textarea')!;
    await fireEvent.input(composer,{target:{value:'Show me the changes'}});
    await fireEvent.keyDown(composer,{key:'Enter'});
    await waitFor(() => expect(talkSvc.Say).toHaveBeenCalledWith(expect.objectContaining({session:id,text:'Show me the changes'})));
    expect(preview.conversationSession).toBe(id);
    await fireEvent.click(within(panel).getByRole('button',{name:'Close chat sidebar'}));
    expect(preview.conversationSession).toBe('');
    expect(preview.visible).toBe(true);
  } finally { preview.close(); }
});

it('uses Escape on the open comment before clearing feedback or closing Preview', async () => {
  const url = 'http://localhost:3000', origin = 'http://preview.localhost:5555';
  const id = freshSession({devUrls:[url]});
  vi.mocked(PreviewService.Open).mockResolvedValue(origin + '/');
  render(PreviewWorkspace);
  preview.open(id, url);
  try {
    const frame = await screen.findByLabelText('Preview of localhost:3000') as HTMLIFrameElement;
    const say = (data: object) => fireEvent(window, new MessageEvent('message', {
      source:frame.contentWindow, origin, data:{source:'lola-preview',...data},
    }));
    await say({type:'ready',documentId:'one'});
    const picker = screen.getByRole('button',{name:'Comment on element'});
    const openEditor = async () => {
      await fireEvent.click(picker);
      await say({type:'mode',picking:true});
      await say({type:'pick',selector:'#hours',url:origin,text:'Offene Stunden'});
      await say({type:'mode',picking:false});
      return screen.getByRole('textbox',{name:'Element comment'});
    };
    const field = await openEditor();
    await fireEvent.keyDown(field,{key:'Escape'});
    expect(screen.queryByRole('dialog',{name:'Element comment'})).toBeNull();
    expect(picker).toHaveFocus();
    expect(preview.visible).toBe(true);
    expect(screen.queryByText(/again to (clear|close)/)).toBeNull();

    feedback.addElement(id,{url,selector:'#date',note:'Existing feedback'});
    const dirty = await openEditor();
    await fireEvent.input(dirty,{target:{value:'My unfinished comment'}});
    await fireEvent.keyDown(dirty,{key:'Escape'});
    expect(screen.getByText('Save changes?')).toBeVisible();
    expect(dirty).toHaveValue('My unfinished comment');
    await fireEvent.click(screen.getByRole('button',{name:'Discard'}));
    expect(feedback.elementsFor(id)).toHaveLength(1);
    expect(screen.queryByText(/again to (clear|close)/)).toBeNull();
    await fireEvent.keyDown(picker,{key:'Escape'});
    expect(screen.getByText(/again to clear preview feedback/)).toBeVisible();
    expect(feedback.elementsFor(id)).toHaveLength(1);
  } finally { preview.close(); feedback.clear(id); }
});

it('shows a command once, with its latest result, and joins a report that names the same command', async () => {
  const { container } = (() => {
    freshSession({ board: { checks: [{ name: 'npm test', state: 'pass', summary: '12 passed' }, { name: 'svelte-check', state: 'fail', summary: '2 errors' }] } });
    return render(OverviewChecks, { session: store.sessions[0], onJump: () => {}, tests: [
      { id: 'one', kind: 'test', label: 'Ran npm test', status: 'error', at: '' },
      { id: 'two', kind: 'test', label: 'Ran npm test', status: 'ok', at: '' },
    ] as never });
  })();
  expect(container.querySelectorAll('li')).toHaveLength(2);
  expect(screen.getByRole('button', { name: /npm test\s*12 passed\s*Completed/ })).toBeInTheDocument();
  expect(screen.getByText('Ran in this session')).toBeInTheDocument();
  expect(screen.getByText(/^Reported by/)).toBeInTheDocument();
});

it('keeps the lines of a Markdown list in the brief', () => {
  const id = freshSession({ issue: '' });
  ssh.view(id).items = [{ id: 'ask', kind: 'human', human: { origin: 'initial', text: 'Intro.\n- First\n- Second' } }] as never;
  render(SessionBrief, { sessionId: id });
  expect(screen.getByText('First')).toBeInTheDocument();
  expect(screen.getByText('Second')).toBeInTheDocument();
});

it('cannot stop dev while the daemon is down, and says why', () => {
  freshSession({ devCommands: ['npm run dev'], devActive: true });
  store.alive = false;
  render(SessionDev, { session: store.sessions[0] });
  const stop = screen.getByRole('button', { name: 'Stop dev' });
  expect(stop).toBeDisabled();
  expect(stop).toHaveAttribute('title', expect.stringMatching(/daemon is down/));
  store.alive = true;
});
