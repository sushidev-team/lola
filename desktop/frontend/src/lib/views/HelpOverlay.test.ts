import { describe, it, expect } from "vitest";
import { fireEvent, render, screen } from "@testing-library/svelte";
import HelpOverlay from "./HelpOverlay.svelte";

// HelpOverlay is a static cheat-sheet (nav singleton + Modal only, no Wails
// bridge), so it renders straight under jsdom.
describe("HelpOverlay", () => {
  it("renders the grouped shortcut reference", () => {
    render(HelpOverlay);

    expect(screen.getByText("Navigation")).toBeInTheDocument();
    expect(screen.getByText("Session")).toBeInTheDocument();
    expect(screen.getByText("Project Git")).toBeInTheDocument();
    expect(screen.getByText("Focused controls")).toBeInTheDocument();
    // Once in Navigation, once in Preview, where it also closes the preview.
    expect(screen.getAllByRole("img", { name: "⌘⇧G" })).toHaveLength(2);
    expect(screen.getByText("Git workspace / previous view")).toBeInTheDocument();
    expect(screen.getByText("Bold selected text")).toBeInTheDocument();
    expect(screen.getAllByRole("img", { name: "⌘B" })).toHaveLength(3);
    expect(screen.getByRole("img", { name: "⌘⇧E" })).toBeInTheDocument();
    expect(screen.queryByText("x · ⌘⇧K")).not.toBeInTheDocument();
    expect(screen.queryByText("j / k · g / G")).not.toBeInTheDocument();

    // The overlay is a labelled modal dialog (focus-trapped, esc-closable).
    expect(screen.getByRole("dialog", { name: "Keyboard shortcuts" })).toBeInTheDocument();
  });

  it("filters by name or key and says when nothing matches", async () => {
    render(HelpOverlay);
    const field = screen.getByRole("textbox", { name: "Filter shortcuts" });
    await fireEvent.input(field, { target: { value: "sidebar ⌘b" } });
    expect(screen.getByText("Show or hide sidebar")).toBeInTheDocument();
    expect(screen.queryByText("New session")).toBeNull();
    await fireEvent.input(field, { target: { value: "zzz" } });
    expect(screen.getByRole("status")).toHaveTextContent("No shortcut matches “zzz”");
  });
});
