<script lang="ts">
  import Icon from "$lib/components/Icon.svelte";
  import type { Snippet } from "svelte";
  import Button from "./Button.svelte";
  import { scrollfade } from "$lib/scrollfade";
  import HelpText from "./HelpText.svelte";
  let {
    title,
    titleHelp = "",
    onClose,
    width = "560px",
    height,
    bodyClass,
    children,
    footer,
    onkey,
    portal = false,
    fullscreen = false,
    visible = true,
    describedBy,
    headerContent,
  }: {
    title: string;
    titleHelp?: string;
    onClose: () => void;
    width?: string;
    /** Keeps the box this tall whatever it shows (still capped at the window). */
    height?: string;
    bodyClass?: string;
    children: Snippet;
    footer?: Snippet;
    onkey?: (event: KeyboardEvent) => void;
    portal?: boolean;
    fullscreen?: boolean;
    /** Park the dialog and its live contents until it is shown again. */
    visible?: boolean;
    describedBy?: string;
    /** Replaces the title text with a toolbar of the caller's own (the title stays the dialog's accessible name). */
    headerContent?: Snippet;
  } = $props();

  function placeOverlay(node: HTMLElement) {
    if (portal) document.body.appendChild(node);
    return { destroy() { if (portal) node.remove(); } };
  }
  let dialog: HTMLDivElement;
  // Read before the children mount: one of them may take focus for itself.
  let opener = document.activeElement as HTMLElement | null;

  function focusables(): HTMLElement[] {
    return Array.from(
      dialog.querySelectorAll<HTMLElement>(
        'iframe,summary,a[href],button:not([disabled]),input:not([disabled]),textarea:not([disabled]),select:not([disabled]),[tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => {
      if (el.tabIndex < 0 || el.closest("[hidden], [inert]")) return false;
      let ancestor = el.parentElement;
      while (ancestor && ancestor !== dialog) {
        if (ancestor instanceof HTMLDetailsElement && !ancestor.open && ancestor.querySelector("summary") !== el) return false;
        ancestor = ancestor.parentElement;
      }
      return true;
    });
  }

  $effect(() => {
    if (!visible) return;
    if (!dialog.contains(document.activeElement)) {
      opener = document.activeElement as HTMLElement | null;
      // The dialog itself, never its first control: that is the close button, and a
      // focus ring there reads as the suggested action. Tab still starts at it.
      (dialog.querySelector<HTMLElement>("[data-initial-focus]") ?? dialog).focus();
    }
    return () => opener?.focus?.();
  });

  // Trap Tab within the dialog: wrap first↔last so focus can't escape the modal
  // while it is open. Backdrop close stays on the outer element below.
  function onKeydown(e: KeyboardEvent) {
    onkey?.(e);
    if (e.defaultPrevented) return;
    if (e.key === "Escape" && visible && !fullscreen && !e.repeat && !e.isComposing) {
      e.preventDefault();
      onClose();
      return;
    }
    if (e.key !== "Tab") return;
    const els = focusables();
    if (els.length === 0) {
      e.preventDefault();
      dialog.focus();
      return;
    }
    const first = els[0];
    const last = els[els.length - 1];
    const active = document.activeElement;
    if (e.shiftKey && (active === first || active === dialog)) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && active === last) {
      e.preventDefault();
      first.focus();
    }
  }
</script>

<!-- Escape closes a windowed dialog from inside it, and preventDefault marks the
     key as used: an outer dialog and App.svelte both skip it. Without that mark a
     guarded form would get requestClose twice, which opens the discard prompt and
     cancels it again. App.svelte still closes an overlay when focus is outside it. -->
<!-- svelte-ignore a11y_click_events_have_key_events -->
<div
  use:placeOverlay
  style:visibility={visible ? undefined : "hidden"}
  inert={!visible}
  aria-hidden={!visible}
  class="fixed inset-0 z-40 flex items-center justify-center bg-black/45 backdrop-blur-[2px] motion-safe:animate-[backdrop-in_140ms_ease-out]"
  onclick={(e) => e.target === e.currentTarget && onClose()}
  role="presentation"
