<script lang="ts">
  import { openProject } from "$lib/workspacenav";
  import Icon from "$lib/components/Icon.svelte";
  import Button from "$lib/components/Button.svelte";
  import EmptyState from "$lib/components/EmptyState.svelte";
  import FilterField from "$lib/components/FilterField.svelte";
  import PickList from "$lib/components/PickList.svelte";
  import Skeleton from "$lib/components/Skeleton.svelte";
  import TimeAgo from "$lib/components/TimeAgo.svelte";
  import { waitingByProject } from "$lib/queue";
  import { factDetail, factRest, homeGroup, homeRows, projectFacts, shortPath } from "$lib/homerows";
  import { nav } from "$lib/nav.svelte";
  import { displayName } from "$lib/slug";
  import { store, type ProjectInfo } from "$lib/store.svelte";

  let filter = $state("");
  let list = $state<{ focusFirst: () => void }>();
  // ProjectInfo.needsYou is the daemon's wider attention set; the sidebar and ⌘J count the queue.
  const waiting = $derived(waitingByProject(store.rosterSessions));
  const rows = $derived(homeRows(store.projects.map((p) => ({ ...p, needsYou: waiting.get(p.name) ?? 0 })), filter));
  const COLS = "grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)_56px_72px_112px_76px] @max-3xl:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)_56px_76px] @max-xl:grid-cols-[minmax(0,1fr)_56px_76px]";

  // Nothing to filter once it is certain there are no projects. While they load the field stays, so it does not jump.
  const none = $derived(!store.projects.length && (store.hasCurrentSessionList || (store.connected && !store.alive)));
  const TONE = {
    need: { cls: "text-orange", icon: "circle-alert", mark: "" },
    bad: { cls: "text-bad", icon: "triangle-alert", mark: "" },
    failing: { cls: "text-ink-2", icon: "x", mark: "text-bad" },
  } as const;

  const open = (p: ProjectInfo) => openProject(p.name);
  const addProject = () => nav.openOverlay("project");
</script>

