<script lang="ts">
  import { onMount, untrack } from "svelte";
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
  const busy = $derived(ssh.startingAgentTabs.has(parent));

  // The daemon only answers yes or no; the row carries enough to say why.
  const refusal = $derived.by(() => {
    if (owner?.canOpenAgentTab) return "";
    if (!owner) return "This session has ended, so there are no files to share.";
    if (owner.location === "ssh") return "An SSH session works on a host with one agent, so it cannot take a second one.";
    if (owner.goalId) return "A goal runs this session with its own agent, so it cannot take a second one.";
    if (owner.bestOf) return "This session is one attempt of a comparison, so it keeps a single agent.";
    if (owner.sandbox) return "This session’s sandbox is set up for one agent only.";
    if (owner.agent === "opencode" && !isAgentless(owner)) return "OpenCode sessions do not support a second conversation.";
    if (isAgentless(owner)) return "This is a shell without a checkout that an agent could work in.";
    return "This session’s checkout cannot be shared with a second agent.";
  });
  const formId = $props.id();

  function close() {
    if (!busy) nav.closeOverlay();
  }

  onMount(() => {
    overlayClose.register(close);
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

<Modal title="New agent conversation" onClose={close} width="440px">
  <form id={formId} class="grid gap-3" onsubmit={(e) => { e.preventDefault(); void start(); }}>
    {#if refusal}
    <p class="text-ink">{refusal}</p>
    <p class="text-ink-2">Start a new session to work beside it.</p>
    {:else}
    <p class="text-ink-2">It works in the same files as {owner?.title || owner?.issue || store.displayNameFor(nav.overlayProject)}.</p>
    <label class="grid min-w-0 gap-1.5 text-ink">Coding agent
      <Select bind:value={agentKind} disabled={busy}>
        <option value="claude">Claude</option>
        <option value="codex">Codex</option>
      </Select>
    </label>
    {/if}
    {#if error}<p class="text-sm text-bad" role="alert">{error}</p>{/if}
  </form>
  {#snippet footer()}
    <div class="dialog-actions">
      <Button class="cancel" onclick={close} disabled={busy}>Cancel</Button>
      {#if refusal}
        <Button data-initial-focus variant="primary" onclick={() => nav.newSession(nav.overlayProject)}>New session…</Button>
      {:else}
        <Button data-initial-focus variant="primary" type="submit" form={formId} loading={busy}>Start agent <span aria-hidden="true">↩</span></Button>
      {/if}
    </div>
  {/snippet}
</Modal>
