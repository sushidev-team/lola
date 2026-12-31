<script lang="ts">
  import { cubicOut, cubicIn } from "svelte/easing";
  import Button from "$lib/components/Button.svelte";
  import LolaSprite from "./work/LolaSprite.svelte";
  import { work } from "$lib/work.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import type { IconName } from "$lib/icons";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { measureToast, type ToastAnchor } from "$lib/toastanchor";
  import { tick } from "svelte";
  import { overlapsNativePreview, trackPreviewOverlay, updateOverlayGeometry } from "$lib/previewoverlays";

  // The transient action result ("Killed eng-123", "Config reloaded", an error).
  // It used to live in the footer, where a message appearing and vanishing made
  // a permanent row twitch and pushed the hint text around. As a toast it
  // costs no layout at all.
  //
  // No timer here: store.setFlash clears itself (4s, 8s for an error), hovering
  // holds it, and a second timer would only be a second thing to get out of sync.
  //
  // z-45 sits above the z-40 modal backdrop — an action fired from inside a
  // guarded config form still reports — but below SessionMenu's z-50 popup.

  let anchor = $state<ToastAnchor | null>(null);
  async function place() {
    // What changed the view may still be rendering in this same flush.
    await tick();
    if (!store.flash) return;
    anchor = measureToast(document, nav.view === "cockpit", !!store.flash.manager);
    await tick();
    updateOverlayGeometry();
  }
  $effect(() => {
    if (!store.flash) return;
    void [nav.view, nav.overlay, nav.focusedTerm, nav.sidebarOpen, confirm.request];
    void place();
    if (typeof ResizeObserver === "undefined") return;
    if (store.flash.manager && nav.sidebarOpen) {
      const status = document.querySelector("[data-sidebar-status]");
      if (status) {
        const observer = new ResizeObserver(() => void place());
        observer.observe(status);
        return () => observer.disconnect();
      }
    }
    if (nav.view === "work") {
      const observer = new ResizeObserver(() => void place());
      const pane = document.querySelector("main [data-work-pane]");
      if (pane) {
        const observe = () => {
          observer.disconnect();
          observer.observe(pane.querySelector("[data-work-messages]") ?? pane);
        };
        observe();
        const pages = new MutationObserver(observe);
        pages.observe(pane, {childList:true});
        return () => { pages.disconnect(); observer.disconnect(); };
      }
    }
  });

  const ICON: Record<"good" | "warn" | "bad", IconName> = {
    good: "circle-check",
    warn: "circle-alert",
    bad: "circle-x",
  };
  const TONE = {
    good: "text-good",
    warn: "text-warn",
    bad: "text-bad",
  } as const;

  // No motion for reduced-motion users, and none where the Web Animations API
  // is missing (jsdom): Svelte drives transitions through element.animate.
  const reduced =
    typeof window === "undefined" ||
    typeof Element.prototype.animate !== "function" ||
    !!window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches;

  // |global on both: the toast's nearest block is the {#key} that lives and
  // dies with the {#if}, and a local transition does not play when its block
  // is created or destroyed by an ancestor — the first toast and its exit
  // would just snap. A new message (key change) cross-fades the same way.
  // Rise + fade + a hint of scale on the way in; a quicker drop on the way out.
  function enter(node: Element) {
    return {
      duration: reduced || overlapsNativePreview(node) ? 0 : 220,
      easing: cubicOut,
      css: (t: number, u: number) =>
        `opacity:${t}; transform: translateY(${u * (anchor?.bottom ? 10 : -10)}px) scale(${0.97 + 0.03 * t});`,
    };
  }
  function leave(node: Element) {
    return {
      duration: reduced || overlapsNativePreview(node) ? 0 : 160,
      easing: cubicIn,
      css: (t: number, u: number) =>
        `opacity:${t}; transform: translateY(${u * (anchor?.bottom ? 6 : -6)}px) scale(${0.98 + 0.02 * t});`,
    };
  }
</script>

<svelte:window onresize={() => void place()} />

<!-- The live region is ALWAYS in the DOM and only its contents change. A
     role="status" created together with its text is commonly missed by screen
     readers — the region has to exist before the announcement is written into
     it. The wrapper is inert and invisible when there is no flash. -->
<div
  class="pointer-events-none no-drag fixed top-3 left-1/2 z-[45] w-[min(24rem,calc(100vw-2rem))] -translate-x-1/2 empty:hidden"
  style:left={anchor ? `${anchor.left}px` : undefined}
  style:top={anchor?.bottom !== undefined ? "auto" : anchor ? `${anchor.top}px` : undefined}
  style:bottom={anchor?.bottom !== undefined ? `${anchor.bottom}px` : undefined}
  style:width={anchor ? `${anchor.width}px` : undefined}
  role="status"
  aria-live="polite"
>
  {#if store.flash}
    {@const flash = store.flash}
    {#key flash}
      <div
        use:trackPreviewOverlay
        onintroend={updateOverlayGeometry}
        class:manager-update={!!flash.manager}
        class="toast pointer-events-auto relative grid grid-cols-[auto_minmax(0,1fr)_auto] {flash.manager ? 'items-center' : 'items-start'} gap-2.5 overflow-hidden rounded-lg border border-edge bg-panel py-2.5 pr-2 pl-3 text-sm text-ink"
        role="presentation"
        onmouseenter={() => store.holdFlash(true)}
        onmouseleave={() => store.holdFlash(false)}
        onfocusin={() => store.holdFlash(true)}
        onfocusout={() => store.holdFlash(false)}
        in:enter|global
        out:leave|global
      >
        {#if flash.manager}
          {@const owner = work.data.managers.find(m => m.id === flash.manager?.id)}
          <LolaSprite manager={owner} name={owner?.name ?? flash.manager.name} instructions={owner?.instructions}
            avatar={owner?.avatar ?? 1} reaction={flash.manager.pose} size={46}/>
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <div class="min-w-0 flex-[1_1_7rem]">
              <div class="truncate">
                <span class="font-semibold">{owner?.name ?? flash.manager.name}</span>
                {#if flash.manager.automation}<span class="text-faint"> · {flash.manager.automation}</span>{/if}
              </div>
              <p class="break-words text-ink-2">{flash.text}</p>
            </div>
            {#if flash.action}
              <Button size="sm" variant="primary" onclick={() => {const action=flash.action; store.dismissFlash(); void action?.run();}}>{flash.action.label}</Button>
            {/if}
          </div>
        {:else}
          <span class="mt-px {TONE[flash.kind]}"><Icon name={ICON[flash.kind]} size={16} /></span>
          <div class="selectable min-w-0 py-px break-words">
            <span class:font-medium={!!flash.description}>{flash.text}</span>
            {#if flash.description}<p class="mt-1 text-ink-2">{flash.description}</p>{/if}
            {#if flash.action}<Button size="xs" variant="secondary" class="mt-2" onclick={() => {const action=flash.action; store.dismissFlash(); void action?.run();}}>{flash.action.label}</Button>{/if}
          </div>
        {/if}
        <Button size="xs" icon aria-label="Dismiss" onclick={() => store.dismissFlash()}>
          <Icon name="x" size={14} />
        </Button>
      </div>
    {/key}
  {/if}
</div>

<style>
  .manager-update {
    container: manager-notification / inline-size;
  }
  @container manager-notification (max-width: 290px) {
    .manager-update > :global(button:last-child) { align-self: start; }
  }
  .toast {
    /* Depth so the toast reads as floating above the panes. */
    box-shadow: 0 8px 24px -8px rgb(0 0 0 / 0.45), 0 2px 6px -2px rgb(0 0 0 / 0.25);
  }
</style>
