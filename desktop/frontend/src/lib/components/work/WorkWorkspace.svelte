<script lang="ts">
  import { manualRunLabel, missingAccess } from "$lib/work";
  import { reportResult, reportsFor } from "./automations";
  import { triggerLabel } from "./calendar";
  import { onMount } from "svelte";
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import { work, scopeOf, managerAllows } from "$lib/work.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import LolaSprite from "./LolaSprite.svelte";
  import ManagerOverview from "./ManagerOverview.svelte";
  import ManagerEditor from "./ManagerEditor.svelte";
  import TicketHeader from "./TicketHeader.svelte";
  import TicketActionDialogs from "./TicketActionDialogs.svelte";
  import { provideTicketActions } from "./ticketDetail";
  import TicketProperties from "./TicketProperties.svelte";
  import TicketEditor from "./TicketEditor.svelte";
  import TicketRow from "./TicketRow.svelte";
  import Automations from "./Automations.svelte";
  import ProposalReview from "./ProposalReview.svelte";
  import WorkList from "./WorkList.svelte";
  import WorkHeader from "./WorkHeader.svelte";
  import WorkSidebar from "./WorkSidebar.svelte";
  import WorkThread from "./WorkThread.svelte";

  let { phone = false, openSession = (id: string) => {
    nav.fromWork = id;
    nav.openSession(id);
  }}: { phone?: boolean; openSession?: (id:string) => void } = $props();

  // The phone host owns its subscription so it can clear data on host changes.
  onMount(() => phone ? undefined : work.watch());
  let width = $state(0);
  let menu = $state(false);
  let collapsed = $state(false);
  const overlay = $derived(phone || width < 820);
  const m = $derived(work.manager);
  const t = $derived(work.ticket);
  const chat = $derived(work.page === "chat");
  const overview = $derived(work.page === "overview" && !phone);
  const thread = $derived(chat || work.page === "ticket");
  const showMenu = $derived(phone || !nav.sidebarOpen);
  const subtitle = $derived(m && thread ? (t ? m.name + " · " + t.id : scopeOf(m)) : "");
  const pageHeader = $derived(work.loaded && !phone && (work.page==="settings" || work.page==="automations"));
  const title = $derived(work.page === "proposal" ? "Review proposal" : work.page === "automations" ? "Automations"
    : work.page === "edit" ? t ? "Ticket settings · " + t.id : work.seed.parent ? "Add subtask" : "New ticket"
    : work.page === "tickets" ? "Tickets" : work.page === "inbox" ? "Needs you" : t?.title || m?.name || "Managers");
  const items = $derived(work.roots.filter(v => v.manager === m?.id && !["done","cancelled"].includes(v.state)));
  const current = $derived(t ? t.parent ? work.byID.get(t.parent) : t : items[0]);
  const children = $derived(current ? work.byParent.get(current.id) ?? [] : []);
  const details = $derived(thread && m && (overlay ? work.panel : !collapsed));
  let ticketHeader = $state<TicketHeader>();
  let listDialogs = $state<TicketActionDialogs>();
  provideTicketActions((ticket, action) => {
    if (phone) return;
    if (work.page === "ticket" && work.ticketID===ticket.id) ticketHeader?.run(action,ticket);
    else if (work.page === "tickets" || work.page === "inbox") listDialogs?.run(ticket,action);
  });

  function pause() {
    const target = m;
    if (!target) return;
    if (target.paused) { void work.change({ op:"resume", managerId:target.id, rev:target.rev }); return; }
    confirm.ask({ title:"Pause manager?", subject:target.name, body:"Stop new launches and routine checks. Pending messages are removed from the queue. Existing worker sessions keep running.", confirmLabel:"Pause manager", onConfirm: () => void work.change({ op:"pause", managerId:target.id, rev:target.rev }) });
  }
  function answer(id:string) { work.panel = false; openSession(id); }
  function dismiss() { menu = false; work.panel = false; }
  function escape(e:KeyboardEvent) {
    if ((e.target as HTMLElement)?.closest?.("[data-ticket-menu], [role=dialog]")) return;
    if (e.key === "Escape" && (menu || (overlay && work.panel))) { dismiss(); e.preventDefault(); }
  }
</script>

