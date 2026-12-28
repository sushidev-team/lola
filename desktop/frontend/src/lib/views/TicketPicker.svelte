<script lang="ts">
  import { work } from "$lib/work.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import { onMount } from "svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import type { TicketsData, TicketRow } from "@bindings/internal/protocol";
  import Button from "$lib/components/Button.svelte";
  import EmptyState from "$lib/components/EmptyState.svelte";
  import FilterField from "$lib/components/FilterField.svelte";
  import PickList from "$lib/components/PickList.svelte";
  import Select from "$lib/components/Select.svelte";
  import Skeleton from "$lib/components/Skeleton.svelte";
  import type { IconName } from "$lib/icons";
  import { agentName } from "$lib/homerows";
  import { appChooser } from "$lib/appchooser.svelte";
  import { unrouted } from "$lib/stackapps";

  type Scope = "mine" | "team";
  const scopes: { id: Scope; label: string }[] = [
    { id: "mine", label: "Mine" },
    { id: "team", label: "Team" },
  ];

  let scope = $state<Scope>("mine");
  let loading = $state(false);
  let error = $state("");
  let starting = $state("");
  let filter = $state("");
  let selectedAgent = $state("");
  let data = $state<TicketsData | null>(null);

  const project = $derived(store.projectByName(nav.project));
  const projectAgent = $derived(project?.agent || "claude");
  const issues = $derived(data?.issues ?? []);

  const projectLabel = $derived(store.displayNameFor(nav.project));

  // The Linear team is secondary context, and its UUID is deliberately NOT a
  // fallback: `data.team` is what config keys by, and a 36-character hex string
  // where a name belongs reads as a bug. An unresolvable team shows nothing.
  const teamLabel = $derived.by(() => {
    if (!data) return "";
    const { teamName, teamKey } = data;
    if (teamName && teamKey) return `${teamName} (${teamKey})`;
    return teamName || teamKey || "";
  });

  // Filters over what the row SHOWS — identifier, title, state, labels,
  // assignee — so typing "progress", "bug" or a name narrows the list the same
  // way an identifier does. A team's backlog is hundreds of rows; a list that
  // long without a search field is a scrollbar, not a picker.
  const rows = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return issues;
    return issues.filter((t) =>
      [t.identifier, t.title, t.state ?? "", t.assignee ?? "", ...(t.labels ?? [])]
        .join(" ")
        .toLowerCase()
        .includes(q),
    );
  });

  async function load() {
    if (!store.alive) return;
    loading = true;
    error = "";
    try {
      data = await store.tickets(nav.project, scope);
    } catch (e) {
      error = String(e).replace(/^(Error:\s*)+/, "");
      data = null;
    } finally {
      loading = false;
    }
  }

  function pick(s: Scope) {
    if (s === scope) return;
    scope = s;
    void load();
  }

  // A STACK's members (empty for a repository project). An issue no label
  // routes to a repository would start with the always-included members only —
  // or not at all — so that start asks first; `choose` asks on any row.
  const members = $derived(data?.members ?? []);
  const canChoose = (t: TicketRow) => members.some((m) => !(t.apps ?? []).includes(m.name));

  async function pickApps(t: TicketRow, missed: boolean): Promise<string[] | null> {
    const selected = new Set(t.apps ?? []);
    return appChooser.ask({
      title: `Repositories for ${t.identifier}`,
      intro: missed
        ? `No label on this issue selects a repository of ${projectLabel}. Tick the ones it needs.`
        : "Tick further repositories this issue needs.",
      confirm: "Start",
      choices: members.map((m) => ({
        name: m.name,
        label: m.label || m.name,
        included: selected.has(m.name),
        note: !selected.has(m.name) ? "" : m.always ? "every issue" : "selected by a label",
      })),
      requireOne: false,
    });
  }

  async function start(t: TicketRow, choose = false) {
    if (t.alreadyLive) {
      const s = store.sessions?.find((x) => x.project === nav.project && x.issue === t.identifier);
      if (s) {
        nav.goCockpit(nav.project);
        nav.openSession(s.id);
      } else store.setFlash(`${t.identifier} already has a session`, "warn");
      return;
    }
    if (starting) return;
    let apps: string[] | undefined;
    const missed = unrouted(t, members);
    if (missed || (choose && canChoose(t))) {
      const picked = await pickApps(t, missed);
      if (picked === null) return;
      if (picked.length) apps = picked;
    }
    if (starting) return;
    starting = t.identifier;
    const project = nav.project;
    const pending = store.openTicket({
      project,
      identifier: t.identifier,
      uuid: t.uuid,
      branch: t.branch,
      title: t.title,
      agentKind: selectedAgent || undefined,
      apps,
    });
    // Leave at once: the roster shows the ticket as "Starting" while the daemon
    // builds the worktree. A refused start comes back here, unless you moved on.
    nav.goCockpit(project);
    const r = await pending;
    starting = "";
    if (!r && nav.view === "cockpit" && nav.project === project) nav.goTicketPicker(project);
  }

  const PRIORITY = ["No priority", "Urgent", "High", "Medium", "Low"];

  // A workflow state is TEAM text ("Doing", "Ready for QA"), so the mark comes from the
  // stable state TYPE beside it. It is metadata here: a shape, never a hue.
  const STATE_ICON: Record<string, IconName> = {
    triage: "inbox",
    backlog: "circle-minus",
    unstarted: "circle",
    started: "circle-dot",
    completed: "circle-check",
    canceled: "circle-x",
  };

  // Narrow: status, priority and assignee move under the title, which keeps the row.
  let list = $state<{ focusFirst: () => void }>();
  const COLS = $derived(
    scope === "team"
      ? "grid-cols-[72px_minmax(0,1fr)_128px_96px_112px_96px] @max-3xl:grid-cols-[64px_minmax(0,1fr)_96px]"
      : "grid-cols-[72px_minmax(0,1fr)_136px_104px_96px] @max-3xl:grid-cols-[64px_minmax(0,1fr)_96px]",
  );

  onMount(() => {
    void load();
  });
