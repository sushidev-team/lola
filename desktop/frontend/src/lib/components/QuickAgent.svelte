<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import { nav } from "$lib/nav.svelte";
  import { overlayClose } from "$lib/overlayClose";
  import { isAgentless } from "$lib/sessionview";
  import { ssh } from "$lib/ssh.svelte";
  import { store } from "$lib/store.svelte";
  import Button from "./Button.svelte";
  import Modal from "./Modal.svelte";
  import Select from "./Select.svelte";

  const source = nav.overlayTab;
  const parent = store.sessionById(source)?.agentTabParent || source;
  const owner = $derived(store.sessionById(parent));
  const initial = untrack(() => owner && !isAgentless(owner) ? owner.agent : store.projectByName(nav.overlayProject)?.agent);
  let agentKind = $state(initial === "codex" ? "codex" : "claude");
  let error = $state("");
  let form: HTMLFormElement;
  const busy = $derived(ssh.startingAgentTabs.has(parent));

  function close() {
    if (!busy) nav.closeOverlay();
  }

  onMount(() => {
    overlayClose.register(close);
    void tick().then(() => form?.querySelector<HTMLButtonElement>('button[type="submit"]')?.focus());
    return () => overlayClose.unregister(close);
  });

  async function start() {
    if (busy || !owner?.canOpenAgentTab) return;
    error = "";
    const next = await ssh.startAgentTab(owner, agentKind);
    if (!next) {
      error = store.flash?.kind === "bad" ? store.flash.text : "The agent didn’t start. Try again.";
      return;
    }
    nav.closeOverlay();
    if (nav.focusedTerm === source) {
      ssh.selectStripTab(source, { owner: next, cell: { key: "conversation", kind: "conversation" } });
    }
  }
</script>

<Modal title="New agent conversation" onClose={close} width="400px">
  <form bind:this={form} class="grid gap-3" onsubmit={(e) => { e.preventDefault(); void start(); }}>
    <p class="text-sm text-faint">This tab shares the files in {owner?.issue || store.displayNameFor(nav.overlayProject)}.</p>
    <label class="grid min-w-0 gap-1.5 text-sm">Coding agent
      <Select bind:value={agentKind} disabled={busy}>
        <option value="claude">Claude</option>
        <option value="codex">Codex</option>
      </Select>
    </label>
    {#if error}<p class="text-sm text-bad" role="alert">{error}</p>{/if}
    <div class="dialog-actions">
      <Button class="cancel" onclick={close} disabled={busy}>Cancel</Button>
      <Button variant="primary" type="submit" loading={busy} disabled={!owner?.canOpenAgentTab}>Start agent <span aria-hidden="true">↩</span></Button>
    </div>
  </form>
</Modal>
