import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, cleanup, fireEvent, waitFor, screen, within } from "@testing-library/svelte";
import { flushSync, tick } from "svelte";
import { PreviewService } from "@bindings/desktop";
import { Events } from "@wailsio/runtime";

// One Proxy per service: anything a test does not name answers null, as an old daemon's field would.
const stop = vi.hoisted(() => vi.fn());
const takeNotification = vi.hoisted(() => vi.fn().mockResolvedValue(""));
const handlers = vi.hoisted(() => new Map<string, (e: { data: unknown }) => void>());
vi.mock("@bindings/desktop", () => {
  const svc = (own: Record<string, unknown> = {}) => new Proxy(own, { get: (t, k: string) => t[k] ?? (async () => null) });
  return {
    SSHService: svc({ Timeline: async () => ({ connections: null, items: [], lastSeq: 0 }), Hosts: async () => ({ hosts: [] }) }),
    DaemonService: svc({ TakeNotificationSession: takeNotification, ReviewPackages: async () => ({ packages: [] }), Alive: async () => true, Sessions: () => new Promise(() => {}), Projects: async () => ({}), Status: async () => null }),
    ConfigService: svc({ ConfigExists: async () => true, GetTheme: async () => "" }),
    TermService: svc({ Shells: async () => [], CaptureMany: async () => ({}) }),
    TalkService: svc({ State: async () => ({ caps: {}, composer: "unknown", feedSeq: 0, health: "ok" }), Stop: stop }),
    PreviewService: svc({ Open: async () => "about:blank" }),
    DoctorService: svc(),
    LinearService: svc(),
    UpdateService: svc(),
    GoalService: svc(),
    KnowledgeService: svc(),
    ProjectGitService: svc(),
    DesktopContextService: svc(),
  };
});
vi.mock("@bindings/desktop/contextservice", () => ({Publish: vi.fn().mockResolvedValue(undefined)}));
vi.mock("@wailsio/runtime", async (orig) => ({
  ...(await orig<object>()),
  Window: {SetTitle: vi.fn().mockResolvedValue(undefined)},
  Events: { Emit: vi.fn().mockResolvedValue(true), On: (n: string, f: (e: { data: unknown }) => void) => (handlers.set(n, f), () => {}), Off: () => {} },
}));
vi.mock("$lib/components/LiveTerminal.svelte", async () => ({ default: (await import("$lib/components/ssh/TerminalStub.test.svelte")).default }));

