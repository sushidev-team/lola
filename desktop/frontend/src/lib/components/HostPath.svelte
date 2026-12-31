<script lang="ts">
  import { untrack } from "svelte";
  import Modal from "./Modal.svelte";
  import Button from "./Button.svelte";
  let { start, kind, done }: { start: string; kind: "folder" | "file"; done: (value: string) => void } = $props();
  let path = $state(untrack(() => start));
  const formId = $props.id();
</script>

<Modal title="Choose a {kind} on {location.hostname}" onClose={() => done("")}>
  <form id={formId} onsubmit={e => { e.preventDefault(); if (path.trim()) done(path.trim()); }}>
    <label class="grid gap-2">Path on the computer running Lola
      <input data-initial-focus required spellcheck="false" autocomplete="off" autocapitalize="none"
        class="rounded border border-edge bg-canvas px-2 py-1.5 font-mono" bind:value={path} />
    </label>
  </form>
  {#snippet footer()}
    <Button onclick={() => done("")}>Cancel</Button>
    <Button variant="primary" type="submit" form={formId} disabled={!path.trim()}>Use {kind}</Button>
  {/snippet}
</Modal>
