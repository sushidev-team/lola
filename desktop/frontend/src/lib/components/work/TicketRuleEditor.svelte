<script lang="ts">
  import type { Snippet } from "svelte";
  import { store, type ProjectInfo } from "$lib/store.svelte";
  import { isWorkerProject, type WorkTicket } from "$lib/work";
  import Button from "../Button.svelte";
  import Checkbox from "../Checkbox.svelte";
  import EditorLayout from "../EditorLayout.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import TicketLabels from "./TicketLabels.svelte";
  import { matchesRule, ruleActions, ruleIssue, type RuleDraft } from "./ticketRules";

  let { rule=$bindable(), rules, scoped, name, candidates, limits, enable, back, access, recheck, error }: {
    rule:RuleDraft; rules:RuleDraft[]; scoped:ProjectInfo[]; name:string; candidates:WorkTicket[];
    limits:Snippet; enable:()=>void; back:()=>void; access:()=>void; recheck:()=>void; error?:string;
  }=$props();
  const id=$props.id();
  const choices=$derived(scoped.filter(isWorkerProject));
  const project=$derived(choices.find(p=>p.name===rule.repository));
  const matches=$derived(candidates.filter(t=>matchesRule(rule,t)));
  const otherRules=$derived(rules.filter(other=>other!==rule && other.enabled));
  const conflicts=$derived(matches.filter(t=>otherRules.some(other=>matchesRule(other,t))));
  const issue=$derived(ruleIssue(rule,rules,scoped));
  const agent=$derived(rule.destination?.agent || project?.agent);
  const title=$derived(name.trim() || "This manager");
  function reset() {
    rule.destination=undefined;
    rule.worker=undefined;
  }
</script>

<div class="mb-1 flex flex-wrap items-center justify-between gap-2">
  <Button class="-ml-2" onclick={back}><Icon name="arrow-left" size={14}/>All ticket rules</Button>
  <label class="flex items-center gap-2 font-medium">
    <Checkbox checked={rule.enabled} onchange={event=>{rule.enabled=event.currentTarget.checked; if (rule.enabled) enable();}}/>
    Enable rule
  </label>
</div>

