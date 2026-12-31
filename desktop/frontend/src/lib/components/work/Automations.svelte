<script lang="ts">
  import AutomationResults from "./AutomationResults.svelte";
  import WorkHeader from "./WorkHeader.svelte";
  import { onMount, untrack, type Snippet } from "svelte";
  import { calendar, dayStart, when } from "./calendar";
  import { work, scopeOf } from "$lib/work.svelte";
  import { managerCapabilities } from "$lib/work";
  import { reportsFor } from "./automations";
  import AutomationRows from "./AutomationRows.svelte";
  import TicketRuleRows from "./TicketRuleRows.svelte";
  import { ruleDraft } from "./ticketRules";
  import AutomationTemplates from "./AutomationTemplates.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import ManagerPortrait, { sharePortraits } from "./ManagerPortrait.svelte";
  import LolaSprite from "./LolaSprite.svelte";

  let {menuButton}:{menuButton:Snippet}=$props();
  let pane:HTMLDivElement;
  const configured = $derived(work.data.managers.filter(m => m.automations?.length || m.ticketRules?.length || m.routine || m.pages || m.autoPlan));
  let now = $state(new Date());
  onMount(() => {
    const timer=setInterval(()=>now=new Date(),30000);
    return ()=>clearInterval(timer);
  });
  const start = $derived(dayStart(now,work.calendarOffset));
  const upcoming = $derived(calendar(configured,work.calendarOffset ? start : now,dayStart(start,work.automationTab==="List" ? 33 : 8),work.automationTab==="List" ? 1 : Infinity));
  const managers = $derived(new Map(work.data.managers.map(m=>[m.id,m])));
  const history = $derived(work.data.events.filter(e=>e.run || e.kind==="routine").reverse());
  sharePortraits();
  let owner = $state(untrack(()=>work.data.managers.some(m=>m.id==="lola" && !m.paused) ? "lola" : ""));
  let adding = $state(false);
  $effect(() => {
    if (adding) return work.onBack("Automations", () => { adding=false; });
    if (work.automationTab!=="List") return work.onBack("automations list", () => {
      work.automationTab="List";
      work.calendarOffset=0;
      pane.scrollTop=0;
    });
  });
  const ownerInfo=$derived(managers.get(owner));
</script>

