import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, cleanup, fireEvent } from "@testing-library/svelte";

vi.mock("@bindings/desktop", () => ({
  SSHService: { Hosts: vi.fn().mockResolvedValue({ hosts: [] }), Timeline: vi.fn() },
  DaemonService: {},
  ConfigService: {},
  TermService: {},
}));

const { default: SidebarRoster } = await import("./SidebarRoster.svelte");
const { store } = await import("$lib/store.svelte");
const { nav } = await import("$lib/nav.svelte");
const { ssh } = await import("$lib/ssh.svelte");
const { recentSessionGroups, rosterMark } = await import("$lib/roster");
const { waitingQueue } = await import("$lib/queue");

const row = (id: string, o: Record<string, unknown> = {}) => ({ id, project: "lola", title: id, agentState: "idle", firstSeen: "2026-01-01T00:00:00Z", ...o }) as never;
const order = () => [...document.querySelectorAll("[data-roster-row]")].map((e) => e.getAttribute("data-roster-row"));

beforeEach(() => {
  cleanup();
  store.alive = true;
  store.projects = [{ name: "lola" }, { name: "web" }] as never;
  nav.focusedTerm = "";
  nav.selectedId = "";
  nav.sidebarQuery = "";
  nav.triage = "";
  nav.scoped = false;
});

