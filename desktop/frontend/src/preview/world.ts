// The scripted daemon behind the design preview. Data only: ids, hosts and people are literals,
// and a write is acknowledged without changing anything.
//
// The busy world is dense on purpose. It holds every agent and delivery state at least once,
// long titles, a stack, a red CI run, a blocked agent and a long conversation, because a screen
// that only ever sees three tidy rows hides its own problems.

type Row = Record<string, unknown>;
export interface World {
  alive: boolean;
  sessions: Row[];
  events: Row[];
  projects: Row[];
  groups: Row[];
  status: Row;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  methods: Record<string, (...args: any[]) => unknown>;
}

const MIN = 60_000;
const ago = (minutes: number) => new Date(Date.now() - minutes * MIN).toISOString();
const ageText = (m: number) => (m < 60 ? `${m}m` : m < 1440 ? `${Math.floor(m / 60)}h${m % 60 ? String(m % 60).padStart(2, "0") + "m" : ""}` : `${Math.floor(m / 1440)}d`);

function session(s: Row & { id: string; title: string; minutes?: number }): Row {
  const { minutes = 12, pr = 0, project = "storefront", issue = "", ...rest } = s as Row & { minutes?: number; pr?: number; project?: string; issue?: string };
  const agentState = (rest.agentState as string) ?? "working";
  const delivery = (rest.delivery as string) ?? (pr ? "ci_pending" : "none");
  return {
    project, issue,
    branch: issue ? `lola/${issue.toLowerCase()}` : `lola/${rest.id}`,
    agent: "claude", model: "claude-opus-5-6",
    status: agentState === "waiting_input" ? "needs_input" : delivery !== "none" ? delivery : agentState,
    prUrl: pr ? `https://github.com/northwind/${project}/pull/${pr}` : "", prNumber: pr,
    checks: "", review: "", tmuxName: `lola-${rest.id}`, source: "linear",
    worktree: `/Users/dev/.lola/worktrees/${project}/${rest.id}`,
    age: ageText(minutes), firstSeen: ago(minutes + 60), agentState, delivery,
    agentStateSince: ago(minutes), statusSince: ago(minutes), lastActivityAt: ago(Math.min(minutes, 2)),
    atPrompt: agentState === "idle" || agentState === "waiting_input",
    canOpenAgentTab: true, ciRetries: 0, escalated: false, reacting: "",
    usage: { agent: "claude", tokens: 1_200_000 + minutes * 91_000, todayTokens: 640_000 + minutes * 20_000, totalUsd: 4.2, todayUsd: 2.1, level: minutes % 4, percentile: 40 + (minutes % 50), of: 86 },
    ...rest,
  };
}

const board = {
  phase: "Implementing", hasProgress: true, percent: 62, done: 3, total: 5, current: "Wire the reminder schedule to the due date",
  todos: [
    { text: "Read the balance presenter", state: "done" }, { text: "Move due dates into one helper", state: "done" },
    { text: "Remove the chart", state: "done" }, { text: "Wire the reminder schedule to the due date", state: "active" },
    { text: "Cover split payments", state: "todo" },
  ],
  checks: [{ name: "npm test", state: "pass", summary: "212 passed", evidence: "observed" }, { name: "svelte-check", state: "fail", summary: "2 errors in Period.svelte", evidence: "observed" }],
  updatedAt: ago(1), updatedAgo: "1m",
};
const tasks = [
  { id: "T1", kind: "task", text: "Show the account balance and every due date on one page", state: "doing", author: "agent", updatedAt: ago(9) },
  { id: "R1", parentId: "T1", kind: "requirement", text: "Due dates follow the accounting period", state: "done", author: "agent", updatedAt: ago(8) },
  { id: "R2", parentId: "T1", kind: "requirement", text: "Split payments list each instalment", state: "doing", author: "human", updatedAt: ago(5) },
  { id: "R3", parentId: "T1", kind: "requirement", text: "Overdue amounts are announced to screen readers", state: "todo", author: "human", updatedAt: ago(5) },
  { id: "T2", kind: "task", text: "Send reminders three days before the due date", state: "todo", author: "agent", updatedAt: ago(9) },
  { id: "T3", kind: "task", text: "Remove the legacy balance chart", state: "done", author: "agent", updatedAt: ago(20) },
];

