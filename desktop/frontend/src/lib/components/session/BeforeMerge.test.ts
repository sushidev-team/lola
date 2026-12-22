import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { freshSession, store } from './talk.testkit';
import { DaemonService } from '@bindings/desktop';
import BeforeMerge from './BeforeMerge.svelte';
import { confirm } from '$lib/confirm.svelte';
import { talk } from '$lib/talk.svelte';

const read = vi.mocked(DaemonService.PRReadiness);
const address = vi.mocked(DaemonService.AddressPRFeedback);
const merge = vi.mocked(DaemonService.MergePR);
const thread = (id: string) => ({ id, path:'src/app.ts', line:12, outdated:false, author:'reviewer', preview:`Finding ${id}`, url:`https://github.com/acme/app/pull/42#discussion_${id}` });
const facts = (over = {}) => ({ repo:'acme/app', number:42, url:'https://github.com/acme/app/pull/42', state:'OPEN', draft:false, mergeable:'MERGEABLE', mergeState:'CLEAN', review:'APPROVED', checks:'pass', head:'abc', threads:[], mergeMethod:'squash', mergeBlocked:'', ...over });
function mount(over = {}) { freshSession({prNumber:42,prUrl:'https://github.com/acme/app/pull/42',...over});return render(BeforeMerge,{session:store.sessions[0]}); }
beforeEach(() => {localStorage.removeItem('lola.mergeMethod'); read.mockReset(); address.mockReset(); merge.mockReset(); read.mockResolvedValue(facts());});
afterEach(() => { cleanup(); confirm.cancel(); vi.restoreAllMocks(); });

it('shows a comment summary while preserving the original thread link and feedback action', async () => {
  read.mockResolvedValue(facts({threads:[{...thread('a'),preview:'Supported by static analysis. Script executed: git diff abc',summary:'Preserve decimal points when parsing thresholds.'}]}));
  const open = vi.spyOn(store,'openURL').mockResolvedValue(undefined);
  mount();
  await fireEvent.click(await screen.findByRole('button',{name:'Open review thread: Preserve decimal points when parsing thresholds.'}));
  expect(open).toHaveBeenCalledWith('https://github.com/acme/app/pull/42#discussion_a');
  expect(screen.queryByText(/Script executed/)).toBeNull();
  expect(screen.getByText('app.ts:12')).toBeInTheDocument();
  expect(screen.getByRole('button',{name:'Ask agent to address'})).toBeEnabled();
});

it('refreshes pending summaries without hiding the original preview', async () => {
  vi.useFakeTimers();
  try {
    read.mockResolvedValueOnce(facts({threads:[thread('a')],summariesPending:true}));
    read.mockResolvedValue(facts({threads:[{...thread('a'),summary:'Preserve decimals.'}]}));
    mount();
    await vi.advanceTimersByTimeAsync(0);
    expect(screen.getByText('Finding a')).toBeInTheDocument();
    await vi.advanceTimersByTimeAsync(3000);
    expect(screen.getByText('Preserve decimals.')).toBeInTheDocument();
    await vi.advanceTimersByTimeAsync(3000);
    expect(read).toHaveBeenCalledTimes(2);
  } finally { vi.useRealTimers(); }
});

