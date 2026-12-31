import { syntaxTokens } from './syntax';
import { trackPreviewOverlay } from './previewoverlays';
import { mount, unmount } from 'svelte';
import Icon from './components/Icon.svelte';
import type { IconName } from './icons';

export type CommitTooltipDetails = { author: string; date: string; exactDate: string; sha: string; branches: { name: string; current: boolean; remote: boolean }[]; moreBranches: string[]; checkoutLabel?: string; checkoutDetail?: string };
export type TooltipRef = { name: string; kind: 'local' | 'remote' | 'tag'; current?: boolean };
let sequence = 0;
let dismissActive: (() => void) | undefined;
type TooltipContent = string | { text: string; commit?: CommitTooltipDetails; refs?: TooltipRef[]; focus?: boolean; language?: string; heading?: string; code?: string; meta?: string; tone?: string; instant?: boolean; delay?: number; anchor?: 'element' | 'pointer'; hoverTarget?: string };
const colors = { plain: '', kw: 'text-magenta', str: 'text-good', com: 'text-faint', num: 'text-orange', flag: 'text-info', var: 'text-orange', cmd: 'text-accent-ink', path: 'text-ink-2' };
/** Text-only rendering, with enough hover tolerance to enter and scroll the preview. */
export function tooltip(node: HTMLElement, content: TooltipContent) {
  node.setAttribute('data-tooltip-trigger', '');
  const binding = bindTooltip(node, content);
  return {
    update: binding.update,
    destroy() { binding.destroy(); node.removeAttribute('data-tooltip-trigger'); },
  };
}

