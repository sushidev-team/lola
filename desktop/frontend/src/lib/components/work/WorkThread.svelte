<script lang="ts">
  import { tick, untrack } from "svelte";
  import { work } from "$lib/work.svelte";
  import type { WorkEvent } from "$lib/work";
  import { agoPhrase, exactTime } from "$lib/time";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import TicketDetail from "./TicketDetail.svelte";

  let { phone, openSession }: { phone: boolean; openSession: (id:string) => void } = $props();
  const thread = untrack(() => work.key);
  let region = $state<HTMLDivElement>();
  let count = $state(120);
  let composing = $state<HTMLTextAreaElement>();
  let follow = !work.ticketID;
  let unread = $state(false);
  let last = 0;
  const visible = $derived(work.events.slice(-count));
  const recent = $derived(visible.slice(-50));
  const manager = $derived(work.manager);
  const revising = $derived(work.ticket?.state === "draft" && !work.children.length);
  const draft = $derived(work.draft[thread]);
  const stale = $derived(!!draft && (draft.rev !== manager?.rev || draft.ticketRev !== work.ticket?.rev));

  // A poll can change the focused draft or manager scope while the user
  // types. Pin the version they started from across navigation and refresh.
  function setDraft(text: string, rebase = false) {
    if (!text || !manager) delete work.draft[thread];
    else if (!rebase && draft) draft.text = text;
    else work.draft[thread] = { text, rev: manager.rev, ticketRev: work.ticket?.rev };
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
  async function send(op: "chat"|"plan") {
    if (!manager || manager.paused || !draft?.text.trim() || stale || work.saving || work.readError) return;
    const { text, rev, ticketRev } = draft;
    if (await work.change({ op, managerId:manager.id, text, ticketId:work.ticketID || undefined, rev, ticketRev })) {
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
      case "routine": return "Routine";
      case "decision": return "Decision";
      case "plan": return "Ticket";
      case "status": return "Activity";
      case "error": return "Could not continue";
      default: return manager?.name || "Manager";
    }
  }
</script>

<div class="min-h-0 overflow-y-auto" bind:this={region} onscroll={scroll}>
  <div class="mx-auto max-w-[740px] px-5 py-5 [overflow-wrap:anywhere] @2xl:px-8">
    {#if work.ticket}
      <TicketDetail ticket={work.ticket} {openSession} {phone} />
    {:else if manager && !phone && !visible.some(e => e.kind === "user")}
      <div class="mb-6">
        <h2 class="mb-1 text-lg font-semibold">What would you like to work on?</h2>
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
      {@const compact = ["status","decision","plan"].includes(e.kind)}
      <div tabindex="-1" data-event={e.id} class="my-4 rounded-lg focus-visible:outline-2 focus-visible:outline-accent {user ? 'ml-auto w-fit max-w-[90%] bg-sel px-4 py-2.5' : e.kind === 'question' ? 'border border-edge bg-panel p-4' : compact ? 'my-2! text-ink-2' : ''}">
        <div class="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-faint">
          {#if !user}
            <Icon name={compact ? "activity" : e.kind === "error" ? "triangle-alert" : e.kind === "question" ? "circle-help" : "layers"} class={e.kind === "error" ? "text-bad" : e.kind === "question" ? "text-orange" : compact ? "text-faint" : "text-magenta"} size={14} />
          {/if}
          <span class="font-medium {compact ? '' : 'text-ink'}">{caption(e)}</span>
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
        <textarea bind:this={composing} value={draft?.text ?? ""} oninput={e => setDraft(e.currentTarget.value)}
          aria-label="Message {manager.name}" placeholder="Message {manager.name}{work.ticketID ? ' about ' + work.ticketID : ''}…"
          rows="2" maxlength="8000" class="block max-h-40 min-h-12 w-full resize-y border-0 bg-transparent px-2 py-1 text-prose text-ink outline-none!"
          onkeydown={e => { if (!e.isComposing && e.key === "Enter" && !e.shiftKey && !e.ctrlKey && !e.altKey) { e.preventDefault(); void send("chat"); } }}></textarea>
        <div class="flex items-center gap-1">
          <span class="mr-auto truncate px-2 text-sm text-faint">{manager.agent || "Default agent"}{work.ticketID ? " · " + work.ticketID : ""}</span>
          <Button variant="secondary" size="sm" title={revising ? "Revise this draft in place without launching workers" : "Request a draft plan without launching workers"} loading={work.saving === "plan"} disabled={!!work.saving || stale || !draft?.text.trim() || !!work.readError} onclick={() => send("plan")}><Icon name="list-checks" size={14} />{revising ? "Revise draft" : "Plan"}</Button>
          <Button variant="primary" size="sm" loading={work.saving === "chat"} disabled={!!work.saving || stale || !draft?.text.trim() || !!work.readError} onclick={() => send("chat")}><Icon name="send" size={14} />{manager.busy ? "Queue" : "Send"}</Button>
        </div>
      </div>
    {/if}
  {/if}
</div>
