<script lang="ts">
  import { work, managerAllows } from "$lib/work.svelte";
  import { store } from "$lib/store.svelte";
  import { missingAccess, type WorkManager } from "$lib/work";
  import { reportsFor } from "./automations";
  import Disclosure from "../Disclosure.svelte";
  import { reviewWorkspace } from "$lib/reviewworkspace.svelte";
  import Button from "../Button.svelte";
  import Proposals from "./Proposals.svelte";
  import TicketRow from "./TicketRow.svelte";
  import { agoPhrase } from "$lib/time";

  let { manager, openSession }: { manager: WorkManager; openSession: (id:string) => void } = $props();
  const automated = $derived(manager.autoPlan || manager.ticketRules?.some(r=>r.enabled) || reportsFor(manager).some(a=>a.timing.trigger!=="manual" && !a.disabled && !a.pages && !missingAccess(manager.capabilities,a)));
  const tickets = $derived(work.data.tickets.filter(t => t.manager === manager.id));
  const pending = $derived(work.questions.filter(q => q.manager === manager.id));
  const sessions = $derived(store.rosterSessions.filter(s => {
    const p = store.projectByName(s.project);
    return p && managerAllows(manager, p);
  }));
  const decisions = $derived(work.data.events.filter(e => e.manager === manager.id && e.kind === "decision").slice(-5).reverse());
  const lanes = [
    { title:"Needs you", states:["blocked","failed","review"] },
    { title:"In progress", states:["running"] },
    { title:"Up next", states:["ready","draft"] },
  ];
</script>

<div class="min-h-0 overflow-y-auto p-4">
  <div class="mb-5 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-ink-2">
    <span class="select-text">{manager.id}</span>
    <span>{manager.paused ? "Paused" : automated ? "Automated" : "On demand"}</span>
    {#if manager.watch && !manager.paused}<span>Session alerts in chat</span>{/if}
    {#if manager.autoPlan}<span>Linear planning enabled</span>{/if}
    {#if manager.dailyRuns}<span title="Resets at midnight UTC">{manager.runDay === new Date().toISOString().slice(0,10) ? manager.runsUsed ?? 0 : 0} / {manager.dailyRuns} runs today</span>{/if}
    {#if manager.workerCap}<span>Worker limit · {manager.workerCap}</span>{/if}
  </div>
  <Proposals manager={manager.id}/>
  {#each pending as q (q.id)}
    {@const ticket = work.byID.get(q.ticket)}
    <Button block class="h-auto! py-2! text-left whitespace-normal! text-orange!" onclick={() => ticket ? work.open(ticket) : work.openConversation(manager.id,q.id)}>{q.text}</Button>
  {/each}
  <div class="grid grid-cols-1 gap-5 @3xl:grid-cols-3">
    {#each lanes as lane}
      {@const rows = tickets.filter(t => lane.states.includes(t.state) && (!work.byParent.has(t.id) || lane.title === "Needs you"))}
      <section class="min-w-0">
        <h2 class="mb-1 border-b border-edge pb-2 font-medium">{lane.title} <span class="num ml-1 text-faint">{rows.length}</span></h2>
        {#each rows as t (t.id)}
          {@const parent = work.byID.get(t.parent)}
          <TicketRow ticket={t} compact />
          {#if parent}
            <Button size="xs" class="ml-6 max-w-[85%]" onclick={() => work.open(parent)}><span class="truncate">Plan · {parent.title}</span></Button>
          {/if}
          {#each t.after as id}
            {@const dependency = work.byID.get(id)}
            {#if dependency && dependency.state !== "done"}
              <Button size="xs" class="ml-6 max-w-[85%]" onclick={() => work.open(dependency)}><span class="truncate">Waits for {id} · {dependency.title}</span></Button>
            {/if}
          {/each}
        {:else}
          <p class="py-2 text-sm text-faint">No tickets</p>
        {/each}
      </section>
    {/each}
  </div>
  {#if sessions.length}
    <h2 class="mt-6 border-b border-edge pb-2 font-medium">Project sessions</h2>
    {#each sessions as s (s.id)}
      {@const tasks = s.tasks?.filter(item => item.kind === "task") ?? []}
      {@const report = s.board?.blocked || s.board?.note || s.board?.current || s.headline || ""}
      <div class="border-b border-edge py-1">
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <Button block class="min-w-0 flex-1! text-ink!" onclick={() => openSession(s.id)}>
            <span class="truncate">{s.title || s.id}</span>
            <span class="ml-auto truncate text-sm text-ink-2">{[s.agentState,s.delivery,s.checks].filter(Boolean).join(" · ")}</span>
          </Button>
          {#if s.prNumber && !s.prStale}<Button size="xs" onclick={() => reviewWorkspace.open(s.id)}>Review</Button>{/if}
          {#if s.prUrl}<Button variant="accent" onclick={() => store.openURL(s.prUrl)}>PR #{s.prNumber}</Button>{/if}
          {#if !work.data.tickets.some(t => t.sessions.includes(s.id))}
            <Button size="xs" variant="secondary" onclick={() => work.create({manager:manager.id,projects:[s.project],title:s.title || s.id,link:"session:"+s.id})}>Follow-up</Button>
          {/if}
        </div>
        {#if report}
          {@const status = (s.board?.blocked ? "Blocked" : "Progress")+" · "+report}
          <div class="flex items-center gap-2 pb-2 pl-2 text-sm text-ink-2">
            <span class="min-w-0 flex-1 truncate" title={status}>{status}</span>
            <Button size="xs" onclick={() => work.create({manager:manager.id,projects:[s.project],title:report.slice(0,240),brief:report.slice(0,8000),link:"session:"+s.id})}>Draft from report</Button>
          </div>
        {/if}
        {#if tasks.length}
          <Disclosure class="text-sm" label="Worker tasks" hint={tasks.filter(v => v.state === "done").length + " of " + tasks.length + " complete"}>
            {#each tasks as task (task.id)}
              {@const requirements = s.tasks?.filter(v => v.parentId === task.id).map(v => v.text).join("\n") || ""}
              <div class="flex items-center gap-2 py-1 pl-3">
                <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">{task.text} · {task.state}</span>
                <Button size="xs" onclick={() => work.create({manager:manager.id,projects:[s.project],title:task.text.slice(0,240),brief:task.text.slice(0,8000),criteria:requirements.slice(0,4000),link:"session:"+s.id})}>Draft ticket</Button>
              </div>
            {/each}
          </Disclosure>
        {/if}
      </div>
    {/each}
  {/if}
  {#if decisions.length}
    <h2 class="mt-6 border-b border-edge pb-2 font-medium">Recent decisions</h2>
    {#each decisions as e (e.id)}
      <p class="py-2 text-ink-2 [overflow-wrap:anywhere]">{e.ticket} · {e.text} <span class="text-faint">{agoPhrase(e.at)}</span></p>
    {/each}
  {/if}
</div>
