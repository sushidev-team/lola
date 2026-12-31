<script lang="ts">
  import { work, projectNames } from "$lib/work.svelte";
  import type { WorkTicket } from "$lib/work";
  import { confirm } from "$lib/confirm.svelte";
  import { store } from "$lib/store.svelte";
  import { agentName } from "$lib/homerows";
  import { ticketPlan, ticketSessions, type TicketAction } from "./ticketDetail";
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
  let scope = $state.raw<{id:string; title:string; project:string; branch:string; agent:string; environment:string; after:string}[]>([]);
  function ask(current:WorkTicket, op: "start" | "retry" | "cancel" | "reopen") {
    const { parent, root, children, batch, used } = ticketPlan(current);
    const start = op === "start" || op === "retry";
    const offerRetry = op === "start" && !parent && !children.length && current.limit-used >= 2;
    const targets = op === "retry" ? [current] : batch;
    if (start) scope = targets.map(v => {
      const p = store.projectByName(v.projects[0]);
      return {
        id:v.id, title:v.title, project:projectNames(v.projects),
        branch:p?.defaultBranch || "Default branch", agent:agentName(v.agent || p?.agent || "") || "Project agent",
        environment:p?.sandboxed ? "Docker" : "Host", after:v.after.join(", "),
      };
    });
    const verb = op === "retry" ? "Retry worker" : op === "cancel" ? "Cancel ticket" : op === "reopen" ? "Reopen ticket" : "Start work";
    confirm.ask({
      title: verb + "?", subject: start && targets[0]===current ? undefined : current.id + " · " + current.title, confirmLabel:verb,
      confirmVariant: op === "cancel" ? "danger-solid" : "primary",
      body: start ? "Workers use each project’s tools and permissions. A worktree alone does not restrict publishing." + (scope.some(s=>s.after) ? " Dependent workers start after their dependencies finish." : "")
        : op === "cancel" ? "Withdraw queued launches for this ticket and its subtasks. Already running sessions will continue." : "Move this ticket back to To do and withdraw queued launches in the plan. Previous sessions remain available.",
      detail: start ? used + " of " + root.limit + " launches used, including retries. Agent usage may incur charges." : undefined,
      review: start ? {content:launchScope,width:"540px"} : undefined,
      choices: offerRetry ? {label:"Optional retry",items:[{id:"retry",label:"Retry once if I mark a stopped worker as failed",checked:false}]} : undefined,
      onConfirm: checked => void work.change({ op, ticketId:current.id, rev:current.rev, retryOnce:(offerRetry && checked.includes("retry")) || undefined }),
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

{#snippet launchScope()}
  <ul aria-label="Approved scope" class="selectable min-w-0 divide-y divide-edge border-y border-edge">
    {#each scope as worker (worker.id)}
      <li class="grid min-w-0 gap-1 py-3">
        <p class="font-medium">{worker.id} · {worker.title}</p>
        <div class="flex flex-wrap gap-x-3 gap-y-1 text-ink-2">
          <span class="min-w-0 flex-1 basis-44">{worker.project} · {worker.branch}</span>
          <span>{worker.agent} · {worker.environment}</span>
        </div>
        {#if worker.after}<p class="text-sm text-ink-2">After {worker.after}</p>{/if}
      </li>
    {/each}
  </ul>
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
