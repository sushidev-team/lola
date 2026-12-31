<script lang="ts">
  import { tick, untrack } from "svelte";
  import { store } from "$lib/store.svelte";
  import WorkComposer from "./WorkComposer.svelte";
  import { work } from "$lib/work.svelte";
  import type { WorkEvent } from "$lib/work";
  import { agoPhrase, exactTime } from "$lib/time";
  import { threadMessages } from "./workMessages";
  import ProposalGroup from "./ProposalGroup.svelte";
  import WorkAnswer from "./WorkAnswer.svelte";
  import ResearchSources from "./ResearchSources.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import LolaSprite from "./LolaSprite.svelte";
  import { ticketActivity, ticketDecision } from "./ticketDetail";
  import WorkerActivityRow from "./WorkerActivityRow.svelte";
  import TicketDetail from "./TicketDetail.svelte";

  let { phone, openSession }: { phone: boolean; openSession: (id:string) => void } = $props();
  const thread = untrack(() => work.key);
  let region = $state<HTMLDivElement>();
  // An explicit notification target takes precedence over a prior reading position.
  const targetIndex = untrack(() => work.focusEvent ? work.events.findIndex(e=>e.id===work.focusEvent) : -1);
  let count = $state(untrack(()=>targetIndex<0 ? 120 : Math.max(120,work.events.length-targetIndex)));
  let composer = $state<WorkComposer>();
  let follow = !work.ticketID;
  let unread = $state(false);
  let last = 0;
  const activity = $derived(!phone && work.ticket ? ticketActivity(work.events, work.ticket) : work.events);
  const visible = $derived(activity.slice(-count));
  const feed = $derived(threadMessages(visible, work.byID, phone));
  const lastSettings = $derived(work.events.findLast(e => e.kind === "status" && e.text === "Manager settings saved")?.id ?? 0);
  const recent = $derived(visible.filter(e=>!feed.targets.has(e.id) || e.kind==="decision" && !!e.proposalId).slice(-50));
  const manager = $derived(work.manager);

  function scroll() {
    if (!region) return;
    follow = region.scrollHeight - region.clientHeight - region.scrollTop < 50;
    if (follow) unread = false;
    work.scroll.set(thread, region.scrollTop);
  }
  function newest() {
    if (region) region.scrollTop = region.scrollHeight;
    follow = true;
    unread = false;
  }
  $effect(() => {
    const node = region;
    const end = visible.at(-1)?.id ?? 0;
    if (!node || !end || end === last) return;
    const previous = last;
    last = end;
    void tick().then(() => {
      if (work.key!==thread) return;
      if (!previous && work.focusEvent) {
        const id=work.focusEvent;
        work.focusEvent=0;
        jump(id);
      } else if (!previous && work.scroll.has(thread)) {
        node.scrollTop = work.scroll.get(thread)!;
        scroll();
      } else if (follow) newest();
      else if (previous) unread = true;
    });
  });
  async function earlier() {
    if (!region) return;
    const height = region.scrollHeight;
    count += 120;
    await tick();
    region.scrollTop += region.scrollHeight - height;
  }
  function seeLatest() {
    // A worker update can belong to a row above the latest comment.
    if (feed.workers?.entries.has(feed.targets.get(last) ?? -1)) {
      jump(last);
      unread = false;
    } else newest();
  }
  function jump(id:number) {
    id = feed.targets.get(id) ?? id;
    const row = region?.querySelector<HTMLElement>('[data-event="'+id+'"]');
    row?.scrollIntoView?.({ block:"center" });
    row?.focus({ preventScroll:true });
  }
  function caption(e:WorkEvent) {
    switch (e.kind) {
      case "user": return "You";
      case "handoff": return "Sent to";
      case "brain": return "Brain summary";
      case "integration": return "Integration check";
      case "routine": return e.run || "Report";
      case "reply": {
        const name = manager?.name || "Manager";
        const report = e.reportId && (e.reportName || work.data.events.find(r => r.id===e.reportId)?.run || "Report");
        return report && report!==name ? name+" · "+report : name;
      }
      case "proposal": return "Proposed task";
      case "decision": return "Decision";
      case "context": return "Attached context";
      case "plan": return "Ticket";
      case "status": return "Activity";
      case "error": return "Could not continue";
      default: return manager?.name || "Manager";
    }
  }
