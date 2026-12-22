import { describe, it, expect, afterEach } from "vitest";
import { render, screen, cleanup } from "@testing-library/svelte";
import QuotaBars, { pressing } from "./QuotaBars.svelte";
import { budgetLabel } from "$lib/usage";

afterEach(cleanup);

describe("QuotaBars", () => {
  it("keeps unavailable Claude visible without implying zero usage", () => {
    render(QuotaBars, { quotas: [{ agent: "claude", at: "", windows: [], stale: true, detail: "Login expired" }] });
    expect(screen.getByText("Claude")).toBeInTheDocument();
    expect(screen.getByText("unavailable")).toBeInTheDocument();
    expect(screen.queryByRole("meter")).not.toBeInTheDocument();
  });

  it("labels retained readings as stale", () => {
    render(QuotaBars, { quotas: [{ agent: "claude", at: "", stale: true, windows: [{ label: "7d", usedPercent: 25, resetsAt: "" }] }] });
    expect(screen.getByText("stale")).toBeInTheDocument();
    expect(screen.getByRole("meter", { name: "Claude Weekly limit (stale)" })).toHaveAttribute("aria-valuenow", "25");
  });
  it("shows each agent's tightest window, and names it for a screen reader", () => {
    render(QuotaBars, {
      quotas: [
        { agent: "claude", at: "", windows: [{ label: "5h", usedPercent: 42.4, resetsAt: "" }, { label: "7d", usedPercent: 96, resetsAt: "" }] },
        { agent: "codex", at: "", windows: [{ label: "7d", usedPercent: 4, resetsAt: "" }] },
      ],
    });
    const meters = screen.getAllByRole("meter");
    expect(meters.map((m) => m.getAttribute("aria-label"))).toEqual(["Claude Weekly limit", "Codex Weekly limit"]);
    expect(meters.map((m) => m.textContent)).toEqual(["96%", "4%"]);
    expect(meters[0]).toHaveAttribute("aria-valuetext", "96% used");
    expect(meters[0]).toHaveClass("text-bad");
    expect(meters[1]).not.toHaveClass("text-bad");
    expect(document.body.textContent).not.toContain("7d");
  });

  it("keeps only limits at warn or worse when room is short", () => {
    const quota = (agent: string, usedPercent: number) => ({ agent, at: "", windows: [{ label: "7d", usedPercent, resetsAt: "" }] });
    expect(pressing([quota("claude", 40), quota("codex", 85), quota("opencode", 97), { agent: "none", at: "", windows: [] }]).map((q) => q.agent)).toEqual(["codex", "opencode"]);
  });

  it("shows the budget share only when there is a budget", async () => {
    const { rerender } = render(QuotaBars, { quotas: [], budget: 45 });
    expect(document.body).toHaveTextContent("Budget 45%");
    await rerender({ budget: -1 });
    expect(document.body).not.toHaveTextContent("Budget");
  });

  it("labels the budget", () => {
    expect(budgetLabel({ day: "", tokens: 0, weighted: 30, todayUsd: 0, budgetTokens: 100 })).toBe("30% of budget");
    expect(budgetLabel({ day: "", tokens: 0, weighted: 30, todayUsd: 0 })).toBe("");
  });
});
