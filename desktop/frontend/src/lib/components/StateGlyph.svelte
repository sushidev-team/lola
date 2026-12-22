<script lang="ts">
  import { cubicOut } from 'svelte/easing';
  import { fade } from 'svelte/transition';
  import Icon from './Icon.svelte';
  import type { IconName } from '$lib/icons';

  let { glyph, label = '', cls = '', mono = false, class: extra = '' }: {
    glyph: string; label?: string; cls?: string; mono?: boolean; class?: string;
  } = $props();

  // Status badges share a circular silhouette. Shape and fill distinguish states
  // even without colour; the parent owns the accessible status label.
  const state = $derived(glyph === 'done' ? 'done'
    : glyph === 'review' ? 'review'
    : glyph === 'broken' ? 'broken'
    : glyph === '◉' ? 'attention'
    : glyph === '◐' ? 'working'
    : glyph === 'approved' ? 'approved'
    : glyph === '●' ? 'unread'
    : glyph === '✕' ? (label === 'Orphaned' ? 'orphaned' : 'exited')
    : glyph === '$' ? 'shell' : 'resting');
  // `unread` is a drawn dot, with no icon.
  const names: Record<string, IconName> = {
    done: 'git-merge', review: 'circle', attention: 'circle-alert', broken: 'circle-x', working: 'circle',
    approved: 'circle-check', orphaned: 'circle-help', exited: 'circle-minus',
    shell: 'square-terminal', resting: 'circle',
  };

  // Both layers share one grid cell, so a change of state crossfades without moving the row.
  function cross(node: Element) {
    const still = !node.animate || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    return fade(node, { duration: still ? 0 : 160, easing: cubicOut });
  }
</script>

<span class="state-badge {cls} {extra}" data-state-glyph={glyph} aria-hidden="true">
  {#key state}
    <span class="state-layer" data-state-badge={state} in:cross out:cross>
      {#if names[state]}<Icon name={names[state]} class="state-badge-icon" />{/if}
    </span>
  {/key}
</span>

<style>
  .state-badge { display: inline-grid; width: var(--state-badge-size, 16px); height: var(--state-badge-size, 16px); flex-shrink: 0; vertical-align: middle; }
  .state-layer { position: relative; grid-area: 1 / 1; display: grid; place-items: center; }
  .state-layer :global(.state-badge-icon) { width: 100%; height: 100%; }
  [data-state-badge='working'] { color: var(--color-accent); }
  /* Fixed quarter / three-quarter fills identify workflow stages, not measured progress. */
  [data-state-badge='working']::after { content: ''; position: absolute; inset: 27%; border-radius: 50%; background: conic-gradient(currentColor 0 90deg, transparent 90deg); }
  [data-state-badge='attention'] { color: var(--color-orange); }
  [data-state-badge='broken'] { color: var(--color-bad); }
  [data-state-badge='review'] { color: var(--color-info); }
  [data-state-badge='review']::after { content: ''; position: absolute; inset: 24%; border-radius: 50%; background: conic-gradient(currentColor 0 270deg, transparent 270deg); }
  [data-state-badge='done'] { color: var(--color-magenta); }
  [data-state-badge='approved'] { color: var(--color-good); }
  [data-state-badge='unread'] { color: var(--color-accent); }
  [data-state-badge='unread']::after { content: ''; width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
  :is([data-state-badge='attention'], [data-state-badge='approved']) :global(circle) { fill: currentColor; }
  :is([data-state-badge='attention'], [data-state-badge='approved']) :global(path),
  [data-state-badge='attention'] :global(line) { stroke: var(--color-canvas); }
  :is([data-state-badge='resting'], [data-state-badge='exited'], [data-state-badge='orphaned'], [data-state-badge='shell']) { color: var(--color-faint); }
  [data-state-badge='orphaned'] :global(circle) { stroke-dasharray: 3 4; }
</style>