<div class="grid min-h-0 min-w-0 grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)]">
  <WorkHeader {menuButton} title="Automations" wrap>
    <div role="group" aria-label="Automation views" class="flex max-w-full flex-wrap items-center gap-1 rounded-lg border border-edge bg-panel p-1 @max-[680px]:order-last @max-[680px]:w-full">
      {#each ["List","Results","Week","Day","History"] as name}
        <Button variant="bare" class={work.automationTab===name ? "" : "text-faint! hover:text-ink!"} selected={work.automationTab===name} aria-pressed={work.automationTab===name} onclick={()=>{work.automationTab=name;work.calendarOffset=0;adding=false;pane.scrollTop=0;}}>{name}</Button>
      {/each}
    </div>
    {#if configured.length}
      <Button variant="primary" onclick={() => {work.automationTab="List";work.calendarOffset=0;adding = !adding;pane.scrollTop=0;}}><Icon name={adding ? "chevron-up" : "plus"}/>{adding ? "Close" : "New automation"}</Button>
    {/if}
  </WorkHeader>
  <div bind:this={pane} class="min-h-0 min-w-0 overflow-y-auto p-4">
    {#if work.automationTab==="Results"}
      <AutomationResults/>
    {:else if work.automationTab==="History"}
      {#each history as e (e.id)}
        {@const manager = managers.get(e.manager)}
        <Button block variant="bare" class="h-auto! min-w-0 gap-3! border-b border-edge py-3! text-left enabled:hover:bg-sel" disabled={!manager} onclick={()=>work.openConversation(e.manager, e.id)}>
          <ManagerPortrait {manager} fallback="clock"/>
          <span class="min-w-0 flex-1"><span class="block truncate font-medium">{manager?.name || "Former manager"} · {e.run || "Report"}</span>
            <span class="block truncate text-sm text-faint">{e.text}</span></span>
          <span class="text-sm">{e.outcome || "Recorded"}</span>
          <time class="text-sm text-faint">{when(new Date(e.at))}</time>
        </Button>
      {:else}<p class="text-ink-2">Report runs and automatic Linear plans will appear here.</p>{/each}
    {:else if work.automationTab!=="List"}
      {@const count = work.automationTab==="Week" ? 7 : 1}
      <div class="flex flex-wrap items-center gap-2">
        <Button disabled={!work.calendarOffset} onclick={()=>work.calendarOffset=Math.max(0,work.calendarOffset-count)}>Previous</Button>
        <Button onclick={()=>work.calendarOffset=0}>Today</Button>
        <Button onclick={()=>work.calendarOffset+=count}>Next</Button>
        <span class="text-sm text-faint">Estimated local checks. Event triggers and budget holds can change these times.</span>
      </div>
      {#each Array(count) as _,i}
        {@const date = dayStart(start,i)}
        <section class="mt-4 border-t border-edge py-2">
          <h3 class="font-medium">{date.toLocaleDateString(undefined,{weekday:"long",month:"short",day:"numeric"})}</h3>
          {#each upcoming.filter(row=>row.date>=date && row.date<dayStart(date,1)) as row}
            <Button block onclick={()=>work.openConversation(row.id)}><span class="num text-accent-ink">{row.date.toLocaleTimeString(undefined,{hour:"2-digit",minute:"2-digit"})}</span><span class="min-w-0 truncate">{row.name}</span></Button>
          {:else}<p class="mt-1 text-sm text-faint">No upcoming checks</p>{/each}
        </section>
      {/each}
    {:else}
      {#if adding || !configured.length}
        <section class="mb-6 grid gap-5">
          <div class="flex flex-wrap items-end gap-3">
          <label class="grid min-w-0 flex-1 basis-44 gap-2 sm:max-w-xs">Manager
            <Select bind:value={owner}>
              {#if !work.data.managers.some(m=>m.id==="lola")}
                <option value="lola">Lola · Set up workspace manager</option>
              {/if}
              <option value="">Create a new manager</option>
              {#each work.data.managers as m}<option value={m.id}>{m.name}</option>{/each}
            </Select>
          </label>
          <Button variant="secondary" size="md" disabled={(ownerInfo?.ticketRules?.length ?? 0)>=16}
            onclick={()=>{work.go("settings",owner);work.ruleTarget={rule:"new"};}}>
            <Icon name="list-checks" size={15}/>New ticket rule
          </Button>
          </div>
          <AutomationTemplates choose={kind=>{work.go("settings",owner); work.automation=kind;}}
            plans={!!ownerInfo?.autoPlan} full={reportsFor(ownerInfo).length>=9}/>
        </section>
      {/if}
      {#each configured as m (m.id)}
        {@const next = upcoming.find(row=>row.id===m.id)}
        <section class="mb-6 grid min-w-0 gap-2">
          <div class="flex flex-wrap items-center gap-2">
            <LolaSprite name={m.name} manager={m} instructions={m.instructions} avatar={m.avatar} size={40}/>
            <div class="min-w-0 flex-1 basis-36">
              <Button variant="bare" class="h-auto! max-w-full px-0! font-semibold enabled:hover:text-accent-ink" onclick={()=>work.openConversation(m.id)}><span class="truncate">{m.name}</span></Button>
              <p class="truncate text-sm text-faint">{scopeOf(m)}</p>
            </div>
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-ink-2 @max-[660px]:order-last @max-[660px]:basis-full @max-[660px]:pl-12">
              {#if m.paused}Paused{:else if m.busy}Busy{:else if next}<span>Next check · {when(next.date)}</span>{/if}
              {#if m.dailyRuns}<span title="Resets at midnight UTC">{m.runDay===new Date().toISOString().slice(0,10) ? m.runsUsed ?? 0 : 0} of {m.dailyRuns} runs today</span>{/if}
            </div>
            <Button variant="secondary" onclick={()=>m.ticketRules?.length && !reportsFor(m).length && !m.autoPlan ? work.openRules(m.id) : work.editAutomation(m.id)}>Manage</Button>
          </div>
          {#if reportsFor(m).length || m.autoPlan}
            <AutomationRows reports={reportsFor(m)} grants={managerCapabilities(m)} plans={!!m.autoPlan} paused={m.paused}
              manager={m} edit={a=>work.editAutomation(m.id,a.primary ? "" : a.name)}
              intake={()=>{work.go("settings",m.id);work.automation="linear";}}/>
          {/if}
          {#if m.ticketRules?.length}
            <div class="mt-1 flex items-center gap-2">
              <h3 class="font-medium">Ticket rules</h3>
              <Button size="xs" variant="accent" onclick={()=>work.openRules(m.id)}>Manage rules</Button>
            </div>
            <TicketRuleRows rules={m.ticketRules.map(r=>ruleDraft(r))} paused={m.paused} edit={r=>work.openRules(m.id,undefined,r.id)}/>
          {/if}
        </section>
      {/each}
    {/if}
  </div>
</div>