const SESSIONS = [
  session({ id: "s1", issue: "NOR-414", title: "Account balance and due dates with reminders", agentState: "waiting_input", inputReason: "permission_prompt", delivery: "review_pending", pr: 352, checks: "pass", minutes: 40, headline: "Wants to run git commit", board, tasks, devActive: true, devCommands: ["npm run dev"], devUrls: ["http://localhost:5173"] }),
  session({ id: "s2", issue: "NOR-411", title: "Which period should the balance chart cover?", agentState: "waiting_input", inputReason: "question", minutes: 22, headline: "Which period should the chart cover?" }),
  session({ id: "s3", project: "ledger", issue: "LED-88", title: "Export the ledger as CSV", agentState: "idle", delivery: "changes_requested", review: "changes_requested", pr: 77, checks: "pass", minutes: 95 }),
  session({ id: "s6", issue: "NOR-329", title: "Build out the system-template library to meet the pricing tier counts promised on the website", agentState: "working", delivery: "ci_failed", checks: "fail", pr: 304, minutes: 43, reacting: "ci retry 1/2", currentTool: "Bash", headline: "Reproducing the failing snapshot test" }),
  session({ id: "s8", issue: "NOR-402", title: "Extract the invoice presenter so the PDF and the mail share one shape", minutes: 12, board, tasks, currentTool: "Edit", headline: "Moving totals into InvoicePresenter" }),
  session({ id: "s9", issue: "NOR-397", title: "Add a rate limit to the export endpoint", agent: "codex", model: "gpt-5.5-codex", minutes: 64, headline: "Running the integration suite" }),
  session({ id: "s10", project: "ledger", issue: "LED-90", title: "Fix the rounding on split payments", delivery: "ci_pending", checks: "pending", pr: 79, minutes: 31 }),
  session({ id: "s4", issue: "NOR-388", title: "Split the settings form into tabs", agentState: "idle", delivery: "review_pending", pr: 341, checks: "pass", minutes: 192, board: { ...board, percent: 100, done: 5, current: "" } }),
  session({ id: "s5", issue: "NOR-390", title: "Migrate the reminder emails to the new template", agentState: "idle", delivery: "approved", pr: 345, checks: "pass", review: "approved", minutes: 75 }),
  session({ id: "s7", project: "platform", issue: "PLA-12", title: "Move the queue worker to its own container", agentState: "idle", minutes: 8, headline: "Done. The worker runs in its own container and drains cleanly." }),
  session({ id: "s11", project: "platform", issue: "PLA-19", title: "Rotate the signing key without downtime", agentState: "dead", delivery: "none", minutes: 310 }),
  session({ id: "s13", issue: "NOR-408", title: "Retire the legacy period picker", agentState: "exited", delivery: "merged", pr: 330, minutes: 480 }),
  session({ id: "t1", project: "", title: "Scratch shell", agent: "", source: "manual", location: "temporary", agentState: "shell", minutes: 26, branch: "", worktree: "/Users/dev/scratch" }),
];

const project = (name: string, label: string, over: Row = {}): Row => {
  const mine = SESSIONS.filter((s) => s.project === name);
  return {
    name, label, path: `/Users/dev/code/${name}`, repo: `northwind/${name}`, defaultBranch: "main", agent: "claude", agentBin: "/usr/local/bin/claude",
    agentOk: true, pathOk: true, repoConfigured: true, pollCount: 1, pollsEnabled: 1, polls: [name], lastRun: ago(2),
    sessions: mine.length, liveCounted: mine.filter((s) => s.agentState !== "dead" && s.agentState !== "exited").length,
    needsYou: mine.filter((s) => s.agentState === "waiting_input").length, ciRed: mine.filter((s) => s.delivery === "ci_failed").length,
    openPrs: mine.filter((s) => s.prNumber && s.delivery !== "merged").length, ...over,
  };
};
const PROJECTS = [
  project("storefront", "Storefront", { group: "product" }), project("ledger", "Ledger", { group: "product" }),
  project("platform", "Platform", { group: "infra" }), project("docs", "Docs site", { group: "infra", pollsEnabled: 0 }),
  project("mobile", "Mobile app", { lastError: "label “agent-ready” no longer exists in Linear" }),
];
const GROUPS = [{ name: "product", label: "Product", position: 0 }, { name: "infra", label: "Infrastructure", position: 1 }];

const quota = (agent: string, five: number, week: number) => ({ agent, plan: agent === "claude" ? "Max" : "Pro", at: ago(1), windows: [{ label: "5h", usedPercent: five, resetsAt: ago(-140) }, { label: "7d", usedPercent: week, resetsAt: ago(-4200) }] });
const STATUS = {
  runtimeOk: true, linearOk: true, host: "studio.local",
  polls: PROJECTS.map((p) => ({ name: p.name, enabled: p.pollsEnabled === 1, lastRun: "2m", lastSpawn: "1h", running: false })),
  usage: { day: "2026-12-22", tokens: 38_400_000, weighted: 9_100_000, todayUsd: 41.2, budgetTokens: 20_000_000, projects: PROJECTS.slice(0, 3).map((p, i) => ({ name: p.name, tokens: 22_000_000 / (i + 1), weighted: 5_200_000 / (i + 1) })), quotas: [quota("claude", 61, 38), quota("codex", 12, 84)] },
};

const EVENTS = Array.from({ length: 24 }, (_, i) => {
  const s = SESSIONS[i % 11];
  const [from, to] = [["working", "needs_input"], ["working", "ci_failed"], ["review_pending", "approved"], ["approved", "merged"], ["ci_failed", "working"]][i % 5];
  return { id: `e${i}`, issue: s.issue || s.id, title: s.title, from, to, ago: ageText(3 + i * 11), at: ago(3 + i * 11) };
});

// --- conversation ------------------------------------------------------------

const ANSWER = `The balance and every due date now come from **one helper**, so the page and the reminder mail can no longer disagree.

### What changed
- \`src/lib/due.ts\` computes due dates from the accounting period
- \`Period.svelte\` lost the chart and 41 lines with it
- Reminders go out three days before the due date

\`\`\`ts
export function dueDates(period: Period, invoices: Invoice[]): DueDate[] {
  return invoices
    .filter((i) => within(period, i.issuedAt))
    .map((i) => ({ id: i.id, due: addDays(i.issuedAt, i.terms), open: i.total - i.paid }));
}
\`\`\`

| Case | Before | After |
| --- | --- | --- |
| Split payment | one date | one per instalment |
| Credit note | shown as due | hidden |

I did not touch the PDF export. It still reads the old field, so it needs [NOR-402](https://linear.app/northwind/issue/NOR-402) first.`;

