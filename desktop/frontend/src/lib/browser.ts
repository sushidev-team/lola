// The two HTML entry points share App.svelte and its stores. Keep native
// window, file and URL handling out of the daemon's browser client.
export const browserUI = typeof document !== "undefined" && document.documentElement.hasAttribute("data-lola-web");

export async function signOut() {
  const response = await fetch("/api/logout", { method: "POST", headers: { "Content-Type": "application/json" } });
  if (!response.ok) throw new Error("Could not sign out. Check the connection and try again.");
  location.reload();
}

export function followLink(raw: string) {
  const url = new URL(raw);
  if (!["http:", "https:"].includes(url.protocol)) throw new Error("Only HTTP and HTTPS links can be opened.");
  const a = document.createElement("a");
  a.href = url.href;
  a.target = "_blank";
  a.rel = "noopener noreferrer";
  a.click();
}
