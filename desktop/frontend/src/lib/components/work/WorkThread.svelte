<script lang="ts">
  import { tick, untrack } from "svelte";
  import { store } from "$lib/store.svelte";
  import Disclosure from "../Disclosure.svelte";
  import Select from "../Select.svelte";
  import { work, managerAllows } from "$lib/work.svelte";
  import type { WorkEvent } from "$lib/work";
  import { agoPhrase, exactTime } from "$lib/time";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import LolaSprite from "./LolaSprite.svelte";
  import TicketDetail from "./TicketDetail.svelte";

  let { phone, openSession }: { phone: boolean; openSession: (id:string) => void } = $props();
  const thread = untrack(() => work.key);
  let region = $state<HTMLDivElement>();
  let count = $state(120);
  let composing = $state<HTMLTextAreaElement>();
  let follow = !work.ticketID;
  let contextProject = $state("");
  let files = $state("");
  let compareProject = $state("");
  let compareFiles = $state("");
  const repositories = $derived(store.projects.filter(p => manager && p.kind !== "stack" && managerAllows(manager,p)));
  let unread = $state(false);
  let last = 0;
  const visible = $derived(work.events.slice(-count));
  const recent = $derived(visible.slice(-50));
  const manager = $derived(work.manager);
  const revising = $derived(work.ticket?.state === "draft" && !work.children.length);
  const draft = $derived(work.draft[thread]);
  let picking = $state(false);
  const peers = $derived(work.data.managers.filter(m => !m.paused && m.id !== manager?.id));
  const recipient = $derived(peers.find(m => m.id === draft?.recipient));
  const mention = $derived(peers.length > 0 && !contextProject && !work.ticketID && !draft?.recipient && draft?.text.startsWith("@"));
  const stale = $derived(!!draft && ((!!draft.recipient && (!recipient || recipient.rev !== draft.recipientRev)) || draft.rev !== manager?.rev || draft.ticketRev !== work.ticket?.rev));

  // A poll can change the focused draft or manager scope while the user
  // types. Pin the version they started from across navigation and refresh.
  function setDraft(text: string, rebase = false) {
    if ((!text && !draft?.recipient) || !manager) delete work.draft[thread];
    else if (!rebase && draft) draft.text = text;
    else work.draft[thread] = { text, recipient:draft?.recipient, recipientRev:recipient?.rev, rev: manager.rev, ticketRev: work.ticket?.rev };
  }

  function address(id?:string) {
    if (!manager || work.saving) return;
    const target = peers.find(m => m.id === id);
    const text = mention ? draft.text.slice(1 + (target?.name.length ?? 0)).trimStart() : draft?.text ?? "";
    work.draft[thread] = { text, rev: draft?.rev ?? manager.rev, recipient:target?.id, recipientRev:target?.rev };
    picking = false;
    composing?.focus();
  }

  function scroll() {
    if (!region) return;
    follow = region.scrollHeight - region.clientHeight - region.scrollTop < 50;
    if (follow) unread = false;
    work.scroll.set(thread, region.scrollTop);
  }
  function newest() {
    if (region) region.scrollTop = region.scrollHeight;
    follow = true;
    unread = false;
  }
  $effect(() => {
    const node = region;
    const end = visible.at(-1)?.id ?? 0;
    if (!node || !end || end === last) return;
    const previous = last;
    last = end;
    void tick().then(() => {
      if (!previous && work.scroll.has(thread)) {
        node.scrollTop = work.scroll.get(thread)!;
        scroll();
      } else if (follow) newest();
      else if (previous) unread = true;
    });
  });
  async function earlier() {
    if (!region) return;
    const height = region.scrollHeight;
    count += 120;
    await tick();
    region.scrollTop += region.scrollHeight - height;
  }
  async function send(op: "chat"|"plan"|"split") {
    if (!manager || manager.paused || !draft?.text.trim() || stale || work.saving || work.readError) return;
    if (mention || picking) return;
    const { text, rev, ticketRev } = draft;
    if (draft.recipient) {
      if (!recipient || op !== "chat" || contextProject) return;
      const id = recipient.id;
      if (await work.change({op:"handoff", managerId:manager.id, rev, recipient:id, recipientRev:draft.recipientRev, text})) {
        if (work.draft[thread]?.text === text) delete work.draft[thread];
        if (work.key === thread) work.go("chat",id);
      }
      return;
    }
    if (await work.change({ op, managerId:manager.id, contextProject: contextProject || undefined,
      files: contextProject ? files.trim() : undefined, compareProject: compareProject || undefined,
      compareFiles: compareProject ? compareFiles.trim() : undefined, text, ticketId:work.ticketID || undefined, rev, ticketRev })) {
      contextProject = files = compareProject = compareFiles = "";
      if (work.draft[thread]?.text === text) delete work.draft[thread];
      await tick();
      newest();
      composing?.focus();
    }
  }
  function jump(id:number) {
    const row = region?.querySelector<HTMLElement>('[data-event="'+id+'"]');
    row?.scrollIntoView?.({ block:"center" });
    row?.focus({ preventScroll:true });
  }
  function caption(e:WorkEvent) {
    switch (e.kind) {
      case "user": return "You";
      case "handoff": return "Sent to";
      case "brain": return "Brain summary";
      case "integration": return "Integration check";
      case "routine": return "Routine";
      case "decision": return "Decision";
      case "context": return "Attached context";
      case "plan": return "Ticket";
      case "status": return "Activity";
      case "error": return "Could not continue";
      default: return manager?.name || "Manager";
    }
  }
