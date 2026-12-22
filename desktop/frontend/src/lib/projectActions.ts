import { openProject } from "$lib/workspacenav";
import { nav } from "./nav.svelte";
import { store, type ProjectInfo } from "./store.svelte";
import { talk } from "./talk.svelte";
import { projectFavorites } from "./projectlists.svelte";

export type ProjectAction = { id: string; label: string; /** Older names the palette still finds it by. */ search?: string; shortcut?: string; enabled: boolean; run: () => void };

export function openSession(id: string, project = "") {
  const session = store.sessionById(id);
  // Not listed yet means just created. A respawned id must not show its old life's record meanwhile.
  if (!session) talk.forgetEnded(id);
  nav.setTriage("");
  nav.sidebarQuery = "";
  nav.goCockpit(session?.project || project);
  nav.openSession(id);
}

export async function openShell(project = "") {
  if (!project) {
    nav.newSession("", "temporary", false);
    return;
  }
  const result = await store.openManual({ project, branch: "", agent: false, location: project ? "main" : "temporary" });
  if (result?.sessionId) openSession(result.sessionId, project);
}

// `c`, the Session menu and the palette. A prompt needs a project to land in, so with none in scope this picks the
// open session's, else the first with a checkout. Only with no project at all does it become the
// temporary form.
export function newSessionHere() {
  const open = nav.focusedTerm ? store.sessionById(nav.focusedTerm)?.project : "";
  nav.newSession(nav.project || open || store.projects.find((p) => p.path)?.name || "");
}

// Shared by the Sessions menu and the project action catalog.
export function projectSessionActions(p: ProjectInfo) {
  return {
    pr: { id: "pr", label: "Pull requests", enabled: p.repoConfigured, run: () => nav.goPRPicker(p.name) },
    ticket: { id: "ticket", label: "Start a ticket", enabled: true, run: () => nav.goTicketPicker(p.name) },
    shell: { id: "shell", label: "Open shell here", shortcut: "⌘O", enabled: !!p.path, run: () => { void openShell(p.name); } },
  };
}

// Keep the project menu's groups independent of the command palette's order.
export function projectTools(p: ProjectInfo) {
  return {
    open: { id: "open", icon: "◆", label: "Open project", shortcut: "↵", enabled: true, run: () => openProject(p.name) },
    favorite: { id: "favorite", icon: "★", label: projectFavorites.names.includes(p.name) ? "Remove from Favorites" : "Add to Favorites", enabled: true, run: () => projectFavorites.toggle(p.name) },
    preview: { id: "dev-preview", icon: "▸", label: "Start dev and preview…", enabled: !!p.path && p.kind !== "stack", run: () => nav.openOverlay("dev-preview", p.name) },
    goals: { id: "goals", icon: "●", label: "Goals", enabled: true, run: () => nav.openOverlay("goals", p.name) },
    knowledge: { id: "knowledge", icon: "⌕", label: "Lessons", search: "Knowledge Workspace learning", enabled: true, run: () => nav.openOverlay("knowledge", p.name) },
    broadcast: { id: "broadcast", icon: "↵", label: "Broadcast", enabled: true, run: () => nav.openOverlay("broadcast", p.name) },
    edit: { id: "edit", icon: "⚙", label: "Edit project", enabled: true, run: () => nav.openOverlay("project", p.name, "repo") },
  };
}

export function projectActions(p: ProjectInfo): ProjectAction[] {
  const { pr, ticket, shell } = projectSessionActions(p);
  const { open, favorite, preview, goals, knowledge, broadcast, edit } = projectTools(p);
  return [
    open, favorite,
    { id: "new", label: "New session…", shortcut: "⌘↵", enabled: !!p.path, run: () => nav.newSession(p.name) },
    shell, preview, ticket, pr, goals, knowledge, broadcast, edit,
  ];
}
