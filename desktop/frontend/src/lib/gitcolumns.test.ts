import { beforeEach, describe, expect, it } from 'vitest';
import { defaultGitColumns, fitGitColumns, readGitColumns, saveGitColumns } from './gitcolumns';
beforeEach(() => localStorage.removeItem('lola.git.columns'));
describe('Git column preferences', () => {
  it('restores hidden columns and widths while keeping the commit subject available', () => {
    saveGitColumns({ hidden: ['author', 'subject'], widths: { refs: 260, age: 90 } });
    expect(readGitColumns()).toEqual({ hidden: ['author'], widths: { refs: 260, age: 90 } });
  });
  it('bounds persisted dimensions and discards corrupt settings', () => {
    localStorage.setItem('lola.git.columns', JSON.stringify({ hidden: ['unknown'], widths: { refs: -10, subject: 9000, author: 'wide' } }));
    expect(readGitColumns()).toEqual({ hidden: [], widths: { refs: 90, subject: 1000 } });
    localStorage.setItem('lola.git.columns', 'invalid');
    expect(readGitColumns()).toEqual(defaultGitColumns());
  });
});

describe('fitting the history columns', () => {
  const wanted = [
    { id: 'refs' as const, width: 180 }, { id: 'graph' as const, width: 88 }, { id: 'subject' as const, width: 240 },
    { id: 'author' as const, width: 110 }, { id: 'sha' as const, width: 70 }, { id: 'age' as const, width: 70 },
  ];
  it('keeps every column when there is room, and before the first measurement', () => {
    expect(fitGitColumns(wanted, 0).dropped).toEqual([]);
    expect(fitGitColumns(wanted, 900).dropped).toEqual([]);
  });
  it('drops whole metadata columns by priority and never overflows', () => {
    expect(fitGitColumns(wanted, 780).dropped).toEqual(['sha']);
    expect(fitGitColumns(wanted, 640).dropped).toEqual(['sha', 'author']);
    for (let width = 400; width < 900; width += 7) expect(fitGitColumns(wanted, width).total).toBeLessThanOrEqual(width);
  });
  it('shortens Age before dropping it, and keeps branch names readable', () => {
    const tight = fitGitColumns(wanted, 600);
    expect(tight).toMatchObject({ dropped: ['sha', 'author'], shortAge: true });
    expect(tight.widths.get('refs')).toBe(180);
    const narrow = fitGitColumns(wanted, 450);
    expect([...narrow.widths.keys()]).toEqual(['refs', 'graph', 'subject']);
    expect(narrow.widths.get('refs')).toBe(180);
    expect(narrow.widths.get('subject')).toBe(142);
  });
  it('takes the extra width of a widened branch column before Age', () => {
    const fit = fitGitColumns(wanted.map(c => c.id === 'refs' ? { ...c, width: 300 } : c), 640);
    expect(fit.widths.has('age')).toBe(true);
    expect(fit.widths.get('refs')).toBeGreaterThanOrEqual(180);
  });
});
