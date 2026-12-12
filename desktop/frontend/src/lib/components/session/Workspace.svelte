<script lang="ts">
  // The conversation: band and host bar, then the column with the story and the action zone,
  // inside the dock. Always rendered, with `sessionId` possibly empty, and it holds its own
  // {#if}{#key} for the same reason TerminalCell does: Enter and Esc would otherwise flip a
  // branch in a parent's template with a terminal inside it, the parked one below.
  //
  // CSS grid throughout. WKWebView does not stretch a flex child in a flex column, so every fill
  // here is a grid cell. The band and each wrapper always render, or auto-placement would shift
  // the `minmax(0,1fr)` row out from under the body.
  //
  // A host's xterm stays mounted behind the column, parked at its last measured size, because
  // FitAddon would otherwise tell tmux the pane is two columns wide and reflow the human's shell.
  // Its session is never in `Shells`, and it is mounted only here: one tmux session with two
  // xterm clients would fight over its size.
  import type { Rect } from "$lib/docklayout";
  import { untrack, type Snippet } from "svelte";
  import { store } from "$lib/store.svelte";
  import { ssh } from "$lib/ssh.svelte";
  import { preview } from "$lib/preview.svelte";
  import { deriveSide, sideHasContent } from "$lib/sessionside";
  import { changesOffered } from "$lib/sessionview";
  import { inScope } from "$lib/turns";
  import { bandTier, isEnded, tierBandClass } from "$lib/ssh";
  import SSHTerminalPane from "../ssh/SSHTerminalPane.svelte";
  import DockArea from "../ssh/dock/DockArea.svelte";
  import HostBar from "../ssh/HostBar.svelte";
  import ConversationUpdates from "./ConversationUpdates.svelte";
  import ConversationColumn from "./ConversationColumn.svelte";
  import { OVERVIEW_PANEL, SIDE_MIN_WIDTH } from "$lib/sessionpanels";

  let { sessionId = "", covered = false, sidePanels = false, onmain, header }: { sessionId?: string; covered?: boolean; sidePanels?: boolean; header?: Snippet; onmain?: (rect: Rect, host: HTMLElement) => void } = $props();

  const view = $derived(ssh.view(sessionId));
  const session = $derived(sessionId ? store.sessionById(sessionId) : undefined);

  const conn = $derived(view.active());
  // Fallback picks by urgency, which moves. Pin it, so a request arriving on another host never
  // flips the one being read.
  $effect(() => {
    if (conn && conn.id !== view.activeConn) view.activeConn = conn.id;
  });
  const shown = $derived(view.connections.filter((c) => c.state !== "denied"));
  const band = $derived(tierBandClass(bandTier(shown, view.scope)));

  // Which host's shell is parked: the one the strip picked, else the active connection's.
  const shell = $derived(view.connections.find((c) => c.id === view.shellConn && !isEnded(c)) ?? conn);
  const hasTerminal = $derived(!!shell && !isEnded(shell));
  const showTerminal = $derived(hasTerminal && view.narrow === "terminal");
  // The shell on show ended. Falling through to another host's would hand that host the next
  // keystrokes with no one having asked, so this goes back to the story, and arriving there is
  // what returns the keyboard to the composer.
  $effect(() => {
    if (view.narrow === "terminal" && (!hasTerminal || (view.shellConn && shell?.id !== view.shellConn))) view.narrow = "stream";
  });
  // Report and the drawer hold window-level Esc handlers, and Esc on a terminal is its program's.
  // Neither is on show from one, so neither stays open behind it.
  $effect(() => {
    if (covered || showTerminal) {
      untrack(() => {
        view.reportOpen = false;
        view.dockDrawer = false;
      });
    }
  });

  let paneEl = $state<HTMLDivElement | null>(null);
  let parked = $state({ w: 640, h: 480 });
  $effect(() => {
    const el = paneEl;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      if (!showTerminal || !el.clientWidth) return;
      parked = { w: el.clientWidth, h: el.clientHeight };
    });
    ro.observe(el);
    return () => ro.disconnect();
  });

  // The agent's account: a sidebar once it has used one and the column has room. Below that, and
  // when hidden, it stays one line over the story. Measured, never a guess: the band under the list
  // and the open session are the same width, so they make the same choice.
  let rootWidth = $state(0);
  const attachWidth = (el: HTMLElement) => {
    if (typeof ResizeObserver === "undefined") return;
    rootWidth = el.clientWidth;
    const ro = new ResizeObserver(() => (rootWidth = el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  };
  const sideHas = $derived(!!session && (changesOffered(session) || sideHasContent(deriveSide(inScope(view.items, view.scope), session.board), session.board)));
  const sideFits = $derived(rootWidth >= SIDE_MIN_WIDTH && sideHas);
  // ⌘N reads this: in a column too narrow to seed the panels it still has an account to open.
  $effect(() => {
    const has = sideHas;
    untrack(() => (view.sideOffered = has));
  });
  const side = $derived(sideFits && !view.dockHidden);
  // The menu's Report asks for the account. With a sidebar there is no overlay to open.
  $effect(() => {
    if (view.reportOpen && sideFits) {
      untrack(() => {
        view.reportOpen = false;
        view.openWidget(OVERVIEW_PANEL);
      });
    }
  });

</script>

{#if sessionId}
  {#key sessionId}
    {#if preview.conversationSession !== sessionId}<ConversationUpdates {sessionId} />{/if}
    <div class="grid h-full min-h-0 w-full grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)] bg-canvas" data-ssh-workspace {@attach attachWidth}>
      <DockArea {sessionId} covered={covered && !sidePanels} details={sideFits} {onmain}>
        {#snippet mainHeader()}
          {@render header?.()}
          <div class="{shown.length > 0 ? 'h-0.5' : 'h-0'} {band}" aria-hidden="true" data-tier-band></div>
          {#if shown.length > 0}<HostBar {sessionId} />{/if}
        {/snippet}

        {#if !showTerminal && preview.conversationSession !== sessionId}
          <ConversationColumn {sessionId} {covered} {side} onside={sideFits ? () => view.openWidget(OVERVIEW_PANEL) : undefined}
            onraw={session ? () => ssh.selectCell(session.id, { key: "terminal", kind: "terminal" }) : undefined} />
        {/if}

        {#if hasTerminal && shell}
          <!-- Parked, not unmounted. See the note at the top of this file. -->
          <div
            bind:this={paneEl}
            class="min-h-0 min-w-0 {showTerminal ? '' : 'pointer-events-none invisible absolute top-0 left-0'}"
            style={showTerminal ? "" : `width:${parked.w}px;height:${parked.h}px`}
            inert={!showTerminal}
          >
            <SSHTerminalPane {sessionId} conn={shell} chrome={false} />
          </div>
        {/if}
      </DockArea>
    </div>
  {/key}
{/if}
