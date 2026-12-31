<script lang="ts">
  import { work, projectNames, phase } from "$lib/work.svelte";
  import type { WorkTicket } from "$lib/work";
  import { confirm } from "$lib/confirm.svelte";
  import { store } from "$lib/store.svelte";
  import { nav } from "$lib/nav.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import { bestOf } from "$lib/bestof.svelte";
  import { reviewWorkspace } from "$lib/reviewworkspace.svelte";
  import WorkGoal from "./WorkGoal.svelte";
  import WorkAnswer from "./WorkAnswer.svelte";
  import TicketDocument from "./TicketDocument.svelte";
  import TicketRow from "./TicketRow.svelte";
  import { ticketPlan, ticketText } from "./ticketDetail";

  let { ticket: t, openSession, phone }: { ticket: WorkTicket; openSession: (id:string) => void; phone: boolean } = $props();
  const { parent, root, children, linear, incomplete, unsavedChildren, complete, used, canEdit, active } = $derived(ticketPlan(t));
  const locked = $derived(!!work.saving || !!work.readError);
  const agents = ["claude", "codex", "opencode"] as const;
  const agentName = { claude:"Claude", codex:"Codex", opencode:"OpenCode" };
  const proposal = $derived.by(()=>{
    const decision = work.events.find(e=>e.kind==="decision" && e.ticket===t.id && e.manager===t.manager && e.proposalId);
    return decision && work.data.events.find(e=>e.id===decision.proposalId && e.kind==="proposal" && e.manager===t.manager);
  });

  function releaseGoal() {
    const current = t;
    confirm.ask({
      title: "Move this ticket back to To do?", subject: current.id + " · " + current.title,
      body: "This cancels an unstarted Goal and keeps its history. If execution has started, cancel it in Goals and wait for its workers to stop first.",
      confirmLabel: "Move to To do", confirmVariant: "primary",
      onConfirm: () => void work.change({ op:"releaseGoal", ticketId:current.id, rev:current.rev }),
    });
  }

</script>

<section class="grid min-w-0 grid-cols-1 gap-5">
  {#if !phone && (canEdit || work.ticketEdits[t.id])}
    <TicketDocument ticket={t}/>
  {:else}
    {#if phone}
      {#if parent}
        <Button size="xs" class="max-w-full" onclick={() => work.open(parent)}><Icon name="arrow-left" size={13} /><span class="truncate">{parent.id} · {parent.title}</span></Button>
      {/if}
      <p class="text-sm text-faint">{phase(t.state)} · {projectNames(t.projects) || "Unscoped"} · {t.agent || "Project default"} · {used}/{root.limit} launches</p>
    {:else}
      <h1 class="select-text text-xl font-semibold text-pretty">{t.title}</h1>
    {/if}
    {#if t.reason}<p class="text-ink-2">{t.reason}</p>{/if}
    {#if t.brief}
      {#if phone}<p class="text-prose whitespace-pre-wrap">{t.brief}</p>
      {:else}<div class="ticket-copy"><WorkAnswer text={ticketText(t.brief)}/></div>{/if}
    {/if}
    {#if t.criteria}
      <div class="ticket-copy criteria">
        <h2 class="mb-3.5 text-lg">Acceptance criteria</h2>
        {#if phone}<p class="whitespace-pre-wrap">{t.criteria}</p>
        {:else}<WorkAnswer text={ticketText(t.criteria,true)}/>{/if}
      </div>
    {/if}
  {/if}
  {#if t.evidence}
    <div>
      <h2 class="mb-2 text-lg">Evidence</h2>
      {#if phone}<p class="whitespace-pre-wrap">{t.evidence}</p>
      {:else}<WorkAnswer compact text={t.evidence}/>{/if}
    </div>
  {/if}
  {#if !phone && proposal}
    <Button variant="accent" class="-mt-2 justify-self-start px-0!" onclick={()=>work.openConversation(t.manager,proposal.id)}>
      <Icon name="message-square-text" size={14}/>View original suggestion
    </Button>
  {/if}
  {#if t.link}
    {#if /^https:\/\//.test(t.link)}
      <Button variant="accent" class="max-w-full" onclick={() => store.openURL(t.link)}><Icon name="external-link" /><span class="truncate">{t.link}</span></Button>
    {:else if t.link.startsWith("session:") && store.sessionById(t.link.slice(8))}
      <Button variant="accent" onclick={() => openSession(t.link.slice(8))}>Open source session</Button>
    {:else if !phone && t.link.startsWith("goal:") && t.projects.length === 1}
      <Button variant="accent" onclick={() => nav.openOverlay("goals",t.projects[0],t.link.slice(5))}>Open Goal</Button>
      {#if t.state === "review"}
        <Button disabled={locked} loading={work.saving === "releaseGoal"} onclick={releaseGoal}>Move to To do</Button>
      {/if}
    {:else}<p class="text-ink-2">{t.link}</p>{/if}
  {/if}
  {#if t.after.length}
    <div><h3 class="font-semibold">Dependencies</h3>
      {#each work.data.tickets.filter(v => t.after.includes(v.id)) as dependency (dependency.id)}<TicketRow ticket={dependency} />{/each}
    </div>
  {/if}
  {#if children.length}
    <div><h3 class="mb-1 font-semibold">Subtasks · {children.filter(c => c.state === "done").length}/{children.length}</h3>
      {#each children as child (child.id)}
        <TicketRow ticket={child} />
        {#if child.evidence}<p class="mb-2 ml-6 select-text whitespace-pre-wrap text-sm text-ink-2">{child.id === t.winner ? "Winner · " : ""}{child.evidence}</p>{/if}
      {/each}
      {#if t.comparison && active}<p class="mt-2 text-sm text-ink-2">Send each attempt to review, then choose a winner here. Both checkouts and sessions remain available.</p>{/if}
    </div>
  {/if}
  {#if t.sessions.length}
    <div class="space-y-1">
      <h3 class="font-semibold">Sessions</h3>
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
    {:else if canEdit && !parent && unsavedChildren.length}
      <p class="mb-2 text-sm text-orange">Save or discard changes to {unsavedChildren.map(c => c.id).join(", ")} before starting.</p>
    {:else if canEdit && !parent && incomplete.length}
      <p class="mb-2 text-sm text-ink-2">Before starting, add a brief, acceptance criteria and one repository to {incomplete.map(c => c.id).join(", ")}.</p>
    {/if}
    {#if canEdit && !parent && !children.length && !t.link && !t.sessions.length && t.projects.length === 1}
      <WorkGoal ticket={t} onaccepted={() => void work.refresh()} />
    {/if}
  {/if}
</section>

<style>
  .ticket-copy :global(.answer .lead) { font-weight:400; }
  .ticket-copy :global(.answer .points) { gap:9px; }
  .ticket-copy.criteria :global(.answer) { line-height:1.5; }
  .ticket-copy.criteria :global(.answer .points) { gap:4px; }
</style>