it('merges a ready PR directly using the exact displayed head', async () => {
  mount();
  expect(await screen.findByText('No blockers reported.')).toBeInTheDocument();
  expect(screen.getByRole('region', {name:'PR status'})).toBeInTheDocument();
  expect(screen.getByText('All resolved')).toBeInTheDocument();
  expect(screen.queryByRole('button',{name:'Ask agent to address'})).toBeNull();
  read.mockResolvedValue(facts({state:'MERGED'}));
  await fireEvent.click(screen.getByRole('button',{name:'Squash and merge'}));
  expect(confirm.request).toBeNull();
  expect(await screen.findByText('Merged')).toBeInTheDocument();
  expect(merge).toHaveBeenCalledExactlyOnceWith(store.sessions[0].id,42,'acme/app','abc','squash',false);
  expect(screen.queryByRole('button',{name:'Squash and merge'})).toBeNull();
});
it('previews three threads and expands older ones; queues without resolving optimistically', async () => {
  read.mockResolvedValue(facts({threads:['a','b','c','d'].map(thread)}));
  address.mockResolvedValue({item:'msg',delivered:false});
  const open=vi.spyOn(store,'openURL').mockResolvedValue(undefined);
  mount();
  await screen.findByText('4 unresolved');
  expect(screen.queryByText('Finding d')).toBeNull();
  await fireEvent.click(screen.getByRole('button',{name:'Show 1 more'}));
  await fireEvent.click(screen.getByRole('button',{name:'Open review thread: Finding d'}));
  expect(open).toHaveBeenCalledWith('https://github.com/acme/app/pull/42#discussion_d');
  await fireEvent.click(screen.getByRole('button',{name:'Ask agent to address'}));
  expect(await screen.findByRole('button', {name:'Requested'})).toBeDisabled();
  expect(screen.queryByText(/Sent to agent|Queued for agent/)).toBeNull();
  expect(address).toHaveBeenCalledWith(store.sessions[0].id,42);
  expect(screen.getByText('4 unresolved')).toBeInTheDocument();
  expect(screen.getByRole('button',{name:'Requested'})).toBeDisabled();
});
it('does not show failed reads or missing CI as a clean PR', async () => {
  read.mockRejectedValue(new Error('offline'));mount();
  await screen.findByText(/Could not refresh GitHub/);
  expect(screen.queryByText('All resolved')).toBeNull();
  read.mockResolvedValue(facts({checks:'none',review:'',mergeable:'UNKNOWN',mergeState:'UNKNOWN'}));
  await fireEvent.click(screen.getByRole('button',{name:'Retry'}));
  expect(await screen.findByText('No checks')).toBeInTheDocument();
  expect(screen.getByText('No review')).toBeInTheDocument();
  expect(screen.getByText('Confirm remaining merge requirements on GitHub.')).toBeInTheDocument();
});
it('uses app lanes and drops late responses from another PR', async () => {
  let release!: (v:ReturnType<typeof facts>)=>void;
  read.mockImplementationOnce(()=>new Promise(resolve=>release=resolve) as never);
  read.mockResolvedValueOnce(facts({number:9,checks:'fail',threads:[thread('second')]}));
  mount({stack:true,focusApp:'web',apps:[{name:'web',label:'Website',number:42},{name:'api',label:'API',number:9}]});
  expect(screen.getByRole('tab', {name:'Website #42', selected:true})).toBeInTheDocument();
  await fireEvent.click(screen.getByRole('tab',{name:'API #9'}));
  await screen.findByText('Finding second');
  release(facts());
  await waitFor(()=>expect(read).toHaveBeenCalledTimes(2));
  expect(screen.getByText('Finding second')).toBeInTheDocument();
  expect(screen.queryByText('No blockers reported.')).toBeNull();
  expect(read).toHaveBeenLastCalledWith(`${store.sessions[0].id}~api`,9);
});
it('allows retry after sending fails and hides actions for merged PRs', async () => {
  read.mockResolvedValue(facts({threads:[thread('a')]}));
  address.mockRejectedValueOnce(new Error('cannot send'));
  mount();await screen.findByText('1 unresolved');
  await fireEvent.click(screen.getByRole('button',{name:'Ask agent to address'}));
  await screen.findByText(/cannot send/);
  expect(screen.getByRole('button',{name:'Ask agent to address'})).toBeEnabled();
  read.mockResolvedValue(facts({state:'MERGED'}));
  await fireEvent.click(screen.getByRole('button',{name:'Refresh PR status'}));
  await screen.findByText('Merged');
  expect(screen.queryByRole('button',{name:'Ask agent to address'})).toBeNull();
});
it('prioritizes conflicts and exposes draft status', async () => {
  read.mockResolvedValue(facts({mergeable:'CONFLICTING',checks:'fail'}));mount();
  await screen.findByText('Resolve branch conflicts before merging.');
  read.mockResolvedValue(facts({draft:true}));
  await fireEvent.click(screen.getByRole('button',{name:'Refresh PR status'}));
  await screen.findByText('Draft · mark ready on GitHub when ready for review.');
});

