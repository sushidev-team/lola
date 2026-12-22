<script lang="ts">
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import Icon from "./Icon.svelte";
  import Modal from "./Modal.svelte";
  import Button from "./Button.svelte";

  let { project }: { project: string } = $props();
  let message = $state("");
  let sending = $state(false);
  let result = $state("");
  const id = $props.id();
  const live = $derived(store.projectByName(project)?.liveCounted ?? 0);

  async function send() {
    const text = message.trim();
    if (!text || sending) return;
    sending = true;
    result = "";
    try {
      const response = await store.broadcast(project, text);
      if (response) {
        result = response.message || "";
        message = "";
      }
    } finally {
      sending = false;
    }
  }
</script>

<Modal title={`Broadcast to ${store.displayNameFor(project)}`} onClose={() => nav.closeOverlay()}>
  <form id={id} class="grid gap-3" onsubmit={(e) => { e.preventDefault(); void send(); }}>
    <p class="text-ink-2">{live === 0 ? "No agent is running in this project." : `Every live agent here gets this message (${live} running). A busy agent gets it when it is idle.`}</p>
    <textarea data-initial-focus class="min-h-28 w-full resize-y rounded-md border border-edge bg-canvas px-3 py-2 text-ink outline-none placeholder:text-placeholder focus:border-accent"
      bind:value={message} maxlength="4000" aria-label="Broadcast message" placeholder="Rebase on main before you continue."
      onkeydown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); void send(); } }}></textarea>
    {#if result}<p role="status" class="flex items-center gap-1.5 text-ink-2"><span class="text-good"><Icon name="check" size={14} /></span><span>{result}</span></p>{/if}
  </form>
  {#snippet footer()}
    <div class="dialog-actions">
      <Button class="cancel" size="md" onclick={() => nav.closeOverlay()}>{result ? "Close" : "Cancel"}</Button>
      <Button type="submit" form={id} variant="primary" size="md" loading={sending} disabled={!message.trim()}>Send to agents</Button>
    </div>
  {/snippet}
</Modal>
