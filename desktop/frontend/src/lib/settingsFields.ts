// Shared language for workspace defaults and per-project overrides.
//
// Captions are plain words; the config.toml key a caption edits is secondary
// text (FIELD_KEYS), shown beside the caption for whoever reads the file.
export const PICKUP_FIELDS = {
  matchMode: "Label matching",
  dedupMode: "Avoid starting twice",
  onSentSetLabel: "Label to add when started",
};
export const LABEL_MATCHING = [
  { id: "any", label: "Any label" },
  { id: "all", label: "All labels" },
];
export const REPEAT_PICKUP = [
  { id: "label", label: "Add a label when an issue is started" },
  { id: "seen", label: "Remember started issues on this computer" },
  { id: "state", label: "Rely on the issue leaving its workflow state" },
];
export const ENTRY_FORMAT: Record<string, string> = {
  Symlinks: "One path per line.",
  "Post-create": "One command per line.",
  "Dev commands": "One command per line.",
  Env: "KEY=value, one per line.",
  "Match labels": "One Linear label ID per line.",
  "Workflow states": "One Linear workflow state ID per line.",
  "Priority sort": "One sort key per line.",
};
/** The config.toml key behind each caption, shown as secondary text. */
export const FIELD_KEYS: Record<string, string> = {
  [PICKUP_FIELDS.matchMode]: "match_mode",
  [PICKUP_FIELDS.dedupMode]: "dedup_mode",
  [PICKUP_FIELDS.onSentSetLabel]: "on_sent_set_label",
  "Match labels": "match_labels",
  "Workflow states": "state_ids",
};

export function settingsSaveError(error: unknown): { summary: string; description?: string; details?: string } {
  const message = String(error).replace(/^(?:(?:RuntimeError|Error):\s*)+/, '');
  // A reload rejection may contain several projects' old validation errors.
  // Keep the recovery advice first. Recommending edits here would send the
  // user back to change settings the app already validated and saved.
  if (message.startsWith("Settings saved.")) {
    const [summary, ...details] = message.split("\n\n");
    return { summary, details: details.join("\n\n") };
  }
  const projects = new Set<string>();
  const other: string[] = [];
  for (const line of message.split('\n')) {
    const match = line.match(/^project "([^"]+)" polling: dedup_mode=label requires (?:on_sent_set_label|match_labels)\b/);
    if (match) projects.add(match[1]);
    else if (line.trim()) other.push(line);
  }
  if (!projects.size) return { summary: message };
  return {
    summary: `Label-based pickup needs labels for ${projects.size === 1 ? '1 project' : `${projects.size} projects`}.`,
    // Named by the captions the forms show, so the fix can be found by reading.
    description: `In Project defaults or the affected project, choose “${REPEAT_PICKUP[1].label}” under ${PICKUP_FIELDS.dedupMode}, or set Match labels and ${PICKUP_FIELDS.onSentSetLabel}.`,
    details: [`Affected projects: ${[...projects].join(', ')}.`, ...other].join('\n'),
  };
}