function story(live: boolean): Row[] {
  const out: Row[] = [];
  let at = 58;
  const add = (kind: string, turn: string, over: Row) => {
    const i = out.length;
    out.push({ id: `f${i}`, order: i, seq: i + 1, at: ago((at -= 0.9)), kind, turn, ...over });
  };
  const tool = (turn: string, name: string, category: string, summary: string, over: Row = {}) => add("tool", turn, { tool: { name, category, summary, status: "ok", durationMs: 400 + ((out.length * 737) % 9000), hasOutput: true, ...over } });
  add("user", "t0", { text: "Show the account balance and all due dates on one page, and remind people before a due date. The chart can go." });
  add("text", "t0", { text: "I'll read the presenter and the period view first, then move the due-date rules into one place." });
  tool("t0", "Read", "read", "src/Period.svelte");
  tool("t0", "Read", "read", "src/lib/balance.ts");
  tool("t0", "Grep", "read", "dueDate in src/");
  tool("t0", "Edit", "edit", "src/lib/due.ts", { added: 38, removed: 0 });
  tool("t0", "Edit", "edit", "src/Period.svelte", { added: 12, removed: 41 });
  add("text", "t0", { text: "The rules live in one helper now. Next I'm checking them against split payments, which used to collapse into a single date." });
  tool("t0", "Bash", "run", "npm test -- --run due", { status: "error", detail: "npm test -- --run due", preview: "FAIL src/lib/due.test.ts > split payments\nAssertionError: expected 1 to be 3" });
  tool("t0", "Edit", "edit", "src/lib/due.ts", { added: 9, removed: 3 });
  tool("t0", "Bash", "run", "npm test -- --run", { detail: "npm test -- --run", preview: "Test Files  12 passed (12)\n     Tests  212 passed (212)" });
  add("text", "t0", { text: ANSWER });
  add("user", "t1", { text: "Good. Credit notes should stay visible but greyed out, and overdue amounts need to be announced to screen readers." });
  tool("t1", "Read", "read", "src/lib/components/DueRow.svelte");
  tool("t1", "Edit", "edit", "src/lib/components/DueRow.svelte", { added: 14, removed: 2 });
  add("text", "t1", { text: "Credit notes are back, muted and without a due date. Overdue rows now carry a visually hidden “overdue” before the amount." });
  tool("t1", "Bash", "run", "npm test -- --run", { status: live ? "running" : "ok", preview: live ? "" : "212 passed" });
  if (!live) add("text", "t1", { text: "All 212 tests pass. Ready for you to look at." });
  return out;
}
const permission = { kind: "permission", hash: "p1", since: ago(2), lines: ["Bash command", "", "git commit -m \"Show balance and due dates on one page\"", "Commit the staged changes", "", "Do you want to proceed?"], choices: [{ key: "1", label: "Yes" }, { key: "2", label: "Yes, and don't ask again for git commit" }, { key: "3", label: "No" }] };
const question = { kind: "question", hash: "q1", since: ago(1), lines: ["Which period should the balance chart cover?"], choices: [{ key: "1", label: "Current month", detail: "Matches the due-date reminders" }, { key: "2", label: "Last 30 days", detail: "Rolls every day" }, { key: "3", label: "Current quarter" }, { key: "4", label: "Type something." }] };

// --- diff and git --------------------------------------------------------------

const patch = `@@ -1,9 +1,14 @@
 import { addDays, within } from "./period";
-import { chartPoints } from "./chart";
+import type { DueDate, Invoice, Period } from "./types";
 
-export function due(invoice) {
-  return addDays(invoice.issuedAt, 14);
+/** Every open due date of a period, one per instalment. */
+export function dueDates(period: Period, invoices: Invoice[]): DueDate[] {
+  return invoices
+    .filter((i) => within(period, i.issuedAt))
+    .flatMap((i) => i.instalments.map((n) => ({ id: i.id, due: addDays(i.issuedAt, n.terms), open: n.total - n.paid })));
 }
 
 export function overdue(date: DueDate, now = new Date()) {
-  return date.open > 0 && date.due < now;
+  return date.balance > 0 && date.due < now;
 }`;
const FILES = ["src/lib/due.ts", "src/Period.svelte", "src/lib/components/DueRow.svelte", "src/lib/due.test.ts", "src/mail/reminder.mjml", "package.json"].map((path, i) => ({ path, status: i === 0 || i === 3 ? "added" : "modified", additions: 9 + i * 7, deletions: i * 5, patch }));
const diff = { session: "s1", base: "main", mergeBase: "9f3c2ab", files: FILES };

