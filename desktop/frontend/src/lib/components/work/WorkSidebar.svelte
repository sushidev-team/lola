<script lang="ts">
  import { work, scopeOf, phase } from "$lib/work.svelte";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";

  let { phone = false, close = () => {} }: { phone?: boolean; close?: () => void } = $props();
  const recent = $derived(work.roots.filter(t => !["done","cancelled"].includes(t.state)).slice(0,8));
</script>

<nav class="min-h-0 overflow-y-auto p-3" aria-label="Work">
  <Button block selected={work.page === "inbox"} onclick={() => { work.go("inbox"); close(); }}>
    <Icon name="inbox" />Needs you
    {#if work.count}<span class="num ml-auto text-orange">{work.count}</span>{/if}
  </Button>
  <Button block selected={work.page === "tickets"} onclick={() => { work.go("tickets"); close(); }}>
    <Icon name="list" />Tickets<span class="num ml-auto text-faint">{work.data.tickets.length}</span>
  </Button>
  <div class="mt-5 flex items-center justify-between pl-2">
    <h2 class="label text-faint">Managers</h2>
    {#if !phone}
      <Button icon title="New manager" aria-label="New manager" onclick={() => work.go("settings")}><Icon name="plus" /></Button>
    {/if}
  </div>
  {#each work.data.managers as m (m.id)}
    <Button block class="h-auto! min-w-0 gap-2! py-2! text-left text-ink! {work.manager?.id === m.id && work.page === 'chat' ? 'bg-sel' : ''}"
      onclick={() => { work.go("chat", m.id); close(); }}>
      <span class="grid size-7 shrink-0 place-items-center rounded-lg bg-magenta/10 text-magenta">
        <Icon name={m.paused ? "pause" : m.all ? "eye" : m.projects.length > 1 ? "layers" : "code"} />
      </span>
      <span class="min-w-0">
        <span class="block truncate font-medium">{m.name}</span>
        <span class="block truncate text-sm text-faint">{m.paused ? "Paused · " : ""}{scopeOf(m)}</span>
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
