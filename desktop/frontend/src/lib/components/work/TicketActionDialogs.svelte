<script lang="ts">
  import { work, projectNames } from "$lib/work.svelte";
  import type { WorkManager, WorkTicket } from "$lib/work";
  import { confirm } from "$lib/confirm.svelte";
  import { store } from "$lib/store.svelte";
  import { agentName } from "$lib/homerows";
  import { ticketPlan, ticketSessions, type TicketAction } from "./ticketDetail";
  import Checkbox from "../Checkbox.svelte";
  import Icon from "../Icon.svelte";
  import TicketLaunchHeader from "./TicketLaunchHeader.svelte";
  import Button from "../Button.svelte";
  import Select from "../Select.svelte";
  import Modal from "../Modal.svelte";

  const formId = $props.id();
  let prompt = $state.raw<{ticket: WorkTicket; action:"review"|"done"|"fail"|"link"}>();
  let evidence = $state("");
  let session = $state("");
  let winner = $state("");
  const stale = $derived(!!prompt && work.byID.get(prompt.ticket.id)?.rev !== prompt.ticket.rev);
  const locked = $derived(!!work.saving || !!work.readError);

  // The target belongs to the action, not the current workspace selection.
  // List rows may move, disappear or change owner while a prompt is open.
  export function run(ticket: WorkTicket, action: TicketAction) {
    if (prompt || confirm.request || locked) return;
    const t = work.byID.get(ticket.id);
    if (!t || t.rev !== ticket.rev || t.manager !== ticket.manager) {
      store.setFlash("Ticket changed. Review it again.", "bad");
      return;
    }
    const owner = work.data.managers.find(m => m.id === t.manager);
    const plan = ticketPlan(t);
    if (!owner || plan.handedOff || work.ticketEdits[t.id]) return;
    switch (action) {
      case "edit":
        if (plan.canEdit) work.go("edit",t.manager,t.id);
        return;
      case "start":
        if (!plan.canEdit || plan.parent || !plan.batch.length || plan.incomplete.length || plan.unsavedChildren.length || plan.linear || owner.paused) return;
        return ask(t,action);
      case "retry":
        if (!plan.retryable || plan.linear || owner.paused) return;
        return ask(t,action);
      case "reopen":
        if (plan.canReopen) ask(t,action);
        return;
      case "cancel":
        if (plan.active) ask(t,action);
        return;
      case "done":
        if (!plan.canAccept) return;
        break;
      case "review":
      case "fail":
        if (!plan.running) return;
        break;
      case "link":
        if (!plan.canEdit || plan.children.length || !ticketSessions(t).length) return;
        break;
    }
    evidence = session = winner = "";
    prompt = {ticket:t, action};
  }

  // Capture the exact scope alongside the revision. A background refresh
  // while the confirmation is open must not swap in a different worker.
  let launch = $state.raw<{
    title:string; manager?:WorkManager; retry:boolean; used:number; limit:number;
    scope:{id:string; title:string; project:string; branch:string; agent:string; environment:string; after:string}[];
  }>();
  let retry = $state(false);
  function ask(current:WorkTicket, op: "start" | "retry" | "cancel" | "reopen") {
    const verb = op === "retry" ? "Retry worker" : op === "cancel" ? "Cancel ticket" : op === "reopen" ? "Reopen ticket" : "Start work";
    const title = verb + "?";
    const subject = current.id + " · " + current.title;
    if (op === "cancel" || op === "reopen") {
      confirm.ask({
        title, subject, confirmLabel:verb, confirmVariant: op === "cancel" ? "danger-solid" : "primary",
        body: op === "cancel" ? "Withdraw queued launches for this ticket and its subtasks. Already running sessions will continue." : "Move this ticket back to To do and withdraw queued launches in the plan. Previous sessions remain available.",
        onConfirm: () => void work.change({ op, ticketId:current.id, rev:current.rev }),
      });
      return;
    }
    const { parent, root, children, batch, used } = ticketPlan(current);
    const offerRetry = op === "start" && !parent && !children.length && current.limit-used >= 2;
    const targets = op === "retry" ? [current] : batch;
    const scope = targets.map(v => {
      const p = store.projectByName(v.projects[0]);
      return {
        id:v.id, title:v.title, project:projectNames(v.projects),
        branch:p?.defaultBranch || "Default branch", agent:agentName(v.agent || p?.agent || "") || "Project agent",
        environment:p?.sandboxed ? "Docker" : "Host", after:v.after.join(", "),
      };
    });
    retry=false;
    launch={title, manager:work.data.managers.find(m=>m.id===current.manager), scope, retry:offerRetry, used, limit:root.limit};
    confirm.ask({
      title, subject: targets[0]===current ? undefined : subject, body:"",
      confirmLabel:verb, confirmVariant:"primary", review:{header:launchHeader,content:launchScope,width:"500px"},
      onConfirm: () => void work.change({ op, ticketId:current.id, rev:current.rev, retryOnce:(offerRetry && retry) || undefined }),
    });
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!prompt || locked || stale || !(session || evidence.trim())) return;
    const { ticket:t, action } = prompt;
    if (t.comparison && action==="done" && !winner) return;
    if (await work.change({ op:action, winner:winner || undefined, ticketId:t.id, rev:t.rev, text:evidence, session })) prompt=undefined;
  }
