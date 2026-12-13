<script lang="ts">
  import { onMount } from "svelte";
  import { ConfigService, ProjectGitService } from "@bindings/desktop";
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import { openSession } from "$lib/projectActions";
  import { overlayClose } from "$lib/overlayClose";
  import { preview } from "$lib/preview.svelte";
  import { branchRemote } from "$lib/gitrefdisplay";
  import Button from "./Button.svelte";
  import Modal from "./Modal.svelte";
  import Select from "./Select.svelte";

  let { project }: { project: string } = $props();
  let config = $state<Awaited<ReturnType<typeof ConfigService.GetProject>>>();
  let git = $state<Awaited<ReturnType<typeof ProjectGitService.Snapshot>>>();
  let branch = $state(""); // Empty selects the project's main checkout, whatever its current branch.
  let error = $state("");
  let branchError = $state("");
  let starting = $state(false);
  let waiting = $state("");

  const branches = $derived.by(() => {
    const names = new Set<string>();
    for (const ref of git?.refs ?? []) {
      const remote = branchRemote(ref, git?.remotes ?? []);
      const name = remote ? ref.name.slice(remote.name.length + 1) : ref.name;
      if (name !== git?.branch && name !== "HEAD" && (!ref.remote || remote)) names.add(name);
    }
    return [...names].sort();
  });
  const worktree = $derived(branch ? git?.worktrees?.find(tree => tree.branch === branch) : undefined);
  const path = $derived(branch ? worktree?.path : git?.path || config?.path);
  const sessions = $derived(store.sessions.filter(s => s.project === project && !s.agentTabParent && !s.goalId && s.devCommands?.length));
  const matches = $derived(sessions.filter(s => path && s.worktree === path));
  const owner = $derived(matches.find(s => s.devActive) ?? matches[0]);
  const unavailable = $derived(!!worktree && (worktree.prunable || (!owner && (worktree.blocked || worktree.locked))));
  const previous = $derived(!config?.portRange && !owner?.devActive && sessions.find(s => s.devActive && s.id !== owner?.id));

  function close() {
    if (!starting) nav.closeOverlay();
  }

  onMount(() => {
    overlayClose.register(close);
    void ConfigService.GetProject(project).then(value => { config = value; }).catch(err => { error = String(err); });
    void ProjectGitService.Snapshot(project, "", "", 1).then(value => { git = value; }).catch(err => { branchError = String(err); });
    return () => overlayClose.unregister(close);
  });

  async function start() {
    if (starting || waiting || !config?.devCommands?.length || unavailable) return;
    starting = true;
    error = "";
    try {
      const session = owner;
      let id = session?.id;
      if (!id) {
        const target = !branch ? { location: "main", branch: "" }
          : worktree ? { location: "checkout", path: worktree.path, branch: "" }
          : { location: "worktree", branch, existing: true };
        const result = await store.openManual({ project, ...target, agent: false });
        if (!result?.sessionId) {
          error = store.flash?.text || "Could not open the checkout.";
          return;
        }
        id = result.sessionId;
      }
      openSession(id, project);
      if (!session?.devActive && !(await store.dev(id, true))?.active) {
        nav.closeOverlay(); // The session stays open with the daemon's error and a retry in Dev.
        return;
      }
      waiting = id;
    } finally {
      starting = false;
    }
  }

  // The daemon ranks discovered addresses and pushes them into the existing session store.
  $effect(() => {
    if (!waiting) return;
    const session = store.sessions.find(s => s.id === waiting);
    const url = session?.devActive && session.devUrls?.[0];
    if (!url) return;
    if (!preview.resume(waiting)) preview.open(waiting, url);
    waiting = "";
    nav.closeOverlay();
  });

  $effect(() => {
    if (!waiting) return;
    const timer = setTimeout(() => {
      store.setFlash("No preview address appeared. Check the session’s dev tab for server output.", "warn");
      nav.closeOverlay();
    }, 90_000);
    return () => clearTimeout(timer);
  });
</script>

<Modal title={`Dev preview · ${store.displayNameFor(project)}`} onClose={close} width="440px">
  {#if waiting}
    <p class="text-sm text-faint" role="status">Waiting for the dev server to report its address…</p>
    <div class="dialog-actions mt-4"><Button onclick={close}>View session</Button></div>
  {:else if config && !config.devCommands?.length}
    <p class="text-sm text-faint">Add a dev command to start this project’s server.</p>
    <div class="dialog-actions mt-4">
      <Button onclick={close}>Cancel</Button>
      <Button variant="primary" onclick={() => nav.openOverlay("project", project, "worktree")}>Configure dev commands</Button>
    </div>
  {:else}
    <form class="grid gap-3" onsubmit={e => { e.preventDefault(); void start(); }}>
      <label class="grid gap-1.5 text-sm">Location
        <Select bind:value={branch} disabled={starting}>
          <option value="">{git?.branch ? `Main checkout · ${git.branch}` : "Main checkout"}</option>
          <optgroup label="Branches">
            {#each branches as name (name)}<option value={name}>{name}</option>{/each}
          </optgroup>
        </Select>
      </label>
      {#if !git && !branchError}<p class="text-sm text-faint" role="status">Loading branches…</p>{/if}
      {#if branchError}<p class="text-sm text-faint">Could not list branches. {branchError}</p>{/if}
      {#if unavailable}<p class="text-sm text-faint">This worktree is unavailable.</p>
      {:else if path}<p class="break-all font-mono text-sm text-faint">{path}</p>
      {:else if branch}<p class="text-sm text-faint">Opens this branch in a new worktree.</p>{/if}
      {#if previous}<p class="text-sm text-faint">Starting here stops the dev server in {previous.branch || previous.title || previous.id}.</p>{/if}
      {#if error}<p class="text-sm text-bad" role="alert">{error}</p>{/if}
      <div class="dialog-actions">
        <Button onclick={close} disabled={starting}>Cancel</Button>
        <Button variant="primary" type="submit" loading={starting} disabled={starting || !config || unavailable || !!(owner && store.devPending[owner.id])}>
          {owner?.devActive ? "Open preview" : "Start and preview"}
        </Button>
      </div>
    </form>
  {/if}
</Modal>