describe("SidebarRoster", () => {
  it("keeps the parent selected without listing its conversation as another session", () => {
    store.sessions = [row("stack", { stack: true }), row("tab", { agentTabParent: "stack" })];
    nav.openSession("tab");
    render(SidebarRoster);
    expect(order()).toEqual(["stack"]);
    expect(document.querySelector('[data-roster-row="stack"]')).toHaveAttribute("aria-current", "true");
  });

  it("groups visits by the rolling hour and local calendar days", () => {
    const local = (day: number, hour: number, minute = 0) => new Date(2026, 2, day, hour, minute).getTime();
    const visits = [
      ["midnight", local(30, 0)], ["late-night", local(29, 23, 45)],
      ["hour-boundary", local(29, 23, 30)], ["week-boundary", local(24, 0)],
      ["previous-week", local(23, 23, 59)],
    ] as const;
    for (const [id, at] of visits) nav.markSeen(id, at);
    const rows = visits.map(([id]) => ({ id }));
    const groupsAt = (now: number) => recentSessionGroups(rows, now).map(g => [g.label, g.rows.map(r => r.id)]);
    expect(groupsAt(local(30, 0, 30))).toEqual([
      ["Last hour", ["midnight", "late-night"]], ["Yesterday", ["hour-boundary"]],
      ["Last 7 days", ["week-boundary"]], ["Older", ["previous-week"]],
    ]);
    expect(groupsAt(local(30, 1))).toEqual([
      ["Earlier today", ["midnight"]], ["Yesterday", ["late-night", "hour-boundary"]],
      ["Last 7 days", ["week-boundary"]], ["Older", ["previous-week"]],
    ]);
  });

  it("uses end time, latest activity or state change, then start time for unvisited sessions", () => {
    const time = (hour: number) => new Date(2026, 2, 30, hour).toISOString();
    const rows = [
      { id: "started", firstSeen: time(7) },
      { id: "finished-turn", agentStateSince: time(10), lastActivityAt: time(8) },
      { id: "running", agentStateSince: time(8), lastActivityAt: time(9) },
      { id: "ended", endedAt: time(11), lastActivityAt: time(8) },
    ];
    const groups = recentSessionGroups(rows, Date.parse(time(11)) + 30 * 60_000);
    expect(groups.map(g => [g.label, g.rows.map(r => r.id)])).toEqual([
      ["Last hour", ["ended"]], ["Earlier today", ["finished-turn", "running", "started"]],
    ]);
  });

  it("order ignores state and recency", async () => {
    store.sessions = [row("needs", { agentState: "waiting_input", firstSeen: "2026-01-03T00:00:00Z" }), row("first"), row("web", { project: "web" }), row("busy", { agentState: "working", firstSeen: "2026-01-02T00:00:00Z" })];
    render(SidebarRoster);
    expect(order()).toEqual(["first", "busy", "needs", "web"]);
    store.sessions = [row("first", { agentState: "waiting_input", agentStateSince: "2026-01-09T00:00:00Z" }), row("needs", { firstSeen: "2026-01-03T00:00:00Z" }), row("web", { project: "web" }), row("busy", { firstSeen: "2026-01-02T00:00:00Z" })];
    await new Promise((r) => setTimeout(r));
    expect(order()).toEqual(["first", "busy", "needs", "web"]);
  });
  it("lists a ticket that is still starting, inside the project filter only", async () => {
    store.sessions = [row("a")];
    store.starting = [{ project: "web", issue: "WEB-7", title: "Add duplicate" }];
    render(SidebarRoster);
    const ghost = document.querySelector('[data-roster-starting="WEB-7"]');
    expect(ghost).toHaveTextContent("Add duplicate");
    expect(ghost).toHaveTextContent("WEB-7 · Starting in web…");
    expect(order()).toEqual(["a"]);
    nav.scope = ["lola"]; nav.scoped = true;
    await new Promise((r) => setTimeout(r));
    expect(document.querySelector("[data-roster-starting]")).toBeNull();
    nav.scope = []; nav.scoped = false;
    store.starting = [];
  });
  it("line 2 prefers lola's ask", () => {
    store.sessions = [row("a", { agentState: "waiting_input", inputReason: "question", delivery: "ci_failed", currentTool: "Bash" })];
    render(SidebarRoster);
    const line = document.querySelector("[data-roster-line]");
    expect(line).toHaveTextContent("Has a question");
    expect(line).toHaveClass("text-orange");
  });
  it("shows a draft mark", () => {
    store.sessions = [row("drafted"), row("clean")];
    ssh.view("drafted").agentDraft = "half a sentence";
    render(SidebarRoster);
    expect(document.querySelector('[data-roster-row="drafted"] [data-draft-mark]')).not.toBeNull();
    expect(document.querySelector('[data-roster-row="clean"] [data-draft-mark]')).toBeNull();
    ssh.view("drafted").agentDraft = "";
  });
  it("a click opens the session, and a second click keeps it open", async () => {
    store.sessions = [row("a")];
    render(SidebarRoster);
    const el = document.querySelector('[data-roster-row="a"]')!;
    await fireEvent.click(el);
    await fireEvent.click(el);
    expect(nav.focusedTerm).toBe("a");
  });
  it("keeps listing the last known sessions while the daemon is down", () => {
    (store as unknown as { retained: unknown[] }).retained = [row("kept")];
    store.sessions = [];
    store.alive = false;
    render(SidebarRoster);
    expect(screen.getByText("kept")).toBeInTheDocument();
    (store as unknown as { retained: unknown[] }).retained = [];
  });
  it("shows the issue, one status phrase, and a way into the review", () => {
    store.sessions = [row("a", { issue: "LOLA-42", prNumber: 84, delivery: "review_pending", headline: "Finished sidebar layout" })];
    render(SidebarRoster);
    expect(document.querySelector('[data-roster-meta]')).toHaveTextContent('LOLA-42');
    expect(screen.getByRole('button', { name: 'Review PR #84' })).toHaveTextContent('Review');
    expect(document.querySelector('[data-roster-line]')).toHaveTextContent('Ready for review');
    expect(document.querySelectorAll('[data-roster-line]')).toHaveLength(1);
  });
  it('colours a phrase only while the session waits on a person', () => {
    store.sessions = [
      row('asks', { agentState: 'waiting_input' }), row('broken', { delivery: 'ci_failed' }), row('changes', { delivery: 'changes_requested' }),
      row('fixing', { delivery: 'ci_failed', agentState: 'working' }), row('review', { delivery: 'review_pending' }), row('merged', { delivery: 'merged' }), row('gone', { agentState: 'exited' }),
    ];
    render(SidebarRoster);
    const coloured = [...document.querySelectorAll('[data-roster-line]')].filter(e => e.matches('.text-orange, .text-bad'))
      .map(e => e.closest('[data-roster-row]')!.getAttribute('data-roster-row')).sort();
    expect(coloured).toEqual(waitingQueue(store.sessions).map(w => w.id).sort());
    expect(coloured).toEqual(['asks', 'broken', 'changes']);
  });
  it('puts a red mark before broken work an agent is on, and leaves its words neutral', () => {
    store.sessions = [
      row('fixing', { delivery: 'ci_failed', agentState: 'working' }), row('conflict', { delivery: 'merge_conflict', agentState: 'working' }),
      row('changes', { delivery: 'changes_requested', agentState: 'working' }), row('waits', { delivery: 'ci_failed' }), row('fine', { delivery: 'ci_pending', agentState: 'working' }),
    ];
    render(SidebarRoster);
    const marked = [...document.querySelectorAll('[data-failing-mark]')].map(e => e.closest('[data-roster-row]')!.getAttribute('data-roster-row')).sort();
    expect(marked).toEqual(['conflict', 'fixing']);
    const line = document.querySelector('[data-roster-row="fixing"] [data-roster-line]')!;
    expect(line).toHaveTextContent('CI failing');
    expect(line).not.toHaveClass('text-bad');
  });
  it('keeps the check for approved work and shows an unread finish as a dot that opening clears', async () => {
    const since = '2026-01-02T00:00:00Z';
    store.sessions = [row('approved', { delivery: 'approved' }), row('done', { agentStateSince: since }), row('merged', { delivery: 'merged', agentStateSince: since }), row('waits', { delivery: 'ci_failed', agentStateSince: since })];
    render(SidebarRoster);
    const at = (id: string) => document.querySelector(`[data-roster-row="${id}"]`)!;
    expect(at('approved').querySelector('[data-state-badge="approved"] .lucide-circle-check')).not.toBeNull();
    expect(document.querySelectorAll('[data-state-badge="approved"]')).toHaveLength(1);
    expect(at('done').querySelector('[data-state-badge="resting"]')).not.toBeNull();
    expect(screen.getAllByRole('img', { name: 'Finished since you last looked' })).toHaveLength(1);
    expect(at('done').querySelector('[data-unread-mark]')).not.toBeNull();
    const before = rosterMark(store.sessions[1]);
    nav.markSeen('done');
    await new Promise(r => setTimeout(r));
    expect(document.querySelector('[data-unread-mark]')).toBeNull();
    expect(rosterMark(store.sessions[1], nav.seenAt('done'))).toEqual({ ...before, unread: false });
    expect(at('done').querySelector('[data-state-badge="resting"]')).not.toBeNull();
  });
  it("filters by multiple search words without changing the active session", async () => {
    store.sessions = [row("a", { issue: "LOLA-42", prNumber: 84 }), row("b")];
    nav.openSession('b');
    nav.sidebarQuery = 'LOLA-42 #84';
    render(SidebarRoster);
    expect(order()).toEqual(['a']);
    expect(nav.focusedTerm).toBe('b');
  });
  it("Needs you includes idle failed checks but excludes agents already fixing them", () => {
    store.sessions = [row('idle', { delivery: 'ci_failed' }), row('fixing', { delivery: 'ci_failed', agentState: 'working' }), row('review', { delivery: 'review_pending' })];
    nav.triage = 'Needs You';
    render(SidebarRoster);
    expect(order()).toEqual(['idle']);
  });

  it("draws a hub chore's chip as a static mark inside the row button", () => {
    store.sessions = [row('a', { hub: { itemId: 'it_1', kind: 'dep_advisory', label: 'GHSA-x · lodash' } })];
    render(SidebarRoster);
    const chip = document.querySelector('[data-hub-chip]')!;
    expect(chip).not.toBeNull();
    expect(chip.tagName).toBe('SPAN');
    expect(chip.closest('button')?.querySelector('button')).toBeNull();
  });

  it("opens a PR directly without switching sessions", async () => {
    store.sessions = [row('a', { prNumber: 84, prUrl: 'https://github.com/example/repo/pull/84' }), row('b')];
    nav.openSession('b');
    const openURL = vi.spyOn(store, 'openURL').mockResolvedValue(undefined);
    render(SidebarRoster);
    const chip = screen.getByRole('button', { name: 'Open pull request #84' });
    expect(chip.closest('[data-roster-row]')).toBeNull();
    await fireEvent.click(chip);
    expect(openURL).toHaveBeenCalledWith('https://github.com/example/repo/pull/84');
    expect(nav.focusedTerm).toBe('b');
    openURL.mockRestore();
  });
  it("offers a session menu without opening that session, with a keyboard anchor", async () => {
    const { sessionMenu } = await import('$lib/sessionmenu.svelte');
    store.sessions = [row('a'), row('b')];
    nav.openSession('b');
    render(SidebarRoster);
    const menu = screen.getByRole('button', { name: 'Actions for a' });
    vi.spyOn(menu, 'getBoundingClientRect').mockReturnValue({ right: 300, bottom: 120 } as DOMRect);
    await fireEvent.click(menu, { detail: 0 });
    expect(sessionMenu.request).toEqual({ id: 'a', x: 300, y: 120 });
    expect(nav.focusedTerm).toBe('b');
    sessionMenu.close();
  });
  it("leaves a PR without a URL as a noninteractive label", () => {
    store.sessions = [row('a', { prNumber: 84 })];
    render(SidebarRoster);
    expect(screen.queryByRole('button', { name: 'Open pull request #84' })).toBeNull();
    expect(document.querySelector('[data-roster-pr]')).toHaveTextContent('#84');
  });

  it("avoids repeating an orphaned session's identifier and status", () => {
    store.sessions = [row('orphan', { title: 'NOR-389', issue: 'NOR-389', agentState: 'orphaned' })];
    render(SidebarRoster);
    expect(screen.getAllByText('NOR-389')).toHaveLength(1);
    expect(document.querySelector('[data-roster-meta]')!.textContent!.trim()).toBe('Orphaned');
    expect(screen.getByRole('img', { name: 'Orphaned' }).querySelector('svg')).not.toBeNull();
    expect(document.querySelector('[data-roster-line]')).toHaveTextContent('Orphaned');
  });

  it("uses a review icon for a resting reviewer without repeating the review label", () => {
    store.sessions = [row('review', { issue: 'CE-79', delivery: 'review_pending' })];
    render(SidebarRoster);
    expect(screen.getByRole('img', { name: 'Awaiting review' })).toBeInTheDocument();
    expect(document.querySelector('[data-roster-meta]')).toHaveTextContent('CE-79');
    expect(document.querySelector('[data-roster-meta]')).not.toHaveTextContent('Awaiting review');
  });
  it("keeps working and needs-you icons when a PR is also awaiting review", () => {
    store.sessions = [row('working', { delivery: 'review_pending', agentState: 'working' }), row('waiting', { delivery: 'review_pending', agentState: 'waiting_input' })];
    render(SidebarRoster);
    expect(screen.getByRole('img', { name: 'Working' })).toBeInTheDocument();
    expect(screen.getByRole('img', { name: 'Needs you' })).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: 'Awaiting review' })).toBeNull();
  });

  it("does not repeat a routine agent notification as the status", () => {
    store.sessions = [row('review', { issue: 'CE-79', delivery: 'review_pending', lastNotification: 'Claude is waiting for your input' })];
    render(SidebarRoster);
    const rowEl = document.querySelector('[data-roster-row="review"]')!;
    expect(rowEl).not.toHaveTextContent('waiting for your input');
    expect(rowEl.querySelector('[data-roster-line]')).toHaveTextContent('Ready for review');
    expect(screen.getByRole('img', { name: 'Awaiting review' })).toBeInTheDocument();
  });

  it("keeps exit details inline with the issue", () => {
    store.sessions = [row('exited', { issue: 'NOR-507', agentState: 'exited' })];
    render(SidebarRoster);
    expect(document.querySelector('[data-roster-meta] [data-roster-line]')).toHaveTextContent('Exited');
    expect(document.querySelector('.sidebar-session-activity')).toBeNull();
  });

  it("marks only the session with Dev active and clears the mark when stopped", async () => {
    store.sessions = [row('dev', { devActive: true }), row('other')];
    render(SidebarRoster);
    expect(screen.getAllByRole('img', { name: 'Dev active' })).toHaveLength(1);
    expect(document.querySelector('[data-roster-row="dev"]')!.closest('.sidebar-session-item')).toHaveClass('dev-active');
    store.sessions = [row('dev', { devActive: false }), row('other')];
    await new Promise(resolve => setTimeout(resolve));
    expect(screen.queryByRole('img', { name: 'Dev active' })).toBeNull();
  });

  it("does not render empty SSH or Temporary sections", () => {
    store.sessions = [row('one')];
    render(SidebarRoster);
    expect(screen.queryByRole('heading', { name: /SSH|Temporary/ })).toBeNull();
  });

  it("folds project groups without changing the active session; search reopens them", async () => {
    store.sessions = [row('first', { title: 'First task' }), row('second', { project: 'web', title: 'Second task' })];
    nav.openSession('first');
    render(SidebarRoster);
    const heading = screen.getByRole('button', { name: /lola 1/i });
    await fireEvent.click(heading);
    expect(heading).toHaveAttribute('aria-expanded', 'false');
    expect(document.querySelector('[data-roster-row="first"]')).not.toBeVisible();
    expect(document.querySelector('[data-roster-row="second"]')).toBeVisible();
    expect(nav.focusedTerm).toBe('first');
    nav.sidebarQuery = 'First';
    await new Promise(resolve => setTimeout(resolve));
    expect(heading).toHaveAttribute('aria-expanded', 'true');
    expect(document.querySelector('[data-roster-row="first"]')).toBeVisible();
  });

});
