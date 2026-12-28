<script lang="ts">
  import { work, scopeOf, phase } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import LolaSprite from "./LolaSprite.svelte";
  import Icon from "../Icon.svelte";

  let { phone = false, close = () => {} }: { phone?: boolean; close?: () => void } = $props();
  const recent = $derived(work.roots.filter(t => !["done","cancelled"].includes(t.state)).slice(0,8));
</script>

<nav class="min-h-0 overflow-y-auto p-3" aria-label="Work">
  {#if !phone}
    <Button block size="md" variant="primary" class="mb-3 justify-center!" disabled={!work.loaded} onclick={() => { work.newTicket(); close(); }}><Icon name="plus"/>New ticket</Button>
  {/if}
  <Button block selected={work.page === "inbox"} onclick={() => { work.go("inbox"); close(); }}>
    <Icon name="inbox" />Needs you
    {#if work.count}<span class="num ml-auto text-orange">{work.count}</span>{/if}
  </Button>
  <Button block selected={work.page === "tickets"} onclick={() => { work.go("tickets"); close(); }}>
    <Icon name="list" />Tickets
    {#if work.data.tickets.length}<span class="num ml-auto text-faint">{work.data.tickets.length}</span>{/if}
  </Button>
  {#if !phone}
    <Button block selected={work.page === "automations"} onclick={() => { work.go("automations"); close(); }}><Icon name="clock"/>Automations</Button>
  {/if}
  <div class="mt-5 flex items-center justify-between pl-2">
    <h2 class="label text-faint">Managers</h2>
    {#if !phone}
      <Button icon title="New manager" aria-label="New manager" onclick={() => { work.go("settings"); close(); }}><Icon name="plus" /></Button>
    {/if}
  </div>
  {#if !phone && !work.data.managers.some(m => m.id === "lola")}
    <Button block class="h-auto! gap-2! py-2! text-left {work.page === 'settings' && work.managerID === 'lola' ? 'bg-sel' : ''}" onclick={() => { work.go("settings","lola"); close(); }}>
      <LolaSprite name={work.previewOutfit?.id==="lola" ? work.previewOutfit.name : "Lola"} variant={work.previewOutfit?.id==="lola" ? work.previewOutfit.variant : ""} avatar={work.previewOutfit?.id === "lola" ? work.previewOutfit.avatar : 1} size={44} preview/>
      <span><span class="block font-medium">Lola</span><span class="block text-sm text-faint">Set up workspace manager</span></span>
    </Button>
  {/if}
  {#each work.data.managers as m (m.id)}
    {@const look = work.previewOutfit?.id === m.id ? work.previewOutfit : m}
    <Button block class="h-auto! min-w-0 gap-2! py-2! text-left text-ink! {work.manager?.id === m.id && (work.page === 'chat' || work.page === 'overview') ? 'bg-sel' : ''}"
      onclick={() => { work.go("chat", m.id); close(); }}>
      <LolaSprite name={look.name} variant={work.previewOutfit?.id===m.id ? work.previewOutfit.variant : m.avatarVariant} instructions={look.instructions} avatar={look.avatar} manager={m} size={44}/>
      <span class="min-w-0">
        <span class="block truncate font-medium">{m.name}</span>
        <span class="block truncate text-sm text-faint">{m.paused ? "Paused · " : ""}{m.id === "lola" ? "Workspace · " : ""}{scopeOf(m)}</span>
      </span>
      {#if work.questions.some(e => e.manager === m.id) || work.needs.some(t => t.manager === m.id)}
        <Icon name="circle-alert" class="ml-auto text-orange" />
      {:else if m.busy}
        <Icon name="loader-circle" class="ml-auto animate-loading-ring text-accent-ink" />
      {/if}
    </Button>
  {/each}
  {#if recent.length}
    <h2 class="label mt-5 mb-1 px-2 text-faint">Current work</h2>
    {#each recent as t (t.id)}
      <Button block class="h-auto! min-w-0 py-2! text-left text-ink! {work.ticketID === t.id ? 'bg-sel' : ''}" onclick={() => { work.open(t); close(); }}>
        <Icon name="layers" class="text-faint" />
        <span class="min-w-0"><span class="block truncate">{t.title}</span><span class="block truncate text-sm text-faint">{t.id} · {phase(t.state)}</span></span>
      </Button>
    {/each}
  {/if}
</nav>
