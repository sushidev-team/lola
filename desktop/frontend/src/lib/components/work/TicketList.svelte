<script lang="ts">
  import { onMount, tick } from "svelte";
  import { store } from "$lib/store.svelte";
  import { exactTime, fluidAgo } from "$lib/time";
  import { work } from "$lib/work.svelte";
  import type { WorkTicket } from "$lib/work";
  import { ticketTabs } from "$lib/workTickets";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import TicketBoard from "./TicketBoard.svelte";
  import TicketCell from "./TicketCell.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import { ticketActions, ticketTransitions } from "./ticketDetail";

  let {inbox=false}: {inbox?:boolean} = $props();
  const uid = $props.id();
  const dispatch = ticketActions();
  let pane = $state<HTMLDivElement>();
  let board = $state<TicketBoard>();
  const kanban = $derived(!inbox && work.ticketLayout==="kanban");
  const arrows = $derived(board && (board.edges.before || board.edges.after));
  let now = $state(Date.now());
  let width = $state(0);
  const chips = $derived((inbox || work.filters.sort!=="status") && width>=850);
  const managers = $derived(new Map(work.data.managers.map(m => [m.id,m])));
  const waiting = $derived(new Set(work.waiting.map(w => w.id)));
  const filtered = $derived(!!(work.query.trim() || work.filters.owner || work.filters.project));
  // Retain a selected project even if the last matching ticket disappears.
  const projects = $derived.by(() => {
    const ids = new Set(work.data.tickets.flatMap(t => t.projects));
    if (work.filters.project) ids.add(work.filters.project);
    return [...ids].map(id => ({id, name:store.displayNameFor(id)})).sort((a,b) => a.name.localeCompare(b.name));
  });

  function remember() {
    if (pane) work.scroll.set("tickets",pane.scrollTop);
  }
  function restart() {
    work.filters.limit = 100;
    work.listFocus = "";
    work.filters.columns = {};
    for (const key of work.scroll.keys()) if (key==="tickets" || key.startsWith("kanban:")) work.scroll.delete(key);
    if (pane) pane.scrollTop = 0;
    board?.resetScroll();
  }
  function toggle(state:WorkTicket["state"]) {
    const groups = work.filters.collapsed;
    work.filters.collapsed = groups.includes(state) ? groups.filter(s => s!==state) : [...groups,state];
  }

  onMount(() => {
    if (kanban) return;
    const timer = setInterval(() => now=Date.now(),60000);
    if (inbox) return () => clearInterval(timer);
    // The detail view can step to a different ticket while this list is
    // unmounted. Restore the old position, moving only enough to show that row.
    const target = work.listFocus;
    work.listFocus = "";
    if (target) {
      const row = work.byID.get(target);
      const index = work.listing.sequence.findIndex(t => t.id===(row?.parent || target));
      work.filters.limit = Math.max(work.filters.limit,index+1);
    }
    void tick().then(() => {
      if (!pane?.isConnected) return;
      pane.scrollTop = work.scroll.get("tickets") ?? 0;
      const button = target && document.getElementById(uid+"-"+target);
      if (button) {
        button.focus({preventScroll:true});
        button.scrollIntoView?.({block:"nearest"});
      }
    });
    return () => clearInterval(timer);
  });
</script>