{#snippet menuButton()}
  {#if showMenu}<Button icon aria-label="Managers and tickets" onclick={() => menu = true}><Icon name="menu" /></Button>{/if}
{/snippet}
<svelte:window onkeydowncapture={escape} />
<div class="work-space @container relative grid h-full min-h-0 min-w-0 grid-rows-[auto_auto_minmax(0,1fr)]" class:phone bind:clientWidth={width}>
  {#if !phone && work.loaded && work.page==="ticket" && t && m}
    {#key t.id}
      <TicketHeader bind:this={ticketHeader} ticket={t} manager={m} {menuButton} inert={menu || !!(details && overlay)} details={!!details}
        toggle={()=>overlay ? work.panel = !work.panel : collapsed = !collapsed}/>
    {/key}
  {:else if !pageHeader}
    <WorkHeader {menuButton} {title} {subtitle} inert={menu || !!(details && overlay)}>
      {#snippet leading()}
        {#if t && thread && phone}<Button icon title="Back to manager" aria-label="Back to manager" onclick={() => work.go("chat",t.manager)}><Icon name="arrow-left" /></Button>{/if}
        {#if m && (thread || overview)}
          <LolaSprite manager={m} name={m.name} instructions={m.instructions} avatar={m.avatar} size={42}/>
        {/if}
      {/snippet}
      {#if !phone && work.loaded && work.page === "tickets"}
        <div class="seg mr-1 bg-panel" role="group" aria-label="Ticket layout">
          {#each (["list","kanban"] as const) as layout}
            {@const label = layout==="list" ? "List" : "Kanban"}
            <Button size="xs" class="h-6! px-2!" selected={work.ticketLayout===layout} aria-pressed={work.ticketLayout===layout}
              aria-label={label+" view"} title={width<520 ? label+" view" : undefined} onclick={() => work.setTicketLayout(layout)}>
              <Icon name={layout} size={14}/>{#if width>=520}{label}{/if}
            </Button>
          {/each}
        </div>
        <Button variant="primary" icon={width<390} aria-label="New ticket" onclick={() => work.newTicket()}>
          <Icon name="plus" />{#if width>=390}New ticket{/if}
        </Button>
      {/if}
      {#if m && (thread || overview)}
        {#if !phone && (chat || overview)}
          <Button size="xs" variant="secondary" onclick={() => work.go(overview ? "chat" : "overview",m?.id)}>{overview ? "Conversation" : "Overview"}</Button>
          <Button size="xs" variant="secondary" onclick={() => work.create({manager:m?.id})}><Icon name="plus" size={13} />New ticket</Button>
          <Button icon title={m.paused ? "Resume manager" : "Pause manager"} aria-label={m.paused ? "Resume manager" : "Pause manager"} disabled={!!work.saving} onclick={pause}><Icon name={m.paused ? "play" : "pause"} /></Button>
          <Button icon title="Manager settings" aria-label="Manager settings" onclick={() => work.go("settings",m?.id)}><Icon name="settings" /></Button>
        {/if}
        {#if !overview}<Button icon aria-label="Work details" title="Work details" selected={!!details} onclick={() => overlay ? work.panel = !work.panel : collapsed = !collapsed}><Icon name="panel-right" /></Button>{/if}
      {/if}
    </WorkHeader>
  {/if}

  <div class="row-start-2">
    {#if work.receipt}
      <div role="status" class="flex items-center gap-3 border-b border-edge px-4 py-2 text-good">
        <Icon name="circle-check" /><span class="min-w-0 truncate">{work.receipt.text}</span>
        {#if work.receipt.ticket}<Button variant="accent" onclick={() => work.go("ticket",work.receipt?.manager,work.receipt?.ticket)}>Open {work.receipt.ticket}</Button>{/if}
        <Button class="ml-auto" icon aria-label="Close receipt" onclick={() => work.receipt=undefined}><Icon name="x" /></Button>
      </div>
    {/if}
    {#if work.readError || work.error}
      <p class="border-b border-edge px-4 py-2 text-bad [overflow-wrap:anywhere]" role="alert">{work.readError || work.error}</p>
    {/if}
  </div>

  <div class="row-start-3 grid min-h-0 min-w-0" style="grid-template-columns:minmax(0,1fr) {details && !overlay ? '272px' : ''}">
    <div data-work-pane inert={menu || !!(details && overlay)} class="grid min-h-0 min-w-0 grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)_auto]">
      {#if !work.loaded}
        <p class="px-4 py-6 text-faint" role="status">{work.readError ? "Refresh to reconnect to Work." : "Loading work…"}</p>
      {:else if work.page === "automations" && !phone}
        <Automations {menuButton}/>
      {:else if work.page === "proposal" && !phone}
        <div class="overflow-y-auto">
          {#if work.proposal && m}
            {#key work.proposal.id + "/" + (work.proposal.issueId ?? "")}<ProposalReview proposal={work.proposal} manager={m}/>{/key}
          {:else}
            <p class="p-4">This proposal has already been resolved. <Button variant="accent" onclick={() => work.go("inbox")}>Back to Needs you</Button></p>
          {/if}
        </div>
      {:else if work.page === "settings" && !phone}
        {#key work.seed}<ManagerEditor {menuButton}/>{/key}
      {:else if work.page === "edit" && !phone && work.data.managers.length}
        <div class="overflow-y-auto"><div class="mx-auto w-full max-w-[1160px] px-5 py-5">{#key work.seed}<TicketEditor />{/key}</div></div>
      {:else if work.page === "tickets" || work.page === "inbox"}
        {#if !phone}<TicketActionDialogs bind:this={listDialogs}/>{/if}
        <WorkList {phone} openSession={answer} />
      {:else if !m}
        <div class="max-w-[54ch] px-4 py-6">
          <h2 class="mb-2 text-xl font-semibold">{work.data.managers.length ? "This manager is unavailable" : "Set up your first manager"}</h2>
          <p class="mb-4 text-prose text-ink-2">{phone ? "Create a manager in Work on your Mac to see its conversations here." : "Use Lola across projects or create a specialist."}</p>
          {#if !phone}
            <div class="flex flex-wrap items-center gap-2.5">
              {#if !work.data.managers.length}<Button size="md" variant="primary" onclick={() => work.go("settings","lola")}>Set up Lola</Button>{/if}
              <Button size="md" variant="secondary" onclick={() => work.setup()}><Icon name="plus" />Create manager</Button>
            </div>
          {/if}
        </div>
      {:else if overview}
        <ManagerOverview manager={m} openSession={answer} />
      {:else if work.ticketID && !t}
        <p class="px-4 py-6 text-ink-2">This ticket is unavailable. Choose a different ticket.</p>
      {:else}
        {#key work.key}<WorkThread {phone} openSession={answer} />{/key}
      {/if}
    </div>
    {#if (overlay && details) || menu}
      <Button variant="bare" class="absolute inset-0 z-10 h-full! w-full bg-canvas/75!" aria-label="Dismiss panel" onclick={dismiss}><span></span></Button>
    {/if}
    {#if menu}
      <div class="absolute inset-y-0 left-0 z-20 grid w-[min(90%,310px)] grid-rows-[auto_minmax(0,1fr)] border-r border-edge bg-canvas">
        <Button icon class="mr-3 ml-auto" aria-label="Close menu" onclick={dismiss}><Icon name="x" /></Button>
        <WorkSidebar {phone} close={dismiss} />
      </div>
    {:else if details && t && !phone}
      <TicketProperties ticket={t} close={overlay ? dismiss : undefined}/>
    {:else if details && m}
      <aside class="min-h-0 overflow-y-auto border-l border-edge bg-canvas p-4 [overflow-wrap:anywhere] {overlay ? 'absolute inset-x-0 bottom-0 z-20 max-h-[85%] rounded-t-xl border-t' : ''}" aria-label="Work details">
        <div class="mb-3 flex items-center justify-between">
          <h2 class="text-lg font-medium">{current ? "Current work" : "Manager"}</h2>
          {#if overlay}<Button icon aria-label="Close details" onclick={dismiss}><Icon name="x" /></Button>{/if}
        </div>
        {#if current}
          <TicketRow ticket={current} compact />
          {#if children.length}
            <p class="my-2 text-sm text-faint">{children.filter(v => v.state === "done").length} of {children.length} subtasks complete</p>
            <div class="ml-2 border-l border-edge pl-1">
              {#each children as child (child.id)}<TicketRow ticket={child} compact />{/each}
            </div>
          {/if}
          {#if chat}
            {#each items.slice(1,6) as other (other.id)}<TicketRow ticket={other} compact />{/each}
            {#if items.length > 6}<Button variant="accent" onclick={() => work.go("tickets")}>All tickets</Button>{/if}
          {/if}
          <div class="my-4 border-t border-edge"></div>
        {/if}
        <h3 class="font-medium">{m.name}</h3>
        <p class="mt-1 text-sm text-faint">{scopeOf(m)}</p>
        <p class="mt-3 whitespace-pre-wrap text-ink-2">{m.instructions}</p>
        {#if m.watch && !m.paused}
          <p class="mt-2 text-sm text-faint">Session alerts appear in chat</p>
        {/if}
        {#if !phone && (m.routine || m.autoPlan || m.automations?.length)}
          <div class="mt-4 flex items-center justify-between border-t border-edge pt-4">
            <h3 class="font-medium">Automations</h3>
            <Button size="xs" variant="accent" onclick={()=>m && work.editAutomation(m.id)}>Manage</Button>
          </div>
          {#if m.dailyRuns}
            <p class="mt-1 text-sm text-ink-2" title="Resets at midnight UTC">{m.runDay === new Date().toISOString().slice(0,10) ? m.runsUsed ?? 0 : 0} of {m.dailyRuns} automatic runs today</p>
          {/if}
          {#if m.autoPlan}<p class="mt-2 text-sm text-ink-2">Plan routed Linear issues</p>{/if}
          {#each reportsFor(m) as a}
            {@const missing=missingAccess(m.capabilities,a)}
            <div class="mt-3 grid gap-1 border-t border-edge pt-2">
              <Button block class="h-auto! min-w-0 px-0! text-left text-ink! whitespace-normal!" onclick={()=>m && work.editAutomation(m.id,a.primary ? "" : a.name)}>
                <span class="min-w-0 flex-1 truncate">{a.name}</span><Icon name="chevron-right" size={14}/>
              </Button>
              <p class="text-sm text-ink-2">{triggerLabel(a.timing,a.alsoOn)}</p>
              <p class="text-sm text-faint">{reportResult(a)}</p>
              {#if a.pages || missing}
                <p class="text-sm text-orange">{a.pages ? "Update required" : "Needs access to "+missing}</p>
              {:else if m.paused || a.disabled}
                <p class="text-sm text-faint">Paused</p>
              {:else}
                {#if a.pending}<p class="text-sm text-orange">Report pending</p>{/if}
                <Button size="xs" variant="accent" class="justify-self-start" disabled={m.busy || !!work.saving}
                  aria-label={manualRunLabel(a.output)+" · "+a.name}
                  onclick={()=>work.change({op:"run",managerId:m?.id,rev:m?.rev,report:a.primary ? undefined : a.name})}>
                  <Icon name="play" size={13}/>{manualRunLabel(a.output)}
                </Button>
              {/if}
            </div>
          {/each}
        {/if}
        {#if !phone}
          {#if !phone}
          <div class="mt-4 flex items-center justify-between border-t border-edge pt-4">
            <h3 class="font-medium">Ticket rules</h3>
            <Button size="xs" variant="accent" onclick={()=>m && work.openRules(m.id)}>{m.ticketRules?.length ? "Manage rules" : "Set up rules"}</Button>
          </div>
          <p class="mt-1 text-sm text-faint">
            {#if m.ticketRules?.length}
              {m.paused ? "Manager paused" : (m.ticketRules.filter(r=>r.enabled).length+" of "+m.ticketRules.length+" enabled")}
            {:else}
              Start To do tickets by project and label.
            {/if}
          </p>
        {/if}
        <h3 class="mt-4 border-t border-edge pt-4 font-medium">Projects</h3>
          {#each store.projects.filter(p => m && managerAllows(m, p)) as p (p.name)}
            <div class="mt-1 flex items-center gap-1">
              <span class="mr-auto truncate text-ink-2">{store.displayNameFor(p.name)}</span>
              {#if p.repoConfigured}<Button icon title="Pull requests" aria-label="Pull requests for {store.displayNameFor(p.name)}" onclick={() => nav.goPRPicker(p.name)}><Icon name="git-pull-request" size={14} /></Button>{/if}
              <Button icon title="Goals" aria-label="Goals for {store.displayNameFor(p.name)}" onclick={() => nav.openOverlay("goals",p.stack || p.name)}><Icon name="list-checks" size={14} /></Button>
            </div>
          {/each}
        {/if}
      </aside>
    {/if}
  </div>
</div>

<style>
  .work-space :global(.work-form) { display:grid; gap:16px; grid-template-columns:minmax(0,1fr); }
  .work-space :global(.work-form :is(input:not([type=checkbox]), textarea, select)) {
    display:block; min-width:0; width:100%; margin-top:6px; background:var(--color-panel); border:1px solid var(--color-edge);
    border-radius:7px; padding:7px 10px; color:var(--color-ink);
  }
  .work-space :global(.work-form fieldset) { min-width:0; }
  .work-space :global(.work-form aside :is(input:not([type=checkbox]), textarea, select)) { background:var(--color-canvas); }
  .work-space :global(.work-form input[type=search]) { margin:0 0 8px; }
  .work-space :global(.work-form select) { padding-right:32px; }
  .work-space :global(.work-form :is(input,textarea):focus) { outline:1px solid var(--color-accent); }
  .work-space :global(.work-form textarea) { resize:vertical; }
  .phone :global(button) { min-height:40px; }
  .phone :global(button[aria-label]) { min-width:36px; }
  .phone :global([aria-label="Recent activity"] button) { min-width:0; }
</style>
