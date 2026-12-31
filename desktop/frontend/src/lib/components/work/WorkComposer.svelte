<script lang="ts">
  import { tick, untrack } from "svelte";
  import { displayName } from "$lib/slug";
  import { store } from "$lib/store.svelte";
  import { work, managerAllows } from "$lib/work.svelte";
  import type { WorkManager } from "$lib/work";
  import Button from "../Button.svelte";
  import Icon from "../Icon.svelte";
  import MenuItem from "../MenuItem.svelte";
  import LolaSprite from "./LolaSprite.svelte";
  import { referenceAt, removeReference, type Reference, type ReferenceKind } from "./workReferences";

  let { manager, newest }: { manager: WorkManager; newest: () => void } = $props();
  const thread = untrack(() => work.key);
  const uid = $props.id();
  const draft = $derived(work.draft[thread]);
  const attachments = $derived(draft?.attachments ?? []);
  const repositories = $derived(store.projects.filter(p => p.kind !== "stack" && managerAllows(manager,p)));
  const available = $derived(repositories.filter(p => !attachments.some(a => a.project===p.name)));
  const peers = $derived(work.data.managers.filter(m => !m.paused && m.id !== manager.id));
  const recipient = $derived(peers.find(m => m.id === draft?.recipient));
  const canAttach = $derived(!draft?.recipient && attachments.length < 2 && available.length > 0);
  const canAsk = $derived(!work.ticketID && !draft?.recipient && !attachments.length && peers.length > 0);
  const projectNames = $derived(canAttach ? available.flatMap(p => [displayName(p), p.name]) : []);
  const managerNames = $derived(canAsk ? peers.map(m => m.name) : []);
  const revising = $derived(work.ticket?.state === "draft" && !work.children.length);
  const unavailable = $derived(attachments.some(a => !repositories.some(p => p.name===a.project)) || (draft?.recipient && !recipient));
  const stale = $derived(!!draft && (draft.rev !== manager.rev || draft.ticketRev !== work.ticket?.rev ||
    (!!draft.recipient && recipient?.rev !== draft.recipientRev)));
  const tooMany = $derived(attachments.find(a => a.files.trim().split("\n").length > 4));

  let field: HTMLTextAreaElement;
  let search = $state<HTMLInputElement>();
  let composer: HTMLDivElement;
  let editing = $state("");
  let picker = $state<{kind:ReferenceKind; query:string; span?:Reference}>();
  let active = $state(0);
  const blocked = $derived(!!picker || !!work.saving || !!work.ticketEdits[work.ticketID] || !!work.readError || manager.paused ||
    !draft?.text.trim() || stale || !!unavailable || !!tooMany);
  const projects = $derived(picker?.kind === "project");
  const searchLabel = $derived(projects ? "Search projects" : "Search managers");
  const results = $derived.by(() => {
    if (!picker) return [];
    const query = picker.query.toLowerCase().trim();
    const options = projects
      ? available.map(p => ({id:p.name, label:displayName(p), manager:undefined}))
      : peers.map(m => ({id:m.id, label:m.name, manager:m}));
    // An exact project ID or manager name wins over a substring match.
    const rank = (s:string) => s===query ? 0 : s.startsWith(query) ? 1 : s.includes(query) ? 2 : 3;
    return options.map(o => ({...o, rank:Math.min(rank(o.label.toLowerCase()), projects ? rank(o.id.toLowerCase()) : 3)}))
      .filter(o => o.rank < 3).sort((a,b) => a.rank-b.rank);
  });
  const selected = $derived(results[active] ? uid+"-option-"+active : undefined);
  const attachLabel = $derived(attachments.length ? "Compare with another project" : "Attach project context");

  function projectLabel(id:string) {
    const label = store.displayNameFor(id);
    return repositories.some(p => p.name!==id && displayName(p)===label) ? label+" ("+id+")" : label;
  }

  // Drafts belong to the conversation. Attaching before typing also pins the
  // revision, so changing a manager's access can't silently rebase a draft.
  function current() {
    work.draft[thread] ??= {text:"", rev:manager.rev, ticketRev:work.ticket?.rev};
    return work.draft[thread];
  }
  function setText(text: string) {
    if (!text && !draft?.recipient && !attachments.length) delete work.draft[thread];
    else current().text = text;
  }
  export function setPrompt(text: string) {
    picker = undefined;
    setText(text);
    field.focus();
  }
  function rebase() {
    draft.rev = manager.rev;
    draft.ticketRev = work.ticket?.rev;
    draft.recipientRev = recipient?.rev;
  }
  function remove(project?: string) {
    if (work.saving) return;
    if (project) {
      draft.attachments = attachments.filter(a => a.project !== project);
      if (editing === project) editing = "";
    } else {
      draft.recipient = draft.recipientRev = undefined;
    }
    setPrompt(draft.text);
  }

  // The toolbar opens its own search. A shortcut at the caret filters the
  // same list in place, keeping the rest of the message intact.
  async function toggle(kind: ReferenceKind) {
    if (picker?.kind === kind) return close();
    editing = "";
    picker = {kind,query:""};
    active = 0;
    await tick();
    search?.focus();
  }
  function close() {
    picker = undefined;
    field.focus();
  }
  function input() {
    const {value,selectionStart,selectionEnd} = field;
    setText(value);
    const span = !work.saving && selectionStart===selectionEnd && referenceAt(value,selectionStart,projectNames,managerNames);
    picker = span ? {kind:span.kind, query:span.query, span} : undefined;
    active = 0;
    if (span) editing = "";
  }
  async function choose(id: string) {
    if (!picker || work.saving || !results.some(r => r.id===id)) return;
    const {span,kind} = picker;
    const d = current();
    if (kind === "project") {
      if (!canAttach) return;
      d.attachments = [...attachments, {project:id, files:""}];
    } else {
      const peer = peers.find(m => m.id===id);
      if (!canAsk || !peer) return;
      d.recipient = id;
      d.recipientRev = peer.rev;
    }
    if (span) d.text = removeReference(d.text,span);
    picker = undefined;
    await tick();
    field?.focus();
    if (span) field?.setSelectionRange(span.from,span.from);
  }
  $effect(() => {
    if (!picker) return;
    const outside = (e:Event) => { if (!composer.contains(e.target as Node)) picker=undefined; };
    document.addEventListener("pointerdown",outside,true);
    document.addEventListener("focusin",outside,true);
    return () => {
      document.removeEventListener("pointerdown",outside,true);
      document.removeEventListener("focusin",outside,true);
    };
  });

  function onKey(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (picker) {
      if (e.key==="Escape") {
        e.preventDefault();
        e.stopPropagation();
        close();
      } else if (e.key==="ArrowDown" || e.key==="ArrowUp") {
        e.preventDefault();
        if (results.length) {
          active = (active + (e.key==="ArrowDown" ? 1 : -1) + results.length) % results.length;
          void tick().then(() => selected && document.getElementById(selected)?.scrollIntoView?.({block:"nearest"}));
        }
      } else if (e.key==="Tab" && !picker.span) {
        // Tabbing out of the toolbar search must never attach its first result.
        e.preventDefault();
        close();
      } else if ((e.key==="Enter" || e.key==="Tab") && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) {
        if (e.key==="Enter" || selected) e.preventDefault();
        if (selected && !e.repeat) void choose(results[active].id);
        else if (e.key==="Tab") picker=undefined;
      } else if (e.key==="Tab" || (picker.span && ["ArrowLeft","ArrowRight","Home","End"].includes(e.key))) {
        picker=undefined;
      }
      return;
    }
    if (e.key==="Enter" && !e.shiftKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      if (!e.repeat) void send("chat");
    }
  }

  async function send(op:"chat"|"plan"|"split"|"propose") {
    if (blocked || !draft) return;
    const sent = draft;
    const {text,rev,ticketRev} = sent;
    const [first,second] = attachments;
    if (sent.recipient && (!recipient || op!=="chat" || first || work.ticketID)) return;
    const ok = await work.change(sent.recipient
      ? {op:"handoff",managerId:manager.id,rev,recipient:sent.recipient,recipientRev:sent.recipientRev,text}
      : {op,managerId:manager.id,rev,text,ticketId:work.ticketID || undefined,ticketRev,
          contextProject:first?.project,files:first?.files.trim(),compareProject:second?.project,compareFiles:second?.files.trim()});
    if (!ok) return;
    // The user may already be typing a new message or reading another thread.
    if (work.draft[thread]===sent) {
      if (sent.text===text) delete work.draft[thread];
      else sent.attachments=undefined;
    }
    if (work.key!==thread) return;
    if (sent.recipient) {
      if (!work.draft[thread]) work.go("chat",sent.recipient);
      return;
    }
    editing = "";
    await tick();
    newest();
    field?.focus();
  }