it('groups feedback with independent reviewer disclosures and no repeated author labels', async () => {
  read.mockResolvedValue(facts({threads:[thread('a'), {...thread('b'), author:'another-reviewer'}, thread('c')]}));
  mount();
  const group = await screen.findByRole('region', {name:'Feedback from reviewer'});
  expect(within(group).getByText('Finding a')).toBeInTheDocument();
  expect(within(group).getByText('Finding c')).toBeInTheDocument();
  expect(within(group).queryByText('Finding b')).toBeNull();
  expect(within(group).getByLabelText('2 unresolved threads')).toBeInTheDocument();
  expect(within(screen.getByRole('region', {name:'Feedback from another-reviewer'})).getByText('Finding b')).toBeInTheDocument();
  expect(screen.getAllByText('reviewer')).toHaveLength(1);
  expect(screen.queryByRole('button',{name:/Review feedback/})).toBeNull();
  expect(screen.queryByText('Validate and address the open feedback.')).toBeNull();
  const toggle = within(group).getByRole('button', {name:/reviewer 2 unresolved threads/});
  await fireEvent.click(toggle);
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await waitFor(() => expect(within(group).queryByText('Finding a')).toBeNull());
  expect(within(group).getByLabelText('2 unresolved threads')).toBeInTheDocument();
  expect(screen.getByText('Finding b')).toBeInTheDocument();
  await fireEvent.click(screen.getByRole('button', {name:'Refresh PR status'}));
  await waitFor(() => expect(read).toHaveBeenCalledTimes(2));
  expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await fireEvent.click(toggle);
  expect(toggle).toHaveAttribute('aria-expanded', 'true');
  expect(await within(group).findByText('Finding a')).toBeInTheDocument();
});

it('names the blocked merge and its reason, and disables only stale or unsupported requests', async () => {
  read.mockResolvedValue(facts({mergeBlocked:'Resolve the open review threads before merging.'}));
  mount();
  const button = await screen.findByRole('button',{name:'Squash and merge…'});
  expect(button).toBeEnabled();
  expect(screen.getByText('Resolve the open review threads before merging.')).toBeInTheDocument();
  await fireEvent.click(button);
  expect(confirm.request?.body).toBe('Resolve the open review threads before merging.');
  expect(merge).not.toHaveBeenCalled();
  confirm.cancel();
  read.mockResolvedValue(facts());
  await fireEvent.click(screen.getByRole('button',{name:'Refresh PR status'}));
  await waitFor(()=>expect(screen.getByRole('button',{name:'Squash and merge'})).toBeEnabled());
  read.mockRejectedValue(new Error('offline'));
  await fireEvent.click(screen.getByRole('button',{name:'Refresh PR status'}));
  await screen.findByText(/Status may be outdated/);
  expect(screen.getByRole('button',{name:'Squash and merge'})).toBeDisabled();
  read.mockResolvedValue(facts({mergeMethod:undefined,mergeBlocked:undefined}));
  await fireEvent.click(screen.getByRole('button',{name:'Retry'}));
  expect(await screen.findByRole('button',{name:'Merge pull request'})).toBeDisabled();
});

it('shows merge errors and refreshes without claiming success', async () => {
  merge.mockRejectedValue(new Error('branch protection refused'));
  mount();
  await fireEvent.click(await screen.findByRole('button',{name:'Squash and merge'}));
  await screen.findByText(/Could not merge:.*branch protection refused/);
  await waitFor(()=>expect(read).toHaveBeenCalledTimes(2));
  expect(screen.queryByText('Merged')).toBeNull();
  expect(screen.getByRole('button',{name:'Squash and merge'})).toBeEnabled();
});

it('prevents duplicate requests and waits for GitHub to report merged', async () => {
  let release!:()=>void;
  merge.mockImplementationOnce(()=>new Promise<void>(resolve=>release=resolve) as never);
  mount();
  await fireEvent.click(await screen.findByRole('button',{name:'Squash and merge'}));
  expect(await screen.findByRole('button',{name:'Merging…'})).toBeDisabled();
  release();
  expect(await screen.findByRole('button',{name:'Merge requested'})).toBeDisabled();
  expect(screen.queryByText('Merged')).toBeNull();
  expect(merge).toHaveBeenCalledTimes(1);
});

it('invalidates a confirmation when its head changes', async () => {
  read.mockResolvedValue(facts({mergeBlocked:'CI is running.'}));
  mount();
  await fireEvent.click(await screen.findByRole('button',{name:'Squash and merge…'}));
  read.mockResolvedValue(facts({head:'changed'}));
  await fireEvent.click(screen.getByRole('button',{name:'Refresh PR status'}));
  await waitFor(()=>expect(screen.getByRole('button',{name:'Squash and merge'})).toBeEnabled());
  confirm.accept();
  expect(merge).not.toHaveBeenCalled();
});

