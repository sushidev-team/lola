import "../app.css";
import { mount } from "svelte";
import { setWidgetsUnavailable } from "$lib/widgetsoff";
import { connect } from "./transport";
import Login from "./Login.svelte";

const target = document.getElementById("app")!;
let leaving = false;
window.addEventListener("pagehide", () => {
  leaving = true;
  target.hidden = true;
});
window.addEventListener("pageshow", e => { if (e.persisted) location.reload(); });

async function start() {
  const response = await fetch("/api/session");
  if (response.status === 401) {
    // Desktop stores include project names and draft text. Drop them on
    // sign-out or expiry, including sessions invalidated by a daemon restart.
    try { localStorage.clear(); sessionStorage.clear(); } catch { /* Storage may be disabled. */ }
    mount(Login, { target });
    return;
  }
  if (!response.ok) throw new Error("Session check failed");
  await connect(() => {
    if (leaving) return;
    target.hidden = true;
    // Keep host data out of sight immediately. Logout and expiry reload the
    // login screen. On a network outage keep a local reconnect button usable.
    void fetch("/api/session", { signal: AbortSignal.timeout(4000) })
      .then(response => {
        if (response.status === 401) location.reload();
        else showOffline();
      }).catch(showOffline);
  });
  setWidgetsUnavailable(true);
  // The desktop grid has a 1000px minimum. Let narrow devices zoom and pan
  // the same layout without squeezing or clipping its right-hand panes.
  if (innerWidth < 1000) document.querySelector('meta[name="viewport"]')?.setAttribute("content", "width=1000");
  await import("../main");
}

function showOffline() {
  if (leaving) return;
  const root = document.createElement("div");
  root.id = "app";
  document.body.replaceChildren(root);
  mount(Login, { target: root, props: { offline: true } });
}

void start().catch(showOffline);
