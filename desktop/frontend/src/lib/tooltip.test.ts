import { afterEach, expect, it, vi } from 'vitest';
import { installTitleTooltips, tooltip } from './tooltip';
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks(); document.body.replaceChildren(); });
it('limits pointer previews to one cell while preserving keyboard access on the row', () => {
  vi.useFakeTimers();
  const row = document.createElement('button'), cell = document.createElement('span');
  cell.className = 'commit-copy'; row.append(cell); document.body.append(row);
  const action = tooltip(row, {text: 'Commit details', hoverTarget: '.commit-copy', delay: 500});
  row.dispatchEvent(new MouseEvent('mouseenter'));
  vi.advanceTimersByTime(500);
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  cell.dispatchEvent(new MouseEvent('mouseenter'));
  vi.advanceTimersByTime(500);
  expect(document.querySelector('[role=tooltip]')).not.toBeNull();
  cell.dispatchEvent(new MouseEvent('mouseleave'));
  vi.advanceTimersByTime(160);
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  row.dispatchEvent(new FocusEvent('focusin'));
  vi.advanceTimersByTime(500);
  expect(document.querySelector('[role=tooltip]')).not.toBeNull();
  action.destroy();
});
it('reveals after a quick re-entry instead of letting the old leave timer cancel it', () => {
  vi.useFakeTimers();
  const node = document.createElement('button'); document.body.append(node);
  const action = tooltip(node, { text: 'Commit details', delay: 500 });
  node.dispatchEvent(new MouseEvent('mouseenter'));
  vi.advanceTimersByTime(100);
  node.dispatchEvent(new MouseEvent('mouseleave'));
  vi.advanceTimersByTime(50);
  node.dispatchEvent(new MouseEvent('mouseenter'));
  vi.advanceTimersByTime(499);
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  vi.advanceTimersByTime(1);
  expect(document.querySelector('[role=tooltip]')?.textContent).toBe('Commit details');
  action.destroy();
});
it('honors a delayed preview and cancels it when the target is left', () => {
  vi.useFakeTimers();
  const node = document.createElement('button'); document.body.append(node);
  const action = tooltip(node, { text: 'Commit details', heading: 'Fix the sidebar', delay: 500 });
  node.dispatchEvent(new MouseEvent('mouseenter'));
  vi.advanceTimersByTime(400);
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  node.dispatchEvent(new MouseEvent('mouseleave'));
  vi.advanceTimersByTime(600);
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  node.dispatchEvent(new FocusEvent('focusin'));
  vi.advanceTimersByTime(500);
  expect(document.querySelector('.cv-tooltip-heading')?.textContent).toBe('Fix the sidebar');
  action.destroy();
});
it('keeps long command previews intact and renders syntax as safe text', () => {
  vi.useFakeTimers();
  const node = document.createElement('button'); document.body.append(node);
  const text = `git show --stat ${'a'.repeat(900)} <img src=x>`;
  const action = tooltip(node, { text, language: 'sh' });
  node.dispatchEvent(new MouseEvent('mouseenter'));
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  vi.advanceTimersByTime(301);
  const tip = document.querySelector<HTMLElement>('[role=tooltip]')!;
  expect(tip.textContent).toBe(text);
  expect(tip.querySelector('img')).toBeNull();
  expect(tip.querySelector('.text-accent-ink')?.textContent).toBe('git');
  action.destroy();
});
it('allows entering and scrolling the tooltip, and dismisses on Escape', () => {
  vi.useFakeTimers();
  const node = document.createElement('button'); document.body.append(node);
  const action = tooltip(node, 'Long preview');
  node.dispatchEvent(new MouseEvent('mouseenter'));
  expect(document.querySelector('[role=tooltip]')).toBeNull();
  vi.advanceTimersByTime(301);
  const tip = document.querySelector<HTMLElement>('[role=tooltip]')!;
  node.dispatchEvent(new MouseEvent('mouseleave')); vi.advanceTimersByTime(80);
  tip.dispatchEvent(new MouseEvent('mouseenter')); vi.advanceTimersByTime(200);
  tip.dispatchEvent(new Event('scroll'));
  expect(tip.isConnected).toBe(true);
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  expect(tip.isConnected).toBe(false);
  expect(node.hasAttribute('aria-describedby')).toBe(false);
  action.destroy();
});

