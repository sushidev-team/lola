// The Wails transport of the design preview: every bound method answers from a `World`.
// A method the world does not script answers null and is named once on the console.

import { setTransport, objectNames } from "@wailsio/runtime";
import type { World } from "./world";

// Bound methods are called by a numeric id. The generated bindings are the one place that maps
// an id to a name, so read it there instead of keeping a second table.
const sources = import.meta.glob("../../bindings/github.com/sushidev-team/lola/desktop/*service.ts", {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

const names = new Map<number, string>();
for (const [file, src] of Object.entries(sources)) {
  const service = file.split("/").pop()!.replace("service.ts", "");
  for (const m of src.matchAll(/export function (\w+)\([\s\S]*?\$Call\.ByID\((\d+)/g)) names.set(Number(m[2]), `${service}.${m[1]}`);
}

const unscripted = new Set<string>();

async function call(world: World, name: string, args: unknown[]): Promise<unknown> {
  const answer = world.methods[name];
  if (!answer) {
    if (!unscripted.has(name)) console.info(`[preview] unscripted ${name}`);
    unscripted.add(name);
    return null;
  }
  return structuredClone(await answer(...args));
}

export function installPreviewTransport(world: World) {
  setTransport({
    call: async (objectID: number, _method: number, _window: string, args: { methodID?: number; args?: unknown[] } | null) => {
      if (objectID !== objectNames.Call) return null;
      return call(world, names.get(args?.methodID ?? -1) ?? `#${args?.methodID}`, args?.args ?? []);
    },
  } as never);
}

type Dispatcher = { _wails?: { dispatchWailsEvent?: (e: { name: string; data: unknown }) => void } };

export function emit(name: string, data: unknown) {
  (window as unknown as Dispatcher)._wails?.dispatchWailsEvent?.({ name, data });
}

/** What the backend's push loop sends: call it again after changing the world. */
export function push(world: World) {
  emit("daemon:alive", world.alive);
  if (!world.alive) return;
  emit("daemon:sessions", structuredClone({ sessions: world.sessions, events: world.events }));
  emit("daemon:projects", structuredClone({ projects: world.projects, groups: world.groups }));
  emit("daemon:status", structuredClone(world.status));
}
