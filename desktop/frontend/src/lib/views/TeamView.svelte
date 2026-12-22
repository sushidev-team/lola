<script lang="ts">
  // The Team view: the team hub's chores, who works them, what they shipped,
  // and the org's Macs. Reads `hub` (polled only while this view is on screen)
  // and splits the board with the pure helpers in $lib/hubboard.
  //
  // Nothing here decides who may claim what. `local.claimable` / `local.reason`
  // are the daemon's answer for this Mac, a claim or release is re-checked by
  // the daemon when pressed, and a refusal is shown in the daemon's words
  // through ONE mapper (hubReason), never with a raw "Error:" prefix.
  //
  // Plain words throughout: a chore is "taken by" someone, a Mac was "last
  // seen", this machine is "this Mac". The view never says lease, heartbeat,
  // offer or device key.
  import { onDestroy, onMount, tick } from "svelte";
  import Button from "$lib/components/Button.svelte";
  import Chevron from "$lib/components/Chevron.svelte";
  import HubSyncButton from "$lib/components/hub/HubSyncButton.svelte";
  import FixAllButton from "$lib/components/hub/FixAllButton.svelte";
  import EmptyState from "$lib/components/EmptyState.svelte";
  import Skeleton from "$lib/components/Skeleton.svelte";
  import { agentName } from "$lib/homerows";
  import UpdateAllDialog from "$lib/components/hub/UpdateAllDialog.svelte";
  import TeamShares from "$lib/components/hub/TeamShares.svelte";
  import SharedSessionPane from "$lib/components/hub/SharedSessionPane.svelte";
  import { share } from "$lib/share.svelte";
  import { memberFor, membersWithoutMac } from "$lib/sharing";
  import TeammateActions from "$lib/components/hub/TeammateActions.svelte";
  import PinConfirm from "$lib/components/hub/PinConfirm.svelte";
  import Disclosure from "$lib/components/Disclosure.svelte";
  import Icon from "$lib/components/Icon.svelte";
  import Select from "$lib/components/Select.svelte";
  import TimeAgo from "$lib/components/TimeAgo.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { hub, connectionState } from "$lib/hub.svelte";
  import { teamErrorText } from "$lib/hubteam";
  import { nav } from "$lib/nav.svelte";
  import { sandboxLogin } from "$lib/sandboxlogin.svelte";
  import { store } from "$lib/store.svelte";
  import {
    attemptLine,
    boardSections,
    claimProjects,
    deliveryLabel,
    deviceOnline,
    dockerDown,
    fixAllItems,
    groupByAdvisory,
    groupByRepo,
    healthLine,
    hubReason,
    itemTitle,
    kindIcon,
    kindLabel,
    localSession,
    needsYou,
    onlineCount,
    packageLine,
    prURL,
    severityCounts,
    severityFill,
    severityLabel,
    severityTally,
    skipLine,
    splitFix,
    statsLine,
    whoOf,
    whyLine,
    workGroups,
    workingFor,
    type BoardGroup,
    type NeedsKind,
    type NeedsRow,
    type WorkGroup,
  } from "$lib/hubboard";
  import type { HubBoardItem, HubUpdateScope } from "@bindings/internal/protocol";
  import { ConfigService } from "@bindings/desktop";

  let release: (() => void) | null = null;
  /** Projects that take chores on this Mac; null = not read (or unreadable). */
  let choreProjects = $state<number | null>(null);
  /** The clock the "working for" lines read; ticks once a minute. */
  let now = $state(Date.now());
  let clock: ReturnType<typeof setInterval> | undefined;

  function readChoreProjects() {
    ConfigService.HubProjects()
      .then((ps) => (choreProjects = (ps ?? []).filter((p) => p.hubChores).length))
      .catch(() => (choreProjects = null));
  }

  onMount(() => {
    release = hub.watch({ board: true });
    readChoreProjects();
    clock = setInterval(() => (now = Date.now()), 60_000);
  });
  onDestroy(() => {
    release?.();
    clearInterval(clock);
  });

  // The "No project takes chores" banner is a read of config.toml. Settings is
  // where that changes, so the read runs again each time the settings overlay
  // closes; the banner never outlives the fix.
  let lastOverlay: string | null = null;
  $effect(() => {
    const o = nav.overlay as string | null;
    if (lastOverlay === "settings" && o !== "settings") readChoreProjects();
    lastOverlay = o;
  });

  const st = $derived(hub.status);
  const conn = $derived(connectionState(st, now));
  const sections = $derived(boardSections(hub.items));
  const needs = $derived(hub.board ? needsYou(hub.items, st, now) : []);
  const devices = $derived(hub.org?.devices ?? []);
  /** The Macs the hub listed; none while its read fails, so a stale list never stands in for it. */
  const macs = $derived(hub.orgError ? [] : devices);
  // Pinned teammates stay on the list (and removable) whether or not the Mac list loaded.
  const strangers = $derived(membersWithoutMac(share.members, macs));
  /** The Mac and direction being pinned, waiting for the person's fingerprint comparison. */
  let pinning = $state<{ id: string; allow: boolean } | null>(null);
  const online = $derived(onlineCount(devices, now));
  const orgName = $derived(st?.org || hub.org?.org || "Team hub");
  const health = $derived((st?.findingsHealth ?? []).map(healthLine).filter((h) => h !== null));
  const skips = $derived(skipGroups(st?.offerSkips ?? []));
  const stats = $derived(statsLine(hub.stats));
  /** The board is shown but the hub did not answer the last read. */
  const stale = $derived(!!hub.board && (!!hub.boardError || conn.tone === "bad"));

  const CONNECTION: Record<string, { icon: "circle-check" | "circle-x" | "triangle-alert"; cls: string }> = {
    good: { icon: "circle-check", cls: "text-good" },
    bad: { icon: "circle-x", cls: "text-bad" },
    warn: { icon: "triangle-alert", cls: "text-warn" },
  };

  /** This Mac first, then the ones that can take work, then the rest. */
  const roster = $derived([...macs].sort((a, b) => Number(b.me) - Number(a.me) || Number(deviceOnline(b, now)) - Number(deviceOnline(a, now))));

  /** The project a person picked for an item (or group) several projects could run. */
  let picks = $state<Record<string, string>>({});
  /** The daemon's refusal of the last claim/release, per item or group key. */
  let rowErrors = $state<Record<string, string>>({});
  /** Finished rows whose history is open. */
  let historyOpen = $state<Record<string, boolean>>({});
  /** The row a chip asked for, outlined for a moment. */
  let highlighted = $state("");

  const projectName = (p: string) => store.displayNameFor(p) || p;

  function openSettings() {
    nav.openOverlay("settings", "", "hub");
  }

  function setError(key: string, msg: string) {
    rowErrors = { ...rowErrors, [key]: msg };
  }

  /** Same skip reason on several chores reads once, with a count. */
  function skipGroups(list: { itemId: string; kind: string; reason: string }[]) {
    const by = new Map<string, { text: string; fix: string; count: number }>();
    for (const sk of list) {
      const l = skipLine(sk as never);
      const g = by.get(l.text) ?? { ...l, count: 0 };
      g.count++;
      by.set(l.text, g);
    }
    return [...by.values()];
  }

  type ClaimOpts = { errKey?: string; pickKey?: string; again?: boolean };

  /** The project a claim names: the person's pick when several fit, else the row's one project. */
  function claimProject(it: HubBoardItem, pickKey: string): { project: string; missing: boolean } {
    const choices = claimProjects(it);
    const project = choices.length ? (picks[pickKey] ?? "") : (it.local?.project ?? "");
    return { project, missing: choices.length > 0 && !project };
  }

  function askClaim(it: HubBoardItem, opts: ClaimOpts = {}) {
    const errKey = opts.errKey ?? it.id;
    setError(errKey, "");
    const { project, missing } = claimProject(it, opts.pickKey ?? it.id);
    if (missing) {
      setError(errKey, "Choose the project to run it in.");
      return;
    }
    const where = project ? projectName(project) : "its project";
    confirm.ask({
      title: opts.again ? "Claim this chore again?" : "Claim this chore?",
      subject: itemTitle(it),
      body: `Starts a session in ${where}.`,
      detail: "The team sees this Mac working it. A coding agent starts in a new worktree and opens a pull request.",
      confirmLabel: opts.again ? "Claim again" : "Claim",
      onConfirm: () => void claim(it, project, errKey),
    });
  }

  /**
   * The same pre-start check the store's open path runs: a sandboxed agent
   * with no login would start, print "Not logged in" and wait. A person who
   * gives up the login dialog gets a line saying why nothing started.
   */
  async function loginReady(project: string, errKey: string): Promise<boolean> {
    if (await sandboxLogin.ensure(project)) return true;
    setError(errKey, "the sandboxed agent has no login yet");
    return false;
  }

  async function claim(it: HubBoardItem, project: string, errKey: string) {
    if (!(await loginReady(project, errKey))) return;
    const r = await hub.claim(it.id, project);
    if (r.ok) store.setFlash(`Claimed ${itemTitle(it)} in ${projectName(r.data.project)}`);
    else setError(errKey, r.error);
  }

  function askRelease(it: HubBoardItem, errKey = it.id) {
    setError(errKey, "");
    confirm.ask({
      title: "Release this chore?",
      subject: itemTitle(it),
      body: "",
      detail: "Another Mac may take it, and this Mac skips it for 24 hours. The session keeps running, but the team stops hearing from it.",
      confirmLabel: "Release",
      onConfirm: () => void doRelease(it, errKey),
    });
  }

  // Available rows are grouped per project (the default) or per advisory. The
  // choice is a per-viewer convenience, remembered in this browser only.
  const GROUP_KEY = "lola.team.groupBy";
  function readGroupMode(): "project" | "advisory" {
    try {
      return localStorage.getItem(GROUP_KEY) === "advisory" ? "advisory" : "project";
    } catch {
      return "project";
    }
  }
  let groupMode = $state<"project" | "advisory">(readGroupMode());
  function setGroupMode(m: "project" | "advisory") {
    groupMode = m;
    try {
      localStorage.setItem(GROUP_KEY, m);
    } catch {
      // the choice just is not remembered
    }
  }
  const groups = $derived(groupMode === "project" ? groupByRepo(sections.available) : groupByAdvisory(sections.available));
  let expanded = $state<Record<string, boolean>>({});
  const working = $derived(workGroups(sections.mine, sections.teammates, st));
  const finishedCount = $derived(sections.done.length + sections.failed.length + sections.escalated.length);
  const progressCount = $derived(sections.mine.length + sections.teammates.length);
  const toggle = (key: string) => (expanded = { ...expanded, [key]: !expanded[key] });

  function askReleaseGroup(g: WorkGroup) {
    setError(g.key, "");
    const held = g.items.filter((it) => it.state === "claimed");
    if (held.length === 1) return askRelease(held[0], g.key);
    confirm.ask({
      title: `Release ${held.length} chores?`,
      body: "",
      detail: "Another Mac may take them, and this Mac skips them for 24 hours. The session keeps running, but the team stops hearing from it.",
      confirmLabel: "Release all",
      onConfirm: () => void releaseGroup(g, held),
    });
  }

  /** Releases one by one; every refusal is kept, one line per chore. */
  async function releaseGroup(g: WorkGroup, items: HubBoardItem[]) {
    let done = 0;
    const errs: string[] = [];
    for (const it of items) {
      const r = await hub.release(it.id);
      if (r.ok) done++;
      else errs.push(`${itemTitle(it)}: ${hubReason(r.error)}`);
    }
    setError(g.key, errs.join("\n"));
    if (done) store.setFlash(`Released ${done} ${done === 1 ? "chore" : "chores"}`);
  }

  /** A project group's name: this Mac's project for the repository, else the repository. */
  function groupName(g: BoardGroup): string {
    if (groupMode === "advisory") return g.key;
    const p = g.items.find((it) => it.local?.project)?.local?.project;
    return p ? projectName(p) : g.key || "Unknown repository";
  }

  function askFixAll(g: BoardGroup) {
    const gid = `group:${g.key}`;
    setError(gid, "");
    const items = fixAllItems(g);
    if (items.length === 0) return;
    // One chore: the single claim, its errors on the group header where the
    // button was pressed (its own row may be collapsed).
    if (items.length === 1) return askClaim(items[0], { errKey: gid, pickKey: gid });
    const { project, missing } = claimProject(items[0], gid);
    if (missing) {
      setError(gid, "Choose the project to run it in.");
      return;
    }
    const where = project ? projectName(project) : "its project";
    const { advisories, prs } = splitFix(items);
    const agents = (advisories.length ? 1 : 0) + prs.length;
    const body = prs.length === 0
      ? `Starts one agent for ${advisories.length} advisories in ${where}.`
      : advisories.length === 0
        ? `Starts ${agents} agents in ${where}, one per failing dependency bump.`
        : `Starts ${agents} agents in ${where}. One fixes the ${advisories.length === 1 ? "advisory" : `${advisories.length} advisories`}; each failing dependency bump gets its own.`;
    confirm.ask({
      title: "Fix all chores?",
      body,
      detail: "Each chore is claimed for this Mac. The advisories go to one agent and one pull request; a failing dependency bump keeps its own pull request.",
      confirmLabel: "Fix all",
      onConfirm: () => void fixAll(g, items, project),
    });
  }

  /** The open "Update all dependencies" dialog. */
  let updating = $state<{ g: BoardGroup; items: HubBoardItem[]; project: string } | null>(null);
  let updateErr = $state("");

  function openUpdateAll(g: BoardGroup) {
    const gid = `group:${g.key}`;
    setError(gid, "");
    const items = splitFix(fixAllItems(g)).advisories;
    if (items.length === 0) return;
    const { project, missing } = claimProject(items[0], gid);
    if (missing) {
      setError(gid, "Choose the project to run it in.");
      return;
    }
    updateErr = "";
    updating = { g, items, project };
  }

  async function startUpdate(scope: HubUpdateScope) {
    if (!updating) return;
    const { g, items, project } = updating;
    if (!(await loginReady(project, `group:${g.key}`))) {
      updating = null;
      return;
    }
    const r = await hub.claimMany(`group:${g.key}`, items.map((it) => it.id), project, scope);
    if (r.ok) {
      updating = null;
      store.setFlash(`Started a dependency update in ${projectName(r.data.project)}`);
    } else {
      updateErr = hubReason(r.error);
    }
  }

  /** Advisories as one claim, each failing bump as its own; every refusal is kept. */
  async function fixAll(g: BoardGroup, items: HubBoardItem[], project: string) {
    const gid = `group:${g.key}`;
    if (!(await loginReady(project, gid))) return;
    const { advisories, prs } = splitFix(items);
    const errs: string[] = [];
    let claimed = 0;
    if (advisories.length > 1) {
      const r = await hub.claimMany(gid, advisories.map((it) => it.id), project);
      if (r.ok) claimed += advisories.length;
      else errs.push(hubReason(r.error));
    } else if (advisories.length === 1) {
      const r = await hub.claim(advisories[0].id, project);
      if (r.ok) claimed++;
      else errs.push(`${itemTitle(advisories[0])}: ${hubReason(r.error)}`);
    }
    for (const it of prs) {
      const r = await hub.claim(it.id, project || it.local?.project || "");
      if (r.ok) claimed++;
      else errs.push(`${itemTitle(it)}: ${hubReason(r.error)}`);
    }
    setError(gid, errs.join("\n"));
    if (claimed) store.setFlash(`Claimed ${claimed} ${claimed === 1 ? "chore" : "chores"} in ${project ? projectName(project) : groupName(g)}`);
  }

  async function doRelease(it: HubBoardItem, errKey = it.id) {
    const r = await hub.release(it.id);
    if (r.ok) store.setFlash(r.data.message ? hubReason(r.data.message) : `Released ${itemTitle(it)}`, r.data.queued ? "warn" : "good");
    else setError(errKey, r.error);
  }

  /** A team admin removes a Mac: the hub stops accepting it at once. */
  function askRevoke(name: string, shown: string) {
    setError(`device:${name}`, "");
    confirm.ask({
      title: "Remove this Mac from the team?",
      subject: `${shown} · ${st?.org || "the team"}`,
      body: "",
      detail: "The hub stops accepting it at once and hands its chores back to the team. To come back it needs a new invite.",
      confirmLabel: "Remove",
      onConfirm: () => void doRevoke(name, shown),
    });
  }

  async function doRevoke(name: string, shown: string) {
    const r = await hub.revokeDevice(name);
    if (r.ok) store.setFlash(`Removed ${shown} from the team`, "good");
    else setError(`device:${name}`, teamErrorText(r.error));
  }

  /** Busy per row: a claim on one chore never greys out another. */
  const claimBusy = (id: string) => hub.isBusy(`claim:${id}`);
  const joining = $derived(hub.isBusy("join") || hub.isBusy("leave"));

  // A chip's click: bring that chore into view, open what hides it, outline it.
  $effect(() => {
    const id = hub.focusItem;
    if (!id || !hub.board) return;
    const it = hub.items.find((x) => x.id === id);
    if (it?.state === "open") {
      const key = groupMode === "project" ? it.repo || "" : it.kind === "dep_advisory" && it.advisory ? it.advisory : itemTitle(it);
      expanded = { ...expanded, [key]: true };
    } else if (it && (it.state === "claimed" || it.state === "in_review")) {
      const w = working.find((g) => g.items.some((x) => x.id === id));
      if (w) expanded = { ...expanded, [w.key]: true };
    }
    hub.focusItem = "";
    highlighted = id;
    void tick().then(() => {
      const el =
        document.querySelector(`[data-needs-item="${CSS.escape(id)}"]`) ?? document.querySelector(`[data-board-item="${CSS.escape(id)}"]`);
      (el as HTMLElement | null)?.scrollIntoView?.({ block: "center" });
    });
    setTimeout(() => {
      if (highlighted === id) highlighted = "";
    }, 4000);
  });

  // Red is for what broke, orange for what waits on a person.
  const NEEDS_TONE: Record<NeedsKind, string> = {
    taken: "text-orange",
    failed: "text-bad",
    escalated: "text-orange",
    review: "text-orange",
    critical: "text-orange",
  };

  /** Only a pull request that needs work is coloured; the rest reads as metadata. */
  function deliveryTone(d: string): string {
    if (d === "ci_failed" || d === "merge_conflict") return "text-bad";
    if (d === "changes_requested") return "text-orange";
    return "text-ink-2";
  }

  /** The first clause is the state, the rest explains it. */
  function splitWhy(why: string): [string, string] {
    const i = why.indexOf(" · ");
    return i < 0 ? [why, ""] : [why.slice(0, i), why.slice(i)];
  }