</script>

<div bind:this={composer} class="@container rounded-xl border border-edge bg-panel p-2 focus-within:border-accent">
  {#if unavailable || stale}
    <div role="alert" class="flex flex-wrap items-center gap-2 px-2 text-sm text-orange">
      {#if unavailable}
        {draft.recipient ? "Remove the unavailable manager before sending." : "Remove projects outside this manager’s access before sending."}
      {:else}
        Review the updated ticket or manager settings before sending.
        <Button size="xs" disabled={!!work.saving} onclick={rebase}>Use current revision</Button>
      {/if}
    </div>
  {/if}
  {#if draft?.recipient}
    <div class="flex flex-wrap items-center gap-2 px-1 text-sm text-ink-2">
      <Button size="sm" variant="accent" class="max-w-full" disabled={!!work.saving} aria-label="Remove manager" onclick={() => remove()}>
        <span class="truncate">@{recipient?.name ?? "Unavailable"}</span><Icon name="x" size={13}/>
      </Button>
      Only this message will be shared. The reply opens in their conversation.
    </div>
  {:else if attachments.length}
    <div class="grid max-h-[34vh] gap-1.5 overflow-y-auto p-1">
      <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Attached project context">
        {#each attachments as a (a.project)}
          {@const label = projectLabel(a.project)}
          {@const count = a.files.trim() ? a.files.trim().split("\n").length : 0}
          <div class="flex min-w-0 max-w-full items-center rounded-md bg-accent-fill text-accent-ink">
            <Button class="min-w-0 shrink! enabled:hover:bg-sel" variant="bare" disabled={!!work.saving}
              title={"Edit paths for "+label+" ("+a.project+")"} aria-label={"Edit paths for "+label} aria-expanded={editing===a.project}
              onclick={() => {picker=undefined; editing = editing===a.project ? "" : a.project;}}>
              <span class="truncate">#{label}</span>
              <span class="text-sm">{count ? count+(count===1 ? " path" : " paths") : "Add paths"}</span>
              <Icon name={editing===a.project ? "chevron-up" : "chevron-down"} size={13}/>
            </Button>
            <Button variant="bare" icon size="xs" class="mr-0.5 enabled:hover:bg-sel" disabled={!!work.saving}
              aria-label={"Remove "+label} onclick={() => remove(a.project)}><Icon name="x" size={13}/></Button>
          </div>
        {/each}
      </div>
      {#each attachments as a (a.project)}
        {#if editing===a.project}
          <label class="grid min-w-0 gap-1 text-sm text-ink-2">
            <span class="truncate">Committed paths in {projectLabel(a.project)}</span>
            <textarea class="w-full resize-y rounded-md border border-edge bg-canvas text-base text-ink" rows="2"
              maxlength="1200" bind:value={a.files} disabled={!!work.saving} placeholder="README.md" aria-invalid={tooMany===a}></textarea>
          </label>
          <p class="text-sm text-ink-2">Up to four paths, one per line. Use . or a trailing slash for a directory listing.</p>
        {/if}
      {/each}
      {#if tooMany}
        <p class="text-sm text-orange [overflow-wrap:anywhere]" role="alert">Use up to four lines for {projectLabel(tooMany.project)}.</p>
      {/if}
      <p class="text-sm text-ink-2">This message shares approved lessons{editing || attachments.some(a=>a.files.trim()) ? " and up to 8 KB per file from the default branch" : ""} with the manager provider. Leave out secrets.</p>
    </div>
  {/if}

  <div class="relative">
    {#if picker}
      <div class="picker absolute bottom-full left-0 z-10 mb-1 grid max-h-[min(264px,40vh)] w-full max-w-[360px] grid-rows-[auto_minmax(0,1fr)] overflow-hidden rounded-lg bg-panel">
        <div class="flex min-h-9 items-center gap-2 border-b border-edge px-3 text-ink-2">
          {#if picker.span}
            <span class="flex-1 text-sm font-medium">{projects ? attachLabel : "Ask another manager"}</span>
            {#if selected}<span class="text-sm text-faint">Enter to select</span>{/if}
          {:else}
            <Icon name="search" size={14}/>
            <input bind:this={search} role="combobox" aria-label={searchLabel} placeholder={searchLabel} autocomplete="off"
              aria-expanded="true" aria-controls={uid+"-list"} aria-activedescendant={selected} aria-autocomplete="list"
              class="min-w-0 flex-1 bg-transparent py-2 text-ink outline-none!"
              bind:value={picker.query} oninput={() => active=0} onkeydown={onKey}/>
          {/if}
          <Button icon size="xs" class="-mr-1" aria-label="Close suggestions" onclick={close}><Icon name="x" size={14}/></Button>
        </div>
        <div role="listbox" aria-label={projects ? "Projects" : "Managers"} id={uid+"-list"} class="min-h-0 overflow-y-auto overscroll-contain p-1">
          {#each results as item,i (item.id)}
            <MenuItem role="option" tabindex={-1} aria-selected={i===active} id={uid+"-option-"+i}
              iconName={item.manager ? undefined : "folder"} data-active={i===active}
              onpointermove={() => active=i} onmousedown={e => e.preventDefault()} onclick={() => choose(item.id)}>
              <span class="flex min-w-0 items-center gap-2">
                {#if item.manager}
                  <LolaSprite name={item.label} instructions={item.manager.instructions} avatar={item.manager.avatar} source={item.manager} size={26}/>
                  <span class="truncate">@{item.label}</span>
                {:else}
                  <span class="truncate">{item.label}</span>
                  {#if item.id!==item.label}<span class="ml-auto min-w-0 truncate text-sm text-faint">{item.id}</span>{/if}
                {/if}
              </span>
            </MenuItem>
          {:else}
            <p class="px-2 py-2 text-ink-2" role="status">{projects ? "No matching projects" : "No matching active managers"}{picker.span ? ". Press Esc to keep the text." : ""}</p>
          {/each}
        </div>
      </div>
    {/if}

    <textarea bind:this={field} value={draft?.text ?? ""} oninput={input} onkeydown={onKey} onpointerdown={() => picker=undefined}
      aria-label="Message {manager.name}" placeholder="Message {manager.name}{work.ticketID ? ' about ' + work.ticketID : ''}…"
      aria-autocomplete="list" aria-controls={picker?.span ? uid+"-list" : undefined} aria-activedescendant={picker?.span ? selected : undefined}
      rows="2" maxlength="8000" class="block max-h-40 min-h-12 w-full resize-y border-0 bg-transparent px-2 py-1 text-prose text-ink outline-none!"></textarea>
    <div class="flex min-w-0 flex-wrap items-center gap-1">
      {#if canAttach}
        <Button size="sm" title={attachLabel+" (#)"} aria-label={attachLabel} aria-haspopup="listbox" aria-expanded={picker?.kind==="project"}
          selected={picker?.kind==="project"} disabled={!!work.saving} onclick={() => toggle("project")}>
          <span class="text-prose font-medium">#</span><span class="@max-[420px]:hidden">{attachments.length ? "Compare" : "Project"}</span>
        </Button>
      {/if}
      {#if canAsk}
        <Button size="sm" title="Ask another manager (@)" aria-label="Ask another manager" aria-haspopup="listbox" aria-expanded={picker?.kind==="manager"}
          selected={picker?.kind==="manager"} disabled={!!work.saving} onclick={() => toggle("manager")}>
          <span class="text-prose font-medium">@</span><span class="@max-[420px]:hidden">Manager</span>
        </Button>
      {/if}
      <span class="min-w-0 flex-1 truncate px-1 text-sm text-faint @max-[540px]:hidden">{manager.agent || "Default agent"}{work.ticketID ? " · " + work.ticketID : ""}</span>
      <div class="ml-auto flex min-w-0 flex-wrap justify-end gap-1">
        {#if !draft?.recipient}
          {#if !work.ticket}
            <Button size="sm" variant="secondary" title="Offer tasks in Needs you for review before creating tickets" loading={work.saving==="propose"} disabled={blocked} onclick={() => send("propose")}>Propose</Button>
          {/if}
          {#if revising && work.ticket && !work.ticket.parent && work.ticket.projects.length && !work.ticket.sessions.length}
            <Button size="sm" variant="secondary" title="Ask for dependent subtasks without starting workers" disabled={blocked} onclick={() => send("split")}>Split into tasks</Button>
          {/if}
          <Button variant="secondary" size="sm" title={revising ? "Update this ticket without launching workers" : "Request a draft plan without launching workers"} loading={work.saving==="plan"} disabled={blocked} onclick={() => send("plan")}><Icon name="list-checks" size={14} />{revising ? "Revise ticket" : "Plan"}</Button>
        {/if}
        <Button variant="primary" size="sm" class="max-w-full" loading={work.saving==="chat" || work.saving==="handoff"} disabled={blocked} onclick={() => send("chat")}><Icon name="send" size={14} /><span class="truncate">{recipient ? "Ask " + recipient.name : manager.busy ? "Queue" : "Send"}</span></Button>
      </div>
    </div>
  </div>
</div>

<style>
  .picker { box-shadow:0 6px 24px #0004, 0 0 0 1px var(--color-edge); }
  .picker :global([data-active="true"]) { background:var(--color-sel); }
</style>
