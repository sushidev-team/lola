<script lang="ts">
  import Chevron from "$lib/components/Chevron.svelte";
  import { tick, onDestroy, untrack } from "svelte";
  import { ConfigService, DaemonService } from "@bindings/desktop";
  import type { Record as Proposal, Summary, Request } from "@bindings/internal/goalplan";
  import Button from "./Button.svelte";
  import Select from "./Select.svelte";
  import Checkbox from "./Checkbox.svelte";
  import Disclosure from "./Disclosure.svelte";
  import EditorLayout from "./EditorLayout.svelte";
  import Icon from "./Icon.svelte";
  import GoalPlanEditor from "./GoalPlanEditor.svelte";
  import GoalPlanTasks from "./GoalPlanTasks.svelte";

  let { project, lead = false, ticket, onaccepted }: { project: string; ticket?: {id: string; rev: number; title: string; brief: string; criteria: string}; /** The only thing to do here: shown as the primary action. */ lead?: boolean; onaccepted: (id: string) => void } = $props();
  let open = $state(false);
  let editing = $state(false);
  let title = $state(untrack(() => ticket?.title ?? ""));
  let outcome = $state(untrack(() => ticket?.brief ?? ""));
  let acceptance = $state(untrack(() => ticket?.criteria ?? ""));
  let connected = $state(false);
  let local = $state(true);
  let nonGoals = $state("");
  let milestone = $state("");
  let maxTasks = $state(10);
  let timeout = $state(180);
  let model = $state("");
  let summaries = $state<Summary[]>([]);
  let selected = $state("");
  let proposal = $state<Proposal | null>(null);
  let requestID = $state("");
  let busy = $state(false);
  let error = $state("");
  let acknowledged = $state(false);
  let acceptFailed = $state(false);
  let acceptedID = $state("");
  let titleField = $state<HTMLInputElement>();
  let active = true;
  onDestroy(() => { active = false; });
  const field = "w-full min-w-0 rounded border border-edge bg-canvas px-2 py-1.5 text-ink outline-none focus:border-accent";
  const lines = (s: string) => s.split("\n").map((v) => v.trim()).filter(Boolean);
  const valid = $derived(!!title.trim() && !!outcome.trim() && lines(acceptance).length > 0 && maxTasks >= 1 && maxTasks <= 50 && timeout >= 30 && timeout <= 240);

  async function show() {
    open = true;
    if (busy || editing) return;
    if (!ticket) await list();
    await tick();
    titleField?.focus();
  }
  async function list() {
    if (busy || editing) return;
    busy = true;
    try {
      summaries = (await DaemonService.GoalProposals(project)) ?? [];
      try {
        const config = await ConfigService.GetProject(project);
        const available = !!(config.teamId && config.projectId && !config.linearDisabled);
        if (!available || !connected) local = !available;
        connected = available;
      } catch {
        // The daemon still validates the project and source when proposing.
        connected = false;
        local = true;
      }
      error = "";
    }
    catch (e) { error = `Could not load saved proposals: ${String(e)}. Refresh proposals to try again.`; }
    finally { busy = false; }
  }
  async function inspect(id = selected) {
    if (busy || editing || !id) return;
    busy = true; error = ""; proposal = null; requestID = id; acknowledged = false;
    try {
      const result = await DaemonService.GoalProposal(id);
      if (result.input.request.project !== project || result.input.repair || (ticket && (result.input.request.ticket_id !== ticket.id || result.input.request.ticket_revision !== ticket.rev))) throw new Error("This proposal belongs to another goal or project");
      proposal = result; requestID = result.id; selected = result.id;
      acknowledged = false; acceptFailed = false; acceptedID = result.state === "accepted" ? result.goal_id : "";
    } catch (e) { error = `Could not inspect this proposal: ${String(e)}. Refresh result to try again; this never requests another model call.`; }
    finally { busy = false; }
  }
  async function propose() {
    if (!valid || busy || requestID) return;
    requestID = crypto.randomUUID();
    const request: Request = { id: requestID, project, tracker: local ? "local" : "linear", ...(ticket ? { ticket_id: ticket.id, ticket_revision: ticket.rev } : {}), title: title.trim(), outcome: outcome.trim(), acceptance: lines(acceptance), non_goals: lines(nonGoals), milestone_name: local ? "" : milestone.trim(), max_tasks: maxTasks, timeout_seconds: timeout, model: model.trim() };
    busy = true; error = "";
    try { proposal = await DaemonService.GoalPropose(request); }
    catch (e) { error = `The proposal response was not confirmed: ${String(e)}. Refresh result to inspect the saved request before deciding on another run.`; }
    finally { busy = false; }
  }
  async function accept() {
    if (!proposal || proposal.state !== "proposed" || !acknowledged || acceptFailed || busy || editing) return;
    const reviewed = proposal;
    busy = true; error = "";
    try {
      acceptedID = await DaemonService.GoalAcceptPlan(reviewed.id, reviewed.revision);
      proposal = { ...reviewed, state: "accepted" } as Proposal;
      if (active) onaccepted(acceptedID);
    } catch (e) { acceptFailed = true; error = `Acceptance was not confirmed: ${String(e)}. Refresh result and review it before another action.`; }
    finally { busy = false; }
  }
  function edited(result: Proposal) {
    if (!active) return;
    proposal = result; editing = false; acknowledged = false; acceptFailed = false; error = "";
    acceptedID = result.state === "accepted" ? result.goal_id : "";
  }
  async function newBrief() {
    if (busy || editing) return;
    proposal = null; requestID = ""; selected = ""; acknowledged = false; acceptedID = ""; acceptFailed = false; error = "";
    await tick(); titleField?.focus();
  }
