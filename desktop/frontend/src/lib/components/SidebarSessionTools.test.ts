import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';

vi.mock('@bindings/desktop', () => ({ SSHService: {}, DaemonService: {}, ConfigService: {}, TermService: {} }));
const { default: SidebarSessionTools } = await import('./SidebarSessionTools.svelte');
const { store } = await import('$lib/store.svelte');
const { nav } = await import('$lib/nav.svelte');
const { ssh } = await import('$lib/ssh.svelte');

beforeEach(() => {
  cleanup(); vi.clearAllMocks();
  nav.goCockpit(); nav.closeOverlay(); nav.triage = ''; nav.sidebarQuery = '';
  store.sessions = []; store.projects = [];
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); });

describe('session tools', () => {
  function background() {
    const target = document.createElement('div');
    document.body.append(target);
    const mounted = render(SidebarSessionTools, { props: { contextTarget: target }, target });
    return { target, ...mounted };
  }

  it('opens the shared creation menu on the empty sidebar and preserves the project scope', async () => {
    nav.project = 'nori';
    nav.scoped = true;
    const { target } = background();
    expect(await fireEvent.contextMenu(target, { clientX: 120, clientY: 260 })).toBe(false);
    expect(screen.getByRole('menu', { name: 'Create session' })).toHaveStyle({ left: '120px', top: '260px' });
    expect(screen.getAllByRole('menuitem')).toHaveLength(3);
    expect(screen.getByRole('menuitem', { name: /New session/ })).toHaveFocus();
    await fireEvent.click(screen.getByRole('menuitem', { name: /New session/ }));
    expect(nav.overlayProject).toBe('nori');
    expect(nav.project).toBe('nori');
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('opens the filtered repository’s PRs from the background even with a different session open', async () => {
    store.projects = [{ name: 'web', repoConfigured: true }, { name: 'app', repoConfigured: true }] as never;
    store.sessions = [{ id: 'web-1', project: 'web' }] as never;
    nav.openSession('web-1');
    nav.scopeTo('app');
    const { target } = background();
    await fireEvent.contextMenu(target);
    await fireEvent.click(screen.getByRole('menuitem', { name: /Pull requests/ }));
    expect(nav.view).toBe('prpicker');
    expect(nav.project).toBe('app');
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('offers only stack repositories for PRs and starts tickets on the stack', async () => {
    store.projects = [
      { name: 'suite', kind: 'stack' },
      { name: 'web', label: 'Website', stack: 'suite', repoConfigured: true },
      { name: 'app', label: 'Mobile app', stack: 'suite', repoConfigured: true },
      { name: 'local', stack: 'suite', repoConfigured: false },
      { name: 'outside', repoConfigured: true },
    ] as never;
    nav.scopeTo('suite');
    render(SidebarSessionTools);
    const plus = screen.getByRole('button', { name: 'New session' });
    await fireEvent.click(plus);
    await fireEvent.click(screen.getByRole('menuitem', { name: /Pull requests/ }));
    expect(screen.getByRole('menuitem', { name: 'Website' })).toHaveFocus();
    expect(screen.queryByRole('menuitem', { name: /local|outside|suite/ })).toBeNull();
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Back to session options' }));
    await fireEvent.click(screen.getByRole('menuitem', { name: /Start a ticket/ }));
    expect(nav.view).toBe('ticketpicker');
    expect(nav.project).toBe('suite');
  });

  it('skips unavailable PRs with the keyboard and opens a shell in the project checkout', async () => {
    store.projects = [{ name: 'local', path: '/local', repoConfigured: false }] as never;
    const open = vi.spyOn(store, 'openManual').mockResolvedValue(undefined);
    render(SidebarSessionTools);
    await fireEvent.click(screen.getByRole('button', { name: 'New session' }));
    expect(screen.getByRole('menuitem', { name: /Pull requests/ })).toBeDisabled();
    await fireEvent.keyDown(screen.getByRole('menuitem', { name: /New session/ }), { key: 'ArrowDown' });
    expect(screen.getByRole('menuitem', { name: /Start a ticket/ })).toHaveFocus();
    await fireEvent.click(screen.getByRole('menuitem', { name: 'Project shell' }));
    expect(open).toHaveBeenCalledWith({ project: 'local', branch: '', agent: false, location: 'main' });
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('keeps the menu inside the viewport and returns focus to the tools row on Escape', async () => {
    const original = HTMLDivElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLDivElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLDivElement) {
      return this.getAttribute('role') === 'menu' ? { width: 224, height: 110 } as DOMRect : original.call(this);
    });
    const { target } = background();
    await fireEvent.contextMenu(target, { clientX: window.innerWidth - 2, clientY: window.innerHeight - 2 });
    expect(screen.getByRole('menu')).toHaveStyle({ left: `${window.innerWidth - 228}px`, top: `${window.innerHeight - 114}px` });
    const shortcut = vi.fn();
    window.addEventListener('keydown', shortcut);
    try {
      await fireEvent.keyDown(window, { key: 'Escape' });
      expect(shortcut).not.toHaveBeenCalled();
      expect(screen.queryByRole('menu')).toBeNull();
      expect(screen.getByRole('button', { name: 'Filter sessions' })).toHaveFocus();
    } finally { window.removeEventListener('keydown', shortcut); }
  });

  it('leaves editing and session-row context menus alone', async () => {
    const { target } = background();
    await fireEvent.click(screen.getByRole('button', { name: 'Filter sessions' }));
    expect(await fireEvent.contextMenu(screen.getByRole('textbox', { name: 'Search sessions' }))).toBe(true);
    const row = document.createElement('button');
    const rowMenu = vi.fn((event: Event) => event.preventDefault());
    row.addEventListener('contextmenu', rowMenu);
    target.append(row);
    await fireEvent.contextMenu(row);
    expect(rowMenu).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('dismisses on outside press and removes its background listener on unmount', async () => {
    const { target, unmount } = background();
    const remove = vi.spyOn(target, 'removeEventListener');
    await fireEvent.contextMenu(target);
    await fireEvent.pointerDown(document.body);
    expect(screen.queryByRole('menu')).toBeNull();
    await unmount();
    expect(remove).toHaveBeenCalledWith('contextmenu', expect.any(Function));
  });

  it('offers session, SSH and temporary creation from the one plus menu', async () => {
    const sshNew = vi.spyOn(ssh, 'newSession').mockImplementation(() => {});
    render(SidebarSessionTools);
    const plus = screen.getByRole('button', { name: 'New session' });
    await fireEvent.click(plus);
    expect(screen.getAllByRole('menuitem')).toHaveLength(3);
    await fireEvent.click(screen.getByRole('menuitem', { name: /SSH session/ }));
    expect(sshNew).toHaveBeenCalledOnce();
    expect(screen.queryByRole('menu')).toBeNull();
    await fireEvent.click(plus);
    await fireEvent.click(screen.getByRole('menuitem', { name: /Temporary shell/ }));
    expect(nav.sessionLocation).toBe('temporary');
    expect(nav.overlay).toBe('newsession');
    nav.closeOverlay();
    await fireEvent.click(plus);
    await fireEvent.click(screen.getByRole('menuitem', { name: /New session/ }));
    expect(nav.overlay).toBe('newsession');
  });

  it('supports menu keyboard navigation and returns focus on Escape', async () => {
    render(SidebarSessionTools);
    const plus = screen.getByRole('button', { name: 'New session' });
    await fireEvent.click(plus);
    const first = screen.getByRole('menuitem', { name: /New session/ });
    expect(first).toHaveFocus();
    await fireEvent.keyDown(first, { key: 'ArrowDown' });
    const sshItem = screen.getByRole('menuitem', { name: /SSH session/ });
    expect(sshItem).toHaveFocus();
    await fireEvent.keyDown(sshItem, { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(plus).toHaveFocus();
  });

  it('filters by status from the popover without changing the open session', async () => {
    nav.openSession('keep-open');
    render(SidebarSessionTools);
    await fireEvent.click(screen.getByRole('button', { name: 'Filter sessions' }));
    expect(screen.getByRole('dialog', { name: 'Filter sessions' })).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /^Needs attention/ })).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: /^In review/ })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('radio', { name: /^Ended/ }));
    expect(nav.triage).toBe('Ended');
    expect(screen.getByRole('radio', { name: /^Ended/ })).toHaveAttribute('aria-checked', 'true');
    expect(nav.focusedTerm).toBe('keep-open');
    await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(nav.triage).toBe('');
  });
});

describe('session tools focus', () => {
  it('returns focus to the filter button when Escape closes an empty search', async () => {
    render(SidebarSessionTools);
    const filter = screen.getByRole('button', { name: 'Filter sessions' });
    await fireEvent.click(filter);
    await fireEvent.keyDown(screen.getByRole('textbox', { name: 'Search sessions' }), { key: 'Escape' });
    expect(screen.queryByRole('textbox', { name: 'Search sessions' })).toBeNull();
    expect(filter).toHaveFocus();
  });

  it('gives the background menu a mounted return target while the filter is closed', async () => {
    const target = document.createElement('div');
    document.body.append(target);
    render(SidebarSessionTools, { props: { contextTarget: target }, target });
    await fireEvent.contextMenu(target, { clientX: 10, clientY: 10 });
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).not.toBe(document.body);
  });
});

describe('selected-projects menu', () => {
  it('closes on Escape and returns focus to its trigger', async () => {
    store.projects = [{ name: 'a', label: 'A' }, { name: 'b', label: 'B' }] as never;
    nav.goCockpit('');
    nav.toggleScope('a'); nav.toggleScope('b');
    render(SidebarSessionTools);
    const trigger = screen.getByRole('button', { name: /Actions for 2 projects/ });
    await fireEvent.click(trigger);
    expect(screen.getByRole('menu', { name: 'Selected projects' })).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByRole('menu', { name: 'Selected projects' })).toBeNull();
    expect(trigger).toHaveFocus();
  });
});
