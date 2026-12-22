import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent, within, waitFor } from "@testing-library/svelte";
import { tick } from "svelte";

// The bindings are the process boundary. Stubbing them keeps this about what
// the sidebar OFFERS and what it asks the backend to persist — the arrangement
// maths itself is pinned in sidebarlayout.test.ts, without a DOM.
const { AddGroup, RemoveGroup, RenameGroup, SetGroupsCollapsed, SetProjectLayout, CreateStack, SetProjectStack, PickFolder, ScanStackFolder, CreateStackFromFolder, ScanProjectFolder, AddProjectsFromFolder, RemoveProject, RemoveStack, DoctorRun } = vi.hoisted(() => ({
  // The setup checklist's one doctor run: gh signed out, so one item is left.
  DoctorRun: vi.fn().mockResolvedValue({
    results: [
      { id: "tmux", name: "tmux", ok: true, detail: "", critical: true },
      { id: "gh", name: "gh", ok: true, detail: "", critical: false },
      { id: "gh auth", name: "gh auth", ok: false, detail: "", critical: false, fix: "gh_auth_login" },
    ],
    summary: "",
    ok: true,
  }),
  CreateStack: vi.fn(),
  PickFolder: vi.fn(),
  ScanStackFolder: vi.fn(),
  ScanProjectFolder: vi.fn(),
  AddProjectsFromFolder: vi.fn(),
  CreateStackFromFolder: vi.fn(),
  SetProjectStack: vi.fn(),
  RemoveProject: vi.fn(),
  RemoveStack: vi.fn(),
  AddGroup: vi.fn(),
  RemoveGroup: vi.fn(),
  RenameGroup: vi.fn(),
  SetGroupsCollapsed: vi.fn(),
  SetProjectLayout: vi.fn(),
}));

vi.mock("@bindings/desktop", () => ({
  DaemonService: {
    Alive: vi.fn().mockResolvedValue(false),
    Sessions: vi.fn(),
    Projects: vi.fn(),
    Status: vi.fn(),
  },
  ConfigService: {
    ConfigExists: vi.fn(),
    AddGroup: (...a: unknown[]) => AddGroup(...a),
    RemoveGroup: (...a: unknown[]) => RemoveGroup(...a),
    RenameGroup: (...a: unknown[]) => RenameGroup(...a),
    SetGroupsCollapsed: (...a: unknown[]) => SetGroupsCollapsed(...a),
    SetProjectLayout: (...a: unknown[]) => SetProjectLayout(...a),
    CreateStack: (...a: unknown[]) => CreateStack(...a),
    PickFolder: (...a: unknown[]) => PickFolder(...a),
    ScanStackFolder: (...a: unknown[]) => ScanStackFolder(...a),
    ScanProjectFolder,
    AddProjectsFromFolder,
    CreateStackFromFolder: (...a: unknown[]) => CreateStackFromFolder(...a),
    SetProjectStack: (...a: unknown[]) => SetProjectStack(...a),
    RemoveProject: (...a: unknown[]) => RemoveProject(...a),
    RemoveStack: (...a: unknown[]) => RemoveStack(...a),
  },
  TermService: {},
  DoctorService: { Run: (...a: unknown[]) => DoctorRun(...a) },
}));

const SidebarProjects = (await import("./SidebarProjects.svelte")).default;
const { store } = await import("$lib/store.svelte");
const { nav } = await import("$lib/nav.svelte");
const { confirm } = await import("$lib/confirm.svelte");

type ProjectInfo = (typeof store.projects)[number];

function fakeProject(over: Partial<ProjectInfo> = {}): ProjectInfo {
  return {
    name: "lola",
    label: "",
    path: "/tmp/lola",
    repo: "",
    defaultBranch: "main",
    agent: "claude",
    agentBin: "claude",
    agentOk: true,
    pathOk: true,
    repoConfigured: false,
    pollCount: 0,
    pollsEnabled: 0,
    sessions: 0,
    liveCounted: 0,
    needsYou: 0,
    ciRed: 0,
    openPrs: 0,
    ...over,
  } as ProjectInfo;
}

