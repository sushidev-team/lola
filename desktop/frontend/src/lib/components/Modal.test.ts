import { describe, expect, it, vi } from "vitest";
import { createEvent, fireEvent, render, screen } from "@testing-library/svelte";
import { createRawSnippet } from "svelte";
import Modal from "./Modal.svelte";
import Harness from "./ModalHarness.test.svelte";

const body = createRawSnippet(() => ({ render: () => "<p>Body</p>" }));

describe("Modal and Escape", () => {
  it("closes once and marks the key as used", async () => {
    const onClose = vi.fn();
    render(Modal, { props: { title: "One", onClose, children: body } });
    const box = screen.getByRole("dialog", { name: "One" });
    const press = createEvent.keyDown(box, { key: "Escape" });
    await fireEvent(box, press);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(press.defaultPrevented).toBe(true);
    await fireEvent.keyDown(box, { key: "Escape", repeat: true });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("leaves Escape alone when fullscreen, or when the caller already used it", async () => {
    const onClose = vi.fn();
    const full = render(Modal, { props: { title: "Full", onClose, fullscreen: true, children: body } });
    await fireEvent.keyDown(screen.getByRole("dialog", { name: "Full" }), { key: "Escape" });
    full.unmount();
    render(Modal, { props: { title: "Own", onClose, onkey: (e: KeyboardEvent) => e.preventDefault(), children: body } });
    await fireEvent.keyDown(screen.getByRole("dialog", { name: "Own" }), { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
  });

  it("closes the open list, then the inner dialog, then asks the guarded form once", async () => {
    const outer = vi.fn();
    render(Harness, { props: { onOuterClose: outer } });
    const field = screen.getByRole("combobox", { name: "Kind" });
    field.focus();
    await fireEvent.keyDown(field, { key: "ArrowDown" });
    expect(field).toHaveAttribute("aria-expanded", "true");

    await fireEvent.keyDown(field, { key: "Escape" });
    expect(field).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("dialog", { name: "Inner" })).toBeInTheDocument();

    await fireEvent.keyDown(field, { key: "Escape" });
    expect(screen.queryByRole("dialog", { name: "Inner" })).toBeNull();
    expect(outer).not.toHaveBeenCalled();

    await fireEvent.keyDown(screen.getByRole("dialog", { name: "Outer" }), { key: "Escape" });
    expect(outer).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("dialog", { name: "Outer" })).toBeInTheDocument();
  });
});
