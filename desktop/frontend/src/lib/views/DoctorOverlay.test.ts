import { describe, it, expect, beforeEach, vi } from "vitest";
import { render, screen, cleanup, fireEvent } from "@testing-library/svelte";
import DoctorOverlay from "./DoctorOverlay.svelte";
import { nav } from "$lib/nav.svelte";

// DoctorService.Run() bridges into the Wails runtime, which is absent under
// jsdom — mock the module so the component sees a fixed report. Hoisted so the
// re-run tests can assert the call count and hang a run mid-flight.
const { runMock, cliInfoMock, installMock, report } = vi.hoisted(() => ({
  runMock: vi.fn(),
  cliInfoMock: vi.fn(),
  installMock: vi.fn(),
  report: {
    results: [
      { name: "tmux", ok: true, detail: "/usr/bin/tmux", critical: true },
      { name: "gh", ok: false, detail: "not found", critical: true },
      { name: "slack", ok: false, detail: "no webhook configured", critical: false },
    ],
    summary: "2 of 3 checks passed",
    ok: false,
  },
}));

vi.mock("@bindings/desktop", () => ({
  DoctorService: { Run: runMock },
  DaemonService: { CLIInfo: cliInfoMock, InstallCLI: installMock },
}));

// The fix table (SetupChecklist) reaches the store; keep it off the Wails runtime.
const { startDaemon } = vi.hoisted(() => ({ startDaemon: vi.fn() }));
vi.mock("$lib/store.svelte", () => ({ store: { projects: [], startDaemon } }));

// A CLI resolved from the app's own bundle: the DMG-only install this whole
// section exists for.
const bundledCLI = {
  path: "/Applications/Lola.app/Contents/Resources/bin/lola",
  source: "bundled",
  version: "lola 1.4.0",
  found: true,
  error: "",
  bundled: true,
  bundledVersion: "lola 1.4.0",
  skewed: false,
  appVersion: "1.4.0",
};