const sha = (i: number) => (0x9f97d1f + i * 7_654_321).toString(16).padStart(7, "0").repeat(6).slice(0, 40);
const SUBJECTS = ["Show balance and due dates on one page", "Merge pull request #350 from northwind/export-limits", "Rate limit the export endpoint", "Return 429 with a retry hint", "Bump vite to 8.3", "Merge branch 'reminders'", "Send reminders three days early", "Cover split payments", "Keep credit notes out of the total", "Release 4.12.0", "Tidy the period picker", "Fix the rounding on instalments", "Document the reminder schedule", "Add the ledger export", "Start the 4.12 cycle"];
const PEOPLE = ["Mara Lindt", "Jonas Weber", "dependabot[bot]", "Priya Nair"];
const parents: Record<number, number[]> = { 0: [1], 1: [4, 2], 2: [3], 3: [5], 4: [5], 5: [8, 6], 6: [7], 7: [9], 8: [9] };
const commits = SUBJECTS.map((subject, i) => ({ sha: sha(i), parents: (parents[i] ?? (i + 1 < SUBJECTS.length ? [i + 1] : [])).map(sha), subject, author: PEOPLE[i % 4], email: "", date: ago(14 + i * i * 37), refs: [] }));
const ref = (name: string, i: number, over: Row = {}) => ({ name, fullName: (over.remote ? "refs/remotes/" : "refs/heads/") + name, sha: sha(i), remote: false, current: false, ...over });
const snapshot = {
  path: "/Users/dev/code/storefront", branch: "main", head: sha(0), upstream: "origin/main", commits,
  refs: [ref("main", 0, { current: true, upstream: "refs/remotes/origin/main", ahead: 1, behind: 0 }), ref("feature/export-limits", 2), ref("feature/reminders", 6), ref("lola/nor-402", 4), ref("lola/nor-414", 0), ref("origin/main", 1, { remote: true }), ref("origin/feature/export-limits", 2, { remote: true }), ref("origin/dependabot/vite-8.3", 4, { remote: true })],
  remotes: [{ name: "origin", host: "github.com", owner: "northwind", repo: "northwind/storefront", avatarUrl: "" }],
  worktrees: [{ path: "/Users/dev/code/storefront", branch: "main", head: sha(0), locked: false, prunable: false, blocked: false, changes: 4 }, { path: "/Users/dev/.lola/worktrees/storefront/s8", branch: "lola/nor-402", head: sha(4), locked: false, prunable: false, blocked: false, changes: 7, added: 2, modified: 5 }],
  files: [{ path: "src/lib/due.ts", oldPath: "", index: "A", worktree: " ", untracked: false, conflict: false }, { path: "src/Period.svelte", oldPath: "", index: "M", worktree: "M", untracked: false, conflict: false }, { path: "src/lib/components/DueRow.svelte", oldPath: "", index: " ", worktree: "M", untracked: false, conflict: false }, { path: "notes/reminders.md", oldPath: "", index: "?", worktree: "?", untracked: true, conflict: false }],
  signing: { enabled: true, format: "ssh", key: "" }, hasMore: false,
};

// --- review, hub, settings -------------------------------------------------------

// The app accepts bitmaps only, so the drawing is rasterized as it is asked for.
const png = async (svg: string) => {
  const img = new Image();
  img.src = `data:image/svg+xml;base64,${btoa(svg)}`;
  await img.decode();
  const c = Object.assign(document.createElement("canvas"), { width: 1280, height: 800 });
  c.getContext("2d")!.drawImage(img, 0, 0);
  return { mime: "image/png", dataURL: c.toDataURL("image/png") };
};
const shot = (dark: boolean) => `<svg xmlns="http://www.w3.org/2000/svg" width="1280" height="800" viewBox="0 0 1280 800"><rect width="1280" height="800" fill="${dark ? "#17181d" : "#f6f6f4"}"/><rect width="1280" height="64" fill="${dark ? "#202229" : "#fff"}"/><text x="40" y="40" font-family="Helvetica" font-size="20" font-weight="600" fill="${dark ? "#eee" : "#222"}">Storefront</text><rect x="40" y="110" width="560" height="260" rx="14" fill="${dark ? "#202229" : "#fff"}"/><text x="72" y="170" font-family="Helvetica" font-size="18" fill="#888">Balance</text><text x="72" y="232" font-family="Helvetica" font-size="52" font-weight="700" fill="${dark ? "#fff" : "#111"}">4,280.50</text>${[0, 1, 2, 3].map((i) => `<rect x="640" y="${110 + i * 84}" width="600" height="68" rx="12" fill="${dark ? "#202229" : "#fff"}"/><rect x="664" y="${136 + i * 84}" width="180" height="14" rx="7" fill="#9994"/><rect x="1120" y="${136 + i * 84}" width="90" height="14" rx="7" fill="${i ? "#9994" : "#e5484d"}"/>`).join("")}</svg>`;
const REVIEW_BODY = `## Summary
Customers see their balance and every due date on one page, and get a reminder three days before.

## Changes
- **Balance and due dates share one page**
  New: The period page lists each open amount with its date.
  Includes:
  - Split payments list each instalment
  - Credit notes stay visible, muted
- **Reminders before a due date**
  New: A mail goes out three days early.
- **The balance chart is gone**
  Updated: The page loads without the chart library.

## Verification
- npm test passed (212 tests)

## Risks
- **Customers in other time zones could get a reminder a day early**
  Likelihood: low; Impact: medium; Outcome: The mail names a date that is still four days away.
  Assess: Send a reminder for an account in Auckland.
  Basis: Dates are computed in UTC.

## Agent confidence
Score: 82/100
Basis: Tests pass; real mail clients were not checked.
`;
const art = (id: string) => ({ id, mime: "image/png", bytes: 2400, width: 1280, height: 800 });
const pkg = { version: 1, id: "pkg-1", session: "s1", repo: "northwind/storefront", pr: 352, title: "Account balance and due dates with reminders", body: REVIEW_BODY, base: "main", head: sha(0), createdAt: ago(30), artifacts: [art("light.svg"), art("dark.svg")], screens: [{ title: "Balance page", caption: "Balance beside the open due dates", before: "dark.svg", after: "light.svg", viewport: "1280x800" }, { title: "Dark mode", caption: "The same page in dark mode", after: "dark.svg", viewport: "1280x800" }] };
const check = (name: string, bucket: string, over: Row = {}) => ({ name, workflow: "CI", state: bucket === "pass" ? "SUCCESS" : bucket === "fail" ? "FAILURE" : "IN_PROGRESS", bucket, url: "https://github.com/", startedAt: ago(12), completedAt: bucket === "pending" ? "" : ago(8), required: true, ...over });
const readiness = (n: number, red: boolean) => ({ repo: "northwind/storefront", number: n, url: `https://github.com/northwind/storefront/pull/${n}`, state: "OPEN", draft: false, mergeable: "MERGEABLE", mergeState: red ? "BLOCKED" : "CLEAN", review: "", checks: red ? "fail" : "pass", head: sha(0), base: "main", observedAt: ago(1), threads: [{ id: "th1", path: "src/lib/due.ts", line: 9, outdated: false, author: "priya", preview: "Should this use the account's time zone?", url: "https://github.com/" }], mergeMethod: "squash", mergeBlocked: red ? "Checks failed" : "", checkList: [check("test", red ? "fail" : "pass"), check("lint", "pass"), check("build", "pass"), check("visual", "pass", { required: false })] });

