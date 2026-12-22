export const gitColumns = [
  { id: 'refs', label: 'Branches / checkouts', width: 180, min: 90, max: 500 },
  { id: 'graph', label: 'Graph', width: 64, min: 40, max: 600 },
  { id: 'subject', label: 'Commit', width: 240, min: 160, max: 1000 },
  { id: 'author', label: 'Author', width: 110, min: 70, max: 400 },
  { id: 'sha', label: 'SHA', width: 70, min: 60, max: 340 },
  { id: 'age', label: 'Age', width: 70, min: 60, max: 200 },
] as const;
export type GitColumnID = typeof gitColumns[number]['id'];
export type GitColumnPreferences = { hidden: GitColumnID[]; widths: Partial<Record<GitColumnID, number>> };
const key = 'lola.git.columns';
export function defaultGitColumns(): GitColumnPreferences { return { hidden: [], widths: {} }; }
export function readGitColumns(): GitColumnPreferences {
  try {
    const value = JSON.parse(localStorage.getItem(key) ?? '{}');
    const result = defaultGitColumns();
    result.hidden = gitColumns.filter(c => c.id !== 'subject' && Array.isArray(value.hidden) && value.hidden.includes(c.id)).map(c => c.id);
    for (const c of gitColumns) {
      const width = value.widths?.[c.id];
      if (typeof width === 'number' && Number.isFinite(width)) result.widths[c.id] = Math.max(c.min, Math.min(c.max, width));
    }
    return result;
  } catch { return defaultGitColumns(); }
}
export function saveGitColumns(value: GitColumnPreferences) {
  try { localStorage.setItem(key, JSON.stringify(value)); } catch { /* Keep the current layout when storage is unavailable. */ }
}

const gap = 10;
const refsFloor = 180; // Below this branch names stop being readable, so everything else gives way first.
const subjectFloor = 120;
const shortAge = 40;
type GitColumnFit = { widths: Map<GitColumnID, number>; dropped: GitColumnID[]; total: number; /** Age has room for "2h", not "2h ago". */ shortAge: boolean };
// Metadata leaves whole, least useful first. Branches, graph and message always stay.
const dropOrder: GitColumnID[] = ['sha', 'author', 'age'];
function fit(columns: { id: GitColumnID; width: number }[], available: number, short: boolean): GitColumnFit {
  const widths = new Map(columns.map(column => [column.id, short && column.id === 'age' ? Math.min(shortAge, column.width) : column.width]));
  const total = () => [...widths.values()].reduce((sum, width) => sum + width + gap, gap);
  const dropped: GitColumnID[] = [];
  if (available > 0) {
    for (const id of dropOrder) {
      // Branches wider than the floor give the difference before Age goes.
      const spare = id === 'age' ? Math.max(0, (widths.get('refs') ?? 0) - refsFloor) : 0;
      if (total() - spare <= available) break;
      if (widths.delete(id)) dropped.push(id);
    }
    const shrink = (id: GitColumnID, floor: number) => {
      const width = widths.get(id);
      if (width !== undefined && total() > available) widths.set(id, Math.max(Math.min(width, floor), width - (total() - available)));
    };
    shrink('refs', refsFloor);
    shrink('subject', subjectFloor);
    shrink('refs', gitColumns[0].min);
  }
  return { widths, dropped, total: total(), shortAge: short && widths.has('age') };
}
/** Fits the wanted columns into `available` px. 0 means not measured yet: nothing is dropped. */
export function fitGitColumns(columns: { id: GitColumnID; width: number }[], available: number): GitColumnFit {
  const full = fit(columns, available, false), short = fit(columns, available, true);
  const refs = (value: GitColumnFit) => value.widths.get('refs') ?? 0;
  return short.dropped.length < full.dropped.length || (short.shortAge && refs(short) > refs(full)) ? short : full;
}
