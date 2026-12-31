<script lang="ts">
  import { untrack } from "svelte";
  import { store } from "$lib/store.svelte";
  import { work, managerAllows, projectNames } from "$lib/work.svelte";
  import type { LinearPreview, WorkManager, WorkProposal } from "$lib/work";
  import { exactTime } from "$lib/time";
  import WorkAnswer from "./WorkAnswer.svelte";
  import ResearchSources from "./ResearchSources.svelte";
  import Button from "../Button.svelte";
  import ManagerPortrait from "./ManagerPortrait.svelte";
  import EditorLayout from "../EditorLayout.svelte";
  import Chevron from "../Chevron.svelte";
  import Icon from "../Icon.svelte";
  import { ruleHint } from "./ticketRules";
  import Select from "../Select.svelte";

  let { proposal, manager }: { proposal:WorkProposal; manager:WorkManager } = $props();
  const initial = untrack(() => proposal);
  const rev = untrack(() => manager.rev);
  let title = $state(initial.title);
  let brief = $state(initial.brief);
  let criteria = $state(initial.criteria);
  let project = $state(initial.project);
  let preview = $state<LinearPreview>();
  const task = $derived({project, title, brief, criteria});
  const automation = $derived(ruleHint(manager,{projects:[project],labels:[],agent:""}));
  const options = $derived(store.projects.filter(p => p.kind!=="stack" && managerAllows(manager,p)));
  const stale = $derived(manager.rev !== rev);
  const locked = $derived(!!work.saving || !!work.readError || stale);
  const blocked = $derived(locked || manager.paused || !title.trim() || !brief.trim() || !criteria.trim() || !project);
  const similar = $derived(work.data.tickets.find(t => t.projects.includes(project) && t.title.toLowerCase()===title.trim().toLowerCase()));
  const failure = $derived(work.data.events.findLast(e => e.proposalId === initial.id && e.kind === "error"));
  const source = $derived(work.data.events.find(e=>e.id===initial.replyId && e.manager===initial.manager && e.kind==="reply"));
  $effect(() => {
    if (preview) return work.onBack("proposal", () => { preview=undefined; });
  });
  $effect(() => work.onEdit(() => {
    if (project===initial.project && title===initial.title && brief===initial.brief && criteria===initial.criteria) return;
    return {
      title:"Discard proposal edits?", subject:initial.title,
      body:"The original suggestion will stay in Needs you.", confirmLabel:"Discard edits",
    };
  }));
  async function publish() {
    if (!preview) return;
    if (!await work.decideProposal(initial,rev,{op:"publishProposal",task,review:preview.review})) preview=undefined;
  }
  async function checkLinear() {
    preview = await work.previewLinear(initial.id, initial.manager, rev, task);
  }
</script>

<div class="mx-auto w-full max-w-[1160px] p-5 [overflow-wrap:anywhere]">
  <div class="mb-4 flex min-w-0 items-center gap-2">
    <ManagerPortrait {manager} size={38}/>
    <div class="min-w-0">
      <p class="truncate font-medium">{manager.name}</p>
      <p class="text-sm text-faint">{initial.source} · {exactTime(initial.at)}</p>
    </div>
  </div>
  {#if stale}
    <p class="mb-3 text-orange">The manager settings changed. Reopen this proposal from Needs you.</p>
  {:else if manager.paused}
    <p class="mb-3 text-orange">Resume this manager before creating a task.</p>
  {/if}
  {#if failure && !preview}
    <p class="mb-4 select-text text-orange">{failure.text}</p>
  {/if}
  {#if initial.issueId}
    <p class="mb-4 select-text text-orange">Linear creation is unconfirmed. Retry to check the same issue before creating it. Issue ID {initial.issueId}</p>
  {/if}
  {#if preview}
    <div class="mx-auto max-w-[720px]">
    <h2 class="text-xl font-semibold">Confirm Linear issue</h2>
    <p class="mt-2 text-ink-2">{preview.team} · {preview.project || "No project"} · Team defaults</p>
    <section class="my-4 select-text rounded-lg border border-edge bg-panel p-4">
      <h3 class="font-semibold">{preview.title}</h3>
      <p class="mt-3 whitespace-pre-wrap text-prose text-ink-2">{preview.description}</p>
    </section>
    <p class="mb-4 text-ink-2">Only the title and description above go to Linear. Existing polls may pick up the issue and start work.</p>
    <div class="flex flex-wrap gap-2">
      <Button variant="primary" size="md" disabled={blocked} loading={work.saving==="publishProposal"} onclick={publish}>{initial.issueId ? "Check and retry creation" : "Create Linear issue"}</Button>
      <Button disabled={!!work.saving} onclick={()=>preview=undefined}>Back to proposal</Button>
    </div>
    </div>
  {:else}
    <EditorLayout sideLabel="Proposal evidence">
      <div class="work-form">
        <label>Repository
          <Select bind:value={project} disabled={!!initial.issueId || !!work.saving}>
            {#if !options.some(p=>p.name===initial.project)}<option value={initial.project}>{projectNames([initial.project])}</option>{/if}
            {#each options as p (p.name)}<option value={p.name}>{store.displayNameFor(p.name)}</option>{/each}
          </Select>
        </label>
        <label>Title<input required maxlength="240" bind:value={title} disabled={!!initial.issueId || !!work.saving}/></label>
        {#if similar}
          <p class="text-orange">Similar ticket <Button variant="accent" onclick={()=>similar && work.visit("ticket",similar.manager,similar.id)}>Open {similar.id}</Button></p>
        {/if}
        <label>Brief<textarea required maxlength="8000" rows="6" bind:value={brief} disabled={!!initial.issueId || !!work.saving}></textarea></label>
        <label>Acceptance criteria<textarea required maxlength="4000" rows="4" bind:value={criteria} disabled={!!initial.issueId || !!work.saving}></textarea></label>
      </div>
      {#snippet side()}
        <div class="select-text">
          <h2 class="mb-3 flex items-center gap-2 font-semibold"><Icon name="file-text" size={16} class="text-accent-ink"/>Why this task?</h2>
          <WorkAnswer text={initial.evidence} findings={source?.findings} compact/>
          {#if source}
            <details class="mt-2">
              <summary class="cursor-pointer text-sm text-accent-ink"><Chevron class="disclosure-chevron" />Original manager report</summary>
              <div class="mt-2"><WorkAnswer text={source.text} findings={source.findings} compact/></div>
            </details>
            {#if source.findings?.length}<ResearchSources findings={source.findings}/>{/if}
          {/if}
        </div>
      {/snippet}
    </EditorLayout>
    <div class="sticky bottom-0 mt-4 border-t border-edge bg-canvas py-3">
      {#if automation && !initial.issueId}<p class="mb-2 text-sm text-orange">{automation}</p>{/if}
      <div class="flex flex-wrap items-center gap-2">
          {#if !initial.issueId}
            <Button size="md" variant="primary" disabled={blocked} loading={work.saving==="acceptProposal"} onclick={()=>work.decideProposal(initial,rev,{op:"acceptProposal",task})}>Add to Lola</Button>
          {/if}
          <Button size="md" variant="secondary" disabled={blocked} loading={work.saving==="previewProposal"} onclick={checkLinear}>Preview Linear issue</Button>
          <Button variant="danger" class="ml-auto" disabled={locked} onclick={()=>work.dismissProposal(initial,rev)}>Dismiss</Button>
      </div>
    </div>
  {/if}
</div>
