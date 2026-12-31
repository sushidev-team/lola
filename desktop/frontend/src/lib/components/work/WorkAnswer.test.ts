import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/svelte";
import { store } from "$lib/store.svelte";
import WorkAnswer from "./WorkAnswer.svelte";
import { answerSections, linkHost, taskExcerpt } from "./workAnswers";

afterEach(()=>{ cleanup();vi.restoreAllMocks(); });

describe("Manager answers",()=>{
  it("keeps decisions and priorities open while folding supporting material in a long report",async()=>{
    const url="https://example.org/advisory/123";
    const text=[
      "Check the installed versions before deciding.",
      "**Additional releases**",
      "- Software release 1: "+url,
      "- Software release 2: https://example.net/release",
      "Check the newest changelog. ".repeat(32),
      "**Priority order**",
      "1. Verify the versions.",
      "2. Test the upgrade.",
      "### Decisions for you",
      "- Should we start with staging?",
    ].join("\n\n");
    const open=vi.spyOn(store,"openURL").mockResolvedValue(undefined);
    const { container }=render(WorkAnswer,{text,findings:[{name:"Example",details:"Update available",url}]});
    expect(container.textContent).not.toContain("**");
    expect(screen.getByText("Verify the versions.")).toBeVisible();
    expect(screen.getByText("Should we start with staging?")).toBeVisible();
    const section=screen.getByRole("button",{name:"Additional releases"});
    expect(section).toHaveAttribute("aria-expanded","false");
    expect(screen.queryByRole("link")).toBeNull();
    await fireEvent.click(section);
    const link=screen.getByRole("link",{name:/example.org/});
    expect(link).toHaveAttribute("href",url);
    expect(link).toHaveAttribute("title",url);
    expect(link).toHaveTextContent("example.org");
    expect(link).not.toHaveTextContent("advisory/123");
    expect(open).not.toHaveBeenCalled();
    await fireEvent.click(link);
    expect(open).toHaveBeenCalledWith(url);
    const list=screen.getByText("Verify the versions.").closest("ol")!;
    expect(list.tagName).toBe("OL");
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
  });

  it("renders markup as data and leaves unsafe links and code inert",()=>{
    const text=[
      "## Findings",
      "**Scope** includes `https://example.org/code`.",
      "[Unsafe](javascript:alert(1)) <img src=x onerror=alert(1)>",
      "https://user:pass@example.org/private",
      "[Open docs](https://docs.example.org/docs)",
      "| Package | Release |",
      "| --- | --- |",
      "| example | 2 |",
    ].join("\n");
    const {container}=render(WorkAnswer,{text});
    expect(container.querySelector("script,img,iframe")).toBeNull();
    expect(container.querySelector("strong")).toHaveTextContent("Scope");
    expect(container.querySelector("code")).toHaveTextContent("https://example.org/code");
    expect(screen.getByRole("link")).toHaveAttribute("href","https://docs.example.org/docs");
    expect(screen.getByRole("link")).toHaveTextContent("docs.example.org");
    expect(screen.getByRole("table")).toHaveTextContent("Package");
    expect(linkHost("file:///etc/hosts")).toBe("");
    expect(linkHost("https://")).toBe("");
  });

  it("keeps short answers in full and uses a bounded preview only for long task fields",()=>{
    expect(answerSections("Looks good.")).toMatchObject([{title:"",expanded:true,body:[{text:"Looks good."}]}]);
    expect(taskExcerpt("Small change.")).toBe("");
    expect(taskExcerpt("Check first. "+"Then test it. ".repeat(30))).toBe("Check first.");
    expect(taskExcerpt("When a sentence runs on ".repeat(20)).length).toBeLessThan(185);
  });
});