it('pins stack lane actions and drops confirmations after switching lanes', async () => {
  read.mockImplementation((_id, number)=>Promise.resolve(facts({number,mergeMethod:'rebase',mergeBlocked:'CI is running.'})) as never);
  mount({stack:true,focusApp:'web',apps:[{name:'web',label:'Website',number:42},{name:'api',label:'API',number:9}]});
  await fireEvent.click(await screen.findByRole('button',{name:'Rebase and merge…'}));
  await fireEvent.click(screen.getByRole('tab',{name:'API #9'}));
  await waitFor(()=>expect(screen.getByRole('button',{name:'Rebase and merge…'})).toBeEnabled());
  confirm.accept();
  expect(merge).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByRole('button',{name:'Rebase and merge…'}));
  confirm.accept();
  await waitFor(()=>expect(merge).toHaveBeenCalledExactlyOnceWith(`${store.sessions[0].id}~api`,9,'acme/app','abc','rebase',true));
});

it('selects a merge method without merging and keeps it across status refreshes', async () => {
  mount();
  const picker = await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(picker).toBeEnabled());
  expect(picker).toHaveValue('squash');
  await fireEvent.click(picker);
  await fireEvent.click(screen.getByRole('option',{name:'Create merge commit'}));
  expect(merge).not.toHaveBeenCalled();
  expect(screen.getByRole('button',{name:'Merge pull request'})).toBeEnabled();
  await fireEvent.click(screen.getByRole('button',{name:'Refresh PR status'}));
  await waitFor(()=>expect(picker).toBeEnabled());
  expect(picker).toHaveValue('merge');
  await fireEvent.click(screen.getByRole('button',{name:'Merge pull request'}));
  expect(merge).toHaveBeenCalledExactlyOnceWith(store.sessions[0].id,42,'acme/app','abc','merge',false);
});

it('remembers the chosen method across PRs and remounts before any merge', async () => {
  mount({stack:true,focusApp:'web',apps:[{name:'web',label:'Website',number:42},{name:'api',label:'API',number:9}]});
  const picker = await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(picker).toBeEnabled());
  await fireEvent.click(picker);
  await fireEvent.click(screen.getByRole('option',{name:'Create merge commit'}));
  await fireEvent.click(screen.getByRole('tab',{name:'API #9'}));
  await waitFor(()=>expect(read).toHaveBeenLastCalledWith(`${store.sessions[0].id}~api`,9));
  await waitFor(()=>expect(picker).toBeEnabled());
  expect(picker).toHaveValue('merge');
  expect(merge).not.toHaveBeenCalled();
  cleanup();
  mount({prNumber:43});
  const restored = await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(restored).toBeEnabled());
  expect(restored).toHaveValue('merge');
  await fireEvent.click(screen.getByRole('button',{name:'Merge pull request'}));
  expect(merge).toHaveBeenCalledExactlyOnceWith(store.sessions[0].id,43,'acme/app','abc','merge',false);
});

it('falls back to the daemon default for an invalid saved method', async () => {
  localStorage.setItem('lola.mergeMethod','invalid');
  read.mockResolvedValue(facts({mergeMethod:'rebase'}));
  mount();
  const picker = await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(picker).toBeEnabled());
  expect(picker).toHaveValue('rebase');
});

it('supports keyboard selection and uses the selected method in unready confirmation', async () => {
  read.mockResolvedValue(facts({mergeBlocked:'CI is running.'}));
  mount();
  const picker = await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(picker).toBeEnabled());
  await fireEvent.keyDown(picker,{key:'ArrowDown'});
  await fireEvent.keyDown(picker,{key:'End'});
  await fireEvent.keyDown(picker,{key:'Enter'});
  expect(picker).toHaveValue('rebase');
  const button = screen.getByRole('button',{name:'Rebase and merge…'});
  await fireEvent.click(button);
  expect(confirm.request?.confirmLabel).toBe('Rebase and merge');
  expect(merge).not.toHaveBeenCalled();
  confirm.accept();
  await waitFor(()=>expect(merge).toHaveBeenCalledExactlyOnceWith(store.sessions[0].id,42,'acme/app','abc','rebase',true));
});

