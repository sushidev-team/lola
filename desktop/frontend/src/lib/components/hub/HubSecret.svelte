<script lang="ts">
  // One write-only team secret (a Linear key, a webhook, a signing secret). The pasted value lives
  // in this field until it is sent and is cleared whatever the hub answers; only "set" comes back.
  // Once one is stored the field stays folded until somebody asks to replace it.
  import { tick, type Snippet } from "svelte";
  import Button from "$lib/components/Button.svelte";

  let {
    caption, name, noun, fieldLabel, placeholder, isSet, setText, unsetText,
    hint = "", statusError = "", available, busy, validate, onSave, onClear, children,
  }: {
    caption: string;
    /** Names the state line for tests: data-<name>-state. */
    name: string;
    /** "key", "webhook", "secret": the word in the buttons. */
    noun: string;
    fieldLabel: string;
    placeholder: string;
    /** undefined while the hub has not answered yet. */
    isSet?: boolean;
    setText: string;
    unsetText: string;
    hint?: string;
    /** What the hub last reported about using it. */
    statusError?: string;
    /** false: this hub cannot store secrets. */
    available: boolean;
    busy: boolean;
    validate: (value: string) => string;
    /** Sends it; answers "" or the refusal in plain words. */
    onSave: (value: string) => Promise<{ ok: string } | { error: string }>;
    onClear: () => void;
    /** More about the stored secret, such as the Linear team. */
    children?: Snippet;
  } = $props();

  let value = $state("");
  let replacing = $state(false);
  let error = $state("");
  let message = $state("");
  let input = $state<HTMLInputElement>();
  const invalid = $derived(validate(value));
  const showField = $derived(!isSet || replacing);

  async function replace() {
    replacing = true;
    message = "";
    await tick();
    input?.focus();
  }
  async function save() {
    const secret = value.trim();
    if (!secret || invalid || busy || !available) return;
    error = "";
    message = "";
    // Sent or refused, it does not stay in the field, nor in a field the answer folds away.
    const field = input;
    const r = await onSave(secret);
    if (field) field.value = "";
    value = "";
    await tick();
    if ("error" in r) error = r.error;
    else {
      message = r.ok;
      replacing = false;
    }
  }
  const attrs = $derived({ [`data-${name}-state`]: "" });
</script>

<div class="settings-field grid min-w-0 grid-cols-[10rem_minmax(0,1fr)] items-start gap-x-6 gap-y-1.5">
  <span class="pt-1.5">{caption}</span>
  <span class="grid min-w-0 gap-2">
    <span class="flex min-h-8 min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
      <span class="min-w-0 flex-1 text-ink" {...attrs}>{isSet === undefined ? "Checking…" : isSet ? setText : unsetText}</span>
      {#if isSet && !replacing}
        <Button variant="secondary" size="sm" disabled={busy || !available} onclick={replace}>Replace {noun}…</Button>
        <Button variant="danger" size="sm" disabled={busy} aria-label={`Remove ${noun}`} onclick={onClear}>Remove</Button>
      {/if}
    </span>
    {#if statusError}<span role="alert" class="text-sm text-warn">{statusError}</span>{/if}
    {#if showField}
      <span class="flex min-w-0 items-center gap-2">
        <input bind:this={input} class="w-full min-w-0 flex-1 rounded border border-edge bg-canvas px-2 py-1.5 font-mono text-ink outline-none focus:border-accent placeholder:text-placeholder"
          type="password" aria-label={fieldLabel} {placeholder} spellcheck="false" autocomplete="off"
          bind:value oninput={() => { error = ""; message = ""; }} aria-invalid={!!invalid} disabled={!available}
          onkeydown={(e) => { if (e.key === "Enter") void save(); }} />
        <Button variant="secondary" size="md" disabled={!value.trim() || !!invalid || busy || !available} loading={busy && !!value}
          title={available && !value.trim() ? `Paste the ${noun} first` : undefined} onclick={save}>Save {noun}</Button>
        {#if replacing}<Button size="md" disabled={busy} onclick={() => { replacing = false; value = ""; error = ""; }}>Cancel</Button>{/if}
      </span>
      {#if invalid}<span class="text-sm text-bad">{invalid}</span>
      {:else if hint}<span class="text-sm text-faint">{hint}</span>{/if}
    {/if}
    {@render children?.()}
    {#if message}<span role="status" class="text-sm text-ink-2">{message}</span>{/if}
    {#if error}<span role="alert" class="text-sm text-bad">{error}</span>{/if}
  </span>
</div>
