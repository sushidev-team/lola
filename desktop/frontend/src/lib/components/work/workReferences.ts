export type ReferenceKind = "project" | "manager";
export type Reference = { kind: ReferenceKind; query: string; from: number; to: number };

// A shortcut is only a request to show suggestions. Selecting a result turns
// that span into a chip. Nothing in pasted text acquires sharing permission.
export function referenceAt(
  text: string, caret: number, projects: string[], managers: string[],
): Reference | undefined {
  const before = text.slice(0, caret);
  if (managers.length && before.startsWith("@")) {
    const query = before.slice(1);
    // Keep supporting pasted handoffs like "@Release watch Check CI".
    // Prefer the longest full name when two managers share a prefix.
    const normalized = query.toLowerCase();
    const exact = managers.filter(name =>
      normalized.startsWith(name.toLowerCase()) && /\s/.test(query.charAt(name.length))
    ).sort((a,b) => b.length - a.length)[0];
    const partial = managers.some(name => name.toLowerCase().startsWith(normalized));
    if (exact && !partial) return {kind:"manager", query:exact, from:0, to:1+exact.length};
    if (partial || !/\s/.test(query)) return {kind:"manager", query, from:0, to:caret};
  }

  const from = before.lastIndexOf("#");
  if (!projects.length || from < 0 || (from && !/\s/.test(before[from-1]))) return;
  // Leave Markdown headings, issue numbers, URL fragments and the rest of
  // a word under the caret alone. Labels can contain spaces.
  const query = before.slice(from+1);
  if (/^[\s#\d]/.test(query) || /[\r\n]/.test(query) || /[\p{L}\p{N}_-]/u.test(text.charAt(caret))) return;
  if (query && !/^[\p{L}\p{M}\p{N}_.-]+$/u.test(query) &&
      !projects.some(label => label.toLowerCase().startsWith(query.toLowerCase()))) return;
  return {kind:"project", query, from, to:caret};
}

export function removeReference(text: string, {from,to}: Reference) {
  const prefix = text.slice(0,from);
  let suffix = text.slice(to);
  if (!prefix) suffix = suffix.trimStart();
  else if (/[ \t]$/.test(prefix) && /^[ \t]/.test(suffix)) suffix = suffix.slice(1);
  return prefix + suffix;
}