>
  <div
    bind:this={dialog}
    class="modal-shell w-full overflow-hidden border outline-none border-edge bg-panel shadow-2xl {fullscreen ? 'grid h-dvh max-h-dvh' : 'windowed flex max-h-[84vh] flex-col'}"
    style:height={fullscreen ? undefined : height}
    style="max-width:{fullscreen ? '100vw' : width};{fullscreen ? `grid-template-rows:auto minmax(0,1fr)${footer ? ' auto' : ''}` : ''}"
    role="dialog"
    aria-modal={visible}
    aria-label={title}
    aria-describedby={describedBy}
    tabindex="-1"
    onkeydown={onKeydown}
  >
    <header class="modal-header flex items-center border-b border-edge/70 py-2.5 {fullscreen ? 'drag pl-[82px] pr-4' : 'px-4'}">
      <!-- text-lg carries its own 600 + tracking: a dialog title is the one
           level that must out-rank everything inside the dialog. -->
      {#if headerContent}<div class="no-drag min-w-0 flex-1">{@render headerContent()}</div>{:else}<h2 class="min-w-0 text-lg text-ink">{title}</h2>{/if}
      {#if titleHelp && !headerContent}<span class="ml-2 inline-flex"><HelpText label={title} detail={titleHelp} /></span>{/if}
      <Button icon class="ml-auto" onclick={onClose} aria-label="close"><Icon name="x" size={14} /></Button>
    </header>
    <div class="modal-body min-h-0 flex-1 {bodyClass ?? 'overflow-auto p-4'}" class:default-body={bodyClass === undefined} use:scrollfade={bodyClass === undefined}>
      {@render children()}
    </div>
    {#if footer}
      <footer class="modal-footer border-t border-edge/70 px-4 py-2.5">{@render footer()}</footer>
    {/if}
  </div>
</div>

<style>
  /* Global: callers with their own scroll panes put the scrollfade action on those. */
  :global(.scroll-fade) { -webkit-mask-image:linear-gradient(to bottom,transparent,#000 var(--fade-top,0px),#000 calc(100% - var(--fade-bottom,0px)),transparent); mask-image:linear-gradient(to bottom,transparent,#000 var(--fade-top,0px),#000 calc(100% - var(--fade-bottom,0px)),transparent); }
  /* The box takes focus on open so keys reach it; it is not a control, so it shows no ring. */
  .modal-shell:focus-visible { outline:none; }
  .windowed { width:calc(100% - 32px); border-radius:16px; border-color:color-mix(in srgb,var(--color-edge) 75%,transparent); box-shadow:0 24px 64px -16px rgb(0 0 0 / .4),0 8px 24px -12px rgb(0 0 0 / .25); animation:dialog-enter 180ms cubic-bezier(.16,1,.3,1); }
  .windowed .modal-header { padding:24px 24px 0; border:0; align-items:flex-start; gap:8px; }
  .windowed .modal-header h2 { font-size:18px; line-height:28px; letter-spacing:-.02em; overflow-wrap:anywhere; }
  .windowed .modal-body { margin-top:16px; }
  .windowed .modal-body.default-body { margin-top:0; padding:16px 24px 24px; }
  .windowed .modal-footer { padding:14px 24px 16px; }
  .windowed .modal-footer > :global(.flex) { flex-wrap:wrap; }
  .windowed .modal-footer :global(button),.windowed :global(.dialog-actions button) { min-height:32px; height:auto; padding:6px 14px; border-radius:8px; white-space:normal; }
  .windowed :global(.dialog-actions) { display:flex; align-items:center; gap:8px; flex-wrap:wrap; }
  .windowed :global(.dialog-actions .cancel) { margin-left:-14px; margin-right:auto; color:var(--color-ink-2); }
  .windowed :global(form > .dialog-actions) { margin-top:8px; }
  @keyframes dialog-enter { from { opacity:0; transform:translateY(8px) scale(.98); } to { opacity:1; transform:none; } }
  @media(prefers-reduced-motion:reduce) { .windowed { animation:none; } }
  @media(max-width:480px) {
    .windowed .modal-header { padding:20px 20px 0; }
    .windowed .modal-body.default-body { padding:14px 20px 24px; }
    .windowed .modal-footer { padding:14px 20px 20px; }
    .windowed :global(.dialog-actions) { display:grid; grid-template-columns:minmax(0,1fr); }
    .windowed :global(.dialog-actions button) { width:100%; min-height:40px; }
    .windowed :global(.dialog-actions .cancel) { margin:0; }
    .windowed :global(.dialog-actions > .flex) { flex-wrap:wrap; }
  }
</style>