it('keeps the chosen rebase method on another PR', async () => {
  mount({stack:true,focusApp:'web',apps:[{name:'web',label:'Website',number:42},{name:'api',label:'API',number:9}]});
  const picker = await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(picker).toBeEnabled());
  await fireEvent.click(picker);
  await fireEvent.click(screen.getByRole('option',{name:'Rebase and merge'}));
  read.mockResolvedValue(facts({number:9}));
  await fireEvent.click(screen.getByRole('tab',{name:'API #9'}));
  const nextPicker=await screen.findByRole('combobox',{name:'Merge method'});
  await waitFor(()=>expect(nextPicker).toBeEnabled());
  expect(nextPicker).toHaveValue('rebase');
  expect(merge).not.toHaveBeenCalled();
});
it('draws no control the client may not send', async () => {
  read.mockResolvedValue(facts({threads:[thread('a')],review:'REVIEW_REQUIRED'}));
  freshSession({prNumber:42,prUrl:'https://github.com/acme/app/pull/42'});
  render(BeforeMerge,{session:store.sessions[0],can:(cmd:string)=>cmd==='review'});
  await screen.findByText('1 unresolved');
  expect(screen.queryByRole('button',{name:'Ask agent to address'})).toBeNull();
  expect(screen.queryByRole('button',{name:/merge/i})).toBeNull();
  expect(screen.queryByRole('combobox',{name:'Merge method'})).toBeNull();
});
it('offers Request agent review only to a client that may send it', async () => {
  read.mockResolvedValue(facts({review:'REVIEW_REQUIRED'}));
  freshSession({prNumber:42,prUrl:'https://github.com/acme/app/pull/42'});
  render(BeforeMerge,{session:store.sessions[0],can:(cmd:string)=>cmd!=='review'});
  await screen.findByText('Required');
  expect(screen.queryByRole('button',{name:'Request agent review'})).toBeNull();
  expect(screen.getByRole('button',{name:/merge/i})).toBeInTheDocument();
});

it('shows a pending review for the selected stack app and refreshes its threads on completion', async () => {
  const review = vi.mocked(DaemonService.Review);
  let finish!: () => void;
  review.mockImplementationOnce(() => new Promise(resolve => {
    finish = () => resolve({ran:true, clean:false, message:'Review complete\n\nFinding details'});
  }) as ReturnType<typeof DaemonService.Review>);
  vi.spyOn(store, 'refresh').mockResolvedValue(undefined);
  read.mockResolvedValue(facts({review:''}));
  mount({stack:true, focusApp:'web', apps:[{name:'web', label:'Website', number:42}]});
  const lane = store.sessions[0].id + '~web';
  await fireEvent.click(await screen.findByRole('button', {name:'Request agent review'}));
  expect(screen.getByRole('button', {name:'Reviewing…'})).toBeDisabled();
  await store.review(lane);
  expect(review).toHaveBeenCalledExactlyOnceWith(lane, '');
  read.mockResolvedValue(facts({review:'', threads:[thread('new')]}));
  finish();
  await screen.findByText('1 unresolved');
  expect(store.flash).toMatchObject({text:'Review complete', kind:'good'});
});

it('shows the reason a review was skipped and lets the user retry a failed request', async () => {
  const review = vi.mocked(DaemonService.Review);
  review.mockRejectedValueOnce(new Error('Daemon disconnected'));
  review.mockResolvedValueOnce({ran:false, clean:false, skipped:'not enabled', message:'Review skipped: no review provider is enabled'});
  vi.spyOn(store, 'refresh').mockResolvedValue(undefined);
  read.mockResolvedValue(facts({review:''}));
  mount();
  const request = await screen.findByRole('button', {name:'Request agent review'});
  await fireEvent.click(request);
  expect(store.flash).toMatchObject({text:expect.stringContaining('Daemon disconnected'), kind:'bad'});
  await fireEvent.click(request);
  expect(store.flash).toMatchObject({text:'Review skipped: no review provider is enabled', kind:'warn'});
  expect(request).toBeEnabled();
});

