/**
 * Fades the edge of a scroll box that has more content behind it. `--fade-top` and
 * `--fade-bottom` are the depths of the two fades, 0 where the box is at its end.
 */
export function scrollfade(node: HTMLElement, on = true) {
  let frame = 0;
  const update = () => {
    frame = 0;
    const below = node.scrollHeight - node.clientHeight - node.scrollTop;
    node.style.setProperty("--fade-top", node.scrollTop > 1 ? "16px" : "0px");
    node.style.setProperty("--fade-bottom", below > 1 ? "28px" : "0px");
  };
  const soon = () => { frame ||= requestAnimationFrame(update); };
  // A tab switch or a loaded list changes the height without a scroll or a resize of the box.
  const content = new MutationObserver(soon);
  const box = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(soon);
  function start() {
    node.classList.add("scroll-fade");
    node.addEventListener("scroll", soon, { passive: true });
    content.observe(node, { childList: true, subtree: true, attributes: true, attributeFilter: ["hidden", "open"] });
    box?.observe(node);
    update();
  }
  function stop() {
    node.classList.remove("scroll-fade");
    node.removeEventListener("scroll", soon);
    content.disconnect(); box?.disconnect();
    if (frame) cancelAnimationFrame(frame);
    frame = 0;
  }
  if (on) start();
  return { destroy: stop };
}
