<script lang="ts">
  // What a full-page view shows when it has no rows: one true sentence, at most one line of
  // help, one action.
  import type { Snippet } from "svelte";
  import type { IconName } from "$lib/icons";
  import Icon from "./Icon.svelte";

  let {
    icon,
    title,
    body = "",
    tone = "plain",
    children,
  }: { icon: IconName; title: string; body?: string; tone?: "plain" | "bad"; children?: Snippet } = $props();
</script>

<div class="grid min-h-full place-content-center justify-items-center gap-1.5 px-6 py-16 text-center" role={tone === "bad" ? "alert" : "status"}>
  <span class="mb-1.5 {tone === 'bad' ? 'text-bad' : 'text-faint'}"><Icon name={icon} size={24} /></span>
  <p class="text-lg text-ink">{title}</p>
  {#if body}<p class="selectable max-w-[52ch] text-balance text-ink-2 [overflow-wrap:anywhere]">{body}</p>{/if}
  {#if children}<div class="mt-3 flex items-center gap-2">{@render children()}</div>{/if}
</div>