{#snippet row(ticket:WorkTicket)}
  {@const manager = managers.get(ticket.manager)}
  {@const needsInput = ticket.sessions.some(id => waiting.has(id))}
  {@const created = !inbox && work.filters.sort==="created"}
  {@const date = created ? ticket.created : ticket.updated}
  {@const note = ticket.reason || (ticket.after.length ? "After "+ticket.after.join(", ") : "")}
  {@const canStart = !inbox && manager && ticket.state==="draft" && !work.ticketEdits[ticket.id] &&
    ticketTransitions(ticket).some(item=>item.run==="start" && !item.disabled)}
  <div class="row-grid border-b border-edge/60" class:chips class:launchable={canStart}
    data-ticket-id={ticket.id} role="group" aria-labelledby={uid+"-"+ticket.id}>
    {#if canStart}
      <Button variant="primary" size="xs" class="quick-start gap-1! px-1.5!" aria-label={"Start "+ticket.id}
        aria-haspopup="dialog" disabled={!!work.saving || !!work.readError} onclick={()=>dispatch(ticket,"start")}>
        <Icon name="play" size={12}/>Start
      </Button>
    {/if}
    <span class="priority"><TicketCell {ticket} field="priority"/></span>
    <span class="status"><TicketCell {ticket} field="status" waiting={needsInput} chip={chips}/></span>
    <Button block variant="bare" class="ticket-title min-w-0 text-ink!"
      id={uid+"-"+ticket.id} onclick={()=>{remember();work.open(ticket);}}>
      <span class="identifier num truncate text-sm text-faint" title={ticket.id}>{ticket.id}</span>
      {#if ticket.parent}
        <span class="branch" aria-hidden="true"></span>
        <span class="sr-only">Subtask of {ticket.parent}</span>
      {/if}
      <span class="truncate {ticket.parent ? 'text-ink-2' : 'font-medium'}" title={ticket.title}>{ticket.title}</span>
      {#if work.ticketEdits[ticket.id]}<span class="shrink-0 text-sm text-orange">Unsaved</span>
      {:else if needsInput && !chips}<span class="annotation shrink-0 text-sm text-orange">Needs you</span>
      {:else if note}<span class="annotation max-w-[32%] truncate text-sm text-faint" title={note}>{note}</span>{/if}
    </Button>
    <span class="labels" class:reveal={!ticket.labels.length}><TicketCell {ticket} field="labels"/></span>
    <span class="project text-sm text-ink-2"><TicketCell {ticket} field="project"/></span>
    <span class="agent reveal"><TicketCell {ticket} field="agent"/></span>
    <span class="owner text-sm text-ink-2"><TicketCell {ticket} field="assignee" {manager}/></span>
    <time datetime={date} title={date ? (created ? "Created " : "Updated ")+exactTime(date) : undefined}
      class="date num truncate text-right text-sm text-faint">{fluidAgo(date,now).text}</time>
  </div>
{/snippet}

{#if inbox}
  <div class="inbox-tickets" bind:clientWidth={width}>
    {#each work.inboxTickets as ticket (ticket.id)}{@render row(ticket)}{/each}
  </div>
{:else}
  <div class="tickets" bind:clientWidth={width}>
    <div class="toolbar" class:arrows>
      <div role="group" aria-label="Ticket status" class="seg">
        {#each ticketTabs as tab}
          <Button size="xs" selected={work.filters.tab===tab} aria-pressed={work.filters.tab===tab}
            onclick={() => {work.filters.tab=tab;restart();}}>
            {tab} <span class="num">{work.listing.tabs[tab].length}</span>
          </Button>
        {/each}
      </div>
      <div class="flex min-w-0 items-center gap-2 rounded-md border border-edge bg-panel px-2.5 focus-within:border-accent">
        <Icon name="search" class="text-faint" size={14}/>
        <input type="search" class="h-7 min-w-0 flex-1 bg-transparent" placeholder="Search tickets…" aria-label="Search tickets"
          bind:value={work.query} oninput={restart}/>
      </div>
      <div class="filters">
        <Select aria-label="Filter by assignee" class={work.filters.owner ? "filtered" : ""} bind:value={work.filters.owner} onchange={restart}>
          <option value="">All assignees</option>
          {#if work.filters.owner && !managers.has(work.filters.owner)}<option value={work.filters.owner}>Former assignee</option>{/if}
          {#each work.data.managers as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
        </Select>
        <Select aria-label="Filter by project" class={work.filters.project ? "filtered" : ""} bind:value={work.filters.project} onchange={restart}>
          <option value="">All projects</option>
          {#each projects as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
        </Select>
        <Select aria-label="Sort tickets" bind:value={() => kanban && work.filters.sort==="status" ? "priority" : work.filters.sort, value => work.filters.sort=value} onchange={restart}>
          {#if !kanban}<option value="status">By status</option>{/if}
          <option value="priority">Priority first</option>
          <option value="recent">Recently updated</option>
          <option value="created">Newest first</option>
        </Select>
        {#if board && arrows}
          <div class="flex items-center border-l border-edge pl-1" role="group" aria-label="Scroll columns">
            <Button icon disabled={!board.edges.before} aria-label="Previous column" onclick={()=>board?.scrollColumn(-1)}><Icon name="chevron-left"/></Button>
            <Button icon disabled={!board.edges.after} aria-label="Next column" onclick={()=>board?.scrollColumn(1)}><Icon name="chevron-right"/></Button>
          </div>
        {/if}
      </div>
    </div>

    {#if kanban && (work.listing.total || !filtered)}
      <TicketBoard bind:this={board} {managers} {waiting}/>
    {:else}
      <div class="min-h-0 overflow-y-auto" bind:this={pane} onscroll={remember} data-ticket-list>
        {#if !work.listing.total}
          <div class="flex items-center gap-3 px-5 py-5">
            <p role="status" class="text-ink-2">{filtered ? "No matching tickets." : work.filters.tab==="Closed" ? "No closed tickets." : "No open tickets."}</p>
            {#if filtered}
              <Button variant="accent" onclick={() => {work.query = work.filters.owner = work.filters.project = "";restart();}}>Clear filters</Button>
            {/if}
          </div>
        {:else}
          {#each work.listing.sections as section (section.state ?? "all")}
            {@const state = section.state}
            {#if state && (section.collapsed || section.visible.length)}
              <h2 class="group-label">
                <Button block variant="bare" class="h-8! gap-2! rounded-none! px-4! enabled:hover:bg-sel"
                  aria-expanded={!section.collapsed} onclick={() => toggle(state)}>
                  <Icon name={section.collapsed ? "chevron-right" : "chevron-down"} size={13} class="text-faint"/>
                  <TicketStatus {state}/>
                  <span class="num text-sm text-faint">{section.count}</span>
                </Button>
              </h2>
            {/if}
            {#each section.visible as ticket (ticket.id)}
              {@render row(ticket)}
              {#each work.byParent.get(ticket.id) ?? [] as child (child.id)}
                {@render row(child)}
              {/each}
            {/each}
          {/each}
          {#if work.listing.more}
            <Button class="m-3" onclick={() => work.filters.limit+=100}>Show more ({work.listing.more} remaining)</Button>
          {/if}
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .inbox-tickets { container-type:inline-size; margin-inline:-16px; }
  .tickets { display:grid; grid-template-rows:auto minmax(0,1fr); min-width:0; min-height:0; container-type:inline-size; }
  .toolbar { display:grid; grid-template-columns:max-content minmax(0,1fr) clamp(390px,46%,450px); align-items:center; gap:12px; padding:10px 16px; border-bottom:1px solid var(--color-edge); }
  .toolbar.arrows { grid-template-columns:max-content minmax(0,1fr) clamp(454px,52%,514px); }
  .toolbar.arrows .filters { grid-template-columns:repeat(2,minmax(0,1fr)) minmax(0,1.08fr) auto; }
  .toolbar .seg { background:var(--color-panel); }
  .toolbar .seg :global(button) { height:26px; padding-inline:9px; }
  .filters { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)) minmax(0,1.08fr); gap:4px; }
  .filters :global(select.lola-field) { min-height:30px; padding:5px 25px 5px 8px; border-color:transparent; background:transparent; font-size:12px; color:var(--color-ink-2); text-overflow:ellipsis; }
  .filters :global(.filtered select) { color:var(--color-accent-ink); background:var(--color-accent-fill); }
  .filters :global(select.lola-field:enabled:hover) { background:var(--color-sel); color:var(--color-ink); }
  .filters :global(select.lola-field:focus-visible) { border-color:var(--color-accent); }
  .group-label { background:color-mix(in srgb,var(--color-panel) 80%,var(--color-canvas)); border-bottom:1px solid var(--color-edge); }
  .row-grid {
    --key-width:clamp(58px,6cqw,76px);
    position:relative; display:grid; width:100%; min-width:0; align-items:center; gap:6px; padding:4px 12px; min-height:40px;
    grid-template-columns:var(--key-width) 26px 26px minmax(0,1fr) max-content 14% 26px 15% 74px;
    grid-template-areas:"key priority status main labels project agent owner date";
  }
  .row-grid.chips { grid-template-columns:var(--key-width) 26px 110px minmax(0,1fr) max-content 14% 26px 15% 74px; }
  .row-grid:is(:hover,:focus-within) { background:color-mix(in srgb,var(--color-sel) 50%,transparent); }
  @media (hover:hover) and (pointer:fine) {
    .row-grid:not(:hover,:focus-within) .reveal:not(:has(:global([aria-expanded="true"]))) { opacity:0; }
  }
  .row-grid :global(.ticket-title) { grid-area:main; position:static; min-height:30px; padding-inline:4px; outline-offset:-2px; }
  .row-grid > span { display:flex; align-items:center; min-width:0; }
  .priority { grid-area:priority; }
  .status { grid-area:status; }
  /* The ID stays part of the title's open action. Start is a separate tab
     stop in the same fixed column, so the other fields never move. */
  .identifier {
    position:absolute; left:16px; top:50%; transform:translateY(-50%);
    width:calc(var(--key-width) - 4px); text-align:left;
  }
  .row-grid :global(.quick-start) {
    grid-area:key; justify-self:start; opacity:0; pointer-events:none; transition-property:background-color;
  }
  .launchable:is(:hover,:has(:global(.quick-start:focus-visible))) :global(.quick-start) { opacity:1; pointer-events:auto; }
  .launchable:is(:hover,:has(:global(.quick-start:focus-visible))) .identifier { opacity:0; pointer-events:none; }
  .labels { grid-area:labels; max-width:clamp(80px,13cqw,136px); }
  .project { grid-area:project; }
  .agent { grid-area:agent; }
  .owner { grid-area:owner; }
  .date { grid-area:date; }
  .branch { flex:none; width:12px; height:10px; margin:-5px 0 0 1px; border:solid var(--color-faint); border-width:0 0 1px 1px; border-bottom-left-radius:4px; }
  @container (max-width:1060px) {
    .row-grid.chips .annotation { display:none; }
  }
  @container (max-width:900px) {
    .toolbar.arrows { grid-template-columns:max-content minmax(0,1fr); gap:6px 12px; }
    .toolbar.arrows .filters { grid-column:1/-1; width:100%; }
  }
  @container (max-width:820px) {
    .toolbar { grid-template-columns:max-content minmax(0,1fr); gap:6px 12px; }
    .filters { grid-column:1/-1; width:min(100%,450px); }
    .annotation { display:none; }
  }
  @container (max-width:740px) {
    .row-grid {
      grid-template-columns:var(--key-width) 26px 26px max-content minmax(0,1fr) 26px 28%;
      grid-template-areas:"key priority status main main main date" "key priority status labels project agent owner";
      row-gap:0;
    }
    .labels { max-width:min(23cqw,110px); }
    .owner { justify-content:flex-end; }
  }
  @container (max-width:520px) {
    .toolbar, .toolbar.arrows { grid-template-columns:minmax(0,1fr); padding:8px 12px; }
    .toolbar .seg { width:100%; }
    .toolbar .seg :global(button) { flex:1 1 0; min-width:0; padding-inline:4px; }
    .row-grid {
      grid-template-columns:var(--key-width) 26px 26px max-content minmax(0,1fr) 26px 66px;
    }
    .owner :global(.owner-name) { position:absolute; width:1px; height:1px; overflow:hidden; }
  }
</style>
