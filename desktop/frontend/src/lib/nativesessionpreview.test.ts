import { expect, it, vi } from "vitest";
import { NativeSessionPage } from "./nativesessionpreview";
import { trackPreviewOverlay } from "./previewoverlays";
import { installTitleTooltips } from "./tooltip";

it("keeps a toolbar tooltip visible and hoverable where it crosses into the native page", async () => {
  const stage = document.createElement("div"), viewport = document.createElement("canvas");
  stage.append(viewport);
  const area = new DOMRect(0, 50, 400, 200);
  vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue(area);
  Object.defineProperty(viewport, "clientWidth", {value:400});
  const page = new NativeSessionPage({url:"http://localhost", port:"80", token:"test"});
  const send = vi.spyOn(page, "send");
  const release = page.place(stage, stage, viewport);
  const back = document.createElement("button");
  back.title = "Back";
  document.body.append(back);
  vi.spyOn(back, "getBoundingClientRect").mockReturnValue(new DOMRect(100, 8, 28, 28));
  const tips = installTitleTooltips(document.body);
  const measure = vi.spyOn(HTMLDivElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLDivElement) {
    return new DOMRect(parseFloat(this.style.left) || 0, parseFloat(this.style.top) || 0, 48, 24);
  });
  try {
    back.dispatchEvent(new MouseEvent("pointerover", {bubbles:true}));
    const cutout = {x:112, y:-8, w:48, h:24, radius:0};
    await vi.waitFor(() => expect(send).toHaveBeenLastCalledWith("place", expect.objectContaining({holes:[cutout], controls:[cutout]})));
    window.dispatchEvent(new KeyboardEvent("keydown", {key:"Escape"}));
    await vi.waitFor(() => expect(send).toHaveBeenLastCalledWith("place", expect.objectContaining({holes:[], controls:[]})));
  } finally { measure.mockRestore(); tips(); release(); back.remove(); }
});

it("reveals an app toast outside the preview stage and restores page input when it leaves", async () => {
  const stage = document.createElement("div");
  const viewport = document.createElement("canvas");
  stage.append(viewport);
  vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue(new DOMRect(25, 30, 300, 240));
  Object.defineProperty(viewport, "clientWidth", {value:300});
  const card = document.createElement("div");
  card.style.borderTopLeftRadius = "8px";
  vi.spyOn(card, "getBoundingClientRect").mockReturnValue(new DOMRect(225, 210, 130, 75));
  const page = new NativeSessionPage({url:"http://localhost", port:"80", token:"test"});
  const send = vi.spyOn(page, "send");
  const release = page.place(stage, stage, viewport);
  const toast = trackPreviewOverlay(card);
  try {
    const region = {x:200, y:180, w:130, h:75, radius:8};
    await vi.waitFor(() => expect(send).toHaveBeenLastCalledWith("place", expect.objectContaining({holes:[region], controls:[region]})));
    toast.destroy();
    await vi.waitFor(() => expect(send).toHaveBeenLastCalledWith("place", expect.objectContaining({holes:[], controls:[]})));
  } finally { release(); toast.destroy(); }
});

it("keeps the floating toolbar visible and clickable across the edge of a fitted page", () => {
  const stage = document.createElement("div");
  stage.innerHTML = '<canvas></canvas><div class="preview-actions"><div class="live-tools"><button>Comment</button></div></div>';
  const viewport = stage.querySelector("canvas")!;
  const toolbar = stage.querySelector<HTMLElement>(".live-tools")!;
  toolbar.style.borderTopLeftRadius = "9px";
  toolbar.style.pointerEvents = "auto";
  const box = new DOMRect(80, 190, 240, 36);
  vi.spyOn(toolbar, "getClientRects").mockReturnValue([box] as unknown as DOMRectList);
  vi.spyOn(toolbar, "getBoundingClientRect").mockReturnValue(box);
  vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue(new DOMRect(100, 30, 200, 220));
  Object.defineProperty(viewport, "clientWidth", {value:400});
  const page = new NativeSessionPage({url:"http://localhost", port:"80", token:"test"});
  const send = vi.spyOn(page, "send");
  const release = page.place(stage, stage, viewport);
  try {
    expect(send).toHaveBeenCalledWith("place", expect.objectContaining({
      holes: [{x:-20, y:160, w:240, h:36, radius:9}],
      controls: [{x:0, y:160, w:200, h:36}],
    }));
  } finally { release(); }
});

it("keeps a selected element live inside its outline at a fitted viewport scale", () => {
  const stage = document.createElement("div");
  stage.innerHTML = '<canvas></canvas><div class="comment-layer"><div class="comment-border"></div></div>';
  const canvas = stage.querySelector("canvas")!;
  const border = stage.querySelector<HTMLElement>(".comment-border")!;
  border.style.border = "2px solid purple";
  const rect = new DOMRect(30, 40, 80, 20);
  vi.spyOn(border, "getClientRects").mockReturnValue([rect] as unknown as DOMRectList);
  vi.spyOn(border, "getBoundingClientRect").mockReturnValue(rect);
  vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(10, 10, 200, 150));
  Object.defineProperty(canvas, "clientWidth", { value: 400 });

  const page = new NativeSessionPage({ url: "http://localhost", port: "80", token: "test" });
  const send = vi.spyOn(page, "send");
  const snapshot = vi.spyOn(page, "snapshot");
  const release = page.place(stage, stage, canvas);
  try {
    expect(send).toHaveBeenCalledWith("place", expect.objectContaining({
      holes: [
        { x: 20, y: 30, w: 80, h: 1 },
        { x: 20, y: 49, w: 80, h: 1 },
        { x: 20, y: 31, w: 1, h: 18 },
        { x: 99, y: 31, w: 1, h: 18 },
      ],
      controls: [],
    }));
    expect(snapshot).not.toHaveBeenCalled();
  } finally { release(); }
});

it("routes drawing gestures to the host while compositing only the mark over the live page", () => {
  const stage = document.createElement("div");
  stage.innerHTML = `<canvas></canvas><button aria-label="Place preview annotation">
    <div class="mark"><svg><rect fill="currentColor" fill-opacity=".09" stroke-width="2"/></svg></div></button>`;
  const viewport = stage.querySelector("canvas")!;
  const drawing = stage.querySelector("button")!;
  const box = new DOMRect(10,20,200,100);
  vi.spyOn(viewport, "getBoundingClientRect").mockReturnValue(box);
  Object.defineProperty(viewport, "clientWidth", {value:400});
  vi.spyOn(drawing, "getClientRects").mockReturnValue([box] as unknown as DOMRectList);
  vi.spyOn(drawing, "getBoundingClientRect").mockReturnValue(box);
  vi.spyOn(stage.querySelector("svg")!, "getBoundingClientRect").mockReturnValue(new DOMRect(25,30,50,40));

  const page = new NativeSessionPage({url:"http://localhost", port:"80", token:"test"});
  const send = vi.spyOn(page, "send"), snapshot = vi.spyOn(page, "snapshot");
  const release = page.place(stage, stage, viewport);
  try {
    expect(send).toHaveBeenCalledWith("place", expect.objectContaining({
      drawing: true, holes: [], controls: [],
      ink: [{points:[15,10,65,10,65,50,15,50], closed:true, fill:0.09, stroke:1}],
    }));
    expect(snapshot).not.toHaveBeenCalled();
  } finally { release(); }
});
