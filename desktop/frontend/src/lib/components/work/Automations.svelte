<script lang="ts">
  import { onMount } from "svelte";
  import { calendar, dayStart, when } from "./calendar";
  import { work, scopeOf } from "$lib/work.svelte";
  import { reportSchedule } from "$lib/work";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import LolaSprite from "./LolaSprite.svelte";

  const choices = [
    {id:"schedule", icon:"clock", label:"On a schedule", hint:"Check daily, on weekdays or at a set interval."},
    {id:"ci", icon:"git-pull-request", label:"When CI fails", hint:"Summarize failures on tracked pull requests."},
    {id:"linear", icon:"inbox", label:"When an issue arrives", hint:"Plan new Linear issues routed here."},
    {id:"security", icon:"shield-check", label:"Review Dependabot alerts", hint:"Check open GitHub alerts every weekday morning."},
  ] as const;
  const configured = $derived(work.data.managers.filter(m => m.automations?.length || m.watch || m.autoPlan || m.interval || m.reportTimes?.length || m.dependabot));
  let tab = $state("List");
  let offset = $state(0);
  let now = $state(new Date());
  onMount(() => {
    const timer=setInterval(()=>now=new Date(),30000);
    return ()=>clearInterval(timer);
  });
  const start = $derived(dayStart(now,offset));
  const upcoming = $derived(calendar(configured,offset ? start : now,dayStart(start,8)));
  const history = $derived(work.data.events.filter(e=>e.run || e.kind==="routine").reverse());
  let owner = $state("");
  let adding = $state(false);
</script>

<div class="overflow-y-auto p-4">
  <div class="mb-6 flex flex-wrap items-center justify-between gap-3">
    <div class="flex items-center gap-1 rounded-lg border border-edge bg-panel p-1">
      {#each ["List","Week","Day","History"] as name}
        <Button variant="bare" class={tab===name ? "" : "text-faint! hover:text-ink!"} selected={tab===name} aria-pressed={tab===name} onclick={()=>{tab=name;offset=0;adding=false;}}>{name}</Button>
      {/each}
    </div>
    {#if configured.length}
      <Button variant="primary" onclick={() => {tab="List";offset=0;adding = !adding;}}><Icon name={adding ? "chevron-up" : "plus"}/>{adding ? "Close" : "New automation"}</Button>
    {/if}
  </div>
  {#if tab==="History"}
    {#each history as e (e.id)}
      <button class="flex w-full items-center gap-3 border-b border-edge py-3 text-left hover:bg-sel" onclick={()=>work.go("chat",e.manager)}>
        <span class="min-w-0 flex-1"><span class="font-medium">{work.data.managers.find(m=>m.id===e.manager)?.name} · {e.run || "Report"}</span>
          <span class="block truncate text-sm text-faint">{e.text}</span></span>
        <span class="text-sm">{e.outcome || "Recorded"}</span>
        <time class="text-sm text-faint">{when(new Date(e.at))}</time>
      </button>
    {:else}<p class="text-ink-2">Report runs and automatic Linear plans will appear here.</p>{/each}
  {:else if tab!=="List"}
    {@const count = tab==="Week" ? 7 : 1}
    <div class="flex flex-wrap items-center gap-2">
      <Button disabled={!offset} onclick={()=>offset=Math.max(0,offset-count)}>Previous</Button>
      <Button onclick={()=>offset=0}>Today</Button>
      <Button onclick={()=>offset+=count}>Next</Button>
      <span class="text-sm text-faint">Estimated local checks. Event triggers and budget holds can change these times.</span>
    </div>
    {#each Array(count) as _,i}
      {@const date = dayStart(start,i)}
      <section class="mt-4 border-t border-edge py-2">
        <h3 class="font-medium">{date.toLocaleDateString(undefined,{weekday:"long",month:"short",day:"numeric"})}</h3>
        {#each upcoming.filter(row=>row.date>=date && row.date<dayStart(date,1)) as row}
          <Button block onclick={()=>work.go("chat",row.id)}><span class="num text-accent-ink">{row.date.toLocaleTimeString(undefined,{hour:"2-digit",minute:"2-digit"})}</span>{row.name}</Button>
        {:else}<p class="mt-1 text-sm text-faint">No upcoming checks</p>{/each}
      </section>
    {/each}
  {:else}
  {#if adding || !configured.length}
    <section class="@container mb-6 rounded-xl border border-edge bg-panel p-6">
      <h2 class="text-xl font-semibold">What should Lola watch for?</h2>
      <p class="mt-2 mb-5 text-ink-2">Choose a trigger to preview the automation. Workers need separate approval.</p>
      <label class="grid max-w-xs gap-2">Manager
        <Select bind:value={owner}>
          <option value="">Create a new manager</option>
          {#each work.data.managers as m}<option value={m.id}>{m.name}</option>{/each}
        </Select>
      </label>
      <div class="mt-6 grid gap-4 grid-cols-1 @min-[410px]:grid-cols-2 @min-[890px]:grid-cols-4">
        {#each choices as item}
          <button type="button" class="grid content-start gap-1.5 rounded-lg border border-edge bg-canvas p-4 text-left hover:border-accent hover:bg-sel"
            onclick={() => { work.go("settings",owner); work.automation = item.id; }}>
            <Icon name={item.icon} size={22} class="mb-1.5 text-accent-ink"/>
            <span class="font-medium">{item.label}</span>
            <span class="text-sm text-ink-2">{item.hint}</span>
          </button>
        {/each}
      </div>
    </section>
  {/if}
  {#each configured as m (m.id)}
    {@const next = upcoming.find(row=>row.id===m.id)}
    <div class="flex flex-wrap items-center gap-3 border-b border-edge py-3">
      <LolaSprite name={m.name} manager={m} instructions={m.instructions} avatar={m.avatar} size={48}/>
      <div class="min-w-0 flex-1 basis-40">
        <button class="font-medium hover:text-accent-ink" onclick={() => work.go("chat",m.id)}>{m.name}</button>
        <p class="truncate text-sm text-faint">{scopeOf(m)}</p>
      </div>
      <div class="min-w-0 flex-2 basis-56">
        <p>{[reportSchedule(m),m.onCI ? "CI failures" : m.onAttention ? "Attention alerts" : m.watch && "Local watch",m.autoPlan && "Linear intake",m.dependabot && "Dependabot"].filter(Boolean).join(" · ")}</p>
        {#each m.automations ?? [] as a}
          <p>{a.name} · {a.disabled ? "Disabled" : a.pending ? "Pending" : a.trigger + (a.trigger==="daily" || a.trigger==="weekdays" ? " "+a.at : "")}</p>
        {/each}
        {#if next}<p class="text-sm text-accent-ink">Next check · {when(next.date)}</p>{/if}
        <p class="text-sm text-faint">{m.paused ? "Paused" : m.busy ? "Busy" : m.attentionPending ? "Report pending" : "Enabled"}{m.dailyRuns ? " · " + (m.runDay === new Date().toISOString().slice(0,10) ? m.runsUsed ?? 0 : 0) + " of " + m.dailyRuns + " runs today (UTC)" : ""}</p>
      </div>
      <Button variant="secondary" onclick={() => { work.go("settings",m.id); work.automation="edit"; }}>Edit</Button>
    </div>
  {/each}
  {/if}
</div>
