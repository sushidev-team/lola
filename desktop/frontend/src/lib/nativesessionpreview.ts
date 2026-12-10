import type { Rect } from "./previewmark";
import { toastCutouts, watchPreviewToasts } from "./previewtoast";

type Handler = { postMessage(data: Record<string, unknown>): void };
type Cutout = Rect & { radius?: number };
type SnapshotHandler = { postMessage(data: Record<string, unknown>): Promise<string> };
type Handlers = { lolaSessionPreview?: Handler; lolaSessionSnapshot?: SnapshotHandler };
const handlers = () => (window as Window & { webkit?: { messageHandlers?: Handlers } }).webkit?.messageHandlers;
export const nativeSessionAvailable = () => !!handlers()?.lolaSessionPreview;
let inlineId = 0;

export class NativeSessionPage {
  // Distinguish queued events from a replaced view, including across UI reloads.
  readonly instance = crypto.getRandomValues(new Uint32Array(4)).join("-");
  readonly id: number;
  readonly origin: string;
  constructor(readonly route: { url: string; port: string; token: string }, tabId?: number) {
    this.id = tabId ?? --inlineId;
    this.origin = new URL(route.url).origin;
    this.send("load", { route });
  }
  send(action: string, args: Record<string, unknown> = {}) {
    handlers()?.lolaSessionPreview?.postMessage({ id: this.id, instance: this.instance, action, ...args });
  }
  postMessage(cmd: unknown, origin: string) {
    if (origin === this.origin) this.send("command", { cmd: JSON.parse(JSON.stringify(cmd)), origin });
  }
  async snapshot(crop: Rect) {
    const jpeg = await handlers()?.lolaSessionSnapshot?.postMessage({ id: this.id, instance: this.instance, crop });
    if (!jpeg) throw new Error("The preview changed during capture.");
    return jpeg;
  }