class RO {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= RO as unknown as typeof ResizeObserver;

const { default: App } = await import("./App.svelte");
const { store } = await import("$lib/store.svelte");
const { nav } = await import("$lib/nav.svelte");
const { ssh } = await import("$lib/ssh.svelte");
const { terms, AGENT, SSH } = await import("$lib/terms.svelte");
const { preview } = await import("$lib/preview.svelte");
const { feedback } = await import("$lib/feedback.svelte");
const { confirm } = await import("$lib/confirm.svelte");
const { allTabs, closeTab } = await import("$lib/docklayout");
const { OVERVIEW_PANEL } = await import("$lib/sessionpanels");

const conn = { id: "c1", host: "prod", tier: "production", state: "connected", wheel: "agent", tabAlive: true, tab: "x-ssh-1" };
const plain = (id: string, o: Record<string, unknown> = {}) => ({ id, project: "p", title: id, tmuxName: id, worktree: "/w", agent: "claude", agentState: "idle", status: "idle", ...o });
let n = 0;
let A = "";
let B = "";

async function mount(sessions: unknown[]) {
  store.sessions = [];
  render(App);
  await tick();
  store.alive = true;
  store.configChecked = true;
  store.hasConfig = true;
  store.sessions = sessions as never;
  flushSync();
}
const press = (key: string, target: Element = document.body) => fireEvent.keyDown(target, { key, bubbles: true });
const chord = (action: string) => {
  flushSync();
  handlers.get("app:session-action")?.({ data: action });
  flushSync();
};

beforeEach(() => {
  cleanup();
  n++;
  A = `a${n}`;
  B = `b${n}`;
  nav.closeOverlay();
  nav.view = "cockpit";
  nav.focusedTerm = "";
  nav.selectedId = "";
  nav.scoped = false;
  nav.project = "";
  nav.lastGitProject = "";
  nav.triage = "";
  nav.sidebarQuery = "";
  nav.sidebarBrowsing = false;
  confirm.cancel();
  stop.mockReset().mockResolvedValue({ stopped: true });
});
afterEach(() => {
  nav.closeOverlay();
  confirm.cancel();
  cleanup();
});

describe("project workspace toolbar", () => {
  it("routes Close Tab on the original shell to its confirmation", async () => {
    await mount([plain(A, { status: "shell", agentState: "shell", location: "main" })]);
    nav.openSession(A);
    terms.select(A, AGENT);
    chord("close-tab");
    expect(confirm.request?.title).toBe("Close this shell?");
  });
  it("opens the clicked notification's session on launch and while another session is open", async () => {
    takeNotification.mockResolvedValueOnce(B);
    await mount([plain(A), plain(B)]);
    await waitFor(() => expect(nav.focusedTerm).toBe(B));
    nav.goGit("p");
    nav.openOverlay("commands");
    takeNotification.mockResolvedValueOnce(A);
    handlers.get("app:notification-click")!({ data: null });
    await waitFor(() => expect(nav.focusedTerm).toBe(A));
    expect(nav.view).toBe("cockpit");
    expect(nav.overlay).toBeNull();
  });

  it("routes native ⌘K to the palette and ⌘L to the selected result's actions", async () => {
    await mount([plain(A)]);
    chord("commands");
    expect(screen.getByRole("dialog", { name: /Search projects/ })).toBeInTheDocument();
    chord("ssh-talk");
    expect(screen.getByRole("combobox", { name: "Search for actions" })).toBeInTheDocument();
    chord("commands");
    expect(nav.overlay).toBeNull();
    chord("commands");
    expect(screen.queryByRole("combobox", { name: "Search for actions" })).toBeNull();
    chord("commands");
    expect(nav.overlay).toBeNull();
  });
  it("closes Go To and opens the last Git repository when there is no current project", async () => {
    await mount([]);
    store.projects = [{name:'p',path:'/repo'},{name:'other',path:'/other'}] as typeof store.projects;
    nav.rememberGitProject('p');
    nav.goHome();
    nav.project = '';
    nav.openOverlay('commands');
    chord('toggle-git');
    expect(nav.overlay).toBeNull();
    expect(nav.inGit).toBe(true);
    expect(nav.project).toBe('p');
    chord('toggle-git');
    expect(nav.view).toBe('home');
    expect(nav.project).toBe('');
  });
  it("uses the current session's repository before the remembered Git repository", async () => {
    await mount([plain(A)]);
    store.projects = [{name:'p',path:'/repo'},{name:'other',path:'/other'}] as typeof store.projects;
    nav.rememberGitProject('other');
    nav.openSession(A);
    chord('toggle-git');
    expect(nav.project).toBe('p');
  });
  it("opens Projects on first use without project context by opening the first repository, never bouncing back", async () => {
    await mount([]);
    store.projects = [{name:'only',path:'/repo'}] as typeof store.projects;
    nav.goHome();
    chord('toggle-git');
    expect(nav.inGit).toBe(true);
    expect(nav.project).toBe('only');
    expect(nav.overlay).toBeNull();
  });
  it("toggles Git from the open session and returns with the active tab intact", async () => {
    await mount([plain(A)]);
    store.projects = [{name:'p',path:'/repo',agentOk:true}] as typeof store.projects;
    nav.openSession(A);
    terms.select(A, AGENT);
    chord('toggle-git');
    expect(nav.inGit).toBe(true);
    expect(nav.project).toBe('p');
    chord('toggle-git');
    expect(nav.focusedTerm).toBe(A);
    expect(nav.view).toBe('cockpit');
    expect(terms.activeTab(A)).toBe(AGENT);
  });
  it("blocks workspace shortcuts in a confirmation and never opens Go To as a fallback", async () => {
    await mount([]);
    store.projects = [];
    nav.selectedId = '';
    nav.project = '';
    confirm.ask({title:'Confirm',body:'Keep this open',confirmLabel:'OK',onConfirm:()=>{}});
    chord('toggle-git');
    expect(nav.view).toBe('cockpit');
    expect(confirm.request?.title).toBe('Confirm');
    confirm.cancel();
    chord('toggle-git');
    expect(nav.overlay).toBeNull();
    expect(nav.view).toBe('home');
  });
  it("opens global help and focuses the sessions sidebar through native actions", async () => {
    await mount([plain(A)]);
    nav.sidebarOpen = false;
    chord('focus-sessions');
    expect(nav.sidebarOpen).toBe(true);
    expect(nav.sidebarBrowsing).toBe(true);
    chord('shortcuts');
    expect(nav.overlay).toBe('help');
  });
  it("keeps stacks without repositories out of Git", async () => {
    await mount([]);
    store.projects = [{name:'stack',kind:'stack',path:'/stack'}] as typeof store.projects;
    nav.goCockpit('stack');
    chord('toggle-git');
    expect(nav.overlay).toBeNull();
    expect(nav.view).toBe('home');
    expect(nav.project).toBe('stack');
    expect(nav.inGit).toBe(false);
  });
  it("routes native Find to Git history only while that view is active", async () => {
    await mount([]);
    const initial = nav.gitSearchRequest;
    chord("find-project-history");
    expect(nav.gitSearchRequest).toBe(initial);
    nav.goGit("missing-project");
    chord("find-project-history");
    expect(nav.gitSearchRequest).toBe(initial + 1);
    nav.openOverlay("settings");
    chord("find-project-history");
    expect(nav.gitSearchRequest).toBe(initial + 1);
    nav.closeOverlay();
  });
  it("uses the Work entry point for both the title bar and Escape, protecting edits", async () => {
    const {work, parseWork} = await import("$lib/work.svelte");
    const {confirm} = await import("$lib/confirm.svelte");
    const raw = JSON.stringify({version:1,managers:[{id:"lola",name:"Lola",all:true,avatar:1,rev:1}]});
    const refresh = vi.spyOn(work,"refresh").mockResolvedValue();
    try {
      await mount([]);
      work.reset();
      work.data=parseWork(raw);
      work.loaded=true;
      nav.goWork();
      work.go("chat","lola");
      await fireEvent.click(await screen.findByRole("button",{name:"Manager settings"}));
      await fireEvent.click(screen.getByRole("button",{name:"Back to Lola"}));
      expect(nav.view).toBe("work");
      expect(work.page).toBe("chat");
      await fireEvent.click(screen.getByRole("button",{name:"Overview"}));
      await fireEvent.click(screen.getByRole("button",{name:"Manager settings"}));
      expect(screen.getByRole("button",{name:"Back to manager overview"})).toHaveAttribute("title","Back to manager overview (Esc)");
      const memory = screen.getByLabelText("Memory");
      memory.focus();
      await fireEvent.input(memory,{target:{value:"Keep this setting"}});
      await fireEvent.click(within(screen.getByRole("group",{name:"Workspace"})).getByRole("button",{name:"Code"}));
      expect(confirm.request?.title).toBe("Discard manager changes?");
      expect(nav.view).toBe("work");
      await press("Escape");
      await fireEvent.keyDown(memory,{key:"Escape",isComposing:true});
      expect(confirm.request).toBeFalsy();
      await fireEvent.keyDown(memory,{key:"Escape"});
      expect(confirm.request?.title).toBe("Discard manager changes?");
      await press("Escape");
      expect(screen.getByLabelText("Memory")).toHaveValue("Keep this setting");
      await press("Escape");
      confirm.accept();
      await tick();
      expect(work.page).toBe("overview");
      await press("Escape");
      expect(work.page).toBe("chat");
      await press("Escape");
      expect(nav.view).toBe("cockpit");
    } finally {refresh.mockRestore(); work.reset(); confirm.cancel();}
  });
  it("replaces the shared header and restores navigation for a missing project", async () => {
    await mount([]);
    store.projects = [{ name: "workspace", label: "Workspace", path: "/repo", agentOk: true }] as typeof store.projects;
    nav.sidebarOpen = false;
    nav.goGit("workspace");
    flushSync();
    expect(screen.getByRole("banner", { name: "Project toolbar" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Back to sessions" })).toBeNull();
    nav.goGit("missing-project");
    flushSync();
    expect(screen.getByRole("button", { name: "Back to sessions" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show sidebar" })).toBeInTheDocument();
    nav.sidebarOpen = true;
  });
});

describe("in a session", () => {
  it("? works in a session", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    await press("?");
    expect(nav.overlay).toBe("help");
  });
  it("T opens Team from a session", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    await press("T");
    expect(nav.view).toBe("team");
  });
  it("takes the keyboard away from a session another view covers", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    const cockpit = document.querySelector("main")!.firstElementChild!;
    expect(cockpit).not.toHaveAttribute("inert");
    nav.view = "team";
    flushSync();
    expect((cockpit as HTMLElement).inert || cockpit.hasAttribute("inert")).toBe(true);
    nav.openSession(A);
    flushSync();
    expect((cockpit as HTMLElement).inert).toBeFalsy();
  });
  it("keeps every covering view on a layer below dialogs", async () => {
    // The sidebar's own dialogs come before <main> in the page: on an equal layer the view hides them.
    await mount([plain(A)]);
    nav.goGit("p");
    flushSync();
    nav.goTeam();
    flushSync();
    const covers = [...document.querySelectorAll("main > .absolute.inset-0")];
    expect(covers).toHaveLength(2);
    for (const cover of covers) expect(cover).toHaveClass("z-30");
  });
  it("x does nothing in a session", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    await press("x");
    expect(confirm.request).toBeNull();
    expect(nav.focusedTerm).toBe(A);
  });
  it("⌘N hides and shows the right sidebar, and bare n does nothing", async () => {
    await mount([plain(A), plain(B, { agentState: "waiting_input" })]);
    nav.openSession(A);
    ssh.open(A);
    flushSync();
    const v = ssh.view(A);
    v.ensureSessionPanels();
    const before = v.dockHidden;
    await press("n");
    expect(nav.focusedTerm).toBe(A);
    expect(v.dockHidden).toBe(before);
    chord("toggle-right-sidebar");
    expect(v.dockHidden).toBe(!before);
    chord("toggle-right-sidebar");
    expect(v.dockHidden).toBe(before);
  });
  it("⌘N opens Overview in a column too narrow to have seeded the panels", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    ssh.open(A);
    flushSync();
    const v = ssh.view(A);
    v.sessionPanels = false;
    v.setDock(closeTab(v.dock, OVERVIEW_PANEL), false);
    v.sideOffered = false;
    chord("toggle-right-sidebar");
    expect(allTabs(v.dock)).toEqual([]);
    v.sideOffered = true;
    chord("toggle-right-sidebar");
    expect(allTabs(v.dock)).toEqual([OVERVIEW_PANEL]);
    expect(v.dockHidden).toBe(false);
  });
  it("⌘N toggles the project views' right column outside a session", async () => {
    await mount([plain(A)]);
    nav.view = "detail";
    const before = nav.asideOpen;
    chord("toggle-right-sidebar");
    expect(nav.asideOpen).toBe(!before);
    chord("toggle-right-sidebar");
    expect(nav.asideOpen).toBe(before);
  });
  it("⌘B formats the focused ticket body and returns to the layout shortcut on blur", async () => {
    await mount([plain(A)]);
    const {work}=await import("$lib/work.svelte");
    nav.view="work";
    const field=document.createElement("div");
    field.tabIndex=0;
    document.body.append(field);
    const bold=vi.fn();
    const before=nav.sidebarOpen;
    try {
      work.boldInEditor.set(field,bold);
      field.focus();
      chord("toggle-sidebar");
      expect(bold).toHaveBeenCalledTimes(1);
      expect(nav.sidebarOpen).toBe(before);
      field.blur();
      chord("toggle-sidebar");
      expect(nav.sidebarOpen).toBe(!before);
    } finally {
      work.boldInEditor.delete(field);
      field.remove();
      nav.sidebarOpen=before;
    }
  });
  it("⌘B toggles the left sidebar behind an open overlay", async () => {
    await mount([plain(A)]);
    nav.openOverlay("help");
    const before = nav.sidebarOpen;
    chord("toggle-sidebar");
    expect(nav.sidebarOpen).toBe(!before);
    chord("toggle-sidebar");
    expect(nav.sidebarOpen).toBe(before);
  });
  it("c opens the new-session form, and ⌘C stays Copy", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    await fireEvent.keyDown(document.body, { key: "c", metaKey: true, bubbles: true });
    expect(nav.overlay).toBeFalsy();
    await press("c");
    expect(nav.overlay).toBeTruthy();
  });
  it("j does not move the list behind a session", async () => {
    await mount([plain(A), plain(B)]);
    nav.openSession(A);
    flushSync();
    await press("j");
    expect(nav.selectedId).toBe(A);
  });
  it("Enter does not close a session", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    await press("Enter");
    expect(nav.focusedTerm).toBe(A);
  });
  it("requires two separate Esc presses in the preview and keeps the session open", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    preview.open(A, "http://localhost:5173");
    try {
      const dialog = await screen.findByRole("dialog", { name: "Preview" });
      await press("Escape", dialog);
      expect(dialog).toHaveTextContent("again to close preview");
      await fireEvent.keyDown(dialog, { key: "Escape", repeat: true });
      expect(preview.request?.sessionId).toBe(A);
      await press("Escape", dialog);
      expect(preview.request).toBeNull();
      expect(nav.focusedTerm).toBe(A);
      expect(preview.tabs).toHaveLength(1);
      const sidebar = nav.sidebarOpen;
      chord("toggle-sidebar");
      expect(nav.sidebarOpen).toBe(!sidebar);
    } finally {
      preview.close();
    }
  });
  it("gives the clear-feedback confirmation priority over the preview", async () => {
    const url = "http://localhost:5173";
    await mount([plain(A, { devUrls: [url] })]);
    preview.open(A, url);
    feedback.addElement(A, { url, selector: "#heading", note: "Check heading" });
    try {
      await fireEvent.click(await screen.findByRole("button", { name: "Clear all" }));
      const dialog = await screen.findByRole("dialog", { name: "Clear preview feedback?" });
      expect(dialog).toContainElement(document.activeElement as HTMLElement);
      chord("send-preview-feedback");
      expect(feedback.isSending(A)).toBe(false);
      chord("toggle-preview");
      await press("Escape", dialog);
      expect(confirm.request).toBeNull();
      expect(preview.visible).toBe(true);
      expect(feedback.elementsFor(A)).toHaveLength(1);
      expect(screen.queryByText(/again to clear preview feedback/)).toBeNull();
    } finally { preview.close(); feedback.clear(A); }
  });
  it("enables the Preview send chord for saved feedback while the page has focus", async () => {
    const url = "http://localhost:5173";
    await mount([plain(A, { devUrls: [url] })]);
    preview.open(A, url);
    try {
      const frame = await screen.findByLabelText("Preview of localhost:5173");
      frame.focus();
      expect(Events.Emit).toHaveBeenCalledWith("app:preview-feedback-ready", false);
      feedback.addElement(A, { url, selector: "#title", note: "Fix title" });
      const button = await screen.findByRole("button", { name: "Send feedback (1)" });
      expect(button).toHaveAttribute("aria-keyshortcuts", "Meta+Shift+Enter");
      expect(Events.Emit).toHaveBeenCalledWith("app:preview-feedback-ready", true);
      expect(frame).toHaveFocus();
      vi.mocked(Events.Emit).mockClear();
      chord("send-preview-feedback");
      await waitFor(() => expect(feedback.elementsFor(A)).toHaveLength(0));
      expect(Events.Emit).toHaveBeenCalledWith("app:preview-feedback-ready", false);
    } finally { preview.close(); feedback.clear(A); }
  });
  it("toggles the session preview and returns to the same live tab", async () => {
    const url = "http://localhost:5173";
    await mount([plain(A, { devActive: true, apps: [{ name: "web", devUrls: [url] }] }), plain(B)]);
    nav.openSession(A);
    try {
      chord("toggle-preview");
      expect(preview.request).toMatchObject({ sessionId: A, url });
      chord("preview-duplicate");
      const tab = preview.tabs[preview.active].id;
      chord("toggle-preview");
      expect(screen.queryByRole("dialog", { name: "Preview" })).toBeNull();
      expect(nav.focusedTerm).toBe(A);
      chord("toggle-preview");
      expect(screen.getByRole("dialog", { name: "Preview" })).toBeInTheDocument();
      expect(preview.tabs).toHaveLength(2);
      expect(preview.tabs[preview.active].id).toBe(tab);
      chord("toggle-preview");
      nav.openSession(B);
      chord("toggle-preview");
      expect(preview.visible).toBe(false);
    } finally {
      preview.close();
    }
  });
  it("closes Preview and shows Git even when the address editor or Git itself was open", async () => {
    const url = "http://localhost:5173";
    await mount([plain(A, { devActive: true, devUrls: [url] })]);
    store.projects = [{ name: "p", path: "/repo" }] as typeof store.projects;
    nav.openSession(A);
    try {
      chord("toggle-preview");
      chord("ssh-talk");
      await screen.findByRole("combobox", { name: "Preview address" });
      const tab = preview.tabs[preview.active].id;
      chord("toggle-git");
      expect(screen.queryByRole("dialog", { name: "Preview" })).toBeNull();
      expect(screen.queryByRole("combobox", { name: "Preview address" })).toBeNull();
      expect(nav.inGit).toBe(true);
      expect(nav.project).toBe("p");

      preview.visible = true;
      chord("toggle-git");
      expect(preview.visible).toBe(false);
      expect(nav.inGit).toBe(true);
      expect(preview.tabs[preview.active].id).toBe(tab);
      chord("toggle-git");
      expect(nav.focusedTerm).toBe(A);
    } finally {
      preview.close();
    }
  });
  it("routes native menu chords to the visible Preview, including the last tab", async () => {
    const root = "http://localhost:5173";
    await mount([plain(A, { devUrls: [root] })]);
    nav.openSession(A);
    preview.open(A, root + "/start", { prep: { device: "mobile", steps: [{ do: "click", text: "Submit" }] } });
    try {
      await screen.findByRole("dialog", { name: "Preview" });
      preview.tabs[0].currentURL = root + "/billing#details";
      chord("ssh-talk");
      const address = await screen.findByRole("combobox", { name: "Preview address" }) as HTMLInputElement;
      expect(address).toHaveValue(root + "/billing#details");
      expect(address).toHaveFocus();
      await waitFor(() => expect(address.selectionEnd! - address.selectionStart!).toBe(address.value.length));
      await press("Escape", address);
      expect(screen.queryByRole("dialog", { name: "Open address" })).toBeNull();
      expect(preview.visible).toBe(true);
      chord("preview-duplicate");
      expect(preview.request).toMatchObject({ url: root + "/billing#details", prep: { device: "mobile" } });
      expect(preview.request?.prep?.steps).toBeUndefined();
      chord("preview-previous");
      expect(preview.active).toBe(0);
      chord("preview-next");
      expect(preview.active).toBe(1);
      chord("new-shell");
      const blankAddress = await screen.findByRole("combobox", { name: "Preview address" });
      expect(blankAddress).toHaveFocus();
      expect(blankAddress).toHaveValue("");
      expect(preview.request?.url).toBe("");
      const blank = preview.tabs[preview.active];
      expect(document.getElementById("preview-page-" + blank.id)?.childElementCount).toBe(0);
      await fireEvent.input(blankAddress, { target: { value: "/reports" } });
      await fireEvent.click(screen.getByRole("button", { name: "Go" }));
      expect(preview.tabs).toHaveLength(3);
      expect(blank.currentURL).toBe(root + "/reports");
      expect(blank.backStack).toEqual([]);
      const sidebar = nav.sidebarOpen;
      chord("toggle-sidebar");
      expect(nav.sidebarOpen).toBe(sidebar);
      for (let n = 3; n > 0; n--) {
        expect(preview.tabs).toHaveLength(n);
        chord("close-tab");
      }
      expect(preview.request).toBeNull();
      expect(nav.focusedTerm).toBe(A);
    } finally {
      preview.close();
    }
  });
  it("middle-clicks a background preview tab, the active tab and the last tab", async () => {
    const root = "http://localhost:5173";
    await mount([plain(A, { devUrls: [root] })]);
    preview.sidebarOpen = true;
    preview.openTabs(A, ["One", "Two", "Three"].map(title => ({ title, url: root + "/" + title })));
    const clickTab = (name: string, button: number) => fireEvent(screen.getByRole("tab", { name }),
      new MouseEvent("auxclick", { button, bubbles: true, cancelable: true }));
    try {
      await screen.findByRole("tab", { name: "One", selected: true });
      await clickTab("Two", 2);
      expect(preview.tabs).toHaveLength(3);
      await clickTab("Two", 1);
      expect(preview.tabs.map(t => t.title)).toEqual(["One", "Three"]);
      expect(screen.getByRole("tab", { name: "One", selected: true })).toBeVisible();
      await clickTab("One", 1);
      expect(screen.getByRole("tab", { name: "Three", selected: true })).toBeVisible();
      await clickTab("Three", 1);
      expect(preview.visible).toBe(false);
      expect(preview.tabs).toHaveLength(0);
    } finally { preview.close(); }
  });
  it("reconnects preview tabs to their stack app and retries the active route with ⌘R", async () => {
    const root = "http://localhost:20006", moved = "http://localhost:20016", api = "http://localhost:20007";
    const session = (web: string[], backend: string[]) => plain(A, {
      apps: [{ name: "web", devUrls: web }, { name: "api", devUrls: backend }],
    });
    const open = vi.spyOn(PreviewService, "Open").mockResolvedValue("about:blank");
    await mount([session([root], [api])]);
    try {
      preview.open(A, root + "/start");
      flushSync();
      preview.visit(preview.tabs[0], root + "/advertising?q=summer#offers");
      preview.open(A, root + "/settings");
      flushSync();
      open.mockClear();
      // Another stack member can acquire the old port before web comes back.
      store.sessions = [session([], [root])] as never;
      const dialog = within(screen.getByRole("dialog", { name: "Preview" }));
      expect(await dialog.findByRole("alert")).toHaveTextContent("Waiting for this session’s dev server");
      expect(document.querySelector("[data-session-preview] iframe")).toBeNull();
      expect(open).not.toHaveBeenCalled();

      store.sessions = [session([moved], [root])] as never;
      await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
      expect(open).toHaveBeenCalledWith(A, moved + "/advertising?q=summer#offers");
      expect(open).toHaveBeenCalledWith(A, moved + "/settings");
      expect(preview.tabs[0].backStack).toEqual([moved + "/start"]);
      expect(preview.tabs[0].currentURL).toBe(moved + "/advertising?q=summer#offers");

      chord("preview-previous");
      open.mockClear().mockRejectedValueOnce(new Error("Still starting"));
      chord("reload");
      await screen.findByText("Error: Still starting");
      chord("reload");
      await waitFor(() => expect(screen.queryByText("Error: Still starting")).toBeNull());
      expect(open.mock.calls).toEqual(Array(2).fill([A, moved + "/advertising?q=summer#offers"]));
    } finally { preview.close(); open.mockRestore(); }
  });
  it("reopens the visible preview after relaunch and waits for the original stack member", async () => {
    const root = "http://localhost:20006", moved = "http://localhost:20016", bundler = "http://localhost:5173";
    const session = (web: string[], api: string[]) => plain(A, {
      firstSeen: "2026-10-10T10:00:00Z",
      apps: [{ name: "web", devUrls: web }, { name: "api", devUrls: api }],
    });
    const open = vi.spyOn(PreviewService, "Open").mockResolvedValue("about:blank");
    await mount([session([root, bundler], [])]);
    try {
      preview.open(A, root + "/login", { title: "Orders", prep: { steps: [{ do: "fill", value: "private fill" }] } });
      preview.visit(preview.tabs[0], root + "/orders?q=summer#details");
      preview.tabs[0].chat.draft = "private draft";
      preview.open(A, root + "/customers");
      preview.openLink(A, "https://docs.example.com/", [root]);
      preview.tabs[2].currentURL = "https://docs.example.com/guide";
      preview.select(0);
      flushSync();
      expect(localStorage.getItem("lola.preview.tabs.v1/" + A)).not.toMatch(/private|login/);

      cleanup();
      preview.close();
      nav.focusedTerm = "";
      nav.selectedId = B;
      open.mockClear();
      await mount([plain(B), session([bundler], [root])]);
      expect(await screen.findAllByText(/Waiting for this session’s dev server/)).toHaveLength(2);
      expect(nav.focusedTerm).toBe(A);
      expect(preview.active).toBe(0);
      expect(preview.tabs.map(t => t.currentURL)).toEqual([root + "/orders?q=summer#details", root + "/customers", "https://docs.example.com/guide"]);
      expect(preview.tabs[2].request.external).toBe(true);
      expect(preview.request?.prep).toBeUndefined();
      expect(open).not.toHaveBeenCalled();
      store.sessions = [session([moved, bundler], [root])] as never;
      await waitFor(() => expect(open).toHaveBeenCalledTimes(2));
      expect(open).toHaveBeenCalledWith(A, moved + "/orders?q=summer#details");
      expect(open).toHaveBeenCalledWith(A, moved + "/customers");
    } finally { preview.close(); open.mockRestore(); }
  });
  it("keeps hidden previews separate by session and forgets closed tabs across launches", async () => {
    const root = "http://localhost:3000";
    const sessions = [A, B].map(id => plain(id, { devActive: true, devUrls: [root] }));
    await mount(sessions);
    try {
      preview.open(A, root + "/one");
      preview.open(A, root + "/two");
      preview.duplicate();
      chord("toggle-preview");
      nav.openSession(B);
      chord("toggle-preview");
      expect(preview.tabs.map(t => t.currentURL)).toEqual([root]);
      preview.visit(preview.tabs[0], root + "/other");
      chord("toggle-preview");
      cleanup();
      preview.close();
      nav.focusedTerm = "";
      await mount(sessions);
      expect(preview.visible).toBe(false);
      nav.openSession(A);
      chord("toggle-preview");
      expect(preview.tabs.map(t => t.currentURL)).toEqual([root + "/one", root + "/two", root + "/two"]);
      expect(preview.active).toBe(2);
      expect(preview.tabs.every(t => !t.serverMissing)).toBe(true);
      chord("close-tab");
      chord("toggle-preview");
      nav.openSession(B);
      chord("toggle-preview");
      expect(preview.request?.url).toBe(root + "/other");
      chord("close-tab");
      expect(preview.hasTabs(B)).toBe(false);
      nav.openSession(A);
      chord("toggle-preview");
      expect(preview.tabs.map(t => t.currentURL)).toEqual([root + "/one", root + "/two"]);
    } finally { preview.close(); }
  });
  it("prioritizes a notification on launch and ignores tabs from a previous use of the session id", async () => {
    const root = "http://localhost:3000";
    const owner = plain(A, { firstSeen: "2026-10-10T10:00:00Z", devUrls: [root] });
    await mount([owner]);
    preview.open(A, root + "/previous");
    flushSync();
    cleanup();
    preview.close();
    takeNotification.mockResolvedValueOnce(B);
    await mount([owner, plain(B)]);
    await waitFor(() => expect(nav.focusedTerm).toBe(B));
    expect(preview.visible).toBe(false);
    expect(preview.hasTabs(A)).toBe(true);
    store.sessions = [{ ...owner, firstSeen: "2026-10-11T10:00:00Z" }] as never;
    expect(preview.resume(A)).toBe(false);
  });
  it("uses ⌘R on a disconnected tab to discover a server back on its original port", async () => {
    const root = "http://localhost:20006";
    const running = plain(A, { devUrls: [root] });
    await mount([running]);
    const open = vi.spyOn(PreviewService, "Open").mockResolvedValue("about:blank");
    const refresh = vi.spyOn(store, "refresh").mockImplementation(async () => { store.sessions = [running] as never; });
    try {
      preview.open(A, root + "/start");
      flushSync();
      preview.visit(preview.tabs[0], root + "/advertising");
      store.sessions = [plain(A)] as never;
      flushSync();
      const dialog = within(screen.getByRole("dialog", { name: "Preview" }));
      expect(dialog.getByRole("alert")).toHaveTextContent("Waiting for this session’s dev server");
      open.mockClear();
      chord("reload");
      await waitFor(() => expect(open).toHaveBeenCalledExactlyOnceWith(A, root + "/advertising"));
      expect(refresh).toHaveBeenCalledOnce();
      expect(dialog.queryByRole("alert")).toBeNull();
    } finally { preview.close(); refresh.mockRestore(); open.mockRestore(); }
  });
  it("keeps bookmarks and recent pages per project across preview sessions", async () => {
    const root = "http://localhost:5173", moved = "http://localhost:20006";
    await mount([plain(A, { project: "book-test", devUrls: [root] }), plain(B, { project: "other-book-test", devUrls: [moved] })]);
    try {
      preview.open(A, root + "/advertising");
      chord("ssh-talk");
      await fireEvent.click(await screen.findByRole("button", { name: "Bookmark current page" }));
      expect(screen.getByRole("region", { name: "Bookmarks" })).toHaveTextContent("/advertising");
      expect(screen.getByRole("region", { name: "Recent pages" })).toHaveTextContent("/advertising");
      preview.open(B, moved);
      chord("ssh-talk");
      expect(screen.queryByRole("region", { name: "Bookmarks" })).toBeNull();
      store.sessions = [plain(B, { project: "book-test", devUrls: [moved] })] as never;
      const bookmarks = await screen.findByRole("region", { name: "Bookmarks" });
      expect(bookmarks).toHaveTextContent("/advertising");
      expect(localStorage.getItem("lola.preview.places.v1/project/book-test")).not.toContain("localhost");
      await fireEvent.click(bookmarks.querySelector("button")!);
      expect(preview.tabs[preview.active].currentURL).toBe(moved + "/advertising");
      chord("ssh-talk");
      const field = await screen.findByRole("combobox", { name: "Preview address" });
      await press("ArrowDown", field);
      expect(screen.getByRole("option", { selected: true })).toHaveTextContent("/");
      expect(field).toHaveFocus();
      await press("Enter", field);
      expect(new URL(preview.tabs[preview.active].currentURL).pathname).toBe("/");
      chord("ssh-talk");
      const address = await screen.findByRole("combobox", { name: "Preview address" });
      await press("ArrowDown", address);
      expect(screen.getByRole("option", { selected: true })).toHaveTextContent("/advertising");
      await fireEvent.click(screen.getByRole("button", { name: "Remove recent page /advertising" }));
      expect(screen.queryByRole("option", { name: "/advertising" })).toBeNull();
      expect(screen.getByRole("option", { selected: true })).toHaveAccessibleName("/");
      expect(address).toHaveFocus();
      expect(screen.getByRole("region", { name: "Bookmarks" })).toHaveTextContent("/advertising");
      await fireEvent.click(screen.getByRole("button", { name: "Remove bookmark for /advertising" }));
      expect(screen.queryByRole("region", { name: "Bookmarks" })).toBeNull();
      expect(screen.getByRole("option", { name: "/" })).toBeVisible();
    } finally { preview.close(); localStorage.removeItem("lola.preview.places.v1/project/book-test"); localStorage.removeItem("lola.preview.places.v1/project/other-book-test"); }
  });
  it("opens the docked tools without reloading the page and keeps the viewport draggable", async () => {
    const url = "http://localhost:5173";
    await mount([plain(A, { devUrls: [url] })]);
    preview.open(A, url);
    try {
      const frame = await screen.findByLabelText("Preview of localhost:5173");
      expect(frame.title).toBe("");
      chord("preview-inspector");
      expect(await screen.findByRole("complementary", { name: "Developer tools" })).toBeVisible();
      expect(screen.getByRole("separator", { name: "Resize preview viewport" })).toBeVisible();
      await fireEvent.click(screen.getByRole("button", { name: "Elements" }));
      chord("preview-inspector");
      expect(screen.queryByRole("complementary", { name: "Developer tools" })).toBeNull();
      expect(screen.getByLabelText("Preview of localhost:5173")).toBe(frame);
    } finally { preview.close(); }
  });
  it("Esc climbs one step", async () => {
    await mount([plain(A, { ssh: { connections: [conn], lastSeq: 0 } })]);
    terms.select(A, SSH);
    nav.openSession(A);
    flushSync();
    await tick();
    const field = document.querySelector("[data-action-zone] textarea") as HTMLElement;
    field.focus();
    await press("Escape", field);
    expect(document.activeElement).not.toBe(field);
    expect(nav.focusedTerm).toBe(A);
    await press("Escape");
    expect(nav.focusedTerm).toBe(A);
  });
  it("Esc from Changes goes back to the view it came from, and then out", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    terms.select(A, AGENT);
    chord("changes");
    flushSync();
    await press("Escape");
    expect(terms.activeTab(A)).toBe(AGENT);
    expect(nav.focusedTerm).toBe(A);
    // A terminal without the keyboard steps back too: to the conversation, and then out.
    await press("Escape");
    expect(terms.activeTab(A)).toBe(SSH);
    expect(nav.focusedTerm).toBe(A);
    await press("Escape");
    expect(nav.focusedTerm).toBe(A);
  });
  it("leaves a terminal's Esc alone: it belongs to the agent", async () => {
    await mount([plain(A)]);
    nav.openSession(A);
    flushSync();
    const xterm = document.createElement("textarea");
    document.body.appendChild(xterm);
    await press("Escape", xterm);
    expect(nav.focusedTerm).toBe(A);
    xterm.remove();
  });
  it("< and > ring every cell of the strip", async () => {
    await mount([plain(A, { ssh: { connections: [conn], lastSeq: 0 } })]);
    terms.select(A, SSH);
    nav.openSession(A);
    flushSync();
    await press(">");
    expect(terms.activeTab(A)).toBe(AGENT);
    await press(">");
    expect(ssh.view(A).shellConn).toBe("c1");
    expect(ssh.view(A).narrow).toBe("terminal");
    await press("<");
    expect(terms.activeTab(A)).toBe(AGENT);
  });
});

