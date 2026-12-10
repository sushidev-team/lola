import type { Rect } from "./previewmark";

// Toasts live in the app shell, outside both kinds of native preview.
const cards = new Set<HTMLElement>();
const viewers = new Map<() => void, HTMLElement>();
export function updateToastGeometry() { for (const update of viewers.keys()) update(); }

export function trackToast(card: HTMLElement) {
  cards.add(card);
  const resize = new ResizeObserver(updateToastGeometry);
  resize.observe(card);
  updateToastGeometry();
  return { destroy() { resize.disconnect(); cards.delete(card); updateToastGeometry(); } };
}

export function watchPreviewToasts(view: HTMLElement, update: () => void) {
  viewers.set(update, view);
  return () => { viewers.delete(update); };
}

function overlaps(a: DOMRect, b: DOMRect) {
  return a.width > 0 && a.height > 0 && b.width > 0 && b.height > 0 &&
    a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
}

// AppKit and the shell composite independently. Show an overlapping card at
// its final bounds so its background and controls line up with the cutout.
export function overlapsNativePreview(card: Element) {
  if (!viewers.size) return false;
  const rect = card.getBoundingClientRect();
  for (const view of viewers.values()) if (overlaps(rect, view.getBoundingClientRect())) return true;
  return false;
}

export function toastCutouts(view: DOMRect): (Rect & {radius: number})[] {
  const result = [];
  for (const card of cards) {
    const r = card.getBoundingClientRect();
    if (!overlaps(r, view)) continue;
    result.push({x:r.left-view.left, y:r.top-view.top, w:r.width, h:r.height,
      radius:parseFloat(getComputedStyle(card).borderTopLeftRadius) || 0});
  }
  return result;
}
