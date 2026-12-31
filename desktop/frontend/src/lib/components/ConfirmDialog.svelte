<script lang="ts">
  // Renders whatever destructive action is currently pending confirmation. Shown
  // whenever confirm.request is set — killing a session, stopping the daemon,
  // anything else that can't be undone. Escape/Enter are handled in App.svelte's
  // key handler; this component owns the buttons and copy.
  //
  // The confirming button is NOT autofocused: Modal focuses the
  // dialog box, so a stray Enter does nothing.
  import { confirm } from "$lib/confirm.svelte";
  import Modal from "./Modal.svelte";
  import Button from "./Button.svelte";
  import Checkbox from "./Checkbox.svelte";
  import Icon from "./Icon.svelte";

  const req = $derived(confirm.request);
  const descriptionId = $props.id();
  const danger = $derived((req?.confirmVariant ?? "danger-solid") === "danger-solid");
  // One sentence per row; the irreversible one is set apart so it is the last thing read.
  const notes = $derived((req?.detail ? req.detail.split(/(?<=[.!?])\s+/) : []).map(text => text.trim()).filter(Boolean));
  const irreversible = (text: string) => /cannot be undone|permanent/i.test(text);
  // Paths and refs keep the code face; a session or project name is prose.
  const code = (text: string) => /^(?:~?\/|\S*[/_]\S*$)/.test(text);
  function pathParts(path: string) {
    const slash = path.lastIndexOf("/");
    const directory = path.slice(0, slash + 1);
    const name = Array.from(path.slice(slash + 1));
    const split = Math.ceil(name.length / 2);
    return { directory, start: name.slice(0, split).join(""), end: name.slice(split).join("") };
  }
  // `data-confirm*` are styling hooks for the phone shell, which restyles this as an action sheet
  // (mobile/src/app.css); the desktop's markup and classes are unchanged.
</script>