</script>

<div data-work-messages class="min-h-0 overflow-y-auto" bind:this={region} onscroll={scroll}>
  <div class="mx-auto max-w-[740px] px-5 py-5 [overflow-wrap:anywhere] @2xl:px-8">
    {#if work.ticket}
      <TicketDetail ticket={work.ticket} {openSession} {phone} grouped={feed.workers?.sessions}/>
    {:else if manager && !phone && !feed.workers?.entries.size && !visible.some(e => e.kind === "user" || e.kind === "reply" || e.kind==="routine")}
      <div class="mb-6">
        <LolaSprite name={manager.name} instructions={manager.instructions} avatar={manager.avatar} size={74} {manager}/>
        <h2 class="mb-1 mt-2 text-lg font-semibold">{manager.id==="lola" ? "What needs your attention?" : "What would you like to work on?"}</h2>
        <p class="text-prose text-ink-2">Ask {manager.name} a question or describe a change. Choose Propose to review suggestions in Needs you, or Plan to add tickets to To do.{#if manager.ticketRules?.some(r=>r.enabled && r.match==="project")} Ticket rules can start work automatically.{/if}</p>
        <div class="mt-4 flex flex-wrap gap-2">
          {#each manager.id==="lola"
            ? ["Which projects need me?", "What’s blocking delivery?", "What should I prioritize today?"]
            : ["What needs my attention?", "Summarize open work", "Suggest the next steps"] as idea}
            <Button variant="secondary" onclick={() => composer?.setPrompt(idea)}>{idea}</Button>
          {/each}
        </div>
      </div>
    {/if}
    {#if work.ticket && !phone && feed.messages.length}
      <h2 class="mt-6 border-t border-edge pt-5 font-semibold">Activity</h2>
    {/if}
    {#if activity.length > count}<Button onclick={earlier}>Load earlier messages</Button>{/if}
    {#each feed.messages as {event:e,tasks,worker} (e.id)}
      {#if worker}
        <WorkerActivityRow {worker} {openSession}/>
      {:else if tasks}
        <ProposalGroup items={tasks} conversation/>
      {:else}
        {@const t = work.byID.get(e.ticket)}
        {@const decision=phone ? undefined : ticketDecision(e,t)}
        {@const user = e.kind === "user"}
        {@const compact = ["status","decision","plan","context"].includes(e.kind)}
        <div tabindex="-1" data-event={e.id} class="my-4 rounded-lg focus-visible:outline-2 focus-visible:outline-accent {user ? 'ml-auto w-fit max-w-[90%] bg-sel px-4 py-2.5' : e.kind === 'question' ? 'border border-edge bg-panel p-4' : compact ? 'my-2! text-ink-2' : ''}">
          <div class="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-faint">
            {#if !user}
              <Icon name={compact ? "activity" : e.kind === "error" ? "triangle-alert" : e.kind === "question" ? "circle-help" : "layers"} class={e.kind === "error" ? "text-bad" : e.kind === "question" ? "text-orange" : compact ? "text-faint" : "text-magenta"} size={14} />
            {/if}
            <span class="font-medium {compact ? '' : 'text-ink'}">{decision?.label ?? caption(e)}</span>
            {#if e.peer}
              {@const peer = work.data.managers.find(m => m.id === e.peer)}
              {#if peer}<Button size="xs" variant="accent" onclick={() => work.go("chat",peer.id)}>{user ? "via " : ""}@{peer.name}</Button>{:else}Former manager{/if}
            {/if}
            <time datetime={e.at} title={exactTime(e.at)}>{agoPhrase(e.at)}</time>
            {#if t && t.id !== work.ticketID}
              <Button variant="accent" size="xs" class="max-w-full" onclick={() => work.open(t)}><span class="truncate">{t.id} · {t.title}</span><Icon name="chevron-right" size={12} /></Button>
            {/if}
          </div>
          {#if e.kind === "reply" && !phone}
            <WorkAnswer text={e.text} findings={e.findings}/>
          {:else if decision}
            {#if decision.note && (t?.id!==work.ticketID || (decision.note!==t?.evidence && decision.note!==t?.reason))}
              <p class="select-text whitespace-pre-wrap">{decision.note}</p>
            {/if}
          {:else if !t || t.id === work.ticketID || e.kind !== "plan" || e.text !== t.title}
            <p class="select-text whitespace-pre-wrap {compact ? '' : 'text-prose'}">{e.text}</p>
          {/if}
          {#if e.findings?.length && !phone}<ResearchSources findings={e.findings}/>{/if}
          {#if e.reportOnly && e.id > lastSettings && manager && !phone && !e.ticket && !manager.paused}
            <Button class="mt-2" variant="accent" disabled={manager.busy || !!work.saving || !!work.readError}
              title="Ask this manager for proposals in Needs you using one model call"
              onclick={()=>work.change({op:"propose", managerId:manager?.id, rev:manager?.rev, replyId:e.id})}>Propose follow-ups</Button>
          {/if}
          {#if e.session}<Button variant="accent" size="xs" onclick={() => openSession(e.session)}><Icon name="square-terminal" size={13} />Open session</Button>{/if}
          {#if e.kind === "error" && !e.proposalId && !phone}
            {@const last = work.events.filter(v => v.kind === "user" && v.id < e.id).at(-1)}
            {#if last}<Button size="xs" onclick={() => composer?.setPrompt(last.text)}>Restore prompt</Button>{/if}
          {/if}
        </div>
      {/if}
    {/each}
    {#if manager?.busy && !manager.paused}
      <p role="status" class="flex items-center gap-2 text-faint">
        {#if phone}<Icon name="loader-circle" class="animate-loading-ring"/>
        {:else}<LolaSprite {manager} name={manager.name} instructions={manager.instructions} avatar={manager.avatar} reaction="working" size={44}/>{/if}
        {manager.name} is working
      </p>
    {/if}
    {#if phone && !visible.length && !work.ticket}<p class="text-faint">No messages here yet.</p>{/if}
  </div>
</div>

<div class="mx-auto w-full max-w-[740px] min-w-0 px-4 pb-4 @2xl:px-7">
  {#if recent.length && (!work.ticket || phone)}
    <div class="flex items-center gap-2 text-sm text-faint">
      <span>Activity</span>
      <div role="group" aria-label="Recent activity" class="flex min-w-0 flex-1 items-center gap-0.5">
        {#each recent as e (e.id)}
          {@const launch=feed.workers?.entries.get(e.id)}
          {@const title = launch ? [launch.ticket.id,launch.agent || "Worker",launch.branch].filter(Boolean).join(" · ") : caption(e) + " · " + e.text.slice(0,120)}
          <Button size="xs" variant="bare" class="min-w-0 flex-1! px-0!" {title} aria-label={title} onclick={() => jump(e.id)}
            onkeydown={(ev) => {
              if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
              ev.preventDefault();
              const el = ev.currentTarget;
              const next = ev.key === "ArrowLeft" ? el.previousElementSibling : el.nextElementSibling;
              if (next instanceof HTMLElement) next.focus();
            }}>
            <span class="block h-1.5 w-full rounded-sm {e.kind === 'error' ? 'bg-bad' : e.kind === 'question' ? 'bg-orange' : e.kind === 'user' ? 'bg-accent' : e.kind === 'reply' ? 'bg-magenta' : 'bg-edge'}"></span>
          </Button>
        {/each}
      </div>
      {#if unread}<Button size="xs" variant="accent" onclick={seeLatest}>New messages ↓</Button>{/if}
    </div>
  {/if}
  {#if work.ticket && !phone && unread}
    <Button size="xs" variant="accent" onclick={seeLatest}>New messages ↓</Button>
  {/if}
  {#if phone}
    <p class="text-sm text-faint">Open a linked session to answer a worker. Manage tickets on your Mac.</p>
  {:else if manager}
    {#if manager.paused}
      <p class="text-ink-2">Manager paused. Existing sessions continue.</p>
    {:else}
      <WorkComposer bind:this={composer} {manager} {newest}/>
    {/if}
  {/if}
</div>