it('shows styled metadata on focus and refreshes a visible tooltip without a delay', () => {
  const node = document.createElement('button'); document.body.append(node);
  const action = tooltip(node, { text: 'npm test', instant: true, heading: 'Tests', meta: 'Running', tone: 'tests' });
  node.dispatchEvent(new FocusEvent('focusin'));
  const tip = document.querySelector<HTMLElement>('[role=tooltip]')!;
  expect(tip.classList.contains('cv-tooltip-card')).toBe(true);
  expect(tip.querySelector('.cv-tooltip-heading')?.textContent).toBe('Tests');
  expect(tip.querySelector('.cv-tooltip-meta')?.textContent).toBe('Running');
  action.update({ text: 'npm test', instant: true, heading: 'Tests', meta: 'Completed · 2s', tone: 'tests' });
  expect(document.querySelector('.cv-tooltip-meta')?.textContent).toBe('Completed · 2s');
  action.destroy();
  expect(document.querySelector('[role=tooltip]')).toBeNull();
});

it('replaces the previous tooltip immediately when moving rapidly between targets', () => {
  vi.useFakeTimers();
  const first = document.createElement('button'), second = document.createElement('button');
  document.body.append(first, second);
  const a = tooltip(first, { text: 'First', instant: true }), b = tooltip(second, { text: 'Second', instant: true });
  first.dispatchEvent(new MouseEvent('mouseenter'));
  first.dispatchEvent(new MouseEvent('mouseleave'));
  second.dispatchEvent(new MouseEvent('mouseenter'));
  expect(document.querySelectorAll('[role=tooltip]')).toHaveLength(1);
  expect(document.querySelector('[role=tooltip]')?.textContent).toBe('Second');
  expect(first.hasAttribute('aria-describedby')).toBe(false);
  vi.advanceTimersByTime(200);
  expect(document.querySelector('[role=tooltip]')?.textContent).toBe('Second');
  first.dispatchEvent(new FocusEvent('focusin'));
  expect(document.querySelectorAll('[role=tooltip]')).toHaveLength(1);
  expect(document.querySelector('[role=tooltip]')?.textContent).toBe('First');
  a.destroy(); b.destroy();
});

it('anchors pointer previews near the latest pointer position and keeps keyboard previews on the element', () => {
  vi.useFakeTimers();
  const node = document.createElement('button'); document.body.append(node);
  vi.spyOn(node, 'getBoundingClientRect').mockReturnValue({left:100,top:100,bottom:130,width:900,height:30} as DOMRect);
  const action = tooltip(node, {text:'Commit',anchor:'pointer',delay:500});
  node.dispatchEvent(new MouseEvent('mouseenter', {clientX:500,clientY:300}));
  node.dispatchEvent(new MouseEvent('mousemove', {clientX:600,clientY:400}));
  vi.advanceTimersByTime(500);
  let tip = document.querySelector<HTMLElement>('[role=tooltip]')!;
  expect(tip.style.left).toBe('612px'); expect(tip.style.top).toBe('418px');
  node.dispatchEvent(new MouseEvent('mousemove', {clientX:700,clientY:450}));
  expect(tip.style.left).toBe('612px');
  window.dispatchEvent(new KeyboardEvent('keydown', {key:'Escape'}));
  node.dispatchEvent(new FocusEvent('focusin')); vi.advanceTimersByTime(500);
  tip = document.querySelector<HTMLElement>('[role=tooltip]')!;
  expect(tip.style.left).toBe('112px');
  action.destroy();
});

it('styles dynamic title hints from nested icons and keeps their accessible name through dismissal', async () => {
  vi.useFakeTimers();
  const stop = installTitleTooltips(document.body);
  const button = document.createElement('button');
  const icon = document.createElement('span');
  button.title = 'Pin session';
  button.setAttribute('aria-describedby', 'shortcut');
  button.append(icon);
  document.body.append(button);
  try {
    icon.dispatchEvent(new MouseEvent('pointerover', { bubbles: true }));
    expect(button.title).toBe('');
    expect(button.getAttribute('aria-label')).toBe('Pin session');
    button.title = 'Unpin session';
    await Promise.resolve();
    vi.advanceTimersByTime(300);
    const tip = document.querySelector('[role=tooltip]')!;
    expect(tip.textContent).toBe('Unpin session');
    expect(button.getAttribute('aria-describedby')).toBe(`shortcut ${tip.id}`);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    expect(button.getAttribute('aria-describedby')).toBe('shortcut');
    expect(button.title).toBe('');
    icon.dispatchEvent(new MouseEvent('pointerout', { bubbles: true }));
    button.dispatchEvent(new MouseEvent('mouseleave'));
    expect(button.title).toBe('Unpin session');
    expect(button.hasAttribute('aria-label')).toBe(false);
    button.focus();
    vi.advanceTimersByTime(300);
    expect(document.querySelector('[role=tooltip]')?.textContent).toBe('Unpin session');
    button.remove();
    await Promise.resolve();
    expect(document.querySelector('[role=tooltip]')).toBeNull();
  } finally { stop(); }
});

