<script lang="ts">
  import { work, projectNames } from "$lib/work.svelte";
  import { store } from "$lib/store.svelte";
  import Button from "../Button.svelte";
  import Select from "../Select.svelte";
  import Icon from "../Icon.svelte";
  import TicketRow from "./TicketRow.svelte";
  let { phone, openSession }: { phone: boolean; openSession: (id:string) => void } = $props();

  const inbox = $derived(work.page === "inbox");
  let limit = $state(100);
  let tab = $state<"Active"|"Closed"|"All">("Active");
  let owner = $state("");
  let sort = $state("priority");
  const groups = $derived({
    Active: work.roots.filter(t => !["done","cancelled"].includes(t.state)),
    Closed: work.roots.filter(t => ["done","cancelled"].includes(t.state)),
    All: work.roots,
  });
  const tabs = ["Active","Closed","All"] as const;
  const matches = $derived.by(() => {
    const q = work.query.trim().toLowerCase();
    const ids = new Set<string>();
    for (const t of work.data.tickets) {
      if (!q || [t.title, t.id, projectNames(t.projects), t.labels.join(" "), t.state, t.link, work.data.managers.find(m => m.id === t.manager)?.name].join(" ").toLowerCase().includes(q)) ids.add(t.parent || t.id);
    }
    const rows = groups[tab].filter(t => ids.has(t.id) && (!owner || t.manager === owner));
    if (sort === "created") rows.sort((a,b) => b.created.localeCompare(a.created));
    if (sort === "recent") rows.sort((a,b) => b.updated.localeCompare(a.updated));
    return rows;
  });
</script>

<div class="min-h-0 overflow-y-auto">
  <div class="p-4">
    {#if inbox ? !work.count : !work.roots.length}
      <section class="grid max-w-[54ch] justify-items-start gap-4 py-3">
        <Icon name={inbox ? "circle-check" : "list"} size={26} class={inbox ? "text-good" : "text-accent-ink"} />
        <div>
          <h2 class="mb-1 text-lg font-semibold">{inbox ? "You’re all caught up" : "No tickets yet"}</h2>
          <p class="text-prose text-ink-2 text-pretty">
            {#if inbox}
              Questions from managers, blocked sessions and tickets ready for review will appear here.
            {:else if phone}
              Create your first ticket in Work on your Mac.
            {:else if !work.data.managers.length}
              Set up a manager to plan the work, then describe your first task.
            {:else}
              Describe the task and choose a manager. You can review the plan before starting work.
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
      {#each work.questions as q (q.id)}
        {@const ticket = work.byID.get(q.ticket)}
        <Button block class="h-auto! gap-3! border-b border-edge py-3! text-left text-ink! whitespace-normal!" onclick={() => ticket ? work.open(ticket) : work.go("chat",q.manager)}>
          <Icon name="circle-alert" class={q.kind === "error" ? "text-bad" : "text-orange"} />
          <span class="min-w-0"><span class="block text-sm text-faint">{work.data.managers.find(m => m.id === q.manager)?.name} {q.ticket}</span>{q.text}</span>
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
      {#each work.inboxTickets as t (t.id)}<TicketRow ticket={t} />{/each}
    {:else}
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <div class="flex items-center gap-1 rounded-lg border border-edge bg-panel p-1">
          {#each tabs as item}
            <Button variant="bare" class={tab===item ? "" : "text-faint! hover:text-ink!"} selected={tab === item} aria-pressed={tab === item} onclick={() => tab=item}>{item} <span class="num text-sm">{groups[item].length}</span></Button>
          {/each}
        </div>
        <input type="search" class="min-w-0 flex-1 rounded-md border border-edge bg-panel px-3 py-1.5" placeholder="Search tickets, labels, projects…" aria-label="Search tickets" bind:value={work.query} />
      </div>
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <div class="w-44">
          <Select aria-label="Filter by manager" bind:value={owner}>
            <option value="">All managers</option>
            {#each work.data.managers as m}<option value={m.id}>{m.name}</option>{/each}
          </Select>
        </div>
        <div class="ml-auto w-40">
          <Select aria-label="Sort tickets" bind:value={sort}>
            <option value="priority">Priority first</option>
            <option value="recent">Recently updated</option>
            <option value="created">Newest first</option>
          </Select>
        </div>
      </div>
      {#each matches.slice(0, limit) as t (t.id)}
        <div class="border-b border-edge py-1">
          <TicketRow ticket={t} />
          <div class="ml-4 border-l border-edge pl-2">
            {#each work.byParent.get(t.id) ?? [] as c (c.id)}<TicketRow ticket={c} />{/each}
          </div>
        </div>
      {:else}
        <p class="py-4 text-ink-2">{work.query.trim() || owner ? "No matching tickets." : tab === "Closed" ? "No closed tickets." : "No open tickets."}</p>
      {/each}
      {#if matches.length > limit}
        <Button class="mt-3" onclick={() => limit += 100}>Show more ({matches.length - limit} remaining)</Button>
      {/if}
    {/if}
  </div>
</div>
