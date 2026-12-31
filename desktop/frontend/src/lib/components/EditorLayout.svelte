<script lang="ts">
  import type { Snippet } from "svelte";
  let { children, side, sideLabel, balanced = false }: {
    children: Snippet;
    side: Snippet;
    sideLabel: string;
    balanced?: boolean;
  } = $props();
</script>

<div class="editor-frame min-w-0">
  <div class="editor-columns" class:balanced>
    <div class="editor-fields">{@render children()}</div>
    <aside class="editor-fields rounded-xl border border-edge bg-panel p-4" aria-label={sideLabel}>
      {@render side()}
    </aside>
  </div>
</div>

<style>
  .editor-frame { container: editor / inline-size; }
  .editor-columns, .editor-fields {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 16px;
    align-items: start;
    min-width: 0;
  }
  @container editor (min-width: 680px) {
    .editor-columns {
      grid-template-columns: minmax(0, 1fr) clamp(260px, 31%, 350px);
      gap: clamp(20px, 3cqw, 40px);
    }
    .editor-columns.balanced { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  }
</style>
