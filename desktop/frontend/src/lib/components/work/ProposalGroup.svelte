<script lang="ts">
  import { confirm } from "$lib/confirm.svelte";
  import TicketActionDialogs from "./TicketActionDialogs.svelte";
  import TicketLaunchHeader from "./TicketLaunchHeader.svelte";
  import { projectNames, work } from "$lib/work.svelte";
  import { agoPhrase, exactTime } from "$lib/time";
  import Button from "../Button.svelte";
  import type { WorkManager } from "$lib/work";
  import ManagerPortrait from "./ManagerPortrait.svelte";
  import { outcome } from "./workMessages";
  import LinearMark from "../LinearMark.svelte";
  import Icon from "../Icon.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import { configuredRules } from "./ticketRules";
  import ProposalRow from "./ProposalRow.svelte";

  // Keep the original event targets, including after a task is resolved.
  // This also keeps links from the activity strip and notifications usable.
  let { items, conversation=false, author, source, portrait }: {
    author?: WorkManager;
    source?: string;
    portrait?: boolean;
    items: {id:number; title:string; at:string}[];
    conversation?: boolean;
  } = $props();

  let single=$state<TicketActionDialogs>();
  let launchOwner=$state.raw<WorkManager>();
  let sharedWorker=$state("");
  const active = $derived(items.flatMap(item=>work.proposalsByID.get(item.id) ?? []));
  const pending = $derived(active.filter(p=>!p.publishing));
  const project = $derived(active.length && active.every(p=>p.project===active[0].project) ? active[0].project : "");
  const lastDecision = $derived(items.map(item=>work.decisions.get(item.id)).filter(d=>!!d).sort((a,b)=>b.id-a.id)[0]);
  const complete = $derived(!active.length && !!lastDecision);
  const created = $derived(complete && items.every(item=>work.decisions.get(item.id)?.ticket));
  const when = $derived(complete ? lastDecision.at : items[0].at);
  const heading = $derived(created ? (items.length===1 ? "1 ticket added" : items.length+" tickets added")
    : complete ? "Tasks reviewed" : "Proposed tasks");
  const toStart = $derived(items.flatMap(item=>{
    const decision=work.decisions.get(item.id);
    const t=decision && work.byID.get(decision.ticket);
    if (!t || work.ticketEdits[t.id] || t.manager!==decision?.manager || t.state!=="draft" || t.parent || t.link ||
      t.sessions.length || work.byParent.has(t.id) || !t.brief?.trim() || !t.criteria?.trim() || t.projects.length!==1) return [];
    return [t];
  }));
  const launch = $derived(complete && toStart.length>0 && toStart.length<=4 &&
    toStart.every(t=>t.manager===toStart[0].manager) && work.data.managers.some(m=>m.id===toStart[0].manager && !m.paused));
  const drafts = $derived(pending.filter(p=>work.proposalStatus(p).quick));
  const batch = $derived(drafts.length>=2 && drafts.length<=4 && drafts[0].replyId &&
    drafts.every(p=>p.replyId===drafts[0].replyId && p.manager===drafts[0].manager));
  const autoStart = $derived(drafts.some(p=>configuredRules(work.proposalStatus(p).manager,{projects:[p.project],labels:[],agent:""}).length>0));
  const adding = $derived(work.saving==="acceptProposals" && work.savingProposal===drafts[0]?.id);
</script>