<div class="@container grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
  <div class={none ? "" : "flex items-center gap-3 px-4 py-3"}>
    {#if !none}<FilterField bind:value={filter} label="Filter projects" placeholder="Filter projects" ondown={() => list?.focusFirst()} onenter={() => rows[0] && open(rows[0])} onleave={() => nav.goCockpit()} />{/if}
    {#if store.connected && !store.alive && store.projects.length}
      <span role="status" class="ml-auto flex min-w-0 items-center gap-2 text-ink-2">
        <span class="text-bad"><Icon name="circle-alert" size={14} /></span><span class="truncate">The daemon is not running</span>
        <Button variant="primary" onclick={() => store.startDaemon()}>Start daemon</Button>
      </span>
    {:else if store.projects.length}
      <Button variant="secondary" class="ml-auto" onclick={addProject}><Icon name="plus" size={14} /> Add project</Button>
    {/if}
  </div>

  <div class="min-h-0 overflow-auto px-4 pb-6">
    {#if store.connected && !store.projects.length && !store.alive}
      <EmptyState tone="bad" icon="circle-alert" title="The daemon is not running" body="Your projects appear here once it answers.">
        <Button variant="primary" size="md" onclick={() => store.startDaemon()}>Start daemon</Button>
      </EmptyState>
    {:else if store.hasCurrentSessionList && !store.projects.length}
      <EmptyState icon="folder" title="No projects yet" body="Add a repository. Lola picks up its Linear issues and starts an agent for each one.">
        <Button variant="primary" size="md" onclick={addProject}><Icon name="plus" size={14} /> Add project</Button>
      </EmptyState>
    {:else if store.projects.length && !rows.length}
      <EmptyState icon="search" title={`No project matches “${filter.trim()}”`}>
        <Button variant="secondary" size="md" onclick={() => (filter = "")}>Clear filter</Button>
      </EmptyState>
    {:else}
      <PickList bind:this={list} items={rows} key={(p) => p.name} label="Projects" cols={COLS} tall group={homeGroup} loading={!store.projects.length} onpick={open}>
        {#snippet head()}
          <span role="columnheader">Project</span>
          <span role="columnheader" class="@max-xl:hidden">Attention</span>
          <span role="columnheader" class="text-right">Running</span>
          <span role="columnheader" class="text-right @max-3xl:hidden">Open PRs</span>
          <span role="columnheader" class="@max-3xl:hidden">Issue pickup</span>
          <span role="columnheader"><span class="sr-only">Actions</span></span>
        {/snippet}
        {#snippet ghost(i)}
          <span class="grid gap-1.5"><Skeleton width={["45%", "35%", "55%"][i % 3]} /><Skeleton width="70%" height="10px" /></span>
          <span class="@max-xl:hidden"><Skeleton width={i % 2 ? "0" : "50%"} /></span>
          <Skeleton width="16px" /><span class="@max-3xl:hidden"><Skeleton width="16px" /></span><span class="@max-3xl:hidden"><Skeleton width="60%" /></span>
        {/snippet}
        {#snippet row(p)}
          {@const facts = projectFacts(p)}
          {@const detail = factDetail(facts)}
          <span role="gridcell" class="grid min-w-0 gap-0.5">
            <span class="truncate font-medium">{displayName(p)}</span>
            <span class="truncate text-sm text-faint" title={p.path}>{p.path ? shortPath(p.path) : p.kind === "stack" ? "Stack of projects" : "No folder"}</span>
          </span>
          <span role="gridcell" class="grid min-w-0 gap-0.5 {facts.length ? '@max-xl:order-last @max-xl:col-span-full' : '@max-xl:hidden'}">
            {#if facts.length}
              {@const tone = TONE[facts[0].tone]}
              <span class="flex min-w-0 items-center gap-1.5 {tone.cls}">
                <Icon name={tone.icon} size={14} class={tone.mark} /><span class="truncate">{facts[0].text}</span>
              </span>
              {#if detail}<span class="line-clamp-2 pl-5 text-sm text-ink-2" title={detail}>{#each factRest(facts) as f, i (i)}{i ? ' · ' : ''}{#if f.failing}<Icon name="x" size={12} class="-mt-0.5 text-bad {i ? 'mr-1' : '-ml-[19px] mr-[7px]'}" />{/if}{f.text}{/each}</span>{/if}
            {/if}
          </span>
          <span role="gridcell" class="num text-right {p.liveCounted ? '' : 'text-faint'}">{store.alive ? p.liveCounted : "–"}</span>
          <span role="gridcell" class="num text-right @max-3xl:hidden {p.openPrs ? '' : 'text-faint'}">{p.openPrs}</span>
          <span role="gridcell" class="truncate text-sm text-ink-2 @max-3xl:hidden">
            {#if !p.pollCount}<span class="text-faint">Not set up</span>
            {:else if !p.pollsEnabled}<span class="text-faint">Paused</span>
            {:else if p.lastError}Failing
            {:else}On<TimeAgo at={p.lastRun} prefix=", " hint="Last looked for issues" class="text-faint" />{/if}
          </span>
          <span role="gridcell" class="flex items-center justify-end gap-0.5">
            <span class="flex opacity-0 transition-opacity duration-100 group-focus-within/row:opacity-100 group-hover/row:opacity-100">
              <Button icon size="xs" aria-label={`Show sessions of ${displayName(p)}`} title="Show sessions" onclick={() => nav.goCockpit(p.name)}><Icon name="list" size={14} /></Button>
              <Button icon size="xs" aria-label={`Edit ${displayName(p)}`} title="Edit project" onclick={() => nav.openOverlay("project", p.name)}><Icon name="settings" size={14} /></Button>
            </span>
            <span class="text-faint group-hover/row:text-ink"><Icon name="chevron-right" size={14} /></span>
          </span>
        {/snippet}
      </PickList>
    {/if}
  </div>
</div>
