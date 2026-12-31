<script lang="ts">
  import { work, projectNames, phase } from "$lib/work.svelte";
  import { ticketFilters, ticketListing, ticketTabs } from "$lib/workTickets";
  import { store } from "$lib/store.svelte";
  import ManagerPortrait, { sharePortraits } from "./ManagerPortrait.svelte";
  import Button from "../Button.svelte";
  import Select from "../Select.svelte";
  import Icon from "../Icon.svelte";
  import Proposals from "./Proposals.svelte";
  import TicketList from "./TicketList.svelte";
  import TicketRow from "./TicketRow.svelte";
  let { phone, openSession }: { phone: boolean; openSession: (id:string) => void } = $props();

  const inbox = $derived(work.page === "inbox");
  const managers = $derived(new Map(work.data.managers.map(m => [m.id, m])));
  // The phone keeps its own read-only, flat list in priority order by default.
  const filters = $state({...ticketFilters(),sort:"priority"});
  const matches = $derived(ticketListing(work.roots,work.byParent,work.data.managers,work.query,filters,projectNames,phase).sequence);
  const groups = $derived({
    Active: work.roots.filter(t => !["done","cancelled"].includes(t.state)),
    Closed: work.roots.filter(t => ["done","cancelled"].includes(t.state)),
    All: work.roots,
  });
  sharePortraits();
</script>

{#if !phone && !inbox && (work.roots.length || work.ticketLayout==="kanban")}
  {#key work.ticketLayout}<TicketList/>{/key}
{:else}
  <div class="min-h-0 overflow-y-auto">
    <div class="p-4">
      {#if inbox ? !work.count : !work.roots.length}
        <section class="grid max-w-[54ch] justify-items-start gap-4 py-3">
          <Icon name={inbox ? "circle-check" : "list"} size={26} class={inbox ? "text-good" : "text-accent-ink"} />
          <div>
            <h2 class="mb-1 text-lg font-semibold">{inbox ? "You’re all caught up" : "No tickets yet"}</h2>
            <p class="text-prose text-ink-2 text-pretty">
              {#if inbox}
                Manager questions, blocked sessions{phone ? "" : ", proposed tasks"} and tickets ready for review will appear here.
              {:else if phone}
                Create your first ticket in Work on your Mac.
              {:else if !work.data.managers.length}
                Set up a manager to assign your first ticket.
              {:else}
                Describe the task and choose an assignee. You can review the plan before starting work.
              {/if}
            </p>
          </div>
          {#if inbox}
            <Button variant="secondary" onclick={() => work.go("tickets")}>View tickets<Icon name="chevron-right" size={14} /></Button>
          {:else if !phone}
            <Button variant="secondary" onclick={() => work.newTicket()}>
              <Icon name="plus" />Create your first ticket
            </Button>
          {/if}
        </section>
      {:else if inbox}
        {#if !phone}<Proposals/>{/if}
        {#each work.questions as q (q.id)}
          {@const ticket = work.byID.get(q.ticket)}
          {@const manager = managers.get(q.manager)}
          {@const tone = q.kind === "error" ? "text-bad" : "text-orange"}
          <Button block class="h-auto! gap-3! border-b border-edge py-3! text-left text-ink! whitespace-normal!" onclick={() => ticket ? work.open(ticket) : work.openConversation(q.manager, q.id)}>
            {#if phone}
              <Icon name="circle-alert" class={tone}/>
            {:else}
              <ManagerPortrait {manager} fallback="circle-alert" {tone}/>
            {/if}
            <span class="min-w-0 [overflow-wrap:anywhere]">
              <span class="block truncate text-sm text-faint">{manager?.name || "Former manager"} {q.ticket} · <span class={tone}>{q.kind === "error" ? "Error" : "Question"}</span></span>
              {q.text}
            </span>
          </Button>
        {/each}
        {#each work.inboxWaiting as item (item.id)}
          {@const s = store.sessionById(item.id)}
          <Button block class="h-auto! gap-3! border-b border-edge py-3! text-left text-ink!" onclick={() => openSession(item.id)}>
            <Icon name="square-terminal" class="text-orange" />
            <span class="min-w-0"><span class="block truncate">{s?.title || item.id}</span>
              <span class="block truncate text-sm text-faint">{s?.project ? store.displayNameFor(s.project) + " · " : ""}{item.kind === "blocked" ? "Waiting for your answer" : "Delivery needs attention"}</span>
            </span>
          </Button>
        {/each}
        {#if phone}
          {#each work.inboxTickets as t (t.id)}<TicketRow ticket={t}/>{/each}
        {:else if work.inboxTickets.length}
          <TicketList inbox/>
        {/if}
      {:else}
        <div class="mb-3 flex flex-wrap items-center gap-2">
          <div class="flex items-center gap-1 rounded-lg border border-edge bg-panel p-1">
            {#each ticketTabs as item}
              <Button variant="bare" class={filters.tab===item ? "" : "text-faint! hover:text-ink!"} selected={filters.tab === item} aria-pressed={filters.tab === item} onclick={() => filters.tab=item}>{item} <span class="num text-sm">{groups[item].length}</span></Button>
            {/each}
          </div>
          <input type="search" class="min-w-0 flex-1 rounded-md border border-edge bg-panel px-3 py-1.5" placeholder="Search tickets, labels, projects…" aria-label="Search tickets" bind:value={work.query} />
        </div>
        <div class="mb-3 flex flex-wrap items-center gap-2">
          <div class="w-44">
            <Select aria-label="Filter by assignee" bind:value={filters.owner}>
              <option value="">All assignees</option>
              {#each work.data.managers as m}<option value={m.id}>{m.name}</option>{/each}
            </Select>
          </div>
          <div class="ml-auto w-40">
            <Select aria-label="Sort tickets" bind:value={filters.sort}>
              <option value="priority">Priority first</option>
              <option value="recent">Recently updated</option>
              <option value="created">Newest first</option>
            </Select>
          </div>
        </div>
        {#each matches.slice(0, filters.limit) as t (t.id)}
          <div class="border-b border-edge py-1">
            <TicketRow ticket={t} />
            <div class="ml-4 border-l border-edge pl-2">
              {#each work.byParent.get(t.id) ?? [] as c (c.id)}<TicketRow ticket={c} />{/each}
            </div>
          </div>
        {:else}
          <p class="py-4 text-ink-2">{work.query.trim() || filters.owner ? "No matching tickets." : filters.tab === "Closed" ? "No closed tickets." : "No open tickets."}</p>
        {/each}
        {#if matches.length > filters.limit}
          <Button class="mt-3" onclick={() => filters.limit += 100}>Show more ({matches.length - filters.limit} remaining)</Button>
        {/if}
      {/if}
    </div>
  </div>
{/if}
