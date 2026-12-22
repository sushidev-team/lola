const TAIL = 16;

/** Splits a branch name so CSS can cut the middle: `head` shrinks with an ellipsis, `tail` stays. */
export function middleParts(name: string): { head: string; tail: string } {
  if (name.length <= TAIL) return { head: name, tail: "" };
  // Start the kept end at a word, so it reads as one.
  const end = name.slice(-TAIL), word = end.search(/[/_.-]/);
  const cut = name.length - TAIL + (word >= 0 && word < TAIL - 4 ? word : 0);
  return { head: name.slice(0, cut), tail: name.slice(cut) };
}
