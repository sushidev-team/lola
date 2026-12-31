<script lang="ts">
  import Chevron from "$lib/components/Chevron.svelte";
  import { onDestroy, tick } from "svelte";
  import { DaemonService } from "@bindings/desktop";
  import type { Record as Proposal, ProposedTask, Output, EditRequest } from "@bindings/internal/goalplan";
  import { graphProblems, moveTask, removeTask, splitLines, outputSignature } from "../goalplanedit";
  import Button from "./Button.svelte";
  import Checkbox from "./Checkbox.svelte";
  import EditorLayout from "./EditorLayout.svelte";
  import Icon from "./Icon.svelte";
  import GoalPlanTasks from "./GoalPlanTasks.svelte";

  let { proposal, onupdated, oncancel }: { proposal: Proposal; onupdated: (record: Proposal) => void; oncancel: () => void } = $props();
  type TaskForm = ProposedTask & { key: string; open: boolean; acceptanceText: string; pathText: { [id: string]: string } };
  const formTask = (task: ProposedTask, index = 0): TaskForm => ({
    ...task, key: crypto.randomUUID(), open: index === 0,
    acceptanceText: (task.acceptance ?? []).join("\n"),
    pathText: Object.fromEntries(Object.entries(task.paths ?? {}).map(([id, paths]) => [id, (paths ?? []).join("\n")])),
  });
  // The enclosing planner keys this editor by proposal identity and revision.
  let tasks = $state<TaskForm[]>([]);
  let unknowns = $state("");
  let reason = $state("");
  let reviewed = $state<EditRequest | null>(null);
  let acknowledged = $state(false);
  let busy = $state(false);
  let uncertain = $state(false);
  let error = $state("");
  let discard = $state(false);
  let heading = $state<HTMLHeadingElement>();
  let active = true;
  onDestroy(() => { active = false; });
  $effect(() => {
    // Only runs when a different immutable proposal is mounted.
    tasks = (proposal.output?.tasks ?? []).map(formTask);
    unknowns = (proposal.output?.unknowns ?? []).join("\n");
  });
  const field = "mt-1 w-full min-w-0 rounded border border-edge bg-canvas px-2 py-1.5 text-ink outline-none focus:border-accent";
  const output = $derived<Output>({ tasks: tasks.map(t => ({ title: t.title.trim(), description: t.description, acceptance: splitLines(t.acceptanceText), apps: t.apps, label_ids: t.label_ids, blocked_by: t.blocked_by, covers: t.covers, paths: Object.fromEntries((t.apps ?? []).map(id => [id, splitLines(t.pathText[id] ?? "")])) })), unknowns: splitLines(unknowns) });
  const problems = $derived(graphProblems(output, proposal));
  const changed = $derived(outputSignature(output) !== outputSignature(proposal.output ?? { tasks: [] }));
  function toggle<T>(values: T[] | null | undefined, item: T, checked: boolean): T[] {
    return checked ? [...new Set([...(values ?? []), item])] : (values ?? []).filter(v => v !== item);
  }
  async function focusHeading() { await tick(); heading?.focus(); }
  function review() {
    if (!changed || problems.length || reason.trim().length < 8 || busy) return;
    reviewed = JSON.parse(JSON.stringify({ id: proposal.id, project: proposal.input.request.project, revision: proposal.revision, edit_id: crypto.randomUUID(), reason: reason.trim(), output }));
    acknowledged = false; error = ""; void focusHeading();
  }
  async function save() {
    if (!reviewed || !acknowledged || busy || uncertain) return;
    busy = true; error = "";
    try {
      const result = await DaemonService.GoalEditPlan(reviewed);
      if (active) onupdated(result);
    } catch (e) {
      uncertain = true;
      error = `The revision was not confirmed: ${String(e)}. Refresh the saved proposal before another decision. Your edit ID is retained below.`;
    } finally { busy = false; }
  }
  async function refresh() {
    if (busy) return;
    busy = true;
    try {
      const result = await DaemonService.GoalProposal(proposal.id);
      if (result.input.request.project !== proposal.input.request.project || result.id !== proposal.id || result.input.repair) throw new Error("Proposal identity changed");
      if (active) onupdated(result);
    } catch (e) { error = `Could not refresh the proposal: ${String(e)}. Refresh again when the daemon is available.`; }
    finally { busy = false; }
  }
</script>

