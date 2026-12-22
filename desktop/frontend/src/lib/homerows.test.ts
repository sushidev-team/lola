import { describe, expect, it } from "vitest";
import type { ProjectInfo } from "$lib/store.svelte";
import { agentName, factDetail, factRest, homeGroup, homeRows, projectFacts, shortPath } from "./homerows";

const project = (over: Record<string, unknown>) =>
  ({ name: "p", path: "/Users/me/code/p", pathOk: true, agentOk: true, agent: "claude", needsYou: 0, ciRed: 0, liveCounted: 0, lastError: "", ...over }) as unknown as ProjectInfo;

describe("projectFacts", () => {
  it("puts what waits on a person first and joins the rest", () => {
    const facts = projectFacts(project({ needsYou: 2, ciRed: 1 }));
    expect(facts[0]).toMatchObject({ tone: "need", text: "2 sessions waiting on you" });
    expect(factDetail(facts)).toBe("Checks failing in 1 session");
  });

  it("marks failing checks apart from a project that is broken", () => {
    expect(projectFacts(project({ ciRed: 1 }))[0].tone).toBe("failing");
    expect(projectFacts(project({ pathOk: false }))[0].tone).toBe("bad");
    expect(factRest(projectFacts(project({ needsYou: 1, lastError: "label is gone", ciRed: 2 })))).toEqual([
      { text: "Cannot pick up issues: label is gone", failing: false }, { text: "Checks failing in 2 sessions", failing: true },
    ]);
  });

  it("carries the reason a project cannot pick up issues", () => {
    expect(factDetail(projectFacts(project({ lastError: "label is gone" })))).toBe("Label is gone");
    expect(factDetail(projectFacts(project({ needsYou: 1, lastError: "label is gone" })))).toBe("Cannot pick up issues: label is gone");
  });

  it("names a missing agent and folder", () => {
    expect(projectFacts(project({ agentOk: false, agent: "opencode" }))[0].text).toBe("OpenCode not found");
    expect(projectFacts(project({ pathOk: false, path: "" }))[0].text).toBe("No folder set");
  });
});

describe("homeRows", () => {
  const all = [project({ name: "idle" }), project({ name: "busy", liveCounted: 1 }), project({ name: "red", ciRed: 1 }), project({ name: "asks", needsYou: 1 })];

  it("orders by who has to act, then what runs", () => {
    expect(homeRows(all, "").map((p) => p.name)).toEqual(["asks", "red", "busy", "idle"]);
    expect(all.map(homeGroup)).toEqual(["Idle", "Running", "Needs attention", "Needs attention"]);
  });

  it("filters by name, label, path and repository", () => {
    expect(homeRows([...all, project({ name: "x", label: "Shop", repo: "acme/web" })], " ACME ").map((p) => p.name)).toEqual(["x"]);
    expect(homeRows(all, "nothing")).toEqual([]);
  });
});

it("shortens the home folder and names agents", () => {
  expect(shortPath("/Users/me/code/p")).toBe("~/code/p");
  expect(shortPath("/srv/p")).toBe("/srv/p");
  expect(agentName("codex")).toBe("Codex");
});
