// The one confirmation path for destructive actions.
//
// Before this, killing a session opened a dialog but stopping the daemon — which
// halts every poll — fired on a single unguarded click, and a third action
// (removing a project) used its own inline two-step. One request object, one
// dialog, so every irreversible action asks the same way and the Escape/Enter
// handling lives in exactly one place (App.svelte's key handler).
//
// Deliberately dependency-free: components and the store push requests in, the
// dialog reads them out. Nothing here imports the store, so the store can own
// the action helpers without a cycle.

import type { Snippet } from "svelte";

export type ConfirmRequest = {
  /** Dialog title, e.g. "Kill session?" */
  title: string;
  /** The entry the action targets, drawn as its own row. Put names here, not in the body. */
  subject?: string;
  /** Repository paths drawn as file rows. A group may carry a lead sentence and a tag shown after each path. */
  fileGroups?: { text?: string; tag?: string; files: string[]; /** Added and removed line counts per path, shown beside it. */ stats?: Record<string, { add: number; del: number }> }[];
  /** Short explanation of what the action does. May be empty when title + subject say it all; never restate the title as a question. */
  body: string;
  /** A caller can lay out a structured, read-only review inside the shared dialog. */
  review?: { header?: Snippet; content: Snippet; width: string };
  /** Optional second line spelling out the consequence. */
  detail?: string;
  /** What is gone afterwards, one or two sentences. Drawn beside the word "Lost". */
  lost?: string;
  /** What survives. Drawn beside the word "Kept". */
  kept?: string;
  /** The verb and its object, e.g. "Kill session". */
  confirmLabel: string;
  /** Destructive by default; use primary for non-destructive confirmations. */
  confirmVariant?: 'primary' | 'danger-solid';
  /**
   * Run on accept. Kept as a closure so the caller decides what "yes" means.
   * Receives the ids of the checked `choices` (empty when there are none).
   */
  onConfirm: (checked: string[]) => void;
  /**
   * Optional checkbox list drawn under the copy, e.g. "which members to keep"
   * when removing a stack. The dialog flips `checked` in place.
   */
  choices?: { label: string; required?: boolean; items: { id: string; label: string; description?: string; checked: boolean }[] };
  /**
   * Optional milder alternative drawn between Cancel and the confirming button
   * (e.g. "Stop agent" beside "Kill"). Never reachable by Enter/Escape.
   */
  alternative?: { label: string; onConfirm: () => void };
};

class Confirm {
  request = $state<ConfirmRequest | null>(null);

  ask(r: ConfirmRequest) {
    this.request = r;
  }

  get incomplete() {
    const choices=this.request?.choices;
    return !!choices?.required && !choices.items.some(i=>i.checked);
  }

  cancel() {
    this.request = null;
  }

  /** Clear FIRST, then run: the action may itself open a dialog or navigate. */
  accept() {
    if (this.incomplete) return;
    const r = this.request;
    this.request = null;
    r?.onConfirm((r.choices?.items ?? []).filter((i) => i.checked).map((i) => i.id));
  }

  /** Same clear-first order as accept, for the alternative action. */
  acceptAlternative() {
    const r = this.request;
    this.request = null;
    r?.alternative?.onConfirm();
  }
}

export const confirm = new Confirm();
