import { generateCharacter, type Character } from "./character";

// Share one generation between the form, sidebar and conversation. The cache
// stays in memory only. Reopening Lola reconstructs the same design locally.
const designs = new Map<string,Character>();
const pending = new Map<string,Promise<Character>>();

export function cachedCharacter(key:string) { return designs.get(key); }

export function createCharacter(key:string):Promise<Character> {
  const cached=designs.get(key);
  if (cached) return Promise.resolve(cached);
  const active=pending.get(key);
  if (active) return active;
  const task = new Promise<Character>(resolve=>{
    let worker: Worker | undefined;
    let timer: ReturnType<typeof setTimeout>;
    function finish(design:Character) {
      worker?.terminate();
      clearTimeout(timer);
      resolve(design);
    }
    function fallback() { finish(generateCharacter(key)); }
    try {
      worker=new Worker(new URL("./character.worker.ts",import.meta.url),{type:"module"});
      worker.onmessage = ({data}: MessageEvent<Character>)=>finish(data);
      worker.onerror = fallback;
      timer=setTimeout(fallback,3000);
      worker.postMessage(key);
    } catch { fallback(); }
  }).then(design=>{
    pending.delete(key);
    if (designs.size>=64) designs.delete(designs.keys().next().value!);
    designs.set(key,design);
    return design;
  });
  pending.set(key,task);
  return task;
}
