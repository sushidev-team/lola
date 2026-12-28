<script lang="ts">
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
  const seed = untrack(() => work.seed);
  const preset = [
    { name:"Delivery", purpose:"Coordinate changes across the selected projects. Ask about ambiguous behavior and propose independently testable steps with explicit dependencies." },
    { name:"Release watch", purpose:"Summarize pull request failures, conflicts and reviews that need my attention. Group related failures. Do not start workers." },
    { name:"Quality", purpose:"Propose focused follow-up tickets for regressions and missing coverage. Include reproducible evidence for each finding." },
  ];
  let name = $state(initial?.name ?? "");
  let instructions = $state(initial?.instructions ?? "");
  let agent = $state(initial?.agent ?? "");
  let projects = $state(initial?.projects.slice() ?? seed.projects?.slice() ?? [...nav.scopeNames]);
  let exclude = $state(initial?.exclude.slice() ?? []);
  let all = $state(initial?.all ?? false);
  let memory = $state(initial?.memory ?? "");
  let interval = $state(initial?.interval || 1440);
  let routine = $state(initial?.routine ?? "");
  let watch = $state(initial?.watch ?? false);
  let automatic = $state(!!initial?.interval);
  async function save() {
    const ids = new Set(work.data.managers.map(m => m.id));
    const ok = await work.change({ op: "manager", manager: {
      id: initial?.id, rev: initial?.rev, name, instructions, memory, agent, all, watch,
      projects: all ? [] : projects, exclude, interval: automatic ? interval : 0, routine,
    }});
    if (ok && work.page === "settings") {
      const id = initial?.id ?? work.data.managers.find(m => !ids.has(m.id))?.id;
      if (seed.title || seed.link) work.create({ ...seed, manager:id });
      else work.go("chat", id);
    }
  }
  function submit(e: SubmitEvent) {
    e.preventDefault();
    if (automatic && (interval !== initial?.interval || routine !== initial.routine || all !== initial.all || projects.join() !== initial.projects.join() || exclude.join() !== initial.exclude.join())) {
      confirm.ask({ title: "Schedule this routine?", subject: name, body: "Each run uses a model call. Automatic runs skip unchanged projects, tickets and sessions.",
        detail: "Repeat every " + interval + " minutes while this manager and daemon are running.",
        confirmLabel: "Save schedule", confirmVariant: "primary", onConfirm: () => void save() });
    } else void save();
  }
  function remove() {
    if (!initial) return;
    confirm.ask({ title: "Remove manager?", subject: initial.name, body: "Its scheduled routine will also stop.", confirmLabel: "Remove manager",
      onConfirm: async () => { if (await work.change({ op:"removeManager", managerId:initial.id, rev:initial.rev })) work.go("chat"); } });
  }
</script>

<form class="work-form" onsubmit={submit}>
  {#if !initial}
    <p class="text-prose text-ink-2">Give your manager a brief and choose which projects it can see. You can ask questions or request a plan before starting any sessions.</p>
    <div class="flex flex-wrap gap-2">
      {#each preset as p}
        <Button variant="secondary" onclick={() => { name = p.name; instructions = p.purpose; }}>{p.name}</Button>
      {/each}
    </div>
  {/if}
  <label>Name<input required maxlength="100" placeholder="Delivery" bind:value={name} /></label>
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
  <label>Memory<textarea rows="2" maxlength="4000" placeholder="Preferences for every conversation" bind:value={memory}></textarea></label>
  <p class="text-sm text-faint">Review memory when changing scope. Leave out credentials and private data.</p>
  <fieldset class="space-y-3 border-t border-edge pt-4">
    <legend class="pr-3 font-medium">Routine</legend>
    <label class="flex items-center gap-2"><Checkbox bind:checked={watch} /> Watch project sessions</label>
    <p class="text-sm text-faint">Report new PR failures and questions within scope. Uses no model calls.</p>
    <label>Read-only prompt<textarea rows="2" maxlength="4000" placeholder="Summarize changes that need my attention." bind:value={routine}></textarea></label>
    <label class="flex items-center gap-2"><Checkbox bind:checked={automatic} /> Run on a schedule</label>
    {#if automatic}
      <label>Repeat every (minutes)<input type="number" min="15" max="10080" required bind:value={interval} /></label>
      <p class="text-sm text-faint">Automatic checks use a model call only on the first run or after changes. Pause the manager to suspend its schedule.</p>
    {/if}
  </fieldset>
  <div class="flex items-center gap-2">
    <Button type="submit" variant="primary" size="md" loading={work.saving === "manager"} disabled={!!work.saving || !name.trim() || (!all && !projects.length) || (automatic && !routine.trim())}>{initial ? "Save manager" : "Create manager"}</Button>
    <Button onclick={() => work.go("chat", initial?.id)}>Cancel</Button>
    {#if initial && !work.data.tickets.some(t => t.manager === initial.id)}
      <Button variant="danger" class="ml-auto" onclick={remove}>Remove manager</Button>
    {/if}
  </div>
</form>
