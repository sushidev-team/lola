import type { WorkManager, WorkSnapshot } from "$lib/work";

// Rows in the 4 × 6 atlas. Numeric overrides are the persisted avatar IDs.
export const outfits = ["Delivery", "Triage", "Release watch", "Quality", "Debugging", "Architecture"];
export const poses = ["idle", "working", "thinking", "done"] as const;
export type Pose = typeof poses[number];

export function role(text: string) {
  if (/security|debug|bug|incident|diagnos|troubleshoot/.test(text)) return 4;
  if (/triage|backlog|prioriti[sz]e issues/.test(text)) return 1;
  if (/release|deploy|shipping|\bci\b/.test(text)) return 2;
  if (/architecture|architect|design|migration/.test(text)) return 5;
  if (/quality|test|review|\bqa\b/.test(text)) return 3;
  if (/delivery|coordinate|feature|\blola\b/.test(text)) return 0;
}

export function outfit(name: string, instructions = "", avatar = 0) {
  if (outfits[avatar - 1]) return avatar - 1;
  const key = name.trim().toLowerCase();
  const seed = Array.from(key).reduce((n,c) => (Math.imul(n,31) + c.codePointAt(0)!) >>> 0, 0);
  return role(key) ?? role(instructions.toLowerCase()) ?? seed % outfits.length;
}

export function activity(m: WorkManager, data: WorkSnapshot): Pose {
  if (m.paused) return "idle";
  if (m.busy) return "thinking";
  const parents = new Set(data.tickets.map(t => t.parent));
  return data.tickets.some(t => t.manager === m.id && t.state === "running" && !parents.has(t.id)) ? "working" : "idle";
}

export function completion(id: string, data: WorkSnapshot) {
  const event = data.events.findLast(e => e.manager === id &&
    ["reply","decision","question","error","user","routine"].includes(e.kind));
  return event && (event.kind === "reply" || (event.kind === "decision" && event.text.startsWith("done · ")))
    ? Date.parse(event.at) : 0;
}
