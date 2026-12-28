<script lang="ts">
  import { work, projectNames, phase } from "$lib/work.svelte";
  import type { WorkTicket } from "$lib/work";
  import { confirm } from "$lib/confirm.svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import { isAgentless } from "$lib/sessionview";
  import Checkbox from "../Checkbox.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import Select from "../Select.svelte";
  import { DaemonService } from "@bindings/desktop";
  import { sandboxLogin } from "$lib/sandboxlogin.svelte";
  import { bestOf } from "$lib/bestof.svelte";
  import { reviewWorkspace } from "$lib/reviewworkspace.svelte";
  import WorkGoal from "./WorkGoal.svelte";
  import TicketRow from "./TicketRow.svelte";

  let { ticket: t, openSession, phone }: { ticket: WorkTicket; openSession: (id:string) => void; phone: boolean } = $props();
  let action = $state<"review"|"done"|"fail"|"link"|null>(null);
  let revision = $state(0);
  let evidence = $state("");
  let session = $state("");
  const parent = $derived(work.byID.get(t.parent));
  const root = $derived(parent ?? t);
  const children = $derived(work.children);
  const batch = $derived((children.length ? children : [t]).filter(c => c.state === "draft"));
  const linear = $derived(root.link?.startsWith("linear:") || t.link?.startsWith("linear:") || batch.some(c => c.link?.startsWith("linear:")));
  const incomplete = $derived(batch.filter(c => c.projects.length !== 1 || !c.brief?.trim() || !c.criteria?.trim() || store.projectByName(c.projects[0])?.kind === "stack"));
  let retryOnce = $state(false);
  let winner = $state("");
  const complete = $derived(t.comparison ? children.some(c => c.state === "review") && children.every(c => ["review","failed","cancelled"].includes(c.state)) : children.length > 0 && children.every(c => c.state === "done"));
  const used = $derived(work.data.tickets.filter(v => v.parent === root.id || v.id === root.id).reduce((n,c) => n + c.attempts,0));
  const available = $derived(store.rosterSessions.filter(s => t.projects.includes(s.project) && !isAgentless(s) && !s.ssh && !work.data.tickets.some(v => v.sessions.includes(s.id))));
  const locked = $derived(!!work.saving || !!work.readError);
  const agents = ["claude", "codex", "opencode"] as const;
  const agentName = { claude:"Claude", codex:"Codex", opencode:"OpenCode" };
  const handedOff = $derived(t.link?.startsWith("goal:"));
  const canEdit = $derived(!handedOff && t.state === "draft" && root.state === "draft");
  const active = $derived(!["done","cancelled"].includes(t.state));

  let racing = $state(false);
  function askBestOf() {
    const current = t;
    const project = current.projects[0];
    const issue = current.link.slice(7);
    confirm.ask({
      title: "Start two Linear attempts?", subject: current.title,
      body: "Claude and Codex will work on the original Linear issue in separate checkouts. Normal Linear write-back and PR rules apply. This leaves the local draft unchanged.",
      detail: store.displayNameFor(project) + " · " + issue,
      confirmLabel: "Start both attempts", confirmVariant: "primary",
      onConfirm: async () => {
        if (racing || locked) return;
        racing = true;
        try {
          if (!await sandboxLogin.ensure(project,"claude") || !await sandboxLogin.ensure(project,"codex")) return;
          if (work.ticketID !== current.id || work.ticket?.rev !== current.rev || work.manager?.paused) {
            store.setFlash("Ticket changed. Review it again.", "bad");
            return;
          }
          const result = await DaemonService.BestOf({ issue, project, agents:"claude,codex" });
          await store.refresh();
          if (result.failed?.length) store.setFlash(result.failed.join(" · "), "bad");
          if (result.sessions?.length && work.ticketID === current.id) bestOf.open(result.sessions[0]);
        } catch (error) {
          store.setFlash(String(error), "bad");
        } finally { racing = false; }
      },
    });
  }

  function releaseGoal() {
    const current = t;
    confirm.ask({
      title: "Return this ticket to draft?", subject: current.id + " · " + current.title,
      body: "This cancels an unstarted Goal and keeps its history. If execution has started, cancel it in Goals and wait for its workers to stop first.",
      confirmLabel: "Return to draft", confirmVariant: "primary",
      onConfirm: () => void work.change({ op:"releaseGoal", ticketId:current.id, rev:current.rev }),
    });
  }

  async function duplicate() {
    const source = t;
    const before = work.byID;
    if (!await work.change({ op:"duplicate", ticketId:source.id, rev:source.rev })) return;
    if (work.ticketID !== source.id) return;
    const copy = work.data.tickets.findLast(v => !v.parent && v.manager === source.manager && !before.has(v.id));
    if (copy) work.open(copy);
    else work.go("tickets");
  }
  function ask(op: "start" | "retry" | "cancel" | "reopen") {
    const current = t;
    const start = op === "start" || op === "retry";
    const allowRetry = op === "start" && !children.length && retryOnce;
    const targets = op === "retry" ? [current] : batch;
    const verb = op === "retry" ? "Retry worker" : op === "cancel" ? "Cancel ticket" : op === "reopen" ? "Reopen ticket" : "Start work";
    confirm.ask({
      title: verb + "?", subject: current.id + " · " + current.title, confirmLabel:verb,
      confirmVariant: op === "cancel" ? "danger-solid" : "primary",
      body: start ? "This authorizes the listed workers, including later launches after dependencies finish. Each uses its project's configured tools and permissions. A worktree alone does not restrict publishing."
        : op === "cancel" ? "Withdraw queued launches for this ticket and its subtasks. Already running sessions will continue." : "Return this ticket to draft and withdraw queued launches in the plan. Previous sessions remain available.",
      detail: start ? "Plan limit · " + root.limit + " launches including retries, " + used + " already used. Agent usage may incur charges." + (allowRetry ? " Recording failure after the worker stops authorizes one retry at the same base." : "") : undefined,
      fileGroups: start ? [{ text: "Approved scope", files: targets.map(v => {
        const p = store.projectByName(v.projects[0]);
        return [v.id, v.title, projectNames(v.projects), p?.defaultBranch || "Default branch", v.agent || p?.agent || "Project agent", p?.sandboxed ? "Docker" : "Host"].join(" · ");
      }) }] : undefined,
      onConfirm: () => void work.change({ op, ticketId:current.id, rev:current.rev, retryOnce:allowRetry || undefined }),
    });
  }
  function begin(next: typeof action) {
    winner = "";
    action = next;
    revision = t.rev;
    session = "";
    evidence = "";
  }
  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (!action) return;
    if (await work.change({ op:action, winner:winner || undefined, ticketId:t.id, rev:revision, text:evidence, session })) action = null;
  }
