<script lang="ts">
  import { DaemonService } from "@bindings/desktop";
  import type { AvatarScene } from "$lib/work";
  import { checks, dayStart, when } from "./calendar";
  import { type Automation, reportSchedule } from "$lib/work";
  import { untrack } from "svelte";
  import { work, managerAllows } from "$lib/work.svelte";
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
  import { customKey } from "./character";
  import LolaSprite from "./LolaSprite.svelte";
  let avatarBrief = $state(initial?.avatarBrief ?? "");
  let variant = $state(initial?.avatarVariant ?? "");
  function regenerate() {
    avatar=0;
    variant=crypto.randomUUID();
  }
  import { profiles } from "./profiles";
  const preset = untrack(() => work.automation);
  const additional = !!initial && (preset==="security" || preset==="schedule" || preset==="ci");
  const primary = additional ? undefined : preset;
  let reports = $state<Automation[]>((initial?.automations ?? []).map(a=>({...a,at:a.at || "06:00",disabled:!!a.disabled,dependabot:!!a.dependabot})));
  function addReport(kind = "schedule") {
    const profile = profiles.find(p=>p.name===(kind==="security" ? "Security" : kind==="ci" ? "Release watch" : "Delivery"))!;
    reports.push({disabled:false,name:profile.name+" "+(reports.length+1),trigger:kind==="security" ? "weekdays" : kind==="ci" ? "ci" : "daily",at:"06:00",prompt:profile.routine,dependabot:kind==="security"});
  }
  if(additional) addReport(preset);
  let dependabot = $state(primary === "security" || !!initial?.dependabot);
  let avatar = $state(initial?.avatar ?? 0);
  let selected = $state<(typeof profiles)[number]>();
  let creatingAvatar = $state(false);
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
    work.previewOutfit = { id, avatar, name, instructions, variant };
    return () => { work.previewOutfit = undefined; };
  });
  let agent = $state(initial?.agent ?? "");
  const saved = $derived(work.data.managers.find(m=>m.id===initial?.id));
  const avatarSource = $derived(saved && (saved.avatarBrief || "")===avatarBrief && (saved.avatarVariant || "")===variant && saved.name===name.trim() && (saved.instructions || "")===instructions && (saved.agent || "")===agent ? saved : undefined);
  const createAvatar = $derived(!!customKey(name,instructions,avatar,variant) && !avatarSource?.scene && (!avatarSource?.avatarStatus || avatarSource.avatarStatus==="failed"));
  const draft = $derived(createAvatar && !initial?.paused && !avatarSource
    ? JSON.stringify({op:"previewAvatar",manager:{name:name.trim(),instructions,avatarBrief,avatarVariant:variant,agent}})
    : "");
  let result = $state.raw<{key:string; scene?:AvatarScene; error?:string}>();
  const preview = $derived(draft && result?.key===draft ? result : undefined);
  const waiting = $derived(!!draft && !preview);
  const activePreviews = new Set<Promise<void>>();
  $effect(() => {
    const key=draft;
    if (!key) return;
    let stale=false;
    const timer=setTimeout(async()=>{
      // Allow the latest draft to overtake a slow obsolete one, within
      // the daemon's two-job limit. Coalesce any further edits.
      if (activePreviews.size>=2) await Promise.race(activePreviews);
      if (stale) return;
      const job=(async()=>{
        try {
          const scene=JSON.parse(await DaemonService.WorkChange(key)) as AvatarScene;
          if (!scene?.frames?.length || (!scene.layers?.length && !scene.gear)) throw new Error("Missing artwork");
          if (!stale) result={key,scene};
        } catch (error) {
          const reason=String(error).replace(/^(?:(?:Runtime)?Error:\s*)+/i,"");
          const message=/unique request ID required|unknown Work action/i.test(reason)
            ? "Update and restart the Lola daemon to preview avatars."
            : /timeout|deadline exceeded/i.test(reason) ? "Preview timed out. Restart the desktop app if it was recently updated."
            : reason.slice(0,160);
          if (!stale) result={key,error:message};
        }
      })();
      activePreviews.add(job);
      void job.finally(()=>activePreviews.delete(job));
    },instructions.trim() || avatarBrief.trim() ? 1200 : 700);
    return ()=>{stale=true; clearTimeout(timer);};
  });
  let projects = $state(initial?.projects.slice() ?? seed.projects?.slice() ?? [...nav.scopeNames]);
  let exclude = $state(initial?.exclude.slice() ?? []);
  let all = $state(initial?.all ?? false);
  let memory = $state(initial?.memory ?? "");
  let interval = $state(initial?.interval || 1440);
  let routine = $state(initial?.routine ?? "");
  let watch = $state(primary === "ci" || !!initial?.watch);
  let autoPlan = $state(primary === "linear" || !!initial?.autoPlan);
  let attention = $state(primary === "ci" || !!initial?.onAttention || !!initial?.onCI);
  let eventKind = $state(primary === "ci" || initial?.onCI ? "ci" : "all");
  let frequency = $state(initial?.interval ? "interval" : initial?.weekdaysOnly || (primary === "security" && !initial?.reportTimes?.length) ? "weekdays" : "daily");
  let times = $state(initial?.reportTimes?.length ? [...initial.reportTimes] : ["06:00"]);
  let automatic = $state(primary === "schedule" || primary === "security" || !!initial?.interval || !!initial?.reportTimes?.length);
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
  if (!additional && preset && preset !== "edit") {
    const profile = profiles.find(p => p.name === ({ci:"Release watch",security:"Security",schedule:"Delivery",linear:"Triage"})[preset]);
    if (profile && !initial) choose(profile);
    else if (profile && !initial?.routine && preset !== "linear") routine = profile.routine;
  }
  const enabled = $derived(reports.filter(a=>!a.disabled));
  const events = $derived(enabled.filter(a=>a.trigger==="ci" || a.trigger==="attention"));
  const capped = $derived(onAttention || autoPlan || events.length>0);
  const paid = $derived(capped || automatic || enabled.length>0);
  const scoped = $derived(store.projects.filter(p=>managerAllows({projects,all,exclude},p)));
  const overlap = $derived(work.data.managers.filter(m=>m.id!==initial?.id && !m.paused && (m.watch || m.automations?.some(a=>!a.disabled && ["ci","attention"].includes(a.trigger))) && scoped.some(p=>managerAllows(m,p))));
  const matching = $derived(store.rosterSessions.filter(s=>scoped.some(p=>p.name===s.project) && (s.delivery==="ci_failed" || work.waiting.some(w=>w.id===s.id))));
  const now = new Date();
  const next = $derived(checks(schedule,now,dayStart(now,8)).slice(0,3));
  async function save() {
    const ids = new Set(work.data.managers.map(m => m.id));
    const ok = await work.change({ op: "manager", createAvatar: createAvatar || undefined, manager: {
      id: workspace ? "lola" : initial?.id, rev: initial?.rev, avatar, avatarBrief, avatarVariant:variant, name, instructions, memory, agent, all, watch,
      workerUSD, workerCap, autoPlan, dependabot, onAttention: onAttention && eventKind === "all", onCI: onAttention && eventKind === "ci", automations:reports, dailyRuns: paid ? dailyRuns : 0,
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
    if (paid) {
      const triggers = [automatic && reportSchedule(schedule) + (dependabot ? " including unchanged work" : " when work changes"), onAttention && (eventKind === "ci" ? "on CI failures" : "when sessions need attention"), autoPlan && "on new routed Linear issues", ...enabled.map(a=>a.name+" ("+a.trigger+(["daily","weekdays"].includes(a.trigger) ? " "+a.at : "")+")")].filter(Boolean).join(" and ");
      confirm.ask({ title: "Confirm automatic triggers?", subject: name, body: "Run " + triggers + ". Each run uses a model call. Reports and draft plans cannot start workers." + (dependabot || enabled.some(a=>a.dependabot) ? " Reports send scoped Dependabot alert metadata to the manager provider." : ""),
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
    <div class="grid auto-rows-fr gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,240px),1fr))]">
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
      <LolaSprite {name} {instructions} {avatar} {variant} source={avatarSource} draftScene={preview?.scene} pending={waiting} size={72} bind:loading={creatingAvatar} preview/>
    </button>
    <div class="grid min-w-0 flex-1 gap-1.5">
      <div class="flex flex-wrap items-center justify-between gap-x-2">
        <label for="manager-name">Name</label>
        {#if waiting}
          <span role="status" class="text-sm text-accent-ink" title="After a typing pause, the manager provider receives your draft name, instructions and appearance preferences.">Creating avatar… · 1 model call</span>
        {:else if preview?.error}
          <button type="button" class="text-sm text-orange" onclick={regenerate}>Retry preview</button>
        {:else if creatingAvatar}
          <span role="status" class="text-sm text-accent-ink">Creating avatar…</span>
        {:else if createAvatar && !preview}
          <span class="text-sm text-faint">{initial?.paused ? "Generates on resume" : "Generate on save"}</span>
        {/if}
      </div>
      <input id="manager-name" required maxlength="100" placeholder="Delivery" bind:value={name} />
    </div>
    <Button variant="secondary" size="md" onclick={() => customizing = !customizing}>Customize</Button>
  </div>
  {#if preview?.error}
    <p role="status" class="text-sm text-orange">{preview.error}</p>
  {/if}
  {#if customizing}
    <div class="grid gap-3 rounded-lg border border-line p-3">
      <label>Appearance and motion
        <textarea rows="2" maxlength="500" placeholder="Optional outfit, accessories or signature gesture" bind:value={avatarBrief} oninput={() => { if (!variant || variant===initial?.avatarVariant) regenerate(); }}></textarea>
      </label>
      <div class="flex items-center justify-between gap-2">
        <span class="text-sm text-faint">Each new preview uses one model call.</span>
        <Button variant="secondary" disabled={!name.trim()} onclick={regenerate}>Regenerate</Button>
      </div>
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
  <details class="mt-2 rounded-lg border border-edge p-3" open={watch}>
    <summary class="cursor-pointer font-medium">Session notifications
      <span class="ml-2 text-sm text-faint">{onAttention ? (eventKind==="ci" ? "CI reports" : "Attention reports") : watch ? "Local copy" : "Needs you only"}</span>
    </summary>
    <p class="mt-1 mb-3 text-sm text-faint">Lola checks sessions once for the workspace. Needs you shows alerts even when this manager is off.</p>
    <div class="grid min-w-0 grid-cols-1 gap-4">
      <div class="grid gap-1">
        <label class="flex items-center gap-2"><Checkbox bind:checked={watch} /> Watch project sessions</label>
        <p class="pl-[22px] text-sm text-faint">Copy alerts into this conversation without a model call.</p>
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
    </div>
  </details>
  <fieldset class="mt-2 border-t border-edge pt-3">
    <legend class="pr-3 font-medium">Automatic actions</legend>
    <div class="grid gap-4">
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
    <legend class="pr-3 font-medium">Default report</legend>
    <div class="grid gap-1.5">
      <label class="flex items-center gap-2"><Checkbox bind:checked={dependabot}/> Include open Dependabot alerts</label>
      <p class="mb-2 pl-[22px] text-sm text-faint">Each report reads up to 10 recent alerts per repository through GitHub CLI, for up to 12 scoped repositories. Package names, alert IDs and severity go to your manager provider.</p>
      <label>Read-only prompt<textarea required={automatic || onAttention || dependabot} rows="2" maxlength="4000" placeholder="Summarize changes that need my attention." bind:value={routine}></textarea></label>
      <p class="text-sm text-faint">{automatic || onAttention || dependabot ? "Required for automatic and Dependabot reports." : "Optional. Save a prompt to use Run once in Work details."} Linear plans use the incoming issue separately.</p>
    </div>
  </fieldset>
  <fieldset class="mt-2 grid gap-3 border-t border-edge pt-3">
    <legend class="pr-3 font-medium">Independent reports</legend>
    {#each reports as a,i}
      <div class="grid gap-3 rounded-lg border border-edge p-3">
        <div class="flex items-end gap-2">
          <label class="min-w-0 flex-1">Report name<input required maxlength="80" bind:value={a.name}/></label>
          <Button onclick={()=>reports.splice(i,1)}>Remove</Button>
        </div>
        <div class="flex flex-wrap gap-3">
          <label class="w-48">Trigger
            <Select bind:value={a.trigger}>
              <option value="daily">Daily</option><option value="weekdays">Monday to Friday</option>
              <option value="ci">CI failures</option><option value="attention">Session alerts</option>
            </Select>
          </label>
          {#if a.trigger==="daily" || a.trigger==="weekdays"}
            <label class="w-36">Local time<input required type="time" bind:value={a.at}/></label>
          {/if}
        </div>
        <label>Report prompt<textarea rows="2" required maxlength="4000" bind:value={a.prompt}></textarea></label>
        <label class="flex items-center gap-2"><Checkbox bind:checked={a.dependabot}/> Include Dependabot alerts</label>
        <label class="flex items-center gap-2"><Checkbox bind:checked={a.disabled}/> Pause this report</label>
      </div>
    {/each}
    {#if reports.length<8}<Button class="justify-self-start" variant="secondary" onclick={()=>addReport()}>+ Add report</Button>{/if}
    {#if reports.length>8}<p role="alert">Remove a report to stay within the eight-report limit.</p>{/if}
  </fieldset>
  {#if paid || watch}
    <section class="grid gap-2 rounded-lg border border-edge bg-panel p-3 text-sm text-ink-2">
      <h3 class="font-medium text-ink">Preview · {scoped.length} projects</h3>
      {#if automatic && next.length}<p>Default report · {next.map(when).join(" · ")}</p>{/if}
      {#each enabled as a}
        {@const timed = a.trigger==="daily" || a.trigger==="weekdays"}
        <p>{a.name} · {timed ? checks({interval:0,weekdaysOnly:a.trigger==="weekdays",reportTimes:[a.at]},now,dayStart(now,8)).slice(0,3).map(when).join(" · ") : (a.trigger==="ci" ? "New CI failures" : "New session alerts")}</p>
      {/each}
      {#if watch || events.length}
        <p>{matching.length} current session alerts · {matching.filter(s=>s.delivery==="ci_failed").length} CI failures</p>
        {#each matching.slice(0,5) as session}
          <p class="truncate">{session.title || session.id} · {session.delivery==="ci_failed" ? "CI failure" : "Needs attention"}</p>
        {/each}
        {#if overlap.length}<p class="text-orange">Also watching these projects: {overlap.map(m=>m.name).join(", ")}. Session checks are shared. Each enabled report can use a separate model call.</p>{/if}
      {/if}
      {#if events.length + Number(onAttention)>1}<p class="text-orange">More than one report can respond to the same alert. Each uses a model call.</p>{/if}
      {#if autoPlan}<p>Draft plans for new routed Linear issues only.</p>{/if}
      <p>Estimated checks only. This preview makes no model calls and starts no workers.</p>
    </section>
  {/if}
  {#if paid}
    <fieldset class="mt-2 border-t border-edge pt-3">
      <legend class="pr-3 font-medium">Run limits</legend>
      <div class="grid gap-1.5">
        <label>Automatic runs per UTC day<input type="number" min={capped ? 1 : 0} max="96" required bind:value={dailyRuns} /></label>
        <p class="text-sm text-faint">Reports and Linear plans share this limit, including failed attempts. Manual runs are excluded. {capped ? "Choose 1–96 runs." : "Use 0 for no daily limit."}</p>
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
    <Button type="submit" variant="primary" size="md" loading={work.saving === "manager"} disabled={reports.length>8 || duplicate || !!work.saving || !name.trim() || (!all && !projects.length) || ((automatic || onAttention || dependabot) && !routine.trim())}>{initial ? "Save manager" : forTicket ? "Create manager and continue" : "Create manager"}</Button>
    <Button onclick={() => preset ? work.go("automations") : forTicket ? work.go("tickets") : work.go("chat", initial?.id)}>Cancel</Button>
    {#if initial && !workspace && !work.data.tickets.some(t => t.manager === initial.id)}
      <Button variant="danger" class="ml-auto" onclick={remove}>Remove manager</Button>
    {/if}
  </div>
</form>
