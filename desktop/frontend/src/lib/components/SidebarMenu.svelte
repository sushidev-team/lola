<script lang="ts">
  import type { Snippet } from 'svelte';

  let { point, label, onclose, onback, children }: {
    point: { x: number; y: number };
    label: string;
    onclose: () => void;
    onback?: () => void;
    children: Snippet;
  } = $props();

  let menu: HTMLDivElement;
  const items = () => Array.from(menu.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)'));

  // Measure each page, including a long list of repositories, at its actual size.
  $effect(() => {
    const { x, y } = point;
    const { width, height } = menu.getBoundingClientRect();
    menu.style.left = `${Math.max(4, Math.min(x, window.innerWidth - width - 4))}px`;
    menu.style.top = `${Math.max(4, Math.min(y, window.innerHeight - height - 4))}px`;
    const rows = items();
    // The first row on a nested page is Back. Focus the first available action.
    const first = onback && rows.length > 1 ? rows[1] : rows[0];
    first?.focus();
  });

  // Capture Escape before the app's shortcuts, even if focus has moved.
  $effect(() => {
    function escape(event: KeyboardEvent) {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      event.stopPropagation();
      (onback ?? onclose)();
    }
    window.addEventListener('keydown', escape, true);
    return () => window.removeEventListener('keydown', escape, true);
  });

  function navigate(event: KeyboardEvent) {
    event.stopPropagation();
    if (event.key === 'Tab') { onclose(); return; }
    if (event.key === 'ArrowLeft' && onback) { event.preventDefault(); onback(); return; }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    const rows = items();
    const at = rows.indexOf(document.activeElement as HTMLButtonElement);
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? rows.length - 1
      : (at + (event.key === 'ArrowUp' ? -1 : 1) + rows.length) % rows.length;
    rows[next]?.focus();
  }
</script>

<div bind:this={menu} role="menu" tabindex="-1" aria-label={label}
  class="fixed z-50 max-h-[calc(100vh-8px)] w-56 max-w-[calc(100vw-8px)] overflow-y-auto rounded-lg border border-edge bg-panel p-1 shadow-xl"
  onkeydown={navigate} oncontextmenu={e => e.preventDefault()}>
  {@render children()}
</div>
