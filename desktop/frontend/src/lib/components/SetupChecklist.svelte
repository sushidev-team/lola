<script module lang="ts">
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import { agentName } from "$lib/ssh";
  import type { DoctorResultDTO } from "@bindings/desktop";

  /**
   * What a failed doctor row offers. A COMMAND is something only the human can
   * run (it installs software or signs in), so it is shown and copied, never
   * executed; an ACTION is something the app can do itself, so it is a button.
   */
  export type FixAction =
    | { kind: "command"; command: string }
    | { kind: "action"; label: string; run: () => unknown }
    /** Someone else has to do it: nothing to press or run on this Mac. */
    | { kind: "note"; text: string };

  /**
   * The project a poll fix should open: the first one that does not poll yet,
   * on its Issue pickup tab. With none at all, adding one is the fix.
   */
  function openPollProject() {
    const own = store.projects.filter((p) => !p.stack);
    const target = own.find((p) => !p.pollsEnabled) ?? own[0];
    if (target) nav.openOverlay("project", target.name, "filter");
    else nav.openOverlay("project", "");
  }

  /**
   * One entry per doctor.FixID (internal/doctor/fix.go), keyed by the id
   * string. desktop/doctorsvc_test.go fails when a FixID has no entry, so a new
   * fix cannot reach the UI as a row with no way out.
   */
  export const FIXES: Record<string, FixAction> = {
    start_daemon: { kind: "action", label: "Start daemon", run: () => store.startDaemon() },
    install_gh: { kind: "command", command: "brew install gh" },
    gh_auth_login: { kind: "command", command: "gh auth login" },
    add_project: { kind: "action", label: "Add project", run: () => nav.openOverlay("project", "") },
    enable_poll: { kind: "action", label: "Choose a Linear team", run: openPollProject },
    hub_join: { kind: "action", label: "Open team hub settings", run: () => nav.openOverlay("settings", "", "hub") },
    hub_rejoin: { kind: "action", label: "Open team hub settings", run: () => nav.openOverlay("settings", "", "hub") },
    hub_chores: { kind: "action", label: "Open team hub settings", run: () => nav.openOverlay("settings", "", "hub") },
    sandbox_project: { kind: "action", label: "Open team hub settings", run: () => nav.openOverlay("settings", "", "hub") },
    start_docker: { kind: "command", command: "open -a Docker" },
    sandbox_token: { kind: "action", label: "Open sandbox settings", run: () => nav.openOverlay("settings", "", "sandbox") },
    pin_policy_key: { kind: "action", label: "Open team hub settings", run: () => nav.openOverlay("settings", "", "hub") },
    phones_registry: { kind: "action", label: "Open phone settings", run: () => nav.openOverlay("settings", "", "phones") },
    relay_hub_upgrade: { kind: "note", text: "Ask the hub’s operator to upgrade it." },
  };

  /** The fix for a row, or null when it passed or has no known fix. */
  export function fixFor(r: Pick<DoctorResultDTO, "ok" | "fix">): FixAction | null {
    if (r.ok || !r.fix) return null;
    return FIXES[r.fix] ?? null;
  }

  // Install commands for the tools doctor finds missing but names no fix for.
  const AGENT_INSTALL: Record<string, string> = {
    claude: "npm install -g @anthropic-ai/claude-code",
    codex: "npm install -g @openai/codex",
    opencode: "npm install -g opencode-ai",
  };
  const AGENTS = Object.keys(AGENT_INSTALL);
  const UNKNOWN = "Not checked yet.";

  const TOOLS: Record<string, { title: string; install: string }> = {
    claude: { title: "Claude", install: AGENT_INSTALL.claude },
    codex: { title: "Codex", install: AGENT_INSTALL.codex },
    opencode: { title: "OpenCode", install: AGENT_INSTALL.opencode },
    tmux: { title: "tmux", install: "brew install tmux" },
    git: { title: "git", install: "xcode-select --install" },
    gh: { title: "GitHub CLI", install: "brew install gh" },
  };
  const settingsTab = (label: string, tab: string): FixAction => ({ kind: "action", label, run: () => nav.openOverlay("settings", "", tab) });

  // Rows doctor reports without a fix id: the settings page that holds the answer.
  const PAGE: [RegExp, string, string][] = [
    [/^linear( api)? key/, "Open Linear settings", "linear"],
    [/^linear agent/, "Open Linear agent settings", "linearAgent"],
    [/^slack/, "Open notification settings", "notify"],
    [/^sandbox/, "Open sandbox settings", "sandbox"],
    [/^(status interpreter|status agent|brain agent)/, "Open assistant settings", "assistants"],
    [/^review agent/, "Open review settings", "review"],
    [/^hub/, "Open team hub settings", "hub"],
    [/^phone/, "Open phone settings", "remote"],
    [/^(config|agent fallback)/, "Open settings", "defaults"],
  ];

  /** What a failing doctor row says next: what it means, whether it can wait, and the way out. */
  export function adviceFor(r: Pick<DoctorResultDTO, "name" | "ok" | "critical" | "detail" | "fix">): { sentence: string; optional: boolean; fix: FixAction | null } {
    const detail = r.detail ?? "";
    // Not every row that is not critical is optional: a stopped daemon or an empty workspace does nothing.
    const optional = !r.critical && /^(slack|linear agent|sandbox|status|brain|review agent|hub|phone|agent fallback)/i.test(r.name);
    if (r.ok) return { sentence: detail, optional: false, fix: null };
    const known = fixFor(r);
    if (/not found on (your )?PATH/.test(detail)) {
      // The binary is quoted, leads the detail, or is the row's own name ("claude code").
      const word = detail.match(/binary "([^"]+)"/)?.[1] ?? detail.match(/^([\w-]+):? (?=(was )?not found)/)?.[1] ?? r.name.toLowerCase().split(" ")[0];
      const tool = TOOLS[word];
      if (tool) return { sentence: `${tool.title} is not installed, or Lola cannot find it. Install it, then check again.`, optional, fix: known ?? { kind: "command", command: tool.install } };
    }
    if (/^slack/i.test(r.name)) return { sentence: "Add a webhook to get notifications in Slack.", optional, fix: settingsTab("Open notification settings", "notify") };
    if (known) return { sentence: detail, optional, fix: known };
    const project = r.name.match(/^project (.+)$/)?.[1];
    if (project && store.projects.some((p) => p.name === project)) {
      return { sentence: detail, optional, fix: { kind: "action", label: "Open project settings", run: () => nav.openOverlay("project", project) } };
    }
    const page = PAGE.find(([re]) => re.test(r.name.toLowerCase()));
    return { sentence: detail, optional, fix: page ? settingsTab(page[1], page[2]) : null };
  }

  /** "next" follows from finishing setup: shown, never counted or coloured as a fault. */
  export type ItemState = "ok" | "todo" | "unknown" | "next";

  /**
   * How long after a run a window focus may run the checks again. Each run is
   * a doctor pass (docker and sandbox probes, a networked `gh auth status`),
   * and a person switching windows focuses this one many times a minute.
   */
  export const FOCUS_RECHECK_MS = 60_000;
  export type ChecklistItem = { id: string; title: string; state: ItemState; sentence: string; fix: FixAction | null; /** Unknown rows: a command that answers the question by hand. */ verify?: string };

  /**
   * The six things between install and a first agent on a real issue, read
   * from one doctor report. Rows are found by their stable check names; a row
   * the report does not carry reads "unknown", never "ok".
   *
   * `setup` is the first-run screen: no config exists yet, so the key is
   * judged by the screen's own validation (`linearKey`) and projects come
   * after setup.
   */
  export function checklist(
    results: DoctorResultDTO[],
    opts: { setup?: boolean; linearKey?: ItemState } = {},
  ): ChecklistItem[] {
    const row = (name: string) => results.find((r) => r.name === name);
    const tool = (id: string, title: string, okText: string, missing: string, install: string): ChecklistItem => {
      const r = row(id);
      if (!r) return { id, title, state: "unknown", sentence: UNKNOWN, fix: null, verify: id === "tmux" ? "tmux -V" : `${id} --version` };
      return r.ok
        ? { id, title, state: "ok", sentence: okText, fix: null }
        : { id, title, state: "todo", sentence: missing, fix: fixFor(r) ?? { kind: "command", command: install } };
    };

    const items: ChecklistItem[] = [
      tool("tmux", "tmux", "Installed.", "Lola runs every agent in a tmux session.", "brew install tmux"),
      tool("git", "git", "Installed.", "Lola gives every agent its own git worktree.", "xcode-select --install"),
    ];

    // gh counts only when it is installed AND signed in: an installed but
    // signed-out gh cannot read a pull request either.
    const gh = row("gh");
    const auth = row("gh auth");
    if (!gh) {
      items.push({ id: "gh", title: "GitHub CLI", state: "unknown", sentence: UNKNOWN, fix: null, verify: "gh auth status" });
    } else if (!gh.ok) {
      items.push({ id: "gh", title: "GitHub CLI", state: "todo", sentence: "Lola reads pull requests and CI through gh.", fix: fixFor(gh) ?? FIXES.install_gh });
    } else if (auth && !auth.ok) {
      items.push({ id: "gh", title: "GitHub CLI", state: "todo", sentence: "gh is installed but not signed in.", fix: fixFor(auth) ?? FIXES.gh_auth_login });
    } else if (!auth) {
      items.push({ id: "gh", title: "GitHub CLI", state: "unknown", sentence: "Installed. Sign-in not checked yet.", fix: null, verify: "gh auth status" });
    } else {
      items.push({ id: "gh", title: "GitHub CLI", state: "ok", sentence: "Installed and signed in.", fix: null });
    }

    const agents = results.filter((r) => AGENTS.includes(r.name));
    const missing = agents.find((r) => !r.ok);
    if (!agents.length) {
      items.push({ id: "agent", title: "Coding agent", state: "unknown", sentence: UNKNOWN, fix: null, verify: "claude --version" });
    } else if (missing) {
      items.push({ id: "agent", title: "Coding agent", state: "todo", sentence: `The ${agentName(missing.name)} CLI is missing or out of date.`, fix: { kind: "command", command: AGENT_INSTALL[missing.name] } });
    } else {
      items.push({ id: "agent", title: "Coding agent", state: "ok", sentence: `Found ${agents.map((r) => agentName(r.name)).join(", ")}.`, fix: null });
    }

    if (opts.setup) {
      const state = opts.linearKey ?? "unknown";
      items.push({
        id: "linear", title: "Linear API key", state,
        sentence: state === "ok" ? "The key works." : state === "todo" ? "Linear did not accept this key." : "Paste your key above. Lola checks it with Linear.",
        fix: null,
      });
      items.push({ id: "poll", title: "Then add a project", state: "next", sentence: "After Lola starts, choose a folder and its Linear team.", fix: null });
      return items;
    }

    const key = row("linear api key");
    items.push(!key
      ? { id: "linear", title: "Linear API key", state: "unknown", sentence: UNKNOWN, fix: null }
      : key.ok
        ? { id: "linear", title: "Linear API key", state: "ok", sentence: "Found.", fix: null }
        : { id: "linear", title: "Linear API key", state: "todo", sentence: "Lola needs a key to read your Linear issues.", fix: { kind: "action", label: "Open Linear settings", run: () => nav.openOverlay("settings", "", "linear") } });

    const projects = row("projects");
    const polling = row("polling");
    if (projects && !projects.ok) {
      items.push({ id: "poll", title: "A project picks up issues", state: "todo", sentence: "Add a project: a folder with a git checkout.", fix: fixFor(projects) ?? FIXES.add_project });
    } else if (polling) {
      items.push(polling.ok
        ? { id: "poll", title: "A project picks up issues", state: "ok", sentence: polling.detail || "A project polls Linear.", fix: null }
        : { id: "poll", title: "A project picks up issues", state: "todo", sentence: "Give a project a Linear team and turn on pickup.", fix: fixFor(polling) ?? FIXES.enable_poll });
    } else {
      items.push({ id: "poll", title: "A project picks up issues", state: "unknown", sentence: UNKNOWN, fix: null });
    }
    return items;
  }