<EditorLayout sideLabel="Matching tickets">
  <section class="grid min-w-0 gap-4" aria-label="Ticket conditions">
    <div>
      <h2 class="font-semibold">Match To do tickets</h2>
      <p class="mt-1 text-sm text-ink-2 [overflow-wrap:anywhere]">Standalone tickets assigned to {title} need a brief and acceptance criteria.</p>
    </div>
    <div class="grid grid-cols-[repeat(auto-fit,minmax(min(100%,185px),1fr))] gap-3">
      <label>Project
        <Select bind:value={rule.repository} onchange={reset}>
          <option value="">Choose project</option>
          {#if rule.repository && !project}<option value={rule.repository} disabled>{store.displayNameFor(rule.repository) || rule.repository} · Unavailable</option>{/if}
          {#each choices as p (p.name)}
            <option value={p.name}>{store.displayNameFor(p.name)}</option>
          {/each}
        </Select>
      </label>
      <label>Match
        <Select bind:value={rule.match} onchange={event=>{if(event.currentTarget.value==="project") rule.mode="worker";}}>
          <option value="all">All of these labels</option>
          <option value="any">Any of these labels</option>
          <option value="project">All eligible tickets</option>
        </Select>
      </label>
    </div>
    {#if !choices.length || rule.repository && !project}
      <div class="flex flex-wrap items-center gap-2 text-sm text-orange">
        Select a repository or a stack app in Project access.
        <Button size="sm" variant="accent" onclick={access}>Edit access<Icon name="arrow-right" size={13}/></Button>
      </div>
    {/if}
    {#if rule.match!=="project"}
      <TicketLabels bind:labels={rule.labels} examples={["Dependencies","Security","Documentation"]}/>
    {:else}
      <p class="text-sm text-orange">Includes unlabelled tickets and new manager tasks. Pull requests require a label filter.</p>
    {/if}
  </section>
  <fieldset class="mt-1 grid min-w-0 gap-2 border-t border-edge pt-3">
    <legend class="pr-3 font-semibold">Then</legend>
    {#each ruleActions as action}
      {@const selected = rule.mode===action.mode}
      {@const needsLabel = rule.match==="project" && action.mode!=="worker"}
      <Button block variant="bare" class="action h-auto! w-full min-w-0 gap-3! rounded-lg! border p-2.5! text-left whitespace-normal!
          {selected ? 'border-accent/50 bg-accent/10' : 'border-edge enabled:hover:bg-sel'}"
        aria-label={action.title} aria-pressed={selected} disabled={needsLabel}
        onclick={()=>{rule.mode=action.mode;}}>
        <Icon name={action.icon} size={17} class={selected ? "text-accent-ink" : "text-ink-2"}/>
        <span class="grid min-w-0 flex-1 gap-0.5">
          <span class="font-medium {selected ? 'text-accent-ink' : 'text-ink'}">{action.title}</span>
          <span class="text-sm font-normal text-ink-2">{action.hint}</span>
        </span>
        {#if selected}<Icon name="check" size={16} class="text-accent-ink"/>{/if}
      </Button>
    {/each}
    {#if rule.mode==="merge"}
      <div class="mt-2">
        <label for={id+"-files"}>Files Lola may merge</label>
        <textarea id={id+"-files"} class="font-mono text-sm" rows="3" placeholder={"docs/guide.md\nREADME.md"} bind:value={rule.paths} spellcheck="false"></textarea>
        <p class="mt-1.5 text-sm text-ink-2">One existing file per line. Changes outside this list, new files, renames and deletions need human review.</p>
      </div>
    {/if}
    {#if rule.mode!=="worker"}
      <p class="mt-1 text-sm text-faint">The worker can push its branch. {rule.mode==="merge" ? "Lola verifies the diff, CI and required reviews before merging." : "Automatic merging stays off."}</p>
    {/if}
    {#if issue}
      <p class="mt-1 text-sm {rule.enabled || rule.labels.length || rule.paths || rule.match==='project' ? 'text-orange' : 'text-faint'}" role="status">{issue}</p>
    {/if}
  </fieldset>

  {#snippet side()}
    <section class="grid min-w-0 gap-2">
      <h3 class="flex items-center gap-2 font-semibold"><Icon name="list-checks" size={16} class="text-accent-ink"/>Matching tickets<span class="num ml-auto text-ink-2">{matches.length}</span></h3>
      {#if matches.length}
        <ul class="max-h-48 divide-y divide-edge overflow-y-auto text-sm">
          {#each matches as t (t.id)}
            <li class="grid gap-1 py-2">
              <span class="flex items-center gap-2">
                <span class="font-mono text-faint">{t.id}</span>
                {#if conflicts.includes(t)}<span class="text-orange">Multiple rules</span>
                {:else if t.agent && agent && t.agent!==agent}<span class="text-orange">Different worker</span>{/if}
              </span>
              <span class="text-ink-2 [overflow-wrap:anywhere]">{t.title}</span>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="text-sm text-ink-2">No matching To do tickets yet.</p>
      {/if}
      {#if conflicts.length}<p class="text-sm text-orange">Tickets matching multiple rules stay in To do.</p>{/if}
      <p class="text-sm text-faint">{rule.enabled ? "Applies to current and future matches after you save." : "Off until you enable and save this rule."}</p>
    </section>
    <section class="grid min-w-0 gap-3 border-t border-edge pt-4">
      <h3 class="flex items-center gap-2 font-semibold"><Icon name="cpu" size={16} class="text-accent-ink"/>Worker</h3>
      {#if project}
        <div class="grid min-w-0 gap-1 text-sm text-ink-2">
          {#if project.repo}<span class="[overflow-wrap:anywhere]">{project.repo}</span>{/if}
          <span class="flex flex-wrap items-center gap-1.5 [overflow-wrap:anywhere]">
            <Icon name="git-branch" size={13}/>{project.defaultBranch || "No default branch"} · {project.sandboxed ? "Docker" : "Host"}
          </span>
        </div>
      {/if}
      {#if error}
        <p role="alert" class="text-sm text-orange [overflow-wrap:anywhere]">{error}</p>
        <div><Button variant="secondary" onclick={recheck}>Check worker again</Button></div>
      {/if}
      {@render limits()}
      <p class="text-sm text-faint">Each ticket uses one run. Automations share these limits.</p>
    </section>
  {/snippet}
</EditorLayout>
