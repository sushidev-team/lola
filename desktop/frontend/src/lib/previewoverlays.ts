import type { Rect } from "./previewmark";

// Toasts and tooltips live in the app shell, outside both kinds of native preview.
const overlays = new Set<HTMLElement>();
const viewers = new Map<() => void, HTMLElement>();
export function updateOverlayGeometry() { for (const update of viewers.keys()) update(); }

export function trackPreviewOverlay(overlay: HTMLElement) {
  overlays.add(overlay);
  const resize = new ResizeObserver(updateOverlayGeometry);
  resize.observe(overlay);
  updateOverlayGeometry();
  return { destroy() { resize.disconnect(); overlays.delete(overlay); updateOverlayGeometry(); } };
}

export function watchPreviewOverlays(view: HTMLElement, update: () => void) {
  viewers.set(update, view);
  return () => { viewers.delete(update); };
}

function overlaps(a: DOMRect, b: DOMRect) {
  return a.width > 0 && a.height > 0 && b.width > 0 && b.height > 0 &&
    a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
}

// AppKit and the shell composite independently. Show an overlapping overlay at
// its final bounds so its background and controls line up with the cutout.
export function overlapsNativePreview(overlay: Element) {
  if (!viewers.size) return false;
  const rect = overlay.getBoundingClientRect();
  for (const view of viewers.values()) if (overlaps(rect, view.getBoundingClientRect())) return true;
  return false;
}

export function overlayCutouts(view: DOMRect): (Rect & {radius: number})[] {
  const result = [];
  for (const overlay of overlays) {
    const r = overlay.getBoundingClientRect();
    if (!overlaps(r, view)) continue;
    result.push({x:r.left-view.left, y:r.top-view.top, w:r.width, h:r.height,
      radius:parseFloat(getComputedStyle(overlay).borderTopLeftRadius) || 0});
  }
  return result;
}
