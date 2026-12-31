<script lang="ts">
  import { manualRunLabel, missingAccess, type ManagerCapabilities, type WorkManager } from "$lib/work";
  import { work } from "$lib/work.svelte";
  import { timingIssue, triggerLabel } from "./calendar";
  import { reportResult, type ReportDraft } from "./automations";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { reports, grants, plans, paused=false, edit, intake, manager, incomplete }: {
    reports:ReportDraft[];
    grants:ManagerCapabilities;
    plans:boolean;
    paused?:boolean;
    incomplete?:(a:ReportDraft)=>boolean;
    edit:(a:ReportDraft)=>void;
    intake:()=>void;
    // Run once is only offered on the saved list. Drafts have no live controls.
    manager?:WorkManager;
  } = $props();

  const id=$props.id();
  async function run(m:WorkManager, a:ReportDraft) {
    if (await work.change({op:"run", managerId:m.id, rev:m.rev, report:a.primary ? undefined : a.name}) && work.page==="automations") work.openConversation(m.id);
  }
  function status(a:ReportDraft) {
    if (a.pages) return "Update required";
    if (missingAccess(grants,a)) return "Needs access";
    if (paused || a.disabled) return "Paused";
    if (a.pending) return "Pending";
    return a.timing.trigger==="manual" ? "On demand" : "Active";
  }
</script>

<ul aria-label="Automations" class="@container min-w-0 divide-y divide-edge rounded-xl border border-edge">
  {#each reports as a,i (a)}
    {@const state=status(a)}
    {@const issue=timingIssue(a.timing)}
    {@const unfinished=incomplete?.(a)}
    {@const locked=missingAccess(grants,a)}
    {@const label=a.name.trim() || "Untitled automation"}
    {@const icon=a.web ? "globe" : a.dependabot ? "shield-check" : a.timing.trigger==="ci" ? "git-pull-request" : a.timing.trigger==="attention" ? "activity" : a.timing.trigger==="manual" ? "play" : "clock"}
    <li class="flex min-w-0 flex-wrap items-center gap-x-1 px-2 py-1.5">
      <Button block variant="bare" class="h-auto! min-w-0 flex-1! basis-72! gap-3! px-2! py-2.5! text-left whitespace-normal! enabled:hover:bg-sel"
        aria-label={"Edit "+label} aria-describedby={id+"-trigger-"+i+" "+id+"-output-"+i+" "+id+"-state-"+i} onclick={()=>edit(a)}>
        <Icon name={icon} size={18} class={paused || a.disabled ? "text-faint" : "text-accent-ink"}/>
        <span class="grid min-w-0 flex-1 gap-1">
          <span class="truncate font-medium" title={label}>{label}</span>
          <span id={id+"-trigger-"+i} class="text-sm text-ink-2 [overflow-wrap:anywhere]">{issue || triggerLabel(a.timing,a.alsoOn)}</span>
          <span class="text-sm text-faint @min-[590px]:hidden">{reportResult(a)}</span>
        </span>
        <span id={id+"-output-"+i} class="hidden w-40 text-sm text-ink-2 @min-[590px]:block">{reportResult(a)}</span>
        <span id={id+"-state-"+i} class="flex w-24 shrink-0 items-center justify-end gap-1.5 text-right text-sm {unfinished || locked || a.pages ? 'text-orange' : state==='Active' ? 'text-good' : 'text-faint'}">
          {unfinished ? "Incomplete" : state}
        </span>
        <Icon name="chevron-right" size={15} class="text-faint"/>
      </Button>
      {#if manager}
        <div class="ml-auto flex w-8 justify-end pr-1 @min-[750px]:w-40">
          {#if !a.disabled && !locked && !a.pages}
            <Button size="xs" variant="accent" disabled={paused || manager.busy || !!work.saving}
              title={manualRunLabel(a.output)+" · "+label} aria-label={manualRunLabel(a.output)+" · "+label} onclick={()=>manager && run(manager,a)}>
              <Icon name="play" size={12}/><span class="hidden @min-[750px]:inline">{manualRunLabel(a.output)}</span>
            </Button>
          {/if}
        </div>
      {/if}
    </li>
  {/each}
  {#if plans}
    <li class="flex min-w-0 flex-wrap items-center gap-x-1 px-2 py-1.5">
      <Button block variant="bare" class="h-auto! min-w-0 flex-1! basis-72! gap-3! px-2! py-2.5! text-left whitespace-normal! enabled:hover:bg-sel"
        aria-label="Edit Linear planning" onclick={intake}>
        <Icon name="inbox" size={18} class={paused ? "text-faint" : "text-accent-ink"}/>
        <span class="grid min-w-0 flex-1 gap-1">
          <span class="font-medium">Linear planning</span>
          <span class="text-sm text-ink-2">New routed issues</span>
          <span class="text-sm text-faint @min-[590px]:hidden">Draft subtasks</span>
        </span>
        <span class="hidden w-40 text-sm text-ink-2 @min-[590px]:block">Draft subtasks</span>
        <span class="w-24 text-right text-sm {paused ? 'text-faint' : 'text-good'}">{paused ? "Paused" : "Active"}</span>
        <Icon name="chevron-right" size={15} class="text-faint"/>
      </Button>
      {#if manager}<div class="w-8 @min-[750px]:w-40"></div>{/if}
    </li>
  {/if}
</ul>