describe("SidebarProjects", () => {
  beforeEach(() => {
    cleanup();
    localStorage.removeItem("lola.sidebar.collapsed-stacks");
    vi.clearAllMocks();
    AddGroup.mockResolvedValue("clients");
    RemoveGroup.mockResolvedValue(undefined);
    RemoveProject.mockResolvedValue(undefined);
    RenameGroup.mockResolvedValue(undefined);
    SetGroupsCollapsed.mockResolvedValue(undefined);
    SetProjectLayout.mockResolvedValue(undefined);
    CreateStack.mockResolvedValue("nori");
    SetProjectStack.mockResolvedValue(undefined);
    store.alive = true;
    store.projects = [fakeProject(), fakeProject({ name: "okane", group: "clients" })];
    store.groups = [{ name: "clients", label: "Clients", position: 1 }];
    store.status = null;
    confirm.cancel();
    nav.closeOverlay();
    nav.scoped = false;
    nav.project = "";
    nav.view = "cockpit";
  });

  it("filters the sessions beside it in Code mode and keeps the selection on a second click", async () => {
    render(SidebarProjects);
    expect(screen.queryByRole("button", { name: "All sessions" })).not.toBeInTheDocument();
    const row = screen.getByRole("button", { name: "lola" });
    await fireEvent.click(row);
    expect(nav.view).toBe("cockpit");
    expect(nav.scoped).toBe(true);
    expect(nav.project).toBe("lola");
    expect(row).toHaveAttribute("aria-current", "true");
    await fireEvent.click(row);
    expect(nav.scoped).toBe(true);
    expect(nav.project).toBe("lola");
    expect(row).toHaveAttribute("aria-current", "true");
  });

  it("opens the Git workspace for a project in Git mode", async () => {
    nav.goGit("okane");
    render(SidebarProjects);
    expect(screen.queryByRole("button", { name: "All sessions" })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "lola" }));
    expect(nav.view).toBe("detail");
    expect(nav.inGit).toBe(true);
    expect(nav.project).toBe("lola");
    expect(nav.scoped).toBe(false);
  });

  it("offers one session form and a dev preview for the right-clicked project", async () => {
    render(SidebarProjects);
    await fireEvent.contextMenu(screen.getByRole("button", { name: "lola" }));
    expect(screen.getByRole("menuitem", { name: "New session…" })).toBeEnabled();
    expect(screen.queryByRole("menuitem", { name: "New worktree session…" })).toBeNull();
    await fireEvent.click(screen.getByRole("menuitem", { name: "Start dev and preview…" }));
    expect([nav.overlay, nav.overlayProject]).toEqual(["dev-preview", "lola"]);
    nav.closeOverlay();
  });

  it("leads with the session shortcuts and targets the clicked project instead of the filter", async () => {
    store.projects[0].repoConfigured = true;
    nav.goCockpit("okane");
    render(SidebarProjects);
    await fireEvent.contextMenu(screen.getByRole("button", { name: "lola" }));
    const rows = screen.getAllByRole("menuitem");
    expect(rows.slice(0, 4).map(row => row.textContent?.trim())).toEqual([
      "New session…", "Pull requests…", "Start a ticket…", "Project shell",
    ]);
    expect(screen.queryByRole("menuitem", { name: /Goals|Broadcast|Lessons|Remove project/ })).toBeNull();
    await fireEvent.click(screen.getByRole("menuitem", { name: "Pull requests…" }));
    expect([nav.view, nav.project]).toEqual(["prpicker", "lola"]);
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("starts a session on the clicked row and offers its stack's repositories for PRs", async () => {
    store.projects = stackProjects().map(p => ({ ...p, repoConfigured: !!p.path }));
    nav.goCockpit("lola");
    render(SidebarProjects);
    await fireEvent.contextMenu(screen.getByRole("button", { name: "web" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "New session…" }));
    expect([nav.overlay, nav.overlayProject]).toEqual(["newsession", "web"]);
    nav.closeOverlay();
    await fireEvent.contextMenu(screen.getByRole("button", { name: "nori" }));
    expect(screen.queryByRole("menuitem", { name: "Start dev and preview…" })).toBeNull();
    await fireEvent.click(screen.getByRole("menuitem", { name: "Pull requests…" }));
    expect([nav.view, nav.project]).toEqual(["prpicker", "web"]);
  });

  it("navigates project actions by keyboard and returns focus to the row", async () => {
    render(SidebarProjects);
    const trigger = screen.getByRole("button", { name: "lola actions" });
    await fireEvent.click(trigger);
    const first = screen.getByRole("menuitem", { name: "New session…" });
    expect(first).toHaveFocus();
    await fireEvent.keyDown(first, { key: "ArrowDown" });
    expect(screen.getByRole("menuitem", { name: "Start a ticket…" })).toHaveFocus();
    await fireEvent.click(screen.getByRole("menuitem", { name: "More actions" }));
    expect(screen.getByRole("menuitem", { name: "Goals" })).toHaveFocus();
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.getByRole("menuitem", { name: "New session…" })).toHaveFocus();
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(trigger).toHaveFocus();
    expect(screen.queryByRole("menu")).toBeNull();
  });

  it("keeps workspace tools reachable for the clicked project", async () => {
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "lola" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Lessons" }));
    expect([nav.overlay, nav.overlayProject]).toEqual(["knowledge", "lola"]);
  });

  it("opens the stack’s sessions in Code when selected from Git", async () => {
    store.projects = stackProjects();
    nav.goGit("lola");
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "nori" }));
    expect(nav.inGit).toBe(false);
    expect(nav.view).toBe("cockpit");
    expect(nav.scopeNames).toEqual(["nori"]);
    expect(nav.project).toBe("nori");
  });

  it("adds through a MENU, not straight into the project form", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Project options" }));
    expect(nav.overlay).toBeNull();
    expect(screen.getByRole("menuitem", { name: "New project" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "New group" })).toBeInTheDocument();
  });

  it("opens the project form from the menu", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Project options" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "New project" }));
    expect(nav.overlay).toBe("project");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("offers creation actions when right-clicking empty project space", async () => {
    render(SidebarProjects);
    await fireEvent.contextMenu(screen.getByRole("navigation", { name: "Projects" }), { clientX: 160, clientY: 600 });
    expect(screen.getByRole("menuitem", { name: "New project" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "New group" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "New stack" })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("menuitem", { name: "New project" }));
    expect(nav.overlay).toBe("project");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
  });

  it("keeps project row menus and the search field's native context menu", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Filter projects" }));
    await fireEvent.contextMenu(screen.getByLabelText("Search projects"));
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    await fireEvent.contextMenu(screen.getByRole("button", { name: "lola" }));
    expect(screen.getByRole("menuitem", { name: "Edit project" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "New project" })).not.toBeInTheDocument();
  });

  it("dismisses the background context menu with Escape", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Filter projects" }));
    await fireEvent.contextMenu(screen.getByRole("navigation", { name: "Projects" }));
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Search projects")).toHaveFocus();
  });

  it("Escape clears the project search, then closes it and returns to its button", async () => {
    render(SidebarProjects);
    const button = screen.getByRole("button", { name: "Filter projects" });
    await fireEvent.click(button);
    const field = screen.getByLabelText("Search projects");
    await fireEvent.input(field, { target: { value: "zzz" } });
    expect(screen.getByText("No matching projects")).toBeInTheDocument();
    await fireEvent.keyDown(field, { key: "Escape" });
    expect(field).toHaveValue("");
    expect(screen.getByRole("button", { name: "lola" })).toBeInTheDocument();
    await fireEvent.keyDown(field, { key: "Escape" });
    expect(screen.queryByLabelText("Search projects")).toBeNull();
    await waitFor(() => expect(button).toHaveFocus());
  });

  it("offers no setup while the daemon is down, because the projects are unknown", () => {
    Object.assign(store, { projects: [], groups: [], connected: true, alive: false });
    render(SidebarProjects);
    expect(screen.getByText("Projects show here once the daemon runs.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Add project" })).toBeNull();
  });

  it("creates a group from the menu's dialog", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Project options" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "New group" }));
    const input = within(screen.getByRole("dialog")).getByRole("textbox");
    await fireEvent.input(input, { target: { value: "Clients" } });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));
    expect(AddGroup).toHaveBeenCalledWith("Clients");
  });

  it("renders a group header with its member count and its members under it", () => {
    render(SidebarProjects);
    // The count rides the accessible name: the header announces "Clients 1".
    const header = screen.getByRole("button", { name: "Clients 1" });
    expect(header).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "okane" })).toBeInTheDocument();
  });

  it("draws an empty group rather than hiding it", () => {
    // A folder is created BEFORE anything is dragged into it, so an empty one
    // that did not render could never receive a project.
    store.projects = [fakeProject()];
    render(SidebarProjects);
    expect(screen.getByRole("button", { name: "Clients 0" })).toBeInTheDocument();
  });

  it("toggles immediately through a stale snapshot and saves rapid clicks in order", async () => {
    let finish!: () => void;
    SetGroupsCollapsed.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve; }));
    render(SidebarProjects);
    const header = screen.getByRole("button", { name: "Clients 1" });
    await fireEvent.click(header);
    store.groups = [{ name: "clients", label: "Clients", position: 1, collapsed: false }];
    await tick();
    expect(header).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "okane" })).toBeNull();
    await fireEvent.click(header);
    expect(header).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "okane" })).toBeInTheDocument();
    expect(SetGroupsCollapsed).toHaveBeenCalledExactlyOnceWith(["clients"], true);
    finish();
    await waitFor(() => expect(SetGroupsCollapsed).toHaveBeenLastCalledWith(["clients"], false));
    expect(header).toHaveAttribute("aria-expanded", "true");
  });

  it("restores the group and reports a failed disclosure save", async () => {
    SetGroupsCollapsed.mockRejectedValueOnce(new Error("Could not save config"));
    render(SidebarProjects);
    const header = screen.getByRole("button", { name: "Clients 1" });
    await fireEvent.click(header);
    await waitFor(() => expect(header).toHaveAttribute("aria-expanded", "true"));
    expect(store.flash?.text).toContain("Could not save config");
  });

  it("keeps a pending collapse when the group is reordered", async () => {
    let finish!: () => void;
    SetGroupsCollapsed.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve; }));
    render(SidebarProjects);
    const header = screen.getByRole("button", { name: "Clients 1" });
    await fireEvent.click(header);
    await fireEvent.keyDown(header, { key: "ArrowUp", altKey: true });
    expect(SetProjectLayout).not.toHaveBeenCalled();
    finish();
    await waitFor(() => expect(SetProjectLayout).toHaveBeenCalledWith(expect.objectContaining({
      groups: [{ name: "clients", label: "Clients", position: 0, collapsed: true }],
    })));
  });

  it.each([false, true])("opens a new project in the clicked group when collapsed is %s", async (collapsed) => {
    store.groups = [{ name: "clients", label: "Clients", position: 1, collapsed }];
    render(SidebarProjects);
    const header = screen.getByRole("button", { name: "Clients 1" });
    expect(await fireEvent.contextMenu(header)).toBe(false);
    expect(SetGroupsCollapsed).not.toHaveBeenCalled();
    const menu = screen.getByRole("menu", { name: "Clients actions" });
    expect(within(menu).getAllByRole("menuitem")).toHaveLength(3);
    await fireEvent.click(within(menu).getByRole("menuitem", { name: "Add project" }));
    expect(nav.overlay).toBe("project");
    expect(nav.overlayProject).toBe("");
    expect(nav.newProjectGroup).toBe("clients");
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    nav.closeOverlay();
    expect(nav.newProjectGroup).toBe("");
  });

  it("opens the group menu from the keyboard and returns focus on Escape", async () => {
    render(SidebarProjects);
    const header = screen.getByRole("button", { name: "Clients 1" });
    await fireEvent.keyDown(header, { key: "F10", shiftKey: true });
    expect(screen.getByRole("menuitem", { name: "Add project" })).toHaveFocus();
    await fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(screen.getByRole("menuitem", { name: "Add projects from folder…" })).toHaveFocus();
    await fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(screen.getByRole("menuitem", { name: "Remove group…" })).toHaveFocus();
    await fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(header).toHaveFocus();
  });

  it("hides a collapsed group's members", () => {
    store.groups = [{ name: "clients", label: "Clients", position: 1, collapsed: true }];
    render(SidebarProjects);
    expect(screen.getByRole("button", { name: "Clients 1" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "okane" })).not.toBeInTheDocument();
  });

  it.each(["button", "menu"] as const)("confirms group removal from the %s and says the projects survive", async (via) => {
    render(SidebarProjects);
    if (via === "menu") {
      await fireEvent.contextMenu(screen.getByRole("button", { name: "Clients 1" }));
      await fireEvent.click(screen.getByRole("menuitem", { name: "Remove group…" }));
    } else await fireEvent.click(screen.getByRole("button", { name: "Remove Clients" }));
    expect(RemoveGroup).not.toHaveBeenCalled();
    expect(confirm.request?.title).toBe("Remove group?");
    expect(confirm.request?.detail).toMatch(/nothing is deleted/);
    confirm.accept();
    expect(RemoveGroup).toHaveBeenCalledWith("clients");
  });

  it("renames a group through the same dialog, seeded with its label", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Rename Clients" }));
    const input = within(screen.getByRole("dialog")).getByRole("textbox") as HTMLInputElement;
    expect(input.value).toBe("Clients");
    await fireEvent.input(input, { target: { value: "Client Work" } });
    await fireEvent.click(screen.getByRole("button", { name: "Rename" }));
    expect(RenameGroup).toHaveBeenCalledWith("clients", "Client Work");
  });

  it("reorders a project with alt+arrow, sending the WHOLE arrangement", async () => {
    // The keyboard path is not a convenience: the pointer drag is the only other
    // way to arrange the sidebar, so without it the feature is mouse-only.
    store.projects = [fakeProject(), fakeProject({ name: "nori" })];
    store.groups = [];
    render(SidebarProjects);
    const row = screen.getByRole("button", { name: "nori" });
    await fireEvent.keyDown(row, { key: "ArrowUp", altKey: true });
    expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [],
      projects: [
        { name: "nori", group: "" },
        { name: "lola", group: "" },
      ],
    });
  });

  it("writes nothing when alt+arrow would move past the end", async () => {
    store.projects = [fakeProject(), fakeProject({ name: "nori" })];
    store.groups = [];
    render(SidebarProjects);
    await fireEvent.keyDown(screen.getByRole("button", { name: "lola" }), { key: "ArrowUp", altKey: true });
    expect(SetProjectLayout).not.toHaveBeenCalled();
  });

  it("leaves a bare arrow key to normal navigation", async () => {
    store.groups = [];
    render(SidebarProjects);
    await fireEvent.keyDown(screen.getByRole("button", { name: "lola" }), { key: "ArrowUp" });
    expect(SetProjectLayout).not.toHaveBeenCalled();
  });

  it("reorders groups with alt+arrow", async () => {
    store.projects = [];
    store.groups = [
      { name: "clients", label: "Clients", position: 0 },
      { name: "internal", position: 1 },
    ];
    render(SidebarProjects);
    await fireEvent.keyDown(screen.getByRole("button", { name: "internal 0" }), { key: "ArrowUp", altKey: true });
    expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [
        { name: "internal", label: "", position: 0, collapsed: false },
        { name: "clients", label: "Clients", position: 1, collapsed: false },
      ],
      projects: [],
    });
  });

  // jsdom implements no PointerEvent, so fireEvent.pointerDown synthesizes a
  // bare Event and DROPS button/clientX/clientY — a drag fired that way never
  // starts (the handler bails on `button !== 0`) and the test passes vacuously.
  // A MouseEvent under the pointer event's name carries every field the handler
  // actually reads.
  function pointer(el: EventTarget, type: string, init: MouseEventInit = {}) {
    el.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, ...init }));
  }

  // jsdom has no layout either, so a drag test has to supply the geometry the
  // resolver reads. Stubbing it is what makes the WHOLE path testable — resolve → re-base
  // onto post-lift coordinates → move → payload — which is exactly where the
  // "downward drags land one row too far" bug lived.
  function stubRect(el: Element, top: number, height: number) {
    Object.defineProperty(el, "getBoundingClientRect", {
      configurable: true,
      value: () => ({ top, bottom: top + height, height, left: 0, right: 200, width: 200, x: 0, y: top }),
    });
  }

  const ROW_H = 28;

  it("drags a project down past its neighbour and lands it THERE, not past it", async () => {
    // THREE rows, dropping into the MIDDLE gap. With two, a downward drag can
    // only end at the tail, where clamping quietly absorbs an off-by-one — the
    // shape of this test is what makes it able to fail.
    store.projects = [fakeProject(), fakeProject({ name: "nori" }), fakeProject({ name: "okane" })];
    store.groups = [];
    const { container } = render(SidebarProjects);
    const tops = Array.from(container.querySelectorAll("[data-toprow]"));
    tops.forEach((el, i) => stubRect(el, i * ROW_H, ROW_H));

    pointer(screen.getByRole("button", { name: "lola" }), "pointerdown", { button: 0, clientX: 0, clientY: 4 });
    // Past nori's midpoint (28..56, middle 42) but short of okane's (56..84,
    // middle 70): the indicator sits between them, and so must the row.
    pointer(window, "pointermove", { clientX: 0, clientY: 50 });
    pointer(window, "pointerup");
    await tick();

    expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [],
      projects: [
        { name: "nori", group: "" },
        { name: "lola", group: "" },
        { name: "okane", group: "" },
      ],
    });
  });

  it("files a project into the folder its row is dropped on", async () => {
    store.projects = [fakeProject(), fakeProject({ name: "nori" })];
    store.groups = [{ name: "clients", label: "Clients", position: 2 }];
    const { container } = render(SidebarProjects);
    const tops = Array.from(container.querySelectorAll("[data-toprow]"));
    tops.forEach((el, i) => stubRect(el, i * ROW_H, ROW_H));
    // The folder's own header is the drop target; its (empty) member list keeps
    // jsdom's zero-height rect, which the resolver skips.
    const head = container.querySelector("[data-head]")!;
    stubRect(head, 2 * ROW_H, ROW_H);

    pointer(screen.getByRole("button", { name: "lola" }), "pointerdown", { button: 0, clientX: 0, clientY: 4 });
    // The MIDDLE of the folder row — its edges would be the gaps either side.
    pointer(window, "pointermove", { clientX: 0, clientY: 2 * ROW_H + ROW_H / 2 });
    pointer(window, "pointerup");
    await tick();

    expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [{ name: "clients", label: "Clients", position: 1, collapsed: false }],
      projects: [
        { name: "nori", group: "" },
        { name: "lola", group: "clients" },
      ],
    });
  });

  it("writes nothing when a drag ends where it started", async () => {
    store.projects = [fakeProject(), fakeProject({ name: "nori" })];
    store.groups = [];
    const { container } = render(SidebarProjects);
    Array.from(container.querySelectorAll("[data-toprow]")).forEach((el, i) => stubRect(el, i * ROW_H, ROW_H));

    pointer(screen.getByRole("button", { name: "lola" }), "pointerdown", { button: 0, clientX: 0, clientY: 4 });
    pointer(window, "pointermove", { clientX: 0, clientY: 10 });
    pointer(window, "pointerup");
    await tick();
    expect(SetProjectLayout).not.toHaveBeenCalled();
  });

  it("dismisses the add menu on Escape and returns focus to the trigger", async () => {
    render(SidebarProjects);
    const trigger = screen.getByRole("button", { name: "Project options" });
    await fireEvent.click(trigger);
    expect(screen.getByRole("menu")).toBeInTheDocument();
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(document.activeElement).toBe(trigger);
  });

  it("abandons a drag on pointercancel without writing anything", async () => {
    // The OS can take the pointer away (a gesture, a system dialog) and no
    // pointerup follows; the half-drag must not survive into the next move.
    const { container } = render(SidebarProjects);
    Array.from(container.querySelectorAll("[data-toprow]")).forEach((el, i) => stubRect(el, i * ROW_H, ROW_H));
    pointer(screen.getByRole("button", { name: "lola" }), "pointerdown", { button: 0, clientX: 0, clientY: 4 });
    pointer(window, "pointermove", { clientX: 0, clientY: 50 }); // a real drag, past the threshold
    pointer(window, "pointercancel");
    pointer(window, "pointerup");
    pointer(window, "pointermove", { clientX: 0, clientY: 400 });
    await tick();
    expect(SetProjectLayout).not.toHaveBeenCalled();
  });

  it("files a project into a folder with alt+right and back out with alt+left", async () => {
    // The project form deliberately has no group field, so this is the only
    // pointer-free way to file a project — losing it makes the feature
    // mouse-only.
    store.projects = [fakeProject(), fakeProject({ name: "nori" })];
    store.groups = [{ name: "clients", label: "Clients", position: 1 }];
    render(SidebarProjects);
    await fireEvent.keyDown(screen.getByRole("button", { name: "nori" }), { key: "ArrowRight", altKey: true });
    expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [{ name: "clients", label: "Clients", position: 1, collapsed: false }],
      projects: [
        { name: "lola", group: "" },
        { name: "nori", group: "clients" },
      ],
    });

    vi.clearAllMocks();
    SetProjectLayout.mockResolvedValue(undefined);
    cleanup();
    store.projects = [fakeProject(), fakeProject({ name: "nori", group: "clients" })];
    render(SidebarProjects);
    await fireEvent.keyDown(screen.getByRole("button", { name: "nori" }), { key: "ArrowLeft", altKey: true });
    await waitFor(() => expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [{ name: "clients", label: "Clients", position: 1, collapsed: false }],
      projects: [
        { name: "lola", group: "" },
        { name: "nori", group: "" },
      ],
    }));
  });

  it("draws a folder among the projects, not in a section below them", () => {
    store.projects = [fakeProject(), fakeProject({ name: "nori" })];
    store.groups = [{ name: "clients", label: "Clients", position: 1 }];
    const { container } = render(SidebarProjects);
    const rows = Array.from(container.querySelectorAll("[data-toprow]"));
    // The folder is a top-level row BETWEEN the two projects, not a section
    // under them — the whole point of the panel's shape.
    expect(rows.map((r) => r.getAttribute("data-group"))).toEqual([null, "clients", null]);
    expect(rows[0].textContent).toContain("lola");
    expect(rows[2].textContent).toContain("nori");
  });

  it("keeps the empty state only while there is neither a project nor a group", () => {
    store.projects = [];
    store.groups = [];
    render(SidebarProjects);
    expect(screen.getByRole("region", { name: "Get started" })).toBeInTheDocument();

    cleanup();
    store.groups = [{ name: "clients", label: "Clients", position: 0 }];
    render(SidebarProjects);
    expect(screen.queryByRole("region", { name: "Get started" })).not.toBeInTheDocument();
  });

  // The checklist needs more room than this column has: SessionsEmpty shows it.
  it("offers only Add project when empty", async () => {
    store.projects = [];
    store.groups = [];
    render(SidebarProjects);
    expect(screen.queryByRole("region", { name: "Setup checklist" })).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Add project" }));
    expect(nav.overlay).toBe("project");
    expect(nav.overlayProject).toBe("");
    nav.closeOverlay();
  });

  it("keeps the checklist above the list while no project picks up issues", async () => {
    store.groups = [];
    store.connected = true;
    store.projects = [fakeProject({ pollsEnabled: 0 })];
    render(SidebarProjects);
    expect(await screen.findByRole("list", { name: "Setup checklist" })).toBeInTheDocument();

    cleanup();
    store.projects = [fakeProject({ pollsEnabled: 1 })];
    render(SidebarProjects);
    expect(screen.queryByText("Setup checklist")).not.toBeInTheDocument();
    store.connected = false;
  });

  // A Mac that only takes hub chores or manual sessions never polls: polling
  // alone must not keep the checklist (and its frame) up for good.
  it("hides the checklist when only polling is left", async () => {
    const ok = (name: string) => ({ id: name, name, ok: true, detail: "", critical: false });
    DoctorRun.mockResolvedValueOnce({
      results: [ok("tmux"), ok("git"), ok("gh"), ok("gh auth"), ok("claude"), ok("linear api key"),
        { id: "polling", name: "polling", ok: false, detail: "", critical: false, fix: "enable_poll" }],
      summary: "", ok: false,
    });
    store.groups = [];
    store.connected = true;
    store.projects = [fakeProject({ pollsEnabled: 0 })];
    const { container } = render(SidebarProjects);
    await waitFor(() => expect(DoctorRun).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByText("Setup checklist")).not.toBeInTheDocument());
    expect(container.querySelector(".border-dashed")).toBeNull();
    store.connected = false;
  });

  // --- stacks -------------------------------------------------------------------

  const stackProjects = () => [
    fakeProject(),
    fakeProject({ name: "nori", kind: "stack", path: "" }),
    fakeProject({ name: "web", stack: "nori", group: "clients" }),
  ];

  it("collapses groups and nested stacks in one save while keeping favorites available", async () => {
    store.projects = stackProjects().map(p => p.name === "nori" ? { ...p, group: "clients" } : p);
    store.groups = [...store.groups, { name: "internal", label: "Internal", position: 0 }];
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "web actions" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Add to Favorites" }));
    const options = screen.getByRole("button", { name: "Project options" });
    await fireEvent.click(options);
    await fireEvent.click(screen.getByRole("menuitem", { name: "Collapse all" }));
    expect(SetGroupsCollapsed).toHaveBeenCalledExactlyOnceWith(["clients", "internal"], true);
    expect(screen.getByRole("button", { name: "Clients 1" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("button", { name: "Internal 0" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getAllByRole("button", { name: "web" })).toHaveLength(1);
    await fireEvent.click(options);
    expect(screen.getByRole("menuitem", { name: "Collapse all" })).toBeDisabled();
    await fireEvent.keyDown(window, { key: "Escape" });
    await fireEvent.click(screen.getByRole("button", { name: "Clients 1" }));
    expect(screen.getByRole("button", { name: "Expand nori" })).toHaveAttribute("aria-expanded", "false");
    await fireEvent.click(within(screen.getByRole("region", { name: "Favorites" })).getByRole("button", { name: "web actions" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove from Favorites" }));
  });

  it("opens a favorite from a folded stack and removes the shortcut independently", async () => {
    store.projects = stackProjects();
    render(SidebarProjects);
    expect(screen.queryByRole("region", { name: "Favorites" })).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "web actions" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Add to Favorites" }));
    const favorites = within(screen.getByRole("region", { name: "Favorites" }));
    expect(favorites.getByRole("button", { name: "web" })).toBeInTheDocument();
    expect(JSON.parse(localStorage.getItem("lola.sidebar.favorite-projects")!)).toEqual(["web"]);
    expect(screen.getAllByRole("button", { name: "web" })).toHaveLength(2);

    await fireEvent.click(screen.getByRole("button", { name: "Filter projects" }));
    await fireEvent.input(screen.getByLabelText("Search projects"), { target: { value: "web" } });
    expect(screen.getAllByRole("button", { name: "web" })).toHaveLength(1);
    await fireEvent.click(screen.getByRole("button", { name: "Clear project search" }));
    await fireEvent.click(screen.getByRole("button", { name: "Collapse nori" }));
    expect(screen.getAllByRole("button", { name: "web" })).toHaveLength(1);
    const shortcut = within(screen.getByRole("region", { name: "Favorites" })).getByRole("button", { name: "web" });
    await fireEvent.click(shortcut);
    expect(nav.scopeNames).toEqual(["web"]);
    await fireEvent.contextMenu(shortcut);
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove from Favorites" }));
    expect(screen.queryByRole("region", { name: "Favorites" })).toBeNull();
    await fireEvent.click(screen.getByRole("button", { name: "Expand nori" }));
    expect(screen.getByRole("button", { name: "web" })).toBeInTheDocument();
    expect(SetProjectLayout).not.toHaveBeenCalled();
    expect(SetProjectStack).not.toHaveBeenCalled();
  });

  it("creates a stack from the project menu and opens its form", async () => {
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Project options" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "New stack" }));
    await fireEvent.input(within(screen.getByRole("dialog")).getByRole("textbox"), { target: { value: "Nori" } });
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await tick();
    await tick();
    expect(CreateStack).toHaveBeenCalledWith("Nori");
    expect(nav.overlay).toBe("project");
  });

  it("creates a stack from a parent folder with the apps left checked", async () => {
    PickFolder.mockResolvedValue("/src/nori");
    const apps = [
      { path: "/src/nori/api", label: "Api", repo: "acme/api", defaultBranch: "main", project: "", blocked: "" },
      { path: "/src/nori/web", label: "Web", repo: "acme/web", defaultBranch: "main", project: "web", blocked: "" },
      { path: "/src/nori/old", label: "Old", repo: "", defaultBranch: "", project: "old", blocked: "already in stack Other" },
      { path: "/src/nori/docs", label: "Docs", repo: "", defaultBranch: "main", project: "", blocked: "" },
    ];
    ScanStackFolder.mockResolvedValue({ path: "/src/nori", suggestedLabel: "Nori", apps });
    CreateStackFromFolder.mockResolvedValue("nori");
    render(SidebarProjects);
    await fireEvent.click(screen.getByRole("button", { name: "Project options" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "New stack" }));
    await fireEvent.click(screen.getByRole("button", { name: "Choose parent folder…" }));
    await vi.waitFor(() => expect(screen.getByRole("list", { name: "Apps in folder" })).toBeInTheDocument());
    const dialog = screen.getByRole("dialog");
    // The name is suggested from the folder.
    expect((within(dialog).getByRole("textbox") as HTMLInputElement).value).toBe("Nori");
    expect(within(dialog).getByText("joins existing project")).toBeInTheDocument();
    const old = within(dialog).getByRole("checkbox", { name: "Include Old" }) as HTMLInputElement;
    expect(old.disabled).toBe(true);
    expect(old.checked).toBe(false);
    await fireEvent.click(within(dialog).getByRole("checkbox", { name: "Include Docs" }));
    expect(within(dialog).getByText("2 of 4 included")).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await tick();
    await tick();
    expect(CreateStack).not.toHaveBeenCalled();
    expect(CreateStackFromFolder).toHaveBeenCalledTimes(1);
    const [label, sent] = CreateStackFromFolder.mock.calls[0];
    expect(label).toBe("Nori");
    expect(sent.map((a: { path: string }) => a.path)).toEqual(["/src/nori/api", "/src/nori/web"]);
    expect(nav.overlay).toBe("project");
  });

  it.each(["", "clients"])("adds only selected new repositories to destination %j", async group => {
    PickFolder.mockResolvedValue("/src");
    ScanProjectFolder.mockResolvedValue({ path: "/src", apps: [
      { path: "/src/api", label: "API" }, { path: "/src/web", label: "Web" },
      { path: "/src/lola", label: "Lola", blocked: "Already added" },
    ] });
    AddProjectsFromFolder.mockResolvedValue(1);
    render(SidebarProjects);
    if (group) await fireEvent.contextMenu(screen.getByRole("button", { name: "Clients 1" }));
    else await fireEvent.click(screen.getByRole("button", { name: "Project options" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Add projects from folder…" }));
    const dialog = within(screen.getByRole("dialog", { name: group ? "Add projects to Clients" : "Add projects from folder" }));
    const api = await dialog.findByRole("checkbox", { name: "Include API" });
    const web = dialog.getByRole("checkbox", { name: "Include Web" });
    expect(api).toBeChecked();
    expect(web).toBeChecked();
    const existing = dialog.getByRole("checkbox", { name: "Include Lola" });
    expect(existing).toBeDisabled();
    const all = dialog.getByRole("button", { name: "Select all repositories" });
    const none = dialog.getByRole("button", { name: "Deselect all repositories" });
    expect(all).toBeDisabled();
    await fireEvent.click(none);
    expect(none).toBeDisabled();
    expect(web).not.toBeChecked();
    expect(api).not.toBeChecked();
    expect(dialog.getByRole("button", { name: "Add 0 projects" })).toBeDisabled();
    await fireEvent.click(all);
    expect(all).toBeDisabled();
    expect(api).toBeChecked();
    expect(web).toBeChecked();
    expect(existing).not.toBeChecked();
    await fireEvent.click(web);
    await fireEvent.click(dialog.getByRole("button", { name: "Add 1 project" }));
    expect(AddProjectsFromFolder).toHaveBeenCalledWith(group, ["/src/api"]);
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("nests a stack's members under it, whatever their folder", () => {
    store.projects = stackProjects();
    const { container } = render(SidebarProjects);
    const tops = Array.from(container.querySelectorAll("[data-toprow]"));
    // web names the "clients" folder but is drawn under nori, so the folder is empty.
    expect(screen.getByRole("button", { name: "Clients 0" })).toBeInTheDocument();
    const nori = tops.find((t) => t.querySelector("[data-stack-head='nori']"))!;
    expect(nori.querySelector("[data-stack-members='nori']")!.textContent).toContain("web");
  });

  it("folds a stack from its existing row and remembers it when the sidebar reopens", async () => {
    store.projects = stackProjects();
    const { unmount } = render(SidebarProjects);
    const header = () => screen.getByRole("button", { name: /^(Expand|Collapse) nori$/ });
    expect(header()).toHaveAttribute("aria-expanded", "true");
    await fireEvent.click(header());
    expect(header()).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: "web" })).toBeNull();
    expect(nav.project).toBe("");
    unmount();
    render(SidebarProjects);
    expect(header()).toHaveAttribute("aria-expanded", "false");
    await fireEvent.click(header());
    expect(screen.getByRole("button", { name: "web" })).toBeInTheDocument();
  });

  it("shows stack members using their stack's polling status, not their inactive own poll", async () => {
    store.projects = stackProjects();
    const polls = (enabled: boolean, lastError = '') => ({ polls: [
      { name: 'nori', enabled, lastError },
      { name: 'web', enabled: false, lastError: 'old standalone error' },
    ] }) as NonNullable<typeof store.status>;
    store.status = polls(true);
    render(SidebarProjects);
    const row = screen.getByRole('button', {name:'web'}).parentElement!;
    expect(row).toHaveAttribute('title', 'Part of nori · Polling is on');
    expect(row.querySelector('.text-bad')).toBeNull();
    store.status = polls(false);
    await tick();
    expect(row).toHaveAttribute('title', 'Part of nori · Polling is paused');
    expect(row.querySelector('.text-bad')).toBeNull();
    store.status = polls(true, 'Cannot reach Linear');
    await tick();
    expect(row).toHaveAttribute('title', 'Part of nori · Polling fails: Cannot reach Linear');
    expect(row.querySelector('.text-bad svg')).toHaveClass('lucide-circle-dot');
    store.status = null;
    await tick();
    expect(row).toHaveAttribute('title', 'Part of nori · Polling status unavailable');
    expect(row.querySelector('.text-bad')).toBeNull();
  });

  it("asks before adding a project to the stack its row is dropped on", async () => {
    store.projects = stackProjects();
    store.groups = [];
    const { container } = render(SidebarProjects);
    Array.from(container.querySelectorAll("[data-toprow]")).forEach((el, i) => stubRect(el, i * ROW_H * 2, ROW_H));
    stubRect(container.querySelector("[data-stack-head='nori']")!, 2 * ROW_H, ROW_H);

    pointer(screen.getByRole("button", { name: "lola" }), "pointerdown", { button: 0, clientX: 0, clientY: 4 });
    pointer(window, "pointermove", { clientX: 0, clientY: 2 * ROW_H + ROW_H / 2 });
    pointer(window, "pointerup");
    await tick();

    expect(SetProjectLayout).not.toHaveBeenCalled();
    expect(SetProjectStack).not.toHaveBeenCalled();
    expect(confirm.request?.subject).toBe("lola → nori");
    expect(confirm.request?.detail).toMatch(/kept but ignored/);
    confirm.accept();
    expect(SetProjectStack).toHaveBeenCalledWith("lola", "nori");
  });

  it("asks before taking a member out when it is dropped outside its stack", async () => {
    store.projects = stackProjects();
    store.groups = [];
    const { container } = render(SidebarProjects);
    Array.from(container.querySelectorAll("[data-toprow]")).forEach((el, i) => stubRect(el, 100 + i * ROW_H, ROW_H));
    stubRect(container.querySelector("[data-stack-head='nori']")!, 100 + ROW_H, ROW_H);

    pointer(screen.getByRole("button", { name: "web" }), "pointerdown", { button: 0, clientX: 0, clientY: 150 });
    pointer(window, "pointermove", { clientX: 0, clientY: 0 }); // above everything: top gap 0
    pointer(window, "pointerup");
    await tick();

    expect(confirm.request?.subject).toBe("web ← nori");
    confirm.accept();
    expect(SetProjectStack).toHaveBeenCalledWith("web", "");
    // Then placed where it was dropped (the top level).
    await vi.waitFor(() => expect(SetProjectLayout).toHaveBeenCalled());
    expect(SetProjectLayout).toHaveBeenCalledWith({
      groups: [],
      projects: [
        { name: "web", group: "" },
        { name: "lola", group: "" },
        { name: "nori", group: "" },
      ],
    });
  });

  async function moreActions(row: HTMLElement) {
    await fireEvent.contextMenu(row);
    await fireEvent.click(screen.getByRole("menuitem", { name: "More actions" }));
  }

  it("offers stack membership on a project row's context menu", async () => {
    store.projects = stackProjects();
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "lola" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Add to stack…" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "nori" }));
    expect(confirm.request?.subject).toBe("lola → nori");

    confirm.cancel();
    await moreActions(screen.getByRole("button", { name: "web" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove from stack" }));
    expect(confirm.request?.subject).toBe("web ← nori");
    confirm.accept();
    expect(SetProjectStack).toHaveBeenCalledWith("web", "");
  });

  it("adds a project to a stack from the stack row's context menu", async () => {
    store.projects = stackProjects();
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "nori" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Add project…" }));
    // Only projects outside every stack are offered.
    expect(screen.queryByRole("menuitem", { name: "web" })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("menuitem", { name: "lola" }));
    expect(confirm.request).toMatchObject({ title: "Add to stack?", subject: "lola → nori" });
    confirm.accept();
    expect(SetProjectStack).toHaveBeenCalledWith("lola", "nori");
  });

  it("confirms removal of the context-menu project by id and allows cancellation", async () => {
    store.projects = [fakeProject({ name: "lola", label: "Lola App" }), fakeProject({ name: "other" })];
    nav.project = "other";
    render(SidebarProjects);
    const openRemove = async () => {
      await moreActions(screen.getByRole("button", { name: "Lola App" }));
      await fireEvent.click(screen.getByRole("menuitem", { name: "Remove project…" }));
    };
    await openRemove();
    expect(screen.queryByRole("menu")).not.toBeInTheDocument();
    expect(confirm.request?.title).toBe("Remove project?");
    expect(confirm.request?.subject).toBe("Lola App");
    expect(RemoveProject).not.toHaveBeenCalled();
    confirm.cancel();
    expect(RemoveProject).not.toHaveBeenCalled();
    await openRemove();
    confirm.accept();
    expect(RemoveProject).toHaveBeenCalledExactlyOnceWith("lola");
  });

  it("reports a failed project removal", async () => {
    RemoveProject.mockRejectedValueOnce(new Error("Could not save config"));
    const flash = vi.spyOn(store, "setFlash");
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "lola" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove project…" }));
    confirm.accept();
    await vi.waitFor(() => expect(flash).toHaveBeenCalledWith("Error: Could not save config", "bad", undefined));
    expect(store.projectByName("lola")).toBeDefined();
    flash.mockRestore();
  });

  it("distinguishes removing a stack from removing a member's configuration", async () => {
    store.projects = stackProjects();
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "web" }));
    expect(screen.getByRole("menuitem", { name: "Remove from stack" })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove project…" }));
    expect(confirm.request?.title).toBe("Remove project?");
    confirm.accept();
    expect(RemoveProject).toHaveBeenCalledWith("web");
    expect(SetProjectStack).not.toHaveBeenCalled();

    await moreActions(screen.getByRole("button", { name: "nori" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove stack…" }));
    expect(confirm.request?.title).toBe("Remove stack?");
    expect(confirm.request?.choices?.items.every((item) => item.checked)).toBe(true);
    confirm.cancel();
  });

  it("removes a member project from lola, not only from its stack", async () => {
    store.projects = stackProjects();
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "web" }));
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove project…" }));
    expect(confirm.request?.subject).toBe("web");
    confirm.accept();
    expect(RemoveProject).toHaveBeenCalledWith("web");
  });

  it("removes a stack, keeping only the members left checked", async () => {
    store.projects = stackProjects();
    render(SidebarProjects);
    await moreActions(screen.getByRole("button", { name: "nori" }));
    expect(screen.queryByRole("menuitem", { name: "Add to stack…" })).not.toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "lola" })).not.toBeInTheDocument();
    await fireEvent.click(screen.getByRole("menuitem", { name: "Remove stack…" }));
    const items = confirm.request?.choices?.items ?? [];
    expect(items.length).toBeGreaterThan(0);
    expect(items.every((i) => i.checked)).toBe(true);
    items[0].checked = false;
    confirm.accept();
    expect(RemoveStack).toHaveBeenCalledWith("nori", items.slice(1).map((i) => i.id));
  });
});

it("searches project names, repositories and paths without changing layout", async () => {
  cleanup(); store.groups=[];
  store.projects = [fakeProject({name:"alpha", label:"Alpha Website",path:"/code/customer-a",repo:"acme/website" }), fakeProject({name:"beta",label:"Beta",path:"/code/customer-b"})];
  render(SidebarProjects);
  await fireEvent.click(screen.getByRole("button",{name:"Filter projects"}));
  await fireEvent.input(screen.getByLabelText("Search projects"),{target:{value:"customer-a"}});
  expect(screen.getByText("Alpha Website")).toBeInTheDocument();
  expect(screen.queryByText("Beta")).not.toBeInTheDocument();
  expect(screen.getByText("Path ·")).toBeInTheDocument();
  expect(screen.getByText("customer-a")).toHaveClass("text-accent-ink");
  await fireEvent.input(screen.getByLabelText("Search projects"),{target:{value:"aws"}});
  const result = screen.getByRole("list", {name:"Matching projects"});
  expect(result.textContent).toContain("Alpha Website");
  expect(Array.from(result.querySelectorAll(".text-accent-ink"), el => el.textContent).join("")).toBe("AWs");
  await fireEvent.click(screen.getByRole("button", {name:"Clear project search"}));
  expect(screen.getByLabelText("Search projects")).toHaveValue("");
  expect(screen.getByLabelText("Search projects")).toHaveFocus();
  expect(screen.queryByRole("button", {name:"Clear project search"})).not.toBeInTheDocument();
  expect(screen.getByText("Beta")).toBeInTheDocument();
});

it("adds projects to the session filter with ⌘-click and replaces it with a plain click", async () => {
  cleanup(); store.groups = [];
  store.projects = [fakeProject({ name: "alpha", label: "Alpha" }), fakeProject({ name: "beta", label: "Beta" })];
  nav.goCockpit("");
  render(SidebarProjects);
  await fireEvent.click(screen.getByRole("button", { name: "Alpha" }));
  expect(nav.scopeNames).toEqual(["alpha"]);
  await fireEvent.click(screen.getByRole("button", { name: "Beta" }), { metaKey: true });
  expect(nav.scopeNames).toEqual(["alpha", "beta"]);
  await fireEvent.click(screen.getByRole("button", { name: "Alpha" }), { metaKey: true });
  expect(nav.scopeNames).toEqual(["beta"]);
  await fireEvent.click(screen.getByRole("button", { name: "Alpha" }));
  expect(nav.scopeNames).toEqual(["alpha"]);
  await fireEvent.click(screen.getByRole("button", { name: "Alpha" }));
  expect(nav.scopeNames).toEqual(["alpha"]);
});

it("offers actions for several selected projects from a row's menu", async () => {
  cleanup(); store.groups = [];
  store.projects = [fakeProject({ name: "alpha", label: "Alpha" }), fakeProject({ name: "beta", label: "Beta" })];
  nav.goCockpit("");
  render(SidebarProjects);
  await fireEvent.click(screen.getByRole("button", { name: "Alpha" }));
  await fireEvent.click(screen.getByRole("button", { name: "Beta" }), { metaKey: true });
  await fireEvent.contextMenu(screen.getByRole("button", { name: "Beta" }));
  await fireEvent.click(screen.getByRole("menuitem", { name: "2 projects selected" }));
  await fireEvent.click(screen.getByRole("menuitem", { name: "Remove 2 projects…" }));
  expect(confirm.request?.title).toBe("Remove 2 projects?");
  expect(confirm.request?.subject).toBe("Alpha, Beta");
});
