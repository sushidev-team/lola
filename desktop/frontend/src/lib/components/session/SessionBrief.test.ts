import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { freshSession, ssh, store } from './talk.testkit';
import { IssueBrief } from '@bindings/desktop/linearservice';
import SessionBrief from './SessionBrief.svelte';
import { nav } from '$lib/nav.svelte';
import { parseWork, work } from '$lib/work.svelte';

vi.mock('@bindings/desktop/linearservice', () => ({ IssueBrief: vi.fn() }));
afterEach(() => { cleanup(); work.reset(); nav.backFromWork(); vi.restoreAllMocks(); vi.mocked(IssueBrief).mockReset(); });

it('shows the Linear task description and opens its issue', async () => {
  vi.mocked(IssueBrief).mockResolvedValue({ title: 'Board settings', description: 'Add **Beratung** and **Mediation** to the board type picker.' });
  const sessionId = freshSession({ issue: 'CE-161', title: 'Board settings' });
  const open = vi.spyOn(store, 'openURL').mockResolvedValue(undefined);
  render(SessionBrief, { sessionId });
  expect(await screen.findByText('Add Beratung and Mediation to the board type picker.')).toBeInTheDocument();
  await fireEvent.click(screen.getByRole('button', { name: 'Open CE-161 in Linear' }));
  expect(open).toHaveBeenCalledWith('https://linear.app/issue/CE-161');
});

it('uses the opening request for a general session, with expandable detail', async () => {
  const sessionId = freshSession({ title: 'Improve search' });
  const text = 'Make search match issue titles and identifiers. '.repeat(12);
  ssh.view(sessionId).items = [{ id: 'initial', kind: 'human', human: { origin: 'initial', text, delivered: true } }] as never;
  render(SessionBrief, { sessionId });
  expect(screen.queryByRole('button', { name: /in Linear/ })).toBeNull();
  expect(IssueBrief).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByRole('button', { name: 'Show more' }));
  expect(screen.getByText(text.trim())).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Show less' })).toHaveAttribute('aria-expanded', 'true');
});

function openWorker(delivery = '', launchMode = delivery, otherBranch = false, text = 'Internal launch instructions') {
  const branch = 'lola-work/lol-7-1';
  const sessionId = freshSession({ project: 'shop', branch, title: 'Session title' });
  ssh.view(sessionId).items = [{ id: 'initial', kind: 'human', human: { origin: 'initial', text } }] as never;
  const event = { manager: 'm1', ticket:'LOL-7' };
  const title = 'Check dependency versions';
  work.data = parseWork(JSON.stringify({
    version: 3, managers: [{ id:'m1', name:'Security' }],
    tickets: [{ id:'LOL-7', manager:'m1', projects:['shop'], sessions:[sessionId], attempts:1, title, brief:'Verify the installed version.', delivery }],
    events: [
      { ...event, id:2, kind:'decision', text:'start · '+title },
      { ...event, id:3, kind:'status', session:sessionId, launchMode, text:'Starting claude on '+(otherBranch ? 'another-branch' : branch) },
    ],
  }));
  work.loaded=true;
  render(SessionBrief, { sessionId });
}

it.each([['', 'Local only · No PR'], ['worker', 'Local only · No PR'], ['pr', 'PR for review'], ['merge', 'Merge after checks']])(
  'shows the ticket and delivery mode for a recorded %s worker', async (delivery,label) => {
    openWorker(delivery,delivery || 'worker');
    expect(screen.getByText('Verify the installed version.')).toBeVisible();
    expect(screen.queryByText('Internal launch instructions')).toBeNull();
    expect(screen.getByText(label)).toBeVisible();
    expect(IssueBrief).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name:'Open LOL-7 in Work' }));
    expect(nav.view).toBe('work');
    expect(work.ticketID).toBe('LOL-7');
    work.back();
    expect(nav.view).not.toBe('work');
  }
);

it('identifies an older local request from the original worker instructions', () => {
  openWorker('', '', false, 'Work on local Lola ticket LOL-7. Keep the patch local for review. Do not publish, push, merge, or modify any tracker. Report tests.');
  expect(screen.getByText('Local only · No PR')).toBeVisible();
});

it('preserves the original PR request without promising a merge after revocation', () => {
  openWorker('', 'merge');
  expect(screen.getByText('PR requested')).toBeVisible();
  expect(screen.queryByText(/Local only|Merge after checks/)).toBeNull();
});

it('does not guess the delivery mode from a start decision alone', () => {
  openWorker();
  expect(screen.getByRole('button', { name:'Open LOL-7 in Work' })).toBeVisible();
  expect(screen.queryByText(/Local only|PR for review|Merge after checks/)).toBeNull();
});

it('keeps the original request when a branch does not match the recorded launch', () => {
  openWorker('merge','merge',true);
  expect(screen.queryByRole('button', { name:/in Work/ })).toBeNull();
  expect(screen.getByText('Internal launch instructions')).toBeVisible();
});

it('ignores a late description after switching sessions and allows retry', async () => {
  let finish!: (value: { title: string; description: string }) => void;
  vi.mocked(IssueBrief).mockReturnValueOnce(new Promise(resolve => { finish = resolve; }) as ReturnType<typeof IssueBrief>);
  const first = freshSession({ issue: 'CE-161', title: 'First task' });
  const firstSession = store.sessions[0];
  const second = freshSession({ issue: 'CE-162', title: 'Second task' });
  store.sessions = [firstSession, ...store.sessions];
  const { rerender } = render(SessionBrief, { sessionId: first });
  vi.mocked(IssueBrief).mockRejectedValueOnce(new Error('offline'));
  await rerender({ sessionId: second });
  await screen.findByText('Could not load the Linear description.');
  finish({ title: 'Wrong task', description: 'Old description' });
  vi.mocked(IssueBrief).mockResolvedValueOnce({ title: 'Second task', description: 'Current description' });
  await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
  expect(await screen.findByText('Current description')).toBeInTheDocument();
  expect(screen.queryByText('Old description')).toBeNull();
});
