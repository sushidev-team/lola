<script lang="ts">
  import { work, scopeOf } from "$lib/work.svelte";
  import { reportSchedule } from "$lib/work";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import LolaSprite from "./LolaSprite.svelte";

  const choices = [
    {id:"schedule", icon:"clock", label:"On a schedule", hint:"Check progress at 06:00, on weekdays or at a custom interval."},
    {id:"ci", icon:"git-pull-request", label:"When CI fails", hint:"Group failing checks on tracked pull requests into a report."},
    {id:"linear", icon:"inbox", label:"When an issue arrives", hint:"Draft a plan for new Linear issues routed to this manager."},
    {id:"security", icon:"shield-check", label:"Review Dependabot alerts", hint:"Check open GitHub alerts every weekday morning."},
  ] as const;
  const configured = $derived(work.data.managers.filter(m => m.watch || m.autoPlan || m.interval || m.reportTimes?.length || m.dependabot));
  let owner = $state("");
  let adding = $state(false);
</script>

<div class="overflow-y-auto p-4">
  <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
    <h2 class="font-medium">Configured managers <span class="num ml-1 text-faint">{configured.length}</span></h2>
    {#if configured.length}
      <Button variant="primary" onclick={() => adding = !adding}><Icon name={adding ? "chevron-up" : "plus"}/>{adding ? "Close" : "New automation"}</Button>
    {/if}
  </div>
  {#if adding || !configured.length}
    <section class="@container mb-6 rounded-xl border border-edge bg-panel p-5">
      <h2 class="text-xl font-semibold">What should Lola watch for?</h2>
      <p class="mt-1 mb-4 text-ink-2">Choose a manager and a trigger. Review before saving. Workers require separate approval.</p>
      <label class="block max-w-xs">Manager
        <Select bind:value={owner}>
          <option value="">Create a new manager</option>
          {#each work.data.managers as m}<option value={m.id}>{m.name}</option>{/each}
        </Select>
      </label>
      <div class="mt-4 grid gap-3 grid-cols-1 @min-[410px]:grid-cols-2 @min-[890px]:grid-cols-4">
        {#each choices as item}
          <button type="button" class="grid content-start gap-2 rounded-lg border border-edge bg-canvas p-4 text-left hover:border-accent hover:bg-sel"
            onclick={() => { work.go("settings",owner); work.automation = item.id; }}>
            <Icon name={item.icon} size={22} class="mb-2 text-accent-ink"/>
            <span class="font-medium">{item.label}</span>
            <span class="text-sm text-ink-2">{item.hint}</span>
          </button>
        {/each}
      </div>
    </section>
  {/if}
  {#each configured as m (m.id)}
    <div class="flex flex-wrap items-center gap-3 border-b border-edge py-3">
      <LolaSprite name={m.name} manager={m} instructions={m.instructions} avatar={m.avatar} size={48}/>
      <div class="min-w-0 flex-1 basis-40">
        <button class="font-medium hover:text-accent-ink" onclick={() => work.go("chat",m.id)}>{m.name}</button>
        <p class="truncate text-sm text-faint">{scopeOf(m)}</p>
      </div>
      <div class="min-w-0 flex-2 basis-56">
        <p>{[reportSchedule(m),m.onCI ? "CI failures" : m.onAttention ? "Attention alerts" : m.watch && "Local watch",m.autoPlan && "Linear intake",m.dependabot && "Dependabot"].filter(Boolean).join(" · ")}</p>
        <p class="text-sm text-faint">{m.paused ? "Paused" : m.busy ? "Busy" : m.attentionPending ? "Report pending" : "Enabled"}{m.dailyRuns ? " · " + (m.runDay === new Date().toISOString().slice(0,10) ? m.runsUsed ?? 0 : 0) + " of " + m.dailyRuns + " runs today (UTC)" : ""}</p>
      </div>
      <Button variant="secondary" onclick={() => { work.go("settings",m.id); work.automation="edit"; }}>Edit</Button>
    </div>
  {/each}
</div>
