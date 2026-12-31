<script lang="ts">
  import Chevron from "$lib/components/Chevron.svelte";
  import GoalRollout from "./GoalRollout.svelte";
  import { tick, untrack } from "svelte";
  import { DaemonService } from "@bindings/desktop";
  import type { Overview } from "@bindings/internal/goal";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import Button from "./Button.svelte";
  import EmptyState from "./EmptyState.svelte";
  import EditorLayout from "./EditorLayout.svelte";
  import Icon from "./Icon.svelte";
  import Skeleton from "./Skeleton.svelte";
  import Select from "./Select.svelte";
  import GoalAuthorization from "./GoalAuthorization.svelte";
  import GoalPlanner from "./GoalPlanner.svelte";
  import GoalRecovery from "./GoalRecovery.svelte";

  let { project, goalId = "", expanded = false }: { project: string; goalId?: string; expanded?: boolean } = $props();
  // Opened as its own panel the dialog names it and there is nothing to fold away.
  const panel = untrack(() => expanded);
  let goals = $state<Overview[]>([]);
  let selected = $state("");
  let loading = $state(false);
  let loaded = $state(false);
  let error = $state("");
  let busy = $state(false);
  let recoveryOpen = $state(false);
  let pending = $state<{ goal: Overview; action: string } | null>(null);
  let reason = $state("");
  let reasonField = $state<HTMLTextAreaElement>();
  let actionArea = $state<HTMLDivElement>();
  let controlsArea = $state<HTMLDivElement>();
  let toggle = $state<HTMLButtonElement>();
  const selections = new Map<string, string>();
  let generation = 0;
  const current = $derived(goals.find((g) => g.id === selected));
  const labels = $derived<Record<string, string>>({ pause: "Pause", resume: "Resume", "stop-workers": "Stop workers", cancel: "Cancel goal", publish: "Publish to Linear", "accept-delivery": current?.localResult ? "Accept local commits" : "Accept delivered goal" });
  const consequences = $derived<Record<string, string>>({
    "accept-delivery": current?.localResult ? "Review the verified local commits and describe what you checked. Acceptance will not push or merge any code." : "Record your acceptance of this verified, merged goal revision. Review its criteria and delivered commits above, then describe what you checked. This does not merge or deploy code.",
    publish: "Create or reconcile the goal parent issue, task issues, dependencies and optional milestone in the configured Linear project. This does not authorize execution.",
    pause: "Hold new tasks, verification and integration. Running workers continue until stopped separately.",
    resume: "Resume within the accepted scope and remaining budgets. Lola rechecks project access and execution policy first.",
    "stop-workers": "Stop the current workers and keep their files and evidence. Resume is required to dispatch again.",
    cancel: "End this goal and stop its workers. Keep its issues, branches, files and audit history. Cancellation cannot be resumed.",
  });

  async function refresh(scope = project) {
    if (loading || busy || pending || recoveryOpen) return;
    const gen = ++generation;
    loading = true;
    try {
      const result = await DaemonService.GoalOverview(scope);
      if (gen !== generation || scope !== project) return;
      goals = result ?? [];
      loaded = true;
      error = "";
      if (!goals.some((g) => g.id === selected)) selected = goals[0]?.id || "";
      selections.set(scope, selected);
    } catch (e) {
      if (gen === generation && scope === project) error = `Could not load goals: ${String(e)}. Refresh to try again.`;
    } finally {
      if (gen === generation) loading = false;
    }
  }

  // A project switch invalidates earlier responses and confirmations. Poll only
  // while this section is open; never refresh underneath a reviewed action.
  $effect(() => {
    const scope = project;
    const open = expanded;
    generation++;
    goals = [];
    selected = selections.get(scope) || goalId;
    loaded = false;
    loading = false;
    error = "";
    pending = null;
    recoveryOpen = false;
    if (!open) return;
    untrack(() => void refresh(scope));
    const timer = window.setInterval(() => void refresh(scope), 5000);
    return () => { generation++; window.clearInterval(timer); };
  });

  async function reviewAction(g: Overview, action: string) {
    pending = { goal: g, action };
    reason = "";
    error = "";
    await tick();
    (reasonField || actionArea)?.focus();
  }
  async function closeAction() {
    pending = null;
    error = "";
    await refresh();
    await tick();
    (controlsArea || toggle)?.focus();
  }
  async function submit() {
    const reviewed = pending;
    if (!reviewed || busy || error || (reviewed.action === "accept-delivery" && !reason.trim())) return;
    const scope = project;
    busy = true;
    try {
      if (reviewed.action === "publish") await DaemonService.GoalPublish(reviewed.goal.id, reviewed.goal.revision);
      else await DaemonService.GoalControl(reviewed.goal.id, reviewed.goal.revision, reviewed.action, reason.trim());
      if (scope === project) { pending = null; reason = ""; }
    } catch (e) {
      if (scope === project) error = `Action was not confirmed: ${String(e)}. Close this action and refresh before trying again.`;
    } finally {
      busy = false;
      if (scope === project && !pending) {
        await refresh(scope);
        await tick();
        (controlsArea || toggle)?.focus();
      }
    }
  }
  function openSession(id: string) { nav.closeOverlay(); nav.goCockpit(project); nav.openSession(id); }
  const stateLabel = (s: string) => (s ? s[0].toUpperCase() + s.slice(1).replace(/[-_]/g, " ") : "");
  const number = (n: number) => n.toLocaleString();
