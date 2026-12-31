<script lang="ts">
  import { work } from "$lib/work.svelte";
  import { exactTime } from "$lib/time";
  import type { WorkEvent } from "$lib/work";
  import ManagerPortrait from "./ManagerPortrait.svelte";
  import Button from "../Button.svelte";
  import Select from "../Select.svelte";
  import Chevron from "../Chevron.svelte";
  import ProposalGroup from "./ProposalGroup.svelte";
  import WorkAnswer from "./WorkAnswer.svelte";
  import ResearchSources from "./ResearchSources.svelte";
  let filter=$state("");
  let count=$state(20);
  const managers=$derived(new Map(work.data.managers.map(m=>[m.id,m])));
  const reports=$derived(work.data.events.filter(e=>e.kind==="reply" && e.reportId).reverse());
  const key=(e:WorkEvent)=>JSON.stringify([e.manager,e.reportName]);
  const names=$derived(new Map(work.data.events.filter(e=>e.run).map(e=>[e.id,e.run])));
  // Replies use an empty key for the primary routine even after a rename.
  // Show its name at run time, with the most recent name in the filter.
  function label(e:WorkEvent) {
    const name=managers.get(e.manager)?.name || "Former manager";
    const report=e.reportName || names.get(e.reportId!) || "Manager report";
    return name===report ? name : name+" · "+report;
  }
  const options=$derived.by(()=>{
    const labels=new Map<string,string>();
    for(const e of reports) if(!labels.has(key(e))) labels.set(key(e),label(e));
    return labels;
  });
  const visible=$derived(reports.filter(e=>!filter || key(e)===filter));
  const page=$derived(visible.slice(0,count));
  const lastSettings=$derived.by(()=>{
    const ids=new Map<string,number>();
    for(const e of work.data.events) if(e.kind==="status" && e.text==="Manager settings saved") ids.set(e.manager,e.id);
    return ids;
  });
</script>

<section class="max-w-[800px] [overflow-wrap:anywhere]">
  {#if options.size>1}
    <label class="mb-4 grid max-w-sm gap-1 text-sm text-ink-2">Automation
      <Select bind:value={filter} onchange={()=>count=20}>
        <option value="">All automations</option>
        {#each options as [id,title]}<option value={id}>{title}</option>{/each}
      </Select>
    </label>
  {/if}
  {#each page as e,i (e.id)}
    {@const manager=managers.get(e.manager)}
    {@const pending=work.proposals.filter(p=>p.replyId===e.id)}
    <details open={i===0} class="min-w-0 border-b border-edge py-2">
      <summary class="flex cursor-pointer flex-wrap items-center gap-2">
        <Chevron class="disclosure-chevron"/>
        <ManagerPortrait {manager} fallback="file-text"/>
        <span class="min-w-0 flex-1 basis-44 font-medium">{label(e)}</span>
        {#if pending.length}<span class="text-sm text-orange">{pending.length} to review</span>{/if}
        <time datetime={e.at} class="ml-auto text-sm text-faint">{exactTime(e.at)}</time>
      </summary>
      <div class="mt-3 min-w-0 pb-1 pl-5 @min-[540px]:pl-16">
        <WorkAnswer text={e.text} findings={e.findings}/>
        {#if e.findings?.length}<ResearchSources findings={e.findings} expanded={i===0 && e.findings.length<=2}/>{/if}
        {#if pending.length}<ProposalGroup items={pending}/>{/if}
        <div class="mt-3 flex flex-wrap gap-2">
          {#if manager && !manager.paused && e.reportOnly && !pending.length && e.id>(lastSettings.get(e.manager)??0)}
            <Button variant="secondary" disabled={manager.busy || !!work.saving || !!work.readError}
              title="Use one model call to propose follow-ups for this report"
              onclick={()=>work.change({op:"propose",managerId:e.manager,rev:manager.rev,replyId:e.id})}>Propose follow-ups</Button>
          {/if}
          {#if manager}<Button variant="accent" onclick={()=>work.openConversation(e.manager, e.id)}>Open conversation</Button>{/if}
        </div>
      </div>
    </details>
  {:else}
    <p class="text-ink-2">Completed reports will appear here. Run an automation once to see its findings.</p>
  {/each}
  {#if visible.length>count}<Button class="mt-3" onclick={()=>count+=20}>Earlier reports</Button>{/if}
</section>
