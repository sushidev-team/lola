import { arrowHead } from "./reviewmaterial";
import type { NativeSessionPage } from "./nativesessionpreview";
import type { PreviewMark, Rect } from "./previewmark";

// Section comments capture the selection itself. Arrows include nearby row labels.
export function annotationCrop(frame: DOMRect, mark: Rect, scale: number, width: number, height: number, kind: "section" | "arrow"): Rect {
  const padX = kind === "arrow" ? 300 : 0, padY = kind === "arrow" ? 64 : 0;
  const x = Math.max(0, frame.left, frame.left + (mark.x - padX) * scale);
  const y = Math.max(0, frame.top, frame.top + (mark.y - padY) * scale);
  const right = Math.min(width, frame.right, frame.left + (mark.x + mark.w + padX) * scale);
  const bottom = Math.min(height, frame.bottom, frame.top + (mark.y + mark.h + padY) * scale);
  return { x, y, w: right - x, h: bottom - y };
}

export async function annotationSnapshot(frame: HTMLElement, mark: Rect, scale: number, kind: "section" | "arrow"): Promise<string> {
  const handler = (window as Window & { webkit?: { messageHandlers?: { lolaAnnotationSnapshot?: {
    postMessage(request: Rect & { viewport: number }): Promise<string>;
  } } } }).webkit?.messageHandlers?.lolaAnnotationSnapshot;
  const crop = annotationCrop(frame.getBoundingClientRect(), mark, scale, innerWidth, innerHeight, kind);
  if (!handler || ![crop.x, crop.y, crop.w, crop.h].every(Number.isFinite) || crop.w <= 0 || crop.h <= 0) throw new Error("Preview capture is unavailable.");
  return handler.postMessage({ ...crop, viewport: innerWidth });
}

// A native page snapshot contains only the website. Crop in CSS coordinates,
// then include the drawn arrow just as the host's composited capture does.
export async function nativeAnnotationSnapshot(page: NativeSessionPage, surface: HTMLElement, mark: Rect, scale: number, arrow?: PreviewMark) {
  const frame = surface.getBoundingClientRect();
  const crop = annotationCrop(frame, mark, scale, innerWidth, innerHeight, arrow ? "arrow" : "section");
  if (!(crop.w > 0 && crop.h > 0)) throw new Error("Preview capture is unavailable.");
  // Fractions of the displayed viewport are independent of host zoom and
  // device scale. Ask WebKit for only the pixels that will be attached.
  const jpeg = await page.snapshot({
    x: (crop.x - frame.left) / frame.width, y: (crop.y - frame.top) / frame.height,
    w: crop.w / frame.width, h: crop.h / frame.height,
  });
  if (arrow?.kind !== "arrow") return jpeg;
  const image = new Image();
  image.src = "data:image/jpeg;base64," + jpeg;
  await image.decode();
  const output = document.createElement("canvas");
  output.width = image.naturalWidth;
  output.height = image.naturalHeight;
  const ctx = output.getContext("2d");
  if (!ctx) throw new Error("Preview capture is unavailable.");
  const ratio = image.naturalWidth / crop.w;
  ctx.drawImage(image, 0, 0);
  const [x1,y1,x2,y2] = arrow.points;
  ctx.translate((frame.left-crop.x+arrow.x*scale)*ratio, (frame.top-crop.y+arrow.y*scale)*ratio);
  ctx.scale(scale*ratio, scale*ratio);
  ctx.strokeStyle = ctx.fillStyle = getComputedStyle(surface).getPropertyValue("--preview-mark-color").trim();
  ctx.lineWidth = 2.5;
  ctx.lineCap = "round";
  ctx.beginPath(); ctx.moveTo(x1,y1); ctx.lineTo(x2,y2); ctx.stroke();
  ctx.fill(new Path2D("M" + arrowHead(x1,y1,x2,y2,12) + "Z"));
  const blob = await new Promise<Blob>((resolve, reject) => {
    output.toBlob(value => value ? resolve(value) : reject(new Error("Couldn’t encode the preview arrow.")), "image/jpeg", .9);
  });
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).split(",")[1]);
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
}