<section aria-label="Edit task proposal" class="space-y-4 border-t border-edge pt-4">
  <div>
    <h4 bind:this={heading} tabindex="-1" class="font-medium text-ink">{reviewed ? "Review proposal revision" : "Edit task proposal"}</h4>
    <p class="mt-1 max-w-prose text-sm text-faint">{reviewed ? `Review the complete replacement for revision ${reviewed.revision}. Lola keeps the original proposal and your reason.` : "Goal criteria stay fixed. Each task needs an observable result and a writable path."}</p>
  </div>
  {#if error}<p role="alert" class="selectable whitespace-pre-wrap break-words text-sm text-bad">{error}</p>{/if}
  {#if reviewed}
    <p class="selectable break-all text-sm text-faint">Edit ID: {reviewed.edit_id}</p>
    <p class="selectable whitespace-pre-wrap break-words text-sm text-ink">Reason: {reviewed.reason}</p>
    <GoalPlanTasks output={reviewed.output} labels={proposal.input.labels} />
    <details class="text-sm"><summary class="cursor-pointer text-ink"><Chevron class="disclosure-chevron" />Compare with saved revision {proposal.revision}</summary><div class="mt-3">{#if proposal.output}<GoalPlanTasks output={proposal.output} labels={proposal.input.labels} />{/if}</div></details>
    {#if busy}<p role="status" class="text-sm text-ink">Waiting for the saved proposal…</p>{/if}
    {#if uncertain}
      <p class="max-w-prose text-sm text-faint">Refresh reads the saved revision without resending your edit.</p>
      <Button disabled={busy} onclick={() => void refresh()}>Refresh saved proposal</Button>
    {:else}
      <label class="flex items-start gap-2 text-sm text-ink"><Checkbox bind:checked={acknowledged} disabled={busy} />I reviewed this revision, including dependencies, repository scope and acceptance coverage.</label>
      <p class="max-w-prose text-sm text-faint">Saving checks repository routing without calling a model, creating issues or starting workers. Accept the goal separately.</p>
      <div class="flex flex-wrap gap-2">
        <Button variant="primary" disabled={!acknowledged || busy} onclick={() => void save()}>Save proposal revision</Button>
        <Button disabled={busy} onclick={() => { reviewed = null; acknowledged = false; void focusHeading(); }}>Back to editing</Button>
      </div>
    {/if}
  {:else}
    <form class="space-y-4" onsubmit={(e) => { e.preventDefault(); review(); }}>
      <div class="divide-y divide-edge">
        {#each tasks as task, i (task.key)}
          <details bind:open={task.open} class="py-3">
            <summary class="cursor-pointer break-words text-sm font-medium text-ink"><Chevron class="disclosure-chevron" />Task {i + 1}: {task.title || "Untitled task"}</summary>
            <div class="mt-3 [overflow-wrap:anywhere]">
              <EditorLayout sideLabel={`Task ${i+1} scope`}>
                <label>Task {i + 1} title<input class={field} bind:value={task.title} required maxlength="240" /></label>
                <label>Task {i + 1} description<textarea class={field} bind:value={task.description} rows="3" maxlength="16000"></textarea></label>
                <label>Task {i + 1} acceptance criteria<textarea class={field} bind:value={task.acceptanceText} rows="3" required placeholder="One observable result per line"></textarea></label>
                <fieldset class="min-w-0 space-y-2 text-sm">
                  <legend class="mb-2 font-medium">Covers goal criteria</legend>
                  {#each proposal.input.request.acceptance ?? [] as criterion, n}
                    <label class="flex items-start gap-2"><Checkbox checked={task.covers?.includes(n + 1)} onchange={(e) => task.covers = toggle(task.covers, n + 1, e.currentTarget.checked)} />{n + 1}. {criterion}</label>
                  {/each}
                </fieldset>
                {#if i > 0}
                  <fieldset class="min-w-0 space-y-2 text-sm">
                    <legend class="mb-2 font-medium">Depends on earlier tasks</legend>
                    {#each tasks.slice(0, i) as earlier, n}
                      <label class="flex items-start gap-2"><Checkbox checked={task.blocked_by?.includes(n + 1)} onchange={(e) => task.blocked_by = toggle(task.blocked_by, n + 1, e.currentTarget.checked)} />{n + 1}. {earlier.title || "Untitled task"}</label>
                    {/each}
                  </fieldset>
                {/if}
                {#snippet side()}
                  <fieldset class="min-w-0 space-y-3 text-sm">
                    <legend class="mb-3 flex items-center gap-2 font-semibold text-ink"><Icon name="folder" size={16} class="text-accent-ink"/>Repository scope</legend>
                    {#each proposal.input.members ?? [] as member}
                      <div class="space-y-2">
                        <label class="flex items-start gap-2"><Checkbox checked={task.apps?.includes(member.id)} onchange={(e) => task.apps = toggle(task.apps, member.id, e.currentTarget.checked)} />{member.id}</label>
                        {#if task.apps?.includes(member.id)}
                          <label class="block text-ink-2">Writable paths in {member.id}<textarea class={field} value={task.pathText[member.id] ?? ""} oninput={(e) => task.pathText[member.id] = e.currentTarget.value} rows="2" placeholder="Leave blank for read-only"></textarea></label>
                        {/if}
                        {#if proposal.input.stack}<p class="text-faint">{member.routing_labels?.length ? "Routed by " + member.routing_labels.join(", ") : "Always included"}</p>{/if}
                      </div>
                    {/each}
                    <p class="text-faint">One relative path per line. Leave blank for read-only access. Order shared writes with dependencies.</p>
                  </fieldset>
                  {#if proposal.input.labels?.length}
                    <div class="border-t border-edge pt-3">
                      <fieldset class="min-w-0 space-y-2 text-sm">
                        <legend class="mb-2 font-medium">Linear labels</legend>
                        {#each proposal.input.labels as label}
                          <label class="flex items-start gap-2"><Checkbox checked={task.label_ids?.includes(label.id)} onchange={(e) => task.label_ids = toggle(task.label_ids, label.id, e.currentTarget.checked)} />{label.group ? `${label.group}/` : ""}{label.name}</label>
                        {/each}
                        {#if proposal.input.stack}<p class="text-faint">Labels must route to exactly the selected repositories.</p>{/if}
                      </fieldset>
                    </div>
                  {/if}
                {/snippet}
              </EditorLayout>
              {#if tasks.length > 1}
                <div class="mt-3 flex flex-wrap items-center gap-2">
                  <Button size="sm" disabled={!moveTask(tasks, i, -1)} onclick={() => { tasks = moveTask(tasks, i, -1) ?? tasks; }}>Move earlier</Button>
                  <Button size="sm" disabled={!moveTask(tasks, i, 1)} onclick={() => { tasks = moveTask(tasks, i, 1) ?? tasks; }}>Move later</Button>
                  <Button size="sm" variant="danger" disabled={!removeTask(tasks, i)} onclick={() => { tasks = removeTask(tasks, i) ?? tasks; }}>Remove task</Button>
                  {#if tasks.some(t => t.blocked_by?.includes(i + 1))}
                    <p class="text-sm text-faint">Remove dependencies on this task first.</p>
                  {/if}
                </div>
              {/if}
            </div>
          </details>
        {/each}
      </div>
      <Button variant="secondary" disabled={tasks.length >= proposal.input.request.max_tasks} onclick={() => { tasks = [...tasks, formTask({ title: "", description: "", acceptance: [], covers: [], apps: [], paths: {} })]; }}><Icon name="plus" size={14} />Add task</Button>
      <div class="grid gap-4 border-t border-edge pt-4 [grid-template-columns:repeat(auto-fit,minmax(min(100%,260px),1fr))]">
        <label>Open questions<textarea class={field} bind:value={unknowns} rows="3" placeholder="One per line, up to 20"></textarea></label>
        <label>Reason for this revision<textarea class={field} bind:value={reason} rows="3" required minlength="8" maxlength="2000" placeholder="At least 8 characters"></textarea></label>
      </div>
      {#if problems.length}<div class="text-sm text-warn"><p>Resolve before review</p><ul class="mt-1 list-disc pl-5">{#each problems as problem}<li>{problem}</li>{/each}</ul></div>{/if}
      {#if discard}
        <p class="text-sm text-warn">Discard your unsaved task changes?</p>
        <div class="flex flex-wrap gap-2"><Button variant="danger" onclick={oncancel}>Discard changes</Button><Button onclick={() => discard = false}>Keep editing</Button></div>
      {:else}
        {#if !changed}<p class="text-sm text-faint">Change a task or open question to create a revision.</p>{/if}
        <div class="flex flex-wrap gap-2"><Button type="submit" variant="primary" disabled={!changed || problems.length > 0 || reason.trim().length < 8}>Review revision</Button><Button onclick={() => discard = true}>Cancel editing</Button></div>
      {/if}
    </form>
  {/if}
</section>
