<script lang="ts">
  import { untrack } from "svelte";
  let { limit = 30 }: { limit?: number } = $props();
  import { store } from "$lib/store.svelte";
  import { eventPhrase } from "$lib/theme";
  import Icon from "./Icon.svelte";
  import type { IconName } from "$lib/icons";
  import TimeAgo from "./TimeAgo.svelte";

  // The ONLY reader of store.activity anywhere in the app. store.setActivity
  // defers its write to a macrotask so it lands in a separate flush from
  // sessions; an activity read sitting next to a session read is the same-flush
  // corruption that once froze the sessions list. Keep this read here.

  // Red and orange words only where someone has to act; the rest of the log is neutral text
  // behind a mark.
  function look(to: string): { icon: IconName; mark: string; text: string } {
    switch (to) {
      case "needs_input": return { icon: "circle-alert", mark: "text-orange", text: "text-orange" };
      case "changes_requested": return { icon: "circle-alert", mark: "text-orange", text: "text-orange" };
      case "ci_failed":
      case "merge_conflict":
      case "dead": return { icon: "circle-x", mark: "text-bad", text: "text-bad" };
      case "approved": return { icon: "circle-check", mark: "text-good", text: "text-ink-2" };
      case "merged": return { icon: "git-merge", mark: "text-magenta", text: "text-ink-2" };
      case "working": return { icon: "circle-dot", mark: "text-info", text: "text-ink-2" };
      default: return { icon: "circle", mark: "text-faint", text: "text-ink-2" };
    }
  }
  // Untracked: a session read here must not join the activity flush (see above).
  const title = (ev: { id: string; title?: string }) => ev.title || untrack(() => store.sessionById(ev.id)?.title) || "Untitled session";
  const phrase = (from: string, to: string) => {
    if (to === "changes_requested" && from) return "Changes requested";
    const p = eventPhrase(from, to);
    return p[0].toUpperCase() + p.slice(1);
  };
</script>

{#if store.activity.length === 0}
  <p class="py-6 text-center text-ink-2">No activity yet. Sessions report here when they need you, finish or fail.</p>
{:else}
  <ul class="divide-y divide-edge/40">
    <!-- 30, not 40: the sidebar's activity track is shorter than the old rail
         panel, and rows nobody can scroll to are just retained memory. -->
    {#each store.activity.slice(0, limit) as ev (ev.id + ev.to + ev.ago)}
      {@const l = look(ev.to)}
      <li class="grid min-h-7 min-w-0 grid-cols-[14px_minmax(0,1fr)_72px_136px_36px] items-center gap-x-2.5">
        <Icon name={l.icon} size={14} class={l.mark} />
        <span class="truncate text-ink" title={title(ev)}>{title(ev)}</span>
        <span class="num truncate text-sm text-faint" title={ev.issue || ev.id}>{ev.issue || ev.id.slice(0, 6)}</span>
        <span class="truncate text-sm {l.text}">{phrase(ev.from, ev.to)}</span>
        {#if ev.at}
          <TimeAgo at={ev.at} ago={false} class="text-right text-sm text-faint" />
        {:else}
          <span class="num text-right text-sm text-faint">{ev.ago}</span>
        {/if}
      </li>
    {/each}
  </ul>
{/if}