{#if req}
  <Modal title={req.title} onClose={() => confirm.cancel()} width={req.review?.width ?? (req.choices?.required ? "540px" : "480px")} headerContent={req.review?.header} describedBy={descriptionId}>
    <div id={descriptionId} class="confirmation-copy" data-confirm>
      {#each req.fileGroups ?? [] as group, groupIndex (groupIndex)}
        <section class="confirmation-section">
          {#if group.text}<p class="copy confirmation-lead">{group.text}</p>{/if}
          <ul class="confirmation-files" aria-label={group.text ?? "Affected files"}>
            {#each group.files as path (path)}
              {@const parts = pathParts(path)}
              <li class="confirmation-file" title={path}>
                <Icon name="file-text" size={13} />
                <span class="confirmation-path">
                  {#if parts.directory}<span class="path-directory">{parts.directory}</span>{/if}<strong class="path-name"><span class="name-start">{parts.start}</span><span class="name-end"><span>{parts.end}</span></span></strong>
                </span>
                {#if group.tag}<span class="confirmation-tag">{group.tag}</span>{/if}
                {#if group.stats?.[path]}
                  {@const stat = group.stats[path]}
                  <span class="confirmation-stat" title={`${stat.add} added, ${stat.del} removed lines`}><span class="add">+{stat.add}</span><span class="del">−{stat.del}</span></span>
                {/if}
              </li>
            {/each}
          </ul>
        </section>
      {/each}
      {#if req.subject}<p class="selectable confirmation-subject" class:code={code(req.subject)}>{req.subject}</p>{/if}
      {#if req.body}<p class="copy confirmation-body">{req.body}</p>{/if}
      {@render req.review?.content()}
      {#if req.lost || req.kept}
        <dl class="confirmation-outcome">
          {#if req.lost}<div><dt>Lost</dt><dd>{req.lost}</dd></div>{/if}
          {#if req.kept}<div><dt>Kept</dt><dd>{req.kept}</dd></div>{/if}
        </dl>
      {/if}
      {#if notes.length}
        <ul class="confirmation-notes">
          {#each notes as note}
            {#if irreversible(note)}<li class="confirmation-note warn"><Icon name="triangle-alert" size={14} /><span>{note}</span></li>
            {:else}<li class="confirmation-note"><span>{note}</span></li>{/if}
          {/each}
        </ul>
      {/if}
    </div>
    {#if req.choices?.items.length}
      <ul class="mt-3 overflow-auto rounded-lg border border-edge {req.choices.required ? 'max-h-[45vh]' : 'max-h-56'}" aria-label={req.choices.label}>
        {#each req.choices.items as item (item.id)}
          <li class="border-b border-edge last:border-b-0">
            <label class="flex cursor-pointer items-center gap-2 px-2 py-1.5 text-ink">
              <Checkbox bind:checked={item.checked} aria-label={`${req.choices.label}: ${item.label}`} />
              {#if item.description}
                <span class="grid min-w-0 gap-1 py-1 [overflow-wrap:anywhere]">
                  <span>{item.label}</span>
                  <span class="text-sm text-ink-2">{item.description}</span>
                </span>
              {:else}
                <span class={req.choices.required ? "min-w-0 py-0.5 [overflow-wrap:anywhere]" : "min-w-0 truncate"}>{item.label}</span>
              {/if}
            </label>
          </li>
        {/each}
      </ul>
    {/if}
    {#snippet footer()}
      <div class="dialog-actions confirmation-actions">
        <Button class={req.alternative ? "cancel" : ""} size="md" data-confirm-cancel onclick={() => confirm.cancel()}>Cancel</Button>
        {#if req.alternative}
          <Button variant="secondary" size="md" onclick={() => confirm.acceptAlternative()}>{req.alternative.label}</Button>
        {/if}
        <Button variant={req.confirmVariant ?? "danger-solid"} size="md" disabled={confirm.incomplete} data-confirm-ok onclick={() => confirm.accept()}>{req.confirmLabel}</Button>
      </div>
    {/snippet}
  </Modal>
{/if}

<style>
  .confirmation-actions { justify-content:flex-end; gap:8px; }
  .confirmation-copy { min-width:0; overflow-wrap:anywhere; display:grid; gap:14px; }
  .confirmation-section { display:grid; min-width:0; gap:6px; }
  .confirmation-section + .confirmation-section { margin-top:-12px; }
  .confirmation-stat { flex:none; margin-left:auto; display:inline-flex; gap:6px; font-family:var(--font-mono); font-size:12px; font-variant-numeric:tabular-nums; }
  .confirmation-stat .add { color:var(--color-good); }
  .confirmation-stat .del { color:var(--color-bad); }
  .confirmation-tag { flex:none; font-size:11px; color:var(--color-faint); }
  .confirmation-lead { font-size:13px; line-height:1.5; color:var(--color-ink); }
  .confirmation-subject { font-size:14px; line-height:1.5; font-weight:500; color:var(--color-ink); white-space:pre-wrap; }
  .confirmation-subject.code { font-family:var(--font-mono); font-size:13px; font-weight:400; }
  .confirmation-outcome { display:grid; gap:8px; margin:0; font-size:13px; line-height:1.5; }
  .confirmation-outcome > div { display:grid; grid-template-columns:40px minmax(0,1fr); gap:12px; }
  .confirmation-outcome dt { color:var(--color-faint); }
  .confirmation-outcome dd { margin:0; color:var(--color-ink); }
  .confirmation-files { display:grid; gap:2px; margin:0; padding:0; list-style:none; max-height:176px; overflow:auto; }
  .confirmation-file { display:flex; align-items:center; gap:8px; padding:2px 0; min-width:0; color:var(--color-faint); }
  .confirmation-file :global(svg) { flex:none; }
  .confirmation-path { display:flex; min-width:0; white-space:nowrap; font-family:var(--font-mono); font-size:12px; line-height:1.45; }
  .path-directory, .name-start { min-width:0; overflow:hidden; text-overflow:ellipsis; }
  .path-name { display:flex; flex:none; max-width:100%; font-weight:600; color:var(--color-ink); }
  .path-directory + .path-name { max-width:calc(100% - 4ch); }
  .name-end { display:flex; justify-content:flex-end; min-width:0; overflow:hidden; }
  .name-end > span { flex:none; }
  .confirmation-body { font-size:14px; line-height:1.5; color:var(--color-ink); }
  .confirmation-notes { display:grid; gap:2px; margin:0; padding:0; list-style:none; }
  .confirmation-note { display:flex; align-items:baseline; gap:8px; font-size:13px; line-height:1.5; color:var(--color-ink-2); }
  .confirmation-note.warn { align-items:center; margin-top:8px; font-weight:400; color:var(--color-bad); }
  .confirmation-note.warn :global(svg) { flex:none; }
</style>
