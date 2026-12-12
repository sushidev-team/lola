<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { ssh } from "$lib/ssh.svelte";
  import { dockCards } from "$lib/ssh";
  import { dropTargetId } from "$lib/composerpaste";
  import TimelineSlot from "./TimelineSlot.svelte";
  import ActionZone from "./ActionZone.svelte";

  let { sessionId, covered = false, side = false, onside, onraw }: {
    sessionId: string; covered?: boolean; side?: boolean; onside?: () => void; onraw?: () => void;
  } = $props();
  const view = $derived(ssh.view(sessionId));
  const conn = $derived(view.active());
  const cards = $derived(dockCards(conn ? [conn] : [], view.tabItems, conn?.id ?? ""));
  const deciding = $derived(cards[0]?.kind === "approval" || cards[0]?.kind === "go");

  // Clicking the story without selecting anything returns the keyboard to the composer. A person
  // who clicked to read should be able to type next, and a selection they just made is theirs.
  function clickStory(e: MouseEvent) {
    const t = e.target as HTMLElement | null;
    if (!t || t.closest("button,a,input,textarea,select,summary,[role='button'],[tabindex]")) return;
    const sel = window.getSelection?.();
    if (sel && !sel.isCollapsed) return;
    view.composerFocus++;
  }
</script>

<!-- A size container, so the dock's cap is a share of THIS column. The rows live on an
     inner grid, because a container query cannot restyle its own container. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="relative min-h-0 min-w-0 bg-canvas [container-type:size] {store.alive ? '' : 'ssh-offline'}" class:invisible={covered} inert={covered} onclick={clickStory} data-conversation data-file-drop-target id={dropTargetId(sessionId)}>
  <div data-drop-hint aria-hidden="true">
    <div class="sheets"><span class="sheet"></span><span class="sheet"></span><span class="sheet"></span></div>
    <p>Drop images to attach</p>
  </div>
  <div class="ssh-col absolute inset-0 grid" data-carded={cards.length > 0 ? "" : undefined} data-deciding={deciding ? "" : undefined}>
    <TimelineSlot {sessionId} {covered} {side} {onside} {onraw} />
    <ActionZone {sessionId} {covered} />
  </div>
</div>