describe("the chords", () => {
  it("⌘J lands on the card", async () => {
    await mount([plain(A), plain(B, { agentState: "idle", ssh: { connections: [conn], needsHuman: true, lastSeq: 0 } })]);
    const before = ssh.view(B).dockFocus;
    chord("next");
    expect(nav.focusedTerm).toBe(B);
    expect(terms.activeTab(B)).toBe(SSH);
    expect(ssh.view(B).dockFocus).toBe(before + 1);
  });
  it("⌘J says so when nothing waits, and goes nowhere", async () => {
    await mount([plain(A)]);
    nav.select(A);
    chord("next");
    expect(nav.focusedTerm).toBe(A);
    expect(store.flash?.text).toBe("Nothing is waiting on you.");
  });
  it("⌘. targets the open session when the selection differs", async () => {
    await mount([plain(A, { agentState: "working" }), plain(B, { agentState: "working" })]);
    nav.openSession(A);
    nav.select(B);
    flushSync();
    chord("stop");
    await waitFor(() => expect(stop).toHaveBeenCalledWith({ session: A }));
  });
  it("⌘. shows the daemon's refusal", async () => {
    stop.mockRejectedValue(new Error("not at a turn"));
    await mount([plain(A, { agentState: "working" })]);
    nav.openSession(A);
    flushSync();
    chord("stop");
    await waitFor(() => expect(store.flash?.text).toContain("not at a turn"));
  });
  it("⌘. shows a refusal the daemon answered as data, in its own words", async () => {
    stop.mockResolvedValue({ stopped: false, why: "Lola can't stop this agent from here. Use its terminal." });
    await mount([plain(A, { agentState: "working" })]);
    nav.openSession(A);
    flushSync();
    chord("stop");
    await waitFor(() => expect(store.flash?.text).toBe("Lola can't stop this agent from here. Use its terminal."));
  });
  it("⌘⇧D toggles Changes and returns to the previous view", async () => {
    await mount([plain(A)]);
    nav.select(A);
    chord("changes");
    expect(nav.overlay).toBe("pr-review");
    expect(screen.getByRole("tab", { name: "Code changes" })).toHaveAttribute("aria-selected", "true");
    chord("changes");
    expect(nav.overlay).toBeNull();
  });
  it("⌘\\ needs no connection: it opens the session, and from a terminal goes to the conversation", async () => {
    await mount([plain(A)]);
    nav.select(A);
    chord("ssh-terminal");
    expect(nav.focusedTerm).toBe(A);
    expect(terms.activeTab(A)).toBe(AGENT);
    chord("ssh-terminal");
    expect(terms.activeTab(A)).toBe(SSH);
    expect(nav.focusedTerm).toBe(A);
  });
  it("⌘\\ from an agentless session's terminal goes back out", async () => {
    await mount([plain(A, { location: "temporary", status: "shell", agentState: "shell" })]);
    nav.select(A);
    chord("ssh-terminal");
    expect(terms.activeTab(A)).toBe(AGENT);
    chord("ssh-terminal");
    expect(nav.focusedTerm).toBe(A);
  });
  it("⌘\\ goes between a conversation and the terminal last used", async () => {
    await mount([plain(A, { ssh: { connections: [conn], lastSeq: 0 } })]);
    terms.select(A, SSH);
    nav.openSession(A);
    flushSync();
    chord("ssh-terminal");
    expect(terms.activeTab(A)).toBe(AGENT);
    chord("ssh-terminal");
    expect(terms.activeTab(A)).toBe(SSH);
    expect(nav.focusedTerm).toBe(A);
  });
  it("⌘L needs no connection, and from a terminal goes to the conversation", async () => {
    await mount([plain(A, { ssh: { connections: [conn], lastSeq: 0 } }), plain(B)]);
    terms.select(A, AGENT);
    nav.openSession(A);
    flushSync();
    const before = ssh.view(A).composerFocus;
    chord("ssh-talk");
    expect(terms.activeTab(A)).toBe(SSH);
    expect(ssh.view(A).composerFocus).toBeGreaterThan(before);
    nav.openSession(B);
    flushSync();
    chord("ssh-talk");
    expect(store.flash?.text ?? "").not.toContain("no SSH connection");
    expect(nav.focusedTerm).toBe(B);
  });
});

