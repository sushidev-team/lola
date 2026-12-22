<script lang="ts">
  import { store, type SessionInfo } from "$lib/store.svelte";
  import { devToggleTitle } from "$lib/devtoggle";
  import { devUrlGroups, devUrlLabel } from "$lib/devurl";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import { preview } from "$lib/preview.svelte";
  import { nav } from "$lib/nav.svelte";
  import { devTabIndex, terms } from "$lib/terms.svelte";
  let { session }: { session: SessionInfo } = $props();
  const DOWN = 'The daemon is down. Start it to do this.';
  function showOutput(tab: string) {
    preview.visible = false;
    if (nav.overlay === "pr-review") nav.closeOverlay();
    nav.openSession(session.id);
    terms.select(session.id, tab);
  }
  // The agent's request is dismissed per view; applying the setup removes it daemon-side.
  let dismissed = $state("");
  const ask = $derived(session.portSetupAsk && session.portSetupAsk !== dismissed ? session.portSetupAsk : "");
  const startAsk = $derived(!session.devActive ? (session.devStartAsk ?? "") : "");
  const groups = $derived.by(() => {
    const apps = session.apps ?? [];
    const rows = devUrlGroups(session.devActive ? session.devUrls ?? [] : [], apps, true)
      .map(group => ({ ...group, tabs: [] as string[] }));
    for (const tab of terms.shellsFor(session.id)) {
      const index = devTabIndex(session.id, tab);
      if (!index) continue;
      const command = session.devCommands?.[index - 1];
      const owner = apps.find(app => command?.startsWith(app.name + ": "));
      rows.find(row => row.name === (owner?.name ?? ""))?.tabs.push(tab);
    }
    return rows.filter(row => row.urls.length || row.tabs.length);
  });
</script>

{#if session.devCommands?.length}
  <section data-side-dev aria-label="Dev">
    <div class="flex items-center justify-between gap-2">
      <h3 class="cv-overview-heading">Dev</h3>
      <div class="flex flex-wrap justify-end gap-1">
        {#if session.devActive && preview.hasTabs(session.id)}
          <Button size="xs" variant="secondary" onclick={() => preview.resume(session.id)}>Open preview</Button>
        {/if}
        <Button size="xs" loading={store.devPending[session.id]} disabled={!store.alive} title={store.alive ? devToggleTitle(session) : DOWN} onclick={() => store.dev(session.id, !session.devActive)}>
          {#if !store.devPending[session.id]}<Icon name={session.devActive ? 'square' : 'play'} size={session.devActive ? 10 : 14} class={session.devActive ? 'fill-current' : ''} />{/if}
          {session.devActive ? 'Stop dev' : 'Start dev'}
        </Button>
      </div>
    </div>
    {#if startAsk}
      <div class="mt-2 grid gap-1.5 border-l-2 border-orange pl-3" role="status" data-dev-start-ask>
        <p class="text-sm text-ink">The agent asks you to start the dev server</p>
        <p class="text-sm wrap-anywhere text-faint">{startAsk}</p>
        <div class="flex gap-1">
          <Button size="xs" loading={store.devPending[session.id]} disabled={!store.alive} title={store.alive ? undefined : DOWN} onclick={() => store.dev(session.id, true)}>Start dev</Button>
        </div>
      </div>
    {/if}
    {#if ask}
      <div class="mt-2 grid gap-1.5 border-l-2 border-orange pl-3" role="status" data-port-ask>
        <p class="text-sm text-ink">The agent asks for dynamic ports</p>
        <p class="text-sm wrap-anywhere text-faint">{ask}</p>
        <div class="flex gap-1">
          <Button size="xs" variant="secondary" onclick={() => { preview.visible = false; nav.openOverlay("project", session.project, "worktree"); }}>Review port setup</Button>
          <Button size="xs" onclick={() => (dismissed = ask)}>Dismiss</Button>
        </div>
      </div>
    {/if}
    {#each groups as group (group.name)}
      <div class="mt-1 flex min-w-0 flex-wrap items-center gap-x-2">
        {#if group.label && (group.name || group.urls.length)}
          <h4 class="max-w-full py-1 text-sm font-medium leading-4 wrap-anywhere text-ink">{group.label}</h4>
        {/if}
        <ul class="flex min-w-0 flex-[1_1_9rem] flex-wrap items-center gap-x-2" aria-label={group.name || group.urls.length ? group.label || undefined : "Dev terminals"}>
          {#each group.urls as url (url)}
            <li class="min-w-0 max-w-full"><Button size="xs" variant="bare" class="max-w-full px-0! font-mono! text-info! enabled:hover:underline" title="Preview {url}" onclick={() => preview.open(session.id, url)}><span class="min-w-0 truncate">{devUrlLabel(url)}</span></Button></li>
          {/each}
          {#each group.tabs as tab (tab)}
            {@const label = `View output for ${terms.labelFor(session.id, tab)}`}
            <li><Button size="xs" icon title={label} aria-label={label} onclick={() => showOutput(tab)}><Icon name="terminal" size={13} /></Button></li>
          {/each}
        </ul>
      </div>
    {/each}
  </section>
{/if}

<style>
  [data-side-dev] {
    margin-top: 12px;
  }
</style>