</script>

<script lang="ts">
  import { onMount } from "svelte";
  import { DoctorService } from "@bindings/desktop";
  import Button from "$lib/components/Button.svelte";
  import CommandCopy from "$lib/components/CommandCopy.svelte";
  import Icon from "$lib/components/Icon.svelte";

  let {
    compact = false,
    setup = false,
    linearKey = "unknown",
    hideWhenComplete = false,
    optional = [],
    dismissKey = "",
    class: klass = "",
  }: {
    /** Sidebar layout with completed checks folded away. */
    compact?: boolean;
    /** The first-run screen: no config yet (see checklist()). */
    setup?: boolean;
    /** The setup screen's own verdict on the typed key. */
    linearKey?: ItemState;
    /** Render nothing once every item passes (the empty workspace). */
    hideWhenComplete?: boolean;
    /**
     * Item ids that do not keep a hideWhenComplete checklist on screen. The
     * sidebar passes "poll": a Mac that only takes team hub chores or manual
     * sessions never polls Linear, and doctor says those still work, so a
     * checklist waiting for a poll would never go away.
     */
    optional?: string[];
    /**
     * When set, the checklist can be dismissed and stays away: the choice is
     * remembered in this browser under `lola.checklist.<dismissKey>`. The
     * first-run screen sets none, so it cannot be dismissed.
     */
    dismissKey?: string;
    /** Classes for the checklist's own frame (it goes with the checklist when it hides). */
    class?: string;
  } = $props();

  let results = $state<DoctorResultDTO[] | null>(null);
  let failed = $state(false);
  let running = $state(false);
  let showPassed = $state(false);

  const storageKey = $derived(dismissKey ? `lola.checklist.${dismissKey}` : "");
  function readDismissed(key: string): boolean {
    try { return !!key && localStorage.getItem(key) === "1"; } catch { return false; }
  }
  let dismissed = $state(readDismissed(storageKey));
  function dismiss() {
    dismissed = true;
    try { localStorage.setItem(storageKey, "1"); } catch { /* stays dismissed for this run */ }
  }

  const items = $derived(results ? checklist(results, { setup, linearKey }) : []);
  const passed = $derived(items.filter((i) => i.state === "ok"));
  const visibleItems = $derived(compact ? items.filter((i) => i.state !== "ok") : items);
  const open = $derived(items.filter((i) => i.state !== "ok" && i.state !== "next").length);
  const complete = $derived(!!results && !open);
  const settled = $derived(!!results && items.every((i) => i.state === "ok" || optional.includes(i.id)));

  // One run at a time: a focus while a run is in flight is already answered
  // by that run. The last list stays on screen while a re-check runs.
  let lastRun = 0;
  async function run() {
    if (running) return;
    running = true;
    lastRun = Date.now();
    try {
      results = (await DoctorService.Run()).results ?? [];
      failed = false;
    } catch {
      failed = true;
    } finally {
      running = false;
    }
  }

  // Most fixes happen outside the app (a terminal, a browser), so coming back
  // to the window is the moment to look again — at most once per
  // FOCUS_RECHECK_MS; "Check again" is never throttled.
  onMount(() => {
    void run();
    const onFocus = () => {
      if (Date.now() - lastRun >= FOCUS_RECHECK_MS) void run();
    };
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  });
</script>

