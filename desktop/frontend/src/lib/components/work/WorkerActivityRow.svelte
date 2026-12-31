<script lang="ts">
  import { store } from "$lib/store.svelte";
  import { work } from "$lib/work.svelte";
  import { agentName } from "$lib/homerows";
  import { agoPhrase, exactTime } from "$lib/time";
  import { attention, deliveryChipWord, deliveryText } from "$lib/theme";
  import { workerDeliveryLabel, workerLabel, workerState, type WorkerActivity } from "./workerActivity";
  import TicketSessionTools from "./TicketSessionTools.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import Chevron from "../Chevron.svelte";

  let { worker, openSession }: {worker:WorkerActivity;openSession:(id:string)=>void}=$props();
  const first=$derived(worker.steps[0].event);
  const ticket=$derived(worker.ticket);
  const session=$derived(worker.session ? store.sessionById(worker.session) : undefined);
  const name=$derived(agentName(session?.agent || "") || worker.agent || agentName(ticket.agent || "") || "Worker");
  const branch=$derived(session?.branch || worker.branch);
  // The daemon records transitions that need attention, not every refresh.
  // Its current reason belongs only to the most recent attempt.
  const observed=$derived(ticket.sessions.at(-1)===worker.session ? workerState(ticket.reason || "") : null);
  const agentState=$derived(session?.agentState || observed?.agent || worker.state || "");
  const delivery=$derived(session?.delivery ?? observed?.delivery ?? worker.delivery ?? "");
  const pr=$derived(deliveryChipWord(delivery));
  const pending=$derived(!worker.session);
  const approved=$derived(pending && ticket.state!=="ready");
  const needsYou=$derived(!pending && (work.waiting.some(w=>w.id===worker.session) || attention(agentState,delivery)));
  const label=$derived(worker.failure ? "Needs review" : approved ? "Approved" : pending ? "Queued" : workerLabel(agentState));
  const automatic=$derived(first.run==="Ticket rule · "+ticket.id && first.outcome==="Queued");
  const requested=$derived(workerDeliveryLabel(worker));
  const tone=$derived(worker.failure ? "text-bad" : needsYou ? "text-orange" :
    pending || agentState==="idle" || agentState==="dead" || agentState==="exited" ? "text-faint" : "text-accent-ink");
  let expanded=$state(false);
</script>

<section tabindex="-1" data-event={first.id} aria-label={"Worker activity for "+ticket.id}
  class="my-3 min-w-0 rounded-lg border border-edge/75 bg-panel px-3 py-2.5 focus-visible:outline-2 focus-visible:outline-accent">
  {#if ticket.id!==work.ticketID}
    <Button block variant="bare" class="mb-2 h-auto! gap-2! px-0! py-0.5! text-left text-ink-2! enabled:hover:text-accent-ink!" onclick={()=>work.open(ticket)}>
      <span class="shrink-0 font-mono text-sm">{ticket.id}</span>
      <span class="min-w-0 flex-1 truncate">{ticket.title}</span><Icon name="chevron-right" size={13}/>
    </Button>
  {/if}
  <div class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
    <div class="min-w-0 flex-1 basis-56">
      <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
        <Icon name={worker.failure ? "triangle-alert" : pending ? "clock" : "square-terminal"} size={16} class={tone}/>
        <span class="font-medium">{approved ? "Start" : name}{worker.retry ? " · Retry" : ""}</span>
        <span class={"rounded px-1.5 py-0.5 text-sm font-medium "+tone+(worker.failure || needsYou ? " bg-orange/10" : pending || agentState==="starting" || agentState==="working" ? " bg-accent/10" : " bg-sel")}>{label}</span>
        {#if automatic}<span class="text-sm text-ink-2">Ticket rule</span>{/if}
        {#if pr}<span class={"text-sm "+deliveryText(delivery)}>{pr}</span>
        {:else if requested && !worker.failure}<span class="text-sm text-ink-2">{requested}</span>{/if}
        <time class="text-sm text-faint" datetime={first.at} title={exactTime(first.at)}>{agoPhrase(first.at)}</time>
      </div>
      {#if branch}
        <span class="mt-1 flex min-w-0 items-center gap-1.5 text-sm text-ink-2">
          <Icon name="git-branch" size={13} class="text-faint"/><span class="select-text font-mono">{branch}</span>
        </span>
      {/if}
    </div>
    <div class="ml-auto flex flex-wrap items-center gap-1">
      {#if session?.prUrl}
        <Button size="sm" variant="accent" onclick={()=>session?.prUrl && store.openURL(session.prUrl)}>PR #{session.prNumber}</Button>
      {/if}
      {#if worker.session && (!worker.failure || session)}
        <Button size="sm" variant="secondary" onclick={()=>openSession(worker.session)}>Open session<Icon name="arrow-up-right" size={14}/></Button>
      {/if}
      <Button size="sm" icon aria-label={"Session history for "+ticket.id} aria-expanded={expanded} onclick={()=>expanded=!expanded}>
        <Chevron open={expanded}/>
      </Button>
    </div>
  </div>
  {#if worker.failure}<p class="mt-2 text-sm text-orange">{worker.failure}</p>{/if}
  {#if expanded}
    <div class="mt-2.5 grid gap-2 border-t border-edge pt-2.5">
      <ol class="grid gap-1.5 text-sm text-ink-2">
        {#each worker.steps as step (step.event.id)}
          <li class="flex min-w-0 items-baseline gap-3">
            <time class="num shrink-0 text-faint" datetime={step.event.at} title={exactTime(step.event.at)}>{new Date(step.event.at).toLocaleTimeString()}</time>
            <span class:text-orange={step.failed}>{step.label}</span>
          </li>
        {/each}
      </ol>
      {#if session && ticket.id===work.ticketID}
        <TicketSessionTools {session}/>
      {:else if worker.failure && !session}
        <span class="select-text font-mono text-sm text-faint">{worker.session}</span>
      {/if}
    </div>
  {/if}
</section>
