// Where a toast sits: centred over the pane it speaks about, just under that pane's own chrome, so
// the title, the tabs and the turn rail stay readable. Work anchors above its composer. In sessions, permission cards and the
// composer live there. Measured from what is on screen, because each view has different chrome.

export type ToastAnchor = { left: number; top?: number; bottom?: number; width: number };

export const TOAST_GAP = 12;
const MAX_WIDTH = 384;

type Box = { left: number; top: number; width: number; bottom: number };

/** `chrome` is the bottom edge of the bars above the pane's content, in the same coordinates. */
export function placeToast(pane: Box, chrome: number, viewport: number): ToastAnchor {
  const width = Math.min(MAX_WIDTH, pane.width - 2 * TOAST_GAP, viewport - 2 * TOAST_GAP);
  return { left: pane.left + pane.width / 2, top: Math.max(chrome, pane.top) + TOAST_GAP, width };
}

const visible = (el: Element) => {
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && !el.closest("[aria-hidden='true']");
};

/** Null when there is nothing to measure: first run, and a windowed dialog, which leaves the top edge free. */
export function measureToast(doc: Document, session: boolean, manager = false): ToastAnchor | null {
  const viewport = doc.documentElement.clientWidth;
  const dialogs = [...doc.querySelectorAll<HTMLElement>("[aria-modal='true']")].filter(visible);
  const dialog = dialogs.at(-1);
  if (dialog) {
    const box = dialog.getBoundingClientRect();
    if (box.top > 1) return null;
    const header = dialog.querySelector("header");
    return placeToast(box, header && visible(header) ? header.getBoundingClientRect().bottom : box.top, viewport);
  }
  // A background manager update belongs to Work, even when the user is
  // editing code. Keep the active pane clear whenever the sidebar is open.
  const sidebar = manager && doc.querySelector("[data-sidebar-status]");
  if (sidebar && visible(sidebar)) {
    const pane = sidebar.getBoundingClientRect();
    const { left, width } = placeToast(pane, pane.top, viewport);
    return { left, width, bottom: Math.max(0, doc.documentElement.clientHeight - pane.top) + TOAST_GAP };
  }
  const main = doc.querySelector("main");
  if (!main || !visible(main)) return null;
  const box = main.getBoundingClientRect();
  const work = main.querySelector("[data-work-messages]") ?? main.querySelector("[data-work-pane]");
  if (work && visible(work)) {
    const pane = work.getBoundingClientRect();
    const { left, width } = placeToast(pane, pane.top, viewport);
    return { left, width, bottom: Math.max(0, doc.documentElement.clientHeight - pane.bottom) + TOAST_GAP };
  }
  const strip = session ? [...main.querySelectorAll("[data-view-strip]")].find(visible) : undefined;
  if (!strip) {
    // A view with its own toolbar draws it at the very top of the pane.
    const bar = [...main.querySelectorAll("header")].find((h) => visible(h) && !h.closest(".invisible") && Math.abs(h.getBoundingClientRect().top - box.top) < 2);
    return placeToast(box, bar ? bar.getBoundingClientRect().bottom : box.top, viewport);
  }
  const rail = [...main.querySelectorAll(".cv-activity-map")].find(visible);
  const s = strip.getBoundingClientRect();
  return placeToast({ left: s.left, top: s.top, width: s.width, bottom: s.bottom }, rail ? rail.getBoundingClientRect().bottom : s.bottom, viewport);
}
