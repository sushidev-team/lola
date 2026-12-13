import type { DevGroup } from "./devurl";
import type { OpenPreviewTab, PreviewRequest } from "./preview.svelte";
import { webURL } from "./previewplaces";

const key = (id: string) => "lola.preview.tabs.v1/" + id;
const visibleKey = "lola.preview.visible.v1";
type Owner = { id: string; firstSeen?: string };
type SavedTab = { url: string; title: string; external: boolean; visited: boolean; server?: DevGroup };

export function takeVisiblePreview() {
  try {
    const id = localStorage.getItem(visibleKey);
    localStorage.removeItem(visibleKey);
    return id;
  } catch { return null; }
}

export function forgetTabs(id: string) {
  try {
    localStorage.removeItem(key(id));
    if (localStorage.getItem(visibleKey) === id) localStorage.removeItem(visibleKey);
  } catch { /* Storage is optional. */ }
}

// Keep only addresses and the evidence needed to recognise a returning server.
// In particular, never persist a prepared sign-in flow, chat or page contents.
export function saveTabs(owner: Owner, tabs: OpenPreviewTab[], active: number, visible: boolean,
  servers: WeakMap<PreviewRequest, DevGroup>) {
  const pages: SavedTab[] = [];
  let selected = 0;
  for (const [i, tab] of tabs.entries()) {
    if (!webURL(tab.currentURL)) continue;
    if (i <= active) selected = pages.length;
    const server = servers.get(tab.request);
    pages.push({
      url: tab.currentURL, title: tab.title, external: !!tab.request.external, visited: tab.visited,
      server: server && { name: server.name, label: "", urls: server.urls.flatMap(raw => webURL(raw)?.origin ?? []) },
    });
  }
  if (!pages.length) return forgetTabs(owner.id);
  try {
    const value = JSON.stringify({ firstSeen: owner.firstSeen, selected, pages });
    if (localStorage.getItem(key(owner.id)) !== value) localStorage.setItem(key(owner.id), value);
    if (visible) localStorage.setItem(visibleKey, owner.id);
    else localStorage.removeItem(visibleKey);
  } catch { /* Keep browsing if storage is unavailable or full. */ }
}

export function readTabs(owner: Owner) {
  try {
    const saved = JSON.parse(localStorage.getItem(key(owner.id)) || "null");
    if (!saved || saved.firstSeen !== owner.firstSeen || !Array.isArray(saved.pages)) return;
    const pages: SavedTab[] = [];
    let active = 0;
    for (const [i, page] of saved.pages.entries()) {
      if (typeof page?.url !== "string" || !webURL(page.url) || typeof page.external !== "boolean") continue;
      const server = page.server;
      if (server && (typeof server.name !== "string" || !Array.isArray(server.urls) ||
        !server.urls.every((raw: unknown) => typeof raw === "string" && webURL(raw)))) continue;
      if (i === saved.selected) active = pages.length;
      pages.push({ url: page.url, title: typeof page.title === "string" ? page.title : "",
        external: page.external, visited: page.visited === true, server });
    }
    if (pages.length) return { pages, active };
  } catch { /* Ignore damaged or unavailable storage. */ }
}