</script>

<section aria-label="Project goals">
  {#if !panel}<button bind:this={toggle} disabled={recoveryOpen} class="flex w-full items-center justify-between gap-3 rounded-md px-3 py-2 text-left enabled:hover:bg-sel/50 disabled:cursor-not-allowed" aria-expanded={expanded} onclick={() => (expanded = !expanded)}>
    <span><span class="block font-medium text-ink">Goals</span><span class="block text-sm text-faint">Plans, progress and controls</span></span>
    <span class="text-sm text-faint">{expanded ? "Hide" : "Show"}</span>
  </button>{/if}
  {#if expanded}
    <div class="flex min-w-0 flex-col gap-4 [overflow-wrap:anywhere]">
      <div class="flex items-center justify-between gap-2">
        {#if goals.length > 0}
          <label class="grid min-w-0 flex-1 grid-cols-[auto_minmax(0,1fr)] items-center gap-3 text-ink-2">Goal
            <Select class="min-w-0" bind:value={selected} onchange={(e) => selections.set(project, e.currentTarget.value)} disabled={busy || !!pending || recoveryOpen}>
              {#each goals as g (g.id)}<option value={g.id}>{g.title} · {stateLabel(g.state)}</option>{/each}
            </Select>
          </label>
        {:else}
          <p class="text-ink-2">Review the plan before starting workers.</p>
        {/if}
        <Button icon aria-label="Refresh" title="Refresh" disabled={loading || busy || !!pending || recoveryOpen} onclick={() => void refresh()}><Icon name="refresh-cw" size={14} /></Button>
      </div>
      {#if error}<p role="alert" class="selectable text-sm text-bad">{error}</p>{/if}
      {#if !loaded && loading}<div role="status" aria-label="Loading goals" class="grid gap-3 border-t border-edge pt-4"><Skeleton width="40%" /><Skeleton width="72%" /><Skeleton width="56%" /></div>{/if}
      {#if loaded && goals.length === 0}
        <div class="border-t border-edge"><EmptyState icon="layers" title="No goals in this project yet" body="Describe an outcome and Lola will propose the tasks." /></div>
      {/if}
      {#if !recoveryOpen}{#key project}<GoalPlanner {project} lead={loaded && goals.length === 0} onaccepted={(id) => { selections.set(project, id); selected = id; void refresh(); }} />{/key}{/if}
      {#if current}
        <EditorLayout sideLabel="Goal details">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="min-w-0 break-words text-lg text-ink">{current.title}</h3>
            <span class="text-sm text-ink-2">{stateLabel(current.state)}{current.stopping ? " · workers stopping or stopped" : ""}</span>
          </div>
          <p class="selectable max-w-prose whitespace-pre-wrap break-words text-sm text-ink">{current.outcome}</p>
          {#if current.syncError}<p role="status" class="selectable text-sm text-warn">{current.tracker === "local" ? "Project needs review" : "Linear needs reconciliation"} · {current.syncError}</p>{/if}
          {#if current.reason && !current.humanAcceptance}<p class="selectable whitespace-pre-wrap break-words text-sm text-warn">{current.reason}</p>{/if}
          <details class="text-sm">
            <summary class="cursor-pointer text-ink"><Chevron class="disclosure-chevron" />Acceptance criteria</summary>
            <ul class="mt-2 list-disc space-y-1 pl-5 text-faint">{#each current.acceptance as criterion}<li class="selectable break-words">{criterion}</li>{/each}</ul>
            {#if current.nonGoals?.length}<p class="mt-3 text-ink">Outside this goal</p><ul class="mt-1 list-disc space-y-1 pl-5 text-faint">{#each current.nonGoals as nonGoal}<li class="selectable break-words">{nonGoal}</li>{/each}</ul>{/if}
          </details>
          <div>
            <h4 class="mb-1 font-medium text-ink">Tasks · {current.tasks?.length ?? 0}</h4>
            <ol class="divide-y divide-edge">
              {#each current.tasks as task, i (task.id)}
                <li class="py-2">
                  <details>
                    <summary class="cursor-pointer text-sm"><Chevron class="disclosure-chevron" /><span class="text-ink">{i + 1}. {task.title}</span> <span class="ml-1 text-faint">{stateLabel(task.state)}{task.replacedBy?.length ? " · decomposed" : ""}</span></summary>
                    <div class="mt-2 flex flex-col gap-2 pl-3 text-sm">
                      {#if task.apps?.length}<p class="text-faint">Repositories: {task.apps.join(", ")}</p>{/if}
                      {#if task.blockedBy?.length}<p class="text-faint">Depends on tasks {task.blockedBy.join(", ")}</p>{/if}
                      <ul class="list-disc space-y-1 pl-4 text-faint">{#each task.acceptance as criterion}<li class="selectable break-words">{criterion}</li>{/each}</ul>
                      {#if task.issue.confirmed}<Button size="sm" class="self-start" onclick={() => store.openURL(`https://linear.app/issue/${task.issue.id}`)}>Open {task.issue.identifier || "task"} in Linear</Button>{/if}
                      {#each task.attempts as attempt, n (attempt.id)}
                        <div class="border-t border-edge pt-2">
                          <div class="flex flex-wrap items-center gap-2"><span class="text-ink">Attempt {n + 1} · {stateLabel(attempt.state)}</span>{#if attempt.sessionId}<Button size="sm" onclick={() => openSession(attempt.sessionId)}>View session</Button>{/if}</div>
                          {#if attempt.error}<p class="selectable whitespace-pre-wrap break-words text-warn">{attempt.error}</p>{/if}
                          {#if attempt.summary}<p class="selectable whitespace-pre-wrap break-words text-faint">{attempt.summary}</p>{/if}
                        </div>
                      {/each}
                    </div>
                  </details>
                </li>
              {/each}
            </ol>
          </div>
          {#if current.members?.length}
            <div class="border-t border-edge pt-3">
              <h4 class="font-medium text-ink">{current.verified ? "Verified deliverable" : "Integrated revisions"}</h4>
              {#each current.members as member (member.id)}
                <div class="mt-2 flex flex-wrap items-center gap-2 text-sm">
                  <span class="break-all text-ink">{member.repo || member.id}</span><span class="text-faint">to {member.target}</span>
                  <code class="selectable text-faint" title={member.commit}>{member.commit?.slice(0, 12) || "Not initialized"}</code>
                  {#if member.prUrl}<Button size="sm" variant="secondary" onclick={() => store.openURL(member.prUrl)}>#{member.prNumber} · {stateLabel(member.deliveryState)}</Button>{/if}
                </div>
              {/each}
            </div>
          {/if}
          {#snippet side()}
            <div class="grid min-w-0 gap-2 text-sm [overflow-wrap:anywhere]">
              <h4 class="flex items-center gap-2 font-semibold text-ink"><Icon name="layers" size={16} class="text-accent-ink"/>Tracking</h4>
              <p class="text-ink-2">{current.tracker === "local" ? "Local" : "Linear"}{current.ticketId ? " · " + current.ticketId : ""} · Revision {current.revision}</p>
              {#if current.parent.confirmed}
                <Button size="sm" class="justify-self-start" variant="secondary" onclick={() => store.openURL(`https://linear.app/issue/${current.parent.id}`)}>Open {current.parent.identifier || "goal"} in Linear</Button>
              {/if}
              {#if current.milestoneName}<p class="text-ink-2">Milestone · {current.milestoneName}</p>{/if}
            </div>
            {#if current.authorized}
              <div class="grid gap-2 border-t border-edge pt-3 text-sm">
                <h4 class="flex items-center gap-2 font-semibold text-ink"><Icon name="activity" size={16} class="text-accent-ink"/>Observed usage</h4>
                <p class="num text-ink">{number(current.tokens)} / {number(current.tokenLimit)} tokens</p>
                <p class="num text-ink">{current.coverage.runs} / {current.runLimit} calls</p>
                <p class="num text-ink">${current.spendUSD.toFixed(2)} estimate{current.spendLimitUSD > 0 ? ` / $${current.spendLimitUSD.toFixed(2)} limit` : ""}</p>
                <p class="text-faint">{current.coverage.partial} partial · {current.coverage.missing} missing usage · {current.coverage.cost_unavailable} without cost. Missing usage is not zero.</p>
              </div>
              <div class="grid gap-1 border-t border-edge pt-3 text-sm">
                <h4 class="font-medium text-ink">Deadline</h4>
                <time datetime={current.deadline} class="text-ink-2">{new Date(current.deadline).toLocaleString()}</time>
              </div>
            {:else}
              <p class="border-t border-edge pt-3 text-sm text-faint">Execution has not been authorized.</p>
            {/if}
          {/snippet}
        </EditorLayout>
        {#if !recoveryOpen && !current.authorized && current.state === "planned"}
          {#key current.id}<GoalAuthorization goalID={current.id} onstarted={() => void refresh()} />{/key}
        {/if}
        {#if current.rollout}
          <div class="border-t border-edge pt-3"><GoalRollout rollout={current.rollout} members={current.members ?? []} /></div>
        {:else if current.authorized && (current.members?.length ?? 0)>1}
          <p class="border-t border-edge pt-3 text-sm text-faint">No reviewed rollout contract was recorded for this goal. Repository listing order is not a merge recommendation.</p>
        {/if}
        {#if current.requireHumanAcceptance}
          <div class="space-y-1 border-t border-edge pt-3" aria-label="Human acceptance">
            {#if current.humanAcceptance}
              <h4 class="font-medium text-ink">Human acceptance recorded</h4>
              <p class="text-sm text-faint">Reviewed revision {current.humanAcceptance.revision} · {current.humanAcceptance.acceptedAt}</p>
              <p class="selectable whitespace-pre-wrap break-words text-sm text-ink">{current.humanAcceptance.evidence}</p>
            {:else}
              <h4 class="font-medium text-ink">{current.localResult || current.delivered ? "Awaiting human acceptance" : "Human acceptance required"}</h4>
              <p class="text-sm text-faint">{current.localResult ? "Inspect the verified local commits before accepting this goal." : current.delivered ? "All final deliveries are observed merged. Inspect the delivered outcome before accepting this goal." : "A separate decision will complete this goal after all final PRs are observed merged."}</p>
            {/if}
          </div>
        {/if}
        {#if pending}
          <div bind:this={actionArea} tabindex="-1" role="group" aria-label="Review goal action" class="border-t border-edge pt-3">
            <h4 class="font-medium text-ink">{labels[pending.action]} — {pending.goal.title}</h4>
            <p class="mt-1 text-sm text-faint">{consequences[pending.action]}</p>
            <p class="mt-1 text-sm text-faint">Applies to reviewed revision {pending.goal.revision}.</p>
            {#if pending.action === "publish"}<p class="mt-1 text-sm text-faint">{pending.goal.tasks?.length ?? 0} tasks{pending.goal.milestoneName ? ` · Milestone: ${pending.goal.milestoneName}` : " · No new milestone"}. Existing confirmed resources are retained on retry.</p>
              <ul class="mt-2 max-h-60 space-y-1 overflow-y-auto text-sm text-faint">
                {#each pending.goal.publication ?? [] as operation}
                  <li class="selectable break-words">{operation}</li>
                {/each}
              </ul>
            {:else}
            <label class="mt-2 flex flex-col gap-1 text-sm text-faint">{pending.action === "accept-delivery" ? "Acceptance evidence (required)" : "Reason (optional)"}
              <textarea bind:this={reasonField} class="min-h-16 rounded border border-edge bg-canvas px-2 py-1.5 text-ink" bind:value={reason} maxlength="2000" required={pending.action === "accept-delivery"} disabled={busy || !!error}></textarea>
            </label>{/if}
            <div class="mt-2 flex flex-wrap gap-2">
              <Button variant={pending.action === "cancel" ? "danger-solid" : "primary"} disabled={busy || !!error || (pending.action === "accept-delivery" && !reason.trim())} onclick={submit}>{busy ? "Applying…" : labels[pending.action]}</Button>
              <Button disabled={busy} onclick={closeAction}>Close action</Button>
            </div>
          </div>
        {:else if !recoveryOpen && (current.actions?.length || (!current.authorized && ["draft", "provisioning"].includes(current.state)))}
          <div bind:this={controlsArea} tabindex="-1" role="group" aria-label="Goal controls" class="flex flex-wrap gap-2 border-t border-edge pt-3">
            {#if !current.authorized && ["draft", "provisioning"].includes(current.state)}<Button variant="secondary" disabled={loading || !!error || busy} onclick={() => reviewAction(current, "publish")}>Publish to Linear</Button>{/if}
            {#each current.actions as action}<Button variant={action === "cancel" ? "danger" : "secondary"} disabled={loading || !!error || busy} onclick={() => reviewAction(current, action)}>{labels[action]}</Button>{/each}
          </div>
        {/if}
        {#if !pending}{#key current.id}<GoalRecovery local={current.tracker === "local"} goalID={current.id} {project} disabled={loading || !!error || busy} onopen={() => recoveryOpen=true} onclose={() => { recoveryOpen=false; void refresh(); }} />{/key}{/if}
      {/if}
    </div>
  {/if}
</section>