it('on the phone: no heading, no merge controls, and the phone strings', async () => {
  const { setTouchSurface } = await import('$lib/touchsurface');
  setTouchSurface({});
  try {
    read.mockResolvedValue(facts({review:''}));
    freshSession({prNumber:42,prUrl:'https://github.com/acme/app/pull/42'});
    render(BeforeMerge,{session:store.sessions[0],reviewLayout:true,hideMerge:true,heading:false});
    expect(await screen.findByText('None')).toBeInTheDocument();
    expect(screen.queryByRole('heading',{name:'PR status'})).toBeNull();
    expect(screen.queryByRole('button',{name:'Squash and merge'})).toBeNull();
    expect(screen.queryByRole('combobox',{name:'Merge method'})).toBeNull();
    expect(screen.queryByText('No blockers reported.')).toBeNull();
    expect(screen.queryByRole('button',{name:'Ask for review'})).toBeNull();
    expect(screen.getByText('Pull request')).toBeInTheDocument();
    expect(screen.queryByRole('button',{name:'Review PR'})).toBeNull();
  } finally { setTouchSurface(null); }
});

it('on the phone: a failed refresh says GitHub is unreachable, with a Retry button and no refresh glyph', async () => {
  const { setTouchSurface } = await import('$lib/touchsurface');
  setTouchSurface({});
  try {
    read.mockRejectedValue(new Error('offline'));
    freshSession({prNumber:42,prUrl:'https://github.com/acme/app/pull/42'});
    render(BeforeMerge,{session:store.sessions[0],reviewLayout:true,hideMerge:true,heading:false});
    expect(await screen.findByText("Can't reach GitHub.")).toBeInTheDocument();
    expect(screen.getByRole('button',{name:'Retry'})).toBeInTheDocument();
    expect(screen.queryByRole('button',{name:'Refresh PR status'})).toBeNull();
  } finally { setTouchSurface(null); }
});

it('on the phone: reports an unreadable PR to the host', async () => {
  const { setTouchSurface } = await import('$lib/touchsurface');
  setTouchSurface({});
  try {
    const onunknown = vi.fn();
    read.mockRejectedValue(new Error('offline'));
    freshSession({prNumber:42,prUrl:'https://github.com/acme/app/pull/42'});
    render(BeforeMerge,{session:store.sessions[0],reviewLayout:true,hideMerge:true,heading:false,onunknown});
    await screen.findByText("Can't reach GitHub.");
    expect(onunknown).toHaveBeenLastCalledWith(true);
  } finally { setTouchSurface(null); }
});

it('keeps the desktop strings by default', async () => {
  read.mockResolvedValue(facts({review:''}));
  mount();
  expect(await screen.findByText('No review')).toBeInTheDocument();
  expect(screen.getByRole('heading',{name:'PR status'})).toBeInTheDocument();
});

it('offers nothing to act on while the daemon is down, and says why', async () => {
  read.mockResolvedValue(facts({ threads: [thread('a')] }));
  mount();
  const ask = await screen.findByRole('button', { name: 'Ask agent to address' });
  expect(ask).toBeEnabled();
  store.alive = false;
  await waitFor(() => expect(ask).toBeDisabled());
  expect(ask).toHaveAttribute('title', expect.stringMatching(/daemon is down/));
  const squash = screen.getByRole('button', { name: 'Squash and merge' });
  await fireEvent.click(squash);
  expect(merge).not.toHaveBeenCalled();
  expect(screen.getByRole('button', { name: 'Refresh PR status' })).toBeDisabled();
  store.alive = true;
});

