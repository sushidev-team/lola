<script lang="ts">
  import Checkbox from "../Checkbox.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import Button from "../Button.svelte";
  import { DaemonService } from "@bindings/desktop";
  import { confirm } from "$lib/confirm.svelte";
  import { store, type ProjectInfo } from "$lib/store.svelte";
  import { isWorkerProject, reportOutput, type Destination, type ManagerCapabilities, type ReportOutput } from "$lib/work";
  import { agentName } from "$lib/ssh";
  import TicketLabels from "./TicketLabels.svelte";
  import { matchesRule, ruleAction, type RuleDraft } from "./ticketRules";
  import { checkedWorker, needsDestination, placeholderIn, publishes, severities, usesWorker, workerCheckError, type ReportDraft } from "./automations";
  let { rules=[], report=$bindable(), grants, manageAccess, scoped, ensureWorkerLimits }:{
    rules?:RuleDraft[]; report:ReportDraft; grants:ManagerCapabilities; manageAccess:(source:keyof ManagerCapabilities)=>void; scoped:ProjectInfo[];
    ensureWorkerLimits:()=>void;
  } = $props();

  let busy = $state(false);
  let error = $state("");
  const workers = $derived(scoped.filter(isWorkerProject));
  const linear = $derived(workers.filter(p=>!p.stack));
  const github = $derived(workers.filter(p=>p.repo));
  const worker = $derived(usesWorker(report.output));
  const publish = $derived(publishes(report.output));
  const targets = $derived(publish ? github : worker ? workers : linear);
  const inScope = $derived(targets.some(p=>p.name===report.repository));
  const manual = $derived(report.timing.trigger==="manual");
  const sources = [
    { key:"web", name:"Web search", icon:"globe" },
    { key:"dependabot", name:"Dependency alerts", icon:"shield-check" },
  ] as const;
  const triggered=$derived(scoped.map(p=>({project:p.name, matches:rules.filter(r=>matchesRule(r,{labels:report.ticketLabels,projects:[p.name]}))})).filter(item=>item.matches.length));
  const direct = $derived(report.output==="lola" || report.output==="linear" || worker);
  function resetCheck() {
    error="";
    report.destination=undefined;
    report.worker=undefined;
  }
  function changeOutput(output:ReportOutput) {
    resetCheck();
    if (!usesWorker(output)) {
      if (output==="linear" && !linear.some(p=>p.name===report.repository)) report.repository="";
      return;
    }
    ensureWorkerLimits();
    const options=publishes(output) ? github : workers;
    if (!options.some(p=>p.name===report.repository)) report.repository=options.length===1 ? options[0].name : "";
    if (publishes(output)) {
      report.dependabot=true;
      report.severity ||= "high";
    }
  }
  async function check() {
    const subject=report;
    const project=subject.repository;
    const output=subject.output;
    busy=true;
    resetCheck();
    try {
      const op=usesWorker(output) ? "previewWorker" : "previewDestination";
      const raw=await DaemonService.WorkChange(JSON.stringify({op,task:{project}}));
      if (subject.repository!==project || subject.output!==output || !inScope) return;
      if (usesWorker(output)) {
        subject.worker=checkedWorker(raw,project,output);
        subject.destination=subject.worker.destination;
        return;
      }
      const target=JSON.parse(raw) as Destination;
      if (!target.token || !target.team || target.repository!==project) throw new Error("Cannot verify this Linear team.");
      subject.destination=target;
    } catch (e) {
      error=usesWorker(output) ? workerCheckError(e,store.projectByName(project)) : String(e);
    }
    finally {busy=false;}
  }
  function retirePages() {
    const subject=report;
    confirm.ask({
      title:"Remove page watch?", subject:subject.name, body:"Saving will remove the old URLs. Check the prompt and choose the inputs for future runs.",
      confirmLabel:"Remove URLs", onConfirm:()=>{subject.pages=undefined;},
    });
  }
  const id = $props.id();
  let field = $state<HTMLTextAreaElement>();
  function selectPlaceholder() {
    if (!field || !placeholder) return;
    const start=report.prompt.indexOf(placeholder);
    field.focus();
    field.setSelectionRange(start,start+placeholder.length);
  }
  const placeholder=$derived(placeholderIn(report.prompt));
  $effect(()=>field?.setCustomValidity(placeholder ? "Replace the bracketed text with your own details." : report.prompt.trim() ? "" : "Enter a prompt."));
</script>

