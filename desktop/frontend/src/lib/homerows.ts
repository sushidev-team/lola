// What the Projects page says about one project: the facts that need a person, worst first, and
// the group its row belongs to.
import type { ProjectInfo } from "$lib/store.svelte";

// `failing` is broken work an agent can fix: a red mark, neutral words.
export type Fact = { tone: "need" | "bad" | "failing"; text: string; detail?: string };
export type HomeGroup = "Needs attention" | "Running" | "Idle";

const AGENTS: Record<string, string> = { claude: "Claude", codex: "Codex", opencode: "OpenCode" };
export const agentName = (id: string): string => AGENTS[id] ?? id;

const sessions = (n: number) => `${n} ${n === 1 ? "session" : "sessions"}`;

export function projectFacts(p: ProjectInfo): Fact[] {
  const out: Fact[] = [];
  if (p.needsYou > 0) out.push({ tone: "need", text: `${sessions(p.needsYou)} waiting on you` });
  if (!p.pathOk) out.push({ tone: "bad", text: p.path ? "No repository at this folder" : "No folder set", detail: "Edit the project to choose its folder." });
  if (!p.agentOk) out.push({ tone: "bad", text: `${agentName(p.agent) || "Coding agent"} not found`, detail: p.agentErr });
  if (p.lastError) out.push({ tone: "bad", text: "Cannot pick up issues", detail: p.lastError });
  if (p.ciRed > 0) out.push({ tone: "failing", text: `Checks failing in ${sessions(p.ciRed)}` });
  return out;
}

/** The second line under the leading fact: its own detail, then the other facts. */
export function factRest(facts: Fact[]): { text: string; failing: boolean }[] {
  const [first, ...rest] = facts;
  const detail = first?.detail ?? "";
  return [
    ...(detail ? [{ text: detail[0].toUpperCase() + detail.slice(1), failing: false }] : []),
    ...rest.map((f) => ({ text: f.detail && f.text === "Cannot pick up issues" ? `${f.text}: ${f.detail}` : f.text, failing: f.tone === "failing" })),
  ];
}
export const factDetail = (facts: Fact[]): string => factRest(facts).map((f) => f.text).join(" · ");

export function homeGroup(p: ProjectInfo): HomeGroup {
  if (projectFacts(p).length) return "Needs attention";
  return p.liveCounted > 0 ? "Running" : "Idle";
}

const ORDER: HomeGroup[] = ["Needs attention", "Running", "Idle"];

/** Grouped by what the person has to do; the configured order holds inside a group. */
export function homeRows(projects: ProjectInfo[], query: string): ProjectInfo[] {
  const q = query.trim().toLowerCase();
  const hit = (p: ProjectInfo) => !q || [p.name, p.label ?? "", p.path, p.repo ?? ""].some((v) => v.toLowerCase().includes(q));
  const rank = (p: ProjectInfo) => ORDER.indexOf(homeGroup(p)) * 2 + (homeGroup(p) === "Needs attention" && p.needsYou === 0 ? 1 : 0);
  return projects.filter(hit).map((p, i) => ({ p, i, r: rank(p) })).sort((a, b) => a.r - b.r || a.i - b.i).map((x) => x.p);
}

export function shortPath(path: string): string {
  return path.replace(/^\/(?:Users|home)\/[^/]+(?=\/|$)/, "~");
}