{#snippet checkRow(item: ChecklistItem)}
  {@const command = item.fix?.kind === "command" ? item.fix.command : item.state === "unknown" ? item.verify : undefined}
  <li class="grid grid-cols-[1rem_minmax(0,1fr)] gap-x-2" data-item={item.id} data-state={item.state}>
    <span class="pt-0.5 {item.state === 'ok' ? 'text-good' : item.state === 'todo' ? 'text-warn' : 'text-faint'}"
      role="img" aria-label={item.state === "ok" ? "Done" : item.state === "todo" ? "To do" : item.state === "next" ? "Next" : "Not checked"}>
      <Icon name={item.state === "ok" ? "circle-check" : item.state === "todo" ? "circle-alert" : item.state === "next" ? "arrow-right" : "circle"} size={14} />
    </span>
    <div class="min-w-0">
      <span class="text-ink">{item.title}</span>
      <span class="wrap-anywhere text-faint {item.state === 'ok' && !compact ? 'ml-1.5' : 'block'}">{item.sentence}</span>
      {#if command}
        <span class="mt-1 grid"><CommandCopy {command} /></span>
      {:else if item.fix?.kind === "action"}
        {@const action = item.fix}
        <span class="mt-1 block"><Button size="xs" variant="secondary" class="max-w-full h-auto! min-h-6 whitespace-normal! text-left" onclick={() => void action.run()}>{action.label}</Button></span>
      {/if}
    </div>
  </li>
{/snippet}

{#if !dismissed && !(hideWhenComplete && settled)}
  <section class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-2 text-sm {compact ? 'rounded-md border border-edge bg-panel p-2' : ''} {klass}" aria-label="Setup checklist">
    <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
      <h2 class="min-w-0 text-ink {setup ? 'text-lg' : 'font-medium'}">{setup ? "Check your tools" : "Setup checklist"}</h2>
      {#if !compact}
        {#if results}
          <span class="text-faint" role="status">{complete ? "All set." : `${open} left`}</span>
        {/if}
        <Button size="xs" class="ml-auto" disabled={running} onclick={run}>{running ? "Checking…" : "Check again"}</Button>
      {/if}
      {#if dismissKey}
        <Button size="xs" icon class={compact ? "ml-auto" : ""} title="Dismiss setup checklist" aria-label="Dismiss setup checklist" onclick={dismiss}>
          <Icon name="x" size={14} />
        </Button>
      {/if}
    </div>
    {#if failed && !results}
      <p class="text-bad" role="alert">The checks could not run. Try again.</p>
    {:else if !results}
      <p class="text-faint">Checking…</p>
    {:else if visibleItems.length}
      <ul class="grid min-w-0 {setup ? 'gap-3 pt-1' : 'gap-2'}" aria-label="Setup checklist" class:opacity-60={running}>
        {#each visibleItems as item (item.id)}{@render checkRow(item)}{/each}
      </ul>
    {/if}
    {#if compact}
      <div class="flex flex-wrap items-center justify-between gap-1 border-t border-edge pt-1.5">
        {#if passed.length}
          <Button size="xs" aria-expanded={showPassed} onclick={() => showPassed = !showPassed}>
            <Icon name="circle-check" size={14} class="text-good" />
            {passed.length} passed
            <Icon name={showPassed ? "chevron-up" : "chevron-down"} size={12} />
          </Button>
        {/if}
        <Button size="xs" icon class="ml-auto" title="Check again" aria-label="Check again" loading={running} onclick={run}>
          <Icon name="refresh-cw" size={14} />
        </Button>
      </div>
      {#if showPassed && passed.length}
        <ul class="grid min-w-0 gap-2" aria-label="Passed checks" class:opacity-60={running}>
          {#each passed as item (item.id)}{@render checkRow(item)}{/each}
        </ul>
      {/if}
    {/if}
  </section>
{/if}
