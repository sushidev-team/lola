<script lang="ts">
  import { untrack } from "svelte";
  import { work, managerAllows } from "$lib/work.svelte";
  import { store } from "$lib/store.svelte";
  import Button from "../Button.svelte";
  import EditorLayout from "../EditorLayout.svelte";
  import Icon from "../Icon.svelte";
  import HelpText from "../HelpText.svelte";
  import Checkbox from "../Checkbox.svelte";
  import Select from "../Select.svelte";
  import AssigneeAvatar from "./AssigneeAvatar.svelte";
  import TicketLabels from "./TicketLabels.svelte";
  import { ruleHint } from "./ticketRules";
  import WorkProjects from "./WorkProjects.svelte";

  const initial = untrack(() => work.ticket);
  const seed = untrack(() => work.seed);
  const parent = untrack(() => work.data.tickets.find(t => t.id === (initial?.parent || seed.parent)));
  let workflow = $state("");
  let title = $state(initial?.title || seed.title || "");
  let manager = $state(initial?.manager ?? parent?.manager ?? seed.manager ?? untrack(() => work.manager?.id) ?? "");
  let brief = $state(initial?.brief || seed.brief || "");
  let criteria = $state(initial?.criteria ?? seed.criteria ?? "");
  let link = $state(initial?.link || seed.link || "");
  let projects = $state(initial?.projects.slice() ?? seed.projects?.slice() ?? (parent?.projects.length === 1 ? parent.projects.slice() : []));
  let after = $state(initial?.after.slice() ?? []);
  let priority = $state(initial?.priority ?? 0);
  let labels = $state(initial?.labels.slice() ?? []);
  let manualOnly=$state(initial?.manualOnly ?? false);
  let agent = $state(initial?.agent ?? "");
  let limit = $state(initial?.limit || 4);
  const siblings = $derived(parent ? work.data.tickets.filter(t => t.parent === parent.id && t.id !== initial?.id) : []);
  const owner = $derived(work.data.managers.find(m => m.id === manager));
  const canAutomate=$derived(!workflow && !parent && !link.trim() && !initial?.attempts && owner?.ticketRules?.length);
  const automationHint=$derived(canAutomate && !manualOnly ? ruleHint(owner,{projects,labels,agent}) : "");
  const allowed = $derived(parent ? parent.projects : owner ? store.projects.filter(p => managerAllows(owner, p)).map(p => p.name) : undefined);
  const duplicate = $derived(work.data.tickets.find(t => t.id !== initial?.id && ((title.trim() && title.trim().toLowerCase() === t.title.toLowerCase()) || (link.trim() && link.trim() === t.link))));
  function draftState() {
    return JSON.stringify([workflow,title,manager,brief,criteria,link,projects,after,priority,labels,agent,limit,manualOnly]);
  }
  const baseline = untrack(draftState);
  $effect(() => work.onEdit(() => draftState() === baseline ? undefined : {
    title:"Discard ticket changes?", subject:title || "New ticket",
    body:"Your edits to this ticket haven’t been saved.",
    confirmLabel:"Discard changes",
  }));
  async function submit(e: SubmitEvent) {
    e.preventDefault();
    const ids = new Set(work.data.tickets.map(t => t.id));
    const saved = await work.change({ op:workflow ? "workflow" : "ticket", text:workflow || undefined, ticket:{
      id:initial?.id, rev:initial?.rev, manager, projects, title, brief, criteria, link, agent, priority,
      parent:parent?.id, after, labels, manualOnly:!workflow && !parent && manualOnly || undefined, limit:parent ? undefined : limit,
    }});
    if (saved && work.page === "edit") {
      const t = work.data.tickets.find(t => initial ? t.id === initial.id : !ids.has(t.id) && t.title === title.trim());
      if (t) work.open(t); else work.go("tickets");
    }
  }
</script>

