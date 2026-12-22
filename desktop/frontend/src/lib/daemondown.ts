import { store } from "./store.svelte";

export const DAEMON_DOWN = "The daemon is down. Start it to do this.";

/** Not true before the first answer: an unknown daemon is not a stopped one. */
export function daemonDown(): boolean {
  return store.connected && !store.alive;
}