</script>

<div class={lead && !open ? "-mt-12 pb-10" : "border-t border-edge pt-3"}>
  <div class={lead && !open ? "flex justify-center" : ""}><Button variant={lead && !open ? "primary" : open ? "ghost" : "secondary"} size={lead && !open ? "md" : "sm"} aria-expanded={open} disabled={editing} onclick={() => { if (!open) void show(); else open = false; }}>{open ? "Hide goal planner" : "Plan a goal"}</Button></div>
  {#if open}
    <section aria-label="Goal planner" class="mt-3 space-y-4">
      {#if ticket}
        <p class="text-sm text-ink-2">Accepting transfers {ticket.id} to a local goal in {project} and blocks other workers from taking the ticket. Execution requires separate approval.</p>
      {:else}
        <div class="flex items-end gap-2">
          <label class="min-w-0 flex-1 text-sm text-ink-2">Saved proposals
            <Select class="mt-1" bind:value={selected} disabled={busy || editing} onchange={(e) => void inspect(e.currentTarget.value)}>
              <option value="">Choose a proposal…</option>
              {#each summaries as item (item.id)}<option value={item.id}>{item.title} · {item.state}</option>{/each}
            </Select>
          </label>
          <Button icon aria-label="Refresh proposals" title="Refresh proposals" disabled={busy || editing} onclick={() => void list()}><Icon name="refresh-cw" size={14}/></Button>
        </div>
      {/if}
      {#if error}<p role="alert" class="selectable whitespace-pre-wrap break-words text-sm text-bad">{error}</p>{/if}
      {#if requestID}
        <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
          <p class="selectable break-all text-faint">Proposal ID: {requestID}</p>
          <div class="flex flex-wrap gap-2">
            <Button size="sm" disabled={busy || editing} onclick={() => void inspect(requestID)}>Refresh result</Button>
            <Button size="sm" disabled={busy || editing} onclick={() => void newBrief()}>New proposal brief</Button>
          </div>
          {#if busy}<p role="status" class="basis-full text-ink">Waiting for Lola… You can return to this proposal later.</p>{/if}
        </div>
      {:else}
        <form class="space-y-3" onsubmit={(e) => { e.preventDefault(); void propose(); }}>
          <fieldset disabled={busy || editing} class="min-w-0 space-y-4">
            <EditorLayout sideLabel="Planning options">
              <h3 class="font-semibold text-ink">Goal brief</h3>
              <label>Title<input bind:this={titleField} class={`${field} mt-1`} bind:value={title} required maxlength="240" /></label>
              <label>Desired outcome<textarea class={`${field} mt-1`} bind:value={outcome} rows="3" required maxlength="12000"></textarea></label>
              <label>Acceptance criteria<textarea class={`${field} mt-1`} bind:value={acceptance} rows="3" required placeholder="One observable result per line"></textarea></label>
              <label>Outside this goal (optional)<textarea class={`${field} mt-1`} bind:value={nonGoals} rows="2"></textarea></label>
              {#snippet side()}
                <h4 class="flex items-center gap-2 font-semibold"><Icon name="settings" size={16} class="text-accent-ink"/>Planning</h4>
                <label>Model<input class={`${field} mt-1`} bind:value={model} maxlength="200" placeholder="Agent default" /></label>
                <div class="grid grid-cols-2 gap-3">
                  <label>Max tasks<input class={`${field} mt-1 num`} type="number" min="1" max="50" required bind:value={maxTasks} /></label>
                  <label>Timeout (s)<input class={`${field} mt-1 num`} type="number" min="30" max="240" required bind:value={timeout} /></label>
                </div>
                <div class="grid gap-2 border-t border-edge pt-3">
                  <h4 class="font-medium">Tracking</h4>
                  {#if connected}
                    <label class="flex items-center gap-2"><Checkbox bind:checked={local} />Keep this goal local</label>
                  {/if}
                  {#if local}
                    <p class="text-sm text-ink-2">Lola tracks the tasks locally.</p>
                  {:else}
                    <label>Linear milestone<input class={`${field} mt-1`} bind:value={milestone} maxlength="240" placeholder="Optional new milestone" /></label>
                    <p class="text-sm text-ink-2">Publish the accepted plan to Linear before starting workers. Publication creates the milestone if named.</p>
                  {/if}
                </div>
              {/snippet}
            </EditorLayout>
            <div class="flex flex-wrap items-center gap-3 border-t border-edge pt-3">
              <Button type="submit" variant="primary" disabled={!valid || busy}>Request task proposal</Button>
              <p class="min-w-[min(100%,208px)] flex-1 text-sm text-faint">One paid model call uses committed files and workspace lessons. Requires goal mode and Docker. No workers start.</p>
            </div>
          </fieldset>
        </form>
      {/if}
      {#if proposal}
        {@const brief = proposal.input.request}
        {#snippet criteria()}
          <div class="space-y-2 text-sm">
            <h5 class="flex items-center gap-2 font-semibold"><Icon name="list-checks" size={16} class="text-accent-ink"/>Acceptance criteria</h5>
            <ol class="list-decimal space-y-1 pl-5 text-ink-2">{#each brief.acceptance as item}<li class="selectable">{item}</li>{/each}</ol>
          </div>
          {#if brief.non_goals?.length}
            <div class="space-y-2 text-sm">
              <h5 class="font-medium">Outside this goal</h5>
              <ul class="list-disc space-y-1 pl-5 text-ink-2">{#each brief.non_goals as item}<li class="selectable">{item}</li>{/each}</ul>
            </div>
          {/if}
        {/snippet}
        <div class="space-y-3 border-t border-edge pt-3 [overflow-wrap:anywhere]">
          <div class="flex flex-wrap items-baseline justify-between gap-2"><h4 class="font-medium text-ink">{brief.title}</h4><span class="text-sm text-faint">{brief.tracker === "local" ? "Local" : "Linear"} · {proposal.state} · revision {proposal.revision}</span></div>
          <p class="selectable whitespace-pre-wrap text-sm text-ink">{brief.outcome}</p>
          {#if brief.ticket_id}<p class="text-sm text-warn">Accepting transfers {brief.ticket_id} (revision {brief.ticket_revision}) to this goal and stops separate dispatch for that ticket.</p>{/if}
          {#if proposal.error}<p class="selectable whitespace-pre-wrap break-words text-sm text-warn">{proposal.error}</p>{/if}
          {#if proposal.output && !editing}
            <EditorLayout sideLabel="Goal criteria">
              <GoalPlanTasks output={proposal.output} labels={proposal.input.labels} />
              {#snippet side()}{@render criteria()}{/snippet}
            </EditorLayout>
          {:else}
            {@render criteria()}
            {#if editing}
              {#key `${proposal.id}:${proposal.revision}`}<GoalPlanEditor {proposal} onupdated={edited} oncancel={() => editing = false} />{/key}
            {/if}
          {/if}
          <Disclosure label="Sources and planning record">
            <div class="mt-3 space-y-2 text-sm">
              <p class="text-faint">Agent: {proposal.agent}. Selected committed files and lessons are retained in this record; uncommitted work was excluded.</p>
              {#each proposal.input.members as member}<p class="selectable break-words text-faint">{member.id} · {member.snapshot.target} · {member.snapshot.commit}<br />{(member.snapshot.files ?? []).map((f) => f.path).join(", ")}</p>{/each}
              {#if proposal.edits?.length}
                <h5 class="font-medium text-ink">Revision history</h5>
                <ol class="space-y-2 text-faint">{#each proposal.edits as edit}<li class="selectable break-words">Revision {edit.revision} · {edit.at}<br />{edit.request.reason}</li>{/each}</ol>
                {#if proposal.model_output}<details><summary class="cursor-pointer text-ink"><Chevron class="disclosure-chevron" />Original model proposal</summary><div class="mt-3"><GoalPlanTasks output={proposal.model_output} labels={proposal.input.labels} /></div></details>{/if}
              {/if}
              <details><summary class="cursor-pointer text-ink"><Chevron class="disclosure-chevron" />Full proposal record</summary><pre class="selectable mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-all text-xs text-faint">{JSON.stringify(proposal, null, 2)}</pre></details>
            </div>
          </Disclosure>
          {#if acceptedID}
            <p role="status" class="selectable break-words text-sm text-accent">Local goal created: {acceptedID}. {proposal.input.request.tracker === "local" ? "Review execution limits before starting workers." : "Publishing to Linear and authorizing execution are separate steps."}</p>
          {:else if proposal.state === "proposed" && !editing}
            <Button size="sm" variant="secondary" disabled={busy || acceptFailed || !proposal.output || (proposal.edits?.length ?? 0) >= 50} onclick={() => { editing = true; acknowledged = false; }}>Edit task proposal</Button>
            <label class="flex items-start gap-2 text-sm text-ink"><Checkbox bind:checked={acknowledged} disabled={busy || acceptFailed} />I reviewed the tasks, scope, acceptance coverage and open questions.</label>
            <p class="text-sm text-faint">Accepting creates a local goal and rechecks repository commits and routing. It does not authorize execution or publish issues.</p>
            <Button variant="primary" disabled={!acknowledged || busy || acceptFailed} onclick={() => void accept()}>Accept as local goal</Button>
          {/if}
        </div>
      {/if}
    </section>
  {/if}
</div>
