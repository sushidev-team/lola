import { nav } from './nav.svelte';
import { store, type SessionInfo } from './store.svelte';
import { rosterGroups, rosterLine, stateGlyph } from './sessionview';
import { planStage, stageFor } from './stage';
import { displayFor } from './theme';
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

/** `failing` asks for a red mark before words that stay neutral: broken, but nobody waits on you. */
export type RosterPhrase = { text: string; tone: 'orange' | 'bad' | 'faint'; detail: string; failing?: boolean };

/**
 * The one status phrase a row carries: the most urgent fact, once. It is coloured exactly when the
 * session is in the waiting queue, so the coloured rows are the ones the waiting count counts.
 * Everything it leaves out is in `detail`, for the tooltip.
 */
export function rosterPhrase(s: SessionInfo, now: number, stopped = false): RosterPhrase {
  const line = rosterLine(s, now, stopped);
  if (line.tone === 'orange') return { text: line.text, tone: 'orange', detail: '' };
  const raw = s.headline || s.lastNotification || s.board?.current || '';
  const report = /^(?:Claude|Codex|OpenCode) is waiting for your input[.!]?$/i.test(raw) ? '' : raw;
  const quiet = (text: string, detail = report): RosterPhrase => ({ text, tone: 'faint', detail: detail === text ? '' : detail });
  if (s.plan?.gate === 'submitted') return { text: 'Plan needs approval', tone: 'orange', detail: report };

  const stage = stageFor(s.delivery, s.reacting) ?? planStage(s.plan?.gate);
  if (line.tone === 'bad' && stage) {
    const waits = waitingQueue([s]).length > 0 || stage.label.endsWith('needs you');
    const text = stage.label.replace(' · needs you', '').replace(' · ci retry ', ', retry ');
    return waits ? { text, tone: s.delivery === 'changes_requested' ? 'orange' : 'bad', detail: report }
      : { ...quiet(text), failing: s.delivery !== 'changes_requested' };
  }
  const at = displayFor(s.agentState ?? '');
  if (stopped || s.board?.blocked) return quiet(line.text);
  if (at === 'working') return quiet(report || (s.currentTool ? '' : stage?.label) || line.text.replace(/( · )?#\d+$/, ''));
  if (s.delivery === 'review_pending' && at === 'idle') return quiet('Ready for review');
  if (stage && !(s.delivery === 'draft' && at !== 'idle')) return quiet(stage.label === 'Closed' ? 'PR closed' : stage.label);
  if (at !== 'idle') return quiet(line.text.replace(/( · )?#\d+$/, ''));
  return quiet(report || line.text.replace(/( · )?#\d+$/, ''), report ? line.text : '');
}

/**
 * The state mark, the same in the roster and in the open session: the agent's, except that a resting
 * session shows where its pull request got to. Whether you have seen its last turn is a fact about
 * you, so it is `unread` beside the mark and opening the session never changes the mark.
 */
export function rosterMark(s: SessionInfo, seenAt = 0): { glyph: string; label: string; cls: string; unread: boolean } {
  const unread = stateGlyph(s, seenAt).glyph === '●' && s.delivery !== 'merged' && !waitingQueue([s]).length;
  return { ...stateMark(s), unread };
}
export const UNREAD_LABEL = 'Finished since you last looked';

function stateMark(s: SessionInfo) {
  const mark = stateGlyph(s, Infinity);
  if (mark.glyph === '◉' || mark.glyph === '◐') return mark;
  if (waitingQueue([s]).length) return s.delivery === 'changes_requested'
    ? { glyph: '◉', label: 'Changes requested', cls: '' } : { glyph: 'broken', label: 'Needs you', cls: '' };
  if (s.delivery === 'merged') return { glyph: 'done', label: 'Merged', cls: '' };
  if (displayFor(s.agentState ?? '') !== 'idle') return mark;
  if (s.delivery === 'review_pending') return { glyph: 'review', label: 'Awaiting review', cls: '' };
  if (s.delivery === 'approved') return { glyph: 'approved', label: 'Approved', cls: '' };
  return mark;
}

/** The mark of a session that has left the list. */
export function endedMark(e: { prNumber?: number; reason?: string }) {
  return (e.prNumber ?? 0) > 0 && e.reason === `PR #${e.prNumber} merged`
    ? { glyph: 'done', label: 'Merged', cls: '' } : { glyph: '✕', label: 'Session closed', cls: '' };
}

/** What to open when nobody has chosen: who waits on a person, then who works, then the last one alive. */
export function initialSession(rows: SessionInfo[]): SessionInfo | undefined {
  const waiting = waitingQueue(rows)[0];
  if (waiting) return rows.find(r => r.id === waiting.id);
  const recent = (list: SessionInfo[]) => [...list].sort((a, b) => activeAt(b) - activeAt(a))[0];
  const alive = rows.filter(r => !['gone', 'orphaned'].includes(displayFor(r.agentState || '')) && r.delivery !== 'merged');
  return recent(alive.filter(r => displayFor(r.agentState || '') === 'working')) ?? recent(alive) ?? rows[0];
}
function activeAt(s: SessionInfo): number {
  const at = (v: unknown) => toMillis(v as string) || 0;
  return Math.max(at(s.lastActivityAt), at(s.agentStateSince)) || at(s.firstSeen);
}
