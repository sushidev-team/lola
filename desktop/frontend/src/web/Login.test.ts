import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/svelte";
import Login from "./Login.svelte";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it("submits only to the same origin and forgets the password on an error", async () => {
  const reload = vi.fn();
  const post = vi.fn().mockResolvedValueOnce({ status: 401 }).mockResolvedValueOnce({ ok: true });
  vi.stubGlobal("fetch", post);
  render(Login, { reload });
  const password = screen.getByLabelText("Password");
  const signIn = screen.getByRole("button", { name: "Sign in" });
  await fireEvent.input(screen.getByLabelText("Username"), { target: { value: "owner" } });
  await fireEvent.input(password, { target: { value: "incorrect" } });
  await fireEvent.click(signIn);
  expect(await screen.findByRole("alert")).toHaveTextContent("Check your username and password");
  expect(password).toHaveValue("");
  expect(reload).not.toHaveBeenCalled();
  await fireEvent.input(password, { target: { value: "test passphrase" } });
  await fireEvent.click(signIn);
  await waitFor(() => expect(reload).toHaveBeenCalledOnce());
  expect(post).toHaveBeenLastCalledWith("/api/login", {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username: "owner", password: "test passphrase" }),
  });
});

it("offers reconnect without collecting a password on an unavailable connection", async () => {
  const reload = vi.fn();
  render(Login, { offline: true, reload });
  expect(screen.queryByLabelText("Password")).toBeNull();
  await fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
  expect(reload).toHaveBeenCalledOnce();
});
