<script lang="ts">
  import type { Snippet } from 'svelte';
  import { nav } from '$lib/nav.svelte';
  import { store, type ProjectInfo } from '$lib/store.svelte';
  import { makeScope } from '$lib/scope';
  import { displayName } from '$lib/slug';
  import { newSessionHere, projectSessionActions } from '$lib/projectActions';
  import MenuItem from './MenuItem.svelte';
  import SidebarMenu from './SidebarMenu.svelte';

  // A project row always targets the clicked project, independent of the Sessions filter.
  let { point, label, project, onclose, children }: {
    point: { x: number; y: number };
    label: string;
    project?: ProjectInfo;
    onclose: (focus?: boolean) => void;
    children: Snippet;
  } = $props();
  const names = $derived(project ? [project.name] : nav.scopeNames);
  const scope = $derived(makeScope(names, store.projects));
  const sessionShortcuts = [
    { id: 'pr', icon: '⑂', label: 'Pull requests…', unavailable: 'Configure a GitHub repository to open PRs' },
    { id: 'ticket', icon: '○', label: 'Start a ticket…', unavailable: 'Select a project to start a ticket' },
    { id: 'shell', icon: '$', label: 'Project shell', unavailable: 'A project folder is required' },
  ] as const;
  // Tickets belong to the selected project itself. PRs and shells can also
  // target a repository inside a selected stack.
  type Shortcut = typeof sessionShortcuts[number];
  let picking = $state<Shortcut | null>(null);
  const projects = $derived(store.projects.filter(p => !scope || scope({ project: p.name })).map(p => ({
    name: p.name, label: displayName(p), actions: projectSessionActions(p),
    selected: !names.length || names.includes(p.name),
    repository: p.kind !== 'stack',
  })));
  function targets(id: Shortcut['id']) {
    return projects.filter(p => (id === 'ticket' ? p.selected : p.repository) && p.actions[id].enabled);
  }

  function startSession() {
    const name = project?.name;
    onclose();
    if (name) nav.newSession(name);
    else newSessionHere();
  }

  function choose(run: () => void) {
    onclose();
    run();
  }
</script>

{#key picking}
  <SidebarMenu {point} {label} onclose={() => onclose(true)} onback={picking ? () => picking = null : undefined}>
    {#if picking}
      {@const id = picking.id}
      <MenuItem icon="‹" aria-label="Back to session options" onclick={() => picking = null}>{picking.label}</MenuItem>
      <div class="my-1 border-t border-edge"></div>
      {#each targets(id) as target (target.name)}
        <MenuItem icon="◆" title={target.label} onclick={() => choose(target.actions[id].run)}>{target.label}</MenuItem>
      {/each}
    {:else}
      {#if !project || project.path}
        <MenuItem icon="+" trailing={project ? '' : 'C'} onclick={startSession}>New session…</MenuItem>
      {/if}
      {#if projects.length}
        {#each sessionShortcuts as shortcut (shortcut.id)}
          {@const options = targets(shortcut.id)}
          {#if options.length || project?.kind !== 'stack'}
            {#if shortcut.id === 'shell'}<div class="my-1 border-t border-edge"></div>{/if}
            <MenuItem icon={shortcut.icon} disabled={!options.length} trailing={options.length > 1 ? '›' : ''}
              title={!options.length ? shortcut.unavailable : options.length === 1 ? options[0].label : undefined}
              onclick={() => options.length === 1 ? choose(options[0].actions[shortcut.id].run) : (picking = shortcut)}>{shortcut.label}</MenuItem>
          {/if}
        {/each}
      {/if}
      {@render children()}
    {/if}
  </SidebarMenu>
{/key}
