import { tick } from "svelte";
import { it, expect, beforeEach, vi } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/svelte";
import CommandPalette from "./CommandPalette.svelte";
import { store, type ProjectInfo, type SessionInfo } from "$lib/store.svelte";
import { nav } from "$lib/nav.svelte";
import { work, parseWork } from "$lib/work.svelte";
import { recentProjects } from "$lib/projectlists.svelte";
beforeEach(() => {
 cleanup(); vi.restoreAllMocks(); work.reset();
 vi.spyOn(work, "refresh").mockResolvedValue(undefined);
 recentProjects.remove(recentProjects.names);
 store.projects=[{name:"hlmw9",label:"Hlmw9 Website",path:"/code/website",repo:"acme/web",repoConfigured:true} as ProjectInfo];
 store.sessions=[{id:"a",title:"Investigate checkout",project:"hlmw9",worktree:"/code/website"} as SessionInfo];
 nav.openOverlay("commands");
});
it("finds a project by path and launches an action without navigating first", async () => {
 render(CommandPalette);
 await fireEvent.input(screen.getByRole("combobox"),{target:{value:"/code/web"}});
 await fireEvent.keyDown(screen.getByRole("combobox"),{key:"ArrowDown"});
 await fireEvent.keyDown(screen.getByRole("combobox"),{key:"Enter",metaKey:true});
 expect(nav.overlay).toBe("newsession"); expect(nav.overlayProject).toBe("hlmw9");
});
it("opens named sessions directly", async () => {
 render(CommandPalette);
 await fireEvent.input(screen.getByRole("combobox"),{target:{value:"checkout"}});
 await fireEvent.keyDown(screen.getByRole("combobox"),{key:"Enter"});
 expect(nav.selectedId).toBe("a"); expect(nav.focusedTerm).toBe("a"); expect(nav.overlay).toBeNull();
});

it("waits for actual mouse movement before highlighting a row under the pointer", async () => {
  render(CommandPalette);
  const input = screen.getByRole("combobox");
  const [first, second, third] = screen.getAllByRole("option");
  const parked = { clientX: 300, clientY: 120 };
  await fireEvent.mouseMove(third, parked);
  expect(screen.getByRole("option", { selected: true })).toBe(first);
  expect(screen.getAllByRole("option").filter(row => row.classList.contains("bg-sel"))).toEqual([first]);

  await fireEvent.keyDown(input, { key: "ArrowDown" });
  await fireEvent.mouseMove(third, parked);
  expect(second).toHaveClass("bg-sel");
  await fireEvent.mouseMove(third, { ...parked, clientX: parked.clientX + 1 });
  expect(screen.getByRole("option", { selected: true })).toBe(third);
  expect(third).toHaveClass("bg-sel");
});

it("opens the previous project with Enter and switches back to ordinary search when typing", async () => {
  store.projects.push({ name: "client", label: "Client Web", path: "/code/client" } as ProjectInfo);
  nav.scopeTo("hlmw9");
  nav.goGit("client");
  nav.goGit("hlmw9");
  render(CommandPalette);
  expect(screen.getByText("Recent projects")).toBeInTheDocument();
  expect(screen.getAllByRole("option")[0]).toHaveTextContent("Client Web");
  expect(screen.queryByRole("option", { name: /^Hlmw9 Website/ })).toBeNull();
  const input = screen.getByRole("combobox");
  await fireEvent.input(input, { target: { value: "hlmw9" } });
  expect(screen.queryByText("Recent projects")).toBeNull();
  expect(screen.getByRole("option", { name: /^Hlmw9 Website/ })).toBeInTheDocument();
  await fireEvent.input(input, { target: { value: "" } });
  await fireEvent.keyDown(input, { key: "Enter" });
  expect(nav.project).toBe("client");
  expect(JSON.parse(localStorage.getItem("lola.recent-projects")!)).toEqual(["client", "hlmw9"]);
});

it("keeps the provider-specific CodeRabbit action in command search", async () => {
 store.sessions=[{id:'a', title:'Investigate checkout', project:'hlmw9', prNumber:7} as SessionInfo];
 nav.focusedTerm='a';
 const poll=vi.spyOn(store,'coderabbit').mockResolvedValue(undefined);
 render(CommandPalette);
 await fireEvent.input(screen.getByRole('combobox'),{target:{value:'CodeRabbit'}});
 expect(screen.getByRole('option', { name: /Poll CodeRabbit reviews/ })).toBeInTheDocument();
 await fireEvent.keyDown(screen.getByRole('combobox'),{key:'Enter'});
 expect(poll).toHaveBeenCalledWith('a');
 expect(nav.overlay).toBeNull();
});

