import { afterEach, describe, expect, it, vi } from "vitest";
import { measureToast, placeToast } from "./toastanchor";

const rects = new Map<Element, DOMRect>();
function box(html: string, sizes: Record<string, [number, number, number, number]>) {
  document.body.innerHTML = html;
  for (const [sel, [x, y, w, h]] of Object.entries(sizes)) rects.set(document.querySelector(sel)!, new DOMRect(x, y, w, h));
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) { return rects.get(this) ?? new DOMRect(); });
  Object.defineProperty(document.documentElement, "clientWidth", { value: 1440, configurable: true });
}
afterEach(() => { vi.restoreAllMocks(); rects.clear(); document.body.innerHTML = ""; });

const SESSION = `<main><div data-view-strip></div><nav class="cv-activity-map"></nav></main>`;
const PANE = { main: [480, 44, 960, 856], "[data-view-strip]": [480, 44, 596, 36] } as Record<string, [number, number, number, number]>;

describe("where a toast sits", () => {
  it("goes under the turn rail, centred over the conversation and not the side panel", () => {
    box(SESSION, { ...PANE, ".cv-activity-map": [480, 80, 596, 45] });
    expect(measureToast(document, true)).toEqual({ left: 778, top: 137, width: 384 });
  });
  it("goes under the tabs without a rail, and under the top bar in a view without tabs", () => {
    box(SESSION, PANE);
    expect(measureToast(document, true)?.top).toBe(92);
    expect(measureToast(document, false)).toEqual({ left: 960, top: 56, width: 384 });
  });
  it("anchors Work notices below the form and above a conversation composer", () => {
    box('<main><header></header><div data-work-pane><div data-work-messages></div></div></main>', {
      main:[300,44,1140,856], header:[300,44,1140,52],
      "[data-work-pane]":[300,128,860,772], "[data-work-messages]":[300,128,860,640],
    });
    vi.spyOn(document.documentElement,"clientHeight","get").mockReturnValue(900);
    expect(measureToast(document,false)).toEqual({left:730,width:384,bottom:144});
    document.querySelector("[data-work-messages]")!.remove();
    expect(measureToast(document,false)).toEqual({left:730,width:384,bottom:12});
  });
  it("keeps background manager notices over the sidebar and falls back when hidden", () => {
    box(SESSION+'<aside data-sidebar-status></aside>', { ...PANE, "aside":[0,856,260,44] });
    vi.spyOn(document.documentElement,"clientHeight","get").mockReturnValue(900);
    expect(measureToast(document,true,true)).toEqual({left:130,width:236,bottom:56});
    expect(measureToast(document,true)?.top).toBe(92);
    document.querySelector("aside")!.remove();
    expect(measureToast(document,true,true)?.top).toBe(92);
  });
  it("clears a view's own toolbar", () => {
    box(`<main><header></header></main>`, { main: [480, 0, 960, 900], header: [480, 0, 960, 48] });
    expect(measureToast(document, false)?.top).toBe(60);
  });
  it("clears a full-screen dialog's header, and leaves a windowed dialog and first run to the window", () => {
    box(`${SESSION}<div aria-modal="true"><header></header></div>`, { ...PANE, "[aria-modal]": [0, 0, 1440, 900], header: [0, 0, 1440, 55] });
    expect(measureToast(document, true)).toEqual({ left: 720, top: 67, width: 384 });
    rects.set(document.querySelector("[aria-modal]")!, new DOMRect(400, 100, 640, 600));
    expect(measureToast(document, true)).toBeNull();
    document.body.innerHTML = "";
    expect(measureToast(document, false)).toBeNull();
  });
  it("narrows with its pane", () => {
    expect(placeToast({ left: 0, top: 0, width: 300, bottom: 40 }, 40, 1000).width).toBe(276);
  });
});