describe("DoctorOverlay", () => {
  beforeEach(() => {
    cleanup();
    runMock.mockReset();
    runMock.mockResolvedValue(report);
    cliInfoMock.mockReset();
    cliInfoMock.mockResolvedValue(bundledCLI);
    installMock.mockReset();
    installMock.mockResolvedValue({ path: "/usr/local/bin/lola", onPath: true });
    startDaemon.mockReset();
    nav.closeOverlay();
  });

  it("shows the loading line, then renders one row per result plus the summary", async () => {
    render(DoctorOverlay);

    // Before Run() resolves, the loading line is shown (body + footer both show it).
    expect(screen.getAllByText("Running checks…").length).toBeGreaterThan(0);

    // After it resolves, every check name renders…
    expect(await screen.findByText("tmux")).toBeInTheDocument();
    expect(screen.getByText("gh")).toBeInTheDocument();
    expect(screen.getByText("slack")).toBeInTheDocument();

    // …with its detail…
    expect(screen.getByText("not found")).toBeInTheDocument();

    // …and the footer summary reflects the overall (failing) verdict.
    expect(screen.getByText("2 of 3 checks passed")).toBeInTheDocument();
  });

  // After fixing a failing check you have to run the checks again; closing and
  // reopening the overlay to do it was needless.
  it("re-runs the checks in place on demand", async () => {
    render(DoctorOverlay);
    await screen.findByText("tmux"); // initial run resolved
    expect(runMock).toHaveBeenCalledTimes(1);

    await fireEvent.click(screen.getByText("Re-run"));
    expect(runMock).toHaveBeenCalledTimes(2);
  });

  it("shows a pending state while re-running and keeps the last report visible", async () => {
    render(DoctorOverlay);
    await screen.findByText("tmux");

    // Hang the next run so the in-flight state is observable.
    let settle: (v: unknown) => void = () => {};
    runMock.mockReturnValueOnce(new Promise((r) => (settle = r)));
    await fireEvent.click(screen.getByText("Re-run"));

    // The button reflects the run in flight; the previous results stay on screen
    // rather than flashing empty.
    expect(screen.getByText("Running…")).toBeInTheDocument();
    expect(screen.getByText("tmux")).toBeInTheDocument();

    settle(report);
    await screen.findByText("Re-run"); // back to idle
  });

  // The `lola` CLI section. It is the one row here the app can FIX itself, which
  // is why it carries an action the read-only check list does not.
  describe("Lola CLI", () => {
    it("reports which binary the app will run, and offers to install a bundled one", async () => {
      render(DoctorOverlay);
      expect(await screen.findByText("Lola CLI")).toBeInTheDocument();
      expect(screen.getByText(/Comes with the app, .*Contents\/Resources\/bin\/lola/)).toBeInTheDocument();

      await fireEvent.click(screen.getByRole("button", { name: "Install CLI" }));
      expect(installMock).toHaveBeenCalledTimes(1);
      expect(await screen.findByText(/Installed at \/usr\/local\/bin\/lola/)).toBeInTheDocument();
    });

    // Installing into a directory the shell cannot see would otherwise look like
    // the action silently did nothing.
    it("says so when the install target is not on PATH", async () => {
      installMock.mockResolvedValue({ path: "/Users/x/.local/bin/lola", onPath: false });
      render(DoctorOverlay);
      await screen.findByText("Lola CLI");

      await fireEvent.click(screen.getByRole("button", { name: "Install CLI" }));
      expect(await screen.findByText(/not on your PATH/)).toBeInTheDocument();
    });

    // A CLI already on PATH needs no install button — the action would only be
    // able to refuse.
    it("offers no install when a PATH binary already wins", async () => {
      cliInfoMock.mockResolvedValue({ ...bundledCLI, source: "PATH", path: "/opt/homebrew/bin/lola" });
      render(DoctorOverlay);
      await screen.findByText("Lola CLI");
      expect(screen.queryByRole("button", { name: "Install CLI" })).toBeNull();
    });

    // Version skew is not an error — a developer's own build winning over the
    // bundled copy is the documented dev loop — but it is the cause of "the app
    // has a feature the daemon never heard of", so it must be stated.
    it("flags a PATH binary whose version differs from the bundled one", async () => {
      cliInfoMock.mockResolvedValue({
        ...bundledCLI,
        source: "PATH",
        path: "/Users/x/go/bin/lola",
        version: "lola dev",
        skewed: true,
      });
      render(DoctorOverlay);
      await screen.findByText("Lola CLI");
      expect(screen.getByText(/differs from the copy bundled with the app/)).toBeInTheDocument();
    });

    // Nothing resolved anywhere: the message must name the fix, not the lookup.
    it("explains where to get a CLI when none resolves", async () => {
      cliInfoMock.mockResolvedValue({
        ...bundledCLI,
        found: false,
        bundled: false,
        path: "",
        source: "",
        version: "",
        bundledVersion: "",
        error: "the lola CLI could not be found. Reinstall Lola from the DMG (it ships the CLI), install it separately, or set LOLA_BIN to its path",
      });
      render(DoctorOverlay);
      await screen.findByText("Lola CLI");
      expect(screen.getByText(/Reinstall Lola from the DMG/)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Install CLI" })).toBeNull();
    });

    // A failed probe must cost the section, never the overlay.
    it("hides the section when the probe fails", async () => {
      cliInfoMock.mockRejectedValue(new Error("bridge unavailable"));
      render(DoctorOverlay);
      await screen.findByText("tmux"); // the checks still render
      expect(screen.queryByText("Lola CLI")).toBeNull();
    });
  });

  // A row with a fix id carries its way out: a copyable command for what only
  // the human can run, a button for what the app does itself.
  describe("fixes", () => {
    const fixReport = {
      results: [
        { id: "gh auth", name: "gh auth", ok: false, detail: "gh is not logged in", critical: false, fix: "gh_auth_login" },
        { id: "projects", name: "projects", ok: false, detail: "no projects yet", critical: false, fix: "add_project" },
        { id: "daemon", name: "daemon", ok: false, detail: "not running", critical: false, fix: "start_daemon" },
        { id: "tmux", name: "tmux", ok: true, detail: "/usr/bin/tmux", critical: true, fix: "" },
      ],
      summary: "1 ok, 3 warning, 0 critical",
      ok: true,
    };

    it("offers a copyable command for a fix only the human can run", async () => {
      const writeText = vi.fn().mockResolvedValue(undefined);
      Object.assign(navigator, { clipboard: { writeText } });
      runMock.mockResolvedValue(fixReport);
      render(DoctorOverlay);
      expect(await screen.findByText("gh auth login")).toBeInTheDocument();
      await fireEvent.click(screen.getByRole("button", { name: "Copy command: gh auth login" }));
      expect(writeText).toHaveBeenCalledWith("gh auth login");
    });

    it("says what a missing tool needs, and what can wait", async () => {
      runMock.mockResolvedValue({ results: [
        { id: "a", name: "codex", ok: false, detail: "not found on PATH", critical: true, fix: "" },
        { id: "b", name: "review agent (claude)", ok: false, detail: "claude: not found on PATH", critical: false, fix: "" },
        { id: "c", name: "slack webhook", ok: false, detail: "LOLA_SLACK is not set", critical: false, fix: "" },
        { id: "d", name: "daemon", ok: false, detail: "not running", critical: false, fix: "start_daemon" },
      ], summary: "", ok: false });
      const { container } = render(DoctorOverlay);
      const row = (id: string) => container.ownerDocument.querySelector(`[data-row="${id}"]`)!;
      expect(await screen.findByText(/Codex is not installed/)).toBeInTheDocument();
      expect(row("a")).toHaveTextContent("npm install -g @openai/codex");
      expect(row("a")).not.toHaveTextContent("Optional");
      expect(row("b")).toHaveTextContent("Optional");
      expect(row("b")).toHaveTextContent("npm install -g @anthropic-ai/claude-code");
      expect(row("d")).not.toHaveTextContent("Optional");
      await fireEvent.click(screen.getByRole("button", { name: "Open notification settings" }));
      expect(nav.overlay).toBe("settings");
      expect(nav.overlayTab).toBe("notify");
    });

    it("runs an app fix from its button", async () => {
      runMock.mockResolvedValue(fixReport);
      nav.openOverlay("doctor");
      render(DoctorOverlay);
      await fireEvent.click(await screen.findByRole("button", { name: "Add project" }));
      expect(nav.overlay).toBe("project");
      expect(nav.overlayProject).toBe("");
    });

    it("re-runs the checks after a fix that leaves the overlay up", async () => {
      runMock.mockResolvedValue(fixReport);
      nav.openOverlay("doctor");
      render(DoctorOverlay);
      await fireEvent.click(await screen.findByRole("button", { name: "Start daemon" }));
      expect(startDaemon).toHaveBeenCalledOnce();
      await vi.waitFor(() => expect(runMock).toHaveBeenCalledTimes(2));
    });

    it("gives a passing row no fix", async () => {
      runMock.mockResolvedValue(fixReport);
      const { container } = render(DoctorOverlay);
      await screen.findByText("tmux");
      expect(container.querySelector('[data-row="tmux"] button')).toBeNull();
    });

    // Per-project rows can share a name; keyed by name, the list would throw.
    it("keys rows by id, so a repeated name renders twice", async () => {
      runMock.mockResolvedValue({
        results: [
          { id: "repo", name: "repo", ok: true, detail: "first", critical: false },
          { id: "repo#2", name: "repo", ok: false, detail: "second", critical: false },
        ],
        summary: "",
        ok: true,
      });
      render(DoctorOverlay);
      expect(await screen.findByText("first")).toBeInTheDocument();
      expect(screen.getByText("second")).toBeInTheDocument();
      expect(screen.getAllByText("repo")).toHaveLength(2);
    });
  });
});
