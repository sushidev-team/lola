<script lang="ts">
  import { DaemonService } from "@bindings/desktop";
  import { managerCapabilities, missingAccess, type AutomationTemplate, type AvatarScene, type ManagerCapabilities } from "$lib/work";
  import { timingIssue } from "./calendar";
  import { automationSummary, checkedWorker, eventFor, nameIssue, needsDestination, newReport, placeholderIn, profileFor, publishes, reportsFor, serializeReports, usesWorker, type ReportDraft } from "./automations";
  import { tick, untrack, type Snippet } from "svelte";
  import AutomationReview from "./AutomationReview.svelte";
  import AutomationRows from "./AutomationRows.svelte";
  import AutomationTemplates from "./AutomationTemplates.svelte";
  import { work, managerAllows, scopeOf } from "$lib/work.svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { agentName } from "$lib/ssh";
  import { confirm } from "$lib/confirm.svelte";
  import Button from "../Button.svelte";
  import EditorLayout from "../EditorLayout.svelte";
  import Icon from "../Icon.svelte";
  import HelpText from "../HelpText.svelte";
  import PlanUsage from "../PlanUsage.svelte";
  import Checkbox from "../Checkbox.svelte";
  import Chevron from "../Chevron.svelte";
  import Select from "../Select.svelte";
  import WorkHeader from "./WorkHeader.svelte";
  import WorkProjects from "./WorkProjects.svelte";

  let { menuButton }: {menuButton:Snippet} = $props();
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
  import AutomationSchedule from "./AutomationSchedule.svelte";
  import ReportOptions from "./ReportOptions.svelte";
  const preset = untrack(() => work.automation);
  const template = !!preset && preset!=="edit";
  const additional = template && (!!initial || workspace);
  const initialReports = reportsFor(initial);
  const initialCount = initialReports.length+Number(!!initial?.autoPlan);
  let avatar = $state(initial?.avatar ?? ((preset==="competitors" || preset==="updates") && !additional ? 3 : 0));
  let selected = $state<(typeof profiles)[number]>();
  let creatingAvatar = $state(false);
  let customizing = $state(false);
  function choose(p: typeof profiles[number]) {
    if (!name || name === selected?.name) name = p.name;
    if (!instructions || instructions === selected?.purpose) instructions = p.purpose;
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
  const workspaceAgent = $derived(store.status?.workDefaultAgent);
  const agentMissing = $derived(!agent && workspaceAgent==="opencode");
  const defaultLabel = $derived(workspaceAgent ? "Workspace default ("+agentName(workspaceAgent)+")" : "Workspace default");
  const saved = $derived(work.data.managers.find(m=>m.id===initial?.id));
  const avatarSource = $derived(saved && (saved.avatarBrief || "")===avatarBrief && (saved.avatarVariant || "")===variant && saved.name===name.trim() && (saved.instructions || "")===instructions && (saved.agent || "")===agent ? saved : undefined);
  const createAvatar = $derived(!agentMissing && !(additional && avatarSource) && !!customKey(name,instructions,avatar,variant) && !avatarSource?.scene && (!avatarSource?.avatarStatus || avatarSource.avatarStatus==="failed"));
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

  let watch = $state(!!initial?.watch);
  let autoPlan = $state(!!initial?.autoPlan || preset==="linear");
  let reports = $state(initialReports);
  let grants = $state(managerCapabilities(initial));
  // Zero (unlimited) is omitted on the wire, including for named schedules.
  let dailyRuns = $state(initial?.dailyRuns ?? (initialCount ? 0 : 4));
  let workerUSD = $state(initial?.workerUSD ?? 0);
  let workerCap = $state(initial?.workerCap ?? 0);
  let checking = $state(false);
  function ensureWorkerLimits() {
    if (!dailyRuns) dailyRuns=1;
    if (!workerCap) workerCap=1;
  }
  let showEstimate = $state(!!initial?.workerUSD);
  const quotas = $derived(store.status?.usage?.quotas ?? []);
  let editingManager = $state(!preset);
  let mode = $state<"list"|"templates"|"report"|"intake">("list");
  let activeIndex = $state(-1);
  let directEntry = $state(template);
  let returning = $state<keyof ManagerCapabilities>();
  let editor:HTMLFormElement;
  let content:HTMLDivElement;
  let accessPanel:HTMLFieldSetElement;
  const active = $derived(mode==="report" ? reports[activeIndex] : undefined);
  const count = $derived(reports.length+Number(autoPlan));
  const needsScope = $derived(!all && !projects.length);
  const scopeText = $derived(scopeOf({projects,all,exclude}));
  const agentLabel = $derived(agent ? agentName(agent) : defaultLabel);
  const full = $derived(reports.length>=9);
  const scoped = $derived(store.projects.filter(p=>managerAllows({projects,all,exclude},p)));
  const held = $derived(reports.filter(a=>!a.disabled && missingAccess(grants,a)));
  const setupAccess = $derived(held.find(a=>a.added || (publishes(a.output) && !grants.dependabot && !initial?.capabilities?.dependabot)));
  const scheduled = $derived(reports.filter(a=>!a.disabled && !a.pages && !missingAccess(grants,a) && a.timing.trigger!=="manual"));
  const events = $derived(scheduled.filter(a=>eventFor(a)));
  const direct = $derived(scheduled.filter(a=>a.output==="linear" || a.output==="lola"));
  const needsWorkers = $derived(reports.some(a=>usesWorker(a.output)));
  const activeWorker = $derived(active && usesWorker(active.output));
  const workers = $derived(scheduled.filter(a=>usesWorker(a.output)));
  const merge = $derived(workers.some(a=>a.output==="merge"));
  const publish = $derived(workers.some(a=>publishes(a.output)));
  const capped = $derived(autoPlan || events.length>0 || direct.length>0 || needsWorkers);
  const invalidLimit = $derived(!Number.isInteger(dailyRuns) || dailyRuns<(capped ? 1 : 0) || dailyRuns>96);
  const automaticCount = $derived(scheduled.length + Number(autoPlan));
  const automatic = $derived(automaticCount > 0);
  const review = $derived(automationSummary(scheduled,autoPlan,id=>store.displayNameFor(id)));
  const reviewTitle = $derived(merge ? "Allow automatic merges?" : publish ? "Allow automatic pull requests?"
    : workers.length ? "Allow automatic workers?" : direct.length ? "Allow automatic task creation?"
    : review.length===1 ? review[0].title : "Review "+review.length+" automations");
  const provider = $derived(agent ? agentName(agent) : workspaceAgent ? agentName(workspaceAgent) : "Workspace default");
  const activity = $derived.by(() => {
    if (initial?.paused) return "Paused";
    if (!automatic) return !held.length ? "On demand" : held.length === 1 ? "Automation on hold" : held.length + " automations on hold";
    const onSave = scheduled.some(a=>a.added) || (autoPlan && !initial?.autoPlan);
    return automaticCount + (automaticCount === 1 ? " automation" : " automations") + (onSave ? " on save" : " enabled");
  });
  const showAutomationList = $derived(!editingManager && mode !== "list" && (mode !== "templates" || count > 0));
  const managerHelp = workspace ? {
    label:"workspace manager",
    detail:"Your default chat for priorities, blockers and task proposals across the projects you select. Choose an automation for regular checks. You can pause this manager at any time. It can’t be deleted.",
  } : undefined;
  const overlap = $derived(work.data.managers.filter(m=>m.id!==initial?.id && !m.paused &&
    reportsFor(m).some(a=>!a.disabled && !a.pages && eventFor(a) && !missingAccess(m.capabilities,a)) && scoped.some(p=>managerAllows(m,p))));
  const matching = $derived(store.rosterSessions.filter(s=>scoped.some(p=>p.name===s.project) && (s.delivery==="ci_failed" || work.waiting.some(w=>w.id===s.id))));
  const profileIncomplete = $derived(needsScope || agentMissing || !name.trim());
  const creating = $derived(additional && count>initialCount);
  const saveLabel = $derived(creating ? "Create automation" : initial ? "Save manager" : forTicket ? "Create manager and continue" : "Create manager");
  function incomplete(a:ReportDraft) {
    return !!(nameIssue(a,reports) || !a.prompt.trim() || placeholderIn(a.prompt) || timingIssue(a.timing) || needsDestination(a,scoped));
  }
  const invalid = $derived(reports.find(incomplete));

  function scrollTop() {
    if (content) content.scrollTop=0;
  }
  function openSettings(manager:boolean) {
    if (manager===editingManager) return;
    const target = !manager && active && returning;
    editingManager=manager;
    returning=undefined;
    scrollTop();
    if (target) void tick().then(()=>editor?.querySelector<HTMLElement>('[data-inputs] [data-source="'+target+'"] :is(button,input):enabled')?.focus());
  }
  function openList() {
    directEntry=false;
    mode="list";
    activeIndex=-1;
    scrollTop();
  }
  function openReport(a:ReportDraft) {
    activeIndex=reports.indexOf(a);
    mode="report";
    editingManager=false;
    scrollTop();
  }
  async function manageAccess(capability:keyof ManagerCapabilities = active?.web && !grants.web ? "web" : "dependabot") {
    openSettings(true);
    returning=capability;
    await tick();
    accessPanel.scrollIntoView?.({block:"nearest"});
    accessPanel.querySelector<HTMLInputElement>('[name="'+capability+'"]')?.focus({preventScroll:true});
  }
  function start(kind:AutomationTemplate, fromPicker=false) {
    if (kind==="linear") {
      autoPlan=true;
      mode="intake";
    } else {
      if (reports.length>=9) return;
      const primary = !reports.some(a=>a.primary) && (!fromPicker || !additional || reports.length===8);
      const a = newReport(kind,reports,primary,selected ?? profiles.find(p=>p.purpose===instructions));
      // A template can prefill grants for a new manager. An existing
      // manager needs an explicit change in Settings for any new access.
      if (fromPicker && !initial) {
        grants.web=a.web;
        grants.dependabot=a.dependabot;
      }
      reports.push(a);
      openReport(reports[reports.length-1]);
    }
    scrollTop();
  }
  if (preset==="edit") {
    const reportKey = untrack(()=>work.report);
    const match = untrack(()=>reports.find(a=>(a.primary ? "" : a.name)===reportKey));
    if (match) {
      openReport(match);
      directEntry=true;
    }
  } else if (preset) {
    if (!initial && !workspace && preset!=="custom") {
      const profile = profileFor(preset);
      name=profile.name;
      instructions=profile.purpose;
    }
    start(preset,true);
  }

  // A grant, a report row or an avatar preview is one step inside this
  // editor. The window back button must not throw away the in-memory draft.
  function draftState() {
    return JSON.stringify([name,instructions,memory,avatar,variant,avatarBrief,agent,projects,exclude,all,watch,
      workerUSD,workerCap,autoPlan,grants,dailyRuns,reports.map(({worker:_,...a})=>a)]);
  }
  const baseline = untrack(draftState);
  $effect(() => work.onEdit(() => draftState() === baseline ? undefined : {
    title:"Discard manager changes?", subject:name || "New manager",
    body:"Your edits to this manager and its automations haven’t been saved.",
    confirmLabel:"Discard changes",
  }));
  $effect(() => {
    if (editingManager && customizing) return work.onBack("manager settings", () => { customizing=false; });
    if (editingManager && (returning || active || mode==="intake")) {
      const target = mode==="intake" ? "Linear planning" : active?.name.trim() || "automation editor";
      return work.onBack(target, () => openSettings(false));
    }
    if (!editingManager) {
      if ((mode==="templates" && count) || (!directEntry && (mode==="report" || mode==="intake"))) {
        return work.onBack(name.trim() ? name.trim()+"’s automations" : "automation list",openList);
      }
      if (!preset) return work.onBack("manager settings", () => openSettings(true));
    }
  });

  function deleteReport(a:ReportDraft) {
    confirm.ask({
      title:"Remove automation?", subject:a.name || "Untitled automation",
      body:"Saving will stop its triggers. Previous results stay in the conversation.",
      confirmLabel:"Remove automation", onConfirm:()=>{
        reports=reports.filter(other=>other!==a);
        openList();
      },
    });
  }
  async function save() {
    const ids = new Set(work.data.managers.map(m => m.id));
    const ok = await work.change({ op: "saveManager", createAvatar: createAvatar || undefined, manager: {
      id: workspace ? "lola" : initial?.id, rev: initial?.rev, avatar, avatarBrief, avatarVariant:variant, name, instructions, memory, agent, all, watch,
      workerUSD, workerCap, autoPlan, capabilities:grants, dailyRuns, projects: all ? [] : projects, exclude, ...serializeReports(reports),
    }});
    if (ok && work.page === "settings" && work.seed===seed) {
      const id = initial?.id ?? work.data.managers.find(m => !ids.has(m.id))?.id;
      if (forTicket) work.create({ ...seed, manager:id });
      else if (preset || initial) work.backToParent();
      else work.go("chat", id);
    }
  }
  async function completeProfile() {
    openSettings(true);
    await tick();
    editor.querySelector<HTMLElement>(agentMissing ? "#manager-agent" : needsScope ? "[data-project-access] input" : "#manager-name")?.focus();
  }
  // Saved destinations contain the approval token, but the environment and
  // GitHub repository are display-only. Resolve them before showing consent
  // and never silently replace a saved token if the configuration changed.
  async function checkSavedWorkers() {
    checking=true;
    try {
      for (const a of workers) {
        if (a.worker) continue;
        try {
          const project=a.repository;
          const raw=await DaemonService.WorkChange(JSON.stringify({op:"previewWorker",task:{project}}));
          if (!editor?.isConnected) return false;
          const preview=checkedWorker(raw,project,a.output);
          const d=preview.destination;
          if (a.destination?.token!==d.token || a.destination.agent!==d.agent || a.destination.branch!==d.branch) {
            throw new Error("Worker settings changed. Check this project again.");
          }
          a.worker=preview;
        } catch (error) {
          if (!editor?.isConnected) return false;
          a.destination=undefined;
          openReport(a);
          work.error=String(error);
          return false;
        }
      }
      return true;
    } finally { checking=false; }
  }
  async function submit(e:SubmitEvent) {
    e.preventDefault();
    if (work.saving || checking) return;
    if (profileIncomplete) return completeProfile();
    if (setupAccess) {
      openReport(setupAccess);
      await manageAccess();
      return;
    }
    if (invalidLimit) {
      if (!editor.querySelector("#manager-runs")) openSettings(true);
      await tick();
      editor.querySelector<HTMLInputElement>("#manager-runs")?.reportValidity();
      return;
    }
    if (needsWorkers && !workerCap) {
      if (!activeWorker) openSettings(true);
      await tick();
      editor.querySelector<HTMLSelectElement>("#manager-workers")?.focus();
      return;
    }
    if (invalid) {
      openReport(invalid);
      await tick();
      const field=editor.querySelector<HTMLInputElement>("[data-automation] :is(input,textarea,select):invalid");
      if (field) field.reportValidity();
      else editor.querySelector<HTMLInputElement>("[data-automation] input")?.focus();
      return;
    }
    const field=editor.querySelector<HTMLInputElement>(":is(input,textarea,select):invalid");
    if (field) {
      if (field.closest("[data-manager-settings]")) openSettings(true);
      if (field.id==="worker-cost") showEstimate=true;
      await tick();
      field.reportValidity();
      return;
    }
    if (!automatic) return void save();
    if (workers.length && !await checkSavedWorkers()) return;
    if (invalid) return openReport(invalid);
    const snapshot=draftState();
    confirm.ask({
      title:workers.length || direct.length || review.length!==1 ? reviewTitle : "Review automation · "+reviewTitle,
      body:"",
      review:{header:reviewHeader,content:reviewContent,width:review.length>1 || workers.length ? "600px" : "520px"},
      confirmLabel:merge ? "Allow merges and save" : publish ? "Allow PRs and save" : workers.length ? "Allow workers and save" : direct.length ? "Allow and save" : saveLabel,
      confirmVariant:merge ? "danger-solid" : "primary", onConfirm:()=>{
        if (snapshot!==draftState() || invalid) {
          work.error="Automation settings changed. Review them again.";
          return;
        }
        void save();
      },
    });
  }
  function remove() {
    if (!initial) return;
    confirm.ask({ title: "Remove manager?", subject: initial.name, body: "Its automatic triggers will also stop.", confirmLabel: "Remove manager",
      onConfirm: async () => { if (await work.change({ op:"removeManager", managerId:initial.id, rev:initial.rev })) work.go("chat"); } });
  }
</script>

{#snippet reviewHeader()}
  {@const details = [name.trim()!==reviewTitle && name.trim(),scopeText,provider].filter(Boolean).join(" · ")}
  <div class="flex min-w-0 items-center gap-3">
    <LolaSprite {name} {instructions} {avatar} {variant} source={avatarSource} draftScene={preview?.scene} pending={waiting} size={48}/>
    <div class="min-w-0">
      <h2 class="text-[18px] leading-7 font-semibold tracking-[-.02em] text-ink [overflow-wrap:anywhere]">{reviewTitle}</h2>
      <p class="mt-0.5 truncate text-ink-2" title={details}>{details}</p>
    </div>
  </div>
{/snippet}

{#snippet reviewContent()}
  <AutomationReview runs={review} {dailyRuns} {workerCap} paused={!!initial?.paused} held={held.map(a=>a.name)} manager={name.trim()}/>
{/snippet}

<form bind:this={editor} class="grid min-h-0 min-w-0 grid-cols-[minmax(0,1fr)] grid-rows-[auto_minmax(0,1fr)_auto]" novalidate inert={checking} onsubmit={submit}>
  <WorkHeader {menuButton} wrap title={name.trim() || "New manager"} help={managerHelp}
    subtitle={[workspace ? "Workspace manager" : agentLabel, activity, scopeText].join(" · ")}>
    {#snippet leading()}
      <Button variant="bare" class="h-auto! p-0! enabled:hover:bg-sel" aria-label="Customize avatar" aria-expanded={editingManager && customizing}
        onclick={()=>{customizing=!editingManager || !customizing; openSettings(true);}}>
        <LolaSprite {name} {instructions} {avatar} {variant} source={avatarSource} draftScene={preview?.scene} pending={waiting} size={44} bind:loading={creatingAvatar} preview/>
      </Button>
    {/snippet}
    <div role="group" aria-label="Editor" class="flex max-w-full items-center gap-1 rounded-lg border border-edge bg-panel p-1 @max-[530px]:order-last @max-[530px]:w-full">
      <Button variant="bare" class="flex-1! enabled:hover:text-accent-ink" aria-label="Manager settings" selected={editingManager} aria-pressed={editingManager} onclick={()=>openSettings(true)}>
        <Icon name="settings" size={14}/>Settings
      </Button>
      <Button variant="bare" class="flex-1! enabled:hover:text-accent-ink" selected={!editingManager} aria-pressed={!editingManager}
        onclick={()=>showAutomationList ? openList() : openSettings(false)}>
        <Icon name={showAutomationList ? "list" : "clock"} size={14}/><span>{showAutomationList ? "All automations" : "Automations"}</span>
        {#if count}<span aria-hidden="true" class="num rounded bg-canvas/70 px-1.5 text-sm">{count}</span>{/if}
      </Button>
    </div>
  </WorkHeader>

  <div bind:this={content} class="min-h-0 min-w-0 overflow-y-auto">
    <div class="work-form mx-auto w-full max-w-[1160px] px-5 py-5" inert={work.saving==="saveManager"}>
      <div data-manager-settings hidden={!editingManager}>
        <EditorLayout sideLabel="Manager access and limits">
          {#if !initial && !workspace && !preset}
            <details open={!selected && !name}>
              <summary class="cursor-pointer font-medium"><Chevron class="disclosure-chevron"/>Manager templates</summary>
              <div class="mt-3 grid auto-rows-fr gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,210px),1fr))]">
                {#each profiles as p}
                  <Button block variant="bare" class="h-auto! gap-2! rounded-lg! border border-edge py-2! text-left whitespace-normal! enabled:hover:bg-sel aria-pressed:border-accent"
                    selected={selected?.name===p.name} aria-pressed={selected?.name===p.name} onclick={()=>choose(p)}>
                    <LolaSprite name={p.name} instructions={p.purpose} size={40} preview/>
                    <span><span class="block font-medium">{p.name}</span><span class="block text-sm text-ink-2">{p.hint}</span></span>
                  </Button>
                {/each}
              </div>
            </details>
          {/if}
          {#if workspace && !initial}
            <p class="text-ink-2">Choose which projects to include in your default chat for priorities, blockers and next steps.</p>
          {/if}
          {@render identity()}
          <label>Standing instructions<textarea rows="4" maxlength="4000" placeholder="How should this manager work?" bind:value={instructions}></textarea></label>
          <label>Memory<textarea rows="3" maxlength="4000" placeholder="Optional preferences, like prioritizing customer issues. Leave out credentials." bind:value={memory}></textarea></label>
          <div class="grid gap-1">
            <label class="flex cursor-pointer items-center gap-2">
              <Checkbox aria-label="Show session alerts in chat" aria-describedby="watch-description" bind:checked={watch}/>
              <span>Show session alerts in chat</span>
            </label>
            <p id="watch-description" class="pl-[22px] text-sm text-faint">Post a note for input requests, failed checks, requested changes or merge conflicts. No agent run.</p>
          </div>
          <fieldset bind:this={accessPanel} class="grid scroll-my-4 gap-1 border-t border-edge pt-2">
            <legend class="pr-3 font-semibold">Capabilities</legend>
            <label class="flex cursor-pointer items-center gap-3 rounded-lg px-2 py-2 hover:bg-sel">
              <Icon name="globe" size={17} class={grants.web ? "text-accent-ink" : "text-faint"}/>
              <span class="grid min-w-0 flex-1 gap-0.5">
                <span>Search the web</span>
                <span id="web-description" class="text-sm text-faint">Search with the automation prompt and previously found names.</span>
              </span>
              <Checkbox name="web" aria-label="Search the web" aria-describedby="web-description" bind:checked={grants.web}/>
            </label>
            <label class="flex cursor-pointer items-center gap-3 rounded-lg px-2 py-2 hover:bg-sel">
              <Icon name="shield-check" size={17} class={grants.dependabot ? "text-accent-ink" : "text-faint"}/>
              <span class="grid min-w-0 flex-1 gap-0.5">
                <span>Read dependency alerts</span>
                <span id="dependabot-description" class="text-sm text-faint">Share open vulnerabilities from GitHub Dependabot with the agent.</span>
              </span>
              <Checkbox name="dependabot" aria-label="Read dependency alerts" aria-describedby="dependabot-description" bind:checked={grants.dependabot}/>
            </label>
            {#if held.length}
              <div role="status" class="flex flex-wrap items-center gap-1 px-2 text-sm text-orange">
                <span class="[overflow-wrap:anywhere]">Waiting for access · {held.map(a=>a.name || "Untitled automation").join(", ")}</span>
                <Button variant="accent" size="xs" onclick={()=>openReport(held[0])}>View automation</Button>
              </div>
            {/if}
          </fieldset>
          {#snippet side()}
            <div>
              <label for="manager-agent" class="flex items-center gap-2 font-semibold"><Icon name="cpu" size={16} class="text-accent-ink"/>Manager agent</label>
              <Select id="manager-agent" bind:value={agent} aria-describedby={agentMissing ? "manager-agent-warning" : undefined}>
                <option value="">{defaultLabel}</option><option value="claude">Claude</option><option value="codex">Codex</option>
              </Select>
              {#if agentMissing}
                <p id="manager-agent-warning" role="status" class="mt-2 text-sm text-orange">Choose Claude or Codex for this manager. Workers can still use OpenCode.</p>
              {/if}
            </div>
            <div class="grid gap-3 border-t border-edge pt-4" data-project-access>
              <h3 class="flex items-center gap-2 font-semibold"><Icon name="folder" size={16} class="text-accent-ink"/>Project access</h3>
              {@render scope()}
            </div>
            <div class="grid gap-3 border-t border-edge pt-4">
              <h3 class="flex items-center gap-2 font-semibold"><Icon name="activity" size={16} class="text-accent-ink"/>Limits</h3>
              {#if editingManager && (automatic || invalidLimit || needsWorkers)}{@render limits()}{/if}
              {#if editingManager || !activeWorker}{@render workerLimit()}{/if}
              <details bind:open={showEstimate}>
                <summary class="cursor-pointer text-sm text-ink-2"><Chevron class="disclosure-chevron"/>Estimated cost limit{workerUSD>0 ? " · $"+workerUSD+"/day" : ""}</summary>
                <div class="mt-3 grid gap-2">
                  <label for="worker-cost" class="flex items-center justify-between gap-2">
                    Daily threshold (USD)
                    <span class="w-20"><input id="worker-cost" class="mt-0!" type="number" min="0" max="1000000" step="0.01" required bind:value={workerUSD}/></span>
                  </label>
                  <p class="text-sm text-ink-2">Hold new workers once the daily estimate reaches this amount. Set 0 to turn it off.</p>
                  <p class="text-sm text-faint">Claude uses API list prices, even on a subscription. Codex and manager calls are excluded. Estimates can lag or miss usage.</p>
                </div>
              </details>
            </div>
            <details class="min-w-0 border-t border-edge pt-4">
              <summary class="cursor-pointer font-semibold"><Chevron class="disclosure-chevron"/>Plan usage</summary>
              <div class="mt-3 grid min-w-0 gap-4">
                {#if quotas.length}
                  <p class="text-sm text-faint">Your provider sets these limits for the whole account.</p>
                  <PlanUsage {quotas}/>
                {:else}
                  <p class="text-sm text-ink-2">No plan data available. Check Claude Code or Codex for your account limits and resets.</p>
                {/if}
              </div>
            </details>
          {/snippet}
        </EditorLayout>
      </div>
      {#if !editingManager}
        {#if mode==="list" && count}
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-3">{@render limits()}</div>
            <Button variant="primary" disabled={full && autoPlan} onclick={()=>{mode="templates";scrollTop();}}><Icon name="plus" size={14}/>Add automation</Button>
          </div>
          <AutomationRows {reports} {grants} {incomplete} plans={autoPlan} paused={initial?.paused} edit={openReport} intake={()=>{mode="intake";scrollTop();}}/>
          {#if full && autoPlan}<p class="text-sm text-faint">Remove an automation to add another one.</p>{/if}
        {:else if mode==="intake"}
          <EditorLayout sideLabel="Linear trigger">
            <div class="grid gap-3">
              <h2 class="text-lg font-semibold">Linear planning</h2>
              <label class="flex items-center gap-2"><Checkbox bind:checked={autoPlan}/>Plan incoming Linear issues</label>
              <p class="text-ink-2">Send routed issue descriptions to the manager to draft subtasks.</p>
              <p class="text-sm text-faint">Set work_manager in each project to route new issues here.</p>
            </div>
            {#snippet side()}
              <h3 class="flex items-center gap-2 font-semibold"><Icon name="inbox" size={16} class="text-accent-ink"/>Trigger</h3>
              <p>New routed Linear issue</p>
              {@render limits()}
            {/snippet}
          </EditorLayout>
        {:else if active}
          {#key active}
            <div data-automation={activeIndex}>
              <EditorLayout sideLabel="Automation trigger">
                <div>
                  <label>Automation name<input required maxlength="80" placeholder="Name this automation" bind:value={active.name} /></label>
                  {#if active.name && nameIssue(active,reports)}
                    <p class="mt-1 text-sm text-orange" role="alert">{nameIssue(active,reports)}</p>
                  {/if}
                </div>
                <ReportOptions bind:report={reports[activeIndex]} {grants} {scoped} {manageAccess} {ensureWorkerLimits}/>
                {#snippet side()}
                  <AutomationSchedule bind:timing={active.timing} bind:alsoOn={active.alsoOn} {dailyRuns}
                    paused={initial?.paused || active.disabled} held={!!missingAccess(grants,active)}/>
                  {#if eventFor(active)}{@render alerts()}{/if}
                  {#if active.timing.trigger!=="manual" || activeWorker}
                    <div class="grid gap-3 border-t border-edge pt-3">
                      {@render limits()}
                      {#if activeWorker}
                        {@render workerLimit()}
                        <p class="text-sm text-faint">Shared across this manager’s automations.</p>
                      {/if}
                    </div>
                  {/if}
                {/snippet}
              </EditorLayout>
            </div>
          {/key}
        {:else}
          <AutomationTemplates choose={start} plans={autoPlan} {full}/>
        {/if}
      {/if}
    </div>
  </div>

  <footer class="border-t border-edge bg-canvas">
    <div class="mx-auto flex w-full max-w-[1160px] flex-wrap items-center gap-2 px-5 py-3">
      {#if editingManager && (returning || template && (active || mode==="intake"))}
        <Button variant="primary" size="md" onclick={()=>openSettings(false)}>Back to automation<Icon name="arrow-right" size={14}/></Button>
      {:else if !editingManager && profileIncomplete}
        <Button variant="primary" size="md" onclick={completeProfile}>{agentMissing ? "Choose agent" : needsScope ? "Select projects" : "Name manager"}<Icon name="arrow-right" size={14}/></Button>
      {:else if setupAccess}
        <Button variant="primary" size="md" onclick={()=>{if (setupAccess) openReport(setupAccess); void manageAccess();}}>Review access<Icon name="arrow-right" size={14}/></Button>
      {:else}
        <Button type="submit" variant="primary" size="md" loading={checking || work.saving === "saveManager"}
          disabled={!!work.saving || profileIncomplete || !!(active && !editingManager && (needsDestination(active,scoped) || timingIssue(active.timing)))}>{saveLabel}</Button>
      {/if}
      <Button disabled={work.saving==="saveManager"} onclick={() => work.closeEditor()}>Cancel</Button>
      {#if invalid && (editingManager || active!==invalid)}
        <Button variant="accent" class="min-w-0 max-w-full shrink!" onclick={()=>invalid && openReport(invalid)}>
          <span class="truncate">Check {invalid.name || "untitled automation"}</span>
        </Button>
      {/if}
      {#if !editingManager && active}
        <div class="ml-auto flex items-center gap-2">
          <Button variant="secondary" disabled={!!work.saving} onclick={()=>active && (active.disabled=!active.disabled)}>
            <Icon name={active.disabled ? "play" : "pause"} size={14}/>{active.disabled ? "Resume" : "Pause"}
          </Button>
          <Button variant="danger" disabled={!!work.saving} aria-label="Remove automation" onclick={()=>active && deleteReport(active)}>Remove</Button>
        </div>
      {/if}
      {#if editingManager && initial && !additional && !workspace && !work.data.proposals?.some(p=>p.manager===initial.id) && !work.data.tickets.some(t => t.manager === initial.id)}
        <Button variant="danger" class="ml-auto" onclick={remove}>Remove manager</Button>
      {/if}
    </div>
  </footer>
</form>

{#snippet workerLimit()}
  <div class="flex items-center justify-between gap-3">
    <div class="flex items-center gap-1">
      <label for="manager-workers">Max workers</label>
      <HelpText label="Max workers" detail="Limit this manager’s concurrent coding sessions. Workspace and project limits still apply."/>
    </div>
    <div class="w-24 shrink-0 [&_select]:mt-0!">
      <Select id="manager-workers" bind:value={workerCap}>
        <option value={0} disabled={needsWorkers}>Default</option>
        {#each Array.from({length:16}, (_,i)=>i+1) as cap}<option value={cap}>{cap}</option>{/each}
      </Select>
    </div>
  </div>
  {#if needsWorkers && !workerCap}
    <p class="text-sm text-orange" role="alert">Choose a worker limit for automatic work.</p>
  {/if}
{/snippet}

{#snippet limits()}
  <div class="flex items-center justify-between gap-3">
    <div class="flex items-center gap-1">
      <label for="manager-runs">Runs per day</label>
      <HelpText label="Runs per day" detail="Shared by this manager’s automations and plans. Resets at midnight UTC. Failed attempts count. Manual runs are excluded. {capped ? 'Choose 1–96 runs.' : 'Use 0 for no limit.'}"/>
    </div>
    <div class="w-24"><input id="manager-runs" class="mt-0!" type="number" min={capped ? 1 : 0} max="96" required bind:value={dailyRuns}/></div>
  </div>
  {#if invalidLimit}
    <p class="text-sm text-orange" role="alert">Choose {capped ? "1" : "0"}–96 runs per day.</p>
  {/if}
{/snippet}

{#snippet alerts()}
  <div class="grid min-w-0 gap-1 border-t border-edge pt-3 text-sm text-ink-2 [overflow-wrap:anywhere]">
    <p>{matching.length} session alerts · {matching.filter(s=>s.delivery==="ci_failed").length} CI failures</p>
    {#each matching.slice(0,5) as session}
      <p class="truncate">{session.title || session.id} · {session.delivery==="ci_failed" ? "CI failure" : "Needs attention"}</p>
    {/each}
    {#if overlap.length}<p class="text-orange">{overlap.map(m=>m.name).join(", ")} also watch these projects. Each automation can use a separate model call.</p>{/if}
    {#if events.length>1}<p class="text-orange">Multiple automations can respond to the same alert. Each uses a model call.</p>{/if}
  </div>
{/snippet}

{#snippet identity()}
  <div class="flex items-end gap-3">
    <div class="grid min-w-0 flex-1">
      <div class="flex flex-wrap items-center justify-between gap-x-2">
        <label for="manager-name">Name</label>
        {#if waiting}
          <span role="status" class="text-sm text-accent-ink" title="After a typing pause, the manager provider receives your draft name, instructions and appearance preferences.">Creating avatar… · 1 model call</span>
        {:else if preview?.error}
          <Button size="xs" class="text-orange!" onclick={regenerate}>Retry preview</Button>
        {:else if creatingAvatar}
          <span role="status" class="text-sm text-accent-ink">Creating avatar…</span>
        {:else if createAvatar && !preview}
          <span class="text-sm text-faint">{initial?.paused ? "Generates on resume" : "Generate on save"}</span>
        {/if}
      </div>
      <input id="manager-name" required maxlength="100" placeholder="Delivery" bind:value={name} />
    </div>
    <Button variant="secondary" size="md" onclick={() => customizing = !customizing} aria-expanded={customizing}>Customize</Button>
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
{/snippet}

{#snippet scope()}
  <label class="flex items-center gap-2"><Checkbox bind:checked={all} /> All projects, including future ones</label>
  {#if !all}
    <WorkProjects label="Projects" bind:selected={projects} />
  {/if}
  {#if all || exclude.length || projects.some(id => store.projectByName(id)?.kind === "stack")}
    <details open={exclude.length>0}>
      <summary class="cursor-pointer text-sm text-ink-2"><Chevron class="disclosure-chevron"/>Exclude projects{exclude.length ? " · "+exclude.length : ""}</summary>
      <div class="mt-2">
        <WorkProjects label="Exclude" bind:selected={exclude}
          allowed={all ? undefined : store.projects.filter(p => p.stack && projects.includes(p.stack)).map(p => p.name)} />
      </div>
    </details>
  {/if}
{/snippet}
