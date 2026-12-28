<script lang="ts">
  import { reportSchedule } from "$lib/work";
  import { untrack } from "svelte";
  import { work } from "$lib/work.svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import Button from "../Button.svelte";
  import Checkbox from "../Checkbox.svelte";
  import Select from "../Select.svelte";
  import WorkProjects from "./WorkProjects.svelte";

  // Pin the original revision for the entire edit, even if a watch advances.
  const initial = untrack(() => work.managerID ? work.manager : undefined);
  const workspace = untrack(() => work.managerID === "lola");
  const forTicket = untrack(() => work.setupForTicket);
  const seed = untrack(() => work.seed);
  import LolaSprite from "./LolaSprite.svelte";
  import { outfit, outfits } from "./lola";
  import { profiles } from "./profiles";
  const preset = untrack(() => work.automation);
  let dependabot = $state(preset === "security" || !!initial?.dependabot);
  let avatar = $state(initial?.avatar ?? 0);
  let selected = $state<(typeof profiles)[number]>();
  let customizing = $state(false);
  function choose(p: typeof profiles[number]) {
    if (!name || name === selected?.name) name = p.name;
    if (!instructions || instructions === selected?.purpose) instructions = p.purpose;
    if (!routine || routine === selected?.routine) routine = p.routine;
    selected = p;
  }
  let name = $state(initial?.name ?? (workspace ? "Lola" : ""));
  let instructions = $state(initial?.instructions ?? (workspace ? "Help me prioritize work across the selected projects. Summarize blockers, review risks and next steps. Ask before assuming priorities." : ""));
  // Mirror the draft costume in the sidebar without editing saved settings.
  $effect(() => {
    const id = initial?.id ?? (workspace ? "lola" : "");
    if (!id) return;
    work.previewOutfit = { id, avatar:outfit(name,instructions,avatar)+1 };
    return () => { work.previewOutfit = undefined; };
  });
  let agent = $state(initial?.agent ?? "");
  let projects = $state(initial?.projects.slice() ?? seed.projects?.slice() ?? [...nav.scopeNames]);
  let exclude = $state(initial?.exclude.slice() ?? []);
  let all = $state(initial?.all ?? false);
  let memory = $state(initial?.memory ?? "");
  let interval = $state(initial?.interval || 1440);
  let routine = $state(initial?.routine ?? "");
  let watch = $state(preset === "ci" || (initial ? !!initial.watch : !workspace));
  let autoPlan = $state(preset === "linear" || !!initial?.autoPlan);
  let attention = $state(preset === "ci" || !!initial?.onAttention || !!initial?.onCI);
  let eventKind = $state(preset === "ci" || initial?.onCI ? "ci" : "all");
  let frequency = $state(initial?.interval ? "interval" : initial?.weekdaysOnly || (preset === "security" && !initial?.reportTimes?.length) ? "weekdays" : "daily");
  let times = $state(initial?.reportTimes?.length ? [...initial.reportTimes] : ["06:00"]);
  let automatic = $state(preset === "schedule" || preset === "security" || !!initial?.interval || !!initial?.reportTimes?.length);
  const duplicate = $derived(automatic && frequency !== "interval" && new Set(times).size !== times.length);
  const schedule = $derived({
    interval: automatic && frequency === "interval" ? interval : 0,
    reportTimes: automatic && frequency !== "interval" ? [...times].sort() : [],
    weekdaysOnly: automatic && frequency === "weekdays",
  });
  let dailyRuns = $state(initial?.dailyRuns ?? (initial?.interval || initial?.reportTimes?.length ? 0 : 4));
  let workerUSD = $state(initial?.workerUSD ?? 0);
  let workerCap = $state(initial?.workerCap ?? 0);
  const onAttention = $derived(watch && attention);
  if (preset && preset !== "edit") {
    const profile = profiles.find(p => p.name === ({ci:"Release watch",security:"Security",schedule:"Delivery",linear:"Triage"})[preset]);
    if (profile && !initial) choose(profile);
    else if (profile && !initial?.routine && preset !== "linear") routine = profile.routine;
  }
  async function save() {
    const ids = new Set(work.data.managers.map(m => m.id));
    const ok = await work.change({ op: "manager", manager: {
      id: workspace ? "lola" : initial?.id, rev: initial?.rev, avatar, name, instructions, memory, agent, all, watch,
      workerUSD, workerCap, autoPlan, dependabot, onAttention: onAttention && eventKind === "all", onCI: onAttention && eventKind === "ci", dailyRuns: automatic || onAttention || autoPlan ? dailyRuns : 0,
      projects: all ? [] : projects, exclude, ...schedule, routine,
    }});
    if (ok && work.page === "settings") {
      const id = initial?.id ?? work.data.managers.find(m => !ids.has(m.id))?.id;
      if (preset) work.go("automations");
      else if (forTicket) work.create({ ...seed, manager:id });
      else work.go("chat", id);
    }
  }
  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (automatic || onAttention || autoPlan) {
      const triggers = [automatic && reportSchedule(schedule) + (dependabot ? " including unchanged work" : " when work changes"), onAttention && (eventKind === "ci" ? "on CI failures" : "when sessions need attention"), autoPlan && "on new routed Linear issues"].filter(Boolean).join(" and ");
      confirm.ask({ title: "Confirm automatic triggers?", subject: name, body: "Run " + triggers + ". Each run uses a model call. Reports and draft plans cannot start workers." + (dependabot ? " Reports send scoped Dependabot alert metadata to the manager provider." : ""),
        detail: dailyRuns ? "Up to " + dailyRuns + " automatic runs per UTC day." : "No daily limit on scheduled calls.",
        confirmLabel: "Save manager", confirmVariant: "primary", onConfirm: () => void save() });
    } else void save();
  }
  function remove() {
    if (!initial) return;
    confirm.ask({ title: "Remove manager?", subject: initial.name, body: "Its automatic triggers will also stop.", confirmLabel: "Remove manager",
      onConfirm: async () => { if (await work.change({ op:"removeManager", managerId:initial.id, rev:initial.rev })) work.go("chat"); } });
  }
