// Entry point of the dev-only design preview: the real App.svelte over a scripted daemon.
//
//   npx vite            then open
//   /preview.html?world=busy|empty|offline|setup&theme=<id>
//
// Nothing here reaches a daemon, a keychain or tmux. The transport is installed before any
// store is imported, because the stores ask their first question when they start.
// `window.lola` exposes navigation, so a capture can reach any screen without synthetic input.

import "@fontsource/jetbrains-mono/400.css";
import "@fontsource/jetbrains-mono/500.css";
import "@fontsource/jetbrains-mono/700.css";
import "../app.css";
import { installPreviewTransport, push } from "./transport";
import { worldFor } from "./world";

async function main() {
  const params = new URLSearchParams(location.search);
  const world = worldFor(params.get("world") ?? "busy", params.get("theme") ?? "lola-midnight");
  installPreviewTransport(world);

  const { appearance } = await import("$lib/theme-runtime.svelte");
  const { store } = await import("$lib/store.svelte");
  const { nav } = await import("$lib/nav.svelte");
  const { ssh } = await import("$lib/ssh.svelte");
  const { confirm } = await import("$lib/confirm.svelte");
  const { preview } = await import("$lib/preview.svelte");
  const { reviewWorkspace } = await import("$lib/reviewworkspace.svelte");
  const { sessionMenu } = await import("$lib/sessionmenu.svelte");
  store.retainAll = true;
  await appearance.init();

  const { mount } = await import("svelte");
  const { default: App } = await import("../App.svelte");
  mount(App, { target: document.getElementById("app")! });
  Object.assign(window, { lola: { nav, store, ssh, confirm, preview, reviewWorkspace, sessionMenu, appearance, world, push } });
  push(world);
}

void main();