const hubItem = (id: string, state: string, pkgName: string, severity: string, over: Row = {}) => ({ id, kind: "dep_advisory", repo: "northwind/storefront", label: "", package: pkgName, state, attempts: 0, reporters: 2, firstSeen: ago(9000), lastSeen: ago(30), advisory: `GHSA-${id}`, severity, ecosystem: "npm", vulnerable: "4.17.20", fixed: "4.17.21", local: { claimable: state === "open", project: "storefront" }, ...over });
const HUB_ITEMS = [
  hubItem("aaaa", "open", "lodash", "critical"), hubItem("bbbb", "open", "axios", "high", { repo: "northwind/ledger" }), hubItem("cccc", "open", "qs", "low", { local: { claimable: false, reason: "project is not sandboxed" } }),
  hubItem("dddd", "claimed", "ms", "medium", { claimedAt: ago(60), lease: { mine: true, deviceName: "studio-mac", expires: ago(-30) } }),
  hubItem("eeee", "in_review", "ws", "high", { claimedAt: ago(120), owner: { mine: false, deviceName: "jonas-mbp", member: "Jonas" }, outcome: { prUrl: "https://github.com/northwind/storefront/pull/9", delivery: "ci_pending" } }),
  hubItem("ffff", "done", "ini", "medium", { attempts: 1, owner: { mine: false, deviceName: "jonas-mbp", member: "Jonas" }, outcome: { prUrl: "https://github.com/northwind/storefront/pull/7", delivery: "merged" }, history: [{ action: "completed", deviceName: "jonas-mbp", member: "Jonas", at: ago(3000) }] }),
  hubItem("gggg", "escalated", "tar", "high", { attempts: 3, lastFail: "ci_failed", escalation: { pending: false, identifier: "SEC-12", url: "https://linear.app/" } }),
];
const hubStatus = { enabled: true, joined: true, membership: "joined", url: "https://hub.northwind.dev", device: "d1", deviceName: "studio-mac", org: "northwind", lastHeartbeat: ago(0), claimsToday: 1, maxClaimsPerDay: 4, pendingOutcomes: 0, policyVersion: 3, admin: true, sessions: [], relay: { state: "connected", activeConns: 1, rendezvous: 1 } };

const reviewKinds = [["coderabbit", "CodeRabbit"], ["claude", "Claude"], ["codex", "Codex"], ["bot-watch", "GitHub bot"]].map(([kind, label]) => ({ kind, label, watch: kind === "bot-watch", cli: kind === "coderabbit", agent: kind === "claude" || kind === "codex" ? kind : "", requiresCommand: false, requiresAuthor: kind === "bot-watch" }));
const provider = (p: string, enabled: boolean) => ({ provider: p, enabled, onPrOpen: true, command: "", baseFlag: "", timeoutSeconds: 900, model: "", author: "", transports: ["agent"], githubInline: true, githubStatus: true, notify: true, sendToAgent: true, visible: true, fallback: [] });
const settings = {
  autoPRComments: true, temporaryDirectory: "~/scratch", globalCap: 6, concurrencyCap: 3, pollInterval: "60s", agent: "claude", notifyDesktop: true, slackWebhookEnv: "LOLA_SLACK",
  brainEnabled: true, brainModel: "claude-haiku-5-5", brainTimeout: 30, brainSummarizeEscalation: true, brainSummarizeApproved: false,
  statusAgentEnabled: false, statusAgentAgent: "claude", statusAgentBin: "", statusAgentModel: "", statusAgentTimeout: 20, statusAgentMinInterval: 60, statusAgentMaxPerCycle: 3, statusAgentMinConfidence: 0.7, statusAgentIncludeTranscript: false,
  remoteEnabled: true, remoteBind: "lan", remotePort: 7717, remoteRelay: true, remoteAdvertise: true, remoteDevForward: false,
  linearAgentEnabled: false, linearAgentClientId: "", linearAgentPollInterval: "15s", linearAgentRedirectPort: 8765, linearAgentWebhookListen: "",
  reviewProviders: [provider("coderabbit", true), provider("claude", true)], reviewLegacy: false, reviewProfiles: [], reviewSpecialties: [],
  branchPrefix: "lola/", symlinks: [".env"], postCreate: ["npm ci"], env: [], matchLabels: ["l1"], matchMode: "any", onSentSetLabel: "l2", blockedLabelId: "", dedupMode: "label", prioritySort: ["priority", "createdAt"], requirePlan: false,
  hubAcceptKinds: ["dep_advisory"], hubMaxClaimsPerDay: 4, hubRequireSandbox: true, hubPollSeconds: 60, hubApplyPolicy: true, hubGroupChores: true, hubShareNew: false, hubTrustedKeys: [],
};
const inherits = { autoPRComments: true, symlinks: true, postCreate: false, env: true, matchLabels: true, matchMode: true, onSentSetLabel: true, blockedLabelId: true, dedupMode: true, prioritySort: true, requirePlan: true };
const projectForm = {
  autoPRComments: true, name: "storefront", label: "Storefront", path: "/Users/dev/code/storefront", repo: "northwind/storefront", defaultBranch: "main", branchPrefix: "", agent: "", symlinks: [".env"], postCreate: ["npm ci", "npm run codegen"], devCommands: ["npm run dev"], hubChores: true, portRange: "", portsPerSession: 0, preRemove: [], env: [], kind: "", stack: "", labels: [], enabled: true,
  teamId: "team1", projectId: "", cycleMode: "active", cycleId: "", stateIds: ["st1"], matchLabels: ["l1"], matchMode: "any", assigneeMode: "any", assigneeUserId: "", concurrencyCap: 3, dedupMode: "label", onSentSetLabel: "l2", onSpawnStateId: "st2", onPrStateId: "st3", onMergedStateId: "st4", blockedLabelId: "", commentOnSpawn: false, commentOnPr: true, commentOnMerged: false, commentOnBlocked: true, prRequiresChecks: true, requirePlan: false, inherits, isNew: false,
};
const labels = [{ id: "l1", label: "agent-ready" }, { id: "l2", label: "agent-sent" }, { id: "l3", label: "bug" }, { id: "l4", label: "email" }];
const meta = { projects: [{ id: "p1", label: "Billing 2026" }], cycles: [{ id: "c1", label: "Cycle 42" }], activeCycleId: "c1", states: ["Todo", "In Progress", "In Review", "Done"].map((label, i) => ({ id: `st${i + 1}`, label })), labels, members: [{ id: "u1", label: "Mara Lindt" }] };
const ticket = (identifier: string, title: string, over: Row = {}) => ({ identifier, uuid: identifier, title, branch: identifier.toLowerCase(), priority: 2, state: "Todo", stateType: "unstarted", assignee: "Mara Lindt", labels: ["agent-ready"], updated: "2h", alreadyLive: false, ...over });
const pr = (number: number, title: string, over: Row = {}) => ({ number, title, author: "mara", branch: `mara/${number}`, isDraft: false, isFork: false, checks: "pass", review: "", url: `https://github.com/northwind/storefront/pull/${number}`, status: "review_pending", alreadyOpen: false, ...over });

