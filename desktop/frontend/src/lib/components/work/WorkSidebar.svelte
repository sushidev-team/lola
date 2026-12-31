<script lang="ts">
  import { work, scopeOf, phase } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import TicketStatus from "./TicketStatus.svelte";
  import LolaSprite from "./LolaSprite.svelte";
  import Icon from "../Icon.svelte";

  let { phone = false, close = () => {} }: { phone?: boolean; close?: () => void } = $props();
  const recent = $derived(work.roots.filter(t => !["done","cancelled"].includes(t.state)).slice(0,8));
  const activeManager = $derived(work.page === "settings" && !work.automation ? work.managerID
    : work.page === "chat" || work.page === "overview" ? work.manager?.id : undefined);
  const managerRow = "group h-auto! min-w-0 gap-2! py-2! text-left text-ink! aria-pressed:text-accent-ink!";
  const managerScope = "block truncate text-sm font-normal text-ink-2 group-aria-pressed:text-ink";
</script>

<nav class="min-h-0 overflow-y-auto p-3" aria-label="Work">
  {#if !phone}
    <Button block size="md" variant="primary" class="mb-3 justify-center!" disabled={!work.loaded} onclick={() => { work.leave(()=>work.newTicket()); close(); }}><Icon name="plus"/>New ticket</Button>
  {/if}
  <Button block selected={work.page === "inbox"} onclick={() => { work.visit("inbox"); close(); }}>
    <Icon name="inbox" />Needs you
    {#if work.count}<span class="num ml-auto text-orange">{work.count}</span>{/if}
  </Button>
  <Button block selected={work.page === "tickets"} onclick={() => { work.visit("tickets"); close(); }}>
    <Icon name="list" />Tickets
    {#if work.data.tickets.length}<span class="num ml-auto text-faint">{work.data.tickets.length}</span>{/if}
  </Button>
  {#if !phone}
    <Button block selected={work.page === "automations" || (work.page==="settings" && !!work.automation)} onclick={() => { work.visit("automations"); close(); }}><Icon name="clock"/>Automations</Button>
  {/if}
  <div class="mt-5 flex items-center justify-between pl-2">
    <h2 class="label text-faint">Managers</h2>
    {#if !phone}
      <Button icon title="New manager" aria-label="New manager" onclick={() => { work.visit("settings"); close(); }}><Icon name="plus" /></Button>
    {/if}
  </div>
  <div class="grid grid-cols-1 gap-1">
    {#if !phone && !work.data.managers.some(m => m.id === "lola")}
      {@const look = work.previewOutfit?.id === "lola" ? work.previewOutfit : undefined}
      <Button block class={managerRow} selected={activeManager === "lola"} onclick={() => { work.visit("settings","lola"); close(); }}>
        <LolaSprite name={look?.name ?? "Lola"} variant={look?.variant} instructions={look?.instructions} avatar={look?.avatar ?? 1} size={44} preview="work"/>
        <span class="min-w-0"><span class="block truncate font-medium">Lola</span><span class={managerScope}>Set up workspace manager</span></span>
      </Button>
    {/if}
    {#each work.data.managers as m (m.id)}
      {@const look = work.previewOutfit?.id === m.id ? work.previewOutfit : m}
      <Button block class={managerRow} selected={activeManager === m.id} onclick={() => { work.visit("chat", m.id); close(); }}>
        <LolaSprite name={look.name} variant={work.previewOutfit?.id===m.id ? work.previewOutfit.variant : m.avatarVariant} instructions={look.instructions} avatar={look.avatar} manager={m} size={44} preview={phone ? false : "work"}/>
        <span class="min-w-0">
          <span class="block truncate font-medium">{m.name}</span>
          <span class={managerScope}>{m.paused ? "Paused · " : ""}{m.id === "lola" ? "Workspace · " : ""}{scopeOf(m)}</span>
        </span>
        {#if work.proposals.some(p => p.manager === m.id) || work.questions.some(e => e.manager === m.id) || work.needs.some(t => t.manager === m.id)}
          <Icon name="circle-alert" class="ml-auto text-orange" />
        {:else if m.busy}
          <Icon name="loader-circle" class="ml-auto animate-loading-ring text-accent-ink" />
        {/if}
      </Button>
    {/each}
  </div>
  {#if recent.length}
    <h2 class="label mt-5 mb-1 px-2 text-faint">Current work</h2>
    {#each recent as t (t.id)}
      <Button block class="h-auto! min-w-0 py-2! text-left text-ink! {work.ticketID === t.id ? 'bg-sel' : ''}" onclick={() => { work.visit("ticket", t.manager, t.id); close(); }}>
        <TicketStatus state={t.state} iconOnly/>
        <span class="min-w-0"><span class="block truncate">{t.title}</span><span class="block truncate text-sm text-faint">{t.id} · {phase(t.state)}</span></span>
      </Button>
    {/each}
  {/if}
</nav>
