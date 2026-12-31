<script lang="ts">
  import type { Snippet } from "svelte";
  import { work } from "$lib/work.svelte";
  import { isWorkerProject, type WorkManager, type WorkTicket } from "$lib/work";
  import { confirm } from "$lib/confirm.svelte";
  import { agentName } from "$lib/homerows";
  import { store } from "$lib/store.svelte";
  import { DaemonService } from "@bindings/desktop";
  import { sandboxLogin } from "$lib/sandboxlogin.svelte";
  import { bestOf } from "$lib/bestof.svelte";
  import { configuredRules } from "./ticketRules";
  import { contentError } from "./ticketContent";
  import { ticketPlan, ticketSessions, type TicketAction } from "./ticketDetail";
  import AssigneeAvatar from "./AssigneeAvatar.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import TicketProperty from "./TicketProperty.svelte";
  import TicketActionDialogs from "./TicketActionDialogs.svelte";
  import SidebarMenu from "../SidebarMenu.svelte";
  import MenuItem from "../MenuItem.svelte";

  let { ticket:t, manager, menuButton, inert, details, toggle }: {
    ticket: WorkTicket; manager:WorkManager; menuButton:Snippet; inert:boolean; details:boolean; toggle:()=>void;
  } = $props();
  const { parent, children, batch, linear, incomplete, unsavedChildren, handedOff, canEdit, active, canAccept, running, canReopen, retryable } = $derived(ticketPlan(t));
  const editing = $derived(work.ticketEdits[t.id]);
  const locked = $derived(!!work.saving || !!work.readError || !!editing);
  const canLaunch = $derived(!linear && !manager.paused && !locked);
  const ruleProject=$derived(t.projects.length===1 && store.projectByName(t.projects[0]));
  const canAutomate=$derived(!parent && !children.length && !t.link && !t.comparison && !t.sessions.length && !t.attempts &&
    ruleProject && isWorkerProject(ruleProject));
  const existingRules=$derived(configuredRules(manager,t));
  const newRule=$derived(!existingRules.length && (manager.ticketRules?.length ?? 0)<16);
  const chooseAgent = $derived(canEdit && !linear && !t.sessions.length && !children.length);
  const worker = $derived(agentName(t.agent || store.projectByName(t.projects[0])?.agent || "") || "Project default");
  let dialogs: TicketActionDialogs;
  let more = $state<{x:number;y:number}>();
  let anchor: HTMLButtonElement;
  let group: HTMLDivElement;
  function showMenu(event:MouseEvent & {currentTarget:HTMLButtonElement}) {
    anchor = event.currentTarget;
    const rect = anchor.getBoundingClientRect();
    more = more ? undefined : {x:rect.right-224,y:rect.bottom+4};
  }
  function choose(run?:()=>void) {
    more=undefined;
    anchor?.focus();
    run?.();
  }
  $effect(()=>{
    if (!more) return;
    function outside(e:PointerEvent) {
      if (!group.contains(e.target as Node)) more=undefined;
    }
    window.addEventListener("pointerdown",outside,true);
    return ()=>window.removeEventListener("pointerdown",outside,true);
  });

  export function run(action:TicketAction, ticket=t) {
    if (ticket.id===t.id) dialogs.run(ticket,action);
  }

  let racing = $state(false);
  function askBestOf() {
    const current = t;
    const project = current.projects[0];
    const issue = current.link.slice(7);
    confirm.ask({
      title: "Start two Linear attempts?", subject: current.title,
      body: "Claude and Codex will work on the original Linear issue in separate checkouts. Normal Linear write-back and PR rules apply. This leaves the local ticket unchanged.",
      detail: store.displayNameFor(project) + " · " + issue,
      confirmLabel: "Start both attempts", confirmVariant: "primary",
      onConfirm: async () => {
        if (racing || locked) return;
        racing = true;
        try {
          if (!await sandboxLogin.ensure(project,"claude") || !await sandboxLogin.ensure(project,"codex")) return;
          if (work.ticketID !== current.id || work.ticket?.rev !== current.rev || work.manager?.paused) {
            store.setFlash("Ticket changed. Review it again.", "bad");
            return;
          }
          const result = await DaemonService.BestOf({ issue, project, agents:"claude,codex" });
          await store.refresh();
          if (result.failed?.length) store.setFlash(result.failed.join(" · "), "bad");
          if (result.sessions?.length && work.ticketID === current.id) bestOf.open(result.sessions[0]);
        } catch (error) {
          store.setFlash(String(error), "bad");
        } finally { racing = false; }
      },
    });
  }

  async function duplicate() {
    const source = t;
    const before = work.byID;
    if (!await work.change({ op:"duplicate", ticketId:source.id, rev:source.rev })) return;
    if (work.ticketID !== source.id) return;
    const copy = work.data.tickets.findLast(v => !v.parent && v.manager === source.manager && !before.has(v.id));
    if (copy) work.open(copy);
    else work.go("tickets");
  }