const RELEASE = "### Features\n\n* **desktop:** add pull request, ticket and shell shortcuts\n* **desktop:** restore preview tabs per session\n\n### Bug Fixes\n\n* **desktop:** explain daemon reload rejections after saving settings\n* **preview:** keep annotations live while scrolling";
const TERM = "\x1b[1m●\x1b[0m The rules live in one helper now.\r\n\r\n\x1b[1m●\x1b[0m Bash(npm test -- --run)\r\n  \x1b[2m⎿\x1b[0m \x1b[32mTest Files  12 passed (12)\x1b[0m\r\n  \x1b[2m⎿\x1b[0m \x1b[32m     Tests  212 passed (212)\x1b[0m\r\n\r\n\x1b[2m" + "─".repeat(90) + "\x1b[0m\r\n> ";

export function worldFor(name: string, theme: string): World {
  const empty = name === "empty" || name === "setup";
  const sessions = empty ? [] : SESSIONS;
  const projects = empty ? [] : PROJECTS;
  const status = empty ? { ...STATUS, polls: [], usage: null } : STATUS;
  const world: World = { alive: name !== "offline", sessions, events: empty ? [] : EVENTS, projects, groups: empty ? [] : GROUPS, status, methods: {} };
  const live = (id: string) => SESSIONS.find((s) => s.id === id)?.agentState === "working";
  const down = <T,>(v: T): T => { if (!world.alive) throw new Error("daemon not running"); return v; };
  world.methods = {
    "daemon.Alive": () => world.alive,
    "daemon.Sessions": () => down({ sessions: world.sessions, events: world.events }),
    "daemon.Projects": () => down({ projects: world.projects, groups: world.groups }),
    "daemon.Status": () => down(world.status),
    "daemon.TakeNotificationSession": () => "",
    "daemon.CLIInfo": () => ({ path: "/usr/local/bin/lola", source: "PATH", version: "lola 0.20.0", found: true, error: "", bundled: false, bundledVersion: "lola 0.20.0", skewed: false, appVersion: "0.20.0" }),
    "daemon.Diff": (id: string) => ({ ...diff, session: id }), "daemon.CheckpointDiff": (id: string) => ({ ...diff, session: id, files: FILES.slice(0, 2) }),
    "daemon.Checkpoints": (id: string) => ({ session: id, restorable: true, checkpoints: [1, 2, 3].map((i) => ({ seq: i, sha: sha(i), head: sha(3), label: i > 1 ? `Turn ${i - 1}` : "Baseline", created: ago(80 - i * 20) })) }),
    "daemon.PRReadiness": (id: string, n: number) => readiness(n || 352, id === "s6"),
    "daemon.PRs": () => ({ repo: "northwind/storefront", ageSeconds: 40, stale: false, prs: empty ? [] : [pr(352, "Account balance and due dates with reminders", { alreadyOpen: true }), pr(358, "Bump vite to 8.3", { author: "dependabot[bot]", checks: "fail", status: "ci_failed" }), pr(357, "Rework the reminder scheduler", { isDraft: true, checks: "pending", status: "ci_pending", author: "priya" }), pr(349, "Fix the rounding on split payments", { isFork: true, review: "changes_requested", status: "changes_requested", author: "jonas" })] }),
    "daemon.Tickets": () => ({ team: "team1", teamName: "Northwind", teamKey: "NOR", issues: empty ? [] : [ticket("NOR-431", "Show the due date in the reminder email subject"), ticket("NOR-428", "Balance flickers when switching the period", { priority: 1, state: "In Progress", stateType: "started", labels: ["bug"] }), ticket("NOR-414", "Account balance and due dates with reminders", { alreadyLive: true, state: "In Progress", stateType: "started" }), ticket("NOR-415", "Archive closed accounts after twelve months", { priority: 0, state: "Backlog", stateType: "backlog", assignee: "" })] }),
    "daemon.ReviewPackages": (id: string) => ({ reviewTracking: true, packages: id === "s1" ? [pkg] : [], reviewed: {} }),
    "daemon.ReviewPackageChecks": () => ({ checks: [] }),
    "daemon.ReviewPackageImage": (_s: string, _p: string, a: string) => png(shot(a === "dark.svg")),
    "daemon.ReviewPackageDiff": () => diff,
    "daemon.WorktreeCleanup": () => ({ running: false, items: empty ? [] : [{ token: "w1", path: "/Users/dev/.lola/worktrees/storefront/s90", title: "Retire the legacy period picker", project: "storefront", reason: "Merged", bytes: 412_000_000 }, { token: "w2", path: "/Users/dev/.lola/worktrees/ledger/s71", title: "Drop the unused currency table", project: "ledger", reason: "Changes", bytes: 96_000_000 }] }),
    "daemon.GoalOverview": () => [], "daemon.GoalProposals": () => [], "daemon.KnowledgeList": () => [], "daemon.KnowledgeImprovementCatalog": () => ({ items: [], next: "" }),
    "talk.State": (a: { session: string }) => ({ session: a.session, caps: { settings: true, feed: true, send: true, stop: true, cards: true }, composer: live(a.session) ? "working" : a.session === "s1" || a.session === "s2" ? "card" : "resting", prompt: a.session === "s1" ? permission : a.session === "s2" ? question : null, feedSeq: 18, feedEpoch: "e1", health: "ok" }),
    "talk.Feed": (a: { session: string; after?: number; parent?: string }) => { const items = a.parent ? [] : story(live(a.session)).filter((i) => (i.seq as number) > (a.after ?? 0)); return { session: a.session, epoch: "e1", lastSeq: 18, more: false, health: "ok", items }; },
    "talk.FeedOutput": () => ({ text: "Test Files  12 passed (12)\n     Tests  212 passed (212)\n  Duration  4.31s", truncated: false }),
    "talk.Ended": () => ({ sessions: empty ? [] : [{ id: "x1", project: "storefront", title: "Tidy the period picker", issue: "NOR-371", agent: "claude", endedAt: ago(700), reason: "PR #318 merged", prNumber: 318, prUrl: "https://github.com/" }, { id: "x2", project: "ledger", title: "Drop the unused currency table", issue: "LED-85", agent: "codex", endedAt: ago(2900), reason: "Ended by you", keptWorktree: "/Users/dev/.lola/worktrees/ledger/x2" }] }),
    "ssh.Hosts": () => ({ hosts: [{ name: "prod-api", label: "Production API", alias: "prod-api", user: "deploy", tier: "production", grantMaxMinutes: 15 }, { name: "staging", label: "Staging", alias: "staging", user: "deploy", tier: "staging", grantMaxMinutes: 60 }] }),
    "ssh.Timeline": (a: { session: string }) => ({ session: a.session, connections: [], items: [], lastSeq: 0 }),
    "term.Shells": () => [], "term.DetachAll": () => null,
    "term.CaptureMany": (names: string[]) => Object.fromEntries(names.map((n) => [n, TERM])),
    "term.Attach": (n: string) => { setTimeout(() => (window as never as { _wails: { dispatchWailsEvent: (e: unknown) => void } })._wails.dispatchWailsEvent({ name: `pty:${n}`, data: btoa(unescape(encodeURIComponent(TERM))) }), 60); return ""; },
    "config.ConfigExists": () => name !== "setup",
    "config.GetAppearance": () => ({ theme, followSystem: false, lightTheme: "catppuccin-latte", darkTheme: "lola-midnight" }),
    "config.GetTheme": () => theme,
    "config.Themes": () => ["lola-midnight", "catppuccin-mocha", "catppuccin-macchiato", "catppuccin-frappe", "catppuccin-latte", "github-light", "solarized-light", "rose-pine-dawn", "gruvbox-light", "one-light"],
    "config.GetSettings": () => settings, "config.GetProject": (n: string) => (n ? { ...projectForm, name: n, label: String(PROJECTS.find((p) => p.name === n)?.label ?? n) } : { ...projectForm, name: "", label: "", path: "", repo: "", isNew: true, postCreate: [], devCommands: [], teamId: "", matchLabels: [], stateIds: [] }),
    "config.ReviewKinds": () => reviewKinds, "config.ReviewProviderKinds": () => reviewKinds.map((k) => k.kind),
    "config.PrioritySortKeys": () => ["priority", "createdAt", "updatedAt", "estimate"], "config.RemoteBinds": () => ["off", "localhost", "lan", "all"], "config.TransportTokens": () => ["agent", "github", "linear", "notify"],
    "config.LinearKeyStatus": () => ({ configured: true, resolvable: true, source: "keychain", detail: "" }), "config.LinearAgentSecrets": () => ({ clientSecret: false, token: false, webhookSecret: false }),
    "config.SandboxStatus": () => ({ image: "ghcr.io/northwind/lola-sandbox:0.20", defaultImage: "ghcr.io/northwind/lola-sandbox:0.20", docker: "27.4", dockerOk: true, missing: [], tokenStored: true, claudeSource: "keychain", githubSource: "gh", useApiKey: false, apiKeySet: false, codexLogin: false, openCodeLogin: false }),
    "config.SandboxImageDefault": () => "ghcr.io/northwind/lola-sandbox:0.20", "config.SandboxLoginNeeded": () => "", "config.SandboxTabLoginNeeded": () => "",
    "config.SSHHostForms": () => [], "config.SSHConfigAliases": () => ["prod-api", "staging"], "config.SSHProjectChoices": () => Object.fromEntries(PROJECTS.map((p) => [p.name, p.label])),
    "config.TeamPolicy": () => ({ available: true, joined: true, org: "northwind", version: 3, applied: true, note: "", locked: [] }), "config.TeamLimits": () => ({ budgetDaily: 20_000_000, mergeQueue: true }),
    "config.HubProjects": () => PROJECTS.map((p) => ({ name: p.name, label: p.label, repo: p.repo, suggestedRepo: p.repo, hubChores: p.name === "storefront", sandboxed: p.name === "storefront", stack: "" })),
    "config.HubReadiness": () => [["Joined", true, "northwind"], ["Projects take chores", true, "1 project"], ["Docker", true, "27.4"], ["Sandbox login", false, "Claude is not signed in inside the sandbox"]].map(([n, ok, detail]) => ({ name: n, ok, detail, fix: ok ? "" : "sandbox_login" })),
    "config.DetectToolchains": () => ({ detected: [], extras: [], kinds: ["node", "php", "go", "python"] }),
    "config.InspectPath": (path: string) => ({ path, isRepo: true, repo: "northwind/storefront", defaultBranch: "main", branches: ["main", "develop"], suggestedLabel: "Storefront", suggestedId: "storefront" }),
    "linear.Teams": () => [{ id: "team1", key: "NOR", name: "Northwind" }], "linear.TeamMeta": () => meta, "linear.WorkspaceLabels": () => labels, "linear.IssueBrief": () => ({ title: "Account balance and due dates", description: "Customers ask support for their balance.\n\n- Show the balance\n- List every due date\n- Remind them before a date" }),
    "doctor.Run": () => ({ ok: false, summary: "7 of 9 checks passed", results: [["git", true, "2.51.0"], ["tmux", true, "3.6"], ["gh", true, "Signed in as mara"], ["Claude Code", true, "/usr/local/bin/claude"], ["Linear key", true, "Stored in the keychain"], ["Daemon", true, "Running, 0.20.0"], ["Docker", true, "27.4"], ["Slack webhook", false, "LOLA_SLACK is not set"], ["Codex", false, "codex was not found on your PATH"]].map(([n, ok, detail], i) => ({ id: `r${i}`, name: n, ok, detail, critical: n === "Codex", fix: "" })) }),
    "update.GetVersion": () => "0.20.0", "update.ShouldAutoCheck": () => false, "update.GetUpdateSettings": () => ({ autoCheck: true, lastCheckTime: ago(90), checkIntervalHours: 24 }),
    "update.GetRecentReleases": () => [{ version: "0.21.0", releaseNotes: RELEASE, publishedAt: ago(200) }, { version: "0.20.0", releaseNotes: RELEASE, publishedAt: ago(4200) }],
    "update.CheckForUpdates": () => ({ available: true, currentVersion: "0.20.0", latestVersion: "0.21.0", releaseNotes: RELEASE, publishedAt: ago(200), downloadURL: "https://example.test/Lola.dmg", browserURL: "https://example.test", assetName: "Lola.dmg", assetSize: 48_000_000, releases: [{ version: "0.21.0", releaseNotes: RELEASE, publishedAt: ago(200) }] }), "update.IsVersionSkipped": () => false,
    "hub.Status": () => hubStatus, "hub.Board": () => ({ fetchedAt: ago(0), items: HUB_ITEMS }), "hub.Stats": () => ({ available: true, fixedThisWeek: 11, failedThisWeek: 2, openedThisWeek: 9, avgFixSeconds: 2700 }), "hub.Kinds": () => [{ id: "dep_advisory", label: "Vulnerable dependencies" }, { id: "red_bump_pr", label: "Failing bump pull requests" }], "hub.TeamSettings": () => ({ org: "northwind", secretsAvailable: true, linearKeySet: true, linearTeam: "SEC", digestSet: false, linearWebhookSet: false, teams: [{ id: "team1", key: "SEC", name: "Security" }] }), "hub.DefaultDeviceName": () => "studio-mac", "hub.ShareMembers": () => ({ members: [] }), "hub.ShareOffered": () => ({ offers: [] }),
    "hub.Org": () => ({ fetchedAt: ago(0), org: "northwind", policyVersion: 3, devices: [{ name: "studio-mac", me: true, freeSlots: 2, agents: ["claude", "codex"], active: true, member: "Mara", lastSeen: ago(0) }, { name: "jonas-mbp", me: false, freeSlots: 0, agents: ["codex"], active: true, member: "Jonas", lastSeen: ago(3) }, { name: "old-mini", me: false, freeSlots: 1, agents: [], active: false, lastSeen: ago(90_000) }] }),
    "phones.Devices": () => ({ devices: [{ id: "ph1", name: "Mara's iPhone", platform: "ios", tiers: ["read", "answer", "control"], pairedAt: ago(20_000), lastSeenAt: ago(4), connected: 1, fingerprint: "9F:3C:2A:B1" }] }),
    "projectgit.Snapshot": () => snapshot, "projectgit.Stashes": () => [{ sha: sha(3), selector: "stash@{0}", subject: "WIP on main: reminder copy", date: ago(900) }], "projectgit.Diff": (_p: string, _w: string, _f: string, _t: string, _a: string, path: string) => ({ files: path ? FILES.slice(0, 1).map((f) => ({ ...f, path })) : FILES }),
    "projectgit.CachedIdentities": () => ({ authors: {}, remoteAvatars: {} }), "projectgit.Identities": () => ({ authors: {}, remoteAvatars: {} }), "projectgit.BranchPullRequests": () => [], "projectgit.AmendNeedsConfirmation": () => false,
    "preview.TestLogins": () => ({ logins: [] }),
  };
  return world;
}