</script>

<form class="work-form" onsubmit={submit}>
  {#if workspace}
    <p class="text-prose text-ink-2">Your workspace manager is the default conversation. Choose which projects Lola can see. You can pause this manager at any time. Watch also shows available Brain summaries here. Brain keeps its own settings.</p>
  {:else if !initial}
    {#if forTicket}
      <p class="text-prose text-ink-2">First, name the manager and choose the projects it can access. Next, you’ll enter the ticket details.</p>
    {:else}
      <p class="text-prose text-ink-2">Choose a starting point or write your own brief. You can ask for a plan before starting any work.</p>
    {/if}
    <div class="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,240px),1fr))]">
      {#each profiles as p}
        <button type="button" class="flex items-center gap-3 rounded-lg border border-edge px-3 py-2 text-left hover:bg-sel aria-pressed:border-accent aria-pressed:bg-sel"
          aria-pressed={selected?.name === p.name} onclick={() => choose(p)}>
          <LolaSprite name={p.name} instructions={p.purpose} size={52} preview/>
          <span><span class="block font-medium">{p.name}</span><span class="block text-sm text-ink-2">{p.hint}</span></span>
        </button>
      {/each}
    </div>
    {#if selected}<p class="text-sm text-faint">{selected.suggestion} Automatic runs require your approval.</p>{/if}
  {/if}
  <div class="flex items-end gap-3">
    <button type="button" class="rounded-lg hover:bg-sel" aria-label="Customize avatar" aria-expanded={customizing} onclick={() => customizing = !customizing}>
      <LolaSprite {name} {instructions} {avatar} size={72} preview/>
    </button>
    <label class="min-w-0 flex-1">Name<input required maxlength="100" placeholder="Delivery" bind:value={name} /></label>
    <Button variant="secondary" size="md" onclick={() => customizing = !customizing}>Avatar</Button>
  </div>
  {#if customizing}
    <div class="flex flex-wrap items-center gap-2">
      <Button selected={!avatar} onclick={() => avatar = 0}>Automatic</Button>
      {#each outfits as outfit,i}
        <button type="button" class="rounded-lg border border-transparent p-1 hover:bg-sel aria-pressed:border-accent" aria-pressed={avatar === i+1} aria-label={"Choose " + outfit + " Lola"} title={outfit} onclick={() => avatar = i+1}>
          <LolaSprite {name} avatar={i+1} size={54} preview/>
        </button>
      {/each}
      <p class="w-full text-sm text-faint">Automatic matches Lola’s outfit to the name and instructions. Hover or focus to preview her poses.</p>
    </div>
  {/if}
  <label>Standing instructions<textarea rows="3" maxlength="4000" placeholder="What should this manager do?" bind:value={instructions}></textarea></label>
  <label class="flex items-center gap-2"><Checkbox bind:checked={all} /> All projects, including future projects</label>
  {#if !all}
    <WorkProjects label="Projects" bind:selected={projects} />
  {/if}
  {#if all || exclude.length || projects.some(id => store.projectByName(id)?.kind === "stack")}
    <WorkProjects label="Exclude" bind:selected={exclude}
      allowed={all ? undefined : store.projects.filter(p => p.stack && projects.includes(p.stack)).map(p => p.name)} />
  {/if}
  <label>Manager agent
    <Select bind:value={agent}>
      <option value="">Workspace default</option><option value="claude">Claude</option><option value="codex">Codex</option>
    </Select>
  </label>
  <div class="grid gap-1.5">
    <label>Memory<textarea rows="2" maxlength="4000" placeholder="Preferences for every conversation" bind:value={memory}></textarea></label>
    <p class="text-sm text-faint">Review memory when changing scope. Leave out credentials and private data.</p>
  </div>
  <fieldset class="mt-2 border-t border-edge pt-3">
    <legend class="pr-3 font-medium">Triggers</legend>
    <div class="grid min-w-0 grid-cols-1 gap-4">
      <div class="grid gap-1">
        <label class="flex items-center gap-2"><Checkbox bind:checked={watch} /> Watch project sessions</label>
        <p class="pl-[22px] text-sm text-faint">Record PR failures and questions locally without a model call. {watch ? "" : "Turn this on to enable attention reports."}</p>
        {#if watch}
          <div class="ml-[22px] mt-2 grid gap-1">
            <label class="flex items-center gap-2"><Checkbox bind:checked={attention} /> Run the prompt when sessions need attention</label>
            {#if attention}
              <label class="ml-[22px] max-w-xs">Report on
                <Select bind:value={eventKind}>
                  <option value="all">All attention alerts</option>
                  <option value="ci">CI failures only</option>
                </Select>
              </label>
            {/if}
            <p class="pl-[22px] text-sm text-faint">Uses a model call. Groups new alerts and waits at least 15 minutes after setup or the last run.</p>
          </div>
        {/if}
      </div>
      <div class="grid gap-2">
        <label class="flex items-center gap-2"><Checkbox bind:checked={automatic} /> Run the prompt on a schedule</label>
        {#if automatic}
          <div class="grid gap-2 pl-[22px]">
            <div class="flex flex-wrap items-start gap-3">
              <label class="w-44">Repeat
                <Select bind:value={frequency}>
                  <option value="daily">Daily</option>
                  <option value="weekdays">Monday to Friday</option>
                  <option value="interval">Custom interval</option>
                </Select>
              </label>
              {#if frequency === "interval"}
                <label class="w-44">Minutes<input type="number" min="15" max="10080" required bind:value={interval} /></label>
              {:else}
                <div class="grid gap-2">
                  {#each times as _, i}
                    <div class="flex items-end gap-2">
                      <label class="w-36">{i ? "Also at" : "At"}<input type="time" required bind:value={times[i]} /></label>
                      {#if times.length > 1}
                        <Button aria-label={"Remove time " + (i+1)} onclick={() => times.splice(i,1)}>Remove</Button>
                      {/if}
                    </div>
                  {/each}
                  {#if times.length < 8}
                    <Button class="justify-self-start" onclick={() => times.push("")}>+ Add time</Button>
                  {/if}
                  {#if duplicate}<p role="alert" class="text-sm text-orange">Choose distinct times.</p>{/if}
                </div>
              {/if}
            </div>
            <p class="text-sm text-faint">{frequency === "interval" ? "15 minutes to 7 days." : "Local time on the computer running Lola."} {dependabot ? "Dependabot reports use a model call at every scheduled check." : "Checks use a model call on the first run or when work changes."}</p>
          </div>
        {/if}
      </div>
      <div class="grid gap-1">
        <label class="flex items-center gap-2"><Checkbox bind:checked={autoPlan} /> Plan incoming Linear issues</label>
        <p class="pl-[22px] text-sm text-faint">Send new routed issue descriptions to the manager provider for draft subtasks. Set work_manager in the project configuration to route issues here.</p>
      </div>
    </div>
  </fieldset>
  <fieldset class="mt-2 border-t border-edge pt-3">
    <legend class="pr-3 font-medium">Reports</legend>
    <div class="grid gap-1.5">
      <label class="flex items-center gap-2"><Checkbox bind:checked={dependabot}/> Include open Dependabot alerts</label>
      <p class="mb-2 pl-[22px] text-sm text-faint">Each report reads up to 10 recent alerts per repository through GitHub CLI, for up to 12 scoped repositories. Package names, alert IDs and severity go to your manager provider.</p>
      <label>Read-only prompt<textarea required={automatic || onAttention || dependabot} rows="2" maxlength="4000" placeholder="Summarize changes that need my attention." bind:value={routine}></textarea></label>
      <p class="text-sm text-faint">{automatic || onAttention || dependabot ? "Required for automatic and Dependabot reports." : "Optional. Save a prompt to use Run once in Work details."} Linear plans use the incoming issue separately.</p>
    </div>
  </fieldset>
  {#if onAttention || automatic || autoPlan}
    <fieldset class="mt-2 border-t border-edge pt-3">
      <legend class="pr-3 font-medium">Run limits</legend>
      <div class="grid gap-1.5">
        <label>Automatic runs per UTC day<input type="number" min={onAttention || autoPlan ? 1 : 0} max="96" required bind:value={dailyRuns} /></label>
        <p class="text-sm text-faint">Reports and Linear plans share this limit, including failed attempts. Manual runs are excluded. {onAttention || autoPlan ? "Choose 1–96 runs." : "Use 0 for no daily limit."}</p>
      </div>
    </fieldset>
  {/if}
  <fieldset class="mt-2 grid gap-4 border-t border-edge pt-3">
    <legend class="pr-3 font-medium">Worker limits</legend>
    <div class="grid gap-1.5">
      <label>Daily worker budget (USD)<input type="number" min="0" max="1000000" step="0.01" required bind:value={workerUSD} /></label>
      <p class="text-sm text-faint">Hold new Work launches once recorded costs reach this amount today. Running sessions continue. Estimates can lag and exclude manager calls. Use 0 for no limit.</p>
    </div>
    <div class="grid gap-1.5">
      <label>Concurrent workers<input type="number" min="0" max="16" required bind:value={workerCap} /></label>
      <p class="text-sm text-faint">Limits workers launched by this manager across plans. Use 0 to keep the plan, project and workspace limits only.</p>
    </div>
  </fieldset>
  <div class="flex flex-wrap items-center gap-2 border-t border-edge pt-4">
    <Button type="submit" variant="primary" size="md" loading={work.saving === "manager"} disabled={duplicate || !!work.saving || !name.trim() || (!all && !projects.length) || ((automatic || onAttention || dependabot) && !routine.trim())}>{initial ? "Save manager" : forTicket ? "Create manager and continue" : "Create manager"}</Button>
    <Button onclick={() => preset ? work.go("automations") : forTicket ? work.go("tickets") : work.go("chat", initial?.id)}>Cancel</Button>
    {#if initial && !workspace && !work.data.tickets.some(t => t.manager === initial.id)}
      <Button variant="danger" class="ml-auto" onclick={remove}>Remove manager</Button>
    {/if}
  </div>
</form>