</script>

<TicketActionDialogs bind:this={dialogs}/>
<header {inert} class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2 border-b border-edge px-4 py-2.5">
  {@render menuButton()}
  <div class="mr-auto flex min-w-0 flex-1 basis-44 items-center gap-2">
    <Button variant="bare" class="h-auto! min-w-0 shrink! gap-2! px-0! enabled:hover:text-accent-ink"
      aria-label={"Open "+manager.name+" conversation"} onclick={()=>work.openConversation(manager.id)}>
      <AssigneeAvatar {manager} size={22}/>
      <span class="truncate font-medium">{manager.name}</span>
    </Button>
    <span aria-hidden="true" class="text-faint">/</span>
    <span class="num select-text font-medium">{t.id}</span>
    {#if work.listIndex >= 0}
      <div class="ml-1 flex items-center">
        <Button icon aria-label="Previous ticket" disabled={!!work.saving || work.listIndex===0} onclick={()=>work.stepTicket(-1)}><Icon name="chevron-up"/></Button>
        <Button icon aria-label="Next ticket" disabled={!!work.saving || work.listIndex===work.listing.sequence.length-1} onclick={()=>work.stepTicket(1)}><Icon name="chevron-down"/></Button>
      </div>
    {/if}
  </div>
  <div class="ml-auto flex flex-wrap items-center gap-1.5">
    {#if editing}
      {#if work.saving==="setContent"}
        <span class="mr-2 text-sm text-faint" role="status">Saving…</span>
      {:else}
        <Button size="sm" disabled={!!work.saving} onmousedown={e=>e.preventDefault()} onclick={()=>{delete work.ticketEdits[t.id]; work.error="";}}>Discard changes</Button>
        {#if canEdit && t.rev===editing.rev}
          <Button size="sm" variant="primary" disabled={!!work.saving || !!work.readError || !!contentError(editing.content)} onmousedown={e=>e.preventDefault()} onclick={()=>work.saveText(t.id)}>Save changes</Button>
        {/if}
      {/if}
    {:else if canEdit && !parent && batch.length}
      <div class="inline-flex items-center gap-px">
        <Button variant="primary" class={chooseAgent ? "rounded-r-none!" : ""} disabled={!canLaunch || !!incomplete.length || !!unsavedChildren.length} onclick={() => run("start")}>
          <Icon name="play" size={14}/>Start {batch.length} {batch.length === 1 ? "session" : "sessions"}
        </Button>
        {#if chooseAgent}
          <TicketProperty ticket={t} field="agent" compact title={"Choose worker agent · "+worker}
            class="rounded-l-none! bg-accent-fill text-accent-ink! hover:bg-accent-fill-hover!">
            <Icon name="chevron-down" size={14}/><span class="sr-only">Worker agent · {worker}</span>
          </TicketProperty>
        {/if}
      </div>
    {:else if parent && chooseAgent}
      <TicketProperty ticket={t} field="agent" compact title={"Choose worker agent · "+worker}>
        <Icon name="cpu" size={14} class="text-faint"/><span class="sr-only">Worker agent · {worker}</span>
      </TicketProperty>
    {:else if retryable}
      <Button variant="primary" disabled={!canLaunch} onclick={() => run("retry")}>Retry worker</Button>
    {:else if canAccept && !canEdit}
      <Button variant="primary" disabled={locked} onclick={() => run("done")}>{t.comparison ? "Choose winner" : "Accept work"}</Button>
    {/if}
    {#if running}
      <Button variant="primary" disabled={locked} onclick={() => run("review")}>Send to review</Button>
    {/if}
    <div bind:this={group}>
      <Button icon disabled={!!editing} aria-label="More ticket actions" aria-haspopup="menu" aria-expanded={!!more} onclick={showMenu}><Icon name="ellipsis"/></Button>
      {#if more}
        <SidebarMenu point={more} label="Ticket actions" onclose={()=>choose()}>
          {#if canEdit}
            <MenuItem iconName="sliders-horizontal" disabled={locked} onclick={()=>choose(()=>run("edit"))}>Ticket settings</MenuItem>
            {#if canAutomate}
              <MenuItem iconName="list-checks" disabled={locked}
                onclick={()=>choose(()=>work.openRules(manager.id,t.projects[0],newRule ? "new" : existingRules.length===1 ? existingRules[0].id : undefined,t.labels))}>
                {newRule ? "Automate similar tickets" : "View ticket rules"}
              </MenuItem>
            {/if}
            {#if !parent && !t.comparison && !t.sessions.length && t.projects.length}
              <MenuItem iconName="plus" onclick={()=>choose(()=>work.create({parent:t.id, manager:t.manager}))}>Add subtask</MenuItem>
            {/if}
            {#if !children.length && ticketSessions(t).length}
              <MenuItem iconName="square-terminal" disabled={locked} onclick={()=>choose(()=>run("link"))}>Link session</MenuItem>
            {/if}
            {#if canAccept}
              <MenuItem iconName="check" disabled={locked} onclick={()=>choose(()=>run("done"))}>{t.comparison ? "Choose winner" : "Verify manually"}</MenuItem>
            {/if}
            {#if !parent && !children.length && !t.sessions.length && t.projects.length === 1 && store.projectByName(t.projects[0])?.kind !== "stack" && /^linear:[a-f0-9-]{36}$/i.test(t.link)}
              <MenuItem iconName="git-compare-arrows" disabled={locked || racing || manager.paused} onclick={()=>choose(askBestOf)}>Best of Claude and Codex</MenuItem>
            {/if}
          {/if}
          {#if !t.parent && !handedOff}
            <MenuItem iconName="copy" disabled={locked} onclick={()=>choose(duplicate)}>Duplicate {children.length ? "plan" : "ticket"}</MenuItem>
          {/if}
          {#if canReopen}<MenuItem iconName="rotate-ccw" disabled={locked} onclick={()=>choose(()=>run("reopen"))}>Reopen</MenuItem>{/if}
          <MenuItem iconName="refresh-cw" disabled={!!work.saving} onclick={()=>choose(()=>work.refresh())}>Refresh work</MenuItem>
          {#if running || (active && !handedOff)}<hr class="my-1 border-edge"/>{/if}
          {#if running}<MenuItem iconName="circle-x" variant="danger" disabled={locked} onclick={()=>choose(()=>run("fail"))}>Mark failed</MenuItem>{/if}
          {#if active && !handedOff}<MenuItem iconName="ban" variant="danger" disabled={locked} onclick={()=>choose(()=>run("cancel"))}>Cancel ticket</MenuItem>{/if}
        </SidebarMenu>
      {/if}
    </div>
    <Button icon aria-label="Ticket properties" selected={details} onclick={toggle}><Icon name="panel-right" /></Button>
  </div>
</header>
