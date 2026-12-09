import type { Rect } from "./previewmark";

type Handler = { postMessage(data: Record<string, unknown>): void };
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
  repaint?: () => void;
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
  watchBackdrop() {
    this.postMessage({target:"lola-preview", type:"watch-backdrop", on:!!this.repaint}, this.origin);
  }
  async snapshot() {
    const jpeg = await handlers()?.lolaSessionSnapshot?.postMessage({ id: this.id, instance: this.instance });
    if (!jpeg) throw new Error("The preview changed during capture.");
    const image = new Image();
    image.src = "data:image/jpeg;base64," + jpeg;
    await image.decode();
    return image;
  }

  // WebKit paints the live page above the Wails DOM. Cut out the regions
  // occupied by host controls and paint the page underneath translucent marks.
  // Parked tabs have neither a layout watcher nor a snapshot loop.
  place(surface: HTMLElement, stage: HTMLElement, canvas: HTMLCanvasElement) {
    let last = "", raf = 0, closed = false, capturing = false, backdrop = false;
    let pending = false;
    const paint = async () => {
      if (closed || !backdrop) return;
      if (capturing) { pending = true; return; }
      pending = false;
      capturing = true;
      try {
        const image = await this.snapshot();
        if (closed || !backdrop) return;
        if (canvas.width !== image.naturalWidth) canvas.width = image.naturalWidth;
        if (canvas.height !== image.naturalHeight) canvas.height = image.naturalHeight;
        canvas.getContext("2d")?.drawImage(image, 0, 0);
      } catch { /* Navigation invalidates an in-flight image. */ }
      finally {
        capturing = false;
        if (pending && !closed && backdrop) void paint();
      }
    };
    const update = () => {
      raf = 0;
      const area = canvas.getBoundingClientRect();
      const holes: Rect[] = [], controls: Rect[] = [];
      let needsBackdrop = false;
      function cut(r: DOMRect, interactive: boolean, pad = 0) {
        const x = Math.max(area.left, r.left-pad), y = Math.max(area.top, r.top-pad);
        const w = Math.min(area.right, r.right+pad) - x, h = Math.min(area.bottom, r.bottom+pad) - y;
        if (w <= 0 || h <= 0) return;
        const rect = { x:x-area.left, y:y-area.top, w, h };
        holes.push(rect);
        if (interactive) controls.push(rect);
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
          if (el.matches(".comment-border")) {
            // Reveal only the painted outline. The element inside it stays in WebKit.
            const r = el.getBoundingClientRect();
            const stroke = parseFloat(getComputedStyle(el).borderTopWidth) * area.width / canvas.clientWidth;
            const h = Math.min(stroke, r.height / 2), w = Math.min(stroke, r.width / 2);
            cut(new DOMRect(r.left, r.top, r.width, h), false);
            cut(new DOMRect(r.left, r.bottom - h, r.width, h), false);
            cut(new DOMRect(r.left, r.top + h, w, r.height - 2*h), false);
            cut(new DOMRect(r.right - w, r.top + h, w, r.height - 2*h), false);
            continue;
          }
          const drawing = el.matches('[aria-label="Place preview annotation"]');
          const mark = el.closest(".comment-layer");
          const editableMark = el.matches("[data-preview-mark].editable,.label-entry,.comment-pin:enabled");
          cut(el.getBoundingClientRect(), drawing || editableMark || getComputedStyle(el).pointerEvents !== "none", mark ? 6 : 0);
          if (drawing || mark) needsBackdrop = true;
        }
        // Native views do not inherit CSS overflow clipping from enclosing review panels.
        let clip = area;
        for (let parent = canvas.parentElement; parent; parent = parent.parentElement) {
          if (!/(hidden|clip|auto|scroll)/.test(getComputedStyle(parent).overflow)) continue;
          const box = parent.getBoundingClientRect();
          const left = Math.max(box.left,clip.left), top = Math.max(box.top,clip.top);
          clip = new DOMRect(left,top,Math.max(0,Math.min(box.right,clip.right)-left),Math.max(0,Math.min(box.bottom,clip.bottom)-top));
        }
        cut(new DOMRect(area.left,area.top,area.width,clip.top-area.top), true);
        cut(new DOMRect(area.left,clip.bottom,area.width,area.bottom-clip.bottom), true);
        cut(new DOMRect(area.left,area.top,clip.left-area.left,area.height), true);
        cut(new DOMRect(clip.right,area.top,area.right-clip.right,area.height), true);
        const layout = {x:area.x,y:area.y,width:area.width,height:area.height,logical:canvas.clientWidth,viewport:innerWidth,holes,controls};
        const key = JSON.stringify(layout);
        if (key !== last) { this.send("place", layout); last = key; }
      }
      if (needsBackdrop !== backdrop) {
        backdrop = needsBackdrop;
        this.repaint = backdrop ? paint : undefined;
        this.watchBackdrop();
        if (backdrop) void paint();
      }
    };
    function schedule() { if (!closed && !raf) raf = requestAnimationFrame(update); }
    const resize = new ResizeObserver(schedule);
    resize.observe(canvas); resize.observe(stage);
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
      this.repaint = undefined;
      if (backdrop) this.watchBackdrop();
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