<form class="work-form" onsubmit={submit}>
  <EditorLayout sideLabel="Ticket settings">
    {#if parent}<p class="text-ink-2">Part of {parent.id} · {parent.title}</p>{/if}
    {#if !initial && !parent}
      <div class="grid gap-1.5">
        <label>Workflow
          <Select bind:value={workflow}>
            <option value="">Single ticket</option>
            <option value="compare">Compare Claude and Codex locally</option>
            <option value="verify">Implement, then verify</option>
            <option value="parallel">Parallel changes across repositories</option>
          </Select>
        </label>
        {#if workflow}
          <p class="text-sm text-ink-2">{workflow === "compare" ? "Choose one repository. Review both attempts and choose one." : workflow === "verify" ? "Choose one repository. A second worker can verify the accepted implementation." : "Choose two to four repositories. Each gets a draft. Verify integration on the parent ticket."}</p>
        {/if}
      </div>
    {/if}
    <label>Title<input required maxlength="240" bind:value={title} placeholder="What needs to change?" /></label>
    {#if duplicate}
      <div class="flex items-center gap-2 text-ink-2">Similar ticket <Button variant="accent" onclick={() => work.visit("ticket",duplicate.manager,duplicate.id)}>{duplicate.id} · Open existing</Button></div>
    {/if}
    <label>Brief<textarea rows="6" maxlength="8000" bind:value={brief} placeholder="Describe the outcome and constraints."></textarea></label>
    <label>Acceptance criteria<textarea rows="4" maxlength="4000" bind:value={criteria} placeholder="How should this be verified?"></textarea></label>
    <div class="grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,190px),1fr))]">
      <TicketLabels label="Labels" bind:labels/>
      <div class="grid gap-1.5">
        <label>Reference<input placeholder="Issue, PR or session" bind:value={link} /></label>
        {#if link.trim().startsWith("linear:")}
          <p class="text-sm text-orange">This ticket follows a Linear issue. Link its existing session or clear the reference to run a separate worker.</p>
        {/if}
      </div>
    </div>
    {#snippet side()}
      <h3 class="flex items-center gap-2 font-semibold"><Icon name="layers" size={16} class="text-accent-ink"/>Assignment</h3>
      {#if !parent}
        <label for="ticket-assignee">Assignee
          <span class="mt-1.5 flex min-w-0 items-center gap-2">
            <AssigneeAvatar manager={owner} size={20}/>
            <Select id="ticket-assignee" class="min-w-0 flex-1 [&_select]:mt-0!" bind:value={manager} disabled={!!(initial?.sessions.length || work.children.length)}>
            <option value="" disabled>Choose assignee</option>
              {#each work.data.managers as m (m.id)}<option value={m.id}>{m.name}</option>{/each}
            </Select>
          </span>
        </label>
      {/if}
      <div class="grid grid-cols-1 gap-1.5">
        <WorkProjects label="Projects" {allowed} bind:selected={projects} />
        {#if !workflow && projects.length !== 1}
          <p class="text-sm text-faint">Use one repository per worker. Add subtasks for more.</p>
        {/if}
      </div>
      <div class="grid gap-3 border-t border-edge pt-4">
        <h3 class="flex items-center gap-2 font-semibold"><Icon name="sliders-horizontal" size={16} class="text-accent-ink"/>Execution</h3>
        <label>Worker
          <Select bind:value={agent}><option value="">Project default</option><option value="claude">Claude</option><option value="codex">Codex</option><option value="opencode">OpenCode</option></Select>
        </label>
        {#if canAutomate}
          {#if !initial}
            <label class="flex items-center gap-2">
              <Checkbox bind:checked={manualOnly}/>Start manually only
            </label>
          {/if}
          {#if automationHint}
            <p class="text-sm text-orange">{automationHint}</p>
          {/if}
        {/if}
        <div class="grid grid-cols-1 gap-3" class:pair={!parent}>
          <label>Priority
            <Select bind:value={priority}><option value={0}>Normal</option><option value={1}>High</option><option value={2}>Urgent</option></Select>
          </label>
          {#if !parent}
            <div>
              <div class="flex h-[18px] items-center gap-1"><label for="ticket-limit">Launches</label><HelpText label="Launches" detail="Maximum launches for this ticket, including retries."/></div>
              <input id="ticket-limit" type="number" min="1" max="16" required bind:value={limit}/>
            </div>
          {/if}
        </div>
      </div>
      {#if siblings.length}
        <fieldset class="space-y-1">
          <legend>Wait for</legend>
          {#each siblings as t (t.id)}
            <label class="flex items-center gap-2">
              <Checkbox checked={after.includes(t.id)} onchange={() => after = after.includes(t.id) ? after.filter(a => a !== t.id) : [...after,t.id]} />
              <span>{t.id} · {t.title}</span>
            </label>
          {/each}
        </fieldset>
      {/if}
    {/snippet}
  </EditorLayout>
  <div class="sticky bottom-0 flex flex-wrap items-center gap-2 border-t border-edge bg-canvas py-3">
    <Button type="submit" variant="primary" size="md" loading={work.saving === "ticket"} disabled={!!work.saving || !title.trim() || !manager}>{initial ? "Save changes" : workflow ? "Create draft plan" : "Create ticket"}</Button>
    <Button disabled={!!work.saving} onclick={() => work.closeEditor()}>Cancel</Button>
  </div>
</form>

<style>
  .pair { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
</style>