</script>

<section class="mb-6 space-y-3 border-b border-edge pb-5">
  {#if parent}
    <Button size="xs" class="max-w-full" onclick={() => work.open(parent)}><Icon name="arrow-left" size={13} /><span class="truncate">{parent.id} · {parent.title}</span></Button>
  {/if}
  <div class="flex flex-wrap items-center gap-2 text-sm text-faint">
    <span class="font-medium text-ink">{phase(t.state)}</span> · {projectNames(t.projects) || "Unscoped"} · {t.agent || "Project default"} · {used}/{root.limit} launches
  </div>
  {#if t.reason}<p class="text-ink-2">{t.reason}</p>{/if}
  {#if t.brief}<p class="text-prose whitespace-pre-wrap">{t.brief}</p>{/if}
  {#each [["Acceptance criteria",t.criteria], ["Evidence",t.evidence]] as part}
    {#if part[1]}<div><div class="label mb-1 text-faint">{part[0]}</div><p class="whitespace-pre-wrap">{part[1]}</p></div>{/if}
  {/each}
  {#if t.link}
    {#if /^https:\/\//.test(t.link)}
      <Button variant="accent" class="max-w-full" onclick={() => store.openURL(t.link)}><Icon name="external-link" /><span class="truncate">{t.link}</span></Button>
    {:else if t.link.startsWith("session:") && store.sessionById(t.link.slice(8))}
      <Button variant="accent" onclick={() => openSession(t.link.slice(8))}>Open source session</Button>
    {:else if !phone && t.link.startsWith("goal:") && t.projects.length === 1}
      <Button variant="accent" onclick={() => nav.openOverlay("goals",t.projects[0],t.link.slice(5))}>Open Goal</Button>
      {#if t.state === "review"}
        <Button disabled={locked} loading={work.saving === "releaseGoal"} onclick={releaseGoal}>Return to draft</Button>
      {/if}
    {:else}<p class="text-ink-2">{t.link}</p>{/if}
  {/if}
  {#if t.after.length}
    <div><h3 class="label text-faint">Dependencies</h3>
      {#each work.data.tickets.filter(v => t.after.includes(v.id)) as dependency (dependency.id)}<TicketRow ticket={dependency} />{/each}
    </div>
  {/if}
  {#if children.length}
    <div><h3 class="label mb-1 text-faint">Subtasks · {children.filter(c => c.state === "done").length}/{children.length}</h3>
      {#each children as child (child.id)}
        <TicketRow ticket={child} />
        {#if child.evidence}<p class="mb-2 ml-6 select-text whitespace-pre-wrap text-sm text-ink-2">{child.id === t.winner ? "Winner · " : ""}{child.evidence}</p>{/if}
      {/each}
      {#if t.comparison && active}<p class="mt-2 text-sm text-ink-2">Send each attempt to review, then choose a winner here. Both checkouts and sessions remain available.</p>{/if}
    </div>
  {/if}
  {#if t.sessions.length}
    <div class="space-y-1">
      <h3 class="label text-faint">Sessions</h3>
      {#each t.sessions as id (id)}
        {@const s = store.sessionById(id)}
        <div class="flex items-center gap-2">
          <Button block class="h-auto! min-w-0 shrink! py-1.5! text-left text-ink!" onclick={() => openSession(id)}>
            <Icon name="square-terminal" />
            <span class="min-w-0 flex-1">
              <span class="block truncate">{s?.title || id}</span>
              <span class="block truncate text-sm text-faint">{s ? [s.branch, s.agentState, s.delivery, s.checks].filter(Boolean).join(" · ") : "Open session history"}</span>
            </span>
            {#if work.waiting.some(w => w.id === id)}<span class="text-orange">Needs you</span>{/if}
            <Icon name="chevron-right" />
          </Button>
          {#if s?.prUrl}<Button variant="accent" onclick={() => store.openURL(s.prUrl)}>PR #{s.prNumber}</Button>{/if}
        </div>
        {#if !phone && s}
          <div class="flex flex-wrap gap-1">
            {#if s.prNumber && !s.prStale}
              <Button size="xs" onclick={() => reviewWorkspace.open(id)}>Review</Button>
            {/if}
            {#if s.bestOf}
              <Button size="xs" onclick={() => bestOf.open(id)}>Compare attempts</Button>
            {/if}
            {#if !s.location && s.status !== "shell"}
              {#each agents.filter(a => a !== (s.agent || "claude")) as agent}
                <Button size="xs" onclick={() => store.askSwitchAgent(id, agent)}>Switch to {agentName[agent]}</Button>
              {/each}
            {/if}
          </div>
        {/if}
      {/each}
    </div>
  {/if}
  {#if !phone}
    {#if canEdit && !linear && !parent && !children.length && t.limit-used >= 2}
      <label class="mb-2 flex items-center gap-2"><Checkbox bind:checked={retryOnce}/> Retry once if I mark a stopped worker as failed</label>
    {/if}
    {#if t.retryOnce}
      <div class="mb-2 flex flex-wrap items-center gap-2 text-sm text-ink-2">
        Recording failure after the worker stops queues one retry.
        <Button size="xs" disabled={locked} onclick={() => work.change({op:"revokeRetry",ticketId:t.id,rev:t.rev})}>Revoke retry</Button>
      </div>
    {/if}
    {#if !parent && !t.comparison && complete && t.state === "running" && t.projects.length > 1}
      <p class="mb-2 select-text text-sm text-ink-2">Test accepted commits together before closing this plan. Run <code>lola work check {t.id} --rev {t.rev} --image IMAGE@sha256:DIGEST --command '…'</code> with a local Docker image.</p>
    {/if}
    {#if canEdit && linear}
      <p class="mb-2 text-sm text-ink-2">Following a Linear issue. Preview text changes with <code class="select-text">lola work sync {t.id} --rev {t.rev}</code>. Link its existing session to track progress. To start a separate worker, edit the ticket and clear the Linear reference.</p>
    {:else if canEdit && !parent && incomplete.length}
      <p class="mb-2 text-sm text-ink-2">Before starting, add a brief, acceptance criteria and one repository to {incomplete.map(c => c.id).join(", ")}.</p>
    {/if}
    <div class="flex flex-wrap gap-1">
      {#if canEdit && !parent && !children.length && !t.sessions.length && t.projects.length === 1 && store.projectByName(t.projects[0])?.kind !== "stack" && /^linear:[a-f0-9-]{36}$/i.test(t.link)}
        <Button variant="secondary" disabled={locked || racing || work.manager?.paused} loading={racing} onclick={askBestOf}>Best of Claude and Codex</Button>
      {/if}
      {#if canEdit && !parent && batch.length}
        <Button variant="primary" disabled={locked || linear || work.manager?.paused || !!incomplete.length} onclick={() => ask("start")}><Icon name="play" size={14} />Start {batch.length} {batch.length === 1 ? "session" : "sessions"}</Button>
      {/if}
      {#if !handedOff && t.state === "failed" && !children.length}<Button variant="primary" disabled={locked || linear || work.manager?.paused} onclick={() => ask("retry")}>Retry worker</Button>{/if}
      {#if canEdit}
        <Button variant="secondary" onclick={() => work.go("edit",t.manager,t.id)}>Edit ticket</Button>
        {#if !parent && !t.comparison && !t.sessions.length && t.projects.length}
          <Button variant="secondary" onclick={() => work.create({ parent:t.id, manager:t.manager })}><Icon name="plus" size={14} />Add subtask</Button>
        {/if}
        {#if !children.length && available.length}<Button onclick={() => begin("link")}>Link session</Button>{/if}
      {/if}
      {#if active && !parent?.comparison && (complete || (!children.length && ["review","draft"].includes(t.state)))}
        <Button variant={canEdit ? "ghost" : "primary"} onclick={() => begin("done")}>{t.comparison ? "Choose winner" : canEdit ? "Verify manually" : "Accept work"}</Button>
      {/if}
      {#if !children.length && ["running","blocked"].includes(t.state)}
        <Button variant="primary" onclick={() => begin("review")}>Send to review</Button>
        <Button onclick={() => begin("fail")}>Mark failed</Button>
      {/if}
      {#if !t.parent && !handedOff}
        <Button disabled={locked} loading={work.saving === "duplicate"} title="Copy this work and its dependencies into a draft without references, session links or approvals" onclick={duplicate}>Duplicate {children.length ? "plan" : "ticket"} as draft</Button>
      {/if}
      {#if !handedOff && !root.winner && ["done","cancelled","failed","review"].includes(t.state)}<Button disabled={locked} onclick={() => ask("reopen")}>Reopen</Button>{/if}
      {#if active && !handedOff}<Button variant="danger" disabled={locked} onclick={() => ask("cancel")}>Cancel ticket</Button>{/if}
    </div>
    {#if canEdit && !parent && !children.length && !t.link && !t.sessions.length && t.projects.length === 1}
      <WorkGoal ticket={t} onaccepted={() => void work.refresh()} />
    {/if}
    {#if action}
      <form class="work-form rounded-lg border border-edge bg-panel p-4" onsubmit={submit}>
        {#if action === "link"}
          <label>Existing worker
            <Select bind:value={session}>
              <option value="" disabled>Choose a session</option>
              {#each available as s (s.id)}<option value={s.id}>{store.displayNameFor(s.project)} · {s.title || s.id}</option>{/each}
            </Select>
          </label>
        {:else}
          {#if t.comparison && action === "done"}
            <label>Winning attempt<Select bind:value={winner}>
              <option value="" disabled>Choose an attempt</option>
              {#each children.filter(c => c.state === "review") as child}<option value={child.id}>{child.id} · {child.title}</option>{/each}
            </Select></label>
          {/if}
          <label>{action === "fail" ? "Reason for failure" : "What did you check?"}
            <textarea required rows="3" maxlength="8000" bind:value={evidence}></textarea>
          </label>
        {/if}
        {#if revision !== t.rev}<p class="text-orange">The ticket changed. Cancel and review the current revision first.</p>{/if}
        <div class="flex items-center gap-2">
          <Button type="submit" variant="primary" loading={work.saving === action} disabled={revision !== t.rev || (t.comparison && action === "done" && !winner) || locked || !(session || evidence.trim())}>{action === "link" ? "Link session" : action === "done" ? "Mark done" : action === "review" ? "Record for review" : t.retryOnce ? "Record failure and retry" : "Confirm failure"}</Button>
          <Button onclick={() => begin(null)}>Cancel</Button>
        </div>
      </form>
    {/if}
  {/if}
</section>