describe("in the sessions sidebar", () => {
  const sidebarRow = (id: string) => document.querySelector(`[data-roster-row="${id}"]`) as HTMLElement;
  it("reloads the PR picker when the session menu chooses a different repository", async () => {
    await mount([plain(A)]);
    store.projects = ["web", "app"].map(name => ({ name, repoConfigured: true })) as typeof store.projects;
    const prs = vi.spyOn(store, "prs").mockResolvedValue({ repo: "", prs: [], ageSeconds: 0, stale: false });
    try {
      const sidebar = document.querySelector("[data-sidebar-sessions]")!;
      for (const name of ["web", "app"]) {
        await fireEvent.contextMenu(sidebar);
        await fireEvent.click(screen.getByRole("menuitem", { name: /Pull requests/ }));
        await fireEvent.click(screen.getByRole("menuitem", { name }));
        expect(prs).toHaveBeenLastCalledWith(name, false);
      }
    } finally { prs.mockRestore(); store.projects = []; }
  });
  it("opens the first session automatically without rendering the old views", async () => {
    await mount([plain(A)]);
    expect(nav.focusedTerm).toBe(A);
    expect(document.querySelector('[data-session-list]')).toBeNull();
    expect(document.querySelector('[aria-label="List lens"]')).toBeNull();
  });
  it("arrow keys open sessions in sidebar order and retain keyboard focus", async () => {
    await mount([plain(A), plain(B)]);
    const first = sidebarRow(A);
    first.focus();
    await press('ArrowDown', first);
    expect(nav.focusedTerm).toBe(B);
    await tick();
    expect(document.activeElement).toBe(sidebarRow(B));
  });
  it("leaves modifier chords alone in the sidebar", async () => {
    await mount([plain(A), plain(B)]);
    nav.openSession(B, true);
    flushSync();
    for (const key of ['k', 'g', 'ArrowUp']) {
      await fireEvent.keyDown(sidebarRow(B), { key, metaKey: true, bubbles: true });
      expect(nav.focusedTerm).toBe(B);
    }
  });
  it("keeps global Help and sidebar shortcuts available on a row", async () => {
    await mount([plain(A)]);
    await press('?', sidebarRow(A));
    expect(nav.overlay).toBe('help');
    nav.closeOverlay();
    const before = nav.sidebarOpen;
    chord('toggle-sidebar');
    expect(nav.sidebarOpen).toBe(!before);
    nav.sidebarOpen = true;
  });
  it("filtering the sidebar does not replace the open session", async () => {
    await mount([plain(A), plain(B)]);
    nav.sidebarQuery = B;
    flushSync();
    expect(sidebarRow(A)).toBeNull();
    expect(sidebarRow(B)).not.toBeNull();
    expect(nav.focusedTerm).toBe(A);
  });
  it("native New Shell opens a shell for the selected session", async () => {
    await mount([plain(A)]);
    const shell = vi.spyOn(terms, 'newShell').mockImplementation(() => {});
    chord('new-shell');
    expect(shell).toHaveBeenCalledWith(A, '/w');
    shell.mockRestore();
  });
});
