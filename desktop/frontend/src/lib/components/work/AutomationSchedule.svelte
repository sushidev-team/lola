<script lang="ts">
  import { onMount } from "svelte";
  import { calendarTrigger, checks, dayStart, eventTrigger, scheduleFields, timingIssue, type Timing } from "./calendar";
  import type { Automation } from "$lib/work";
  import Button from "../Button.svelte";
  import Select from "../Select.svelte";
  import Icon from "../Icon.svelte";

  let { timing=$bindable(), alsoOn=$bindable(), paused=false, held=false, dailyRuns=0 }:
    {timing:Timing; alsoOn?:Automation["alsoOn"]; paused?:boolean; held?:boolean; dailyRuns?:number}=$props();
  const week=["Sun","Mon","Tue","Wed","Thu","Fri","Sat"];
  const days=[1,2,3,4,5,6,0];
  const id=$props.id();
  const issue=$derived(timingIssue(timing));
  const runsPerDay=$derived(timing.trigger==="interval" ? Math.ceil(1440/(timing.every*timing.unit)) : timing.times.length);
  let now=$state(new Date());
  onMount(()=>{
    const tick=setInterval(()=>now=new Date(),30000);
    return ()=>clearInterval(tick);
  });
  const upcoming=$derived(issue || !calendarTrigger(timing) || paused || held ? [] :
    checks(scheduleFields(timing), now, dayStart(now,timing.trigger==="monthly" ? 100 : 23),3));
  function toggleDay(day:number){
    timing.days=timing.days.includes(day) ? timing.days.filter(d=>d!==day) : [...timing.days,day];
  }
</script>

<div class="grid min-w-0 gap-3">
  <div>
    <label for={id} class="flex items-center gap-2 font-semibold"><Icon name="clock" size={16} class="text-accent-ink"/>Trigger</label>
    <Select {id} bind:value={timing.trigger}>
      <optgroup label="Schedule">
        <option value="daily">Daily</option>
        <option value="weekdays">Monday to Friday</option>
        <option value="weekly">Weekly</option>
        <option value="monthly">Monthly</option>
        <option value="interval">Custom interval</option>
      </optgroup>
      <optgroup label="Events">
        <option value="ci">CI failures</option>
        <option value="attention">Session needs attention</option>
      </optgroup>
      <optgroup label="On demand">
        <option value="manual">Manual only</option>
      </optgroup>
    </Select>
  </div>
  {#if timing.trigger==="weekly"}
    <fieldset class="grid gap-2">
      <legend class="mb-2">Run on</legend>
      <div class="grid grid-cols-7 gap-1">
        {#each days as day}
          <Button variant="secondary" class="min-w-0! justify-center px-0!" selected={timing.days.includes(day)} aria-pressed={timing.days.includes(day)}
            aria-label={week[day]} title={week[day]} onclick={()=>toggleDay(day)}>{week[day].slice(0,2)}</Button>
        {/each}
      </div>
    </fieldset>
  {:else if timing.trigger==="monthly"}
    <label>Day of month
      <Select bind:value={timing.monthDay}>
        {#each Array(30) as _,i}<option value={i+1}>{i+1}</option>{/each}
        <option value={31}>Last day</option>
      </Select>
    </label>
    {#if timing.monthDay===29 || timing.monthDay===30}<p class="-mt-2 text-sm text-faint">Shorter months use their last day.</p>{/if}
  {/if}
  {#if timing.trigger==="interval"}
    <div class="grid grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)] gap-2">
      <label>Every<input type="number" min={timing.unit===1?15:1} max={10080/timing.unit} required bind:value={timing.every}/></label>
      <label>Unit<Select bind:value={timing.unit}>
        <option value={1}>Minutes</option><option value={60}>Hours</option><option value={1440}>Days</option>
      </Select></label>
    </div>
  {:else if timing.trigger==="manual"}
    <p class="text-sm text-ink-2">Use Run once in Automations. Follow-up tasks always go to review.</p>
  {:else if eventTrigger(timing)}
    <p class="text-sm text-ink-2">{timing.trigger==="ci" ? "Runs when CI fails on a tracked pull request." : "Runs the agent for input requests, failed checks, requested changes or merge conflicts."} Alerts within 15 minutes are grouped.</p>
  {:else}
    <div class="grid gap-2">
      {#each timing.times as _, i}
        <div class="flex items-end gap-2">
          <label class="min-w-0 flex-1">{i ? "Also at" : "Local time"}<input type="time" required bind:value={timing.times[i]} /></label>
          {#if timing.times.length>1}<Button icon aria-label={"Remove time "+(i+1)} onclick={()=>timing.times.splice(i,1)}><Icon name="x" size={14}/></Button>{/if}
        </div>
      {/each}
    </div>
  {/if}
  {#if calendarTrigger(timing)}
    {#if timing.trigger!=="interval" && timing.times.length<8 || !alsoOn}
      <div class="-mx-1.5 flex flex-wrap items-center gap-x-1 gap-y-1">
        {#if timing.trigger!=="interval" && timing.times.length<8}
          <Button size="xs" variant="accent" onclick={()=>timing.times.push("")}><Icon name="plus" size={13}/>Add time</Button>
        {/if}
        {#if !alsoOn}
          <Button size="xs" variant="accent" onclick={()=>alsoOn="ci"}><Icon name="plus" size={13}/>Add event trigger</Button>
        {/if}
      </div>
    {/if}
    {#if alsoOn}
      <div class="flex items-end gap-2">
        <label class="min-w-0 flex-1">Also run on
          <Select bind:value={alsoOn}>
            <option value="ci">CI failures</option>
            <option value="attention">Session needs attention</option>
          </Select>
        </label>
        <Button icon aria-label="Remove event trigger" onclick={()=>alsoOn=undefined}><Icon name="x" size={14}/></Button>
      </div>
    {/if}
  {/if}
  {#if issue}
    <p role="alert" class="text-sm text-orange">{issue}</p>
  {:else if held}
    <p class="text-sm text-orange">Waiting for access</p>
  {:else if paused}
    <p class="text-sm text-orange">Paused</p>
  {:else if upcoming.length}
    <div class="grid gap-1.5 border-t border-edge pt-3">
      <h4 class="text-sm font-medium text-ink-2">Next runs</h4>
      {#each upcoming as date}
        <time datetime={date.toISOString()} class="flex items-center justify-between gap-3 text-sm">
          <span class="text-ink-2">{date.toLocaleDateString(undefined,{weekday:"short",day:"numeric",month:"short"})}</span>
          <span class="num font-medium">{date.toLocaleTimeString(undefined,{hour:"2-digit",minute:"2-digit"})}</span>
        </time>
      {/each}
    </div>
  {/if}
  {#if dailyRuns && !issue && !paused && !held && calendarTrigger(timing) && runsPerDay>dailyRuns}
    <p class="text-sm text-orange">Up to {runsPerDay} checks a day exceed the shared limit of {dailyRuns}.</p>
  {/if}
</div>