it("opens the Team view and syncs the hub from the palette", async () => {
 const { hub } = await import("$lib/hub.svelte");
 const sync = vi.spyOn(hub, "sync").mockResolvedValue({ ok: true, data: { queued: true } });
 const flash = vi.spyOn(store, "setFlash");
 render(CommandPalette);
 await fireEvent.input(screen.getByRole("combobox"),{target:{value:"Team: Sync"}});
 expect(screen.getByRole("option", { name: /Sync team/ })).toBeInTheDocument();
 await fireEvent.keyDown(screen.getByRole("combobox"),{key:"Enter"});
 expect(sync).toHaveBeenCalled();
 await vi.waitFor(() => expect(flash).toHaveBeenCalledWith("Team hub sync queued", "good"));
 cleanup(); nav.openOverlay("commands");
 render(CommandPalette);
 await fireEvent.input(screen.getByRole("combobox"),{target:{value:"Team: Open"}});
 await fireEvent.keyDown(screen.getByRole("combobox"),{key:"Enter"});
 expect(nav.view).toBe("team"); expect(nav.overlay).toBeNull();
});

it("shows the five newest sessions before typing and searches older sessions too", async () => {
 store.sessions = [1, 4, 2, 6, 3, 5].map(day => ({
   id: String(day), title: `Work ${day}`, firstSeen: `2026-11-0${day}T10:00:00Z`,
 } as SessionInfo));
 render(CommandPalette);
 expect(screen.getByText("Latest sessions")).toBeInTheDocument();
 const latest = within(screen.getByRole("group", { name: "Latest sessions" })).getAllByRole("option");
 expect(latest).toHaveLength(5);
 [6, 5, 4, 3, 2].forEach((day, index) => expect(latest[index]).toHaveTextContent(`Work ${day}`));
 expect(screen.getByRole("option", { name: /New session/ })).toBeInTheDocument();
 expect(screen.queryByRole("option", { name: /Doctor/ })).toBeNull();
 const input = screen.getByRole("combobox");
 await fireEvent.input(input, {target:{value:"Work 1"}});
 expect(screen.getByRole("option", { name: /Work 1/ })).toBeInTheDocument();
 await fireEvent.input(input, {target:{value:""}});
 await fireEvent.keyDown(input, {key:"Enter"});
 expect(nav.selectedId).toBe("6");
});

it("jumps to the first result of adjacent visible sections with Option and the arrow keys", async () => {
  store.sessions.push({ id: "b", title: "Checkout two" } as SessionInfo);
  render(CommandPalette);
  const input = screen.getByRole("combobox");
  const selected = () => screen.getByRole("option", { selected: true });
  const arrow = (key: string, altKey = true) => fireEvent.keyDown(input, { key, altKey });
  // The empty palette has sessions and actions, without a recent project.
  await arrow("ArrowDown");
  expect(selected()).toHaveTextContent("New session");
  await arrow("ArrowUp");
  expect(selected()).toHaveTextContent("Investigate checkout");
  // Searching adds a Projects section between Sessions and Actions.
  await fireEvent.input(input, { target: { value: "o" } });
  await arrow("ArrowDown", false);
  expect(selected()).toHaveTextContent("Checkout two");
  await arrow("ArrowDown");
  expect(selected()).toHaveTextContent("Hlmw9 Website");
  expect(screen.getByRole("group", { name: "Projects" })).toContainElement(selected());
  await arrow("ArrowDown");
  const firstAction = selected();
  expect(screen.getByRole("group", { name: "Actions" })).toContainElement(firstAction);
  await arrow("ArrowDown");
  expect(selected()).toBe(firstAction);
  await arrow("ArrowUp");
  await arrow("ArrowUp");
  expect(selected()).toHaveTextContent("Investigate checkout");
  await arrow("ArrowUp");
  expect(selected()).toHaveTextContent("Investigate checkout");
});

