<script lang="ts">
  import { tick } from "svelte";
  import { askPreviewQuestion } from "$lib/previewchat";
  import type { OpenPreviewTab } from "$lib/preview.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { tab, onhandoff, starting }: {
    tab: OpenPreviewTab; onhandoff?: () => void; starting: boolean;
  } = $props();
  const chat = $derived(tab.chat);
  let bottom = $state<HTMLDivElement>();
  $effect(() => {
    chat.turns.length;
    chat.pending;
    void tick().then(() => bottom?.scrollIntoView?.({ block: "nearest" }));
  });
</script>

<div class="grid min-h-0 grid-rows-[minmax(0,1fr)_auto] gap-3 p-3">
  <div class="min-h-0 space-y-4 overflow-auto" role="log" aria-label="Quick chat messages">
    {#if !chat.turns.length}
      <p class="text-sm text-faint">Pick an element and choose <strong>Ask in chat</strong> to include its visible text.</p>
    {/if}
    {#each chat.turns as turn}
      <div class="ml-auto w-fit max-w-[90%] whitespace-pre-wrap break-words rounded-lg bg-sel px-3 py-2 text-sm">{turn.question}</div>
      {#if turn.selection}<p class="truncate text-xs text-faint" title={turn.selection.selector}>{turn.selection.text || turn.selection.selector}</p>{/if}
      {#if turn.answer}<p class="whitespace-pre-wrap break-words text-sm leading-relaxed">{turn.answer}</p>{/if}
    {/each}
    {#if chat.pending}<p role="status" class="text-sm text-faint">Thinking…</p>{/if}
    <div bind:this={bottom}></div>
  </div>
  <form class="grid gap-2" onsubmit={e => { e.preventDefault(); void askPreviewQuestion(tab); }}>
    {#if chat.error}<p role="alert" class="text-sm text-warn">{chat.error}</p>{/if}
    {#if chat.selection}<p class="truncate text-xs text-faint" title={chat.selection.selector}>Selected · {chat.selection.text || chat.selection.selector}</p>{/if}
    <textarea aria-label="Quick chat question" placeholder="Ask about this page…" rows="3" maxlength="4000" readonly={chat.pending}
      class="w-full resize-y rounded-md border border-edge bg-panel p-2 text-sm" bind:value={chat.draft}
      onkeydown={e => {
        if (e.key === "Enter" && !e.shiftKey && !e.metaKey && !e.altKey && !e.ctrlKey && !e.isComposing && e.keyCode !== 229) {
          e.preventDefault();
          if (!e.repeat) void askPreviewQuestion(tab);
        }
      }}></textarea>
    <div class="flex flex-wrap items-center justify-end gap-2">
      {#if chat.turns.length && onhandoff}
        <Button size="sm" class="mr-auto" disabled={chat.pending || starting} title="Bring this chat into the coding agent’s message draft" onclick={onhandoff}>
          <Icon name="message-square-text" size={14}/>Continue in Conversation
        </Button>
      {/if}
      <Button size="sm" type="submit" variant="primary" disabled={!chat.draft.trim() || chat.pending}><Icon name="send" size={14}/>Ask</Button>
    </div>
  </form>
</div>
