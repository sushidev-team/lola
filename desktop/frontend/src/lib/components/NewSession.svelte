<script lang="ts">
  import { pickHostPath } from "$lib/pickHostPath";
  // New session, prompt first. What the agent should do is the one thing only you know, so it is
  // the first thing asked and it is enough: a new branch derives from it.
  // The prompt becomes the story's first row.
  //
  // Run: Shell hides the prompt, because nothing would read it. A shell with no project is the
  // temporary form, and that one asks for a directory instead.
  import { tick, onMount, untrack } from "svelte";
  import { overlayClose } from "$lib/overlayClose";
  import { nav } from "$lib/nav.svelte";
  import { store } from "$lib/store.svelte";
  import { openSession } from "$lib/projectActions";
  import { agentName } from "$lib/ssh";
  import { branchFromPrompt, DEFAULT_BRANCH_PREFIX } from "$lib/sessionview";
  import type { GitWorktree } from "$lib/projectgit";
  import { ConfigService, ProjectGitService } from "@bindings/desktop";
  import Modal from "./Modal.svelte";
  import Button from "./Button.svelte";
  import Icon from "./Icon.svelte";
  import Select from "./Select.svelte";
  import Disclosure from "./Disclosure.svelte";

  const promptId = $props.id();
  let project = $state(nav.overlayProject);
  const target = untrack(() => nav.sessionLocation);
  const fixedCheckout = typeof target === "object" ? target.checkout : "";
  let location = $state(typeof target === "object" ? "checkout" : target);
  let useAgent = $state(nav.sessionAgent);
  let prompt = $state("");
  let promptEl = $state<HTMLTextAreaElement>();
  let name = $state("");
  let branch = $state("");
  let branchChoice = $state(":new");
  let existingBranch = $state("");
  let branchEdited = $state(false);
  let prefix = $state(DEFAULT_BRANCH_PREFIX);
  let base = $state("");
  let customBase = $state("");
  let branches = $state<string[]>([]);
  let branchesLoading = $state(false);
  let branchesUnavailable = $state(false);
  const CUSTOM_BASE = ":custom"; // ':' cannot occur in a Git branch name.
  let path = $state("");
  let worktrees = $state<GitWorktree[]>([]);
  let worktreePath = $state("");
  let worktreesLoading = $state(false);
  let worktreeError = $state("");
  const availableTrees = $derived(worktrees.filter(tree => store.canStartInWorktree(tree)));
  const checkoutPath = $derived(fixedCheckout || availableTrees.find(tree => tree.path === worktreePath)?.path);
  let agentKind = $state("");
  let busy = $state(false);
  let picking = $state(false);
  let error = $state("");

  const selected = $derived(store.projectByName(project));
  const projectPath = $derived(selected?.path || "");
  const temporary = $derived(location === "temporary");
  // A sandboxed agent only runs in a worktree of its own: the daemon refuses it the main checkout,
  // which is the person's working directory. A shell there runs no agent, so it stays offered.
  const mainBlocked = $derived(!!selected?.sandboxed && useAgent);
  const shellOnly = $derived(location === "checkout" && !!selected?.sandboxed);
  const runAgent = $derived(useAgent && !shellOnly);
  $effect(() => { if (mainBlocked && location === "main") location = "worktree"; });
  const asksPrompt = $derived(!temporary && runAgent);
  const agent = $derived(agentName(agentKind || selected?.agent));
  const createBranch = $derived(branchChoice === ":new");
  const chosenBranch = $derived(createBranch ? branch.trim() : branchChoice === ":existing" ? existingBranch.trim() : branchChoice);
  const canStart = $derived.by(() => {
    if (temporary) return true;
    if (!selected) return false;
    if (location === "checkout") return !!checkoutPath;
    return location !== "worktree" || (!!chosenBranch && (!createBranch || base !== CUSTOM_BASE || !!customBase.trim()));
  });
  // Said beside a disabled Start, so it never reads as broken.
  const missing = $derived.by(() => {
    if (canStart || busy) return "";
    if (!selected) return "Choose a project.";
    if (location === "checkout") return worktreesLoading ? "" : "Choose a worktree.";
    if (createBranch && !chosenBranch) return asksPrompt ? "Describe the task or name a branch." : "Name the new branch.";
    return createBranch ? "Enter the base branch." : "Enter the branch name.";
  });
  const caption = "grid min-w-0 gap-1.5 text-ink";
  const field = "w-full rounded border border-edge bg-canvas px-2 py-1.5 text-ink outline-none focus:border-accent";

  function close() { if (!busy && !picking) nav.closeOverlay(); }

  // A branch nobody typed follows the prompt. One somebody typed is theirs from then on.
  $effect(() => {
    const next = branchFromPrompt(asksPrompt ? prompt : "", prefix);
    if (!untrack(() => branchEdited)) branch = next;
  });

  // The project's own prefix, else the defaults'. An answer for a project someone has since moved
  // off is dropped, and a failed read leaves lola's own default, which is what the daemon falls
  // back to as well.
  $effect(() => {
    if (fixedCheckout) return;
    const p = project;
    prefix = DEFAULT_BRANCH_PREFIX;
    if (!p) return;
    void (async () => {
      try {
        const own = (await ConfigService.GetProject(p))?.branchPrefix;
        const found = own || (await ConfigService.GetSettings())?.branchPrefix;
        if (p === project && found) prefix = found;
      } catch {
        /* keep the default */
      }
    })();
  });

  // Reset choices when the project changes. Cleanup also drops a late answer
  // after switching away and back to the same project or closing the form.
  $effect(() => {
    if (fixedCheckout) return;
    const p = project;
    const checkout = projectPath;
    branchChoice = ":new"; existingBranch = "";
    base = ""; customBase = ""; branches = []; branchesUnavailable = false;
    branchesLoading = !!checkout;
    let current = true;
    if (p && checkout) {
      void ConfigService.InspectPath(checkout).then(info => {
        if (!current) return;
        branches = info.branches ?? [];
        branchesUnavailable = !branches.length;
      }).catch(() => {
        if (current) branchesUnavailable = true;
      }).finally(() => {
        if (current) branchesLoading = false;
      });
    }
    return () => { current = false; };
  });

  $effect(() => {
    const p = project;
    worktrees = []; worktreePath = ""; worktreeError = "";
    if (fixedCheckout || location !== "checkout" || !p) return;
    let current = true;
    worktreesLoading = true;
    void ProjectGitService.Snapshot(p, "", "", 1).then(snapshot => {
      if (current) worktrees = (snapshot.worktrees ?? []).filter(tree => tree.path !== snapshot.path);
    }).catch(err => {
      if (current) worktreeError = String(err);
    }).finally(() => {
      if (current) worktreesLoading = false;
    });
    return () => { current = false; };
  });

  function grow() {
    const el = promptEl;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight + 2, 8 * 22 + 40)}px`;
  }

  // ↩ starts, ⇧↩ and ⌥↩ are a newline, same as the composer. Composition is an IME's Enter.
  function promptKey(e: KeyboardEvent) {
    if (e.key !== "Enter" || e.shiftKey || e.altKey || e.isComposing) return;
    e.preventDefault();
    void create();
  }

  async function pickFolder() {
    if (busy || picking) return;
    picking = true; error = "";
    try {
      const chosen = await pickHostPath(path.trim());
      if (chosen) path = chosen;
    } catch (err) {
      error = String(err);
    } finally {
      picking = false;
    }
  }

  onMount(() => {
    overlayClose.register(close);
    return () => overlayClose.unregister(close);
  });

  async function create() {
    if (busy || picking || !canStart) return;
    busy = true; error = "";
    const text = asksPrompt ? prompt.trim() : "";
    const r = await store.openManual({
      project: temporary ? "" : project,
      name: name.trim(),
      location,
      branch: location === "worktree" ? chosenBranch : "",
      existing: location === "worktree" && !createBranch || undefined,
      base: location === "worktree" && createBranch ? (base === CUSTOM_BASE ? customBase : base).trim() || undefined : undefined,
      agent: !temporary && runAgent,
      agentKind: !temporary && runAgent ? agentKind || undefined : undefined,
      prompt: text || undefined,
      path: location === "checkout" ? checkoutPath : temporary ? path.trim() : undefined,
    });
    busy = false;
    if (!r) { error = store.flash?.text || "Could not start the session. Check the directory and try again."; return; }
    nav.closeOverlay(); await tick(); openSession(r.sessionId, temporary ? "" : project);
  }
</script>

<Modal title={temporary ? "New temporary session" : "New session"} titleHelp={temporary ? "A shell without project setup. It stays available when you leave the view or close the app." : ""} onClose={close} width="560px">
  <form id={`${promptId}-form`} class="grid gap-4" onsubmit={(e) => { e.preventDefault(); void create(); }}>
    {#if asksPrompt}
      <div class="grid gap-2">
        <label for={promptId} class="text-ink">What should {agent} do?</label>
        <div class="relative">
          <textarea id={promptId} data-initial-focus placeholder="Fix the rounding on split payments and add a test" aria-describedby={`${promptId}-hint`} bind:this={promptEl} bind:value={prompt} rows="4" class="{field} block resize-none px-3! pt-2.5! pb-8! text-prose caret-accent placeholder:text-placeholder focus:border-ink/35 focus-visible:outline-none!" disabled={busy} oninput={grow} onkeydown={promptKey}></textarea>
          <span id={`${promptId}-hint`} class="pointer-events-none absolute right-3 bottom-2 select-none text-xs font-normal tracking-normal text-faint">⇧↩ for a new line</span>
        </div>
      </div>
    {/if}

    <div class="grid gap-3 {temporary ? '' : 'min-[480px]:grid-cols-2'}">
      <label class={caption}>Project
        <Select bind:value={project} disabled={busy || !!fixedCheckout} onchange={() => { location = project ? (location === "temporary" ? "worktree" : location) : "temporary"; if (project && !nav.sessionAgent && location === "temporary") useAgent = true; }}>
          <option value="">No project, temporary shell</option>
          {#each store.projects.filter(p => p.path) as p (p.name)}<option value={p.name}>{store.displayNameFor(p.name)}</option>{/each}
        </Select>
      </label>
      {#if !temporary}
        <label class={caption}>Run
          <Select value={runAgent ? "agent" : "shell"} disabled={busy} onchange={(e) => useAgent = e.currentTarget.value === "agent"}>
            <option value="agent" disabled={shellOnly}>Coding agent</option><option value="shell">Shell</option>
          </Select>
        </label>
      {/if}
    </div>

    {#if temporary}
      <label class={caption}>Name
        <input data-initial-focus class={field} bind:value={name} maxlength="100" placeholder="Investigate checkout (optional)" disabled={busy} />
      </label>
      <div class={caption}>
        <label for="temporary-session-directory">Directory</label>
        <div class="flex items-center gap-2">
          <input id="temporary-session-directory" class={field} bind:value={path} placeholder="Optional, uses the default from Settings" disabled={busy || picking} />
          <Button variant="secondary" class="h-auto! self-stretch" onclick={pickFolder} disabled={busy} loading={picking} aria-label="Browse for session directory"><Icon name="folder" size={14} />Browse…</Button>
        </div>
      </div>
    {:else}
      <div class="grid gap-3 {location !== 'main' && !fixedCheckout ? 'min-[480px]:grid-cols-2' : ''}">
        {#if fixedCheckout}
          <div class={caption}>
            <span>Existing worktree</span>
            <span class="break-all font-mono text-ink">{fixedCheckout}</span>
          </div>
        {:else}
          <label class={caption}>Location
            <Select bind:value={location} disabled={busy}>
              <option value="worktree">New worktree</option><option value="checkout">Existing worktree</option><option value="main" disabled={mainBlocked}>Main checkout</option>
            </Select>
          </label>
        {/if}
        {#if location === "worktree"}
          <label class={caption}>Branch
            <Select bind:value={branchChoice} disabled={busy || branchesLoading}>
              <option value=":new">Create new branch…</option>
              {#each branches as b (b)}<option value={b}>{b}</option>{/each}
              <option value=":existing">Other existing branch…</option>
            </Select>
          </label>
        {:else if location === "checkout" && !fixedCheckout}
          <label class={caption}>Worktree
            <Select bind:value={worktreePath} disabled={busy || worktreesLoading || !availableTrees.length}>
              <option value="">{worktreesLoading ? "Loading worktrees…" : "Select a worktree…"}</option>
              {#each availableTrees as tree (tree.path)}
                <option value={tree.path} data-description={tree.path}>{tree.branch || "Detached HEAD"}</option>
              {/each}
            </Select>
          </label>
        {/if}
      </div>
      {#if location === "checkout" && !fixedCheckout}
        {#if worktreeError}
          <p class="text-sm text-bad" role="alert">Could not load worktrees. {worktreeError}</p>
        {:else if !worktreesLoading && !availableTrees.length}
          <p class="text-sm text-faint" role="status">No available linked worktrees for this project. Lola-managed worktrees open from their sessions.</p>
        {:else if checkoutPath}
          <p class="break-all font-mono text-sm text-faint">{checkoutPath}</p>
        {/if}
      {/if}
      {#if shellOnly}
        <p class="text-sm text-faint">This project runs coding agents in isolated worktrees. You can start a shell here.</p>
      {:else if mainBlocked}
        <p class="text-sm text-faint" data-main-blocked>Main checkout is unavailable: {store.displayNameFor(project)} runs its agents sandboxed, and a sandboxed agent needs a worktree of its own. A shell can still open there.</p>
      {/if}
      {#if location === "worktree"}
        {#if branchesLoading}<p class="text-sm text-faint" role="status">Loading branches…</p>{/if}
        {#if branchesUnavailable}<p class="text-sm text-faint" role="status">Could not list branches. Create a new branch or choose Other existing branch to enter a name.</p>{/if}
        {#if branchChoice === ":existing"}
          <label class={caption}>Existing branch<input class={field} bind:value={existingBranch} required placeholder="Branch name" disabled={busy} /></label>
        {/if}
        {#if createBranch}
          <label class={caption}>New branch<input class={field} bind:value={branch} oninput={() => (branchEdited = true)} required placeholder="fix/checkout" disabled={busy} /></label>
        {:else}
          <p class="text-sm text-faint">Works directly on this branch in a separate worktree. The branch is kept when the session is removed.</p>
        {/if}
      {:else if location === "main"}
        <div class="text-sm text-faint"><p class="break-all font-mono">{selected?.path}</p><p class="mt-1">Uses the current branch and shares files with other sessions in this checkout.</p></div>
      {/if}
      <Disclosure label="Options" class="-ml-2">
        <div class="grid gap-4 pt-3 pl-2">
          <div class="grid gap-3 {runAgent ? 'min-[480px]:grid-cols-2' : ''}">
            {#if runAgent}
              <label class={caption}>Agent
                <Select bind:value={agentKind} disabled={busy}>
                  <option value="">Project default ({agentName(selected?.agent)})</option>
                  <option value="claude">Claude</option><option value="codex">Codex</option><option value="opencode">OpenCode</option>
                </Select>
              </label>
            {/if}
            <label class={caption}>Name
              <input class={field} bind:value={name} maxlength="100" placeholder="Session name (optional)" disabled={busy} />
            </label>
          </div>
          {#if location === "worktree" && createBranch}
            <div class="grid gap-3">
              <label class={caption}>Base branch
                <Select bind:value={base} disabled={busy || branchesLoading}>
                  <option value="">{branchesLoading ? "Loading branches…" : selected?.defaultBranch ? `${selected.defaultBranch} (project default)` : "Project default"}</option>
                  {#each branches.filter(b => b !== selected?.defaultBranch) as b (b)}<option value={b}>{b}</option>{/each}
                  <option value={CUSTOM_BASE}>Other branch…</option>
                </Select>
              </label>
              {#if base === CUSTOM_BASE}
                <label class={caption}>Other base branch<input class={field} bind:value={customBase} required placeholder="Branch name" disabled={busy} /></label>
              {/if}
            </div>
          {/if}
        </div>
      </Disclosure>
    {/if}

    {#if error}<p class="text-sm text-bad" role="alert">{error}</p>{/if}
  </form>
  {#snippet footer()}
    <div class="dialog-actions">
      <Button class="cancel" onclick={close} disabled={busy || picking}>Cancel</Button>
      {#if missing}<span class="text-sm text-faint" data-start-hint>{missing}</span>{/if}
      <Button variant="primary" type="submit" form={`${promptId}-form`} loading={busy} disabled={busy || picking || !canStart}>Start <span aria-hidden="true">↩</span></Button>
    </div>
  {/snippet}
</Modal>