function bindTooltip(node: HTMLElement, content: TooltipContent, delegated = false) {
  // Pointer previews can belong to one cell while keyboard focus stays on its row.
  const hoverNode = typeof content !== 'string' && content.hoverTarget ? node.querySelector<HTMLElement>(content.hoverTarget) ?? node : node;
  let tip: HTMLDivElement | undefined;
  let releaseOverlay: (() => void) | undefined;
  let iconComponents: ReturnType<typeof mount>[] = [];
  let timer: ReturnType<typeof setTimeout> | undefined;
  let leaveTimer: ReturnType<typeof setTimeout> | undefined;
  let pointer: { x: number; y: number } | undefined;
  function track(event: MouseEvent) { if (!tip) pointer = { x: event.clientX, y: event.clientY }; }
  function hide() {
    if (dismissActive === hide) dismissActive = undefined;
    clearTimeout(timer);
    clearTimeout(leaveTimer);
    for (const component of iconComponents) void unmount(component);
    iconComponents = [];
    if (tip) {
      const ids = (node.getAttribute('aria-describedby') ?? '').split(/\s+/).filter(id => id && id !== tip!.id);
      if (ids.length) node.setAttribute('aria-describedby', ids.join(' '));
      else node.removeAttribute('aria-describedby');
      tip.remove();
      tip = undefined;
      releaseOverlay?.();
      releaseOverlay = undefined;
    }
  }
  function stay() { clearTimeout(leaveTimer); }
  function leave() { clearTimeout(timer); clearTimeout(leaveTimer); leaveTimer = setTimeout(hide, 160); }
  function render() {
    if (tip) { stay(); return; }
    hide();
    const { text, language = 'text', heading, code, meta, tone, commit, refs } = typeof content === 'string' ? { text: content } : content;
    if (!text) return;
    // Keep the native title masked, but don't echo a fully visible label.
    // Measure just the hovered text at reveal time, after layout has settled.
    // Composite controls can have hidden labels, so keep their hints intact.
    if (delegated && !node.childElementCount && node.textContent?.trim() === text.trim() &&
        node.scrollWidth <= node.clientWidth && node.scrollHeight <= node.clientHeight) return;
    dismissActive?.();
    dismissActive = hide;
    tip = document.createElement('div');
    tip.className = language === 'text' ? 'cv-tooltip' : 'cv-tooltip cv-tooltip-code';
    if (node.hasAttribute('data-tooltip-compact')) tip.classList.add('cv-tooltip-compact');
    tip.id = `cv-tooltip-${++sequence}`;
    tip.setAttribute('role', 'tooltip');
    tip.tabIndex = 0;
    if (heading) {
      tip.classList.add('cv-tooltip-card');
      if (tone) tip.dataset.activityKind = tone;
      const title = document.createElement('div');
      title.className = 'cv-tooltip-heading';
      title.textContent = heading;
      tip.append(title);
    }
    if (commit) {
      tip.classList.add('cv-tooltip-commit');
      const element = (tag: string, className: string, text = '') => { const el = document.createElement(tag); el.className = className; el.textContent = text; return el; };
      const icon = (target: HTMLElement, name: IconName) => { const host = element('span', 'git-tip-icon'); target.append(host); iconComponents.push(mount(Icon, { target: host, props: { name, size: 13 } })); };
      const author = element('div', 'git-tip-author'); icon(author, 'user'); author.append(element('span', '', commit.author)); tip.append(author);
      const facts = element('div', 'git-tip-facts');
      const date = element('time', 'git-tip-date', commit.date); date.setAttribute('aria-label', commit.exactDate);
      const sha = element('code', 'git-tip-sha', commit.sha.slice(0, 8)); sha.setAttribute('aria-label', `Commit ${commit.sha}`);
      facts.append(date, sha); tip.append(facts);
      if (commit.branches.length) {
        const branches = element('div', 'git-tip-branches'); branches.setAttribute('aria-label', 'In branch history'); branches.append(element('span', 'git-tip-branch-label', 'Branch history'));
        for (const branch of commit.branches) {
          const chip = element('span', `git-tip-branch${branch.current ? ' current' : ''}`); chip.setAttribute('aria-label', `${branch.current ? 'Current branch' : branch.remote ? 'Remote branch' : 'Local branch'}: ${branch.name}`);
          icon(chip, branch.remote ? 'cloud' : 'git-branch'); chip.append(element('span', '', branch.name)); branches.append(chip);
        }
        if (commit.moreBranches.length) { const more = element('span', 'git-tip-more', `+${commit.moreBranches.length}`); more.setAttribute('aria-label', `More branches: ${commit.moreBranches.join(', ')}`); branches.append(more); }
        tip.append(branches);
      }
      if (commit.checkoutLabel) { const checkout = element('div', 'git-tip-checkout'); icon(checkout, 'monitor'); checkout.append(element('span', '', commit.checkoutLabel)); if (commit.checkoutDetail) checkout.setAttribute('aria-label', commit.checkoutDetail); tip.append(checkout); }
    } else if (!refs) {
      const body = document.createElement('div');
      body.className = 'cv-tooltip-body';
      tip.append(body);
      if (language === 'text') body.textContent = text;
      else for (const token of syntaxTokens(text, language)) {
        if (token.kind === 'plain') body.append(document.createTextNode(token.text));
        else {
          const span = document.createElement('span');
          span.className = colors[token.kind];
          span.textContent = token.text;
          body.append(span);
        }
      }
      if (code) {
        const value = document.createElement('code');
        value.textContent = code;
        value.style.cssText = 'display:block;font-family:var(--font-mono);font-size:12px;overflow-wrap:anywhere;margin-top:4px';
        tip.append(value);
      }
      if (meta) {
        const detail = document.createElement('div');
        detail.className = 'cv-tooltip-meta';
        detail.textContent = meta;
        tip.append(detail);
      }
    }
    if (refs?.length) {
      const list = document.createElement('div');
      list.className = 'git-tip-ref-list';
      list.setAttribute('aria-label', 'Branches and tags at this commit');
      for (const ref of refs) {
        const row = document.createElement('div'); row.className = `git-tip-ref${ref.current ? ' current' : ''}`;
        row.setAttribute('aria-label', `${ref.kind === 'tag' ? 'Tag' : ref.kind === 'remote' ? 'Remote branch' : 'Local branch'}: ${ref.name}`);
        const host = document.createElement('span');
        iconComponents.push(mount(Icon, {target:host, props:{name:ref.kind === 'tag' ? 'tag' : ref.kind === 'remote' ? 'cloud' : 'git-branch',size:14}}));
        const label = document.createElement('span'); label.textContent = ref.name;
        row.append(host, label); list.append(row);
      }
      tip.append(list);
    }
    tip.addEventListener('mouseenter', stay);
    tip.addEventListener('mouseleave', leave);
    tip.addEventListener('focusin', stay);
    tip.addEventListener('focusout', leave);
    document.body.append(tip);
    node.setAttribute('aria-describedby', [node.getAttribute('aria-describedby'), tip.id].filter(Boolean).join(' '));
    const anchor = node.getBoundingClientRect();
    const rect = tip.getBoundingClientRect();
    const cursor = typeof content !== 'string' && content.anchor === 'pointer' ? pointer : undefined;
    let left = cursor ? cursor.x + 12 : anchor.left + 12;
    let top = cursor ? (cursor.y + 18 + rect.height <= window.innerHeight - 8 ? cursor.y + 18 : cursor.y - rect.height - 12) : anchor.top >= rect.height + 8 ? anchor.top - rect.height - 6 : anchor.bottom + 6;
    if (node.dataset.tooltipPlacement === 'bottom') {
      left = anchor.left + (anchor.width - rect.width) / 2;
      top = anchor.bottom + 8;
      if (top + rect.height > window.innerHeight - 8) top = anchor.top - rect.height - 8;
    } else if (node.dataset.tooltipPlacement === 'right') {
      left = anchor.right + 6;
      if (left + rect.width > window.innerWidth - 8) left = anchor.left - rect.width - 6;
      top = anchor.top + (anchor.height - rect.height) / 2;
    }
    tip.style.left = `${Math.max(8, Math.min(left, window.innerWidth - rect.width - 8))}px`;
    tip.style.top = `${Math.max(8, Math.min(top, window.innerHeight - rect.height - 8))}px`;
    releaseOverlay = trackPreviewOverlay(tip).destroy;
  }
  function show(event: Event) {
    stay(); // Re-entering cancels the previous leave timer before it can cancel this reveal.
    if (event instanceof MouseEvent) track(event);
    else pointer = undefined;
    if (tip) { stay(); return; }
    clearTimeout(timer);
    if (typeof content !== 'string' && content.instant) render();
    else timer = setTimeout(render, typeof content === 'string' ? 300 : content.delay ?? 300);
  }
  function key(event: KeyboardEvent) { if (event.key === 'Escape') hide(); }
  function scroll(event: Event) { if (!(event.target instanceof Node) || !tip?.contains(event.target)) hide(); }
  if (!delegated) hoverNode.addEventListener('mouseenter', show);
  hoverNode.addEventListener('mousemove', track);
  node.addEventListener('contextmenu', hide);
  node.addEventListener('dragstart', hide);
  if (!delegated) hoverNode.addEventListener('mouseleave', leave);
  if (typeof content === 'string' || content.focus !== false) {
    if (!delegated) node.addEventListener('focusin', show);
    node.addEventListener('focusout', leave);
  }
  node.addEventListener('click', hide);
  window.addEventListener('keydown', key);
  window.addEventListener('scroll', scroll, true);
  window.addEventListener('resize', hide);
  return {
    show, leave,
    update(value: TooltipContent) {
      if (JSON.stringify(value) === JSON.stringify(content)) return;
      content = value;
      if (tip) { hide(); render(); }
    },
    destroy() {
      hide();
      hoverNode.removeEventListener('mousemove', track); node.removeEventListener('contextmenu', hide); node.removeEventListener('dragstart', hide);
      hoverNode.removeEventListener('mouseenter', show); hoverNode.removeEventListener('mouseleave', leave);
      node.removeEventListener('focusin', show); node.removeEventListener('focusout', leave);
      node.removeEventListener('click', hide); window.removeEventListener('keydown', key);
      window.removeEventListener('scroll', scroll, true); window.removeEventListener('resize', hide);
    },
  };
}

