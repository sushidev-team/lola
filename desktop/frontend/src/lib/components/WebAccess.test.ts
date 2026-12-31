import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/svelte";
import WebAccess from "./WebAccess.svelte";

const svc = vi.hoisted(() => ({ WebAccess: vi.fn(), ConfigureWebAccess: vi.fn(), DisableWebAccess: vi.fn() }));
vi.mock("@bindings/desktop", () => ({ ConfigService: svc }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it("defaults to this computer, guards mismatches and shows the verified address after enabling", async () => {
  const info = {
    enabled: false, addresses: ["127.0.0.1", "192.168.10.2"], bind: "127.0.0.1", port: 7718, username: "lola",
  };
  svc.WebAccess.mockResolvedValueOnce(info).mockResolvedValueOnce({
    ...info, enabled: true, url: "https://127.0.0.1:7718", fingerprint: "ABC123",
  }).mockResolvedValue(info);
  render(WebAccess);
  const pass = await screen.findByLabelText("New password");
  const submit = screen.getByRole("button", { name: "Enable web access" });
  await fireEvent.input(pass, { target: { value: "local test phrase" } });
  await fireEvent.input(screen.getByLabelText("Confirm password"), { target: { value: "other test phrase" } });
  await fireEvent.click(submit);
  expect(await screen.findByRole("alert")).toHaveTextContent("don’t match");
  expect(svc.ConfigureWebAccess).not.toHaveBeenCalled();
  await fireEvent.input(screen.getByLabelText("Confirm password"), { target: { value: "local test phrase" } });
  await fireEvent.click(submit);
  expect(await screen.findByText("https://127.0.0.1:7718")).toBeInTheDocument();
  expect(screen.getByText("ABC123")).toBeInTheDocument();
  expect(svc.ConfigureWebAccess).toHaveBeenCalledWith("127.0.0.1", 7718, "lola", "local test phrase");
  expect(screen.queryByLabelText("New password")).toBeNull();
  await fireEvent.click(screen.getByRole("button", { name: "Disable and sign everyone out" }));
  expect(await screen.findByLabelText("New password")).toHaveValue("");
  expect(svc.DisableWebAccess).toHaveBeenCalledOnce();
});
