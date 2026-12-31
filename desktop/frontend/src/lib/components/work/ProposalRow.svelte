<script lang="ts">
  import { onDestroy } from "svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { work, projectNames } from "$lib/work.svelte";
  import type { LinearPreview, WorkProposal } from "$lib/work";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import LinearMark from "../LinearMark.svelte";
  import WorkAnswer from "./WorkAnswer.svelte";
  import { shortText, taskExcerpt } from "./workAnswers";

  let { proposal, showProject=true, showEvidence=false }: {
    proposal: WorkProposal;
    showProject?: boolean;
    showEvidence?: boolean;
  } = $props();

  const {manager, allowed, similar, quick} = $derived(work.proposalStatus(proposal));
  const locked = $derived(!!work.saving || !!work.readError || !manager || !!proposal.publishing);
  const saving = $derived(work.savingProposal===proposal.id ? work.saving : "");
  const task = $derived({project:proposal.project,title:proposal.title,brief:proposal.brief,criteria:proposal.criteria});
  const detailsId = $props.id();
  let open = $state(false);
  let tab = $state<"brief" | "criteria" | "evidence">("brief");
  let full = $state(false);
  const excerpt = $derived(taskExcerpt(proposal[tab] || ""));
  const panels = [
    {key:"brief",label:"Brief"},
    {key:"criteria",label:"Criteria"},
    {key:"evidence",label:"Evidence"},
  ] as const;
  let preview = $state<LinearPreview>();
  let disposed = false;
  onDestroy(()=>{ disposed=true; });

  async function checkLinear() {
    if (!manager || !allowed || locked || proposal.issueId) return;
    const original=proposal, rev=manager.rev, fields=task;
    const view=await work.previewLinear(original.id,original.manager,rev,fields);
    if (!view || disposed || confirm.request || manager?.rev!==rev || proposal.id!==original.id) return;
    preview=view;
    confirm.ask({
      title:"Create Linear issue?", body:"",
      review:{content:linearReview,width:"580px"},
      confirmLabel:"Create Linear issue", confirmVariant:"primary",
      onConfirm:()=>void work.decideProposal(original,rev,{op:"publishProposal",task:fields,review:view.review}),
    });
  }
</script>

{#snippet linearReview()}
  {#if preview}
    <div>
      <p class="font-medium text-accent-ink">{preview.team} · {preview.project || "No project"} · Team defaults</p>
      <p class="mt-1 text-sm text-ink-2">Only this title and description go to Linear. Existing polls may start work.</p>
    </div>
    <div class="select-text border-t border-edge pt-4">
      <h3 class="font-semibold">{preview.title}</h3>
      <p class="mt-2 whitespace-pre-wrap text-prose text-ink-2">{preview.description}</p>
    </div>
  {/if}
{/snippet}

<div class="@container min-w-0 [overflow-wrap:anywhere]">
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
    <div class="flex min-w-0 flex-1 basis-56 items-start gap-1">
      <Button icon size="xs" class="mt-0.5" aria-controls={detailsId} aria-expanded={open}
        title={open ? "Hide details" : "Show details"} aria-label={(open ? "Hide" : "Show")+" details for "+proposal.title}
        onclick={()=>open=!open}>
        <Icon name={open ? "chevron-down" : "chevron-right"} size={14}/>
      </Button>
      <div class="min-w-0 flex-1">
        <Button block variant="bare" class="h-auto! justify-start! px-0! py-1! text-left font-medium whitespace-normal! text-ink! enabled:hover:text-accent-ink!"
          aria-label={"Review task · "+proposal.title} title="Review and edit task" onclick={()=>work.reviewProposal(proposal)}>
          <span class="min-w-0">{proposal.title}</span>
        </Button>
        {#if showProject}<p class="text-sm text-ink-2">{projectNames([proposal.project])}</p>{/if}
        {#if proposal.issueId}
          <p class="text-sm text-orange">Linear creation unconfirmed. Review before retrying.</p>
        {:else if !allowed}
          <p class="text-sm text-orange">{manager?.paused ? "Manager paused" : "Review project access"}</p>
        {:else if similar}
          <p class="text-sm text-orange">Similar ticket · {similar.id}</p>
        {:else if showEvidence && !open}
          <p class="truncate text-sm text-ink-2">{shortText(proposal.evidence || "")}</p>
        {/if}
      </div>
    </div>
    <div class="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1">
      {#if quick}
        <Button variant="accent" size="sm" disabled={locked} loading={saving==="acceptProposal"}
          aria-label={"Add to Lola · "+proposal.title} title="Add to To do. No worker starts."
          onclick={()=>manager && work.decideProposal(proposal,manager.rev,{op:"acceptProposal",task})}>
          <Icon name="check" size={14}/>Add to Lola
        </Button>
        <Button icon size="sm" class="text-ink-2! enabled:hover:text-ink!" disabled={locked} loading={saving==="previewProposal" || saving==="publishProposal"}
          aria-label={"Preview Linear issue · "+proposal.title} title="Preview Linear issue" onclick={checkLinear}>
          <LinearMark/>
        </Button>
      {:else}
        <Button variant="secondary" disabled={locked} onclick={()=>work.reviewProposal(proposal)}>Review<Icon name="chevron-right" size={13}/></Button>
      {/if}
      <Button icon variant="danger" disabled={locked} loading={saving==="dismissProposal"}
        aria-label={"Dismiss proposal · "+proposal.title} title="Dismiss proposal"
        onclick={()=>manager && work.dismissProposal(proposal,manager.rev)}><Icon name="x" size={15}/></Button>
    </div>
  </div>
  <div id={detailsId} hidden={!open}>
    {#if open}
      <div class="ml-1 mt-1.5 @min-[400px]:ml-7">
        <div class="flex flex-wrap items-center gap-1">
          <div class="flex flex-wrap items-center gap-0.5" role="group" aria-label="Task details">
            {#each panels as part}
              <Button size="xs" selected={tab===part.key} aria-pressed={tab===part.key}
                onclick={()=>{tab=part.key;full=false;}}>{part.label}</Button>
            {/each}
          </div>
          <Button class="ml-auto" variant="accent" size="xs" disabled={!!work.saving}
            aria-label={"Review and edit · "+proposal.title} onclick={()=>work.reviewProposal(proposal)}>
            <Icon name="pencil" size={13}/>Edit
          </Button>
        </div>
        <div class="mt-2 mb-1 text-ink-2">
          {#if excerpt && !full}
            <p class="select-text">{excerpt}</p>
          {:else}
            <WorkAnswer text={proposal[tab]} compact/>
          {/if}
          {#if excerpt}
            <Button class="-ml-1.5 mt-1" variant="accent" size="xs" aria-expanded={full} onclick={()=>full=!full}>
              {full ? "Show less" : "Show full "+tab}<Icon name={full ? "chevron-up" : "chevron-down"} size={13}/>
            </Button>
          {/if}
        </div>
      </div>
    {/if}
  </div>
</div>