// Handle plain HTML titles at the app boundary, including controls mounted in
// portals. Only the current target needs a binding. Rich tooltips own their
// triggers, and documents displayed inside preview frames are separate roots.
export function installTitleTooltips(root: HTMLElement) {
  let active: { node: HTMLElement; binding: ReturnType<typeof bindTooltip> } | undefined;
  let muted: { node: HTMLElement; text: string; label: boolean } | undefined;

  // Only observe the masked attribute on the hovered element. Disconnect for
  // our own writes so even an application update to an empty title is honored.
  const titleChanges = new MutationObserver(refreshTitle);
  function refreshTitle() {
    if (!muted) return;
    const { node } = muted;
    const value = node.getAttribute('title');
    if (muted.label && node.getAttribute('aria-label') === muted.text) {
      if (value) node.setAttribute('aria-label', value);
      else node.removeAttribute('aria-label');
    } else muted.label = false;
    if (active?.node === node) active.binding.update(value ?? '');
    muted.text = value ?? '';
    if (value === null) {
      titleChanges.disconnect();
      muted = undefined;
    } else if (value) mask();
  }
  function mask() {
    if (!muted) return;
    titleChanges.disconnect();
    muted.node.title = '';
    titleChanges.observe(muted.node, { attributes: true, attributeFilter: ['title'] });
  }
  function restoreTitle() {
    if (titleChanges.takeRecords().length) refreshTitle();
    titleChanges.disconnect();
    if (!muted) return;
    const { node, text, label } = muted;
    muted = undefined;
    node.title = text;
    if (label && node.getAttribute('aria-label') === text) node.removeAttribute('aria-label');
  }

  function release() {
    active?.binding.destroy();
    active = undefined;
  }

  function enter(event: Event) {
    const target = event.target;
    if (!(target instanceof Element) || target.closest('[role="tooltip"]')) return;
    const pointer = event.type === 'pointerover';
    if (pointer && (event as PointerEvent).pointerType === 'touch') return;
    const owner = target.closest<HTMLElement>('[title]');
    if (pointer && owner !== muted?.node) restoreTitle();
    const text = owner && owner === muted?.node ? muted.text : owner?.title;
    if (pointer && owner instanceof HTMLElement && text && !muted) {
      // Some icon controls rely on title alone for their accessible name.
      const label = owner.matches('button, a[href], input, textarea, select, [role="button"], iframe') &&
        !owner.hasAttribute('aria-label') && !owner.hasAttribute('aria-labelledby') &&
        !(owner as HTMLInputElement).labels?.length && !owner.textContent?.trim() && !owner.querySelector('img[alt]');
      if (label) owner.setAttribute('aria-label', text);
      muted = { node: owner, text, label };
      mask();
    }
    const trigger = target.closest('[title], [data-tooltip-trigger]');
    if (!text || !(owner instanceof HTMLElement) || trigger?.hasAttribute('data-tooltip-trigger')) {
      if (trigger?.hasAttribute('data-tooltip-trigger')) release();
      return;
    }
    if (active?.node !== owner) {
      release();
      active = { node: owner, binding: bindTooltip(owner, text, true) };
    } else {
      // Re-entry can beat the mutation observer when a row was updated in place.
      active.binding.update(text);
      if (pointer && event instanceof MouseEvent && event.relatedTarget instanceof Node && owner.contains(event.relatedTarget)) return;
    }
    active.binding.show(event);
  }

  function out(event: PointerEvent) {
    const next = event.relatedTarget;
    if (muted && !(next instanceof Node && muted.node.contains(next))) restoreTitle();
    if (active && event.target instanceof Node && active.node.contains(event.target) &&
        !(next instanceof Node && active.node.contains(next))) active.binding.leave();
  }

  const observer = new MutationObserver(records => {
    if (active && !root.contains(active.node)) release();
    if (muted && !root.contains(muted.node)) restoreTitle();
    // On keyboard focus the original title stays available to assistive technology.
    if (active && active.node !== muted?.node && records.some(r => r.type === 'attributes' && r.target === active?.node)) {
      active.binding.update(active.node.title);
    }
  });
  observer.observe(root, { subtree: true, childList: true, attributes: true, attributeFilter: ['title'] });
  root.addEventListener('pointerover', enter, true);
  root.addEventListener('pointerout', out, true);
  root.addEventListener('focusin', enter, true);
  return () => {
    observer.disconnect();
    root.removeEventListener('pointerover', enter, true);
    root.removeEventListener('pointerout', out, true);
    root.removeEventListener('focusin', enter, true);
    release();
    restoreTitle();
  };
}