  // The host handles annotation gestures. Only opaque controls cut through the
  // native page. Vector marks are composited directly over the live WebKit view.
  place(surface: HTMLElement, stage: HTMLElement, viewport: HTMLElement) {
    let last = "", raf = 0, closed = false;
    const update = () => {
      raf = 0;
      const area = viewport.getBoundingClientRect();
      const zoom = area.width / viewport.clientWidth;
      const holes: Cutout[] = toastCutouts(area), controls: Rect[] = [...holes];
      const ink: { points: number[]; closed: boolean; fill: number; stroke: number }[] = [];
      function addRect(r: DOMRect, into: Cutout[], radius = 0) {
        const x = Math.max(area.left, r.left), y = Math.max(area.top, r.top);
        const w = Math.min(area.right, r.right) - x, h = Math.min(area.bottom, r.bottom) - y;
        if (w <= 0 || h <= 0) return;
        // The native mask clips to the page. Keep the true corners of a
        // rounded control that straddles the edge of a fitted page.
        if (radius > 0) into.push({x:r.left-area.left, y:r.top-area.top, w:r.width, h:r.height, radius});
        else into.push({x:x-area.left, y:y-area.top, w, h});
      }
      function outline(r: DOMRect, stroke: number) {
        const h = Math.min(stroke, r.height / 2), w = Math.min(stroke, r.width / 2);
        addRect(new DOMRect(r.left, r.top, r.width, h), holes);
        addRect(new DOMRect(r.left, r.bottom - h, r.width, h), holes);
        addRect(new DOMRect(r.left, r.top + h, w, r.height - 2*h), holes);
        addRect(new DOMRect(r.right - w, r.top + h, w, r.height - 2*h), holes);
      }
      const dialogs = document.querySelectorAll<HTMLElement>('[aria-modal="true"]');
      const modal = dialogs[dialogs.length-1];
      if (!area.width || !area.height || surface.closest("[inert], [aria-hidden=true]") || (modal && !modal.contains(surface))) {
        if (last !== "hidden") this.send("hide");
        last = "hidden";
      } else {
        for (const el of stage.querySelectorAll<HTMLElement>(
          '.live-tools,.batch-actions,.tool-hint,[role=dialog],[role=status],[role=progressbar],.comment-layer > *,[aria-label="Place preview annotation"]')) {
          if (!el.getClientRects().length) continue;
          const rect = el.getBoundingClientRect();
          if (el.matches(".comment-border")) {
            outline(rect, parseFloat(getComputedStyle(el).borderTopWidth) * zoom);
            continue;
          }
          if (el.matches('[aria-label="Place preview annotation"]')) {
            addRect(rect, controls);
            continue;
          }
          if (el.matches(".mark")) {
            if (el.matches(".editable")) addRect(rect, controls);
            const style = getComputedStyle(el);
            if (style.outlineStyle !== "none" && parseFloat(style.outlineWidth)) {
              const width = parseFloat(style.outlineWidth) * zoom;
              const pad = width + parseFloat(style.outlineOffset) * zoom;
              outline(new DOMRect(rect.x-pad, rect.y-pad, rect.width+2*pad, rect.height+2*pad), width);
            }
            const text = el.querySelector(".text-mark");
            if (text) addRect(text.getBoundingClientRect(), holes, parseFloat(getComputedStyle(text).borderRadius) * zoom);
            for (const grip of el.querySelectorAll(".grip")) {
              const hit = grip.getBoundingClientRect();
              addRect(hit, controls);
              const face = getComputedStyle(grip, "::after");
              const w = parseFloat(face.width)*zoom, h = parseFloat(face.height)*zoom;
              addRect(new DOMRect(hit.x+(hit.width-w)/2, hit.y+(hit.height-h)/2, w, h), holes);
            }
            continue;
          }
          if (el.matches(".comment-pin") && getComputedStyle(el).opacity === "0") continue;
          const style = getComputedStyle(el);
          const radius = el.matches(".comment-pin") ? rect.width/2 : parseFloat(style.borderTopLeftRadius);
          addRect(rect, holes, radius);
          if (el.matches(".label-entry") || style.pointerEvents !== "none") addRect(rect, controls);
        }
        // Read the same SVG geometry the drawing tool and saved annotations use.
        for (const svg of stage.querySelectorAll<SVGSVGElement>(".mark svg")) {
          const box = svg.getBoundingClientRect();
          const x = box.x - area.x, y = box.y - area.y;
          for (const shape of svg.children) {
            if (shape.getAttribute("fill") === "transparent" || shape.getAttribute("stroke") === "transparent") continue;
            const rectangle = shape.tagName === "rect";
            const points = rectangle ? [x,y, x+box.width,y, x+box.width,y+box.height, x,y+box.height]
              : (shape.getAttribute("points") ?? "").trim().split(/[ ,]+/).map((v,i) => Number(v)*zoom + (i%2 ? y : x));
            if (points.length < 4 || !points.every(Number.isFinite)) continue;
            ink.push({points, closed:rectangle || shape.tagName === "polygon",
              fill:shape.getAttribute("fill") === "none" ? 0 : Number(shape.getAttribute("fill-opacity") ?? 1),
              stroke:Number(shape.getAttribute("stroke-width") ?? 0)*zoom});
          }
        }
        // Native views do not inherit CSS overflow clipping from enclosing review panels.
        let clip = area;
        for (let parent = viewport.parentElement; parent; parent = parent.parentElement) {
          if (!/(hidden|clip|auto|scroll)/.test(getComputedStyle(parent).overflow)) continue;
          const box = parent.getBoundingClientRect();
          const left = Math.max(box.left,clip.left), top = Math.max(box.top,clip.top);
          clip = new DOMRect(left,top,Math.max(0,Math.min(box.right,clip.right)-left),Math.max(0,Math.min(box.bottom,clip.bottom)-top));
        }
        for (const outside of [
          new DOMRect(area.left, area.top, area.width, clip.top-area.top),
          new DOMRect(area.left, clip.bottom, area.width, area.bottom-clip.bottom),
          new DOMRect(area.left, area.top, clip.left-area.left, area.height),
          new DOMRect(clip.right, area.top, area.right-clip.right, area.height),
        ]) {
          addRect(outside, holes);
          addRect(outside, controls);
        }
        const layout = {x:area.x,y:area.y,width:area.width,height:area.height,logical:viewport.clientWidth,viewport:innerWidth,holes,controls,ink};
        const key = JSON.stringify(layout);
        if (key !== last) { this.send("place", layout); last = key; }
      }
    };
    function schedule() { if (!closed && !raf) raf = requestAnimationFrame(update); }
    const stopWatchingToasts = watchPreviewToasts(viewport, schedule);
    const resize = new ResizeObserver(schedule);
    resize.observe(viewport); resize.observe(stage);
    // A wrapped row or a newly loaded font can move the buttons without
    // resizing the page. Keep their visible and clickable regions aligned.
    for (const bar of stage.querySelectorAll(".preview-actions,.live-tools")) resize.observe(bar);
    const overlays = new MutationObserver(schedule);
    overlays.observe(stage, {subtree:true,childList:true,attributes:true,characterData:true});
    const modals = new MutationObserver(records => {
      if (records.some(r => r.type === "attributes" ? (r.target as Element).contains(surface) || (r.target as Element).hasAttribute("role") :
        [...r.addedNodes, ...r.removedNodes].some(n => n instanceof Element && (n.matches('[aria-modal]') || n.querySelector('[aria-modal]'))))) schedule();
    });
    modals.observe(document.body, {subtree:true,childList:true,attributes:true,attributeFilter:["inert","aria-hidden","aria-modal"]});
    window.addEventListener("scroll", schedule, true);
    window.addEventListener("resize", schedule);
    window.addEventListener("transitionend", schedule);
    window.addEventListener("animationend", schedule);
    update();
    return () => {
      closed = true;
      stopWatchingToasts();
      cancelAnimationFrame(raf);
      resize.disconnect(); overlays.disconnect(); modals.disconnect();
      window.removeEventListener("scroll", schedule, true);
      window.removeEventListener("resize", schedule);
      window.removeEventListener("transitionend", schedule);
      window.removeEventListener("animationend", schedule);
      this.send("hide");
    };
  }
}