</script>

<div data-work-messages class="min-h-0 overflow-y-auto" bind:this={region} onscroll={scroll}>
  <div class="mx-auto max-w-[740px] px-5 py-5 [overflow-wrap:anywhere] @2xl:px-8">
    {#if work.ticket}
      <TicketDetail ticket={work.ticket} {openSession} {phone} />
    {:else if manager && !phone && !visible.some(e => e.kind === "user")}
      <div class="mb-6">
        <LolaSprite name={manager.name} instructions={manager.instructions} avatar={manager.avatar} size={74} {manager}/>
        <h2 class="mb-1 mt-2 text-lg font-semibold">What would you like to work on?</h2>
        <p class="text-prose text-ink-2">Ask {manager.name} a question or describe a change. Request a plan to create draft tickets. Starting a worker takes a separate decision.</p>
        <div class="mt-4 flex flex-wrap gap-2">
          {#each ["What needs my attention?", "Summarize open work", "Suggest the next steps"] as idea}
            <Button variant="secondary" onclick={() => { setDraft(idea, true); composing?.focus(); }}>{idea}</Button>
          {/each}
        </div>
      </div>
    {/if}
    {#if work.events.length > count}<Button onclick={earlier}>Load earlier messages</Button>{/if}
    {#each visible as e (e.id)}
      {@const t = work.byID.get(e.ticket)}
      {@const user = e.kind === "user"}
      {@const compact = ["status","decision","plan","context"].includes(e.kind)}
      <div tabindex="-1" data-event={e.id} class="my-4 rounded-lg focus-visible:outline-2 focus-visible:outline-accent {user ? 'ml-auto w-fit max-w-[90%] bg-sel px-4 py-2.5' : e.kind === 'question' ? 'border border-edge bg-panel p-4' : compact ? 'my-2! text-ink-2' : ''}">
        <div class="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-faint">
          {#if !user}
            <Icon name={compact ? "activity" : e.kind === "error" ? "triangle-alert" : e.kind === "question" ? "circle-help" : "layers"} class={e.kind === "error" ? "text-bad" : e.kind === "question" ? "text-orange" : compact ? "text-faint" : "text-magenta"} size={14} />
          {/if}
          <span class="font-medium {compact ? '' : 'text-ink'}">{caption(e)}</span>
          {#if e.peer}
            {@const peer = work.data.managers.find(m => m.id === e.peer)}
            {#if peer}<Button size="xs" variant="accent" onclick={() => work.go("chat",peer.id)}>{user ? "via " : ""}@{peer.name}</Button>{:else}Former manager{/if}
          {/if}
          <time datetime={e.at} title={exactTime(e.at)}>{agoPhrase(e.at)}</time>
          {#if t && t.id !== work.ticketID}
            <Button variant="accent" size="xs" class="max-w-full" onclick={() => work.open(t)}><span class="truncate">{t.id} · {t.title}</span><Icon name="chevron-right" size={12} /></Button>
          {/if}
        </div>
        {#if !t || t.id === work.ticketID || e.kind !== "plan" || e.text !== t.title}
          <p class="select-text whitespace-pre-wrap {compact ? '' : 'text-prose'}">{e.text}</p>
        {/if}
        {#if e.session}<Button variant="accent" size="xs" onclick={() => openSession(e.session)}><Icon name="square-terminal" size={13} />Open session</Button>{/if}
        {#if e.kind === "error" && !phone}
          {@const last = work.events.filter(v => v.kind === "user" && v.id < e.id).at(-1)}
          {#if last}<Button size="xs" onclick={() => { setDraft(last.text, true); composing?.focus(); }}>Restore prompt</Button>{/if}
        {/if}
      </div>
    {/each}
    {#if manager?.busy}<p role="status" class="flex items-center gap-2 text-faint"><Icon name="loader-circle" class="animate-loading-ring" />{manager.name} is working</p>{/if}
    {#if phone && !visible.length && !work.ticket}<p class="text-faint">No messages here yet.</p>{/if}
  </div>
</div>

<div class="mx-auto w-full max-w-[740px] min-w-0 px-4 pb-4 @2xl:px-7">
  {#if recent.length}
    <div class="flex items-center gap-2 text-sm text-faint">
      <span>Activity</span>
      <div role="group" aria-label="Recent activity" class="flex min-w-0 flex-1 items-center gap-0.5">
        {#each recent as e (e.id)}
          {@const title = caption(e) + " · " + e.text.slice(0,120)}
          <Button size="xs" variant="bare" class="min-w-0 flex-1! px-0!" {title} aria-label={title} onclick={() => jump(e.id)}
            onkeydown={(ev) => {
              if (ev.key !== "ArrowLeft" && ev.key !== "ArrowRight") return;
              ev.preventDefault();
              const el = ev.currentTarget;
              const next = ev.key === "ArrowLeft" ? el.previousElementSibling : el.nextElementSibling;
              if (next instanceof HTMLElement) next.focus();
            }}>
            <span class="block h-1.5 w-full rounded-sm {e.kind === 'error' ? 'bg-bad' : e.kind === 'question' ? 'bg-orange' : e.kind === 'user' ? 'bg-accent' : e.kind === 'reply' ? 'bg-magenta' : 'bg-edge'}"></span>
          </Button>
        {/each}
      </div>
      {#if unread}<Button size="xs" variant="accent" onclick={newest}>New messages ↓</Button>{/if}
    </div>
  {/if}
  {#if phone}
    <p class="text-sm text-faint">Open a linked session to answer a worker. Manage tickets on your Mac.</p>
  {:else if manager}
    {#if manager.paused}
      <p class="text-ink-2">Manager paused. Existing sessions continue.</p>
    {:else}
      <div class="rounded-xl border border-edge bg-panel p-2 focus-within:border-accent">
        {#if stale}
          <div class="flex flex-wrap items-center gap-2 px-2 text-sm text-orange">
            <span>Review the updated ticket or manager settings before sending.</span>
            <Button size="xs" disabled={!!work.saving} onclick={() => setDraft(draft.text, true)}>Use current revision</Button>
          </div>
        {/if}
        {#if draft?.recipient}
          <div class="flex flex-wrap items-center gap-2 px-2 text-sm text-ink-2">
            <Button size="sm" variant="accent" disabled={!!work.saving} onclick={() => address()}>@{recipient?.name ?? "Unavailable"} ×</Button>
            Only this message will be shared. The reply opens in their conversation.
          </div>
        {:else if picking || mention}
          <div class="flex max-h-36 flex-wrap items-center gap-2 overflow-auto px-2 py-1">
            {#each peers.filter(m => !mention || m.name.toLowerCase().startsWith(draft.text.slice(1).toLowerCase().trim()) || draft.text.toLowerCase().startsWith("@"+m.name.toLowerCase()+" ")) as peer}
              <Button size="sm" variant="secondary" onclick={() => address(peer.id)}><LolaSprite name={peer.name} instructions={peer.instructions} avatar={peer.avatar} source={peer} size={28}/>@{peer.name}</Button>
            {:else}<span class="text-sm text-faint">No matching active managers</span>{/each}
            <Button size="sm" onclick={() => {picking=false; if (mention) setDraft(draft.text.slice(1));}}>Cancel</Button>
          </div>
        {:else if repositories.length}
          <Disclosure class="mb-1 text-sm text-ink-2" label={contextProject ? "Context · " + [contextProject,compareProject].filter(Boolean).map(id => store.displayNameFor(id)).join(" + ") : "Add project context"}>
            <div class="work-form max-h-[35vh] overflow-y-auto p-2">
              <label>Repository
                <Select bind:value={contextProject} disabled={!!work.saving} onchange={() => files = compareProject = compareFiles = ""}>
                  <option value="">No attached context</option>
                  {#each repositories as p (p.name)}<option value={p.name}>{store.displayNameFor(p.name)}</option>{/each}
                </Select>
              </label>
              {#if contextProject}
                <label>Committed paths (optional)
                  <textarea rows="2" maxlength="1200" bind:value={files} disabled={!!work.saving} placeholder="README.md"></textarea>
                </label>
                {#if repositories.length > 1}
                  <label>Compare with
                    <Select bind:value={compareProject} disabled={!!work.saving} onchange={() => compareFiles = ""}>
                      <option value="">No second repository</option>
                      {#each repositories.filter(p => p.name !== contextProject) as p (p.name)}<option value={p.name}>{store.displayNameFor(p.name)}</option>{/each}
                    </Select>
                  </label>
                  {#if compareProject}
                    <label>Comparison paths
                      <textarea rows="2" maxlength="1200" bind:value={compareFiles} disabled={!!work.saving} placeholder="README.md"></textarea>
                    </label>
                  {/if}
                {/if}
                <p>Enter up to four paths per repository, one per line. Use . or a trailing slash for a directory listing. The next message sends approved lessons and the first 8 KB of each file from the local default branch or its origin tracking ref to the manager provider. Leave out secrets.</p>
              {/if}
            </div>
          </Disclosure>
        {/if}
        <textarea bind:this={composing} value={draft?.text ?? ""} oninput={e => setDraft(e.currentTarget.value)}
          aria-label="Message {manager.name}" placeholder="Message {manager.name}{work.ticketID ? ' about ' + work.ticketID : ''}…"
          rows="2" maxlength="8000" class="block max-h-40 min-h-12 w-full resize-y border-0 bg-transparent px-2 py-1 text-prose text-ink outline-none!"
          onkeydown={e => { if (!e.isComposing && e.key === "Enter" && !e.shiftKey && !e.ctrlKey && !e.altKey) { e.preventDefault(); void send("chat"); } }}></textarea>
        <div class="flex flex-wrap items-center gap-1">
          {#if peers.length && !work.ticketID && !draft?.recipient && !contextProject}
            <Button size="sm" disabled={!!work.saving} title="Ask another manager" aria-label="Ask another manager" onclick={() => picking = !picking}>@</Button>
          {/if}
          <span class="mr-auto truncate px-2 text-sm text-faint">{manager.agent || "Default agent"}{work.ticketID ? " · " + work.ticketID : ""}</span>
          {#if !draft?.recipient && !mention && !picking}
          {#if revising && work.ticket && !work.ticket.parent && work.ticket.projects.length && !work.ticket.sessions.length}
            <Button size="sm" variant="secondary" title="Ask for dependent subtasks without starting workers" disabled={!!work.saving || stale || !draft?.text.trim() || !!work.readError} onclick={() => send("split")}>Split into tasks</Button>
          {/if}
          <Button variant="secondary" size="sm" title={revising ? "Revise this draft in place without launching workers" : "Request a draft plan without launching workers"} loading={work.saving === "plan"} disabled={!!work.saving || stale || !draft?.text.trim() || !!work.readError} onclick={() => send("plan")}><Icon name="list-checks" size={14} />{revising ? "Revise draft" : "Plan"}</Button>
          {/if}
          <Button variant="primary" size="sm" loading={work.saving === "chat"} disabled={!!mention || picking || !!work.saving || stale || !draft?.text.trim() || !!work.readError} onclick={() => send("chat")}><Icon name="send" size={14} />{recipient ? "Ask " + recipient.name : manager.busy ? "Queue" : "Send"}</Button>
        </div>
      </div>
    {/if}
  {/if}
</div>