{#snippet launchHeader()}
  <TicketLaunchHeader title={confirm.request?.title ?? ""} manager={launchOwner}/>
{/snippet}
{#snippet launchCount()}
  {@const options=confirm.request?.choices?.items ?? []}
  {@const count=options.filter(o=>o.checked).length}
  <div class="flex flex-wrap items-center justify-between gap-2 text-sm text-ink-2">
    {#if sharedWorker}<span class="flex items-center gap-1.5"><Icon name="cpu" size={14}/>{sharedWorker}</span>{/if}
    <span class="num">{count} of {options.length} selected{!sharedWorker ? " · One session per ticket" : ""}</span>
  </div>
{/snippet}

<section aria-label={author ? "Suggestions from "+author.name : "Proposed tasks"} class="my-4 min-w-0 overflow-hidden rounded-xl border border-edge bg-panel">
  <div class="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2.5">
    {#if portrait && author}
      <ManagerPortrait manager={author} size={34}/>
    {:else if complete}
      <Icon name="list-checks" size={17} class="text-good"/>
    {:else}
      <Icon name="list-checks" size={16} class="text-accent-ink"/>
    {/if}
    <div class="min-w-0 flex-1 basis-44">
      <div class={complete ? "flex flex-wrap items-baseline gap-2" : ""}>
        <h3 class="font-semibold" aria-live="polite">{author ? [author.name,source!==author.name && source].filter(Boolean).join(" · ") : heading}</h3>
        {#if complete}
          <time class="shrink-0 text-sm text-faint" datetime={when} title={exactTime(when)}>{agoPhrase(when)}</time>
        {/if}
      </div>
      {#if !complete}
      <div class="flex flex-wrap items-center gap-x-2 text-sm text-ink-2">
        {#if pending.length}<span class="num">{pending.length} to review</span>{/if}
        {#if project}
          {#if pending.length}<span aria-hidden="true">·</span>{/if}
          <span class="min-w-0 truncate">{projectNames([project])}</span>
        {/if}
        {#if (conversation || author) && when}
          {#if project || pending.length}<span aria-hidden="true">·</span>{/if}
          <time class="text-faint" datetime={when} title={exactTime(when)}>{agoPhrase(when)}</time>
        {/if}
      </div>
      {/if}
    </div>
    {#if batch}
      <Button class="ml-auto" variant="primary" disabled={!!work.saving || !!work.readError} loading={adding}
        title={"Add "+drafts.length+" tickets to To do"} onclick={()=>work.addDrafts(drafts)}>
        <Icon name="plus" size={15}/>
        {drafts.length===pending.length ? "Add all to Lola ("+drafts.length+")" : "Add "+drafts.length+" to Lola"}
      </Button>
    {:else if launch}
      {#if toStart.length===1}<TicketActionDialogs bind:this={single}/>{/if}
      <Button class="ml-auto" variant="primary" disabled={!!work.saving || !!work.readError}
        loading={work.saving==="startTickets"} onclick={()=>{
          if (toStart.length===1) return single?.run(toStart[0],"start");
          work.startTickets(toStart,shared=>{
            launchOwner=work.data.managers.find(m=>m.id===toStart[0].manager);
            sharedWorker=shared;
            return {header:launchHeader,content:launchCount,width:"540px"};
          });
        }}>
        <Icon name="play" size={14}/>
        {toStart.length===1 ? "Start work" : (toStart.length===items.length ? "Start all" : "Start remaining")+" ("+toStart.length+")"}
      </Button>
    {/if}
  </div>
  {#if autoStart}
    <p class="px-3 pb-2.5 text-sm text-orange">A ticket rule can start local work automatically when you add these tasks to Lola.</p>
  {/if}
  <ul class="mx-3">
    {#each items as item (item.id)}
      {@const proposal=work.proposalsByID.get(item.id)}
      {@const decision=work.decisions.get(item.id)}
      {@const ticket=decision?.ticket && work.byID.get(decision.ticket)}
      {@const result=outcome(item.title,decision)}
      <li data-event={conversation ? item.id : undefined} tabindex="-1" class="min-w-0 border-t border-edge focus-visible:outline-2 focus-visible:outline-accent {ticket ? 'py-1' : 'py-2.5'}">
        {#if proposal && !proposal.publishing}
          <ProposalRow {proposal} showProject={!project} showEvidence={!!author}/>
        {:else if ticket}
          <Button block class="h-auto! gap-2.5! px-1.5! py-2! text-left font-normal! whitespace-normal! text-ink! enabled:hover:bg-sel!"
            onclick={()=>work.open(ticket)}>
            <TicketStatus state={ticket.state} iconOnly/>
            <span class="min-w-0 flex-1">{ticket.title}{#if work.ticketEdits[ticket.id]} <span class="text-sm text-orange">Unsaved</span>{/if}</span>
            <span class="inline-flex shrink-0 items-center gap-1 text-sm text-info">Open {ticket.id}<Icon name="chevron-right" size={13}/></span>
          </Button>
        {:else}
          <div class="flex flex-wrap items-center gap-2 pl-1.5 text-ink-2" title={decision ? decision.text+" · "+exactTime(decision.at) : undefined}>
            {#if proposal?.publishing}
              <Icon name="loader-circle" class="animate-loading-ring" size={14}/>
            {:else}
              <Icon name={result==="dismissed" ? "circle-minus" : "circle-check"} size={14} class="text-faint"/>
            {/if}
            <span class="min-w-0 flex-1 basis-44">{item.title}</span>
            {#if result && result!=="draft" && result!=="dismissed"}
              <span class="inline-flex items-center gap-1.5 text-sm" aria-label={"Linear issue "+result}><LinearMark/>{result}</span>
            {:else}
              <span class="text-sm">{proposal?.publishing ? "Creating in Linear…" : result==="dismissed" ? "Dismissed" : "Reviewed"}</span>
            {/if}
          </div>
        {/if}
      </li>
    {/each}
  </ul>
</section>
