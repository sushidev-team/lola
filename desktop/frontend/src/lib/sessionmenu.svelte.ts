// The one right-click menu for sessions. Any session surface (table row, kanban
// card, terminal tile) opens it at the pointer; SessionMenu.svelte (mounted once
// in App.svelte) renders whatever request is pending, so every surface gets the
// same items without re-wiring the actions per view.
//
// Deliberately dependency-free, like confirm.svelte.ts: call sites push a
// request in, the menu component reads it out and owns the actions. Nothing
// here imports the store, so there is no cycle.

export type SessionMenuRequest = {
  /** Session id the menu acts on. */
  id: string;
  /** Viewport coordinates of the right-click (the menu anchors here). */
  x: number;
  y: number;
};

class SessionMenu {
  request = $state<SessionMenuRequest | null>(null);
  /** Where focus returns when the menu goes away without another surface taking it. */
  private invoker: HTMLElement | null = null;

  /** Open at the event's pointer position, suppressing the WebKit native menu. */
  open(id: string, e: MouseEvent) {
    e.preventDefault();
    // The trigger itself where it can hold focus: WebKit does not focus a button on click.
    const from = e.currentTarget instanceof HTMLElement && e.currentTarget.matches("button, [tabindex]") ? e.currentTarget : null;
    this.invoker = from ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null);
    // A key press carries no pointer position, so the menu hangs off its trigger.
    const box = from && !e.clientX && !e.clientY ? from.getBoundingClientRect() : null;
    this.request = { id, x: box ? box.left : e.clientX, y: box ? box.bottom + 4 : e.clientY };
  }

  close() {
    this.request = null;
  }

  /** Close and hand focus back. Before an action runs, so a dialog it opens returns there too. */
  dismiss() {
    this.close();
    if (this.invoker?.isConnected) this.invoker.focus();
    this.invoker = null;
  }
}

export const sessionMenu = new SessionMenu();