<div class="grid min-w-0 gap-2">
  {#if report.pages}
    <div class="flex flex-wrap items-center gap-2 text-sm text-orange">
      This page watch is retired.
      <Button variant="secondary" onclick={retirePages}>Remove old URLs</Button>
    </div>
  {/if}
  <div>
    <div class="flex flex-wrap items-center justify-between gap-x-3">
      <label for={id}>Prompt</label>
      {#if placeholder}
        <Button size="xs" variant="accent" onclick={selectPlaceholder}>Fill in {placeholder.slice(1,-1)}</Button>
      {/if}
    </div>
    <textarea {id} bind:this={field} required maxlength="4000" rows="5"
      placeholder="What should the manager check? What would make a finding worth acting on?"
      bind:value={report.prompt}></textarea>
  </div>
</div>

<fieldset data-inputs aria-labelledby="{id}-inputs" class="grid min-w-0 gap-2 pt-3">
  <legend class="w-full">
    <span class="flex items-center gap-3">
      <span id="{id}-inputs" class="font-semibold">Inputs</span>
      <span class="h-px flex-1 bg-edge"></span>
      <span class="flex items-center gap-1.5 text-sm text-faint">
        <Icon name="circle-check" size={13}/>Project activity included
      </span>
    </span>
  </legend>
  <div class="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,206px),1fr))]">
    {#each sources as source (source.key)}
      {@const selected = report[source.key]}
      {@const allowed = grants[source.key]}
      {@const required = source.key==="dependabot" && publish}
      <div data-source={source.key} class="grid min-w-0">
        {#if allowed}
          <label class="flex min-h-10 cursor-pointer items-center gap-2 rounded-lg border px-3 transition-colors hover:border-accent focus-within:ring-1 focus-within:ring-accent {selected ? 'border-accent/60 bg-accent-fill text-accent-ink' : 'border-edge bg-panel text-ink-2'}">
            <Icon name={source.icon} size={16} class={selected ? "text-accent-ink" : "text-faint"}/>
            <span class="flex-1">{source.name}</span>
            {#if required}<span class="text-sm">Required</span>{/if}
            <Checkbox aria-label={source.name} disabled={required} bind:checked={report[source.key]}/>
          </label>
        {:else}
          <div class="flex min-h-10 min-w-0 items-center rounded-lg border {selected ? 'border-orange/60 text-orange' : 'border-edge text-ink-2'}">
            <Button variant="bare" class="h-auto! min-w-0 flex-1! self-stretch gap-2! rounded-lg! pl-3! text-left whitespace-normal! enabled:hover:bg-sel {selected ? 'pr-1!' : 'pr-3!'}"
              aria-label="Manage access for {source.name}" aria-describedby="{id}-{source.key}" onclick={()=>manageAccess(source.key)}>
              <Icon name={source.icon} size={16} class={selected ? "text-orange" : "text-faint"}/>
              <span class="flex-1">{source.name}</span>
              <span id="{id}-{source.key}" class="flex items-center gap-1 text-sm {selected ? 'text-orange' : 'text-faint'}">
                <Icon name="lock" size={13}/>{selected ? "Needs access" : "Set up"}
              </span>
            </Button>
            {#if selected && !required}
              <Button icon class="mr-1" title="Remove {source.name} from this automation" aria-label="Remove {source.name}" onclick={()=>report[source.key]=false}>
                <Icon name="x" size={14}/>
              </Button>
            {/if}
          </div>
        {/if}
      </div>
    {/each}
  </div>
  {#if report.web && grants.web}
    <p class="text-sm text-faint">Searches may include this prompt and previously found names.</p>
  {/if}
</fieldset>

<fieldset class="grid min-w-0 gap-2 border-t border-edge pt-3">
  <legend class="pr-3 font-semibold">Results</legend>
  <label>Follow-up tasks
    <Select bind:value={report.output} disabled={busy} onchange={event=>changeOutput(event.currentTarget.value as ReportOutput)}>
      <option value="">Report only</option>
      <option value="review">Propose tasks for review</option>
      {#if !manual || direct}
        <option value="lola" disabled={manual}>Create Lola tickets · To do</option>
        <option value="linear" disabled={manual}>Create Linear issues automatically</option>
        <optgroup label="Start work automatically">
          <option value="worker" disabled={manual}>{reportOutput("worker")}</option>
          <option value="pr" disabled={manual || !github.length}>{reportOutput("pr")}</option>
          <option value="merge" disabled={manual || !github.length}>{reportOutput("merge")}</option>
        </optgroup>
      {/if}
    </Select>
  </label>
  {#if manual && direct}
    <p class="text-sm text-orange">Manual runs only send suggestions to Needs you. Choose an automatic trigger to enable this action.</p>
  {/if}
  {#if report.output==="linear"}
    {#if !manual}<p class="text-sm text-orange">Automatic runs can publish up to four issues without review. Existing Linear polls may start workers. Run once sends tasks to Needs you for testing.</p>{/if}
    <div class="flex flex-wrap items-end gap-2">
      <label class="min-w-0 flex-1">Linear destination
        <Select bind:value={report.repository} required disabled={busy} onchange={resetCheck}>
          <option value="">Choose a repository</option>
          {#each linear as p (p.name)}<option value={p.name}>{store.displayNameFor(p.name)}</option>{/each}
        </Select>
      </label>
      <Button variant="secondary" size="md" disabled={!report.repository || busy || !inScope} loading={busy} onclick={check}>Check destination</Button>
    </div>
    {#if report.destination && inScope}
      <p class="text-ink-2">{report.destination.team} · {report.destination.project || "No project"} · Team defaults</p>
    {:else if error}
      <p role="alert" class="text-orange">{error}</p>
    {:else}
      <p class="text-sm text-faint">{linear.length ? "Check the team and project before saving. Only this repository can receive issues." : "Select a standalone project with a Linear team in the manager’s scope."}</p>
    {/if}
  {:else if worker}
    {#if !manual}
      <p class="text-sm text-ink-2">
        {#if publish}
          One PR per run for fixable GitHub alerts. Only manifests and lockfiles may change.
          {report.output==="merge" ? "Lola waits for passing CI, required reviews and resolved threads." : "You decide when to merge."}
        {:else}
          Queue up to four tasks per run in one project. Workers make local changes for review.
        {/if}
        Preview run starts no worker.
      </p>
    {/if}
    <div class="flex flex-wrap items-end gap-2">
      <label class="min-w-0 flex-1 basis-44">Worker project
        <Select bind:value={report.repository} required disabled={busy} onchange={resetCheck}>
          <option value="">Choose a project</option>
          {#each targets as p (p.name)}<option value={p.name}>{store.displayNameFor(p.name)}</option>{/each}
        </Select>
      </label>
      {#if publish}
        <label class="min-w-0 flex-1 basis-40">Minimum severity
          <Select bind:value={report.severity} required>
            {#each severities as s (s.value)}<option value={s.value}>{s.label}</option>{/each}
          </Select>
        </label>
      {/if}
      <Button variant="secondary" size="md" disabled={!inScope || busy} loading={busy} onclick={check}>Check worker</Button>
    </div>
    {#if error}
      <p role="alert" class="text-orange">{error}</p>
    {:else if !targets.length}
      <p class="text-sm text-orange">Give this manager access to a project{publish ? " with a GitHub repository" : ""} in Settings.</p>
    {:else if report.destination && !needsDestination(report,scoped)}
      <div role="status" class="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm text-ink-2 [overflow-wrap:anywhere]">
        <span class="inline-flex min-w-0 items-center gap-1">
          <Icon name="git-branch" size={14}/>{report.worker?.repo || store.displayNameFor(report.destination.repository)} · {report.destination.branch}
        </span>
        <span>{agentName(report.destination.agent)}{report.worker ? " · "+(report.worker.sandboxed ? "Docker" : "Host") : ""}</span>
      </div>
    {:else if !busy}
      <p class="text-sm text-faint">{report.destination ? "Project settings changed. " : ""}Check the project, branch and agent before saving.</p>
    {/if}
  {:else if report.output==="lola" && !manual}
    <div class="mt-1 grid min-w-0 gap-2">
      <TicketLabels bind:labels={report.ticketLabels} label="Ticket labels (optional)"/>
      <p class="text-sm text-ink-2">Add these labels to every ticket from this automation. Up to four tickets per run.</p>
      {#each triggered as item}
        {@const action = ruleAction(item.matches[0].mode)}
        <p class="flex items-center gap-1.5 text-sm text-orange">
          <Icon name={item.matches.length>1 ? "circle-alert" : action.icon} size={14}/>
          {store.displayNameFor(item.project)} · {item.matches.length>1 ? "Multiple rules match. Tickets wait for review." : action.title+" automatically"}
        </p>
      {/each}
    </div>
  {:else if !manual || !direct}
    <p class="text-sm text-faint">{report.output==="review" ? "Review in Needs you before creating tasks in Lola or Linear." : "Save reports in Results and manager chat."}</p>
  {/if}
</fieldset>
