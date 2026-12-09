import { expect, it, vi } from "vitest";
import { NativeSessionPage } from "./nativesessionpreview";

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
