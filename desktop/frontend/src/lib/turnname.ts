const TURN = /^turn (\d+)(?: · (.*))?$/i;

/** What a recorded turn is called everywhere: "Turn 2", "Baseline", "Before restore". The checkpoint
 * number is only a fallback, since it counts lola's own markers too and so never matches the turn. */
export function turnName(c: { seq: number; label: string }): string {
  if (/^(start|baseline)$/i.test(c.label)) return "Baseline";
  if (/^before restore/i.test(c.label)) return "Before restore";
  const turn = TURN.exec(c.label);
  return turn ? `Turn ${turn[1]}` : c.label || `Checkpoint ${c.seq}`;
}

/** What the turn did, when its label says so. */
export const turnNote = (c: { label: string }): string => TURN.exec(c.label)?.[2] ?? "";

/** Recorded by lola around the agent's work, not by a turn of it. */
export const isMarker = (c: { label: string }): boolean => /^(start|baseline$|before restore)/i.test(c.label);
