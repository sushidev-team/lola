<script lang="ts">
  import type { RunSummary } from "./automations";
  import { agentName } from "$lib/ssh";
  import Icon from "../Icon.svelte";

  let { runs, dailyRuns, workerCap, paused, held, manager, withRules=false }: {
    runs: RunSummary[];
    dailyRuns: number;
    workerCap: number;
    paused: boolean;
    held: string[];
    manager: string;
    withRules?: boolean;
  } = $props();

  const single = $derived(runs.length === 1 ? runs[0] : undefined);
  const linear = $derived(runs.some(r=>r.output==="linear"));
  const lola = $derived(runs.some(r=>r.output==="lola"));
  const workers = $derived(runs.some(r=>r.worker));
  const web = $derived(runs.some(r=>r.web));
  const dependencies = $derived(runs.some(r=>r.dependabot));
</script>

{#snippet limit()}
  <div class="fact">
    <dt><Icon name="activity" size={15}/>Daily limit</dt>
    <dd>
      {dailyRuns ? dailyRuns+" automatic run"+(dailyRuns===1 ? "" : "s") : "No daily limit"}
      {#if !single && dailyRuns}<p class="hint">Shared across these automations.</p>{/if}
    </dd>
  </div>
  {#if workers}
    <div class="fact">
      <dt><Icon name="cpu" size={15}/>Max workers</dt>
      <dd>{workerCap} at a time across this manager’s automations</dd>
    </div>
  {/if}
{/snippet}

{#snippet outcome(run:RunSummary)}
  {@const direct = run.output==="lola" || run.output==="linear" || !!run.worker}
  <div class="result" class:direct class:review={run.output==="review"}>
    {run.result}
  </div>
  {#if run.target}<p class="target">{run.target}</p>{/if}
  {#if run.ticketLabels?.length}
    <div class="mt-1 flex flex-wrap gap-1">
      {#each run.ticketLabels as label}<span class="max-w-full rounded-full bg-sel px-2 py-0.5 text-sm text-ink-2 [overflow-wrap:anywhere]">{label}</span>{/each}
    </div>
  {/if}
  {#if run.worker}
    {@const worker=run.worker}
    <div class="worker">
      <p>{worker.project} · {agentName(worker.agent)} · {worker.sandboxed ? "Docker" : "Host"}</p>
      <p class="branch"><Icon name="git-branch" size={14}/><span>{worker.repo ? worker.repo+" · " : ""}{worker.branch}</span></p>
      {#if worker.severity}
        <p>{worker.severity} · Open alerts with a fix</p>
        <p class="hint">One PR per run for manifests and lockfiles only. {run.output==="merge" ? "Lola can merge it after checks pass." : "You decide when to merge."}</p>
      {:else}
        <p class="hint">Up to four tasks per run. Local changes only.</p>
      {/if}
    </div>
  {/if}
  {#if single}
    {#if run.output==="review"}<p class="hint">You choose which tasks to create in Lola or Linear.</p>
    {:else if run.output==="plan"}<p class="hint">Review subtasks in Lola before starting work.</p>
    {:else if !run.output}<p class="hint">Find reports in Results and manager chat.</p>{/if}
  {/if}
{/snippet}

<div class="review-body">
  {#if paused || held.length}
    <div class="notice">
      <Icon name="circle-pause" size={16}/>
      <div>
        {#if paused}<p>This manager is paused. Resume it to start automatic runs.</p>{/if}
        {#if held.length}<p>Waiting for access · {held.join(", ")}</p>{/if}
      </div>
    </div>
  {/if}
  {#if linear || lola || workers}
    <div class="notice warning">
      <Icon name="triangle-alert" size={16}/>
      <div>
        {#if workers}
          <p>Workers start without review and use each project’s tools and permissions.</p>
          <p>Agent usage may incur charges. Preview run creates no tickets or workers.</p>
        {/if}
        {#if linear || lola}<p>Automatic creation allows up to four tasks per run without review.</p>{/if}
        {#if linear}<p>Linear issues may share sensitive information and start workers.</p>{/if}
        {#if lola}<p>Matching ticket rules can start work automatically.</p>{/if}
      </div>
    </div>
  {/if}

  {#if single}
    <dl class="facts">
      {#if withRules || workers || ((linear || lola) && manager !== single.title)}
        <div class="fact"><dt><Icon name="layers" size={15}/>Automation</dt><dd>{single.title}</dd></div>
      {/if}
      <div class="fact"><dt><Icon name="clock" size={15}/>Trigger</dt><dd class="num">{single.trigger}</dd></div>
      {#if !withRules}{@render limit()}{/if}
      <div class="fact">
        <dt><Icon name={single.output==="review" ? "inbox" : single.output ? "list-checks" : "file-text"} size={15}/>Results</dt>
        <dd>{@render outcome(single)}</dd>
      </div>
    </dl>
  {:else}
    <ul class="runs" aria-label="Automatic runs">
      {#each runs as run}
        <li class:with-worker={!!run.worker}>
          <div>
            <p class="font-medium">{run.title}</p>
            <p class="hint num">{run.trigger}</p>
            {#if run.web || run.dependabot}
              <p class="inputs">
                {#if run.web}<span><Icon name="globe" size={13}/>Web search</span>{/if}
                {#if run.dependabot}<span><Icon name="shield-check" size={13}/>Dependency alerts</span>{/if}
              </p>
            {/if}
          </div>
          <div class="destination">{@render outcome(run)}</div>
        </li>
      {/each}
    </ul>
    {#if !withRules}<dl class="facts">{@render limit()}</dl>{/if}
  {/if}

  {#if web || dependencies}
    <div class="sources">
      {#if web}
        <div class="notice">
          <Icon name="globe" size={16}/>
          <div>
            <p class="font-medium">Web search</p>
            <p class="hint">A separate agent call may search using your prompt and saved names.</p>
          </div>
        </div>
      {/if}
      {#if dependencies}
        <div class="notice">
          <Icon name="shield-check" size={16}/>
          <div>
            <p class="font-medium">Dependency alerts</p>
            <p class="hint">The agent receives open alerts from GitHub Dependabot.</p>
          </div>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .review-body {
    container-type:inline-size;
    display:grid;
    gap:18px;
    min-width:0;
    font-size:13px;
    line-height:1.5;
    color:var(--color-ink);
  }
  .facts, .sources { display:grid; gap:12px; }
  .fact { display:grid; grid-template-columns:124px minmax(0,1fr); gap:8px; }
  .fact dt { display:flex; align-items:center; gap:9px; color:var(--color-ink-2); align-self:start; }
  .fact dd { font-weight:500; }
  .result { font-weight:500; }
  .result.review { color:var(--color-accent-ink); }
  .result.direct, .warning :global(svg) { color:var(--color-orange); }
  .hint, .target { color:var(--color-ink-2); font-weight:400; margin-top:2px; }
  .hint { font-size:12px; text-wrap:pretty; }
  .notice { display:flex; gap:9px; align-items:start; }
  .notice :global(svg) { margin-top:2px; flex:none; }
  .notice:not(.warning) :global(svg) { color:var(--color-ink-2); }
  .warning { background:color-mix(in srgb,var(--color-orange) 9%,transparent); border-radius:8px; padding:10px 12px; }
  .warning p:first-child { font-weight:500; }
  .warning p + p { color:var(--color-ink-2); margin-top:4px; }
  .sources { padding-top:16px; border-top:1px solid var(--color-edge); }
  .runs li { display:grid; grid-template-columns:minmax(0,1fr) minmax(0,42%); gap:12px; border-bottom:1px solid var(--color-edge); padding:12px 0; }
  .runs li:first-child { padding-top:0; }
  .destination { text-align:right; }
  .worker { margin-top:5px; font-weight:400; display:grid; gap:3px; }
  .branch { display:inline-flex; align-items:baseline; gap:5px; color:var(--color-ink-2); }
  .branch :global(svg) { align-self:flex-start; margin-top:2px; }
  .runs li.with-worker { grid-template-columns:minmax(0,39%) minmax(0,1fr); }
  .with-worker .destination { text-align:left; }
  .inputs, .inputs span { display:flex; align-items:center; gap:5px; }
  .inputs { flex-wrap:wrap; gap:4px 12px; margin-top:5px; color:var(--color-ink-2); font-size:12px; }
  @container (max-width:400px) {
    .runs li, .runs li.with-worker { grid-template-columns:minmax(0,1fr); gap:6px; }
    .destination { text-align:left; }
    .fact { grid-template-columns:104px minmax(0,1fr); }
  }
  @container (max-width:300px) {
    .fact { grid-template-columns:minmax(0,1fr); gap:2px; }
    .fact dd { padding-left:24px; }
  }
</style>