it("toggles the selected entry's actions with ⌘L and closes the whole palette with ⌘K", async () => {
 render(CommandPalette);
 await fireEvent.input(screen.getByRole("combobox"),{target:{value:"checkout"}});
 await fireEvent.keyDown(screen.getByRole("combobox"),{key:"l",metaKey:true});
 expect(screen.getByRole("menu", { name: /Investigate checkout actions/ })).toBeInTheDocument();
 expect(screen.getByRole("menuitem", { name: /Open session/ })).toBeInTheDocument();
 await fireEvent.keyDown(screen.getByRole("combobox",{name:"Search for actions"}),{key:"l",metaKey:true});
 expect(screen.queryByRole("menu")).toBeNull();
 expect(screen.getByRole("combobox")).toHaveValue("checkout");
 await fireEvent.keyDown(screen.getByRole("button",{name:/Actions/}),{key:"l",metaKey:true});
 await fireEvent.keyDown(screen.getByRole("combobox",{name:"Search for actions"}),{key:"k",metaKey:true});
 expect(nav.overlay).toBeNull();
});

it("keeps Tab inside the dialog and exposes the active action", async () => {
 render(CommandPalette);
 const input = screen.getByRole("combobox", { name: /Search projects/ });
 await vi.waitFor(() => expect(input).toHaveFocus());
 const shift = await fireEvent.keyDown(input, { key: "Tab", shiftKey: true });
 expect(shift).toBe(false);
 expect(screen.getByRole("button", { name: /Actions/ })).toHaveFocus();
 await fireEvent.input(input, { target: { value: "checkout" } });
 await fireEvent.keyDown(input, { key: "l", metaKey: true });
 const box = screen.getByRole("combobox", { name: "Search for actions" });
 expect(box.getAttribute("aria-activedescendant")).toBe("command-option-0");
 expect(document.getElementById("command-option-0")).toBeInTheDocument();
});

it("returns focus to the invoking control when closed", async () => {
 const opener = document.createElement("button"); document.body.append(opener); opener.focus();
 const { unmount } = render(CommandPalette);
 await vi.waitFor(() => expect(document.activeElement).not.toBe(opener));
 nav.closeOverlay(); unmount();
 await vi.waitFor(() => expect(opener).toHaveFocus()); opener.remove();
});

it("leaves focus alone when a command opened another overlay", async () => {
 const opener = document.createElement("button"); document.body.append(opener); opener.focus();
 const { unmount } = render(CommandPalette);
 await vi.waitFor(() => expect(document.activeElement).not.toBe(opener));
 nav.openOverlay("help"); unmount();
 await tick(); await tick();
 expect(opener).not.toHaveFocus(); opener.remove(); nav.closeOverlay();
});

it("names a session's state and ranks labels that start with the query first", async () => {
 store.sessions = [
  { id: "x", title: "Rework the checkout", agentState: "working", firstSeen: "2026-11-02T10:00:00Z" },
  { id: "y", title: "Checkout totals", agentState: "waiting_input", firstSeen: "2026-11-01T10:00:00Z" },
 ] as SessionInfo[];
 render(CommandPalette);
 expect(screen.getByRole("option", { name: /^Working Rework/ })).toBeInTheDocument();
 await fireEvent.input(screen.getByRole("combobox"), { target: { value: "checkout" } });
 expect(screen.getAllByRole("option")[0]).toHaveAccessibleName(/^Needs you Checkout totals/);
});

it("draws a shortcut as one key per cap and reads it as one chord", () => {
 render(CommandPalette);
 const chord = within(screen.getByRole("option", { name: /Git workspace/ })).getByRole("img", { name: "⌘⇧G" });
 expect([...chord.querySelectorAll("kbd")].map(k => k.textContent)).toEqual(["⌘", "⇧", "G"]);
});

it("finds a manager on first open without first visiting Work", async () => {
  vi.mocked(work.refresh).mockImplementationOnce(async () => {
    work.data = parseWork(JSON.stringify({version:1, managers:[{id:"manager-1",name:"Orchestration",avatar:4}]}));
  });
  render(CommandPalette);
  await fireEvent.input(screen.getByRole("combobox"),{target:{value:"Orchestration"}});
  const option = await screen.findByRole("option", {name:/Orchestration/});
  expect(option.querySelector('[data-outfit="Quality"]')).toBeTruthy();
  await fireEvent.click(option);
  expect(nav.view).toBe("work");
  expect(work.managerID).toBe("manager-1");
});