</script>

{#snippet sevMark(sev: string | undefined)}
  {#if sev}
    <span class="inline-flex items-center gap-1.5 text-sm text-ink-2" data-severity={sev.toLowerCase()}><span class="size-2 shrink-0 rounded-[2px] {severityFill(sev.toLowerCase() === 'medium' ? 'moderate' : sev.toLowerCase())}" aria-hidden="true"></span>{severityLabel(sev)}</span>
  {/if}
{/snippet}

{#snippet sectionHead(id: string, title: string, count: number | null, hint = "", extra: import("svelte").Snippet | null = null)}
  <header class="flex min-h-9 min-w-0 items-center gap-3 border-b border-edge pb-1.5">
    <h2 {id} class="shrink-0 text-lg text-ink">{title}{#if count !== null}{" "}<span class="num ml-1 text-base font-normal text-faint">{count}</span>{/if}</h2>
    {#if hint}<p class="min-w-0 truncate text-sm text-faint" title={hint}>{hint}</p>{/if}
    {#if extra}<span class="ml-auto shrink-0">{@render extra()}</span>{/if}
  </header>
{/snippet}

{#snippet ghostRows(n: number)}
  <ul class="divide-y divide-edge/40" aria-hidden="true">
    {#each { length: n } as _, i (i)}
      <li class="grid min-h-14 grid-cols-[minmax(0,1fr)_72px] items-center gap-4 px-2 py-2">
        <span class="grid gap-1.5"><Skeleton width={["34%", "26%", "40%"][i % 3]} /><Skeleton width={["52%", "44%", "60%"][i % 3]} height="10px" /></span>
        <Skeleton height="24px" />
      </li>
    {/each}
  </ul>
{/snippet}

<!-- A refusal, in plain words. Docker being down is the one a person fixes
     from here, so it carries the way to the doctor. -->
{#snippet errorLine(key: string, cls = "")}
  {#if rowErrors[key]}
    <p role="alert" class="col-span-full flex min-w-0 flex-wrap items-center gap-2 whitespace-pre-line break-words text-sm text-bad {cls}" data-row-error>
      <span class="min-w-0">{hubReason(rowErrors[key])}</span>
      {#if dockerDown(rowErrors[key])}
        <Button size="xs" variant="secondary" onclick={() => nav.openOverlay("doctor")}>Open doctor</Button>
      {/if}
    </p>
  {/if}
{/snippet}

<!-- A read that failed: what is true, and the way to ask again. -->
{#snippet readError(msg: string)}
  <div role="alert" class="flex min-w-0 items-center gap-2 py-2.5 text-ink-2">
    <span class="text-bad"><Icon name="circle-alert" size={14} /></span>
    <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">{hubReason(msg)}</span>
    <Button size="xs" variant="secondary" onclick={() => void hub.refresh({ fresh: true })}>Try again</Button>
  </div>
{/snippet}

{#snippet projectPick(it: HubBoardItem, key: string, label: string)}
  {@const choices = claimProjects(it)}
  {#if it.local?.claimable && choices.length}
    <Select class="w-44!" aria-label="Project for {label}" bind:value={picks[key]}>
      <option value="">Choose a project</option>
      {#each choices as p (p)}<option value={p}>{projectName(p)}</option>{/each}
    </Select>
  {/if}
{/snippet}

{#snippet prBits(it: HubBoardItem)}
  {@const pr = prURL(it)}
  {#if it.outcome?.delivery}
    <span class="text-sm whitespace-nowrap {deliveryTone(it.outcome.delivery)}" data-delivery={it.outcome.delivery}>{deliveryLabel(it.outcome.delivery)}</span>
  {/if}
  {#if pr}
    <Button size="xs" icon aria-label="Open pull request" title={pr} onclick={() => store.openURL(pr)}><Icon name="git-pull-request" size={14} /></Button>
  {/if}
{/snippet}

<!-- One chore per line, columns aligned across the group:
     severity, id, package from → to, where, age, action. -->
{#snippet itemRow(it: HubBoardItem, where: string, action: import("svelte").Snippet<[HubBoardItem]> | null, note = "", indent = true)}
  {@const place = where || (it.reporters > 1 ? `${it.reporters} reporters` : "")}
  <li class="team-row group/row grid min-h-10 min-w-0 items-center gap-x-4 gap-y-0.5 py-1.5 pr-2 transition-colors duration-100 hover:bg-sel/40 {indent ? 'pl-8' : 'pl-2'} {highlighted === it.id ? 'outline outline-2 -outline-offset-2 outline-accent' : ''}" data-board-item={it.id}>
    <span>{@render sevMark(it.severity)}</span>
    <span class="min-w-0 truncate text-ink" title={`${kindLabel(it.kind)}: ${itemTitle(it)}`} data-item-title>{itemTitle(it)}</span>
    <span class="min-w-0 truncate font-mono text-sm text-ink-2" title={packageLine(it)}>{packageLine(it)}</span>
    <span class="team-place min-w-0 truncate text-sm text-faint" title={place}>{place}</span>
    <span class="team-age text-right text-sm text-faint"><TimeAgo at={it.firstSeen} hint="First reported" /></span>
    <span class="flex shrink-0 items-center justify-end gap-2">{#if action}{@render action(it)}{/if}</span>
    {#if note}<span class="col-span-full text-sm text-faint" data-claim-reason>{note}</span>{/if}
    {@render errorLine(it.id)}
  </li>
{/snippet}

{#snippet claimAction(it: HubBoardItem)}
  {@const claimable = !!it.local?.claimable}
  {@render projectPick(it, it.id, itemTitle(it))}
  <Button size="xs" class="text-ink-2! enabled:hover:text-ink!" disabled={!claimable || claimBusy(it.id) || joining} loading={claimBusy(it.id)}
    title={claimable ? `Claim ${itemTitle(it)}` : hubReason(it.local?.reason) || "Not claimable on this Mac"}
    onclick={() => askClaim(it)}>Claim</Button>
{/snippet}

<!-- In progress: the PR's state and link for every row, mine or a
     teammate's; this Mac's rows still holding a claim can be given back. -->
{#snippet progressAction(it: HubBoardItem)}
  {@render prBits(it)}
  {#if (it.lease?.mine || it.owner?.mine) && it.state === "claimed"}
    <Button variant="danger" size="xs" disabled={hub.isBusy(`release:${it.id}`) || joining} loading={hub.isBusy(`release:${it.id}`)} onclick={() => askRelease(it)}>Release…</Button>
  {/if}
{/snippet}

{#snippet resultAction(it: HubBoardItem)}
  {@render prBits(it)}
  {#if it.escalation?.url}
    <Button size="xs" title={it.escalation.url} onclick={() => store.openURL(it.escalation!.url!)}>
      <Icon name="external-link" size={14} /> {it.escalation.identifier || "Linear issue"}
    </Button>
  {:else if it.escalation?.pending}
    <span class="text-sm text-faint">Linear issue on its way</span>
  {/if}
{/snippet}

{#snippet finished(rows: HubBoardItem[])}
  <ul class="divide-y divide-edge/40">
    {#each rows as it (it.id)}
      {@const who = whoOf(it)}
      {@const hist = it.history ?? []}
      {@const why = whyLine(it)}
      <li class="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 px-2 py-2 {highlighted === it.id ? 'outline outline-2 -outline-offset-2 outline-accent' : ''}" data-board-item={it.id}>
        <span class="grid min-w-0 gap-0.5">
          <span class="flex min-w-0 items-baseline gap-2">
            <span class="min-w-0 truncate text-ink" data-item-title>{itemTitle(it)}</span>
            {#if it.package}<span class="min-w-0 truncate font-mono text-sm text-ink-2">{it.package}</span>{/if}
          </span>
          <span class="min-w-0 text-sm text-faint" data-finished-meta>{it.repo}{#if who}{" · "}{who.mine ? "This Mac" : who.name}{#if !who.mine && who.device && who.device !== who.name}{" · "}{who.device}{/if}{/if}{" · "}<TimeAgo at={it.lastSeen} hint="Last update" />{#if why}{" · "}{why}{/if}</span>
        </span>
        <span class="flex shrink-0 items-center gap-1.5">{@render resultAction(it)}</span>
        {#if hist.length}
          <span class="col-span-full -ml-1.5 mt-0.5">
            <Button size="xs" aria-expanded={!!historyOpen[it.id]} onclick={() => (historyOpen = { ...historyOpen, [it.id]: !historyOpen[it.id] })}>
              <Chevron open={!!historyOpen[it.id]} /> History <span class="num">{hist.length}</span>
            </Button>
            {#if historyOpen[it.id]}
              <ol class="mt-1 ml-3 grid gap-1 border-l border-edge pl-3 text-sm" data-history={it.id}>
                {#each hist as a, i (i)}
                  {@const l = attemptLine(a)}
                  <li class="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] gap-x-2">
                    <span class="min-w-0"><span class="text-ink-2">{l.what}</span>{" "}<span class="text-faint">· {l.who}</span></span>
                    <span class="text-faint"><TimeAgo at={a.at} /></span>
                  </li>
                {/each}
              </ol>
            {/if}
          </span>
        {/if}
      </li>
    {/each}
  </ul>
{/snippet}

{#snippet needsRow(n: NeedsRow)}
  {@const it = n.item}
  {@const claimable = !!it?.local?.claimable}
  {@const [state, more] = splitWhy(n.why)}
  <li class="grid min-h-14 min-w-0 grid-cols-[14px_minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1 px-2 py-2.5 {highlighted === n.id ? 'outline outline-2 -outline-offset-2 outline-accent' : ''}"
    data-needs-item={n.id} data-needs-kind={n.kind}>
    <span class="self-start pt-px {NEEDS_TONE[n.kind]}"><Icon name={n.kind === "failed" ? "circle-x" : "circle-alert"} size={14} /></span>
    <span class="grid min-w-0 gap-0.5">
      <span class="flex min-w-0 items-baseline gap-2">
        <span class="min-w-0 truncate font-medium text-ink" data-item-title>{n.title}</span>
        {#if it?.package}<span class="min-w-0 truncate font-mono text-sm text-ink-2">{it.package}</span>{/if}
        {#if n.repo}<span class="min-w-0 truncate text-sm text-faint">{n.repo}</span>{/if}
      </span>
      <span class="min-w-0 text-sm text-ink-2" data-needs-why><span class={NEEDS_TONE[n.kind]}>{state}</span>{more}</span>
    </span>
    <span class="flex shrink-0 flex-wrap items-center justify-end gap-2">
      {#if n.pr}<Button size="sm" title={n.pr} onclick={() => store.openURL(n.pr)}><Icon name="git-pull-request" size={14} /> Open PR</Button>{/if}
      {#if n.issue}<Button size="sm" variant="secondary" title={n.issue} onclick={() => store.openURL(n.issue)}><Icon name="external-link" size={14} /> Open Linear issue</Button>{/if}
      {#if n.session}<Button size="sm" variant="secondary" onclick={() => nav.openSession(n.session)}><Icon name="terminal" size={14} /> Open session</Button>{/if}
      {#if it && claimable}
        {@render projectPick(it, `needs:${n.id}`, n.title)}
        <Button size="sm" variant={n.kind === "critical" ? "primary" : "secondary"} disabled={claimBusy(it.id) || joining} loading={claimBusy(it.id)}
          onclick={() => askClaim(it, { errKey: `needs:${n.id}`, pickKey: `needs:${n.id}`, again: n.kind !== "critical" })}>{n.kind === "critical" ? "Claim" : "Claim again"}</Button>
      {/if}
    </span>
    {#if it && !claimable && it.local?.reason && (n.kind === "critical" || n.kind === "failed")}
      <span class="col-start-2 -col-end-1 text-sm text-faint" data-claim-reason>Can't claim here: {hubReason(it.local.reason)}</span>
    {/if}
    {@render errorLine(`needs:${n.id}`, "pl-6")}
  </li>
{/snippet}

{#snippet groupSwitch()}
  <span class="seg" role="group" aria-label="Group available chores">
    {#each [["project", "By project"], ["advisory", "By advisory"]] as [mode, text] (mode)}
      <!-- aria-pressed spelled out: a toggle group reports "false" on the
           other half too, which Button's selected alone leaves unset. -->
      <Button size="xs" selected={groupMode === mode} aria-pressed={groupMode === mode} onclick={() => setGroupMode(mode as "project" | "advisory")}>{text}</Button>
    {/each}
  </span>
{/snippet}

<!-- A group's own line: a wide disclosure with its name over one line of facts, then its actions. -->
{#snippet groupToggle(key: string, rowsId: string, name: string, meta: import("svelte").Snippet, titled = false)}
  <button type="button" class="grid min-w-0 cursor-pointer grid-cols-[14px_minmax(0,1fr)] items-start gap-x-2.5 rounded-md px-2 py-1 text-left transition-colors duration-100 hover:bg-sel/50"
    aria-expanded={!!expanded[key]} aria-controls={rowsId} aria-label={name} onclick={() => toggle(key)}>
    <span class="pt-px text-faint"><Chevron open={!!expanded[key]} /></span>
    <span class="grid min-w-0 gap-0.5">
      <span class="min-w-0 truncate font-medium text-ink" data-group-title={titled ? "" : undefined}>{name}</span>
      <span class="min-w-0 truncate text-sm text-ink-2">{@render meta()}</span>
    </span>
  </button>
{/snippet}

<div class="grid h-full min-h-0 grid-rows-[minmax(0,1fr)]" data-team-view>
  <!-- A teammate's terminal replaces the board while one is attached. It is always mounted
       and only hidden (see SharedSessionPane), so no branch here ever mounts a terminal. -->
  <SharedSessionPane />
  <div class="@container grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)] {share.attachedId ? 'hidden' : ''}" data-team-board>
  <div class="flex min-h-14 min-w-0 items-center gap-x-4 px-6 py-3">
    {#if hub.joined}
      <span class="min-w-0 truncate text-lg text-ink">{orgName}</span>
      <span class="inline-flex shrink-0 items-center gap-1.5 text-sm text-ink-2" data-connection={conn.tone}><span class={CONNECTION[conn.tone]?.cls ?? "text-faint"}><Icon name={CONNECTION[conn.tone]?.icon ?? "circle-check"} size={14} /></span>{conn.label}</span>
      {#if hub.org}<span class="num shrink-0 text-sm text-faint" data-online>{online} of {devices.length} {devices.length === 1 ? "Mac" : "Macs"} online</span>{/if}
      {#if stats}<span class="num hidden min-w-0 truncate text-sm text-faint @3xl:block" data-team-stats>{stats}</span>{/if}
    {/if}
    <span class="ml-auto flex shrink-0 items-center gap-1">
      {#if hub.joined}<HubSyncButton size="sm" compact />{/if}
      <Button icon aria-label="Team hub settings" title="Team hub settings" onclick={openSettings}><Icon name="settings" size={14} /></Button>
    </span>
  </div>

  <div class="min-h-0 overflow-auto">
    {#if hub.outdated}
      <EmptyState tone="bad" icon="circle-alert" title={hub.statusError} body="The running daemon is older than this app.">
        <Button variant="primary" size="md" onclick={() => store.restartDaemon()}>Restart daemon</Button>
      </EmptyState>
    {:else if !hub.loaded}
      <div class="mx-auto grid w-full max-w-[1480px] gap-8 px-6 pb-10" role="status" aria-label="Checking the hub">
        {#each [2, 3] as n (n)}<div><span class="flex h-9 items-center border-b border-edge"><Skeleton width="120px" height="16px" /></span>{@render ghostRows(n)}</div>{/each}
      </div>
    {:else if hub.statusError && !st}
      <div data-daemon-down class="h-full">
        <EmptyState tone="bad" icon="circle-alert" title="The lola daemon is not answering." body={hubReason(hub.statusError)}>
          <Button variant="primary" size="md" onclick={() => store.startDaemon()}>Start daemon</Button>
        </EmptyState>
      </div>
    {:else if !hub.joined}
      <div class="h-full" data-team-empty>
        {#if hub.revoked}
          <div class="h-full" data-hub-revoked>
            <EmptyState icon="users" title="This Mac was removed from the team" body="The hub no longer accepts this Mac. Ask your hub admin for a new invite and join again.">
              <Button variant="primary" size="md" onclick={openSettings}>Join again</Button>
            </EmptyState>
          </div>
        {:else}
          <EmptyState icon="users" title="Share chores with your team" body="One Mac fixes each security advisory and failing dependency bump. The team sees the pull request.">
            <Button variant="primary" size="md" onclick={openSettings}>Set up Team hub</Button>
          </EmptyState>
        {/if}
      </div>
    {:else}
      <div class="mx-auto grid w-full max-w-[1480px] gap-8 px-6 pb-10">
        {#if stale || st?.lastError || hub.boardError || choreProjects === 0}
          <div class="grid gap-1">
            {#if stale}
              <p role="status" class="flex min-w-0 items-center gap-2 py-1 text-ink-2" data-stale>
                <span class="text-warn"><Icon name="clock" size={14} /></span>
                <span>{#if hub.board?.fetchedAt}<TimeAgo at={hub.board.fetchedAt} prefix="As of " />{:else}As of the last read{/if}{" · hub unreachable"}</span>
              </p>
            {/if}
            {#if st?.lastError}
              <p role="alert" class="flex min-w-0 items-center gap-2 py-1 text-ink-2">
                <span class="text-bad"><Icon name="circle-alert" size={14} /></span>
                <span class="min-w-0 [overflow-wrap:anywhere]">{hubReason(st.lastError)}{#if st.lastErrorAt}{" · "}<TimeAgo at={st.lastErrorAt} class="text-faint" />{/if}</span>
              </p>
            {/if}
            {#if hub.boardError}{@render readError(hub.boardError)}{/if}
            {#if choreProjects === 0}
              <div class="flex min-w-0 items-center gap-2 py-1" data-no-chore-projects>
                <span class="text-faint"><Icon name="folder" size={14} /></span>
                <span class="min-w-0 text-ink-2">No project on this Mac takes chores yet.</span>
                <Button size="xs" variant="secondary" onclick={openSettings}>Choose projects</Button>
              </div>
            {/if}
          </div>
        {/if}

        <div class="grid min-w-0 items-start gap-8 @6xl:grid-cols-[minmax(0,1fr)_340px] @6xl:gap-10">
          <div class="grid min-w-0 gap-8">
            {#if needs.length}
              <section class="min-w-0" aria-labelledby="team-needs" data-needs>
                {@render sectionHead("team-needs", "Needs you", needs.length)}
                <ul class="divide-y divide-edge/40">
                  {#each needs as n (n.id)}{@render needsRow(n)}{/each}
                </ul>
              </section>
            {/if}

            <section class="min-w-0" aria-labelledby="team-available">
              {@render sectionHead("team-available", "Available", hub.board ? sections.available.length : null, severityCounts(sections.available), sections.available.length ? groupSwitch : null)}
              {#if !hub.board}
                {#if !hub.boardError}{@render ghostRows(3)}{/if}
              {:else if sections.available.length === 0}
                <p class="flex items-center gap-2 px-2 py-4 text-ink-2" data-available-empty><span class="text-good"><Icon name="check" size={14} /></span><span>{sections.waiting.length ? "Nothing to start on. The rest waits for a fix." : "Nothing waiting. The team is caught up."}</span></p>
              {:else}
                <ul class="divide-y divide-edge/40">
                  {#each groups as g (g.key)}
                    {@const gid = `group:${g.key}`}
                    {@const name = groupName(g)}
                    {@const fix = groupMode === "project" ? fixAllItems(g) : []}
                    {@const fixAdvisories = splitFix(fix).advisories.length}
                    {@const busy = claimBusy(gid) || fix.some((it) => claimBusy(it.id))}
                    <li class="min-w-0" data-board-group={g.key}>
                      <div class="grid min-h-14 min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 py-1.5 pr-2">
                        {#snippet groupMeta()}<span class="num" data-group-count>{groupMode === "project" ? `${g.items.length} ${g.items.length === 1 ? "chore" : "chores"}` : `${g.items.length} ${g.items.length === 1 ? "repository" : "repositories"}`}{severityCounts(g.items) ? ` · ${groupMode === "project" ? severityCounts(g.items) : severityLabel(g.worst).toLowerCase()}` : ""}</span>{#if groupMode === "project" && name !== g.key}<span class="text-faint">{" · "}{g.key}</span>{/if}{/snippet}
                        {@render groupToggle(g.key, `${gid}-rows`, name, groupMeta, true)}
                        <span class="flex shrink-0 items-center gap-2">
                          {#if fix.length}{@render projectPick(fix[0], gid, name)}{/if}
                          {#if groupMode === "project"}
                            <FixAllButton label={fix.length > 1 ? `Fix all ${fix.length}` : "Claim"}
                              disabled={fix.length === 0 || busy || joining}
                              loading={busy}
                              updateDisabled={fixAdvisories === 0}
                              title={fix.length ? `Start work on ${fix.length === 1 ? "this chore" : `${fix.length} chores`}` : hubReason(g.reason) || "Not claimable on this Mac"}
                              onFix={() => askFixAll(g)} onUpdateAll={() => openUpdateAll(g)} />
                          {/if}
                        </span>
                        {#if g.reason}<p class="col-span-full flex items-center gap-1.5 pl-8 text-sm text-faint" data-group-reason><Icon name="lock" size={12} /> Can't claim here: {hubReason(g.reason)}</p>{/if}
                        {@render errorLine(gid, "pl-8")}
                      </div>
                      {#if expanded[g.key]}
                        <ul id={`${gid}-rows`} class="mb-2">
                          {#each g.items as it (it.id)}
                            {@render itemRow(it, groupMode === "project" ? "" : it.repo, claimAction, !it.local?.claimable && !g.reason ? `Can't claim here: ${hubReason(it.local?.reason) || "not on this Mac"}` : "")}
                          {/each}
                        </ul>
                      {/if}
                    </li>
                  {/each}
                </ul>
              {/if}
            </section>

            <section class="min-w-0" aria-labelledby="team-progress">
              {@render sectionHead("team-progress", "In progress", hub.board ? progressCount : null)}
              {#if !hub.board}
                {#if !hub.boardError}{@render ghostRows(2)}{/if}
              {:else if working.length === 0}
                <p class="px-2 py-4 text-ink-2">No one is working a chore right now.</p>
              {:else}
                <ul class="divide-y divide-edge/40">
                  {#each working as w (w.key)}
                    {@const proj = w.items.find((it) => it.local?.project)?.local?.project}
                    {@const first = w.items.find((it) => it.claimedAt === w.since) ?? w.items[0]}
                    {@const forText = workingFor(first, now)}
                    {@const held = w.items.filter((it) => it.state === "claimed").length}
                    {@const session = w.mine ? w.session || localSession(w.items[0], st) : ""}
                    <li class="min-w-0" data-work-group={w.key} data-mine={w.mine || undefined}>
                      <div class="grid min-h-14 min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 py-1.5 pr-2">
                        {#snippet workMeta()}<span class={w.mine ? "text-ink" : ""} data-work-who>{w.mine ? "This Mac" : w.device !== w.who ? `${w.who} · ${w.device}` : w.who}</span>{#if forText}{" · "}<span data-working-for>{forText}</span>{/if}<span class="text-faint">{" · "}<span class="num">{w.items.length} {w.items.length === 1 ? "chore" : "chores"}</span>{#if proj}{" · "}{w.repo}{/if}</span>{/snippet}
                        {@render groupToggle(w.key, `${w.key}-rows`, proj ? projectName(proj) : w.repo, workMeta)}
                        <span class="flex shrink-0 items-center gap-2">
                          {#if w.items.length === 1}{@render prBits(w.items[0])}{/if}
                          {#if w.mine}
                            {#if held}
                              <Button variant="danger" size="sm" disabled={joining || w.items.some((it) => hub.isBusy(`release:${it.id}`))} onclick={() => askReleaseGroup(w)}>{held > 1 ? "Release all…" : "Release…"}</Button>
                            {/if}
                            {#if session}<Button size="sm" variant="secondary" onclick={() => nav.openSession(session)}><Icon name="terminal" size={14} /> Open session</Button>{/if}
                          {/if}
                        </span>
                        {@render errorLine(w.key, "pl-8")}
                      </div>
                      {#if expanded[w.key]}
                        <ul id={`${w.key}-rows`} class="mb-2">
                          {#each w.items as it (it.id)}
                            {@render itemRow(it, "", progressAction)}
                          {/each}
                        </ul>
                      {/if}
                    </li>
                  {/each}
                </ul>
              {/if}
            </section>

            {#if sections.waiting.length > 0}
              <!-- Open advisories nothing fixes yet: no Mac takes one on its own.
                   A person may still claim one (to replace or pin the package). -->
              <section class="min-w-0" aria-labelledby="team-waiting">
                {@render sectionHead("team-waiting", "Waiting for a fix", sections.waiting.length)}
                <p class="px-2 pt-2 pb-1 text-sm text-ink-2">No published version fixes these yet, so no Mac starts on them. Each one is offered again as soon as a fix is out.</p>
                <ul class="divide-y divide-edge/40" data-board-waiting>
                  {#each sections.waiting as it (it.id)}
                    {@render itemRow(it, it.repo, claimAction, whyLine(it), false)}
                  {/each}
                </ul>
              </section>
            {/if}

            {#if health.length || skips.length}
              <section class="min-w-0" aria-labelledby="team-loop" data-loop-health>
                {@render sectionHead("team-loop", "What this Mac could not do", null)}
                <ul class="divide-y divide-edge/40">
                  {#each health as h (h!.repo)}
                    <li class="grid min-w-0 gap-0.5 px-2 py-2.5" data-health-repo={h!.repo}>
                      <span class="min-w-0 text-ink">{h!.text}{" "}<span class="text-sm text-faint">{h!.repo}</span></span>
                      <span class="text-sm text-ink-2">{h!.fix}</span>
                    </li>
                  {/each}
                  {#each skips as s (s.text)}
                    <li class="grid min-w-0 gap-0.5 px-2 py-2.5" data-offer-skip>
                      <span class="min-w-0 text-ink">{s.count === 1 ? "One chore was" : `${s.count} chores were`} not taken: {s.text}</span>
                      {#if s.fix}<span class="text-sm text-ink-2">{s.fix}</span>{/if}
                    </li>
                  {/each}
                </ul>
              </section>
            {/if}
          </div>

          <aside class="grid min-w-0 items-start gap-8 @3xl:grid-cols-2 @6xl:grid-cols-1" aria-label="Who is around">
            <section class="min-w-0" aria-labelledby="team-devices">
              {@render sectionHead("team-devices", "Macs", hub.org || strangers.length ? macs.length + strangers.length : null)}
              {#if share.error}<p role="alert" class="px-2 py-2 text-sm text-warn" data-share-error>{share.error}</p>{/if}
              {#if share.membersOffline}<p class="px-2 py-2 text-sm text-ink-2">The hub could not be reached. Only Macs you already pinned can be changed.</p>{/if}
              {#if hub.orgError}
                {@render readError(hub.orgError)}
              {:else if !hub.org}
                {@render ghostRows(2)}
              {:else if devices.length === 0 && strangers.length === 0}
                <p class="px-2 py-4 text-ink-2">No Mac has joined yet.</p>
              {/if}
              {#if macs.length > 0 || strangers.length > 0}
                <ul class="divide-y divide-edge/40">
                  {#each roster as d (d.name)}
                    {@const up = deviceOnline(d, now)}
                    <li class="group/row grid min-h-14 min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 px-2 py-2" data-device={d.name}>
                      <span class="grid min-w-0 grid-cols-[14px_minmax(0,1fr)] gap-x-2.5 gap-y-0.5">
                        <!-- Shape AND words, never colour alone: a filled dot
                             and "Online", or a hollow ring and "Offline". -->
                        <span class="grid place-items-center"><span class="size-2 rounded-full {up ? 'bg-good' : 'border border-faint'}" role="img" aria-label={up ? "Online" : "Offline"}></span></span>
                        <span class="flex min-w-0 items-baseline gap-2">
                          <span class="min-w-0 truncate {up ? 'text-ink' : 'text-ink-2'}">{d.member || d.name}</span>
                          {#if d.me}<span class="shrink-0 text-sm text-faint">This Mac</span>{/if}
                        </span>
                        <span class="col-start-2 min-w-0 truncate text-sm text-faint"><span data-device-state>{up ? "Online" : "Offline"}</span>{#if !up}{#if d.lastSeen}<TimeAgo at={d.lastSeen} prefix=", last seen " />{:else}, never seen{/if}{/if}{#if d.member}{" · "}{d.name}{/if}{#if up && d.agents?.length}{" · "}{d.agents.map(agentName).join(", ")}{/if}</span>
                      </span>
                      <span class="flex items-center gap-1.5">
                        {#if memberFor(share.members, d)}
                          {@const tm = memberFor(share.members, d)!}
                          <TeammateActions member={tm} onpin={(dir) => (pinning = { id: tm.deviceId, allow: dir === "allow" })} />
                        {/if}
                        {#if hub.admin && !d.me}
                          <Button size="xs" icon variant="danger" class="opacity-0 group-focus-within/row:opacity-100 group-hover/row:opacity-100" aria-label="Remove {d.member || d.name} from the team" title="Remove from the team"
                            loading={hub.isBusy(`revoke:${d.name}`)} onclick={() => askRevoke(d.name, d.member || d.name)}>{#if !hub.isBusy(`revoke:${d.name}`)}<Icon name="trash-2" size={14} />{/if}</Button>
                        {/if}
                        {#if up}<span class="num w-10 text-right text-sm whitespace-nowrap {d.freeSlots ? 'text-ink-2' : 'text-faint'}" title={d.freeSlots ? `Room for ${d.freeSlots} more ${d.freeSlots === 1 ? "session" : "sessions"}` : "No room for another session"}>{d.freeSlots ? `${d.freeSlots} free` : "Full"}</span>{/if}
                      </span>
                      {#if pinning && memberFor(share.members, d)?.deviceId === pinning.id}
                        <div class="col-span-2 pt-2"><PinConfirm member={memberFor(share.members, d)!} allow={pinning.allow} ondone={() => (pinning = null)} /></div>
                      {/if}
                      {@render errorLine(`device:${d.name}`, "col-span-2")}
                    </li>
                  {/each}
                  {#each strangers as m (m.deviceId)}
                    <li class="grid min-h-12 min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 px-2 py-2" data-device-pinned={m.deviceId}>
                      <span class="min-w-0 truncate pl-6 text-ink-2">{m.name}</span>
                      <TeammateActions member={m} onpin={(dir) => (pinning = { id: m.deviceId, allow: dir === "allow" })} />
                      {#if pinning?.id === m.deviceId}
                        <div class="col-span-2 pt-2"><PinConfirm member={m} allow={pinning.allow} ondone={() => (pinning = null)} /></div>
                      {/if}
                    </li>
                  {/each}
                </ul>
              {/if}
            </section>

            <TeamShares />
          </aside>
        </div>

        {#if hub.board && finishedCount}
          <section class="min-w-0" aria-labelledby="team-results">
            {@render sectionHead("team-results", "Results", null)}
            <!-- Failed and escalated are open by default: they are the
                 results a person may still have to act on. -->
            {#each [["failed", "Failed", sections.failed], ["escalated", "Escalated", sections.escalated]] as const as [key, title, rows] (key)}
              {#if rows.length}
                <div class="pt-3" data-results={key}>
                  <h3 class="label px-2 text-faint">{title} <span class="num ml-1">{rows.length}</span></h3>
                  {@render finished(rows)}
                </div>
              {/if}
            {/each}
            {#if sections.done.length}
              <Disclosure label="Done" hint={String(sections.done.length)} class="pt-3">
                {@render finished(sections.done)}
              </Disclosure>
            {/if}
          </section>
        {/if}
      </div>
    {/if}
  </div>
  </div>
</div>

{#if updating}
  <UpdateAllDialog where={updating.project ? projectName(updating.project) : groupName(updating.g)} advisories={updating.items.length}
    busy={hub.isBusy(`claim:group:${updating.g.key}`)} error={updateErr}
    onStart={(scope) => void startUpdate(scope)} onClose={() => (updating = null)} />
{/if}

<style>
  /* severity, id, package, where, age, action */
  .team-row {
    grid-template-columns: 5rem minmax(8rem, 0.8fr) minmax(0, 1.4fr) minmax(0, 0.9fr) 5rem auto;
  }
  @container (max-width: 860px) {
    .team-row { grid-template-columns: 5rem minmax(7rem, 0.8fr) minmax(0, 1.4fr) auto; }
    .team-row > :global(.team-place), .team-row > :global(.team-age) { display: none; }
  }
</style>