it('shows a merged delivery as merged even while GitHub still answers open', async () => {
  mount({ delivery: 'merged' });
  expect(await screen.findByText('Merged')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Squash and merge' })).toBeNull();
});

let commit = 0; // A request is remembered per commit, so each test asks about its own.
const failed = { checks: 'fail', mergeState: 'BLOCKED', mergeBlocked: 'Wait for CI checks to pass before merging.', checkList: [{ name: 'test', bucket: 'fail', state: 'FAILURE' }, { name: 'lint', bucket: 'pass', state: 'SUCCESS' }] };
const say = () => vi.spyOn(talk, 'say');

it('asks the agent to fix failing CI by name, and offers it once per commit', async () => {
  const send = say().mockResolvedValue({ item: 'i1', delivered: false, why: 'Queued until the turn ends.' });
  read.mockResolvedValue(facts(failed));
  mount({ agentState: 'idle' });
  const ask = await screen.findByRole('button', { name: 'Ask agent to fix CI' });
  expect(screen.queryByText('Fix failing CI checks.')).toBeNull();
  await fireEvent.click(ask);
  expect(send).toHaveBeenCalledExactlyOnceWith({ session: store.sessions[0].id, text: 'The CI check "test" is failing on the pull request. Find the cause of the failure, fix it, and push.' });
  expect(await screen.findByText('Queued until the turn ends.')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Requested' })).toBeDisabled();
  read.mockResolvedValue(facts({ ...failed, head: 'next' }));
  await fireEvent.click(screen.getByRole('button', { name: 'Refresh PR status' }));
  expect(await screen.findByRole('button', { name: 'Ask agent to fix CI' })).toBeEnabled();
});

it('remembers a sent CI request after the panel is mounted again', async () => {
  const send = say().mockResolvedValue({ item: 'i1', delivered: true });
  read.mockResolvedValue(facts({ ...failed, head: 'remount' }));
  mount({ agentState: 'idle' });
  await fireEvent.click(await screen.findByRole('button', { name: 'Ask agent to fix CI' }));
  await screen.findByRole('button', { name: 'Requested' });
  cleanup();
  render(BeforeMerge, { session: store.sessions[0] });
  expect(await screen.findByRole('button', { name: 'Requested' })).toBeDisabled();
  expect(send).toHaveBeenCalledOnce();
});

it('names the checkout when a stack asks about one app', async () => {
  const send = say().mockResolvedValue({ item: 'i1', delivered: true });
  read.mockResolvedValue(facts({ ...failed, head: `head-${++commit}` }));
  mount({ agentState: 'idle', stack: true, focusApp: 'web', apps: [{ name: 'web', label: 'Website', number: 42 }] });
  await fireEvent.click(await screen.findByRole('button', { name: 'Ask agent to fix CI' }));
  expect(send.mock.calls[0][0].text).toMatch(/^In the "Website" checkout, pull request #42\. The CI check "test"/);
});

it('keeps the CI request available after a refusal, and shows why', async () => {
  say().mockRejectedValue(new Error('not now'));
  read.mockResolvedValue(facts({ ...failed, head: `head-${++commit}` }));
  mount({ agentState: 'idle' });
  await fireEvent.click(await screen.findByRole('button', { name: 'Ask agent to fix CI' }));
  expect(await screen.findByText(/not now/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Ask agent to fix CI' })).toBeEnabled();
});

it.each([
  [{ agentState: 'working', reacting: 'ci retry 1/2' }, 'Lola asked Claude to fix the failing checks. Attempt 1 of 2.', false],
  [{ agentState: 'idle', reacting: 'escalated' }, 'Lola stopped retrying. The checks still fail.', true],
  [{ agentState: 'exited' }, 'Claude exited. Revive it to fix the failing checks.', false],
])('says what the daemon did about failing CI: %o', async (over, line, offers) => {
  read.mockResolvedValue(facts({ ...failed, head: `head-${++commit}` }));
  mount({ agent: 'claude', ...over });
  expect(await screen.findByText(line)).toBeInTheDocument();
  expect(!!screen.queryByRole('button', { name: 'Ask agent to fix CI' })).toBe(offers);
});

it('claims no request before the daemon made one, and leaves goal sessions to their controller', async () => {
  read.mockResolvedValue(facts({ ...failed, head: `head-${++commit}` }));
  mount({ agentState: 'working', reacting: 'ci retry 0/2' });
  expect(await screen.findByRole('button', { name: 'Ask agent to fix CI' })).toBeEnabled();
  expect(screen.queryByText(/Lola asked/)).toBeNull();
  cleanup();
  mount({ agentState: 'idle', goalId: 'g1' });
  await screen.findByText('Failed');
  expect(screen.queryByRole('button', { name: 'Ask agent to fix CI' })).toBeNull();
});

it('lets the open feedback lead, without taking the merge away', async () => {
  read.mockResolvedValue(facts({ threads: [thread('a')] }));
  mount();
  expect(await screen.findByRole('button', { name: 'Ask agent to address' })).toHaveClass('bg-accent-fill');
  const squash = screen.getByRole('button', { name: 'Squash and merge' });
  expect(squash).toBeEnabled();
  expect(squash).not.toHaveClass('bg-accent-fill');
  read.mockResolvedValue(facts());
  await fireEvent.click(screen.getByRole('button', { name: 'Refresh PR status' }));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Squash and merge' })).toHaveClass('bg-accent-fill'));
});