</script>

{#snippet launchHeader()}
  {#if launch}<TicketLaunchHeader title={launch.title} manager={launch.manager}/>{/if}
{/snippet}

{#snippet launchScope()}
  {#if launch}
    <div class="grid min-w-0 gap-4 [overflow-wrap:anywhere]">
      <ul aria-label="Approved scope" class="selectable grid min-w-0 divide-y divide-edge">
        {#each launch.scope as worker (worker.id)}
          <li class="grid min-w-0 gap-2 py-3 first:pt-0 last:pb-0">
            <p class="text-[14px] leading-5 font-medium text-pretty"><span class="text-ink-2">{worker.id}</span> · {worker.title}</p>
            <div class="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5 text-sm text-ink-2">
              <span class="flex min-w-0 items-center gap-1.5"><Icon name="folder" size={14} class="text-faint"/>{worker.project}</span>
              <span class="flex min-w-0 items-center gap-1.5"><Icon name="git-branch" size={14} class="text-faint"/><span class="font-mono">{worker.branch}</span></span>
              <span class="flex items-center gap-1.5"><Icon name="cpu" size={14} class="text-faint"/>{worker.agent} · {worker.environment}</span>
            </div>
            {#if worker.after}<p class="text-sm text-faint">Starts after {worker.after}</p>{/if}
          </li>
        {/each}
      </ul>
      <div class="flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-edge pt-3">
        {#if launch.retry}
          <label class="flex cursor-pointer items-center gap-2">
            <Checkbox bind:checked={retry}/>Retry once if I mark it failed
          </label>
        {/if}
        <span class="num ml-auto text-sm text-faint">{launch.scope.length===1 ? "Launch "+(launch.used+1)+" of "+launch.limit : launch.scope.length+" launches · "+(launch.limit-launch.used)+" available"}</span>
      </div>
    </div>
  {/if}
{/snippet}

{#if prompt}
  {@const {ticket:t, action}=prompt}
  {@const {children,canEdit}=ticketPlan(t)}
  <Modal title={action==="link" ? "Link session" : action==="fail" ? "Mark failed" : action==="review" ? "Send to review" : t.comparison ? "Choose winner" : canEdit ? "Verify manually" : "Accept work"} onClose={()=>prompt=undefined}>
    <form class="work-form" id={formId} onsubmit={submit}>
      <p class="text-ink-2 [overflow-wrap:anywhere]">{t.id} · {t.title}</p>
      {#if action === "link"}
        <label>Existing worker
          <Select bind:value={session}>
            <option value="" disabled>Choose a session</option>
            {#each ticketSessions(t) as s (s.id)}<option value={s.id}>{store.displayNameFor(s.project)} · {s.title || s.id}</option>{/each}
          </Select>
        </label>
      {:else}
        {#if t.comparison && action === "done"}
          <label>Winning attempt<Select bind:value={winner}>
            <option value="" disabled>Choose an attempt</option>
            {#each children.filter(c => c.state === "review") as child}<option value={child.id}>{child.id} · {child.title}</option>{/each}
          </Select></label>
        {/if}
        <label>{action === "fail" ? "Reason for failure" : "What did you check?"}
          <textarea data-initial-focus required rows="3" maxlength="8000" bind:value={evidence}></textarea>
        </label>
      {/if}
      {#if stale}<p class="text-orange">The ticket changed. Cancel and review the current revision first.</p>{/if}
      {#if work.error || work.readError}<p class="text-bad" role="alert">{work.error || work.readError}</p>{/if}
    </form>
    {#snippet footer()}
      <div class="dialog-actions">
        <Button class="cancel" onclick={() => prompt=undefined}>Cancel</Button>
        <Button form={formId} type="submit" variant="primary" loading={work.saving === action} disabled={stale || (t.comparison && action === "done" && !winner) || locked || !(session || evidence.trim())}>{action === "link" ? "Link session" : action === "done" ? "Mark done" : action === "review" ? "Record for review" : t.retryOnce ? "Record failure and retry" : "Confirm failure"}</Button>
      </div>
    {/snippet}
  </Modal>
{/if}
