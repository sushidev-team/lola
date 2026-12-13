import { nav } from './nav.svelte';
import { store, type SessionInfo } from './store.svelte';
import { rosterGroups, rosterLine } from './sessionview';
import { waitingQueue } from './queue';
import { matchesTriageFor } from './filters';
import { makeScope, type ScopeMatcher } from './scope';
import { toMillis } from './time';

export type RosterFilter = { query: string; triage: string; scoped: boolean; project: string; scope?: ScopeMatcher | null };
export function rosterMatches(s: SessionInfo, filter: RosterFilter, projectLabel: string): boolean {
  if (filter.triage === 'Ended') return false;
  if (filter.scope) { if (!filter.scope(s)) return false; }
  else if (filter.scoped && s.project !== filter.project) return false;
  if (filter.triage === 'Needs You' ? !waitingQueue([s]).length
    : !matchesTriageFor(s, filter.triage)) return false;
  const words = filter.query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
  const haystack = [s.title, s.issue, s.branch, s.id, projectLabel, s.prNumber ? `#${s.prNumber}` : ''].join(' ').toLocaleLowerCase();
  return words.every(word => haystack.includes(word));
}
type RecentSession = { id: string; lastActivityAt?: string; agentStateSince?: string; endedAt?: string; firstSeen?: string };

export function recentSessionGroups<T extends RecentSession>(rows: T[], now: number) {
  const date = new Date(now);
  const midnight = (daysAgo: number) => new Date(date.getFullYear(), date.getMonth(), date.getDate() - daysAgo).getTime();
  const today = midnight(0);
  const yesterday = midnight(1);
  const week = midnight(6); // Seven local calendar dates, including today.
  function period(at: number): string {
    if (!at) return 'Date unknown';
    if (at > now - 3_600_000) return 'Last hour';
    if (at >= today) return 'Earlier today';
    if (at >= yesterday) return 'Yesterday';
    if (at >= week) return 'Last 7 days';
    return 'Older';
  }

  const ranked = rows.map(row => {
    const activity = Math.max(toMillis(row.lastActivityAt) || 0, toMillis(row.agentStateSince) || 0);
    const active = toMillis(row.endedAt) || activity || toMillis(row.firstSeen) || 0;
    return { row, at: nav.seenAt(row.id) || active, active };
  });
  ranked.sort((a, b) => b.at - a.at || b.active - a.active || a.row.id.localeCompare(b.row.id));
  const groups: { key: string; label: string; rows: T[] }[] = [];
  for (const { row, at } of ranked) {
    const label = period(at);
    const last = groups.at(-1);
    if (last?.label === label) last.rows.push(row);
    else groups.push({ key: label, label, rows: [row] });
  }
  return groups;
}

export function rosterOwner(id: string) {
  const parent = store.sessionById(id)?.agentTabParent;
  return parent && store.sessionById(parent) ? parent : id;
}

/** Read at each leaf so rendering, initial selection and keyboard navigation share the same rows. */
export function sidebarRosterGroups(now = Date.now()) {
  const label = (name: string) => store.displayNameFor(name);
  const filter = { query: nav.sidebarQuery, triage: nav.triage, scoped: nav.scoped, project: nav.project, scope: makeScope(nav.scopeNames, store.projects) };
  // Keep the full list for conversation routing and approvals. A tab belongs
  // to its owner's row, even when only the tab matches the active filter.
  const sessions = store.rosterSessions;
  const matching = new Set(sessions.filter(s => rosterMatches(s, filter, label(s.project)))
    .map(s => s.agentTabParent ? rosterOwner(s.id) : s.id));
  const rows = sessions.filter(s => matching.has(s.id));
  if (nav.recents) {
    return recentSessionGroups(rows, now);
  }
  return rosterGroups(rows, store.projects.map(p => p.name), label);
}

export function visibleRoster() {
  return sidebarRosterGroups().flatMap(group => group.rows);
}

export function rosterActivity(s: SessionInfo, now: number, stopped = false) {
  const line = rosterLine(s, now, stopped);
  if (line.tone !== 'faint' || stopped || s.board?.blocked) return { ...line, compact: false, detail: line.text };
  const report = s.headline ? `≈ ${s.headline}` : s.lastNotification || s.board?.current;
  const routine = /^(?:Claude|Codex|OpenCode) is waiting for your input[.!]?$/i.test(report || '');
  if (report && !routine) return { ...line, text: report, compact: false, detail: report };
  return { ...line, compact: true, detail: report || line.text, text: s.prNumber ? line.text.replace(` · #${s.prNumber}`, '').replace(new RegExp(`^#${s.prNumber}$`), '') : line.text };
}
