<script lang="ts">
  import { browserUI } from "$lib/browser";
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import { newSessionHere } from "$lib/projectActions";
  import Button from "./Button.svelte";
  import SetupChecklist from "./SetupChecklist.svelte";

  // The workspace with no session in it, over the pane it would fill. It can be blank for four
  // reasons, and each one says what is true and offers the one step that changes it. Unlike the
  // TUI the app never starts the daemon itself, so a dead one must be recoverable from here.
  //
  // Reads the store directly (leaf component): a view container can't thread live connectivity
  // flags in the production WKWebView. See WKWEBVIEW_REACTIVITY in Cockpit.svelte.
  type Empty = { title: string; text: string; label?: string; key?: string; setup?: boolean; run?: () => unknown };
  const empty = $derived.by<Empty | null>(() => {
    if (nav.focusedTerm || nav.selectedId) return null;
    // No push yet: stay neutral so a cold start never flashes "not running".
    if (!store.connected) return { title: "Connecting…", text: "" };
    if (!store.alive && browserUI) return {
      title: "Waiting for Lola",
      text: "The daemon isn’t responding. Check the host and reconnect.",
      label: "Reconnect", run: () => location.reload(),
    };
    if (!store.alive) return {
      title: "Lola's daemon isn't running",
      text: "It watches Linear and runs your agents. Until it starts, nothing is picked up and no session can open.",
      label: "Start daemon", run: () => store.startDaemon(),
    };
    if (store.starting.length) return { title: "Starting a session…", text: "It opens here when its agent is ready." };
    if (!store.projects.length) return {
      title: "Add your first project",
      text: "Choose a folder with a Git repository. Lola gives each session its own copy to work in.",
      label: "Add project", setup: true, run: () => nav.openOverlay("project", ""),
    };
    if (!store.sessions.length) return {
      title: "No sessions yet",
      text: "Start one yourself, or let a project pick up its issues from Linear.",
      label: "New session", key: "C", run: newSessionHere,
    };
    return { title: "No session open", text: "Choose one in the sidebar." };
  });

  let starting = $state(false);
  async function act(run: () => unknown) {
    starting = true;
    try { await run(); } finally { starting = false; }
  }
</script>

{#if empty}
  <div class="absolute inset-0 z-10 grid place-items-center overflow-y-auto bg-canvas px-6 py-6" data-sessions-empty>
    <div class="grid w-full grid-cols-[minmax(0,360px)] justify-center justify-items-center text-center">
      <h2 class="text-lg text-ink">{empty.title}</h2>
      {#if empty.text}<p class="copy mt-1.5 text-faint">{empty.text}</p>{/if}
      {#if empty.run}
        <Button variant="primary" size="md" class="mt-4" loading={starting} onclick={() => act(empty.run!)}>{empty.label}{#if empty.key}<span class="text-sm font-normal opacity-70" aria-hidden="true">{empty.key}</span>{/if}</Button>
      {/if}
      <!-- First run: what is still missing on this Mac, under the step it gets in the way of. -->
      {#if empty.setup}<div class="mt-8 w-full text-left"><SetupChecklist compact dismissKey="sidebar" /></div>{/if}
    </div>
  </div>
{/if}
