<script lang="ts">
  import type { WorkTicket } from "$lib/work";
  import { work } from "$lib/work.svelte";
  import { confirm } from "$lib/confirm.svelte";
  import { contentError, type TicketContent } from "./ticketContent";
  import { ticketPlan, ticketText } from "./ticketDetail";
  import WorkAnswer from "./WorkAnswer.svelte";
  import Button from "../Button.svelte";
  import Disclosure from "../Disclosure.svelte";

  let { ticket }: {ticket:WorkTicket} = $props();
  const draft = $derived(work.ticketEdits[ticket.id]);
  const content = $derived(draft?.content ?? ticket);
  const conflict = $derived(!!draft && (ticket.rev!==draft.rev || !ticketPlan(ticket).canEdit));
  const invalid = $derived(draft ? contentError(draft.content) : "");
  // Only the editable desktop view needs the rich-text engine.
  const editor = import("./TicketRichText.svelte");

  function update(field:keyof TicketContent,text:string) {
    work.editText(ticket,field,text);
  }
  function save() {
    if (draft && !conflict && !invalid) void work.saveText(ticket.id);
  }
  function keyboard(e:KeyboardEvent) {
    if (e.isComposing || e.defaultPrevented) return;
    if (e.key==="Escape") {
      e.stopPropagation();
      e.preventDefault();
      if (!work.saving) {
        delete work.ticketEdits[ticket.id];
        work.error="";
        (e.target as HTMLElement).blur();
      }
    } else if (e.key==="Enter" && (e.metaKey || e.ctrlKey || (e.target as HTMLElement).closest("[data-title]"))) {
      e.stopPropagation();
      e.preventDefault();
      (e.target as HTMLElement).blur();
      save();
    }
  }
  function resolve() {
    const current = ticket;
    const edit = draft;
    confirm.ask({
      title:"Save over the newer text?", subject:current.title,
      body:"Replace this ticket’s title, description and acceptance criteria with your edits. Other ticket properties stay unchanged.",
      confirmLabel:"Replace ticket text",
      onConfirm:()=>{
        if (work.ticketEdits[current.id] !== edit || work.byID.get(current.id)?.rev !== current.rev) return;
        edit.rev = current.rev;
        void work.saveText(current.id);
      },
    });
  }
</script>

<div class="document grid min-w-0 grid-cols-1 gap-5" role="group" aria-label="Ticket text"
  onfocusout={e=>{ if (!(e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget))) save(); }} onkeydowncapture={keyboard}>
  {#if conflict}
    <div role="alert" class="rounded-lg border border-edge bg-panel p-3 text-sm">
      <p class="font-medium text-orange">This ticket changed. Your edits are still here.</p>
      <Disclosure class="mt-1" label="View saved text">
        <div class="my-2 space-y-3 select-text text-ink-2">
          <p class="font-semibold">{ticket.title}</p>
          {#if ticket.brief}<WorkAnswer compact text={ticketText(ticket.brief)}/>{/if}
          {#if ticket.criteria}
            <p class="font-medium">Acceptance criteria</p>
            <WorkAnswer compact text={ticketText(ticket.criteria,true)}/>
          {/if}
        </div>
      </Disclosure>
      {#if ticketPlan(ticket).canEdit}
        <Button size="xs" class="mt-2" variant="secondary" disabled={!!work.saving || !!invalid || !!work.readError} onclick={resolve}>Keep my edits…</Button>
      {/if}
    </div>
  {/if}
  {#if invalid}<p class="text-sm text-orange" role="alert">{invalid}</p>{/if}
  <h1 class="edit-area text-xl font-semibold text-pretty">
    <span role="textbox" aria-label="Ticket title" aria-required="true" tabindex="0" data-title
      class="block min-h-6 cursor-text select-text outline-none" contenteditable="plaintext-only"
      bind:textContent={()=>content.title,text=>update("title",text ?? "")}></span>
    {#if !content.title}<span aria-hidden="true" class="pointer-events-none absolute top-0 left-0 text-faint">Ticket title</span>{/if}
  </h1>
  {#if ticket.reason}<p class={ticket.reason.startsWith("Ticket rule · ") ? "text-sm text-orange" : "text-ink-2"}>{ticket.reason}</p>{/if}
  {#each ["brief","criteria"] as field}
    {@const criteria = field==="criteria"}
    {@const text = (criteria ? content.criteria : content.brief) || ""}
    <div class="min-w-0" class:criteria>
      {#if criteria}<h2 class="mb-2 text-lg">Acceptance criteria</h2>{/if}
      <div class="edit-area">
        {#await editor}
          {#if text}<WorkAnswer text={ticketText(text,criteria)}/>{/if}
        {:then {default:RichText}}
          <RichText label={criteria ? "Acceptance criteria" : "Description"} value={text} {criteria}
            placeholder={criteria ? "Add acceptance criteria…" : "Add a description…"}
            change={next=>update(criteria ? "criteria":"brief",next)}/>
        {:catch}
          <textarea class="w-full resize-y rounded-md border border-edge text-prose" rows={5}
            aria-label={criteria ? "Acceptance criteria" : "Description"} value={text}
            oninput={e=>update(criteria ? "criteria":"brief",e.currentTarget.value)}></textarea>
        {/await}
      </div>
    </div>
  {/each}
</div>

<style>
  .edit-area { position:relative; border-radius:4px; overflow-wrap:anywhere; }
  .edit-area:hover { background:color-mix(in srgb,var(--color-sel) 28%,transparent); box-shadow:0 0 0 6px color-mix(in srgb,var(--color-sel) 28%,transparent); }
  .edit-area:focus-within { background:transparent; box-shadow:none; }
  .edit-area:focus-within::before { content:""; position:absolute; left:-12px; top:0; bottom:0; width:2px; border-radius:2px; background:var(--color-accent); }
  /* Leave the heading outside the hover fill. Keep the text aligned with
     the brief and reserve the same inset while editing and at rest. */
  .criteria .edit-area { margin:0 -10px -6px; padding:6px 10px; border-radius:8px; }
  .criteria .edit-area:hover { box-shadow:none; }
  .criteria .edit-area:focus-within::before { left:-2px; top:6px; bottom:6px; }
  [data-title] { caret-color:var(--color-accent); }
</style>