it('honors a cleared title even when the pointer leaves during the same update', () => {
  vi.useFakeTimers();
  const stop = installTitleTooltips(document.body);
  const button = document.createElement('button');
  button.title = 'Working';
  document.body.append(button);
  try {
    button.dispatchEvent(new MouseEvent('pointerover', { bubbles: true }));
    button.title = '';
    button.dispatchEvent(new MouseEvent('pointerout', { bubbles: true }));
    vi.advanceTimersByTime(500);
    expect(button.title).toBe('');
    expect(button.hasAttribute('aria-label')).toBe(false);
    expect(document.querySelector('[role=tooltip]')).toBeNull();
  } finally { stop(); }
});

it('lets a rich trigger own its preview inside a titled row', () => {
  vi.useFakeTimers();
  const stop = installTitleTooltips(document.body);
  const row = document.createElement('div'), button = document.createElement('button');
  row.title = 'Row hint';
  row.append(button);
  document.body.append(row);
  const action = tooltip(button, { heading: 'Your request', text: 'Review the changes' });
  try {
    button.dispatchEvent(new MouseEvent('pointerover', { bubbles: true }));
    button.dispatchEvent(new MouseEvent('mouseenter'));
    vi.advanceTimersByTime(301);
    expect(row.title).toBe('');
    expect(document.querySelectorAll('[role=tooltip]')).toHaveLength(1);
    expect(document.querySelector('.cv-tooltip-heading')?.textContent).toBe('Your request');
  } finally { action.destroy(); stop(); }
  expect(row.title).toBe('Row hint');
});

it('centers sidebar hints below their controls and keeps them inside the window', () => {
  vi.useFakeTimers();
  const node = document.createElement('button');
  node.dataset.tooltipPlacement = 'bottom';
  document.body.append(node);
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function(this: HTMLElement) {
    return this === node ? new DOMRect(80, 52, 70, 24) : new DOMRect(0, 0, 130, 22);
  });
  const action = tooltip(node, {text:'Sessions and code', instant:true});
  node.dispatchEvent(new MouseEvent('mouseenter'));
  vi.advanceTimersByTime(600);
  const tip = document.querySelector<HTMLElement>('[role=tooltip]')!;
  expect(tip.style.left).toBe('50px');
  expect(tip.style.top).toBe('84px');
  action.destroy();
});

it('only echoes a text label when clipped, keeping native titles masked and extra hints available', () => {
  vi.useFakeTimers();
  const stop = installTitleTooltips(document.body);
  const title = document.createElement('span');
  title.className = 'truncate';
  title.title = title.textContent = 'Check dependency alerts';
  document.body.append(title);
  const enter = () => title.dispatchEvent(new MouseEvent('pointerover', { bubbles: true }));
  const leave = () => title.dispatchEvent(new MouseEvent('pointerout', { bubbles: true }));
  const tip = () => document.querySelector('[role=tooltip]');
  let width = 300;
  Object.defineProperties(title, {
    clientWidth: { get: () => width },
    scrollWidth: { get: () => Math.max(width, 160) },
  });
  try {
    enter();
    vi.advanceTimersByTime(310);
    expect(title.title).toBe('');
    expect(tip()).toBeNull();
    expect(title.hasAttribute('aria-describedby')).toBe(false);
    leave();
    expect(title.title).toBe(title.textContent);
    width = 120;
    enter();
    vi.advanceTimersByTime(310);
    expect(tip()?.textContent).toBe(title.textContent);
    leave();
    vi.advanceTimersByTime(200);
    enter();
    width = 300; // The sidebar closed during the hover delay.
    vi.advanceTimersByTime(310);
    expect(tip()).toBeNull();
    leave();
    title.title = 'Open ticket in a new tab';
    enter();
    vi.advanceTimersByTime(310);
    expect(tip()?.textContent).toBe('Open ticket in a new tab');
  } finally { stop(); }
});