</script>

<!-- Four bars for priority, filled by rank; Urgent is a filled square with its mark. -->
{#snippet priorityMark(p: number)}
  <svg viewBox="0 0 14 14" width="14" height="14" class="shrink-0 {p ? 'text-ink-2' : 'text-faint'}" aria-hidden="true">
    {#if p === 1}
      <rect x="1" y="1" width="12" height="12" rx="3" fill="currentColor" /><path d="M7 4v3.6M7 9.8v.1" stroke="var(--color-canvas)" stroke-width="1.8" stroke-linecap="round" />
    {:else if p}
      {#each [0, 1, 2] as b (b)}<rect x={1 + b * 4.5} y={9 - b * 3.5} width="3" height={4 + b * 3.5} rx="1" fill="currentColor" opacity={b < 5 - p ? 1 : 0.3} />{/each}
    {:else}
      {#each [0, 1, 2] as b (b)}<rect x={1 + b * 4.5} y="6.25" width="3" height="1.5" rx=".75" fill="currentColor" />{/each}
    {/if}
  </svg>
{/snippet}

<div class="@container grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
  <div class="flex items-center gap-3 px-4 py-3">
    <FilterField bind:value={filter} label="Filter issues" placeholder="Filter issues" ondown={() => list?.focusFirst()}
      onenter={() => filter && rows[0] && start(rows[0])} onleave={() => nav.goCockpit(nav.project)} />
    <span class="seg" role="group" aria-label="Whose issues">
      {#each scopes as s (s.id)}
        <Button size="xs" selected={scope === s.id} aria-pressed={scope === s.id} onclick={() => pick(s.id)}>{s.label}</Button>
      {/each}
    </span>
    {#if data && !loading}
      <span class="hidden min-w-0 truncate text-sm text-faint @3xl:block"><span class="num">{rows.length}{rows.length !== issues.length ? ` of ${issues.length}` : ""}</span>{issues.length === 1 ? " issue" : " issues"}{#if teamLabel}{" in "}<span>{teamLabel}</span>{/if}</span>
    {/if}
    <span class="ml-auto flex shrink-0 items-center gap-2">
      <span class="text-sm text-faint @max-2xl:hidden" aria-hidden="true">Agent</span>
      <Select class="w-44! @max-2xl:w-40!" bind:value={selectedAgent} aria-label="Coding agent" title="The agent that works the ticket. Default is the project's own.">
        <option value="">Default ({agentName(projectAgent)})</option>
        <option value="claude">Claude</option>
        <option value="codex">Codex</option>
        <option value="opencode">OpenCode</option>
      </Select>
      <Button icon aria-label="Refresh" title="Refresh" {loading} disabled={!store.alive} onclick={() => load()}>{#if !loading}<Icon name="refresh-cw" size={14} />{/if}</Button>
    </span>
  </div>

  <div class="min-h-0 overflow-auto px-4 pb-6">
    {#if !store.alive}
      <EmptyState tone="bad" icon="circle-alert" title="The daemon is not running" body="It reads the issues from Linear.">
        <Button variant="primary" size="md" onclick={() => store.startDaemon()}>Start daemon</Button>
      </EmptyState>
    {:else if error}
      <EmptyState tone="bad" icon="circle-alert" title="Could not read the issues" body={error}>
        <Button variant="primary" size="md" onclick={() => load()}>Try again</Button>
      </EmptyState>
    {:else if data && !loading && issues.length === 0}
      <EmptyState icon="inbox" title={scope === "mine" ? "No open issues are assigned to you" : "This team has no open issues"} body={scope === "mine" ? "The rest of the team's issues may still be free to start." : ""}>
        {#if scope === "mine"}<Button variant="secondary" size="md" onclick={() => pick("team")}>Show team issues</Button>
        {:else}<Button variant="secondary" size="md" onclick={() => nav.newSession(nav.project)}>New session without a ticket</Button>{/if}
      </EmptyState>
    {:else if data && !loading && rows.length === 0}
      <EmptyState icon="search" title={`No issue matches “${filter.trim()}”`}>
        <Button variant="secondary" size="md" onclick={() => (filter = "")}>Clear filter</Button>
      </EmptyState>
    {:else}
      <PickList bind:this={list} items={rows} key={(t) => t.uuid} label="Issues" cols={COLS} loading={loading || !data} onpick={(t) => start(t)} dim={(t) => t.alreadyLive}>
        {#snippet head()}
          <span role="columnheader">Issue</span>
          <span role="columnheader">Title</span>
          <span role="columnheader" class="@max-3xl:hidden">Status</span>
          <span role="columnheader" class="@max-3xl:hidden">Priority</span>
          {#if scope === "team"}<span role="columnheader" class="@max-3xl:hidden">Assignee</span>{/if}
          <span role="columnheader"><span class="sr-only">Actions</span></span>
        {/snippet}
        {#snippet ghost(i)}
          <Skeleton width="56px" height="12px" /><Skeleton width={["58%", "72%", "41%"][i % 3]} /><span class="@max-3xl:hidden"><Skeleton width="80px" height="12px" /></span>
          <span class="@max-3xl:hidden"><Skeleton width="56px" height="12px" /></span>
        {/snippet}
        {#snippet row(t)}
          <span role="gridcell" class="num truncate text-sm text-faint">{t.identifier}</span>
          <span role="gridcell" class="flex min-w-0 items-center gap-2">
            <span class="truncate" data-row-title title={t.title}>{t.title}</span>
            {#if unrouted(t, members)}
              <span class="shrink-0 text-sm text-ink-2 @max-3xl:hidden" title="No label on this issue selects a repository of this stack. Starting it asks which ones to check out.">No repository label</span>
            {/if}
            {#if t.labels?.length}
              <span class="min-w-0 shrink-[99] truncate text-sm text-faint @max-3xl:hidden" title={t.labels.join(", ")}>{#each t.labels as l, i (l)}{i ? ", " : ""}<span>{l}</span>{/each}</span>
            {/if}
            {#if t.estimate}<span class="num shrink-0 text-sm text-faint @max-3xl:hidden">{t.estimate} {t.estimate === 1 ? "point" : "points"}</span>{/if}
          </span>
          <span class="contents @max-3xl:col-start-2 @max-3xl:row-start-2 @max-3xl:flex @max-3xl:min-w-0 @max-3xl:items-center @max-3xl:gap-4">
          <span role="gridcell" class="flex min-w-0 items-center gap-1.5 text-sm text-ink-2">
            {#if t.state}<Icon name={STATE_ICON[t.stateType ?? ""] ?? "circle"} size={14} class="text-faint" /><span class="truncate" title={t.state}>{t.state}</span>{/if}
          </span>
          <span role="gridcell" class="flex min-w-0 items-center gap-1.5 text-sm {t.priority ? 'text-ink-2' : 'text-faint'}">
            {@render priorityMark(t.priority)}<span class="truncate">{PRIORITY[t.priority] ?? PRIORITY[0]}</span>
          </span>
          {#if scope === "team"}<span role="gridcell" class="truncate text-sm {t.assignee ? 'text-ink-2' : 'text-faint'}">{t.assignee || "Unassigned"}</span>{/if}
          </span>
          <span role="gridcell" class="relative flex items-center justify-end gap-0.5 @max-3xl:col-start-3 @max-3xl:row-span-2 @max-3xl:row-start-1">
            <span class="absolute right-full mr-1 flex rounded-md bg-sel opacity-0 transition-opacity duration-100 group-focus-within/row:opacity-100 group-hover/row:opacity-100">
              <Button icon size="xs" aria-label={`Create local ticket from ${t.identifier}`} title="Create local ticket" onclick={() => work.promote({title:t.title, brief:"Follow up on " + t.identifier, projects:t.apps?.length ? t.apps : [nav.project], link:"linear:" + t.uuid})}><Icon name="list-checks" size={14} /></Button>
              {#if !t.alreadyLive && canChoose(t)}
                <Button icon size="xs" disabled={!!starting} aria-label={`Choose repositories for ${t.identifier}`} title="Choose repositories, then start" onclick={() => start(t, true)}><Icon name="layers" size={14} /></Button>
              {/if}
            </span>
            <Button size="xs" variant="secondary" class="w-24" loading={starting === t.identifier} disabled={!!starting} title={t.alreadyLive ? "Show its session" : `Start a session on ${t.identifier}`} onclick={() => start(t)}>{t.alreadyLive ? "Show session" : "Start"}</Button>
          </span>
        {/snippet}
      </PickList>
    {/if}
  </div>
</div>
