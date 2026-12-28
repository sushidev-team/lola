<script lang="ts">
  import { work, projectNames } from "$lib/work.svelte";
  import { store } from "$lib/store.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import TicketRow from "./TicketRow.svelte";
  let { openSession }: { openSession: (id:string) => void } = $props();

  let limit = $state(100);
  let finished = $state(false);
  const matches = $derived.by(() => {
    const q = work.query.trim().toLowerCase();
    const ids = new Set<string>();
    for (const t of work.data.tickets) {
      if (!q || [t.title, t.id, projectNames(t.projects), t.labels.join(" "), t.state, t.link, work.data.managers.find(m => m.id === t.manager)?.name].join(" ").toLowerCase().includes(q)) ids.add(t.parent || t.id);
    }
    return work.roots.filter(t => ids.has(t.id) && (q || finished || !["done","cancelled"].includes(t.state)));
  });
</script>

<div class="min-h-0 overflow-y-auto">
  <div class="mx-auto max-w-[880px] p-4 @2xl:px-8">
    {#if work.page === "inbox"}
      {#if !work.count}
        <p class="flex items-center gap-2 p-3 text-ink-2"><Icon name="circle-check" class="text-good" /> Nothing needs your attention.</p>
      {/if}
      {#each work.questions as q (q.id)}
        {@const ticket = work.byID.get(q.ticket)}
        <Button block class="h-auto! gap-3! border-b border-edge py-3! text-left text-ink! whitespace-normal!" onclick={() => ticket ? work.open(ticket) : work.go("chat",q.manager)}>
          <Icon name="circle-alert" class={q.kind === "error" ? "text-bad" : "text-orange"} />
          <span class="min-w-0"><span class="block text-sm text-faint">{work.data.managers.find(m => m.id === q.manager)?.name} {q.ticket}</span>{q.text}</span>
        </Button>
      {/each}
      {#each work.waiting as item (item.id)}
        {@const s = store.sessionById(item.id)}
        <Button block class="h-auto! gap-3! border-b border-edge py-3! text-left text-ink!" onclick={() => openSession(item.id)}>
          <Icon name="square-terminal" class="text-orange" />
          <span class="min-w-0"><span class="block truncate">{s?.title || item.id}</span>
            <span class="block truncate text-sm text-faint">{s?.project ? store.displayNameFor(s.project) + " · " : ""}{item.kind === "blocked" ? "Waiting for your answer" : "Delivery needs attention"}</span>
          </span>
        </Button>
      {/each}
      {#each work.needs as t (t.id)}<TicketRow ticket={t} />{/each}
    {:else}
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <input type="search" class="min-w-0 flex-1 rounded-md border border-edge bg-panel px-3 py-1.5" placeholder="Search tickets, labels, projects…" aria-label="Search tickets" bind:value={work.query} />
        <Button selected={finished} onclick={() => finished = !finished}>Show closed</Button>
      </div>
      {#each matches.slice(0, limit) as t (t.id)}
        <div class="border-b border-edge py-1">
          <TicketRow ticket={t} />
          <div class="ml-4 border-l border-edge pl-2">
            {#each work.byParent.get(t.id) ?? [] as c (c.id)}<TicketRow ticket={c} />{/each}
          </div>
        </div>
      {:else}
        <p class="py-4 text-ink-2">{work.query ? "No matching tickets." : "No open tickets. Start with a brief or ask a manager for a plan."}</p>
      {/each}
      {#if matches.length > limit}
        <Button class="mt-3" onclick={() => limit += 100}>Show more ({matches.length - limit} remaining)</Button>
      {/if}
    {/if}
  </div>
</div>
